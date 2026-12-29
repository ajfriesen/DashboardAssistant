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

// tempState points the state-file vars this package reads at a fresh directory,
// restoring them afterwards. The paths are package vars derived from stateDir at
// init, so a test has to redirect them explicitly.
// It redirects every path clearProvisioningState touches, not just the two the
// pairing tests read: TestFactoryResetReopensPairing calls that function, and a
// var left pointing at /var/lib/dashboard-assistant would have the test delete
// live state when the suite is run on a device.
func tempState(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old := []*string{
		&markerFile, &runtimeEnv, &tokenFile, &apiTokenFile, &pairedMarker,
		&onlineMarker, &urlsFile, &zoomFile, &themeFile, &rotationFile, &barHiddenFile,
		&seedHashFile, &tlsCertFile, &tlsKeyFile, &screensaverFile, &regionFile,
		&vncFile, &vncConfigFile, &vncRSAKeyFile, &vncTLSKeyFile, &vncTLSCertFile,
		&chargeFile, &voiceFile, &voiceEnvFile, &licenseFile, &immichFile,
		&intercomFile, &intercomEnvFile, &quickDialFile,
	}
	saved := make([]string, len(old))
	for i, p := range old {
		saved[i] = *p
		*p = dir + "/" + filepath.Base(*p)
	}
	t.Cleanup(func() {
		for i, p := range old {
			*p = saved[i]
		}
	})
	return dir
}

func TestPairingOpenOnFreshDevice(t *testing.T) {
	tempState(t)
	if !NewPairing("tok").open() {
		t.Fatal("a device that has never paired must accept a claim")
	}
}

// The regression this gate was rewritten for: a device provisioned before Home
// Assistant has ever seen it (by the flash-time dashboardAssistant.seed.haUrl,
// or back then by a seed file's ha_url) used to have pairing closed although
// nobody had paired it.
func TestPairingOpenOnSeededDevice(t *testing.T) {
	tempState(t)
	if err := markProvisioned(); err != nil {
		t.Fatalf("markProvisioned: %v", err)
	}
	if !NewPairing("tok").open() {
		t.Fatal("provisioned-but-unpaired device must still accept a claim")
	}
}

// Claiming alone must not close the window: Home Assistant may fail to act on the
// token, and the retry has to work without a factory reset.
func TestClaimDoesNotClosePairing(t *testing.T) {
	tempState(t)
	p := NewPairing("tok")
	if tok, ok := p.Claim(); !ok || tok != "tok" {
		t.Fatalf("first claim = (%q, %v), want (tok, true)", tok, ok)
	}
	if tok, ok := p.Claim(); !ok || tok != "tok" {
		t.Fatalf("retry claim = (%q, %v), want (tok, true)", tok, ok)
	}
}

// Using the token is what closes it.
func TestPairingClosesOnFirstTokenUse(t *testing.T) {
	tempState(t)
	h := &HAHub{token: "tok", pair: NewPairing("tok")}
	handler := h.auth(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/api/ha/state", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("authenticated request = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if !Paired() {
		t.Fatal("a successful authenticated request must mark the device paired")
	}
	if _, ok := h.pair.Claim(); ok {
		t.Fatal("pairing must be closed once the token has been used")
	}
}

// A rejected token proves nothing, so it must leave the window open.
func TestBadTokenDoesNotClosePairing(t *testing.T) {
	tempState(t)
	h := &HAHub{token: "tok", pair: NewPairing("tok")}
	handler := h.auth(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/api/ha/state", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	rec := httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad token = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	if Paired() {
		t.Fatal("a rejected token must not mark the device paired")
	}
}

// Factory reset is the documented way back into pairing.
func TestFactoryResetReopensPairing(t *testing.T) {
	tempState(t)
	if err := markPaired(); err != nil {
		t.Fatalf("markPaired: %v", err)
	}
	if NewPairing("tok").open() {
		t.Fatal("paired device must be closed before the reset")
	}
	if err := clearProvisioningState(); err != nil {
		t.Fatalf("clearProvisioningState: %v", err)
	}
	if !NewPairing("tok").open() {
		t.Fatal("factory reset must reopen pairing")
	}
}

// Auto-confirm overrides the marker, for fleets re-enrolled without a reset.
func TestPairAutoConfirmOverridesPaired(t *testing.T) {
	tempState(t)
	if err := markPaired(); err != nil {
		t.Fatalf("markPaired: %v", err)
	}
	t.Setenv("DASHBOARD_ASSISTANT_PAIR_AUTO", "1")
	if !NewPairing("tok").open() {
		t.Fatal("auto-confirm must keep pairing open on a paired device")
	}
}

// withStubRestart swaps the session restart for a counter and shrinks the
// coalescing window, restoring both afterwards.
func withStubRestart(t *testing.T, window time.Duration) *atomic.Int32 {
	t.Helper()
	var calls atomic.Int32
	oldFn, oldWindow := kioskRestartFn, kioskRestartWindow
	kioskRestartFn = func() error { calls.Add(1); return nil }
	kioskRestartWindow = window
	t.Cleanup(func() {
		kioskRestartFn, kioskRestartWindow = oldFn, oldWindow
		kioskRestartMu.Lock()
		lastKioskRestart, kioskRestartQueued = time.Time{}, false
		kioskRestartMu.Unlock()
	})
	kioskRestartMu.Lock()
	lastKioskRestart, kioskRestartQueued = time.Time{}, false
	kioskRestartMu.Unlock()
	return &calls
}

// A burst must collapse, but the last caller must still be honoured: dropping it
// loses the state change that prompted it (this is what left a paired tablet on
// the login screen).
func TestRestartKioskCoalescesInsteadOfDropping(t *testing.T) {
	calls := withStubRestart(t, 100*time.Millisecond)

	for i := 0; i < 5; i++ {
		if err := restartKiosk(); err != nil {
			t.Fatalf("restartKiosk: %v", err)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("immediate restarts = %d, want 1 (the rest must coalesce)", got)
	}

	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("restarts after the window = %d, want 2 (one immediate, one deferred)", got)
	}

	// The deferred pass must not itself re-arm and restart forever.
	time.Sleep(300 * time.Millisecond)
	if got := calls.Load(); got != 2 {
		t.Fatalf("restarts settled at %d, want 2 (the queue must drain, not loop)", got)
	}
}

// Calls spaced beyond the window are unrelated events and each must land.
func TestRestartKioskOutsideWindowRunsImmediately(t *testing.T) {
	calls := withStubRestart(t, 20*time.Millisecond)

	if err := restartKiosk(); err != nil {
		t.Fatalf("restartKiosk: %v", err)
	}
	time.Sleep(60 * time.Millisecond)
	if err := restartKiosk(); err != nil {
		t.Fatalf("restartKiosk: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("spaced restarts = %d, want 2", got)
	}
}

// clearProvisioningState deletes real files. tempState is what keeps a test run
// from wiping a live device's state, and it only works if it redirects *every*
// path that function touches — a mismatch is silent on a dev box, where the real
// paths do not exist, and destructive on a device, where they do. This asserts
// the two lists agree rather than trusting the next person to notice.
func TestTempStateRedirectsEveryClearedPath(t *testing.T) {
	dir := tempState(t)

	// Create each path clearProvisioningState will remove, then check they all
	// landed inside the temp dir.
	for _, p := range provisioningStatePaths() {
		if !strings.HasPrefix(p, dir) {
			t.Errorf("path %q is not redirected by tempState; a test run would delete the real file", p)
			continue
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatalf("seed %s: %v", p, err)
		}
	}
	if err := clearProvisioningState(); err != nil {
		t.Fatalf("clearProvisioningState: %v", err)
	}
	for _, p := range provisioningStatePaths() {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s survived the reset", p)
		}
	}
}
