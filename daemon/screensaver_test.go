package main

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// newTestScreensaver points the saver at a temp FIFO (held open read-write, like
// the in-session agent does) and a temp prefs file, and returns a reader for the
// commands it sends.
func newTestScreensaver(t *testing.T) (*Screensaver, *bufio.Scanner) {
	t.Helper()
	dir := t.TempDir()
	fifo := filepath.Join(dir, "screensaver.fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(fifo, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })

	old := screensaverFile
	screensaverFile = filepath.Join(dir, "screensaver.json")
	t.Cleanup(func() { screensaverFile = old })
	t.Setenv("DASHBOARD_ASSISTANT_SCREENSAVER_FIFO", fifo)
	return NewScreensaver(), bufio.NewScanner(f)
}

func expectCmd(t *testing.T, sc *bufio.Scanner, want string) {
	t.Helper()
	got := make(chan string, 1)
	go func() {
		if sc.Scan() {
			got <- sc.Text()
		}
		close(got)
	}()
	select {
	case line := <-got:
		if line != want {
			t.Fatalf("command = %q, want %q", line, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("no command, want %q", want)
	}
}

func TestScreensaverDefaults(t *testing.T) {
	s, _ := newTestScreensaver(t)
	if s.Name() != "clock" || s.Timeout() != 10 {
		t.Fatalf("defaults = %q/%d, want clock/10", s.Name(), s.Timeout())
	}
	// Turning it off must survive a restart, not fall back to the default.
	s.SetTimeout(0)
	if p := loadScreensaverPrefs(); p.Timeout != 0 {
		t.Fatalf("persisted timeout = %d, want 0", p.Timeout)
	}
}

func TestScreensaverIdleStartsAndTouchStops(t *testing.T) {
	s, sc := newTestScreensaver(t)
	s.SetTimeout(1)
	s.armed = time.Now().Add(-2 * time.Minute)

	s.Tick(30, true) // touched 30s ago: not idle long enough
	if s.Active() {
		t.Fatal("started before the timeout")
	}
	s.Tick(61, false) // idle, but not eligible (panel off / not READY)
	if s.Active() {
		t.Fatal("started while ineligible")
	}
	s.Tick(61, true)
	if !s.Active() {
		t.Fatal("did not start after the timeout")
	}
	expectCmd(t, sc, "start clock")

	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	expectCmd(t, sc, "stop")
	// A manual stop re-arms the timer, so the next tick doesn't put it straight back.
	s.Tick(600, true)
	if s.Active() {
		t.Fatal("restarted right after a stop")
	}
}

func TestScreensaverPrefsPersistAndValidate(t *testing.T) {
	s, _ := newTestScreensaver(t)
	if err := s.SetName("nope"); err == nil {
		t.Fatal("accepted an unknown screen saver")
	}
	s.SetTimeout(9999)
	if s.Timeout() != screensaverMaxTimeout {
		t.Fatalf("timeout = %d, want clamped to %d", s.Timeout(), screensaverMaxTimeout)
	}
	if p := loadScreensaverPrefs(); p.Timeout != screensaverMaxTimeout || p.Name != "clock" {
		t.Fatalf("persisted = %+v", p)
	}
}

// A restarted daemon starts inactive, so Reset must still send "stop": a saver
// left over in the running session would otherwise never be taken down.
func TestScreensaverResetStopsLeftoverSaver(t *testing.T) {
	s, sc := newTestScreensaver(t)
	s.Reset()
	expectCmd(t, sc, "stop")
	if s.Active() {
		t.Fatal("active after Reset")
	}
}

// With no session reading the FIFO (boot), Reset must not block or panic.
func TestScreensaverResetWithoutSession(t *testing.T) {
	t.Setenv("DASHBOARD_ASSISTANT_SCREENSAVER_FIFO", filepath.Join(t.TempDir(), "missing.fifo"))
	NewScreensaver().Reset()
}

// fakeDimmer records what the screen saver asks of the display.
type fakeDimmer struct{ calls []string }

func (f *fakeDimmer) Dim(pct int) error {
	f.calls = append(f.calls, fmt.Sprintf("dim %d", pct))
	return nil
}
func (f *fakeDimmer) Undim() error { f.calls = append(f.calls, "undim"); return nil }

func expectDims(t *testing.T, f *fakeDimmer, want ...string) {
	t.Helper()
	if !slices.Equal(f.calls, want) {
		t.Fatalf("dimmer got %q, want %q", f.calls, want)
	}
	f.calls = nil
}

// Off by default, so a device updated from a release without it keeps the
// brightness it had while the saver shows.
func TestScreensaverBrightnessOffByDefault(t *testing.T) {
	s, sc := newTestScreensaver(t)
	d := &fakeDimmer{}
	s.SetDimmer(d)
	if s.Brightness() != 0 {
		t.Fatalf("brightness = %d, want 0 (off)", s.Brightness())
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	expectCmd(t, sc, "start clock")
	expectDims(t, d)
}

func TestScreensaverDimsWhileShowing(t *testing.T) {
	s, sc := newTestScreensaver(t)
	d := &fakeDimmer{}
	s.SetDimmer(d)
	s.SetBrightness(15)

	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	expectCmd(t, sc, "start clock")
	expectDims(t, d, "dim 15")

	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	expectCmd(t, sc, "stop")
	expectDims(t, d, "undim")

	// Stop runs on every touch; with no saver up it must leave the display alone.
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	expectDims(t, d)
}

// Changing the level while the saver shows applies it at once, and turning it
// off brings the normal brightness back.
func TestScreensaverBrightnessChangeWhileShowing(t *testing.T) {
	s, sc := newTestScreensaver(t)
	d := &fakeDimmer{}
	s.SetDimmer(d)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	expectCmd(t, sc, "start clock")

	s.SetBrightness(30)
	expectDims(t, d, "dim 30")
	s.SetBrightness(0)
	expectDims(t, d, "undim")

	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	expectCmd(t, sc, "stop")
	expectDims(t, d, "undim")

	// Not showing: only remembered for next time.
	s.SetBrightness(20)
	expectDims(t, d)
}

func TestScreensaverBrightnessPersistsAndClamps(t *testing.T) {
	s, _ := newTestScreensaver(t)
	s.SetBrightness(250)
	if s.Brightness() != 100 {
		t.Fatalf("brightness = %d, want clamped to 100", s.Brightness())
	}
	s.SetBrightness(-5)
	if s.Brightness() != 0 {
		t.Fatalf("brightness = %d, want clamped to 0", s.Brightness())
	}
	s.SetBrightness(12)
	if p := loadScreensaverPrefs(); p.Brightness != 12 || p.Name != "clock" || p.Timeout != 10 {
		t.Fatalf("persisted = %+v", p)
	}
}

// A saver gone without a stop (daemon or session restart) may have left the
// display dimmed, so both paths ask for the normal brightness back.
func TestScreensaverResetAndReportOffUndim(t *testing.T) {
	s, sc := newTestScreensaver(t)
	d := &fakeDimmer{}
	s.SetDimmer(d)
	s.Reset()
	expectCmd(t, sc, "stop")
	expectDims(t, d, "undim")
	s.ReportOff()
	expectDims(t, d, "undim")
}

// The saver is its own window (ADR 0022), so a touch on it reaches its page,
// which pages through photos on a swipe and asks to stop on a tap or a swipe
// up. A touch must count as activity but no longer stop the saver itself.
func TestATouchLeavesTheSaverToItsPage(t *testing.T) {
	s, sc := newTestScreensaver(t)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	expectCmd(t, sc, "start clock")
	act := &Activity{last: time.Now().Add(-time.Hour)}

	handleStateLine("touch", nil, act, s, nil)

	if !s.Active() {
		t.Fatal("a touch stopped the saver")
	}
	if act.SecondsSince() > 1 {
		t.Fatal("a touch did not count as activity")
	}
}

func TestTheSaverPageStopsTheSaver(t *testing.T) {
	s, sc := newTestScreensaver(t)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	expectCmd(t, sc, "start clock")
	h := handleScreensaverStop(s)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/screensaver/stop", nil))
	if rec.Code != http.StatusMethodNotAllowed || !s.Active() {
		t.Fatalf("GET: status %d, active %v; want 405 and still showing", rec.Code, s.Active())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/screensaver/stop", nil))
	if rec.Code != http.StatusNoContent || s.Active() {
		t.Fatalf("POST: status %d, active %v; want 204 and stopped", rec.Code, s.Active())
	}
	expectCmd(t, sc, "stop")
}

// Every saver is a page of its own window, and without the touch script a tap
// on it would do nothing: the daemon no longer stops a saver on a touch.
func TestEverySaverLoadsTheTouchScript(t *testing.T) {
	for _, name := range screensaverNames() {
		b, ok := (&Screensaver{}).Page(name)
		if !ok {
			t.Fatalf("no page for %s", name)
		}
		if !strings.Contains(string(b), `<script src="/screensaver.js"></script>`) {
			t.Errorf("%s does not load /screensaver.js", name)
		}
	}
	rec := httptest.NewRecorder()
	handleScreensaverScript(rec, httptest.NewRequest("GET", "/screensaver.js", nil))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("status %d, content type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Body.String(), "/api/screensaver/stop") {
		t.Error("the script does not stop the saver")
	}
}

// A licensed saver is added after the prefs are read (main calls SetImmich
// after NewScreensaver), so choosing it must survive a restart.
func TestALicensedSaverChoiceSurvivesARestart(t *testing.T) {
	s, sc := newTestScreensaver(t)
	s.AddSaver("immich", []byte("<p>immich</p>"), func() bool { return true })
	if err := s.SetName("immich"); err != nil {
		t.Fatal(err)
	}

	again := NewScreensaver()
	again.AddSaver("immich", []byte("<p>immich</p>"), func() bool { return true })
	if again.Name() != "immich" {
		t.Fatalf("after a restart the saver is %q, want immich", again.Name())
	}
	if err := again.Start(); err != nil {
		t.Fatal(err)
	}
	expectCmd(t, sc, "start immich")
}

// A saver an older build had and this one does not is the default.
func TestASaverThatIsGoneIsTheDefault(t *testing.T) {
	newTestScreensaver(t)
	if err := os.WriteFile(screensaverFile, []byte(`{"name":"gone","timeout":5}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if s := NewScreensaver(); s.Name() != "clock" || s.Timeout() != 5 {
		t.Fatalf("saver %q, timeout %d; want clock and the kept 5", s.Name(), s.Timeout())
	}
}

// The agent may open a licensed saver's page after the license went (it opens
// the window again while a saver shows). It must get a saver that loads the
// touch script, or nothing on screen could stop it.
func TestALicensedSaverWithoutItsLicenseShowsTheDefault(t *testing.T) {
	s, _ := newTestScreensaver(t)
	s.AddSaver("immich", []byte("<p>immich</p>"), func() bool { return false })
	page, ok := s.Page("immich")
	clock, _ := s.Page("clock")
	if !ok || string(page) != string(clock) {
		t.Fatalf("page %q, %v; want the clock's", page, ok)
	}
	if _, ok := s.Page("nope"); ok {
		t.Fatal("a saver that does not exist has a page")
	}
}

// The page asks to stop only while its window shows. A window the daemon has
// already counted off (one left behind) must still go.
func TestTheSaverPageClosesAWindowLeftBehind(t *testing.T) {
	s, sc := newTestScreensaver(t)
	rec := httptest.NewRecorder()
	handleScreensaverStop(s).ServeHTTP(rec, httptest.NewRequest("POST", "/api/screensaver/stop", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status %d, want 204", rec.Code)
	}
	expectCmd(t, sc, "stop")
}

func TestWeatherClock(t *testing.T) {
	s := NewScreensaver()
	if !slices.Contains(s.Options(), "weather") {
		t.Fatal("missing weather style")
	}
	page, ok := s.Page("weather")
	clock, _ := s.Page("clock")
	if !ok || len(page) == 0 || string(page) != string(clock) {
		t.Fatal("weather should use clock page")
	}
	check := func(want string) {
		t.Helper()
		r := httptest.NewRecorder()
		s.handleWeather(r, httptest.NewRequest("GET", "/api/screensaver/weather", nil))
		if got := strings.TrimSpace(r.Body.String()); got != want {
			t.Fatalf("got %s want %s", got, want)
		}
	}
	check("null")
	zero := 0.0
	reading := &Weather{Condition: "snowy", Temperature: &zero, Unit: "°C"}
	s.setWeather(reading)
	check(`{"condition":"snowy","temperature":0,"unit":"°C"}`)
	s.weatherAt = time.Now().Add(-4 * time.Minute)
	check("null")
	s.setWeather(reading)
	s.setWeather(&Weather{})
	check("null")
}
