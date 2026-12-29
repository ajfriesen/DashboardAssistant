// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

package immich

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const (
	goodKey = "the-api-key"
	newKey  = "a-new-api-key" // Immich takes it too, for replacing the kept key
)

// stand-in Immich: two albums, eight photos, of which the album "family"
// holds the even ones. Random search returns photos in a fixed rotation so
// tests can tell which came.
type immichServer struct {
	mu       sync.Mutex
	prefix   string // before every photo id, to tell two servers apart
	next     int
	searches []map[string]any
	hold     *searchHold
	srv      *httptest.Server
}

// searchHold keeps one search waiting: held is closed when it arrives, and it
// is answered once release is.
type searchHold struct{ held, release chan struct{} }

func newImmich(t *testing.T) *immichServer { return newImmichNamed(t, "") }

func newImmichNamed(t *testing.T, prefix string) *immichServer {
	s := &immichServer{prefix: prefix}
	mux := http.NewServeMux()
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		if k := r.Header.Get("x-api-key"); k != goodKey && k != newKey {
			http.Error(w, `{"message":"Invalid API key"}`, http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("GET /api/albums", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		fmt.Fprint(w, `[{"id":"fam","albumName":"family","assetCount":4},{"id":"hol","albumName":"holidays","assetCount":0}]`)
	})
	mux.HandleFunc("POST /api/search/random", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		size := int(body["size"].(float64))
		s.mu.Lock()
		if h := s.hold; h != nil && size == batch {
			s.hold = nil
			s.mu.Unlock()
			close(h.held)
			<-h.release
			s.mu.Lock()
		}
		defer s.mu.Unlock()
		s.searches = append(s.searches, body)
		step := 1
		if ids, ok := body["albumIds"].([]any); ok && len(ids) == 1 && ids[0] == "fam" {
			step = 2
		}
		var out []map[string]string
		for range size {
			out = append(out, map[string]string{"id": fmt.Sprintf("%sp%d", s.prefix, s.next%8)})
			s.next += step
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("GET /api/assets/{id}/thumbnail", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		if r.URL.Query().Get("size") != "preview" {
			http.Error(w, "want the preview size", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		fmt.Fprint(w, "jpeg of "+r.PathValue("id"))
	})
	s.srv = httptest.NewServer(mux)
	t.Cleanup(s.srv.Close)
	return s
}

// rewind starts the rotation over, after a Set has used a photo to check the key.
func (s *immichServer) rewind() {
	s.mu.Lock()
	s.next = 0
	s.searches = nil
	s.mu.Unlock()
}

// holdSearch keeps the next search for a batch of photos waiting until
// release is called.
func (s *immichServer) holdSearch() (held <-chan struct{}, release func()) {
	h := &searchHold{held: make(chan struct{}), release: make(chan struct{})}
	s.mu.Lock()
	s.hold = h
	s.mu.Unlock()
	return h.held, func() { close(h.release) }
}

func newTest(t *testing.T, licensed bool) (*Immich, string) {
	file := filepath.Join(t.TempDir(), "immich.json")
	return New(Config{StateFile: file, Licensed: func() bool { return licensed }}), file
}

var ctx = context.Background()

func photo(t *testing.T, i *Immich, dir string) string {
	t.Helper()
	p, err := i.Photo(ctx, dir)
	if err != nil {
		t.Fatalf("%s: %v", dir, err)
	}
	if p.ContentType != "image/jpeg" {
		t.Errorf("content type %q", p.ContentType)
	}
	return strings.TrimPrefix(string(p.Body), "jpeg of ")
}

func TestAlbumsAreListedForAKey(t *testing.T) {
	im := newImmich(t)
	i, _ := newTest(t, true)
	albums, err := i.Albums(ctx, im.srv.URL, goodKey)
	if err != nil {
		t.Fatal(err)
	}
	want := []Album{{ID: "fam", Name: "family", Photos: 4}, {ID: "hol", Name: "holidays", Photos: 0}}
	if fmt.Sprint(albums) != fmt.Sprint(want) {
		t.Errorf("albums %v, want %v", albums, want)
	}
	if _, err := i.Albums(ctx, im.srv.URL, "wrong"); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Errorf("a wrong key: %v, want an error about the API key", err)
	}
	if _, err := i.Albums(ctx, "http://127.0.0.1:1", goodKey); err == nil {
		t.Error("an unreachable Immich gave no error")
	}
}

func TestSettingsAreCheckedKeptAndNeverShowTheKey(t *testing.T) {
	im := newImmich(t)
	i, file := newTest(t, true)
	if i.Status().Configured {
		t.Fatal("configured from the start")
	}
	if err := i.Set(ctx, Settings{URL: im.srv.URL, APIKey: "wrong"}); err == nil {
		t.Fatal("a wrong key was taken")
	}
	if err := i.Set(ctx, Settings{URL: im.srv.URL, APIKey: goodKey, Album: "nope"}); err == nil {
		t.Fatal("an album Immich doesn't have was taken")
	}
	if err := i.Set(ctx, Settings{URL: im.srv.URL + "/", APIKey: goodKey, Album: "fam"}); err != nil {
		t.Fatal(err)
	}
	st := i.Status()
	if !st.Configured || st.URL != im.srv.URL || st.Album != "fam" || st.AlbumName != "family" {
		t.Errorf("status %+v", st)
	}
	if b, _ := json.Marshal(st); strings.Contains(string(b), goodKey) {
		t.Errorf("the status shows the API key: %s", b)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("settings file mode %v, want 0600: it holds the API key", info.Mode().Perm())
	}

	again := New(Config{StateFile: file, Licensed: func() bool { return true }})
	if st := again.Status(); !st.Configured || st.Album != "fam" {
		t.Errorf("after a restart: %+v", st)
	}

	if err := i.Set(ctx, Settings{}); err != nil {
		t.Fatal(err)
	}
	if i.Status().Configured {
		t.Error("an empty URL did not remove the settings")
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("settings file still there: %v", err)
	}
}

func TestTheKeptKeyChangesTheAlbumOnItsOwnServerOnly(t *testing.T) {
	im := newImmich(t)
	other := newImmichNamed(t, "other-")
	i, file := newTest(t, true)
	if _, err := i.Albums(ctx, im.srv.URL, ""); err == nil {
		t.Error("albums without a key, before one is kept: no error")
	}
	if err := i.Set(ctx, Settings{URL: im.srv.URL, APIKey: goodKey, Album: "fam"}); err != nil {
		t.Fatal(err)
	}

	albums, err := i.Albums(ctx, im.srv.URL+"/", "")
	if err != nil || len(albums) != 2 {
		t.Fatalf("albums with the kept key: %v %v", albums, err)
	}
	if err := i.Set(ctx, Settings{URL: im.srv.URL, Album: "hol"}); err != nil {
		t.Fatalf("a new album with the kept key: %v", err)
	}
	if st := i.Status(); st.Album != "hol" || st.AlbumName != "holidays" {
		t.Errorf("status %+v", st)
	}
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), goodKey) {
		t.Errorf("the key was not kept: %s", b)
	}

	// The other server would take the key: it must never be sent there.
	if _, err := i.Albums(ctx, other.srv.URL, ""); err == nil {
		t.Error("the kept key listed another server's albums")
	}
	if err := i.Set(ctx, Settings{URL: other.srv.URL}); err == nil {
		t.Error("the kept key was taken for another server")
	}
	if st := i.Status(); st.URL != im.srv.URL || st.Album != "hol" {
		t.Errorf("a refused change changed the settings: %+v", st)
	}
}

func TestANewKeyReplacesTheKeptOneOnlyIfImmichTakesIt(t *testing.T) {
	im := newImmich(t)
	i, file := newTest(t, true)
	if err := i.Set(ctx, Settings{URL: im.srv.URL, APIKey: goodKey, Album: "fam"}); err != nil {
		t.Fatal(err)
	}

	if err := i.Set(ctx, Settings{URL: im.srv.URL, APIKey: "wrong", Album: "fam"}); err == nil {
		t.Fatal("a key Immich refuses replaced the kept one")
	}
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), goodKey) {
		t.Errorf("a refused key lost the kept one: %s", b)
	}

	if err := i.Set(ctx, Settings{URL: im.srv.URL, APIKey: newKey, Album: "hol"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(file)
	if !strings.Contains(string(b), newKey) || strings.Contains(string(b), goodKey) {
		t.Errorf("the new key did not replace the kept one: %s", b)
	}
	if k, err := i.withKey(im.srv.URL, ""); err != nil || k != newKey {
		t.Errorf("an empty key is %q (%v), want the new one", k, err)
	}
}

func TestPhotosComeFromTheAlbumAndGoBack(t *testing.T) {
	im := newImmich(t)
	i, _ := newTest(t, true)
	if err := i.Set(ctx, Settings{URL: im.srv.URL, APIKey: goodKey, Album: "fam"}); err != nil {
		t.Fatal(err)
	}
	im.rewind()
	var seen []string
	for range 3 {
		seen = append(seen, photo(t, i, "next"))
	}
	if strings.Join(seen, " ") != "p0 p2 p4" {
		t.Errorf("next, next, next: %v, want the album's p0 p2 p4", seen)
	}
	if got := photo(t, i, "previous"); got != "p2" {
		t.Errorf("previous: %s, want p2", got)
	}
	if got := photo(t, i, "previous"); got != "p0" {
		t.Errorf("previous again: %s, want p0", got)
	}
	if got := photo(t, i, "previous"); got != "p0" {
		t.Errorf("previous at the first photo: %s, want p0 again", got)
	}
	if got := photo(t, i, "next"); got != "p2" {
		t.Errorf("next after going back: %s, want p2, the one shown before", got)
	}
	if got := photo(t, i, "current"); got != "p2" {
		t.Errorf("current: %s, want p2", got)
	}
	for _, s := range im.searches {
		if s["type"] != "IMAGE" {
			t.Errorf("search %v asks for more than images", s)
		}
	}
}

func TestWithoutAnAlbumPhotosComeFromTheWholeLibrary(t *testing.T) {
	im := newImmich(t)
	i, _ := newTest(t, true)
	if err := i.Set(ctx, Settings{URL: im.srv.URL, APIKey: goodKey}); err != nil {
		t.Fatal(err)
	}
	im.rewind()
	if a, b := photo(t, i, "next"), photo(t, i, "next"); a != "p0" || b != "p1" {
		t.Errorf("got %s %s, want p0 p1", a, b)
	}
	for _, s := range im.searches {
		if _, ok := s["albumIds"]; ok {
			t.Errorf("search %v is limited to an album", s)
		}
	}
}

func TestNothingWithoutALicense(t *testing.T) {
	im := newImmich(t)
	i, _ := newTest(t, false)
	if err := i.Set(ctx, Settings{URL: im.srv.URL, APIKey: goodKey}); !errors.Is(err, ErrNotLicensed) {
		t.Errorf("set: %v, want ErrNotLicensed", err)
	}
	if _, err := i.Photo(ctx, "next"); !errors.Is(err, ErrNotLicensed) {
		t.Errorf("photo: %v, want ErrNotLicensed", err)
	}
	if i.Status().Licensed {
		t.Error("status says licensed")
	}
}

func TestNoPhotoBeforeItIsSetUp(t *testing.T) {
	i, _ := newTest(t, true)
	if _, err := i.Photo(ctx, "next"); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("photo: %v, want ErrNotConfigured", err)
	}
}

func TestThePageIsThere(t *testing.T) {
	if !strings.Contains(string(Page()), `<script src="/screensaver.js"></script>`) {
		t.Error("the page does not load /screensaver.js")
	}
}

// A license that lapsed must not keep the API key on the device: the owner
// can still remove it.
func TestTheSettingsCanBeRemovedWithoutALicense(t *testing.T) {
	im := newImmich(t)
	i, file := newTest(t, true)
	if err := i.Set(ctx, Settings{URL: im.srv.URL, APIKey: goodKey}); err != nil {
		t.Fatal(err)
	}
	lapsed := New(Config{StateFile: file, Licensed: func() bool { return false }})
	if err := lapsed.Set(ctx, Settings{}); err != nil {
		t.Fatalf("removing the settings: %v", err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the API key is still on the device: %v", err)
	}
	if err := lapsed.Set(ctx, Settings{URL: im.srv.URL, APIKey: goodKey}); !errors.Is(err, ErrNotLicensed) {
		t.Errorf("setting a server without a license: %v, want ErrNotLicensed", err)
	}
}

// Photos asked for before the settings changed are not shown after: they are
// on the old server, or in the old album.
func TestPhotosAskedForBeforeASetAreNotShownAfterIt(t *testing.T) {
	old, now := newImmichNamed(t, "old-"), newImmichNamed(t, "new-")
	i, _ := newTest(t, true)
	if err := i.Set(ctx, Settings{URL: old.srv.URL, APIKey: goodKey}); err != nil {
		t.Fatal(err)
	}
	held, release := old.holdSearch()
	type result struct {
		id  string
		err error
	}
	done := make(chan result, 1)
	go func() {
		p, err := i.Photo(ctx, "next")
		if err != nil {
			done <- result{err: err}
			return
		}
		done <- result{id: strings.TrimPrefix(string(p.Body), "jpeg of ")}
	}()
	<-held
	if err := i.Set(ctx, Settings{URL: now.srv.URL, APIKey: goodKey}); err != nil {
		t.Fatal(err)
	}
	release()
	if r := <-done; r.err != nil || !strings.HasPrefix(r.id, "new-") {
		t.Errorf("the photo asked for while the settings changed: %q, %v; want one from the new server", r.id, r.err)
	}
	for range batch {
		if id := photo(t, i, "next"); !strings.HasPrefix(id, "new-") {
			t.Fatalf("after the change: %s, a photo from the old server", id)
		}
	}
}
