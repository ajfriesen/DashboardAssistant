package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// Bluetooth is the Bluetooth proxy app (docs/adr/0025): the device scans for
// Bluetooth Low Energy advertisements with BlueZ and hands each one to Home
// Assistant, which takes the device for one more of its Bluetooth adapters.
// It is off until Home Assistant turns it on, and the adapter is powered only
// while it is on.
//
// The on/off choice is kept in bluetoothFile, like Sendspin's: the root is
// rebuilt on every boot, and BlueZ's own memory of a powered adapter is not
// kept. Reconcile applies it at daemon start.
type Bluetooth struct {
	mu        sync.Mutex
	powerMu   sync.Mutex // one power() at a time, so the last choice is the one the adapter gets
	available bool
	on        bool
	adapter   string // the address of the adapter it scans with, "" when none
	scans     map[*struct{}]context.CancelFunc
	observer  func()
	radio     radio
}

// radio is what the proxy needs from BlueZ. bluez is the real one; the tests
// have their own.
type radio interface {
	// Adapter is the address of the adapter the proxy scans with.
	Adapter() (string, error)
	SetPowered(on bool) error
	// Scan reports advertisements until ctx ends or the adapter goes away.
	Scan(ctx context.Context, send func(Advertisement)) error
}

var errNoAdapter = errors.New("no Bluetooth adapter that can scan for Bluetooth Low Energy")

// Advertisement is one advertisement as Home Assistant's Bluetooth stack
// takes it.
type Advertisement struct {
	Address          string
	RSSI             int16
	Name             string
	ServiceUUIDs     []string
	ManufacturerData map[uint16][]byte
	ServiceData      map[string][]byte
	TxPower          *int16
}

// MarshalJSON sends bytes as hex, and manufacturer data keyed by the company
// id in decimal, as Home Assistant keys it.
func (a Advertisement) MarshalJSON() ([]byte, error) {
	manufacturer := make(map[string]string, len(a.ManufacturerData))
	for id, b := range a.ManufacturerData {
		manufacturer[strconv.Itoa(int(id))] = hex.EncodeToString(b)
	}
	service := make(map[string]string, len(a.ServiceData))
	for uuid, b := range a.ServiceData {
		service[uuid] = hex.EncodeToString(b)
	}
	uuids := a.ServiceUUIDs
	if uuids == nil {
		uuids = []string{}
	}
	return json.Marshal(struct {
		Address          string            `json:"address"`
		RSSI             int16             `json:"rssi"`
		Name             string            `json:"name"`
		ServiceUUIDs     []string          `json:"service_uuids"`
		ManufacturerData map[string]string `json:"manufacturer_data"`
		ServiceData      map[string]string `json:"service_data"`
		TxPower          *int16            `json:"tx_power"`
	}{a.Address, a.RSSI, a.Name, uuids, manufacturer, service, a.TxPower})
}

// bluetoothState is the proxy's slice of the snapshot. Scanning says Home
// Assistant is reading advertisements right now.
type bluetoothState struct {
	On       bool   `json:"on"`
	Adapter  string `json:"adapter"`
	Scanning bool   `json:"scanning"`
}

// NewBluetooth reads whether this build ships the proxy from the environment
// the module sets on the daemon's unit (modules/core/bluetooth.nix).
func NewBluetooth() *Bluetooth {
	return newBluetooth(os.Getenv("DASHBOARD_ASSISTANT_BLUETOOTH") == "1", bluez{})
}

func newBluetooth(available bool, r radio) *Bluetooth {
	b, err := os.ReadFile(bluetoothFile)
	return &Bluetooth{
		available: available,
		on:        err == nil && strings.TrimSpace(string(b)) == "on",
		scans:     map[*struct{}]context.CancelFunc{},
		radio:     r,
	}
}

func (b *Bluetooth) SetObserver(f func()) {
	b.mu.Lock()
	b.observer = f
	b.mu.Unlock()
}

func (b *Bluetooth) Available() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.available
}

func (b *Bluetooth) On() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.on
}

func (b *Bluetooth) Adapter() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.adapter
}

func (b *Bluetooth) State() bluetoothState {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bluetoothState{On: b.on, Adapter: b.adapter, Scanning: len(b.scans) > 0}
}

func (b *Bluetooth) notify() {
	b.mu.Lock()
	obs := b.observer
	b.mu.Unlock()
	if obs != nil {
		obs()
	}
}

// Set turns the proxy on or off and keeps the choice. Without an adapter the
// choice is still kept: one plugged in later is powered at the next Reconcile
// or stream. Off ends every stream.
func (b *Bluetooth) Set(on bool) error {
	if !b.Available() {
		return errors.New("this device has no Bluetooth proxy")
	}
	b.mu.Lock()
	b.on = on
	var stop []context.CancelFunc
	if !on {
		for _, cancel := range b.scans {
			stop = append(stop, cancel)
		}
	}
	b.mu.Unlock()
	for _, cancel := range stop {
		cancel()
	}
	saveBluetooth(on)
	b.power()
	b.notify()
	return nil
}

// Reconcile applies the kept choice to the adapter, at daemon start and
// whenever the adapter may have changed.
func (b *Bluetooth) Reconcile() {
	if !b.Available() {
		return
	}
	b.power()
	b.notify()
}

// power gives the adapter the state the proxy wants, and remembers which
// adapter that is. Errors only log: the rest of the device must not depend on
// its radio.
//
// One at a time: Set, a stream and Reconcile all call it, and BlueZ can take
// seconds to answer. Unserialized, a call that read "on" could land its power
// on after a later off, leaving the radio on with the proxy off.
func (b *Bluetooth) power() {
	b.powerMu.Lock()
	defer b.powerMu.Unlock()
	address, err := b.radio.Adapter()
	if err == nil {
		err = b.radio.SetPowered(b.On())
	}
	if err != nil && !errors.Is(err, errNoAdapter) {
		log.Printf("bluetooth: %v", err)
	}
	b.mu.Lock()
	b.adapter = address
	b.mu.Unlock()
}

func saveBluetooth(on bool) {
	mode := "off"
	if on {
		mode = "on"
	}
	tmp := bluetoothFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(mode+"\n"), 0o664); err != nil {
		log.Printf("bluetooth: save %s: %v", bluetoothFile, err)
		return
	}
	if err := os.Rename(tmp, bluetoothFile); err != nil {
		log.Printf("bluetooth: save %s: %v", bluetoothFile, err)
	}
}

// handleBluetooth turns the proxy on ({"on": true}) or off.
func (h *HAHub) handleBluetooth(w http.ResponseWriter, r *http.Request) {
	if h.bt == nil || !h.bt.Available() {
		http.Error(w, "no Bluetooth proxy on this device", http.StatusNotFound)
		return
	}
	var req struct {
		On bool `json:"on"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if r.TLS == nil {
		http.Error(w, "the Bluetooth proxy is TLS only", http.StatusForbidden)
		return
	}
	if err := h.bt.Set(req.On); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handleAdvertisements streams advertisements as server-sent events while the
// proxy is on. The first event, "adapter", names the adapter's address: Home
// Assistant's id for the scanner. Advertisements say which devices are in the
// house, so the stream is TLS only.
func (h *HAHub) handleAdvertisements(w http.ResponseWriter, r *http.Request) {
	b := h.bt
	if b == nil || !b.Available() {
		http.Error(w, "no Bluetooth proxy on this device", http.StatusNotFound)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	if r.TLS == nil {
		http.Error(w, "the Bluetooth proxy is TLS only", http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	key := &struct{}{}
	b.mu.Lock()
	if !b.on {
		b.mu.Unlock()
		http.Error(w, "the Bluetooth proxy is off", http.StatusConflict)
		return
	}
	b.scans[key] = cancel
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.scans, key)
		b.mu.Unlock()
		b.notify()
	}()

	// The adapter may have come or gone since the last look.
	b.power()
	address := b.Adapter()
	if address == "" {
		http.Error(w, errNoAdapter.Error(), http.StatusServiceUnavailable)
		return
	}
	b.notify()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	rc := http.NewResponseController(w)
	adverts := make(chan Advertisement, 256)
	scanDone := make(chan error, 1)
	go func() {
		scanDone <- b.radio.Scan(ctx, func(a Advertisement) {
			select {
			case adverts <- a:
			default: // Home Assistant is behind; the next one is as good.
			}
		})
	}()

	write := func(event string, v any) bool {
		data, err := json.Marshal(v)
		if err != nil {
			return true
		}
		_ = rc.SetWriteDeadline(time.Now().Add(20 * time.Second))
		if event != "" {
			fmt.Fprintf(w, "event: %s\n", event)
		}
		fmt.Fprintf(w, "data: %s\n\n", data)
		return rc.Flush() == nil
	}
	if !write("adapter", map[string]string{"address": address}) {
		return
	}
	keepAlive := time.NewTicker(25 * time.Second)
	defer keepAlive.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case err := <-scanDone:
			if err != nil {
				log.Printf("bluetooth: scan: %v", err)
			}
			return
		case a := <-adverts:
			if !write("", a) {
				return
			}
		case <-keepAlive.C:
			_ = rc.SetWriteDeadline(time.Now().Add(20 * time.Second))
			fmt.Fprint(w, ": keep-alive\n\n")
			if rc.Flush() != nil {
				return
			}
		}
	}
}

// BlueZ over D-Bus.

const (
	bluezName        = "org.bluez"
	adapterInterface = "org.bluez.Adapter1"
	deviceInterface  = "org.bluez.Device1"
	managerInterface = "org.freedesktop.DBus.ObjectManager"
	propsInterface   = "org.freedesktop.DBus.Properties"
)

type btProps = map[string]dbus.Variant
type btObjects = map[dbus.ObjectPath]map[string]btProps

type bluez struct{}

// pickAdapter is the first adapter, by its hciN name, that can scan for LE:
// one with the central role.
func pickAdapter(objects btObjects) (dbus.ObjectPath, string, error) {
	var paths []dbus.ObjectPath
	for path, ifaces := range objects {
		props, ok := ifaces[adapterInterface]
		if !ok {
			continue
		}
		roles, _ := props["Roles"].Value().([]string)
		if slices.Contains(roles, "central") {
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		return "", "", errNoAdapter
	}
	slices.Sort(paths)
	address, _ := objects[paths[0]][adapterInterface]["Address"].Value().(string)
	return paths[0], address, nil
}

// adapter finds the adapter on a connection. BlueZ not running is no adapter.
func (bluez) adapter(ctx context.Context, conn *dbus.Conn) (dbus.ObjectPath, string, btObjects, error) {
	var objects btObjects
	err := conn.Object(bluezName, "/").CallWithContext(ctx, managerInterface+".GetManagedObjects", 0).Store(&objects)
	if err != nil {
		var dbusErr dbus.Error
		if errors.As(err, &dbusErr) && dbusErr.Name == "org.freedesktop.DBus.Error.ServiceUnknown" {
			return "", "", nil, errNoAdapter
		}
		return "", "", nil, fmt.Errorf("ask BlueZ for its adapters: %w", err)
	}
	path, address, err := pickAdapter(objects)
	return path, address, objects, err
}

func (z bluez) Adapter() (string, error) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return "", err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, address, _, err := z.adapter(ctx, conn)
	return address, err
}

func (z bluez) SetPowered(on bool) error {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	path, _, _, err := z.adapter(ctx, conn)
	if err != nil {
		return err
	}
	call := conn.Object(bluezName, path).CallWithContext(ctx, propsInterface+".Set", 0, adapterInterface, "Powered", dbus.MakeVariant(on))
	if call.Err != nil {
		return fmt.Errorf("power %s %v: %w", path, on, call.Err)
	}
	return nil
}

// Scan runs a discovery session of its own on a connection of its own: BlueZ
// ends the session when the connection closes, without touching anyone
// else's. DuplicateData asks BlueZ to report a device again whenever its
// advertisement changes, not only the first time it is heard.
func (z bluez) Scan(ctx context.Context, send func(Advertisement)) error {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	defer conn.Close()
	signals := make(chan *dbus.Signal, 256)
	conn.Signal(signals)
	for _, opts := range [][]dbus.MatchOption{
		{dbus.WithMatchSender(bluezName), dbus.WithMatchInterface(managerInterface)},
		{dbus.WithMatchSender(bluezName), dbus.WithMatchInterface(propsInterface), dbus.WithMatchMember("PropertiesChanged"), dbus.WithMatchArg(0, deviceInterface)},
	} {
		if err := conn.AddMatchSignalContext(ctx, opts...); err != nil {
			return fmt.Errorf("follow BlueZ: %w", err)
		}
	}
	path, _, objects, err := z.adapter(ctx, conn)
	if err != nil {
		return err
	}
	devices := map[dbus.ObjectPath]btProps{}
	for p, ifaces := range objects {
		if props, ok := ifaces[deviceInterface]; ok {
			devices[p] = props
		}
	}
	adapter := conn.Object(bluezName, path)
	// The filter is load-bearing: bluetoothd drops advertisements without a
	// discoverable flag, which most sensors send, unless discovery is filtered
	// (docs/research/bluetooth-proxy-hardware.md, Q4).
	filter := btProps{"Transport": dbus.MakeVariant("le"), "DuplicateData": dbus.MakeVariant(true)}
	if err := adapter.CallWithContext(ctx, adapterInterface+".SetDiscoveryFilter", 0, filter).Err; err != nil {
		return fmt.Errorf("discovery filter: %w", err)
	}
	if err := adapter.CallWithContext(ctx, adapterInterface+".StartDiscovery", 0).Err; err != nil {
		return fmt.Errorf("start discovery: %w", err)
	}
	check := time.NewTicker(15 * time.Second)
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-check.C:
			// An adapter that is unplugged or powered off ends the scan.
			powered, err := adapter.GetProperty(adapterInterface + ".Powered")
			if err != nil || powered.Value() != true {
				return fmt.Errorf("%s stopped", path)
			}
		case sig, ok := <-signals:
			if !ok {
				return errors.New("lost the system bus")
			}
			if a, ok := bleUpdate(devices, path, sig); ok {
				send(a)
			}
		}
	}
}

// bleUpdate folds one BlueZ signal into what is known about each device and
// says whether it carried an advertisement. BlueZ reports a device once in
// full (InterfacesAdded), then only what changed, so a new RSSI goes out with
// the data heard before.
func bleUpdate(devices map[dbus.ObjectPath]btProps, adapter dbus.ObjectPath, s *dbus.Signal) (Advertisement, bool) {
	var path dbus.ObjectPath
	var changed btProps
	switch s.Name {
	case managerInterface + ".InterfacesAdded":
		var added map[string]btProps
		if dbus.Store(s.Body, &path, &added) != nil {
			return Advertisement{}, false
		}
		changed = added[deviceInterface]
	case managerInterface + ".InterfacesRemoved":
		var names []string
		if dbus.Store(s.Body, &path, &names) == nil && slices.Contains(names, deviceInterface) {
			delete(devices, path)
		}
		return Advertisement{}, false
	case propsInterface + ".PropertiesChanged":
		path = s.Path
		var iface string
		var invalidated []string
		if dbus.Store(s.Body, &iface, &changed, &invalidated) != nil || iface != deviceInterface {
			return Advertisement{}, false
		}
		for _, k := range invalidated {
			delete(devices[path], k)
		}
	default:
		return Advertisement{}, false
	}
	if changed == nil || !strings.HasPrefix(string(path), string(adapter)+"/dev_") {
		return Advertisement{}, false
	}
	p := devices[path]
	if p == nil {
		p = btProps{}
		devices[path] = p
	}
	for k, v := range changed {
		p[k] = v
	}
	_, rssi := changed["RSSI"]
	_, manufacturer := changed["ManufacturerData"]
	_, service := changed["ServiceData"]
	if !rssi && !manufacturer && !service {
		return Advertisement{}, false
	}
	a := Advertisement{ManufacturerData: map[uint16][]byte{}, ServiceData: map[string][]byte{}}
	var ok bool
	if a.Address, ok = p["Address"].Value().(string); !ok {
		return Advertisement{}, false
	}
	if a.RSSI, ok = p["RSSI"].Value().(int16); !ok {
		return Advertisement{}, false
	}
	a.Name, _ = p["Name"].Value().(string)
	a.ServiceUUIDs, _ = p["UUIDs"].Value().([]string)
	if tx, ok := p["TxPower"].Value().(int16); ok {
		a.TxPower = &tx
	}
	if m, ok := p["ManufacturerData"].Value().(map[uint16]dbus.Variant); ok {
		for id, v := range m {
			if b, ok := v.Value().([]byte); ok {
				a.ManufacturerData[id] = b
			}
		}
	}
	if m, ok := p["ServiceData"].Value().(map[string]dbus.Variant); ok {
		for uuid, v := range m {
			if b, ok := v.Value().([]byte); ok {
				a.ServiceData[uuid] = b
			}
		}
	}
	return a, true
}
