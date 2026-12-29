package main

import (
	"bufio"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/godbus/dbus/v5"
)

// State directory layout (shared group `dashboard`; daemon writes, kiosk reads).
// The base dir is overridable via DASHBOARD_ASSISTANT_STATE_DIR (defaults to the systemd
// StateDirectory); handy for tests and relocating state.
var stateDir = envOr("DASHBOARD_ASSISTANT_STATE_DIR", "/var/lib/dashboard-assistant")

// Runtime directory, on tmpfs — systemd's RuntimeDirectory= for the daemon unit
// (modules/core/daemon.nix). This is for handoff buffers that are read once and
// have no value across a reboot; putting them in stateDir would wear the flash
// for nothing. Overridable like stateDir, for tests and direct runs.
var runtimeDir = envOr("DASHBOARD_ASSISTANT_RUNTIME_DIR", "/run/dashboard-assistant")

var (
	runtimeEnv   = stateDir + "/runtime.env"
	markerFile   = stateDir + "/provisioned"
	onlineMarker = stateDir + "/online-once"  // set the first time the device is on the network; separates first-connect from a real reconnect
	tokenFile    = stateDir + "/token"        // long-lived HA token for kiosk login injection
	displayFifo  = stateDir + "/display.fifo" // daemon writes on/off; kiosk agent applies via swaymsg
	// Reverse channel: in-session agents write the *actual* power state here and
	// the daemon publishes it, so HA stays in sync with out-of-band changes.
	displayStateFifo = stateDir + "/display-state.fifo"
	apiTokenFile     = stateDir + "/api-token" // device HA API token, generated on first boot
	pairedMarker     = stateDir + "/paired"    // set the first time Home Assistant actually uses the device token; closes the pairing window
	// sha256 of the last seed file the boot importer applied; re-import is gated
	// on this changing. The path is owned by modules/core/configimport.nix and
	// injected via daemon.nix, so the file the importer writes and the file
	// factory reset deletes cannot drift apart; the fallback only covers tests
	// and direct runs.
	seedHashFile   = envOr("DASHBOARD_ASSISTANT_SEED_HASH_FILE", stateDir+"/seed-hash")
	urlsFile       = stateDir + "/urls.json"       // page list (name+url), set from Home Assistant
	navFifo        = stateDir + "/nav.fifo"        // daemon writes a URL; in-session agent navigates Chromium there
	zoomFifo       = stateDir + "/zoom.fifo"       // daemon writes "zoom <pct>"; in-session agent hands it to the zoom extension over CDP
	zoomFile       = stateDir + "/zoom"            // persisted browser zoom percent, restored by the kiosk on launch
	themeFifo      = stateDir + "/theme.fifo"      // daemon writes "theme <dark|light>"; in-session agent flips HA's theme over CDP
	themeFile      = stateDir + "/theme"           // persisted dark/light choice, restored by the kiosk on launch
	rotationFifo   = stateDir + "/rotation.fifo"   // daemon writes "rotate <deg>"; in-session agent applies a Sway output transform
	rotationFile   = stateDir + "/rotation"        // persisted display rotation (degrees), restored by the kiosk on launch
	barFifo        = stateDir + "/bar.fifo"        // daemon writes "restart"; in-session agent relaunches the bar, which reads barHiddenFile
	barHiddenFile  = stateDir + "/bar-hidden"      // present while the bottom button bar is hidden
	screenshotFifo = stateDir + "/screenshot.fifo" // daemon pokes it; the in-session grim agent grabs the whole screen
	// Latest whole-screen JPEG written by the grim agent, read back by the daemon.
	// On tmpfs, NOT in stateDir: the daemon reads each frame once into memory (see
	// ha.go) and never needs it again, while the capture rate is set by a Home
	// Assistant automation rather than by us — one grab per 30s is ~860 MB/day, so
	// on flash this is unbounded wear for a file nothing persists. Must match the
	// path the in-session agent writes (modules/core/kiosk.nix).
	screenshotFile  = runtimeDir + "/screenshot.jpg"
	dmiFile         = stateDir + "/dmi.env"          // hardware serial, written by the daemon's root ExecStartPre (DMI is root-only)
	sendspinFile    = stateDir + "/sendspin"         // persisted on/off for the Sendspin audio player, reapplied to its unit at daemon start
	bluetoothFile   = stateDir + "/bluetooth"        // persisted on/off for the Bluetooth proxy, reapplied to the adapter at daemon start
	tlsCertFile     = stateDir + "/tls-cert.pem"     // self-signed cert for the LAN HA API; the integration pins its fingerprint
	tlsKeyFile      = stateDir + "/tls-key.pem"      // its private key (0600 — nothing else on the device reads this)
	screensaverFifo = stateDir + "/screensaver.fifo" // daemon writes "start <name>"/"stop"; in-session agent overlays the saver over CDP
	screensaverFile = stateDir + "/screensaver.json" // persisted screen saver choice + idle timeout (minutes)
	regionFile      = stateDir + "/region.json"      // timezone + locale from Home Assistant; the kiosk launcher reads the locale
	chargeFile      = stateDir + "/charge.json"      // battery charge thresholds from Home Assistant, applied again at boot (see charge.go)
	// Audio output and input (see audio.go). Both must match modules/core/audio.nix:
	// the agent publishes the sinks and sources to the file and reads
	// "output <name>" / "input <name>" from the FIFO.
	audioDevicesFile = "/run/audio-agent/devices.json"
	audioFifo        = stateDir + "/audio.fifo"

	// The voice assistant's settings (see voice.go): the daemon's copy, and the
	// agent's EnvironmentFile, which must match modules/core/voice.nix.
	voiceFile    = stateDir + "/voice.json"
	voiceEnvFile = stateDir + "/voice.env"
	// The intercom's settings (see intercom.go), the SIP password among them:
	// the daemon's copy, and the agent's EnvironmentFile, which must match
	// licensed/intercom.nix. Both 0600.
	intercomFile    = stateDir + "/intercom.json"
	intercomEnvFile = stateDir + "/intercom.env"
	// The intercom's quick-dial list (ADR 0026): a JSON array of name and
	// number, written for the dialer, which runs as the kiosk user and reads
	// it through the intercom-control group. 0640.
	quickDialFile = stateDir + "/quick-dial.json"
	// The Immich screen saver's server, API key and album (immich.go), 0600.
	immichFile = stateDir + "/immich.json"
	// The license key and the license server's last grant (license.go).
	licenseFile = stateDir + "/license.json"

	// The system's IANA zones, the directory systemd-timedated checks a
	// SetTimezone against (NixOS points it at /etc/zoneinfo). The daemon reads
	// the same directory, so it refuses exactly the zones timedated would.
	// ZONEINFO is Go's own override; the package build points it at tzdata for
	// the tests, which run where /etc/zoneinfo does not exist.
	zoneinfoDir = envOr("ZONEINFO", "/etc/zoneinfo")

	// VNC (see vnc.go). The FIFO and the wayvnc config path must match
	// modules/core/vnc.nix. The config holds the session password, so it lives on
	// tmpfs and is deleted when VNC goes off. The keys are kept, so a VNC client
	// that remembered the server key doesn't warn on every session.
	vncFifo        = stateDir + "/vnc.fifo"      // daemon writes "start"/"stop"; in-session agent runs wayvnc
	vncFile        = stateDir + "/vnc.json"      // persisted auto-close timeout (minutes); on/off is never persisted
	vncConfigFile  = runtimeDir + "/wayvnc.conf" // this session's wayvnc config, password included
	vncRSAKeyFile  = stateDir + "/vnc-rsa-key.pem"
	vncTLSKeyFile  = stateDir + "/vnc-tls-key.pem"
	vncTLSCertFile = stateDir + "/vnc-tls-cert.pem"
)

const sessionUnit = "greetd.service" // the Sway kiosk session; restart relaunches it

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// Provisioned reports whether the device has ever completed setup. Once online,
// it is the sticky bit that separates a never-configured device (SETUP — the
// guided add-to-HA screen) from a configured one (READY). Independent of live
// network state, which deriveState checks first.
func Provisioned() bool {
	_, err := os.Stat(markerFile)
	return err == nil
}

// Paired reports whether Home Assistant has ever used the device API token, and
// so whether the token has already reached the integration. It gates pairing:
// see daemon/pairing.go for why this, and not Provisioned, is the right question.
func Paired() bool {
	_, err := os.Stat(pairedMarker)
	return err == nil
}

func readHAURL() (string, error) {
	f, err := os.Open(runtimeEnv)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "HA_URL=") {
			return strings.Trim(strings.TrimPrefix(line, "HA_URL="), `"'`), nil
		}
	}
	return "", sc.Err()
}

// writeHAURL atomically rewrites runtime.env with HA_URL, where Home Assistant
// lives: the kiosk signs in only on that origin, and it is the first page until
// Home Assistant sends a list (defaultPages).
//
// The kiosk scripts source this file, so the value is single-quoted: a query
// string (`?a=1&b=2`) would otherwise run as shell. checkKioskURL keeps quotes
// and line breaks out, which is what makes the quoting safe.
// Mode 0664 keeps it readable by the shared `dashboard` group (the kiosk user).
func writeHAURL(ha string) error {
	content := fmt.Sprintf("HA_URL='%s'\n", ha)
	tmp := runtimeEnv + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o664); err != nil {
		return err
	}
	return os.Rename(tmp, runtimeEnv)
}

// checkKioskURL accepts an absolute http(s) URL that is safe to single-quote in
// runtime.env: no quote, no whitespace, no control character.
func checkKioskURL(raw string) error {
	if strings.ContainsAny(raw, "'\"\\` \t\r\n") || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return fmt.Errorf("URL %q has a quote, space or control character", raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("URL %q: %w", raw, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("URL %q is not an http(s) URL with a host", raw)
	}
	return nil
}

// parseEnvFile reads a KEY=VALUE file in the systemd EnvironmentFile style: one
// pair per line, `#` comments and blank lines ignored, optional surrounding
// double-quotes stripped. A missing file yields an empty map and no error, so
// callers can treat "not configured yet" the same as "configured empty".
func parseEnvFile(path string) (map[string]string, error) {
	m := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return m, nil
		}
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		m[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
	}
	return m, sc.Err()
}

// writeAtomic writes via a temp file and a rename, so a reader never sees a
// half-written file. Note it does not fsync: a power cut can still leave a
// zero-length file behind, so callers must treat "exists but unparseable" as
// recoverable rather than fatal.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// writeToken atomically stores the long-lived HA access token. Mode 0640: a
// secret, but readable by the shared `dashboard` group (the kiosk that injects
// it), unlike the group-writable runtime.env.
func writeToken(tok string) error {
	return writeAtomic(tokenFile, []byte(tok+"\n"), 0o640)
}

// markProvisioned drops the sticky marker. Also called by the flash-time seed.
func markProvisioned() error {
	return os.WriteFile(markerFile, []byte("1\n"), 0o664)
}

// markPaired records that the device token has been used successfully. Written
// once, from the authenticated API path — never from /api/ha/pair itself, so a
// claim that Home Assistant then fails to act on does not lock the device out.
func markPaired() error {
	return os.WriteFile(pairedMarker, []byte("1\n"), 0o664)
}

// WasOnline reports whether the device has reached the network at least once.
// It separates a fresh, seeded-but-never-online device (which is *connecting*
// for the first time) from a provisioned one that dropped its link (which is
// *reconnecting*), so the waiting splash can say the accurate thing.
func WasOnline() bool {
	_, err := os.Stat(onlineMarker)
	return err == nil
}

// markOnline drops the sticky "has been online" marker, idempotently — cheap to
// call repeatedly since it no-ops once the file exists.
func markOnline() {
	if WasOnline() {
		return
	}
	if err := os.WriteFile(onlineMarker, []byte("1\n"), 0o664); err != nil {
		log.Printf("mark online: %v", err)
	}
}

// clearProvisioningState wipes the device's provisioning + config for a factory
// reset: the HA URL, kiosk login token, provisioned marker, the paired marker,
// the generated device API token (regenerated fresh on the next start), and user
// prefs. Hardware files (dmi.env) and runtime FIFOs are left alone; missing files
// are not an error. The node id (machine-id) is untouched, so Home Assistant sees
// the same device when it is re-added rather than a duplicate.
//
// Dropping the paired marker is what reopens pairing, which is why reset is the
// documented way back for a device that is already in Home Assistant.
// provisioningStatePaths is every file a factory reset removes. Split out so the
// test that guards tempState can assert against the same list.
func provisioningStatePaths() []string {
	return []string{
		markerFile, runtimeEnv, tokenFile, apiTokenFile, pairedMarker,
		onlineMarker, urlsFile, zoomFile, themeFile, rotationFile, barHiddenFile, screensaverFile,
		// The timezone goes back to UTC on the next start (Region.Reconcile).
		regionFile,
		// ChargeControl.Reset has put the battery back to charging fully
		// already; this only makes sure the thresholds are not applied again.
		chargeFile,
		// The recorded seed-file hash goes too, so a reset device re-imports
		// the card it is sitting on instead of ignoring it. Without this a
		// factory reset would appear to work and then come back unprovisioned
		// with no way to re-seed short of editing the YAML on the card.
		seedHashFile,
		// The TLS keypair goes too, for the same reason as the API token: the
		// entry in Home Assistant stops working either way, and a reset device
		// should come back with a fresh identity rather than one an old pin
		// still matches. Regenerated on the next start.
		tlsCertFile, tlsKeyFile,
		// VNC keys and timeout: a reset device gets a fresh VNC identity too.
		vncFile, vncRSAKeyFile, vncTLSKeyFile, vncTLSCertFile,
		// The voice assistant goes back to off: a reset device may be on its
		// way to another home, and its microphone must not come on there.
		voiceFile, voiceEnvFile,
		// The Immich server and its API key belong to this home, not the next.
		immichFile,
		// So do the intercom's SIP account and door code, and a reset device
		// must not answer this home's door station.
		intercomFile, intercomEnvFile, quickDialFile,
		// Not licenseFile: a license is for the device, and goes with it to
		// its next home (docs/adr/0021).
	}
}

func clearProvisioningState() error {
	for _, p := range provisioningStatePaths() {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove %s: %w", filepath.Base(p), err)
		}
	}
	return nil
}

// forgetWifi deletes every saved Wi-Fi profile, so a factory-reset device comes
// back onboardable rather than silently rejoining the network it was reset away
// from. Without it, "reset the tablet, then take it to a different house" quietly
// does not work: the old profile autoconnects, the device never looks stranded,
// and it waits for a seed file or Ethernet instead.
//
// The AP passphrase file is deliberately *not* removed. It may be on a printed
// label or in a photo, and rotating a credential whose only job is to be readable
// off the screen of the device it protects buys nothing.
func forgetWifi(nm *NetworkManager) error {
	if nm == nil {
		return nil
	}
	return nm.ForgetWifiProfiles()
}

var (
	kioskRestartMu     sync.Mutex
	lastKioskRestart   time.Time
	kioskRestartQueued bool

	// Window in which a second restart is folded into the first. A var, not a
	// const, so tests can shrink it.
	kioskRestartWindow = 8 * time.Second

	// The actual session restart, swapped out in tests. Nothing else should call
	// it directly: restartKiosk owns the coalescing.
	kioskRestartFn = restartSessionUnit
)

// restartKiosk restarts the greetd session, coalescing bursts. A single
// provisioning event can trigger two restart paths almost at once: kiosk_login
// (or config import) staging the login, and the READY-transition watcher reacting
// to the same SETUP to READY flip. Restarting twice tears the session down
// mid-autologin, so calls inside the window collapse into one.
//
// It defers rather than drops. Discarding the later call loses whatever state
// change prompted it: a token staged a second after an unrelated restart would
// never reach the session, and the device sits on the login screen until someone
// reboots it. So the last caller in a burst is honoured, just late.
func restartKiosk() error {
	kioskRestartMu.Lock()
	if wait := kioskRestartWindow - time.Since(lastKioskRestart); wait > 0 {
		if kioskRestartQueued {
			kioskRestartMu.Unlock()
			log.Printf("kiosk: restart already queued; coalesced")
			return nil
		}
		kioskRestartQueued = true
		kioskRestartMu.Unlock()
		log.Printf("kiosk: restart deferred %s so it does not land mid-autologin", wait.Round(time.Second))
		// Slack past the window so the retry cannot re-defer on a boundary.
		time.AfterFunc(wait+100*time.Millisecond, func() {
			kioskRestartMu.Lock()
			kioskRestartQueued = false
			kioskRestartMu.Unlock()
			if err := restartKiosk(); err != nil {
				log.Printf("kiosk: deferred restart: %v", err)
			}
		})
		return nil
	}
	lastKioskRestart = time.Now()
	kioskRestartMu.Unlock()
	return kioskRestartFn()
}

// restartSessionUnit restarts greetd over the systemd D-Bus API. A scoped polkit
// rule (see daemon.nix) grants dashboard-assistant rights to manage only this
// unit. Restarting re-runs the state-aware launcher, which re-reads /api/state.
func restartSessionUnit() error {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("connect system bus: %w", err)
	}
	defer conn.Close()

	systemd := conn.Object("org.freedesktop.systemd1", "/org/freedesktop/systemd1")
	var job dbus.ObjectPath
	err = systemd.Call("org.freedesktop.systemd1.Manager.RestartUnit", 0,
		sessionUnit, "replace").Store(&job)
	if err != nil {
		return fmt.Errorf("RestartUnit %s: %w", sessionUnit, err)
	}
	return nil
}

// bootGeneration triggers a rollback+reboot into NixOS generation n by starting
// the templated dashboard-assistant-rollback@<n>.service (which switches the profile, runs the
// generation's switch-to-configuration boot, and reboots — all as root). A
// scoped polkit rule grants dashboard-assistant rights to start just these units. The
// number is validated by the caller and re-checked by the unit's script.
func bootGeneration(n int) error {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("connect system bus: %w", err)
	}
	defer conn.Close()

	unit := fmt.Sprintf("dashboard-assistant-rollback@%d.service", n)
	systemd := conn.Object("org.freedesktop.systemd1", "/org/freedesktop/systemd1")
	var job dbus.ObjectPath
	err = systemd.Call("org.freedesktop.systemd1.Manager.StartUnit", 0, unit, "replace").Store(&job)
	if err != nil {
		return fmt.Errorf("StartUnit %s: %w", unit, err)
	}
	return nil
}

// refPattern bounds the release tag we interpolate into the dashboard-assistant-update@ instance
// name (and, in the unit's script, into the flake ref). Tags are validated here
// and re-validated by the script.
var refPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// startUpdate applies an OS update to release ref (a git tag) by starting the
// templated, root-run dashboard-assistant-update@<ref>.service, which does the flake
// `nixos-rebuild switch`. A scoped polkit rule grants dashboard-assistant rights to
// start just these units.
//
// It watches the start job over D-Bus and calls onDone with the job result once
// the rebuild finishes ("done" on success, e.g. "failed" otherwise). A
// successful switch usually restarts the daemon, so onDone may never fire — the
// fresh process republishes clean state instead; that's expected.
func startUpdate(ref string, onDone func(result string)) error {
	if !refPattern.MatchString(ref) {
		return fmt.Errorf("invalid ref: %q", ref)
	}
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("connect system bus: %w", err)
	}

	systemd := conn.Object("org.freedesktop.systemd1", "/org/freedesktop/systemd1")
	// systemd only emits job/unit signals to clients that have subscribed.
	if call := systemd.Call("org.freedesktop.systemd1.Manager.Subscribe", 0); call.Err != nil {
		conn.Close()
		return fmt.Errorf("subscribe: %w", call.Err)
	}
	if err := conn.AddMatchSignal(
		dbus.WithMatchInterface("org.freedesktop.systemd1.Manager"),
		dbus.WithMatchMember("JobRemoved"),
	); err != nil {
		conn.Close()
		return fmt.Errorf("add match: %w", err)
	}
	ch := make(chan *dbus.Signal, 16)
	conn.Signal(ch)

	unit := fmt.Sprintf("dashboard-assistant-update@%s.service", ref)
	var job dbus.ObjectPath
	if err := systemd.Call("org.freedesktop.systemd1.Manager.StartUnit", 0, unit, "replace").Store(&job); err != nil {
		conn.Close()
		return fmt.Errorf("StartUnit %s: %w", unit, err)
	}

	go func() {
		defer conn.Close()
		// JobRemoved signature: (u id, o job, s unit, s result).
		for sig := range ch {
			if sig.Name != "org.freedesktop.systemd1.Manager.JobRemoved" || len(sig.Body) < 4 {
				continue
			}
			if jobPath, _ := sig.Body[1].(dbus.ObjectPath); jobPath != job {
				continue
			}
			result, _ := sig.Body[3].(string)
			onDone(result)
			return
		}
	}()
	return nil
}

// ensureStateDir makes sure the state directory exists (systemd StateDirectory
// normally handles this; belt-and-suspenders for direct runs).
func ensureStateDir() error {
	return os.MkdirAll(filepath.Dir(runtimeEnv), 0o775)
}
