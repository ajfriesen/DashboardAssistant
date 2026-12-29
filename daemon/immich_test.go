package main

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// fakeImmich is just enough of Immich for the device API: one album, photos
// p0, p1, … in turn, and their previews.
func fakeImmich(t *testing.T) *httptest.Server {
	t.Helper()
	n := 0
	mux := http.NewServeMux()
	ok := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("x-api-key") != "IMMICH-KEY" {
			http.Error(w, `{"message":"Invalid API key"}`, http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("GET /api/albums", func(w http.ResponseWriter, r *http.Request) {
		if ok(w, r) {
			fmt.Fprint(w, `[{"id":"fam","albumName":"family","assetCount":3}]`)
		}
	})
	mux.HandleFunc("POST /api/search/random", func(w http.ResponseWriter, r *http.Request) {
		if !ok(w, r) {
			return
		}
		var body struct{ Size int }
		_ = json.NewDecoder(r.Body).Decode(&body)
		var out []map[string]string
		for range body.Size {
			out = append(out, map[string]string{"id": fmt.Sprintf("p%d", n)})
			n++
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("GET /api/assets/{id}/thumbnail", func(w http.ResponseWriter, r *http.Request) {
		if ok(w, r) {
			w.Header().Set("Content-Type", "image/jpeg")
			fmt.Fprint(w, "jpeg "+r.PathValue("id"))
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func haPost(h *HAHub, path, body string, overTLS bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok")
	if overTLS {
		req.TLS = &tls.ConnectionState{}
	}
	rec := httptest.NewRecorder()
	h.routes().ServeHTTP(rec, req)
	return rec
}

func snapshotOf(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var snap map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode snapshot: %v (%s)", err, rec.Body)
	}
	return snap
}

func saverOptions(snap map[string]any) []string {
	s, _ := snap["screensaver"].(map[string]any)
	return anyStrings(s["options"])
}

// immichHub is a licensed hub with the Immich saver wired as main does.
func immichHub(t *testing.T) *HAHub {
	t.Helper()
	h, _ := licensedHub(t)
	h.SetImmich(NewImmich(func() bool { return h.lic.Valid() }))
	return h
}

func TestTheImmichSaverIsOfferedWithALicense(t *testing.T) {
	h := immichHub(t)
	snap := snapshotOf(t, haPost(h, "/api/ha/screensaver", `{}`, true))
	if slices.Contains(saverOptions(snap), "immich") {
		t.Errorf("offered without a license: %v", saverOptions(snap))
	}
	if rec := haPost(h, "/api/ha/screensaver", `{"name":"immich"}`, true); rec.Code == http.StatusOK {
		t.Error("picked without a license")
	}
	if rec := licensePost(h, `{"key":"DA-GOOD"}`, true); rec.Code != http.StatusOK {
		t.Fatalf("license: %d %s", rec.Code, rec.Body)
	}
	snap = snapshotOf(t, haPost(h, "/api/ha/screensaver", `{}`, true))
	if !slices.Contains(saverOptions(snap), "immich") {
		t.Errorf("not offered with a license: %v", saverOptions(snap))
	}
	if rec := haPost(h, "/api/ha/screensaver", `{"name":"immich"}`, true); rec.Code != http.StatusOK {
		t.Errorf("not picked with a license: %d %s", rec.Code, rec.Body)
	}
}

func TestALapsedLicenseShowsTheDefaultSaver(t *testing.T) {
	s, sc := newTestScreensaver(t)
	licensed := true
	s.AddSaver("immich", []byte("<html>"), func() bool { return licensed })
	if err := s.SetName("immich"); err != nil {
		t.Fatal(err)
	}
	licensed = false
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	expectCmd(t, sc, "start "+screensaverDefault)
	if s.Name() != "immich" {
		t.Errorf("the choice was lost: %q; it should come back with the license", s.Name())
	}
	if page, _ := s.Page("immich"); string(page) == "<html>" {
		t.Error("the page is served without a license")
	}
}

func TestImmichIsSetUpFromHomeAssistant(t *testing.T) {
	im := fakeImmich(t)
	h := immichHub(t)
	licensePost(h, `{"key":"DA-GOOD"}`, true)

	albums := fmt.Sprintf(`{"url":%q,"api_key":"IMMICH-KEY"}`, im.URL)
	if rec := haPost(h, "/api/ha/immich/albums", albums, false); rec.Code != http.StatusForbidden {
		t.Errorf("albums in cleartext: %d, want 403: the body holds the API key", rec.Code)
	}
	rec := haPost(h, "/api/ha/immich/albums", albums, true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"family"`) {
		t.Fatalf("albums: %d %s", rec.Code, rec.Body)
	}
	if rec := haPost(h, "/api/ha/immich/albums", fmt.Sprintf(`{"url":%q,"api_key":"wrong"}`, im.URL), true); rec.Code != http.StatusBadRequest {
		t.Errorf("albums with a wrong key: %d, want 400", rec.Code)
	}

	set := fmt.Sprintf(`{"url":%q,"api_key":"IMMICH-KEY","album":"fam"}`, im.URL)
	if rec := haPost(h, "/api/ha/immich", set, false); rec.Code != http.StatusForbidden {
		t.Errorf("set in cleartext: %d, want 403", rec.Code)
	}
	rec = haPost(h, "/api/ha/immich", set, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "IMMICH-KEY") {
		t.Error("the snapshot shows the Immich API key")
	}
	st, _ := snapshotOf(t, rec)["immich"].(map[string]any)
	if st["configured"] != true || st["album_name"] != "family" || st["licensed"] != true {
		t.Errorf("immich section: %v", st)
	}

	// Once kept, the key is not sent again to change the album.
	noKey := fmt.Sprintf(`{"url":%q}`, im.URL)
	if rec := haPost(h, "/api/ha/immich/albums", noKey, true); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"family"`) {
		t.Errorf("albums with the kept key: %d %s", rec.Code, rec.Body)
	}
	if rec := haPost(h, "/api/ha/immich", fmt.Sprintf(`{"url":%q,"album":""}`, im.URL), true); rec.Code != http.StatusOK {
		t.Errorf("all photos with the kept key: %d %s", rec.Code, rec.Body)
	}
}

func TestTheSaverPageGetsPhotos(t *testing.T) {
	im := fakeImmich(t)
	h := immichHub(t)
	photo := handleImmichPhoto(h.immich)
	get := func(dir string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		photo.ServeHTTP(rec, httptest.NewRequest("GET", "/api/screensaver/immich/photo?dir="+dir, nil))
		return rec
	}
	if rec := get("next"); rec.Code != http.StatusForbidden {
		t.Errorf("without a license: %d, want 403", rec.Code)
	}
	licensePost(h, `{"key":"DA-GOOD"}`, true)
	if rec := get("next"); rec.Code != http.StatusConflict {
		t.Errorf("before it is set up: %d, want 409", rec.Code)
	}
	haPost(h, "/api/ha/immich", fmt.Sprintf(`{"url":%q,"api_key":"IMMICH-KEY"}`, im.URL), true)
	rec := get("next")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" || !strings.HasPrefix(rec.Body.String(), "jpeg p") {
		t.Errorf("a photo: %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("cache control %q: the next photo has the same URL", rec.Header().Get("Cache-Control"))
	}
}
