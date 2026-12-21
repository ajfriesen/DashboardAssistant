package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakeRadio stands in for BlueZ: an adapter that can be powered, and a scan
// that sends whatever the test puts on adverts until it is cancelled.
type fakeRadio struct {
	mu      sync.Mutex
	adapter string
	powered []bool
	adverts chan Advertisement
	scans   int
}

func newFakeRadio() *fakeRadio {
	return &fakeRadio{adapter: "AA:BB:CC:DD:EE:01", adverts: make(chan Advertisement)}
}

func (f *fakeRadio) Adapter() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.adapter == "" {
		return "", errNoAdapter
	}
	return f.adapter, nil
}

func (f *fakeRadio) SetPowered(on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.adapter == "" {
		return errNoAdapter
	}
	f.powered = append(f.powered, on)
	return nil
}

func (f *fakeRadio) Scan(ctx context.Context, send func(Advertisement)) error {
	f.mu.Lock()
	f.scans++
	f.mu.Unlock()
	for {
		select {
		case <-ctx.Done():
			return nil
		case a := <-f.adverts:
			send(a)
		}
	}
}

func (f *fakeRadio) lastPowered() (bool, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.powered) == 0 {
		return false, false
	}
	return f.powered[len(f.powered)-1], true
}

func newTestBluetooth(t *testing.T, available bool) (*Bluetooth, *fakeRadio) {
	t.Helper()
	old := bluetoothFile
	bluetoothFile = t.TempDir() + "/bluetooth"
	t.Cleanup(func() { bluetoothFile = old })
	r := newFakeRadio()
	return newBluetooth(available, r), r
}

func bluetoothHub(t *testing.T, b *Bluetooth) *HAHub {
	v, _, _ := newTestVoice(t)
	h := voiceHub(v)
	h.SetBluetooth(b)
	return h
}

func bluetoothRequest(h *HAHub, method, path, body string, overTLS bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok")
	if overTLS {
		req.TLS = &tls.ConnectionState{}
	}
	rec := httptest.NewRecorder()
	h.routes().ServeHTTP(rec, req)
	return rec
}

func TestTheBluetoothProxyIsOffUntilHomeAssistantTurnsItOn(t *testing.T) {
	b, r := newTestBluetooth(t, true)
	h := bluetoothHub(t, b)
	s := h.snapshot()
	if s.Bluetooth == nil || s.Bluetooth.On {
		t.Fatalf("a new device must not scan: %+v", s.Bluetooth)
	}
	if rec := bluetoothRequest(h, "POST", "/api/ha/bluetooth", `{"on": true}`, false); rec.Code != http.StatusForbidden {
		t.Fatalf("switched over plain HTTP: %d", rec.Code)
	}
	rec := bluetoothRequest(h, "POST", "/api/ha/bluetooth", `{"on": true}`, true)
	if rec.Code != 200 {
		t.Fatalf("turn on: %d %s", rec.Code, rec.Body)
	}
	var snap stateSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil || snap.Bluetooth == nil || !snap.Bluetooth.On || snap.Bluetooth.Adapter != "AA:BB:CC:DD:EE:01" {
		t.Fatalf("answer: %s", rec.Body)
	}
	if on, ok := r.lastPowered(); !ok || !on {
		t.Fatal("the adapter was not powered on")
	}
	if again := newBluetooth(true, r); !again.On() {
		t.Fatal("the choice did not survive a restart")
	}
	bluetoothRequest(h, "POST", "/api/ha/bluetooth", `{"on": false}`, true)
	if on, _ := r.lastPowered(); on {
		t.Fatal("the adapter stayed powered after turning the proxy off")
	}
	if newBluetooth(true, r).On() {
		t.Fatal("off did not survive a restart")
	}
}

func TestADeviceWithoutAnAdapterKeepsTheChoice(t *testing.T) {
	b, r := newTestBluetooth(t, true)
	r.adapter = ""
	h := bluetoothHub(t, b)
	rec := bluetoothRequest(h, "POST", "/api/ha/bluetooth", `{"on": true}`, true)
	if rec.Code != 200 {
		t.Fatalf("turn on without an adapter: %d %s", rec.Code, rec.Body)
	}
	s := h.snapshot()
	if !s.Bluetooth.On || s.Bluetooth.Adapter != "" {
		t.Fatalf("snapshot: %+v", s.Bluetooth)
	}
	// A dongle plugged in later is powered at the next Reconcile.
	r.adapter = "AA:BB:CC:DD:EE:02"
	b.Reconcile()
	if on, ok := r.lastPowered(); !ok || !on {
		t.Fatal("the late adapter was not powered")
	}
	if b.Adapter() != "AA:BB:CC:DD:EE:02" {
		t.Fatalf("adapter: %q", b.Adapter())
	}
}

func TestABuildWithoutTheProxyShowsNoBluetooth(t *testing.T) {
	b, _ := newTestBluetooth(t, false)
	h := bluetoothHub(t, b)
	if s := h.snapshot(); s.Bluetooth != nil {
		t.Fatalf("section on a build without it: %+v", s.Bluetooth)
	}
	for _, c := range []struct{ method, path string }{{"POST", "/api/ha/bluetooth"}, {"GET", "/api/ha/bluetooth/advertisements"}} {
		if rec := bluetoothRequest(h, c.method, c.path, `{"on": true}`, true); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d", c.method, c.path, rec.Code)
		}
	}
}

// streamServer serves the hub over TLS, as the device API does, so the
// advertisement stream can be read as the integration reads it.
func streamServer(t *testing.T, h *HAHub) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(h.routes())
	t.Cleanup(srv.Close)
	return srv
}

func openAdvertisements(t *testing.T, srv *httptest.Server) (*http.Response, *bufio.Reader) {
	t.Helper()
	req, _ := http.NewRequest("GET", srv.URL+"/api/ha/bluetooth/advertisements", nil)
	req.Header.Set("Authorization", "Bearer tok")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp, bufio.NewReader(resp.Body)
}

// nextEvent reads one server-sent event: its name ("" for a plain data
// event) and its data, skipping keep-alive comments.
func nextEvent(t *testing.T, r *bufio.Reader) (string, string) {
	t.Helper()
	var name, data string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("stream ended: %v", err)
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case line == "" && data != "":
			return name, data
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		}
	}
}

func TestTheStreamCarriesAdvertisementsWhileTheProxyIsOn(t *testing.T) {
	b, r := newTestBluetooth(t, true)
	h := bluetoothHub(t, b)
	srv := streamServer(t, h)

	resp, _ := openAdvertisements(t, srv)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("a stream while off: %d", resp.StatusCode)
	}

	if err := b.Set(true); err != nil {
		t.Fatal(err)
	}
	resp, stream := openAdvertisements(t, srv)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	// The scanner's id in Home Assistant is the adapter's address, which the
	// stream names first.
	if name, data := nextEvent(t, stream); name != "adapter" || data != `{"address":"AA:BB:CC:DD:EE:01"}` {
		t.Fatalf("first event %q: %s", name, data)
	}
	waitFor(t, "scanning shows", func() bool { return h.snapshot().Bluetooth.Scanning })

	power := int16(-4)
	r.adverts <- Advertisement{
		Address:          "11:22:33:44:55:66",
		RSSI:             -61,
		Name:             "ATC_1234",
		ServiceUUIDs:     []string{"0000181a-0000-1000-8000-00805f9b34fb"},
		ManufacturerData: map[uint16][]byte{0x004c: {0x02, 0x15}},
		ServiceData:      map[string][]byte{"0000181a-0000-1000-8000-00805f9b34fb": {0x01, 0xff}},
		TxPower:          &power,
	}
	_, data := nextEvent(t, stream)
	var got struct {
		Address          string            `json:"address"`
		RSSI             int               `json:"rssi"`
		Name             string            `json:"name"`
		ServiceUUIDs     []string          `json:"service_uuids"`
		ManufacturerData map[string]string `json:"manufacturer_data"`
		ServiceData      map[string]string `json:"service_data"`
		TxPower          *int              `json:"tx_power"`
	}
	if err := json.Unmarshal([]byte(data), &got); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	// Bytes travel as hex, keyed by the company id in decimal as Home
	// Assistant keys them.
	if got.Address != "11:22:33:44:55:66" || got.RSSI != -61 || got.Name != "ATC_1234" ||
		got.ManufacturerData["76"] != "0215" || got.ServiceData["0000181a-0000-1000-8000-00805f9b34fb"] != "01ff" ||
		got.TxPower == nil || *got.TxPower != -4 || len(got.ServiceUUIDs) != 1 {
		t.Fatalf("advertisement: %s", data)
	}

	// Turning the proxy off ends the stream, and the scan with it.
	if err := b.Set(false); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		for {
			if _, err := stream.ReadString('\n'); err != nil {
				close(done)
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream outlived the proxy")
	}
	waitFor(t, "scanning stops", func() bool { return !h.snapshot().Bluetooth.Scanning })
}

func TestTheStreamNeedsTLSAndAnAdapter(t *testing.T) {
	b, r := newTestBluetooth(t, true)
	h := bluetoothHub(t, b)
	if err := b.Set(true); err != nil {
		t.Fatal(err)
	}
	if rec := bluetoothRequest(h, "GET", "/api/ha/bluetooth/advertisements", "", false); rec.Code != http.StatusForbidden {
		t.Fatalf("plain HTTP stream: %d", rec.Code)
	}
	r.mu.Lock()
	r.adapter = ""
	r.mu.Unlock()
	if rec := bluetoothRequest(h, "GET", "/api/ha/bluetooth/advertisements", "", true); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("stream without an adapter: %d", rec.Code)
	}
}

// BlueZ reports a device once with InterfacesAdded, then only what changed.
func TestBlueZSignalsBecomeAdvertisements(t *testing.T) {
	const adapter = dbus.ObjectPath("/org/bluez/hci0")
	const dev = adapter + "/dev_11_22_33_44_55_66"
	devices := map[dbus.ObjectPath]btProps{}
	added := &dbus.Signal{
		Path: "/",
		Name: managerInterface + ".InterfacesAdded",
		Body: []any{dev, map[string]map[string]dbus.Variant{deviceInterface: {
			"Address":          dbus.MakeVariant("11:22:33:44:55:66"),
			"RSSI":             dbus.MakeVariant(int16(-70)),
			"Name":             dbus.MakeVariant("ATC_1234"),
			"ManufacturerData": dbus.MakeVariant(map[uint16]dbus.Variant{0x004c: dbus.MakeVariant([]byte{2, 21})}),
		}}},
	}
	a, ok := bleUpdate(devices, adapter, added)
	if !ok || a.Address != "11:22:33:44:55:66" || a.RSSI != -70 || a.Name != "ATC_1234" || string(a.ManufacturerData[0x004c]) != "\x02\x15" {
		t.Fatalf("added: %+v %v", a, ok)
	}

	changed := func(props map[string]dbus.Variant, path dbus.ObjectPath) *dbus.Signal {
		return &dbus.Signal{Path: path, Name: "org.freedesktop.DBus.Properties.PropertiesChanged", Body: []any{deviceInterface, props, []string{}}}
	}
	a, ok = bleUpdate(devices, adapter, changed(map[string]dbus.Variant{"RSSI": dbus.MakeVariant(int16(-58))}, dev))
	if !ok || a.RSSI != -58 || a.Name != "ATC_1234" || len(a.ManufacturerData) != 1 {
		t.Fatalf("a new RSSI keeps what BlueZ said before: %+v %v", a, ok)
	}
	a, ok = bleUpdate(devices, adapter, changed(map[string]dbus.Variant{"ServiceData": dbus.MakeVariant(map[string]dbus.Variant{"0000181a-0000-1000-8000-00805f9b34fb": dbus.MakeVariant([]byte{9})})}, dev))
	if !ok || a.ServiceData["0000181a-0000-1000-8000-00805f9b34fb"][0] != 9 {
		t.Fatalf("service data: %+v %v", a, ok)
	}
	if _, ok := bleUpdate(devices, adapter, changed(map[string]dbus.Variant{"Connected": dbus.MakeVariant(false)}, dev)); ok {
		t.Fatal("a change that is no advertisement was sent")
	}
	if _, ok := bleUpdate(devices, adapter, changed(map[string]dbus.Variant{"RSSI": dbus.MakeVariant(int16(-50))}, "/org/bluez/hci1/dev_11_22_33_44_55_66")); ok {
		t.Fatal("another adapter's device was sent")
	}
	removed := &dbus.Signal{Path: "/", Name: managerInterface + ".InterfacesRemoved", Body: []any{dev, []string{deviceInterface}}}
	if _, ok := bleUpdate(devices, adapter, removed); ok || devices[dev] != nil {
		t.Fatal("a removed device was kept")
	}
}

func TestTheFirstAdapterThatCanScanIsUsed(t *testing.T) {
	objects := btObjects{
		"/org/bluez/hci1":                       {adapterInterface: {"Address": dbus.MakeVariant("AA:00:00:00:00:01"), "Roles": dbus.MakeVariant([]string{"central", "peripheral"})}},
		"/org/bluez/hci0":                       {adapterInterface: {"Address": dbus.MakeVariant("AA:00:00:00:00:00"), "Roles": dbus.MakeVariant([]string{"central"})}},
		"/org/bluez/hci0/dev_11_22_33_44_55_66": {deviceInterface: {"Address": dbus.MakeVariant("11:22:33:44:55:66")}},
	}
	path, address, err := pickAdapter(objects)
	if err != nil || path != "/org/bluez/hci0" || address != "AA:00:00:00:00:00" {
		t.Fatalf("%s %s %v", path, address, err)
	}
	// A BR/EDR-only controller has no central role and cannot scan for LE.
	_, _, err = pickAdapter(btObjects{"/org/bluez/hci0": {adapterInterface: {"Address": dbus.MakeVariant("AA:00:00:00:00:00"), "Roles": dbus.MakeVariant([]string{})}}})
	if !errors.Is(err, errNoAdapter) {
		t.Fatalf("an adapter that cannot scan: %v", err)
	}
}

// slowRadio holds every "power on" until it is let go, like BlueZ when it is
// slow to answer, as it was on the bench right after a boot.
type slowRadio struct {
	*fakeRadio
	held    chan struct{}
	release chan struct{}
}

func (s *slowRadio) SetPowered(on bool) error {
	if on {
		s.held <- struct{}{}
		<-s.release
	}
	return s.fakeRadio.SetPowered(on)
}

func TestAPowerOnStillOnItsWayDoesNotUndoAnOff(t *testing.T) {
	old := bluetoothFile
	bluetoothFile = t.TempDir() + "/bluetooth"
	t.Cleanup(func() { bluetoothFile = old })
	r := &slowRadio{fakeRadio: newFakeRadio(), held: make(chan struct{}), release: make(chan struct{})}
	b := newBluetooth(true, r)

	go func() { <-r.held; r.release <- struct{}{} }()
	if err := b.Set(true); err != nil {
		t.Fatal(err)
	}

	// The daemon's second look at the adapter, 30 s after it starts, decides
	// "on" and is still talking to BlueZ when Home Assistant turns the proxy off.
	reconciled := make(chan struct{})
	go func() { b.Reconcile(); close(reconciled) }()
	<-r.held
	off := make(chan struct{})
	go func() { _ = b.Set(false); close(off) }()
	select {
	case <-off:
	case <-time.After(100 * time.Millisecond):
	}
	close(r.release)
	<-reconciled
	<-off

	r.mu.Lock()
	defer r.mu.Unlock()
	if last := r.powered[len(r.powered)-1]; last {
		t.Fatalf("the adapter ended up on after the proxy was turned off: %v", r.powered)
	}
}
