package main

// Home Assistant integration transport. The daemon exposes the dashboard's
// capabilities (display, pages, zoom, theme, screenshot, power, update) and its
// sensors over an authenticated LAN HTTP API, plus a Server-Sent Events stream
// that pushes a full state snapshot whenever anything changes. The first-party
// HACS custom integration (../integration) polls this API and subscribes to the
// stream; there is no MQTT broker.
//
// The API runs on its own listener (DASHBOARD_ASSISTANT_API_ADDR, default :8081,
// opened on the LAN by modules/core/ha-api.nix). Every request carries a bearer
// token; the primary :8080 surface stays loopback-only. Recovery (rollback,
// factory reset) runs here too, behind the same token: nothing unauthenticated
// on the network can change the device (docs/adr/0014).

import (
	"dashboard-assistant-licensed/immich"
	"dashboard-assistant-licensed/intercom"
	"dashboard-assistant-licensed/license"
	"dashboard-assistant-licensed/voice"

	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// loadAPIToken returns the device's HA API token: the environment
// (DASHBOARD_ASSISTANT_API_TOKEN, from a Nix EnvironmentFile) wins, then the
// state file, which holds the token generated and persisted on first start. Auto-generation makes the device usable out of the
// box: the token never has to be read or typed, it is handed to Home Assistant by
// /api/ha/pair. Nothing on the device displays it (see handleInfo).
func loadAPIToken() string {
	if v := strings.TrimSpace(os.Getenv("DASHBOARD_ASSISTANT_API_TOKEN")); v != "" {
		return v
	}
	if b, err := os.ReadFile(apiTokenFile); err == nil {
		if v := strings.TrimSpace(string(b)); v != "" {
			return v
		}
	}
	tok := randomToken()
	if err := writeAPIToken(tok); err != nil {
		log.Printf("ha: persist api token: %v", err)
	}
	return tok
}

// writeAPIToken atomically stores the API token. Mode 0640: it grants control of
// the device, so it stays a secret readable by the daemon and the shared
// `dashboard` group, like the HA token — not world-readable.
func writeAPIToken(tok string) error {
	tmp := apiTokenFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(tok+"\n"), 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, apiTokenFile)
}

// randomToken returns a 48-hex-char (24-byte) token from a crypto source.
func randomToken() string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// nodeID derives a stable id from the machine-id (falling back to the hostname),
// so a device keeps the same HA device/entities across reboots. It is the HA
// device identifier and the unique_id namespace, as the MQTT node id was.
// Machine-id (not the MAC) so a box with two NICs has one unambiguous identity.
func nodeID() string {
	if b, err := os.ReadFile("/etc/machine-id"); err == nil {
		if id := strings.TrimSpace(string(b)); id != "" {
			return "da_" + id[:min(12, len(id))]
		}
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		return "da_" + h
	}
	return "da"
}

// deviceName is the friendly HA/UI label: "Dashboard Assistant (<mac6>)", or
// plain "Dashboard Assistant" when no MAC is available. The MAC suffix (matching
// the hostname) distinguishes multiple kiosks without exposing the raw node id.
func deviceName() string {
	if s := macSuffix(); s != "" {
		return "Dashboard Assistant (" + s + ")"
	}
	return "Dashboard Assistant"
}

// SetNetwork gives the hub the NetworkManager handle. Passed in after
// construction rather than through NewHAHub, which already takes nine arguments,
// and because a wired-only host legitimately has none.
func (h *HAHub) SetNetwork(nm *NetworkManager) { h.nm = nm }

// SetScreensaver gives the hub the screen saver, set after construction like
// SetNetwork, and wires its observer to the SSE broadcast.
func (h *HAHub) SetScreensaver(s *Screensaver) {
	h.scr = s
	s.SetObserver(func() { h.broadcast() })
}

// SetVNC gives the hub the VNC server, set after construction like
// SetScreensaver, and wires its observer to the SSE broadcast.
func (h *HAHub) SetVNC(v *VNC) {
	h.vnc = v
	v.SetObserver(func() { h.broadcast() })
}

// SetVoice gives the hub the voice assistant, set after construction like
// SetVNC. The display wakes when the assistant starts listening, as it does
// for a VNC session: someone is talking to the device.
// SetBluetooth attaches the Bluetooth proxy app.
func (h *HAHub) SetBluetooth(b *Bluetooth) {
	h.bt = b
	b.SetObserver(func() { h.broadcast() })
}

func (h *HAHub) SetVoice(v *Voice) {
	h.voice = v
	v.SetObserver(func() { h.broadcast() })
	v.SetOnListening(func() {
		if h.disp != nil {
			if err := h.disp.Set(true); err != nil {
				log.Printf("voice: wake display: %v", err)
			}
		}
		if h.scr != nil {
			if err := h.scr.Stop(); err != nil {
				log.Printf("voice: stop screen saver: %v", err)
			}
		}
	})
}

// SetIntercom gives the hub the intercom, set after construction like
// SetVoice. A call coming in, a ring or anyone else's, wakes the display and
// stops the screen saver: someone wants an answer.
func (h *HAHub) SetIntercom(ic *Intercom) {
	h.intercom = ic
	ic.SetObserver(func() { h.broadcast() })
	ic.SetOnIncoming(func() {
		if h.disp != nil {
			if err := h.disp.Set(true); err != nil {
				log.Printf("intercom: wake display: %v", err)
			}
		}
		if h.scr != nil {
			if err := h.scr.Stop(); err != nil {
				log.Printf("intercom: stop screen saver: %v", err)
			}
		}
	})
}

// SetRegion gives the hub the timezone and locale, set after construction like
// SetScreensaver, and wires its observer to the SSE broadcast.
func (h *HAHub) SetRegion(r *Region) {
	h.region = r
	r.SetObserver(func() { h.broadcast() })
}

// SetBar gives the hub the button bar, set after construction like
// SetScreensaver, and wires its observer to the SSE broadcast.
func (h *HAHub) SetBar(b *Bar) {
	h.bar = b
	b.SetObserver(func() { h.broadcast() })
}

// SetAudio gives the hub the audio output and input, set after construction like
// SetScreensaver, and wires its observer to the SSE broadcast.
func (h *HAHub) SetAudio(a *Audio) {
	h.audio = a
	a.SetObserver(func() { h.broadcast() })
}

// SetCharge gives the hub the battery charge thresholds, set after construction
// like SetAudio, and wires its observer to the SSE broadcast.
func (h *HAHub) SetCharge(c *ChargeControl) {
	h.charge = c
	c.SetObserver(func() { h.broadcast() })
}

// stateSnapshot is the full device state the API serves (GET /state) and pushes
// over SSE. It folds in every value the MQTT bridge used to publish as separate
// topics; the integration maps each field to an HA entity.
type stateSnapshot struct {
	Device struct {
		Name     string `json:"name"`
		NodeID   string `json:"node_id"`
		Hostname string `json:"hostname"`
		MAC      string `json:"mac"`
		Model    string `json:"model"`
		Serial   string `json:"serial"`
		Version  string `json:"version"`
	} `json:"device"`
	Display struct {
		On         bool `json:"on"`
		Brightness int  `json:"brightness"`
	} `json:"display"`
	Page struct {
		Current string   `json:"current"`
		Options []string `json:"options"`
		List    []Page   `json:"list"`
	} `json:"page"`
	TouchSeconds int `json:"touch_seconds"`
	Memory       struct {
		TotalMiB int `json:"total_mib"`
		UsedMiB  int `json:"used_mib"`
	} `json:"memory"`
	Swap Swap `json:"swap"`
	Disk struct {
		TotalGiB float64 `json:"total_gib"`
		UsedGiB  float64 `json:"used_gib"`
	} `json:"disk"`
	Generations    int          `json:"generations"`
	Generation     string       `json:"generation"`      // current generation's NixOS label (the tag it was built from)
	GenerationList []Generation `json:"generation_list"` // all bootable generations, newest first
	Update         struct {
		Installed   string        `json:"installed_version"`
		Latest      string        `json:"latest_version"`
		InProgress  bool          `json:"in_progress"`
		URL         string        `json:"release_url,omitempty"`
		Title       string        `json:"title,omitempty"`
		Summary     string        `json:"release_summary,omitempty"`
		Installable bool          `json:"installable"`
		LastError   string        `json:"last_error,omitempty"` // why the last install attempt failed (e.g. the preflight guard's "reflash required")
		Available   []ReleaseInfo `json:"available"`
	} `json:"update"`
	Zoom  int `json:"zoom"`
	Theme struct {
		Dark bool `json:"dark"`
	} `json:"theme"`
	// Absent on builds before the bar could be hidden, which is how the
	// integration knows whether to offer the switch.
	Bar struct {
		Visible bool `json:"visible"`
	} `json:"bar"`
	Rotation struct {
		Current int   `json:"current"`
		Options []int `json:"options"`
	} `json:"rotation"`
	Screensaver struct {
		Active  bool     `json:"active"`
		Current string   `json:"current"`
		Options []string `json:"options"`
		Timeout int      `json:"timeout"` // idle minutes before it starts; 0 = never
		// Panel level while it shows; 0 = leave the brightness alone. The
		// integration offers its number only when the field is there.
		Brightness int `json:"brightness"`
	} `json:"screensaver"`
	// Omitted entirely on builds without the Sendspin player, so the
	// integration creates no audio entity there (same pattern as the
	// Present flags on battery/temperature).
	Sendspin *sendspinState `json:"sendspin,omitempty"`
	// Omitted entirely on builds without the Bluetooth proxy, like Sendspin.
	Bluetooth *bluetoothState `json:"bluetooth,omitempty"`
	// Omitted entirely on builds without VNC, like Sendspin.
	VNC *vncState `json:"vnc,omitempty"`
	// Omitted entirely on builds without the voice assistant, like Sendspin.
	Voice *voice.State `json:"voice,omitempty"`
	// The license check (licensed/license, docs/adr/0021).
	License *license.Status `json:"license,omitempty"`
	// The Immich screen saver (licensed/immich): never the API key.
	Immich *immich.Status `json:"immich,omitempty"`
	// The intercom (licensed/intercom, docs/adr/0023): never the password or
	// the door code. Omitted on builds without it, like Sendspin.
	Intercom *intercom.State `json:"intercom,omitempty"`
	// Omitted on builds without the audio stack, and until the audio agent
	// has listed the devices.
	Audio *AudioState `json:"audio,omitempty"`
	// Absent on builds before it, which is how the integration knows whether
	// it can set them.
	Region RegionPrefs `json:"region"`
	Host   struct {
		IP     string `json:"ip"`
		Uptime int    `json:"uptime"`
		CPU    int    `json:"cpu"`
	} `json:"host"`
	Battery struct {
		Present  bool `json:"present"`
		Level    int  `json:"level"`
		Charging bool `json:"charging"`
		// The charge thresholds as the hardware holds them, each omitted when
		// the battery has none: the integration creates a number per field.
		*ChargeState
	} `json:"battery"`
	Temperature struct {
		Present bool    `json:"present"`
		Celsius float64 `json:"celsius"`
	} `json:"temperature"`
	// Health of the btrfs root filesystem (see btrfs.go). Present=false on
	// non-btrfs roots (legacy ext4 SD cards), same pattern as
	// battery/temperature. OK folds the signals into the one bit HA's
	// problem binary sensor shows; the counters ride along as attributes.
	Btrfs struct {
		Present        bool `json:"present"`
		OK             bool `json:"ok"`
		Readonly       bool `json:"readonly"`
		WriteErrs      int  `json:"write_errs"`
		ReadErrs       int  `json:"read_errs"`
		FlushErrs      int  `json:"flush_errs"`
		CorruptionErrs int  `json:"corruption_errs"`
		GenerationErrs int  `json:"generation_errs"`
		Devices        int  `json:"devices"`
	} `json:"btrfs"`
	Screenshot struct {
		Available bool  `json:"available"`
		UpdatedAt int64 `json:"updated_at,omitempty"`
	} `json:"screenshot"`
}

// sendspinState is the Sendspin player's slice of the snapshot. On is the
// requested state (what the switch shows); State is systemd's live ActiveState,
// so HA can tell "off" from "on but failing to start".
type sendspinState struct {
	On    bool   `json:"on"`
	State string `json:"state,omitempty"`
}

// vncState is VNC's slice of the snapshot. The password is only present while
// VNC is on, and changes every session. ClosesAt is a Unix time, absent when
// VNC is off or never closes by itself.
type vncState struct {
	On       bool   `json:"on"`
	Username string `json:"username"`
	Password string `json:"password,omitempty"`
	Port     int    `json:"port"`
	Timeout  int    `json:"timeout"` // auto-close minutes; 0 = never
	ClosesAt int64  `json:"closes_at,omitempty"`
}

// HAHub owns the capability objects and the live SSE subscribers, and caches the
// latest screenshot. It replaces the MQTT bridge/manager: the same object
// observers that used to trigger MQTT republishes now trigger an SSE broadcast.
type HAHub struct {
	token  string
	nodeID string
	pair   *Pairing // presence-gated, typing-free token hand-off (see pairing.go)

	disp  *Display
	pages *Pages
	act   *Activity
	upd   *UpdateChecker
	zoom  *Zoom
	theme *Theme
	rot   *Rotation
	snd   *Sendspin
	// Set after construction (SetNetwork): factory reset needs to drop saved Wi-Fi
	// profiles, and the two reset paths must not drift apart on that.
	nm       *NetworkManager
	scr      *Screensaver
	vnc      *VNC
	bt       *Bluetooth
	region   *Region
	charge   *ChargeControl
	bar      *Bar
	audio    *Audio
	voice    *Voice
	lic      *License
	immich   *Immich
	intercom *Intercom

	mu   sync.Mutex
	subs map[chan []byte]struct{}

	shotMu sync.Mutex
	shot   []byte
	shotAt time.Time

	// Set once the device token has been used, so the marker is written a single
	// time per boot rather than on every authenticated request.
	pairedNoted atomic.Bool
}

// NewHAHub wires the object observers to broadcast a fresh snapshot to every SSE
// subscriber, keeping HA in sync with both API commands and out-of-band changes
// reported over the reverse channel (display power, touch, brightness).
func NewHAHub(token string, disp *Display, pages *Pages, act *Activity, upd *UpdateChecker, zoom *Zoom, theme *Theme, rot *Rotation, snd *Sendspin) *HAHub {
	h := &HAHub{
		token:  token,
		nodeID: nodeID(),
		pair:   NewPairing(token),
		disp:   disp,
		pages:  pages,
		act:    act,
		upd:    upd,
		zoom:   zoom,
		theme:  theme,
		rot:    rot,
		snd:    snd,
		subs:   map[chan []byte]struct{}{},
	}
	obs := func() { h.broadcast() }
	disp.SetObserver(obs)
	pages.SetObserver(obs)
	act.SetObserver(obs)
	upd.SetObserver(obs)
	zoom.SetObserver(obs)
	theme.SetObserver(obs)
	rot.SetObserver(obs)
	snd.SetObserver(obs)
	return h
}

// Broadcast marshals the current snapshot and pushes it to every subscriber. It
// is also the periodic-telemetry entry point (called on the ticker in main), so
// climbing counters (touch, uptime) and sampled sensors (cpu, memory) refresh.
// Sends are non-blocking: a lagging subscriber simply drops the frame.
func (h *HAHub) broadcast() {
	data, err := json.Marshal(h.snapshot())
	if err != nil {
		log.Printf("ha: marshal snapshot: %v", err)
		return
	}
	h.mu.Lock()
	for ch := range h.subs {
		select {
		case ch <- data:
		default:
		}
	}
	h.mu.Unlock()
}

func (h *HAHub) subscribe() chan []byte {
	ch := make(chan []byte, 4)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *HAHub) unsubscribe(ch chan []byte) {
	h.mu.Lock()
	delete(h.subs, ch)
	h.mu.Unlock()
}

// snapshot reads the current state from every capability object and system probe.
// Battery/temperature carry a Present flag (from the existing readBattery/
// readTemperature ok result) so the integration only creates those entities on
// hardware that has them.
func (h *HAHub) snapshot() stateSnapshot {
	var s stateSnapshot

	s.Device.Name = deviceName()
	s.Device.NodeID = h.nodeID
	s.Device.Hostname = hostname()
	s.Device.MAC = primaryMAC()
	s.Device.Model = readModel()
	s.Device.Serial = readSerial()
	s.Device.Version = installedVersion()

	s.Display.On = h.disp.On()
	s.Display.Brightness = h.disp.Brightness()

	s.Page.Current = h.pages.CurrentLabel()
	s.Page.Options = h.pages.Labels()
	s.Page.List = h.pages.List()

	s.TouchSeconds = h.act.SecondsSince()

	if total, used, err := readMem(); err == nil {
		s.Memory.TotalMiB, s.Memory.UsedMiB = total, used
	}
	s.Swap = readSwap()
	if total, used, err := readDisk(); err == nil {
		s.Disk.TotalGiB, s.Disk.UsedGiB = total, used
	}
	if gens, err := listGenerations(); err == nil {
		s.Generations = len(gens)
		s.GenerationList = gens
		for _, g := range gens {
			if g.Current {
				s.Generation = g.Label
				break
			}
		}
	}

	us := h.upd.State()
	s.Update.Installed = us.Installed
	s.Update.Latest = us.Latest
	s.Update.InProgress = us.InProgress
	s.Update.URL = us.URL
	s.Update.Title = us.Title
	s.Update.Summary = us.Summary
	s.Update.Installable = h.upd.Installable()
	s.Update.LastError = us.LastError
	s.Update.Available = us.Available

	s.Zoom = h.zoom.Level()
	s.Theme.Dark = h.theme.Dark()
	s.Bar.Visible = h.bar.Visible()
	s.Rotation.Current = h.rot.Degrees()
	s.Rotation.Options = h.rot.Options()
	s.Screensaver.Active = h.scr.Active()
	s.Screensaver.Current = h.scr.Name()
	s.Screensaver.Options = h.scr.Options()
	s.Screensaver.Timeout = h.scr.Timeout()
	s.Screensaver.Brightness = h.scr.Brightness()

	if h.snd.Available() {
		s.Sendspin = &sendspinState{On: h.snd.On(), State: h.snd.Actual()}
	}

	if h.bt != nil && h.bt.Available() {
		bs := h.bt.State()
		s.Bluetooth = &bs
	}
	s.VNC = h.vncSnapshot()
	if h.lic != nil {
		ls := h.lic.Status()
		s.License = &ls
	}
	if h.immich != nil {
		is := h.immich.Status()
		s.Immich = &is
	}
	if h.voice != nil && h.voice.Available() {
		vs := h.voice.Snapshot()
		s.Voice = &vs
	}
	if h.intercom != nil && h.intercom.Available() {
		is := h.intercom.Snapshot()
		s.Intercom = &is
	}
	s.Audio = h.audio.State()
	s.Region = h.region.Prefs()

	s.Host.IP = primaryIP()
	if up, err := readUptime(); err == nil {
		s.Host.Uptime = up
	}
	if pct, err := cpu.Usage(); err == nil {
		s.Host.CPU = pct
	}

	if pct, charging, ok := readBattery(); ok {
		s.Battery.Present = true
		s.Battery.Level = pct
		s.Battery.Charging = charging
		if h.charge != nil {
			s.Battery.ChargeState = h.charge.State()
		}
	}
	if c, ok := readTemperature(); ok {
		s.Temperature.Present = true
		s.Temperature.Celsius = c
	}
	if b, ok := readBtrfsHealth(); ok {
		s.Btrfs.Present = true
		s.Btrfs.Readonly = b.Readonly
		s.Btrfs.WriteErrs = b.WriteErrs
		s.Btrfs.ReadErrs = b.ReadErrs
		s.Btrfs.FlushErrs = b.FlushErrs
		s.Btrfs.CorruptionErrs = b.CorruptionErrs
		s.Btrfs.GenerationErrs = b.GenerationErrs
		s.Btrfs.Devices = b.Devices
		s.Btrfs.OK = !b.Readonly &&
			b.WriteErrs+b.ReadErrs+b.FlushErrs+b.CorruptionErrs+b.GenerationErrs == 0
	}

	h.shotMu.Lock()
	if len(h.shot) > 0 {
		s.Screenshot.Available = true
		s.Screenshot.UpdatedAt = h.shotAt.Unix()
	}
	h.shotMu.Unlock()

	return s
}

// routes builds the authenticated API mux served on the LAN listener.
// vncSnapshot is the snapshot's vnc section, nil on a build without VNC.
func (h *HAHub) vncSnapshot() *vncState {
	if h.vnc == nil || !h.vnc.Available() {
		return nil
	}
	s := &vncState{
		On:       h.vnc.On(),
		Username: vncUsername,
		Password: h.vnc.Password(),
		Port:     h.vnc.Port(),
		Timeout:  h.vnc.Timeout(),
	}
	if at := h.vnc.ClosesAt(); !at.IsZero() {
		s.ClosesAt = at.Unix()
	}
	return s
}

func (h *HAHub) routes() http.Handler {
	mux := http.NewServeMux()
	// Unauthenticated on purpose: the gate is the pairing window, not a token the
	// caller does not have yet. Safe because it answers only on the owner's LAN,
	// and because a device pairs once — see handlePair.
	mux.HandleFunc("/api/ha/pair", h.handlePair)
	// Unauthenticated, side-effect free: the stable identity the config flow keys
	// zeroconf discovery on, so one device is one Home Assistant entry.
	mux.HandleFunc("/api/ha/identify", h.handleIdentify)
	mux.HandleFunc("/api/ha/info", h.auth(h.handleInfo))
	mux.HandleFunc("/api/ha/kiosk_login", h.auth(h.handleKioskLogin))
	mux.HandleFunc("/api/ha/state", h.auth(h.handleStateSnapshot))
	mux.HandleFunc("/api/ha/events", h.auth(h.handleEvents))
	mux.HandleFunc("/api/ha/display", h.auth(h.handleDisplay))
	mux.HandleFunc("/api/ha/page", h.auth(h.handlePage))
	mux.HandleFunc("/api/ha/pages", h.auth(h.handlePages))
	mux.HandleFunc("/api/ha/reload", h.auth(h.handleReload))
	mux.HandleFunc("/api/ha/zoom", h.auth(h.handleZoom))
	mux.HandleFunc("/api/ha/theme", h.auth(h.handleTheme))
	mux.HandleFunc("/api/ha/rotation", h.auth(h.handleRotation))
	mux.HandleFunc("/api/ha/bar", h.auth(h.handleBar))
	mux.HandleFunc("/api/ha/battery", h.auth(h.handleBattery))
	mux.HandleFunc("/api/ha/doorbell", h.auth(h.handleDoorbell))
	mux.HandleFunc("/api/ha/screensaver", h.auth(h.handleScreensaver))
	mux.HandleFunc("/api/ha/sendspin", h.auth(h.handleSendspin))
	mux.HandleFunc("/api/ha/bluetooth", h.auth(h.handleBluetooth))
	mux.HandleFunc("/api/ha/bluetooth/advertisements", h.auth(h.handleAdvertisements))
	mux.HandleFunc("/api/ha/audio", h.auth(h.handleAudio))
	mux.HandleFunc("/api/ha/vnc", h.auth(h.handleVNC))
	mux.HandleFunc("/api/ha/voice", h.auth(h.handleVoice))
	mux.HandleFunc("/api/ha/intercom", h.auth(h.handleIntercom))
	mux.HandleFunc("/api/ha/intercom/call", h.auth(h.handleIntercomCall))
	mux.HandleFunc("/api/ha/license", h.auth(h.handleLicense))
	mux.HandleFunc("/api/ha/immich", h.auth(h.handleImmich))
	mux.HandleFunc("/api/ha/immich/albums", h.auth(h.handleImmichAlbums))
	mux.HandleFunc("/api/ha/region", h.auth(h.handleRegion))
	mux.HandleFunc("/api/ha/power", h.auth(h.handlePower))
	mux.HandleFunc("/api/ha/reset", h.auth(h.handleReset))
	mux.HandleFunc("/api/ha/rollback", h.auth(h.handleRollback))
	mux.HandleFunc("/api/ha/update", h.auth(h.handleUpdate))
	mux.HandleFunc("/api/ha/install_version", h.auth(h.handleInstallVersion))
	mux.HandleFunc("/api/ha/check_updates", h.auth(h.handleCheckUpdates))
	mux.HandleFunc("/api/ha/screenshot", h.auth(h.handleScreenshot))
	mux.HandleFunc("/api/ha/screenshot.jpg", h.auth(h.handleScreenshotImage))
	return mux
}

// serveHAAPI runs the LAN HA API listener. Mirrors serveDiag: its own address,
// its own mux, separate from the loopback :8080 surface.
func serveHAAPI(hub *HAHub) {
	addr := envOr("DASHBOARD_ASSISTANT_API_ADDR", ":8081")
	log.Printf("ha api listening on %s (node %s)", addr, hub.nodeID)
	if err := http.ListenAndServe(addr, hub.routes()); err != nil {
		log.Printf("ha api server error: %v", err)
	}
}

// serveHAAPITLS runs the same API over TLS. This is the listener the integration
// uses; the cleartext one above stays for one release so an integration that
// predates TLS keeps working, and /api/ha/identify advertises this port so a
// current integration knows to come here instead.
//
// A failure here is loud. If the keypair cannot be loaded this port is simply
// dead, and the integration reports "cannot connect" — which would send someone
// hunting a network fault rather than reading the journal.
func serveHAAPITLS(hub *HAHub) {
	addr := envOr("DASHBOARD_ASSISTANT_API_TLS_ADDR", ":8443")
	certPEM, keyPEM, err := ensureTLSKeypair()
	if err != nil {
		log.Printf("ERROR: ha api TLS disabled, no usable keypair: %v", err)
		return
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		log.Printf("ERROR: ha api TLS disabled, keypair rejected: %v", err)
		return
	}

	srv := &http.Server{
		Addr:    addr,
		Handler: hub.routes(),
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
			// Stay on HTTP/1.1. ListenAndServeTLS would otherwise negotiate h2,
			// which changes the wire behaviour of the SSE stream for no gain here.
			NextProtos: []string{"http/1.1"},
		},
		// Deliberately no WriteTimeout: /api/ha/events is a long-lived SSE stream
		// and any write deadline would cut it.
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("ha api (tls) listening on %s, cert %s", addr, certFingerprintHex(cert))
	if err := srv.ListenAndServeTLS("", ""); err != nil {
		log.Printf("ERROR: ha api TLS server stopped: %v", err)
	}
}

// certFingerprintHex is the SHA-256 of the DER leaf certificate — the same value
// the integration pins. Logged at startup so a pin mismatch can be diagnosed
// from the device side without extra tooling.
func certFingerprintHex(cert tls.Certificate) string {
	if len(cert.Certificate) == 0 {
		return "unknown"
	}
	sum := sha256.Sum256(cert.Certificate[0])
	return hex.EncodeToString(sum[:])
}

// auth gates a handler behind the bearer token, compared in constant time.
func (h *HAHub) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		const prefix = "Bearer "
		got := r.Header.Get("Authorization")
		if !strings.HasPrefix(got, prefix) ||
			subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(got, prefix)), []byte(h.token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		// A valid token proves the pairing actually landed, which is the moment to
		// shut the window — not the claim itself, which may never be acted on.
		h.notePaired()
		next(w, r)
	}
}

// handlePair hands the API token to Home Assistant without anyone reading or
// typing it. It is deliberately unauthenticated — the caller does not yet have a
// token; the gate is the pairing window, which is open until the token has been
// used once (or always, when the build auto-confirms for a fleet). Outside the
// window it reveals nothing.
//
// Claiming does not itself close the window; using the token does. See Pairing.
func (h *HAHub) handlePair(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	tok, ok := h.pair.Claim()
	if !ok {
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error": "already paired with Home Assistant; factory-reset it from Home Assistant, or reflash it, to pair again",
		})
		return
	}
	log.Printf("ha: handing device token to a pairing client")
	writeJSON(w, http.StatusOK, map[string]any{
		"token":   tok,
		"node_id": h.nodeID,
		"name":    deviceName(),
	})
}

// notePaired records the first successful use of the device token, which is what
// closes the pairing window. Idempotent and cheap: the atomic keeps it to one
// write per boot, and the marker file is the durable record across reboots.
func (h *HAHub) notePaired() {
	if h.pairedNoted.Swap(true) || Paired() {
		return
	}
	if err := markPaired(); err != nil {
		log.Printf("ha: mark paired: %v", err)
	}
}

// handleKioskLogin stages a Home Assistant login for the kiosk so no one has to
// type credentials on the device. The integration creates a dedicated HA user
// and a long-lived token, then posts it here; the daemon persists the token (and
// the URLs, if given) and relaunches the kiosk, whose autologin injector signs
// the browser in on the next start. Authenticated with the device token like
// every other command.
//
// ha_url is where Home Assistant lives: the kiosk signs in only on its origin.
// Where the kiosk starts is not part of the login: it is the first page.
func (h *HAHub) handleKioskLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
		HAURL string `json:"ha_url"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Token) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "token required"})
		return
	}
	haURL := strings.TrimSpace(req.HAURL)
	if haURL != "" {
		if err := checkKioskURL(haURL); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}

	applied := []string{"token"}
	if err := writeToken(req.Token); err != nil {
		writeErr(w, err)
		return
	}
	// The URL is optional — without it the kiosk keeps the one it has, or its
	// built-in default. Store it when given.
	if haURL != "" {
		if err := writeHAURL(haURL); err != nil {
			writeErr(w, err)
			return
		}
		// Before the relaunch below asks the daemon where to start.
		h.pages.HAURLChanged()
		applied = append(applied, "ha_url")
	}
	// Being handed a login means Home Assistant has added this device, so mark it
	// provisioned — it leaves the add screen for the dashboard even if no URL was
	// pushed (the kiosk then uses the default).
	if err := markProvisioned(); err != nil {
		writeErr(w, err)
		return
	}

	log.Printf("ha: kiosk login staged (%v); relaunching kiosk", applied)
	// Relaunch so the autologin injector picks up the freshly staged token. Async:
	// tearing down the session can outlive this request.
	go func() {
		if err := restartKiosk(); err != nil {
			log.Printf("ha: restart kiosk after login: %v", err)
		}
	}()
	writeJSON(w, http.StatusOK, map[string]any{"applied": applied})
}

// handleIdentify returns the device's stable identity for zeroconf de-dup. It is
// unauthenticated and side-effect free, exposing only the node id and friendly
// name (both already implied by the mDNS advertisement) — no secrets. The config
// flow calls it during discovery so every address the device is found at maps to
// one entry, and a later DHCP address change updates that entry instead of adding
// a duplicate.
//
// It also advertises the TLS port, because this is the only unauthenticated call
// the integration makes before it has a token — /api/ha/info could not do the job,
// being behind auth. Deliberately NOT the certificate fingerprint: this response
// travels in cleartext, so a fingerprint published here would carry an assurance
// it cannot actually make. The integration takes the pin from the TLS handshake.
func (h *HAHub) handleIdentify(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"node_id":  h.nodeID,
		"name":     deviceName(),
		"tls_port": tlsPort(),
		"version":  installedVersion(),
	})
}

// handleInfo returns device identity + capabilities. The config flow calls it to
// validate the token and derive the HA device unique id (node_id).
func (h *HAHub) handleInfo(w http.ResponseWriter, r *http.Request) {
	_, _, hasBattery := readBattery()
	_, hasTemp := readTemperature()
	_, hasBtrfs := readBtrfsHealth()
	writeJSON(w, http.StatusOK, map[string]any{
		"name":                deviceName(),
		"node_id":             h.nodeID,
		"hostname":            hostname(),
		"mac":                 primaryMAC(),
		"model":               readModel(),
		"serial":              readSerial(),
		"version":             installedVersion(),
		"installable":         h.upd.Installable(),
		"has_battery":         hasBattery,
		"has_temperature":     hasTemp,
		"has_btrfs":           hasBtrfs,
		"has_sendspin":        h.snd.Available(),
		"has_bluetooth_proxy": h.bt != nil && h.bt.Available(),
		"has_vnc":             h.vnc != nil && h.vnc.Available(),
		"has_voice":           h.voice != nil && h.voice.Available(),
		"has_intercom":        h.intercom != nil && h.intercom.Available(),
		// The first page is the device's home: it starts there and the Home
		// button goes there. Before, both used the kiosk login's ha_url, so the
		// integration keeps sending a home in it to a device without this.
		"home_is_first_page": true,
		// POST /api/ha/reload exists: the integration offers its button, and
		// reloads by itself when the device's user becomes an admin.
		"can_reload": true,
	})
}

// handleReload reloads the page the kiosk browser is on (Pages.Reload).
func (h *HAHub) handleReload(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	if err := h.pages.Reload(); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "reloading"})
}

func (h *HAHub) handleStateSnapshot(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handleEvents streams state snapshots as SSE: the current state on connect, then
// a fresh snapshot on every change (and on the telemetry ticker). Keep-alive
// comments hold the connection open through idle periods.
func (h *HAHub) handleEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := h.subscribe()
	defer h.unsubscribe(ch)

	if data, err := json.Marshal(h.snapshot()); err == nil {
		writeSSE(w, data)
		fl.Flush()
	}

	ka := time.NewTicker(25 * time.Second)
	defer ka.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case data := <-ch:
			writeSSE(w, data)
			fl.Flush()
		case <-ka.C:
			io.WriteString(w, ": keep-alive\n\n")
			fl.Flush()
		}
	}
}

func writeSSE(w io.Writer, data []byte) {
	io.WriteString(w, "data: ")
	w.Write(data)
	io.WriteString(w, "\n\n")
}

// handleDisplay drives the display light: on/off and/or brightness (0..100).
// Brightness is applied first and implies power-on, matching HA's light: turning
// on with a brightness sends both.
func (h *HAHub) handleDisplay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		On         *bool `json:"on"`
		Brightness *int  `json:"brightness"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Brightness != nil {
		if !h.disp.On() {
			if err := h.disp.Set(true); err != nil {
				log.Printf("ha: display power-on for brightness: %v", err)
			}
		}
		if err := h.disp.SetBrightness(*req.Brightness); err != nil {
			writeErr(w, err)
			return
		}
	}
	if req.On != nil {
		if err := h.disp.Set(*req.On); err != nil {
			writeErr(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handlePage jumps to a page by label ({"select": "..."}) or cycles
// ({"dir": "next"|"prev"}).
func (h *HAHub) handlePage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Select string `json:"select"`
		Dir    string `json:"dir"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	// A page pushed while a saver shows is meant to be seen, so the saver goes
	// (bar back, HA told).
	if err := h.scr.Stop(); err != nil {
		log.Printf("ha: stop screensaver for page change: %v", err)
	}
	switch {
	case req.Select != "":
		h.pages.Select(req.Select)
	case req.Dir == "next":
		h.pages.Next()
	case req.Dir == "prev":
		h.pages.Prev()
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "select or dir (next/prev) required"})
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handlePages replaces the page list ({"pages": [{"name", "url"}, ...]}), which
// Home Assistant edits in the integration's options. It does not navigate:
// editing the list should not move the display.
func (h *HAHub) handlePages(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Pages []Page `json:"pages"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := h.pages.Replace(req.Pages); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handleRegion sets the timezone and locale ({"timezone": "Europe/Berlin",
// "locale": "de-DE"}), which Home Assistant sends from its own settings. A
// timezone or locale the device does not recognise is refused with 400.
func (h *HAHub) handleRegion(w http.ResponseWriter, r *http.Request) {
	var req RegionPrefs
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := h.region.Set(req); err != nil {
		if errors.Is(err, errBadRegion) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handleZoom sets an absolute browser zoom percent (clamped to 25..400 by Set).
func (h *HAHub) handleZoom(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Percent int `json:"percent"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := h.zoom.Set(req.Percent); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handleTheme switches the browser between dark (true) and light (false).
func (h *HAHub) handleTheme(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Dark bool `json:"dark"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := h.theme.Set(req.Dark); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handleSendspin starts ({"on": true}) or stops the Sendspin audio player. A
// device built without the player answers 404 rather than pretending to have
// one — the integration never creates the entity in that case anyway, so this
// only bites a hand-rolled request.
func (h *HAHub) handleSendspin(w http.ResponseWriter, r *http.Request) {
	if !h.snd.Available() {
		http.Error(w, "sendspin player not available", http.StatusNotFound)
		return
	}
	var req struct {
		On bool `json:"on"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := h.snd.Set(req.On); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handleAudio makes one of the listed sinks the device's audio output
// ({"output": "<node name>"}) and/or one of the listed sources its audio input
// ({"input": "<node name>"}). A device the agent did not list on that side is
// a client error, and nothing is changed.
func (h *HAHub) handleAudio(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Output *string `json:"output"`
		Input  *string `json:"input"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	picks := []struct {
		kind string
		name *string
	}{{"output", req.Output}, {"input", req.Input}}
	given := false
	for _, p := range picks {
		if p.name == nil {
			continue
		}
		given = true
		if !h.audio.Has(p.kind, *p.name) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no audio " + p.kind + " named " + strconv.Quote(*p.name)})
			return
		}
	}
	if !given {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "give an output, an input, or both"})
		return
	}
	for _, p := range picks {
		if p.name == nil {
			continue
		}
		if err := h.audio.Set(p.kind, *p.name); err != nil {
			writeErr(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handleVNC sets the auto-close timeout in minutes ({"timeout": 15}, 0 = never)
// and/or switches VNC on or off ({"on": true}), in that order. Switching on also
// wakes the panel and dismisses the screen saver: wayvnc shows what the screen
// shows, and a dark panel would give the viewer nothing to work with.
func (h *HAHub) handleVNC(w http.ResponseWriter, r *http.Request) {
	if h.vnc == nil || !h.vnc.Available() {
		http.Error(w, "vnc not available", http.StatusNotFound)
		return
	}
	var req struct {
		On      *bool `json:"on"`
		Timeout *int  `json:"timeout"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Timeout != nil {
		h.vnc.SetTimeout(*req.Timeout)
	}
	if req.On != nil {
		if err := h.vnc.Set(*req.On); err != nil {
			writeErr(w, err)
			return
		}
		if *req.On {
			if h.disp != nil {
				if err := h.disp.Set(true); err != nil {
					log.Printf("vnc: wake display: %v", err)
				}
			}
			if h.scr != nil {
				if err := h.scr.Stop(); err != nil {
					log.Printf("vnc: stop screen saver: %v", err)
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handleRotation sets the display orientation in degrees ({"degrees": 0|90|180|
// 270}). An unsupported angle is a client error; a session-not-ready failure from
// Set (the kiosk isn't up yet) is a server error, mirroring handleZoom — the
// persisted angle is still restored on the next launch.
func (h *HAHub) handleRotation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Degrees int `json:"degrees"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if !validRotation(req.Degrees) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "degrees must be one of 0, 90, 180, 270"})
		return
	}
	if err := h.rot.Set(req.Degrees); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handleBar shows ({"visible": true}) or hides the bottom button bar. A
// session-not-ready failure is a server error, like handleRotation.
func (h *HAHub) handleBar(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Visible bool `json:"visible"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := h.bar.Set(req.Visible); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handleBattery sets the charge thresholds in percent: {"charge_start": 40}
// (charging begins below it) and/or {"charge_end": 80} (it stops there). The
// snapshot it answers with carries what the hardware accepted, which a driver
// may have adjusted. 404 on a device whose battery has no thresholds.
func (h *HAHub) handleBattery(w http.ResponseWriter, r *http.Request) {
	if h.charge == nil || h.charge.State() == nil {
		http.NotFound(w, r)
		return
	}
	var req struct {
		Start *int `json:"charge_start"`
		End   *int `json:"charge_end"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := h.charge.Set(req.Start, req.End); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handleScreensaver picks the saver ({"name": "clock"}), sets the idle timeout in
// minutes ({"timeout": 10}, 0 = never), the panel level while it shows
// ({"brightness": 10}, 0 = leave it alone) and/or starts or stops it now
// ({"active": true}). Any combination; applied in that order, so one request can
// pick a saver and show it.
func (h *HAHub) handleScreensaver(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Weather    *Weather `json:"weather"`
		Name       *string  `json:"name"`
		Timeout    *int     `json:"timeout"`
		Brightness *int     `json:"brightness"`
		Active     *bool    `json:"active"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Name != nil {
		if err := h.scr.SetName(*req.Name); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	if req.Timeout != nil {
		h.scr.SetTimeout(*req.Timeout)
	}
	if req.Brightness != nil {
		h.scr.SetBrightness(*req.Brightness)
	}
	if req.Weather != nil {
		h.scr.setWeather(req.Weather)
	}
	if req.Active != nil {
		var err error
		if *req.Active {
			err = h.scr.Start()
		} else {
			err = h.scr.Stop()
		}
		if err != nil {
			writeErr(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handlePower reboots or shuts the device down. Fire-and-forget: a successful
// call tears the daemon down with the system, so we answer optimistically.
func (h *HAHub) handlePower(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	var err error
	switch req.Action {
	case "reboot":
		log.Printf("ha: reboot requested")
		err = systemReboot()
	case "shutdown":
		log.Printf("ha: shutdown requested")
		err = systemPowerOff()
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "action must be reboot or shutdown"})
		return
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": req.Action})
}

// handleReset factory-resets the device: it clears the provisioning + config
// state (HA URL, kiosk login token, device API token, prefs) and reboots, so the
// box comes back on the waiting splash ready to be added again. Because the
// API token is regenerated on the next boot, Home Assistant's current entry stops
// working — remove it and re-add (re-pair) the device. The node id is preserved,
// so it re-adds as the same device, not a duplicate.
func (h *HAHub) handleReset(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	if err := h.factoryReset(); err != nil {
		writeErr(w, err)
		return
	}
	log.Printf("ha: factory reset — provisioning cleared, rebooting")
	writeJSON(w, http.StatusOK, map[string]string{"status": "resetting"})
	// Reboot after the response flushes so the caller gets its 200 before the box
	// goes down; the fresh boot regenerates the API token and waits for a network.
	go func() {
		time.Sleep(time.Second)
		if err := systemReboot(); err != nil {
			log.Printf("ha: reboot after reset: %v", err)
		}
	}()
}

// factoryReset is the reset without the reboot: what goes, and what is put
// back as it was.
func (h *HAHub) factoryReset() error {
	// Before the state goes: back to charging fully, which a ThinkPad's
	// controller would otherwise not do with nothing left to change it.
	if h.charge != nil {
		h.charge.Reset()
	}
	// And before its files go: the intercom stops and keeps nothing more, so
	// a ring before the reboot cannot write this home's account back.
	if h.intercom != nil {
		h.intercom.Forget()
	}
	if err := clearProvisioningState(); err != nil {
		return err
	}
	if err := forgetWifi(h.nm); err != nil {
		log.Printf("ha: factory reset — could not forget Wi-Fi profiles: %v", err)
	}
	return nil
}

// handleRollback boots an earlier generation: it switches the system profile and
// reboots, via the privileged dashboard-assistant-rollback@ unit. POST
// {"generation": N}. The generation is validated here and again inside the root
// unit script (modules/core/daemon.nix) — keep both.
func (h *HAHub) handleRollback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Generation int `json:"generation"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if !generationExists(req.Generation) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no such generation"})
		return
	}
	if req.Generation == currentGeneration() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "already the current generation"})
		return
	}
	if err := bootGeneration(req.Generation); err != nil {
		writeErr(w, err)
		return
	}
	log.Printf("ha: rollback — booting generation %d", req.Generation)
	writeJSON(w, http.StatusOK, map[string]any{"status": "rebooting", "generation": req.Generation})
}

// handleUpdate applies the latest release (reuses the update state machine). It
// marks the entity in-progress, starts the privileged unit, and refreshes state
// from the job result over the SSE broadcast.
func (h *HAHub) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	tag, ok := h.upd.InstallTarget()
	if !ok {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no newer release available"})
		return
	}

	if !h.upd.BeginInstall() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "an update is already being installed"})
		return
	}
	h.broadcast()
	log.Printf("ha: installing update %s", tag)

	err := startUpdate(tag, func(result string) {
		h.upd.FinishInstall(tag, result)
		if result != "done" {
			log.Printf("ha: update %s did not complete: %s", tag, result)
		}
		h.broadcast()
	})
	if err != nil {
		h.upd.SetInstalling(false)
		h.broadcast()
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "installing", "target": tag})
}

// handleInstallVersion switches the device to a specific released tag chosen from
// the version picker — any discovered release, newer or older (a downgrade),
// stable or prerelease. It gates on the known release set (so a rebuild only ever
// targets a real, discovered tag) and then drives the same privileged rebuild as
// handleUpdate.
func (h *HAHub) handleInstallVersion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tag string `json:"tag"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if !h.upd.Installable() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "this image cannot apply updates"})
		return
	}
	tag := strings.TrimSpace(req.Tag)
	if !h.upd.HasVersion(tag) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown release tag"})
		return
	}

	if !h.upd.BeginInstall() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "an update is already being installed"})
		return
	}
	h.broadcast()
	log.Printf("ha: installing version %s", tag)

	err := startUpdate(tag, func(result string) {
		h.upd.FinishInstall(tag, result)
		if result != "done" {
			log.Printf("ha: install %s did not complete: %s", tag, result)
		}
		h.broadcast()
	})
	if err != nil {
		h.upd.SetInstalling(false)
		h.broadcast()
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "installing", "target": tag})
}

// handleCheckUpdates re-polls the release source right away instead of waiting
// for the next scheduled tick — e.g. straight after publishing a release. A
// changed release set broadcasts over SSE via the checker's observer as usual;
// the response carries the post-check versions so a plain curl caller sees the
// outcome without also watching the event stream.
func (h *HAHub) handleCheckUpdates(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	h.upd.CheckNow()
	us := h.upd.State()
	writeJSON(w, http.StatusOK, map[string]string{
		"installed_version": us.Installed,
		"latest_version":    us.Latest,
	})
}

// handleScreenshot grabs the whole kiosk screen (in-session grim) and caches the
// JPEG, which the image entity then fetches from screenshot.jpg.
func (h *HAHub) handleScreenshot(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	img, err := captureScreenshot(ctx)
	if err != nil {
		writeErr(w, err)
		return
	}
	h.shotMu.Lock()
	h.shot = img
	h.shotAt = time.Now()
	h.shotMu.Unlock()
	h.broadcast()
	writeJSON(w, http.StatusOK, map[string]any{"available": true, "bytes": len(img)})
}

// handleScreenshotImage serves the most recent captured JPEG.
func (h *HAHub) handleScreenshotImage(w http.ResponseWriter, r *http.Request) {
	h.shotMu.Lock()
	img := h.shot
	at := h.shotAt
	h.shotMu.Unlock()
	if len(img) == 0 {
		http.Error(w, "no screenshot yet", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Last-Modified", at.UTC().Format(http.TimeFormat))
	_, _ = w.Write(img)
}

// requirePost rejects non-POST requests with 405.
func requirePost(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST only"})
		return false
	}
	return true
}

// decodeJSON enforces POST and decodes the JSON body into v, writing the error
// response itself and returning false on any failure.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if !requirePost(w, r) {
		return false
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json"})
		return false
	}
	return true
}

func writeErr(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
}
