// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

package license

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
)

var t0 = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

// server stands in for the license server: it grants the keys it knows, for
// 30 days, signed with both its private keys.
type server struct {
	t     *testing.T
	priv  ed25519.PrivateKey
	pub   ed25519.PublicKey
	mpriv *mldsa65.PrivateKey
	mpub  *mldsa65.PublicKey
	srv   *httptest.Server

	mu       sync.Mutex
	keys     map[string]bool // the keys it grants
	down     bool
	requests []request
	device   string // when set, the grant names this device instead
	now      time.Time
	noMLDSA  bool // leave the ML-DSA signature out
	trial    bool // grant as a trial
}

func newServer(t *testing.T) *server {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	mpub, mpriv, err := mldsa65.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &server{t: t, priv: priv, pub: pub, mpriv: mpriv, mpub: mpub, keys: map[string]bool{}, now: t0}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.down {
		http.Error(w, "down", http.StatusBadGateway)
		return
	}
	var req request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.requests = append(s.requests, req)
	if !s.keys[req.Key] {
		http.Error(w, "unknown license key", http.StatusNotFound)
		return
	}
	device := req.Device
	if s.device != "" {
		device = s.device
	}
	g := Grant{Key: req.Key, Device: device, Trial: s.trial, IssuedAt: s.now, ValidUntil: s.now.Add(30 * 24 * time.Hour)}
	payload, _ := json.Marshal(g)
	resp := response{
		Grant:            base64.StdEncoding.EncodeToString(payload),
		SignatureEd25519: base64.StdEncoding.EncodeToString(ed25519.Sign(s.priv, payload)),
	}
	if !s.noMLDSA {
		sig := make([]byte, mldsa65.SignatureSize)
		if err := mldsa65.SignTo(s.mpriv, payload, nil, false, sig); err != nil {
			s.t.Error(err)
		}
		resp.SignatureMLDSA65 = base64.StdEncoding.EncodeToString(sig)
	}
	json.NewEncoder(w).Encode(resp)
}

func (s *server) set(f func(s *server)) {
	s.mu.Lock()
	f(s)
	s.mu.Unlock()
}

func (s *server) sent() []request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]request(nil), s.requests...)
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

const machineID = "4f1c0a6be2d84a0c9a3b7e2f5d6c8a91"

// newLicense is a License for this test's server, with its state in dir.
func newLicense(t *testing.T, s *server, dir string, c *clock) *License {
	t.Helper()
	return New(Config{
		Server:     s.srv.URL,
		Ed25519Key: s.pub,
		MLDSA65Key: s.mpub,
		MachineID:  machineID,
		StateFile:  filepath.Join(dir, "license.json"),
		Client:     s.srv.Client(),
		Now:        c.Now,
	})
}

func TestNothingIsLicensedWithoutAKey(t *testing.T) {
	s := newServer(t)
	l := newLicense(t, s, t.TempDir(), &clock{now: t0})
	if l.Valid() {
		t.Fatal("the device is licensed without a key")
	}
	if err := l.Check(context.Background()); err != nil {
		t.Fatalf("check without a key: %v", err)
	}
	if n := len(s.sent()); n != 0 {
		t.Fatalf("asked the server %d times without a key; a device without a key never calls out", n)
	}
}

func TestTheGrantIsKeptAcrossARestart(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	dir := t.TempDir()
	c := &clock{now: t0}
	if err := newLicense(t, s, dir, c).SetKey(context.Background(), "DA-1234"); err != nil {
		t.Fatal(err)
	}
	s.set(func(s *server) { s.down = true })
	l := newLicense(t, s, dir, c)
	if !l.Valid() {
		t.Fatal("the grant was lost across a restart")
	}
}

func TestTheDeviceIsNotSentItsMachineID(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	l := newLicense(t, s, t.TempDir(), &clock{now: t0})
	if err := l.SetKey(context.Background(), "DA-1234"); err != nil {
		t.Fatal(err)
	}
	req := s.sent()[0]
	if req.Device == "" || strings.Contains(req.Device, machineID) {
		t.Fatalf("device id %q: want a stable id derived from the machine-id, not the machine-id", req.Device)
	}
}

func TestAnUnknownKeyIsRefusedWithTheServersReason(t *testing.T) {
	s := newServer(t)
	l := newLicense(t, s, t.TempDir(), &clock{now: t0})
	err := l.SetKey(context.Background(), "DA-nope")
	if err == nil || !strings.Contains(err.Error(), "unknown license key") {
		t.Fatalf("err = %v, want the server's reason", err)
	}
	if l.Valid() {
		t.Fatal("the device is licensed with an unknown key")
	}
}

func TestAGrantNotSignedByTheLicenseServerIsRefused(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	_, other, _ := ed25519.GenerateKey(nil)
	s.priv = other // someone else's server answering
	l := newLicense(t, s, t.TempDir(), &clock{now: t0})
	if err := l.SetKey(context.Background(), "DA-1234"); err == nil {
		t.Fatal("a grant with the wrong signature was taken")
	}
	if l.Valid() {
		t.Fatal("the device is licensed by a grant with the wrong signature")
	}
}

func TestAGrantForAnotherDeviceIsRefused(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	s.device = "some-other-device"
	l := newLicense(t, s, t.TempDir(), &clock{now: t0})
	if err := l.SetKey(context.Background(), "DA-1234"); err == nil {
		t.Fatal("a grant for another device was taken")
	}
	if l.Valid() {
		t.Fatal("the device is licensed by a grant for another device")
	}
}

func TestAGrantCopiedFromAnotherDeviceIsRefused(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	dir := t.TempDir()
	c := &clock{now: t0}
	if err := newLicense(t, s, dir, c).SetKey(context.Background(), "DA-1234"); err != nil {
		t.Fatal(err)
	}
	l := New(Config{
		Server: s.srv.URL, Ed25519Key: s.pub, MLDSA65Key: s.mpub, MachineID: "another-machine",
		StateFile: filepath.Join(dir, "license.json"), Client: s.srv.Client(), Now: c.Now,
	})
	if l.Valid() {
		t.Fatal("a license file copied to another device licenses it")
	}
}

func TestTheGrantHoldsWhileTheServerIsUnreachableUntilItRunsOut(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	c := &clock{now: t0}
	l := newLicense(t, s, t.TempDir(), c)
	if err := l.SetKey(context.Background(), "DA-1234"); err != nil {
		t.Fatal(err)
	}
	s.set(func(s *server) { s.down = true })
	c.add(29 * 24 * time.Hour)
	if err := l.Check(context.Background()); err == nil {
		t.Fatal("check against a server that is down did not fail")
	}
	if !l.Valid() {
		t.Fatal("the license went while the grant is still valid, because the server was down")
	}
	c.add(2 * 24 * time.Hour)
	if l.Valid() {
		t.Fatal("the device is still licensed after the grant ran out")
	}
}

func TestARenewedGrantExtendsTheLicense(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	c := &clock{now: t0}
	l := newLicense(t, s, t.TempDir(), c)
	if err := l.SetKey(context.Background(), "DA-1234"); err != nil {
		t.Fatal(err)
	}
	c.add(20 * 24 * time.Hour)
	s.set(func(s *server) { s.now = c.Now() })
	if err := l.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	c.add(20 * 24 * time.Hour)
	if !l.Valid() {
		t.Fatal("the renewed grant did not extend the license")
	}
}

func TestAKeyTheServerNoLongerKnowsLosesTheLicense(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	l := newLicense(t, s, t.TempDir(), &clock{now: t0})
	if err := l.SetKey(context.Background(), "DA-1234"); err != nil {
		t.Fatal(err)
	}
	s.set(func(s *server) { delete(s.keys, "DA-1234") })
	if err := l.Check(context.Background()); err == nil {
		t.Fatal("check of a deleted key did not fail")
	}
	if l.Valid() {
		t.Fatal("the device is still licensed after the server stopped knowing the key")
	}
}

func TestRemovingTheKeyRemovesTheLicense(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	dir := t.TempDir()
	c := &clock{now: t0}
	l := newLicense(t, s, dir, c)
	if err := l.SetKey(context.Background(), "DA-1234"); err != nil {
		t.Fatal(err)
	}
	if err := l.SetKey(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if l.Valid() || newLicense(t, s, dir, c).Valid() {
		t.Fatal("the device is still licensed after the key was removed")
	}
}

func TestTheStatusNeverShowsTheWholeKey(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234-5678-9ABC"] = true
	l := newLicense(t, s, t.TempDir(), &clock{now: t0})
	if err := l.SetKey(context.Background(), "DA-1234-5678-9ABC"); err != nil {
		t.Fatal(err)
	}
	st := l.Status()
	b, _ := json.Marshal(st)
	if strings.Contains(string(b), "DA-1234-5678-9ABC") {
		t.Fatalf("status shows the whole key: %s", b)
	}
	if !st.KeySet || !st.Licensed || !st.ValidUntil.Equal(t0.Add(30*24*time.Hour)) {
		t.Fatalf("status = %+v", st)
	}
}

func TestAChangeIsReported(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	l := newLicense(t, s, t.TempDir(), &clock{now: t0})
	changed := 0
	l.SetObserver(func() { changed++ })
	if err := l.SetKey(context.Background(), "DA-1234"); err != nil {
		t.Fatal(err)
	}
	if changed == 0 {
		t.Fatal("setting the key was not reported")
	}
}

func TestTheStateFileIsNotReadableByOthers(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	dir := t.TempDir()
	l := newLicense(t, s, dir, &clock{now: t0})
	if err := l.SetKey(context.Background(), "DA-1234"); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, "license.json"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		t.Fatalf("license.json is %v; the key is a secret", fi.Mode().Perm())
	}
}

func TestAGrantWithoutTheMLDSASignatureIsRefused(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	s.noMLDSA = true
	l := newLicense(t, s, t.TempDir(), &clock{now: t0})
	if err := l.SetKey(context.Background(), "DA-1234"); err == nil || l.Valid() {
		t.Fatalf("a grant with only the Ed25519 signature was taken (err %v)", err)
	}
}

func TestAGrantWithSomeoneElsesMLDSASignatureIsRefused(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	_, other, _ := mldsa65.GenerateKey(nil)
	s.mpriv = other
	l := newLicense(t, s, t.TempDir(), &clock{now: t0})
	if err := l.SetKey(context.Background(), "DA-1234"); err == nil || l.Valid() {
		t.Fatalf("a grant with the wrong ML-DSA signature was taken (err %v)", err)
	}
}

func TestADeviceWithoutBothPublicKeysLicensesNothing(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	l := New(Config{
		Server: s.srv.URL, Ed25519Key: s.pub, MachineID: machineID,
		StateFile: filepath.Join(t.TempDir(), "license.json"), Client: s.srv.Client(), Now: (&clock{now: t0}).Now,
	})
	if err := l.SetKey(context.Background(), "DA-1234"); err == nil || l.Valid() {
		t.Fatalf("licensed with only the Ed25519 public key (err %v)", err)
	}
}

func TestATrialIsShownAsOne(t *testing.T) {
	s := newServer(t)
	s.keys["DA-T1"] = true
	s.trial = true
	l := newLicense(t, s, t.TempDir(), &clock{now: t0})
	if err := l.SetKey(context.Background(), "DA-T1"); err != nil {
		t.Fatal(err)
	}
	if st := l.Status(); !st.Trial || !l.Valid() {
		t.Fatalf("status %+v, licensed %v: want a licensed trial", st, l.Valid())
	}
}

// A license is one thing: a key the license server grants licenses the
// device, for every licensed app, whatever else the grant names.
func TestAGrantLicensesTheDevice(t *testing.T) {
	s := newServer(t)
	s.keys["DA-1234"] = true
	l := newLicense(t, s, t.TempDir(), &clock{now: t0})
	if err := l.SetKey(context.Background(), "DA-1234"); err != nil {
		t.Fatal(err)
	}
	if !l.Valid() {
		t.Fatal("a granted key does not license the device")
	}
	if b, _ := json.Marshal(l.Status()); !strings.Contains(string(b), `"licensed":true`) {
		t.Fatalf("status %s, want licensed", b)
	}
}
