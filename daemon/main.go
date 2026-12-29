// Command dashboard-assistant-api is the management daemon for Dashboard Assistant OS.
//
// It owns first-boot provisioning: it computes the device state (SETUP /
// CONNECTING / RECONNECT / READY) that the Cage/Chromium launcher polls, serves
// the on-screen splash/sponsor pages, and drives NetworkManager over D-Bus to join
// Wi-Fi. Credentials come from a seed file; a device with neither Ethernet nor a
// seed file waits on the splash, which points at the seed-file documentation.
//
// Nothing on the device screen reconfigures the device: the kiosk is a wall panel
// that guests touch. Recovery (rollback, factory reset) runs from Home Assistant,
// behind the device token — see handleRollback and handleReset in ha.go.
package main

import (
	"bufio"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

//go:embed web
var webFS embed.FS

// State is what the kiosk launcher polls to decide which URL to display.
type State string

const (
	StateSetup      State = "SETUP"      // fresh device — show the seed/awaiting-config splash
	StateConnecting State = "CONNECTING" // provisioned but never yet online — first-time connect
	StateReconnect  State = "RECONNECT"  // provisioned, was online, link dropped — reconnecting
	StateReady      State = "READY"      // provisioned and online — show HA
)

type server struct {
	nm    *NetworkManager // nil if no Wi-Fi device / D-Bus unavailable
	ha    *HAHub          // owns the HA API state + SSE subscribers
	pages *Pages          // the pushable page list + current index
}

// deriveState implements the first-boot decision flow.
func (s *server) deriveState() State {
	// Network first: a device that isn't on the network yet can't be shown a
	// dashboard or added to Home Assistant, so offline always shows connect/
	// reconnect — distinguished so a fresh device says "connecting", not the
	// misleading "reconnecting".
	if s.nm == nil || !s.nm.Connected() {
		// deriveState is called from an HTTP handler the splash polls every 5s,
		// so it must stay free of side effects and must never block on a radio
		// operation.
		if WasOnline() {
			return StateReconnect
		}
		return StateConnecting
	}
	// Online but not yet added → the guided "add me in Home Assistant" screen
	// (pairing pushes the login token, and optionally a URL). Once added the
	// device is READY: the kiosk shows the configured dashboard URL, or the
	// built-in default (http://homeassistant:8123/) when none was pushed — a
	// present default never keeps a set-up device stuck on the add screen.
	if !Provisioned() {
		return StateSetup
	}
	return StateReady
}

func main() {
	addr := os.Getenv("DASHBOARD_ASSISTANT_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	if err := ensureStateDir(); err != nil {
		log.Printf("warning: state dir: %v", err)
	}

	nm, err := NewNetworkManager()
	if err != nil {
		// Provisioning is degraded but the daemon still serves state/health.
		log.Printf("warning: NetworkManager unavailable: %v", err)
	}
	disp := NewDisplay()
	pages := NewPages()
	act := NewActivity()
	upd := NewUpdateChecker()
	zoom := NewZoom()
	theme := NewTheme()
	rot := NewRotation()
	snd := NewSendspin()
	hub := NewHAHub(loadAPIToken(), disp, pages, act, upd, zoom, theme, rot, snd)
	hub.SetNetwork(nm)
	scr := NewScreensaver()
	scr.SetDimmer(disp)
	hub.SetScreensaver(scr)
	// A fresh daemon thinks no saver is showing, but a running kiosk session can
	// still have one up from before this restart. Tell the agent to drop it so
	// the two agree; otherwise HA shows "off", taps no longer send "stop" and the
	// bar stays hidden. Fails harmlessly at boot, before the session is up.
	scr.Reset()
	vnc := NewVNC()
	hub.SetVNC(vnc)
	// VNC is never on after a daemon start. A wayvnc a previous daemon started
	// would have no timer and a password nobody can see any more, so stop it.
	vnc.Reset()
	region := NewRegion()
	hub.SetRegion(region)
	hub.SetBar(NewBar())
	hub.SetAudio(NewAudio())
	bt := NewBluetooth()
	hub.SetBluetooth(bt)
	// The adapter forgets it was powered on a reboot, and bluetoothd may come
	// up after the daemon: apply the kept choice now, and again a little later.
	go func() {
		bt.Reconcile()
		time.Sleep(30 * time.Second)
		bt.Reconcile()
	}()
	// The license check: whether this device may use the apps in licensed/.
	// It asks the license server only once a key is set.
	lic := NewLicense()
	voice := NewVoice(lic.Valid)
	hub.SetVoice(voice)
	ic := NewIntercom(lic.Valid)
	hub.SetIntercom(ic)
	hub.SetLicense(lic)
	im := NewImmich(lic.Valid)
	hub.SetImmich(im)
	go lic.Run(context.Background())
	// Its unit has no install target either: apply the kept on/off, then
	// follow the agent's state for as long as the daemon runs.
	go voice.Reconcile()
	go voice.Watch()
	go ic.Reconcile()
	go ic.Watch()
	charge := NewChargeControl("/sys/class/power_supply")
	hub.SetCharge(charge)
	// Some drivers forget the thresholds on every boot (asus-wmi), so the
	// ones Home Assistant set are applied again here. A no-op until it has.
	charge.Restore()
	srv := &server{nm: nm, ha: hub, pages: pages}

	// The Sendspin player's unit has no install target — this daemon owns its
	// on/off state — so the persisted choice has to be applied on every boot.
	// In a goroutine because it talks to systemd over D-Bus and must not delay
	// the listeners below.
	go snd.Reconcile()
	// Same for the timezone: region.json is the one copy, and a factory reset
	// deletes it to put the device back on UTC.
	go region.Reconcile()

	// Home Assistant API: an authenticated LAN listener the first-party HACS
	// integration polls and subscribes to (SSE). Runs on its own port, separate
	// from the loopback :8080 surface below.
	go serveHAAPI(hub)
	// The same API over TLS, on its own port. This is what a current integration
	// connects to; the cleartext listener above stays one release for older ones.
	go serveHAAPITLS(hub)

	// Reverse channel: the in-session agents report the real display power state
	// and touch activity here, keeping HA in sync with changes that never went
	// through an API command (the hub observers broadcast them over SSE).
	go watchDisplayState(disp, act, scr, vnc)

	// Move the kiosk off the "Reconnecting…" splash once the device becomes READY.
	// The launcher only reads state once at session start, so a box that booted
	// offline would otherwise sit on the splash forever after the network returns.
	go watchReadyTransition(srv)

	// Poll the release source for the latest version; the checker fires the hub's
	// observer to push the update state whenever it changes.
	go upd.Run()

	// Refresh the periodic sensors on a ticker: the touch counter (so it climbs
	// while idle; touches reset it to 0 immediately via the observer), memory,
	// disk and host diagnostics — broadcast to SSE subscribers.
	go func() {
		for range time.Tick(10 * time.Second) {
			hub.broadcast()
		}
	}()

	// Idle screen saver: only over a live dashboard with the panel on — never over
	// the setup/reconnect splash, whose instructions it would hide. Never during
	// a VNC session either: input over VNC is not a touch, so the saver would
	// come down on someone working remotely. Nor while the intercom rings or a
	// call is under way: the ring overlay is above the saver, but a saver
	// coming back would dim the screen under it.
	go func() {
		for range time.Tick(5 * time.Second) {
			scr.Tick(act.SecondsSince(), disp.On() && srv.deriveState() == StateReady && !vnc.On() && !ic.Busy())
		}
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeText(w, http.StatusOK, "ok")
	})
	mux.HandleFunc("/api/state", srv.handleState)

	// Waiting splash — loopback only (the kiosk browser is local). Provisioning is
	// seed-only (see /api/import), and there is deliberately no on-screen panel
	// that can re-point or recover the kiosk; that runs from Home Assistant.
	mux.Handle("/waiting", loopbackOnly(http.HandlerFunc(srv.handleWaitingPage)))
	mux.Handle("/waiting/qr.png", loopbackOnly(http.HandlerFunc(srv.handleWaitingQR)))
	// Sponsor splash — reached from the ❤ button on the kiosk bar. Static page
	// (importance of sponsoring + a QR to GitHub Sponsors); loopback only like the
	// rest of the on-device UI.
	mux.Handle("/sponsor", loopbackOnly(http.HandlerFunc(srv.handleSponsorPage)))
	// The words both pages show, in every language they offer (web/i18n.json).
	mux.Handle("/i18n.js", loopbackOnly(http.HandlerFunc(handleI18nScript)))
	// Screen saver pages (web/screensavers/<name>.html), which the in-session
	// screen saver agent opens in a window of their own. Loopback only.
	mux.Handle("/screensaver/", loopbackOnly(http.HandlerFunc(srv.handleScreensaverPage)))
	// The touch handling every saver page loads.
	mux.Handle("/screensaver.js", loopbackOnly(http.HandlerFunc(handleScreensaverScript)))
	// The saver page asks to go away (a tap, or a swipe up from the bottom).
	mux.Handle("/api/doorbell/frame", loopbackOnly(http.HandlerFunc(scr.handleDoorbellFrame)))
	mux.Handle("/api/screensaver/weather", loopbackOnly(http.HandlerFunc(scr.handleWeather)))
	mux.Handle("/api/screensaver/stop", loopbackOnly(handleScreensaverStop(scr)))
	// Photos for the Immich saver's page; the API key stays here.
	mux.Handle("/api/screensaver/immich/photo", loopbackOnly(handleImmichPhoto(im)))
	// Import a seed file (Wi-Fi), fed by the USB and ESP importers. Loopback only.
	mux.Handle("/api/import", loopbackOnly(http.HandlerFunc(srv.handleImport)))
	// Page navigation (waybar Prev/Next buttons). The page list itself is managed
	// through the HA integration (the pages in its options), not the web UI.
	mux.Handle("/api/nav", loopbackOnly(http.HandlerFunc(srv.handleNav)))
	// Read-only device info, shown behind the sponsor page's info button.
	// Carries no secret.
	mux.Handle("/api/info", loopbackOnly(http.HandlerFunc(srv.handleInfo)))

	mux.HandleFunc("/", srv.handleRoot)

	log.Printf("dashboard-assistant-api listening on %s (state=%s)", addr, srv.deriveState())
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

func (s *server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	// Point a human who hits the daemon directly at the waiting splash. Fresh
	// devices are provisioned from a seed file, not an on-screen wizard, so there
	// is nothing interactive to send them to.
	http.Redirect(w, r, "/waiting", http.StatusFound)
}

func (s *server) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"state": string(s.deriveState())})
}

func (s *server) handleWaitingPage(w http.ResponseWriter, r *http.Request) {
	serveEmbedded(w, "web/waiting.html")
}

// seedDocsURL is what the waiting splash's QR code encodes. A device with no
// Ethernet and no seed file cannot get itself online, and the screen is the only
// thing its owner can see, so the one useful thing it can offer is the page that
// explains how to write the seed file.
// The page itself lives in getting-started.md now; /flash/seed/ is kept as a
// redirect to it, because this URL is printed on the screen to be typed in.
const seedDocsURL = "https://dashboardassistant.org/flash/seed/"

// handleWaitingQR renders the seed-file documentation link as a QR code. Encoded
// at runtime rather than shipped as a PNG so the URL lives in exactly one place.
func (s *server) handleWaitingQR(w http.ResponseWriter, r *http.Request) {
	png, err := qrcode.Encode(seedDocsURL, qrcode.Medium, 320)
	if err != nil {
		http.Error(w, "qr encode failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(png)
}

func (s *server) handleSponsorPage(w http.ResponseWriter, r *http.Request) {
	serveEmbedded(w, "web/sponsor.html")
}

// handleI18nScript serves web/i18n.js with the string table from
// web/i18n.json in front of it. One request and no fetch, so a page has its
// words before it first paints rather than flashing English first. The table
// stays JSON so i18n_test.go can check it.
func handleI18nScript(w http.ResponseWriter, r *http.Request) {
	table, err := webFS.ReadFile("web/i18n.json")
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	script, err := webFS.ReadFile("web/i18n.js")
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	_, _ = w.Write([]byte("const STRINGS = "))
	_, _ = w.Write(table)
	_, _ = w.Write([]byte(";\n"))
	_, _ = w.Write(script)
}

func (s *server) handleImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST only"})
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20)) // 1 MiB cap
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "read body"})
		return
	}
	applied, err := s.applyImport(data)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("import applied: %v", applied)
	writeJSON(w, http.StatusOK, map[string]any{"applied": applied})

	// Relaunch the kiosk so it re-reads state (it may be on a new network).
	if len(applied) > 0 {
		go func() {
			if err := restartKiosk(); err != nil {
				log.Printf("restart kiosk: %v", err)
			}
		}()
	}
}

// handleNav cycles or jumps the displayed page. Body: {"dir":"next"|"prev"|"home"}
// for the waybar buttons, {"page":"<label>"} to jump, or {"dir":"start"} from the
// launcher, which opens the returned url itself. POST only.
func (s *server) handleNav(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST only"})
		return
	}
	var req struct {
		Dir  string `json:"dir"`
		Page string `json:"page"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json"})
		return
	}
	switch {
	case req.Page != "":
		s.pages.Select(req.Page)
	case req.Dir == "next":
		s.pages.Next()
	case req.Dir == "prev":
		s.pages.Prev()
	case req.Dir == "home":
		s.pages.Home()
	case req.Dir == "start":
		url := s.pages.Start()
		writeJSON(w, http.StatusOK, map[string]string{"page": s.pages.CurrentLabel(), "url": url})
		return
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "dir must be next/prev/home/start, or give a page"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"page": s.pages.CurrentLabel()})
}

// handleInfo returns read-only device identity + network details. The node id /
// machine id are surfaced here (rather than in the device name) so they're
// discoverable without cluttering the label.
//
// It deliberately carries no secret. It used to return the device API token for
// the old on-screen Config panel, which meant anyone who walked up to the tablet
// could read the bearer token for the :8081 API — factory reset, OS downgrade,
// arbitrary dashboard URLs. The token now only ever leaves via /api/ha/pair. Keep
// it that way: this payload is also served unauthenticated on the LAN listener.
func (s *server) handleInfo(w http.ResponseWriter, r *http.Request) {
	haURL, _ := readHAURL()
	writeJSON(w, http.StatusOK, map[string]string{
		"name":       deviceName(),
		"hostname":   hostname(),
		"mac":        primaryMAC(),
		"ip":         primaryIP(),
		"machine_id": machineID(),
		"node_id":    s.ha.nodeID,
		"model":      readModel(),
		"serial":     readSerial(),
		"version":    installedVersion(),
		"ha_url":     haURL,
		// The API endpoint the Home Assistant integration connects to. The token it
		// needs is handed over by /api/ha/pair, never printed here. TLS: the
		// certificate is self-signed, so a browser will warn — the integration pins
		// its fingerprint instead of validating a chain.
		"api_url": fmt.Sprintf("https://%s:%d", primaryIP(), tlsPort()),
	})
}

// apiPort returns the ":<port>" suffix of the HA API listener, for the api_url
// reported by handleInfo.
func apiPort() string {
	return portOf(envOr("DASHBOARD_ASSISTANT_API_ADDR", ":8081"))
}

// tlsPort is the TLS API port, advertised by /api/ha/identify so the integration
// knows where to go. Bare digits, not ":8443": it is a value in a JSON payload
// here, not an address to bind.
func tlsPort() int {
	p, err := strconv.Atoi(strings.TrimPrefix(portOf(envOr("DASHBOARD_ASSISTANT_API_TLS_ADDR", ":8443")), ":"))
	if err != nil {
		return 8443
	}
	return p
}

func portOf(addr string) string {
	if _, port, err := net.SplitHostPort(addr); err == nil && port != "" {
		return ":" + port
	}
	return addr
}

// watchDisplayState tails the reverse FIFO, reporting each "on"/"off" line the
// in-session agents write into the Display (which broadcasts over SSE). The
// FIFO is opened O_RDWR so the daemon always keeps a writer fd of its own —
// reads then block for data instead of hitting EOF each time a writer closes,
// and writers never get ENXIO for a missing reader. Reopens on any error.
func watchDisplayState(disp *Display, act *Activity, scr *Screensaver, vnc *VNC) {
	for {
		f, err := os.OpenFile(displayStateFifo, os.O_RDWR, 0)
		if err != nil {
			log.Printf("display-state: open %s: %v", displayStateFifo, err)
			time.Sleep(time.Second)
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			handleStateLine(strings.TrimSpace(sc.Text()), disp, act, scr, vnc)
		}
		if err := sc.Err(); err != nil {
			log.Printf("display-state: read %s: %v", displayStateFifo, err)
		}
		f.Close()
		time.Sleep(time.Second)
	}
}

// watchReadyTransition relaunches the kiosk when the device rises into READY from
// any other state — the network came back, or a seed made the config valid. The
// launcher (kiosk.nix) only reads /api/state once at startup and then execs
// Chromium at a fixed URL, so without this a box that booted offline stays on the
// waiting splash even after it reconnects. Restarting re-runs the state-aware
// launcher (which now picks the dashboard) and, with it, a fresh autologin pass.
//
// It fires only on the rising edge into READY, and re-checks after a short settle
// so a flapping link doesn't thrash the session. The initial state is seeded from
// the current value, so a daemon (re)start while already READY doesn't relaunch.
func watchReadyTransition(srv *server) {
	last := srv.deriveState()
	for range time.Tick(3 * time.Second) {
		// Once the link is up, remember it — future offline spells are "reconnecting",
		// not a first-time "connecting". Idempotent after the first write.
		//
		if srv.nm != nil && srv.nm.Connected() {
			markOnline()
		}
		cur := srv.deriveState()
		if cur == StateReady && last != StateReady {
			time.Sleep(2 * time.Second) // let the link settle before disrupting the session
			if srv.deriveState() != StateReady {
				last = cur
				continue
			}
			log.Printf("kiosk: device READY (was %s) — relaunching into the dashboard", last)
			if err := restartKiosk(); err != nil {
				log.Printf("kiosk: restart on ready: %v", err)
			}
		}
		last = cur
	}
}

// handleStateLine applies one line an in-session agent reported.
func handleStateLine(line string, disp *Display, act *Activity, scr *Screensaver, vnc *VNC) {
	switch {
	case line == "on":
		disp.Report(true)
	case line == "off":
		disp.Report(false)
	case line == "touch":
		// Only activity. A touch on a showing saver lands in its window, and
		// its page decides: swipes page through photos, a tap or a swipe up
		// stops it through /api/screensaver/stop (ADR 0022).
		act.Touch()
	case line == "saver off":
		scr.ReportOff()
	case line == "vnc off":
		vnc.ReportOff()
	case strings.HasPrefix(line, "bright "):
		if n, err := strconv.Atoi(strings.TrimSpace(line[len("bright "):])); err == nil {
			disp.ReportBrightness(n)
		}
	}
}

// loopbackOnly rejects requests that did not originate from the local host.
func loopbackOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func serveEmbedded(w http.ResponseWriter, name string) {
	b, err := webFS.ReadFile(name)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeText(w http.ResponseWriter, code int, s string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write([]byte(s))
}
