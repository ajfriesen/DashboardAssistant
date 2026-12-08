// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

// Package license is the license check for the features in licensed/
// (docs/adr/0021).
//
// A device with a license key asks the license server about it: at daemon
// start, once a day, and when the key is set. The server answers with a
// grant: the features the key unlocks on this device, and until when. The
// grant is signed twice, with Ed25519 and with ML-DSA-65 (FIPS 204, safe
// against a quantum computer), and taken only if both signatures check
// against the public keys the image carries. So a grant can't be made up or
// moved to another device, even if one of the two schemes is broken. It is
// kept on disk, so a device that can't reach the server
// keeps its features until the grant runs out, and gets a fresh one when it
// can. A device without a key never calls out.
package license

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
)

// Config is what the daemon hands over.
type Config struct {
	Server     string             // the license server's check URL
	Ed25519Key ed25519.PublicKey  // grants are signed with both keys
	MLDSA65Key *mldsa65.PublicKey // ...and both signatures must check
	MachineID  string             // /etc/machine-id; only a hash of it is sent
	StateFile  string             // where the key and the grant are kept

	Client *http.Client     // nil: a client with a timeout
	Now    func() time.Time // nil: time.Now
}

// Grant is what the license server signs: the features a key unlocks on one
// device, and until when.
type Grant struct {
	Key        string    `json:"key"`
	Device     string    `json:"device"`
	Features   []string  `json:"features"`
	Trial      bool      `json:"trial,omitempty"` // a trial key's grant
	IssuedAt   time.Time `json:"issued_at"`
	ValidUntil time.Time `json:"valid_until"`
}

// request is what a device sends the license server.
type request struct {
	Key    string `json:"key"`
	Device string `json:"device"`
}

// response is the license server's answer: the grant's JSON, and the two
// signatures over exactly those bytes (ML-DSA-65 with an empty context).
type response struct {
	Grant            string `json:"grant"`
	SignatureEd25519 string `json:"signature_ed25519"`
	SignatureMLDSA65 string `json:"signature_mldsa65"`
}

// Status is the snapshot's license section. It never carries the whole key.
type Status struct {
	KeySet     bool      `json:"key_set"`
	Key        string    `json:"key,omitempty"` // only its last characters
	Features   []string  `json:"features"`
	Trial      bool      `json:"trial,omitempty"`
	ValidUntil time.Time `json:"valid_until,omitzero"`
	CheckedAt  time.Time `json:"checked_at,omitzero"`
	LastError  string    `json:"last_error,omitempty"`
}

// state is what is kept on disk: the key, and the last answer as the server
// sent it, so it is checked again whenever it is read.
type state struct {
	Key      string    `json:"key"`
	Response *response `json:"response,omitempty"`
}

// License holds the key and the current grant.
type License struct {
	cfg    Config
	device string

	mu        sync.Mutex
	key       string
	resp      *response
	grant     *Grant // resp, checked; nil when there is none or it is not good
	checkedAt time.Time
	lastErr   string
	observer  func()
}

// deviceSalt keys the hash of the machine-id, so the id the license server
// sees is not one any other service sees for this device.
const deviceSalt = "dashboard-assistant-license"

// New reads the key and grant kept from before.
func New(cfg Config) *License {
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 30 * time.Second}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	mac := hmac.New(sha256.New, []byte(deviceSalt))
	mac.Write([]byte(strings.TrimSpace(cfg.MachineID)))
	l := &License{cfg: cfg, device: hex.EncodeToString(mac.Sum(nil))}

	var s state
	if b, err := os.ReadFile(cfg.StateFile); err == nil {
		if err := json.Unmarshal(b, &s); err != nil {
			log.Printf("license: %s: %v", cfg.StateFile, err)
		}
	}
	l.key = s.Key
	if s.Response != nil {
		if g, err := l.verify(s.Response, s.Key); err == nil {
			l.resp, l.grant = s.Response, g
		} else {
			log.Printf("license: kept grant: %v", err)
		}
	}
	return l
}

// SetObserver registers a callback fired (outside the lock) after any change.
func (l *License) SetObserver(f func()) {
	l.mu.Lock()
	l.observer = f
	l.mu.Unlock()
}

func (l *License) notify() {
	l.mu.Lock()
	obs := l.observer
	l.mu.Unlock()
	if obs != nil {
		obs()
	}
}

// Has reports whether the current grant unlocks feature on this device now.
func (l *License) Has(feature string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	g := l.grant
	return g != nil && l.cfg.Now().Before(g.ValidUntil) && slices.Contains(g.Features, feature)
}

// Status is the snapshot's license section.
func (l *License) Status() Status {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := Status{KeySet: l.key != "", Key: redact(l.key), Features: []string{}, CheckedAt: l.checkedAt, LastError: l.lastErr}
	if g := l.grant; g != nil && l.cfg.Now().Before(g.ValidUntil) {
		s.Features = slices.Clone(g.Features)
		s.Trial = g.Trial
		s.ValidUntil = g.ValidUntil
	}
	return s
}

// redact keeps the last 4 characters, enough to tell keys apart.
func redact(key string) string {
	if len(key) <= 4 {
		return ""
	}
	return "…" + key[len(key)-4:]
}

// SetKey sets the key and checks it with the license server at once. An empty
// key removes the key and its grant. A key the server refuses is not kept.
func (l *License) SetKey(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		l.mu.Lock()
		l.key, l.resp, l.grant, l.lastErr = "", nil, nil, ""
		l.mu.Unlock()
		err := l.save()
		l.notify()
		return err
	}
	resp, g, err := l.ask(ctx, key)
	if err != nil {
		return err
	}
	l.mu.Lock()
	l.key, l.resp, l.grant = key, resp, g
	l.checkedAt, l.lastErr = l.cfg.Now(), ""
	l.mu.Unlock()
	err = l.save()
	l.notify()
	return err
}

// ErrRefused is the license server saying no to the key, as opposed to not
// being reachable.
var ErrRefused = errors.New("the license server refused the key")

// Check asks the license server for a fresh grant for the kept key. If the
// server can't be reached the current grant stands until it runs out; if it
// refuses the key, the grant goes.
func (l *License) Check(ctx context.Context) error {
	l.mu.Lock()
	key := l.key
	l.mu.Unlock()
	if key == "" {
		return nil
	}
	resp, g, err := l.ask(ctx, key)
	l.mu.Lock()
	if l.key != key {
		// The key changed while asking: this answer is about the old one.
		l.mu.Unlock()
		return err
	}
	l.checkedAt = l.cfg.Now()
	switch {
	case err == nil:
		l.resp, l.grant, l.lastErr = resp, g, ""
	case errors.Is(err, ErrRefused):
		l.resp, l.grant, l.lastErr = nil, nil, err.Error()
	default:
		l.lastErr = err.Error()
	}
	l.mu.Unlock()
	if serr := l.save(); serr != nil && err == nil {
		err = serr
	}
	l.notify()
	return err
}

// Run checks at start and then once a day, or once an hour while the last
// check failed, until ctx ends.
func (l *License) Run(ctx context.Context) {
	for {
		wait := 24 * time.Hour
		if err := l.Check(ctx); err != nil {
			log.Printf("license: check: %v", err)
			wait = time.Hour
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// ask sends key to the license server and checks the grant it answers with.
func (l *License) ask(ctx context.Context, key string) (*response, *Grant, error) {
	body, _ := json.Marshal(request{Key: key, Device: l.device})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.cfg.Server, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := l.cfg.Client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("the license server is not reachable: %w", err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return nil, nil, fmt.Errorf("the license server is not reachable: %w", err)
	}
	switch {
	case res.StatusCode >= 400 && res.StatusCode < 500:
		return nil, nil, fmt.Errorf("%w: %s", ErrRefused, strings.TrimSpace(string(b)))
	case res.StatusCode != http.StatusOK:
		return nil, nil, fmt.Errorf("the license server answered %s", res.Status)
	}
	var resp response
	if err := json.Unmarshal(b, &resp); err != nil {
		return nil, nil, fmt.Errorf("the license server's answer: %w", err)
	}
	g, err := l.verify(&resp, key)
	if err != nil {
		return nil, nil, err
	}
	return &resp, g, nil
}

// verify checks that the grant is signed by the license server, with both
// keys, and is for this key on this device.
func (l *License) verify(resp *response, key string) (*Grant, error) {
	payload, err := base64.StdEncoding.DecodeString(resp.Grant)
	if err != nil {
		return nil, fmt.Errorf("grant: %w", err)
	}
	edSig, err := base64.StdEncoding.DecodeString(resp.SignatureEd25519)
	if err != nil {
		return nil, fmt.Errorf("grant signature: %w", err)
	}
	mlSig, err := base64.StdEncoding.DecodeString(resp.SignatureMLDSA65)
	if err != nil {
		return nil, fmt.Errorf("grant signature: %w", err)
	}
	if len(l.cfg.Ed25519Key) != ed25519.PublicKeySize || !ed25519.Verify(l.cfg.Ed25519Key, payload, edSig) {
		return nil, errors.New("the grant is not signed by the license server (Ed25519)")
	}
	if l.cfg.MLDSA65Key == nil || !mldsa65.Verify(l.cfg.MLDSA65Key, payload, nil, mlSig) {
		return nil, errors.New("the grant is not signed by the license server (ML-DSA-65)")
	}
	var g Grant
	if err := json.Unmarshal(payload, &g); err != nil {
		return nil, fmt.Errorf("grant: %w", err)
	}
	if g.Device != l.device {
		return nil, errors.New("the grant is for another device")
	}
	if g.Key != key {
		return nil, errors.New("the grant is for another key")
	}
	return &g, nil
}

// save keeps the key and grant, readable by the daemon alone: the key is a
// secret.
func (l *License) save() error {
	l.mu.Lock()
	b, _ := json.Marshal(state{Key: l.key, Response: l.resp})
	l.mu.Unlock()
	tmp := l.cfg.StateFile + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.cfg.StateFile)
}
