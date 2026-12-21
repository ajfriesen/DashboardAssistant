package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Screen savers are self-contained HTML pages embedded under web/screensavers/;
// the file name (minus .html) is the name HA shows in its dropdown. Adding one is
// dropping a file there — nothing else needs registering.
const (
	screensaverDir     = "web/screensavers"
	screensaverDefault = "clock"
	// Idle minutes before the saver starts on a device that never set its own.
	screensaverDefaultTimeout = 10
	// Idle timeout ceiling in minutes, mirrored by the HA number entity. 0 = never.
	screensaverMaxTimeout = 240
)

// Screensaver shows a full-screen saver over the kiosk after an idle timeout, or
// on demand from HA. Like Zoom it can't reach the browser itself, so it writes
// "start <name>" / "stop" to a FIFO and an agent in the Sway session opens the
// saver in a browser window of its own (see kiosk.nix, ADR 0022). A window of
// its own, so the dashboard underneath isn't touched and waking doesn't reload
// it. A touch on the saver reaches its page, which stops it on a tap through
// /api/screensaver/stop.
//
// The chosen saver, timeout and brightness are persisted; whether one is
// showing is not — a session restart closes the window, and the agent reports
// "saver off" on start.
type Screensaver struct {
	mu         sync.Mutex
	preview    *doorbellPreview
	weather    *Weather
	weatherAt  time.Time
	active     bool
	name       string
	timeout    int       // minutes; 0 disables the idle trigger
	brightness int       // panel level while a saver shows, 1..100; 0 leaves the brightness alone
	armed      time.Time // idle baseline, reset on stop so a manual stop isn't undone by the next idle tick
	fifo       string
	dimmer     Dimmer
	observer   func()
	extras     map[string]extraSaver // savers from licensed/, set up before use
}

// extraSaver is a saver that does not ship in web/screensavers: one from
// licensed/, offered only while the device is licensed.
type extraSaver struct {
	page      []byte
	available func() bool
}

// AddSaver offers one more saver, while available says so. Called while the
// daemon is set up, before anything reads the list.
func (s *Screensaver) AddSaver(name string, page []byte, available func() bool) {
	if s.extras == nil {
		s.extras = map[string]extraSaver{}
	}
	s.extras[name] = extraSaver{page: page, available: available}
}

// names lists the savers on offer now, sorted.
func (s *Screensaver) names() []string {
	out := screensaverNames()
	for name, e := range s.extras {
		if e.available() {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// Page is a saver's HTML. A licensed saver whose license went is the default
// saver: the agent opens its page again while a saver shows, and it must get
// one that can be tapped away.
func (s *Screensaver) Page(name string) ([]byte, bool) {
	if e, ok := s.extras[name]; ok {
		if e.available() {
			return e.page, true
		}
		name = screensaverDefault
	}
	if !slices.Contains(screensaverNames(), name) {
		return nil, false
	}
	if name == "weather" {
		name = "clock"
	}
	b, err := webFS.ReadFile(screensaverDir + "/" + name + ".html")
	return b, err == nil
}

// Dimmer turns the panel down while a saver shows and back to its normal
// brightness after. The Display is the real one.
type Dimmer interface {
	Dim(pct int) error
	Undim() error
}

type screensaverPrefs struct {
	Name       string `json:"name"`
	Timeout    int    `json:"timeout"`
	Brightness int    `json:"brightness"`
}

// NewScreensaver loads the persisted prefs. The FIFO path can be overridden for
// testing off-device.
func NewScreensaver() *Screensaver {
	fifo := screensaverFifo
	if v := os.Getenv("DASHBOARD_ASSISTANT_SCREENSAVER_FIFO"); v != "" {
		fifo = v
	}
	p := loadScreensaverPrefs()
	return &Screensaver{name: p.Name, timeout: p.Timeout, brightness: p.Brightness, armed: time.Now(), fifo: fifo}
}

// SetDimmer gives the saver the display to dim, set after construction like
// the observer.
func (s *Screensaver) SetDimmer(d Dimmer) {
	s.mu.Lock()
	s.dimmer = d
	s.mu.Unlock()
}

// dim and undim drive the dimmer, best-effort: the saver itself is up or down
// either way, and a display that missed it is corrected by the next change.
// Caller holds the lock.
func (s *Screensaver) dim(pct int) {
	if s.dimmer != nil {
		if err := s.dimmer.Dim(pct); err != nil {
			fmt.Fprintf(os.Stderr, "screensaver: dim: %v\n", err)
		}
	}
}

func (s *Screensaver) undim() {
	if s.dimmer != nil {
		if err := s.dimmer.Undim(); err != nil {
			fmt.Fprintf(os.Stderr, "screensaver: undim: %v\n", err)
		}
	}
}

// SetObserver registers a callback fired (outside the lock) after any change.
func (s *Screensaver) SetObserver(f func()) {
	s.mu.Lock()
	s.observer = f
	s.mu.Unlock()
}

// Options lists the screen savers on offer, sorted.
func (s *Screensaver) Options() []string { return s.names() }

func (s *Screensaver) Active() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

// Name is the chosen saver. One this build does not have is the default; a
// licensed one is kept while its license is away (see Start).
func (s *Screensaver) Name() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, extra := s.extras[s.name]; !extra && !slices.Contains(screensaverNames(), s.name) {
		return screensaverDefault
	}
	return s.name
}

func (s *Screensaver) Timeout() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.timeout
}

func (s *Screensaver) Brightness() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.brightness
}

// Start shows the selected screen saver. Restarting one that is already showing
// is allowed — it is how a changed selection takes effect immediately.
func (s *Screensaver) Start() error {
	s.mu.Lock()
	// A licensed saver whose license went shows the default instead, and comes
	// back with the license: the choice stays. So does a saver that is gone
	// from this build, until another is chosen.
	name := s.name
	if !slices.Contains(s.names(), name) {
		name = screensaverDefault
	}
	if err := s.writeCmd("start " + name); err != nil {
		s.mu.Unlock()
		return err
	}
	s.clearDoorbell()
	s.active = true
	if s.brightness > 0 {
		s.dim(s.brightness)
	}
	obs := s.observer
	s.mu.Unlock()
	if obs != nil {
		obs()
	}
	return nil
}

// Stop hides the screen saver. A no-op when none is showing, so it is safe to
// call on every touch.
func (s *Screensaver) Stop() error { return s.stop("") }

func (s *Screensaver) stop(session string) error {
	s.mu.Lock()
	if session != "" && (s.preview == nil || s.preview.id != session) {
		s.mu.Unlock()
		return nil
	}
	if !s.active {
		s.mu.Unlock()
		return nil
	}
	if err := s.writeCmd("stop"); err != nil {
		s.mu.Unlock()
		return err
	}
	s.clearDoorbell()
	s.active = false
	s.armed = time.Now()
	s.undim()
	obs := s.observer
	s.mu.Unlock()
	if obs != nil {
		obs()
	}
	return nil
}

// Reset tells the in-session agent to drop any saver left over from before a
// daemon restart, and the display to undo its dimming. Best-effort: no session
// yet just means nothing to drop.
func (s *Screensaver) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.writeCmd("stop")
	s.undim()
}

// ReportOff records that the saver is gone without driving the FIFO — the
// session restarted and took it with it.
func (s *Screensaver) ReportOff() {
	s.mu.Lock()
	changed := s.active
	s.clearDoorbell()
	s.active = false
	s.armed = time.Now()
	// Unconditional: the agent reports this on every session start, and a
	// display dimmed by a saver from before a daemon restart is fixed here too.
	s.undim()
	obs := s.observer
	s.mu.Unlock()
	if changed && obs != nil {
		obs()
	}
}

// SetName picks which screen saver to show, and swaps it in if one is up.
func (s *Screensaver) SetName(name string) error {
	if names := s.names(); !slices.Contains(names, name) {
		return fmt.Errorf("unknown screen saver %q; want one of %v", name, names)
	}
	s.mu.Lock()
	s.name = name
	active := s.active
	obs := s.observer
	s.save()
	s.mu.Unlock()
	if active {
		return s.Start()
	}
	if obs != nil {
		obs()
	}
	return nil
}

// SetTimeout sets the idle timeout in minutes (0 = never), clamped to range.
func (s *Screensaver) SetTimeout(minutes int) {
	minutes = max(0, min(minutes, screensaverMaxTimeout))
	s.mu.Lock()
	s.timeout = minutes
	s.armed = time.Now()
	obs := s.observer
	s.save()
	s.mu.Unlock()
	if obs != nil {
		obs()
	}
}

// SetBrightness sets the panel level while a saver shows (0 = leave the
// brightness alone), clamped to range, and applies it at once if one is up.
func (s *Screensaver) SetBrightness(pct int) {
	pct = clampPct(pct)
	s.mu.Lock()
	s.brightness = pct
	if s.active && s.preview == nil {
		if pct > 0 {
			s.dim(pct)
		} else {
			s.undim()
		}
	}
	obs := s.observer
	s.save()
	s.mu.Unlock()
	if obs != nil {
		obs()
	}
}

// Tick starts the screen saver once the kiosk has been idle for the timeout.
// idle is the seconds since the last touch; eligible is false when there is no
// point (the panel is off, or the device isn't showing a dashboard yet).
func (s *Screensaver) Tick(idle int, eligible bool) {
	s.mu.Lock()
	since := int(time.Since(s.armed).Seconds())
	due := eligible && !s.active && s.timeout > 0 && min(idle, since) >= s.timeout*60
	s.mu.Unlock()
	if due {
		if err := s.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "screensaver: %v\n", err)
		}
	}
}

// save persists the prefs; caller holds the lock. Best-effort, like saveZoom.
func (s *Screensaver) save() {
	b, _ := json.Marshal(screensaverPrefs{Name: s.name, Timeout: s.timeout, Brightness: s.brightness})
	tmp := screensaverFile + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o664); err != nil {
		fmt.Fprintf(os.Stderr, "screensaver: save %s: %v\n", screensaverFile, err)
		return
	}
	if err := os.Rename(tmp, screensaverFile); err != nil {
		fmt.Fprintf(os.Stderr, "screensaver: save %s: %v\n", screensaverFile, err)
	}
}

// writeCmd sends one command line to the in-session agent over the FIFO.
// O_NONBLOCK so opening a reader-less FIFO fails with ENXIO instead of blocking.
func (s *Screensaver) writeCmd(line string) error {
	f, err := os.OpenFile(s.fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return fmt.Errorf("screensaver session not ready: %w", err)
	}
	_, werr := f.WriteString(line + "\n")
	f.Close()
	if werr != nil {
		return fmt.Errorf("write screensaver fifo: %w", werr)
	}
	return nil
}

// loadScreensaverPrefs reads the persisted prefs, falling back to the default
// saver and timeout on a missing or bad file. The saver's name is kept as it
// is: the licensed savers are only added later (AddSaver), and Name and Start
// fall back to the default for one that is not there. A stored timeout of 0 is
// kept: that is the user turning it off.
func loadScreensaverPrefs() screensaverPrefs {
	p := screensaverPrefs{Name: screensaverDefault, Timeout: screensaverDefaultTimeout}
	if b, err := os.ReadFile(screensaverFile); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	if p.Name == "" {
		p.Name = screensaverDefault
	}
	p.Timeout = max(0, min(p.Timeout, screensaverMaxTimeout))
	p.Brightness = clampPct(p.Brightness)
	return p
}

func screensaverNames() []string {
	entries, _ := fs.ReadDir(webFS, screensaverDir)
	out := []string{"weather"}
	for _, e := range entries {
		if n, ok := strings.CutSuffix(e.Name(), ".html"); ok {
			out = append(out, n)
		}
	}
	return out
}

// handleScreensaverPage serves /screensaver/<name>: the saver's HTML, fetched by
// the in-session agent (and handy for previewing one in a browser).
func (s *server) handleScreensaverPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/screensaver/doorbell" {
		page, _ := webFS.ReadFile("web/doorbell.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(page)
		return
	}
	page, ok := s.ha.scr.Page(path.Base(r.URL.Path))
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(page)
}

// handleScreensaverStop serves POST /api/screensaver/stop: the saver page asks
// to go away, on a tap or a swipe up from the bottom edge (ADR 0022). Its
// window is there, so it goes even if the daemon has counted the saver off
// already: a window left behind would otherwise cover the screen for good.
func handleScreensaverStop(s *Screensaver) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !s.Active() {
			s.Reset()
		} else if err := s.Stop(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// handleScreensaverScript serves /screensaver.js, the touch handling every
// saver page loads (web/screensaver.js).
func handleScreensaverScript(w http.ResponseWriter, r *http.Request) {
	b, err := webFS.ReadFile("web/screensaver.js")
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	_, _ = w.Write(b)
}

// Weather is refreshed every minute by Home Assistant while weather is selected.
// An empty reading clears the display. Never persist stale conditions.
type Weather struct {
	Condition   string   `json:"condition"`
	Temperature *float64 `json:"temperature"`
	Unit        string   `json:"unit"`
}

func (s *Screensaver) setWeather(w *Weather) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.weather, s.weatherAt = w, time.Now()
}

func (s *Screensaver) handleWeather(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	reading, updated := s.weather, s.weatherAt
	s.mu.Unlock()
	if time.Since(updated) >= 3*time.Minute || reading == nil || reading.Temperature == nil || reading.Unit == "" || reading.Condition == "" {
		reading = nil
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, reading)
}
