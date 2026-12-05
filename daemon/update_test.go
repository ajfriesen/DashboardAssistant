package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNormalizeVersion(t *testing.T) {
	cases := map[string]string{
		"v1.5.0":  "1.5.0",
		"V2.0":    "2.0",
		"1.5.0":   "1.5.0",
		"  v3.1 ": "3.1",
		"v":       "v", // too short to be a prefix; left alone
	}
	for in, want := range cases {
		if got := normalizeVersion(in); got != want {
			t.Errorf("normalizeVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

// releasesServer serves a fixed /releases list, 404 for anything else.
func releasesServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/owner/repo/releases" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
}

func newTestChecker(installed, apiBase string, client *http.Client) *UpdateChecker {
	return &UpdateChecker{
		installed: installed,
		repo:      "owner/repo",
		apiBase:   apiBase,
		interval:  time.Hour,
		client:    client,
	}
}

const sampleReleases = `[
	{"tag_name": "v1.6.0-rc1", "name": "1.6.0 RC1", "body": "RC", "prerelease": true,
	 "html_url": "https://example/releases/v1.6.0-rc1"},
	{"tag_name": "v1.5.0", "name": "Release 1.5.0", "body": "Notes",
	 "html_url": "https://example/releases/v1.5.0"},
	{"tag_name": "v1.4.0", "name": "Release 1.4.0", "body": "Old"}
]`

func TestCheckerFetchAndState(t *testing.T) {
	srv := releasesServer(t, sampleReleases)
	defer srv.Close()

	u := newTestChecker("1.4.0", srv.URL, srv.Client())

	// Before any check, latest mirrors installed (no spurious update).
	if st := u.State(); st.Latest != "1.4.0" || st.Available != nil {
		t.Fatalf("pre-check State = %+v, want mirror of installed, no available", st)
	}

	var fired int
	u.SetObserver(func() { fired++ })
	u.checkOnce()

	st := u.State()
	// Notification tracks the newest STABLE release, not the RC on top.
	if st.Installed != "1.4.0" || st.Latest != "1.5.0" {
		t.Fatalf("State = %+v, want installed 1.4.0 / latest 1.5.0", st)
	}
	if st.URL != "https://example/releases/v1.5.0" || st.Title != "Release 1.5.0" || st.Summary != "Notes" {
		t.Fatalf("State metadata = %+v, want the stable release's", st)
	}
	// The picker lists everything, newest-first, RC included and marked.
	if len(st.Available) != 3 {
		t.Fatalf("Available = %+v, want 3 entries", st.Available)
	}
	if st.Available[0].Tag != "v1.6.0-rc1" || !st.Available[0].Prerelease {
		t.Fatalf("Available[0] = %+v, want the marked RC", st.Available[0])
	}
	if st.Available[1].Tag != "v1.5.0" || st.Available[1].Prerelease {
		t.Fatalf("Available[1] = %+v, want stable v1.5.0", st.Available[1])
	}
	if fired != 1 {
		t.Fatalf("observer fired %d times, want 1", fired)
	}

	// A second identical check must not re-fire the observer.
	u.checkOnce()
	if fired != 1 {
		t.Fatalf("observer re-fired on unchanged release set: %d", fired)
	}
}

func TestStableOnlyNotificationOnPrereleaseDevice(t *testing.T) {
	srv := releasesServer(t, sampleReleases)
	defer srv.Close()

	// The device is running the RC itself; it must not be nagged toward the older
	// stable release, so the notification entity reports "up to date".
	u := newTestChecker("1.6.0-rc1", srv.URL, srv.Client())
	u.checkOnce()

	st := u.State()
	if st.Latest != st.Installed {
		t.Fatalf("prerelease device: Latest = %q, want up to date (%q)", st.Latest, st.Installed)
	}
	if st.URL != "" || st.Title != "" {
		t.Fatalf("prerelease device advertised an update: %+v", st)
	}
	// The picker is still fully populated so the user can move off the RC.
	if len(st.Available) != 3 {
		t.Fatalf("Available = %+v, want 3 entries", st.Available)
	}
	if _, ok := u.InstallTarget(); ok {
		t.Fatalf("InstallTarget on a prerelease device should be empty")
	}
}

func TestInstallTarget(t *testing.T) {
	u := &UpdateChecker{installed: "1.4.0"}

	// No releases fetched yet → nothing to install.
	if ref, ok := u.InstallTarget(); ok {
		t.Fatalf("InstallTarget before check = (%q, true), want no target", ref)
	}

	u.releases = []Release{
		{TagName: "v1.6.0-rc1", Prerelease: true},
		{TagName: "v1.5.0"},
		{TagName: "v1.4.0"},
	}
	u.haveReleases = true

	// Newest STABLE (not the RC) is the target for a stable device.
	if ref, ok := u.InstallTarget(); !ok || ref != "v1.5.0" {
		t.Fatalf("InstallTarget = (%q, %v), want (\"v1.5.0\", true)", ref, ok)
	}

	// Already on the newest stable → nothing to install.
	u.installed = "1.5.0"
	if ref, ok := u.InstallTarget(); ok {
		t.Fatalf("InstallTarget when up to date = (%q, true), want no target", ref)
	}
}

func TestHasVersion(t *testing.T) {
	u := &UpdateChecker{
		haveReleases: true,
		releases: []Release{
			{TagName: "v1.6.0-rc1", Prerelease: true},
			{TagName: "v1.5.0"},
		},
	}
	for tag, want := range map[string]bool{
		"v1.6.0-rc1": true,
		"v1.5.0":     true,
		"v9.9.9":     false, // never published — must be rejected
		"":           false,
	} {
		if got := u.HasVersion(tag); got != want {
			t.Errorf("HasVersion(%q) = %v, want %v", tag, got, want)
		}
	}
}

func TestFetchDropsDrafts(t *testing.T) {
	srv := releasesServer(t, `[
		{"tag_name": "v2.0.0-draft", "draft": true},
		{"tag_name": "", "name": "tagless"},
		{"tag_name": "v1.5.0", "name": "Release 1.5.0"}
	]`)
	defer srv.Close()

	u := newTestChecker("1.4.0", srv.URL, srv.Client())
	u.checkOnce()

	st := u.State()
	if len(st.Available) != 1 || st.Available[0].Tag != "v1.5.0" {
		t.Fatalf("Available = %+v, want only the published v1.5.0", st.Available)
	}
	if st.Latest != "1.5.0" {
		t.Fatalf("Latest = %q, want 1.5.0 (draft/tagless skipped)", st.Latest)
	}
}

func TestCheckerNoReleases(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r) // GitHub/Gitea return 404 when there are no releases
	}))
	defer srv.Close()

	u := newTestChecker("1.4.0", srv.URL, srv.Client())
	u.SetObserver(func() { t.Fatal("observer fired on a failed check") })
	u.checkOnce()

	if st := u.State(); st.Latest != "1.4.0" || st.Available != nil {
		t.Fatalf("after 404, State = %+v, want mirror of installed, no available", st)
	}
}

// FinishInstall prefers the preflight guard's refusal marker over the generic
// failure line, and both SetInstalling(true) and a successful finish clear the
// previous attempt's reason.
func TestFinishInstallFailureReason(t *testing.T) {
	orig := stateDir
	stateDir = t.TempDir()
	defer func() { stateDir = orig }()
	marker := filepath.Join(stateDir, "update-refused")

	u := &UpdateChecker{installed: "1.4.0"}

	if err := os.WriteFile(marker, []byte("Release v9 needs a btrfs root filesystem\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	u.SetInstalling(true)
	u.FinishInstall("v9", "failed")
	if st := u.State(); st.InProgress || st.LastError != "Release v9 needs a btrfs root filesystem" {
		t.Fatalf("refusal: in_progress=%v last_error=%q", st.InProgress, st.LastError)
	}

	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	// Without a marker (the script died before it could leave one), the
	// fallback is for the person in front of Home Assistant: a release device
	// has no shell, so no journalctl and no unit names. It says which release
	// failed and that the device keeps running the one it has.
	u.FinishInstall("v9", "failed")
	st := u.State()
	if strings.Contains(st.LastError, "journalctl") || strings.Contains(st.LastError, "dashboard-assistant-update@") {
		t.Fatalf("fallback points at a shell the user doesn't have: %q", st.LastError)
	}
	if !strings.Contains(st.LastError, "v9") || !strings.Contains(st.LastError, "1.4.0") {
		t.Fatalf("fallback should name the failed release and the one still running, got %q", st.LastError)
	}

	u.SetInstalling(true)
	if st := u.State(); st.LastError != "" {
		t.Fatalf("retry should clear the previous reason, got %q", st.LastError)
	}
	u.FinishInstall("v9", "done")
	if st := u.State(); st.InProgress || st.LastError != "" {
		t.Fatalf("success: in_progress=%v last_error=%q", st.InProgress, st.LastError)
	}
}

// A device on Wi-Fi starts the daemon before it has a network (or the right
// time for TLS), so the first check fails. Waiting the full interval after that
// left the version picker empty and the update entity "up to date" for an hour
// after every boot. A failed check retries soon instead.
func TestFailedCheckRetriesSoon(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 2 {
			http.Error(w, "no network yet", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(sampleReleases))
	}))
	defer srv.Close()

	u := newTestChecker("1.4.0", srv.URL, srv.Client())
	u.retry = 10 * time.Millisecond
	go u.Run()

	deadline := time.Now().Add(2 * time.Second)
	for len(u.State().Available) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("no releases %v after %d checks; a failed check must not wait the %v interval",
				2*time.Second, calls.Load(), u.interval)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The retry backs off, doubling up to the regular interval, so a source that
// stays down is not polled every minute forever.
func TestRetryBacksOffToTheInterval(t *testing.T) {
	u := &UpdateChecker{interval: time.Hour, retry: time.Minute}
	got := []time.Duration{}
	wait := time.Duration(0)
	for i := 0; i < 9; i++ {
		wait = u.nextWait(false, wait)
		got = append(got, wait)
	}
	want := []time.Duration{
		time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute,
		16 * time.Minute, 32 * time.Minute, time.Hour, time.Hour, time.Hour,
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("retry waits = %v, want %v", got, want)
		}
	}
	if w := u.nextWait(true, time.Hour); w != time.Hour {
		t.Fatalf("after a success the wait = %v, want the interval %v", w, time.Hour)
	}
}

// A second install while one is running must be refused, not started: each tag
// is its own dashboard-assistant-update@<tag> unit, so two would race their
// nixos-rebuilds and the device would boot whichever finished last. Picking a
// version mid-update (a mis-click on the picker is enough) is the way in.
func TestInstallRefusedWhileOneIsRunning(t *testing.T) {
	for _, tc := range []struct {
		name   string
		body   string
		handle func(*HAHub) http.HandlerFunc
	}{
		{"install_version", `{"tag":"v1.1.0"}`, func(h *HAHub) http.HandlerFunc { return h.handleInstallVersion }},
		{"update", ``, func(h *HAHub) http.HandlerFunc { return h.handleUpdate }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := &UpdateChecker{
				installed:    "1.3.1",
				installable:  true,
				haveReleases: true,
				installing:   true, // v1.4.0 is already being applied
				releases:     []Release{{TagName: "v1.4.0"}, {TagName: "v1.3.1"}, {TagName: "v1.1.0", Prerelease: true}},
			}
			h := &HAHub{upd: u}
			rec := httptest.NewRecorder()
			tc.handle(h)(rec, httptest.NewRequest(http.MethodPost, "/api/ha/"+tc.name, strings.NewReader(tc.body)))

			if rec.Code != http.StatusConflict {
				t.Fatalf("status = %d (%s), want 409 while an install is running", rec.Code, rec.Body)
			}
			if !u.State().InProgress {
				t.Fatal("the refusal cleared in_progress, but the first install is still running")
			}
		})
	}
}
