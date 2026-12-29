package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"dashboard-assistant-licensed/license"
	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
)

// License is the license check for the features in licensed/. It lives in
// licensed/license, under its own license (licensed/LICENSE.md); this file
// only wires it to the daemon and serves it on the device API
// (docs/adr/0021).
type License = license.License

// NewLicense reads the license server and its two public keys from the
// environment the license module sets on the daemon, and the key and grant
// kept from before.
func NewLicense() *License {
	var edKey ed25519.PublicKey
	if b, err := base64.StdEncoding.DecodeString(os.Getenv("DASHBOARD_ASSISTANT_LICENSE_ED25519_KEY")); err == nil && len(b) == ed25519.PublicKeySize {
		edKey = b
	} else {
		log.Printf("license: no Ed25519 public key: nothing is licensed")
	}
	var mlKey *mldsa65.PublicKey
	if b, err := base64.StdEncoding.DecodeString(os.Getenv("DASHBOARD_ASSISTANT_LICENSE_MLDSA65_KEY")); err == nil {
		var k mldsa65.PublicKey
		if k.UnmarshalBinary(b) == nil {
			mlKey = &k
		}
	}
	if mlKey == nil {
		log.Printf("license: no ML-DSA-65 public key: nothing is licensed")
	}
	return license.New(license.Config{
		Server:     os.Getenv("DASHBOARD_ASSISTANT_LICENSE_SERVER"),
		Ed25519Key: edKey,
		MLDSA65Key: mlKey,
		MachineID:  machineID(),
		StateFile:  licenseFile,
	})
}

// SetLicense gives the hub the license check, set after SetVoice and
// SetIntercom. A change of license starts or stops the voice assistant and the
// intercom, and goes to Home Assistant.
func (h *HAHub) SetLicense(l *License) {
	h.lic = l
	l.SetObserver(func() {
		// LicenseChanged broadcasts as any change of either app does.
		changed := false
		if h.voice != nil {
			h.voice.LicenseChanged()
			changed = true
		}
		if h.intercom != nil {
			h.intercom.LicenseChanged()
			changed = true
		}
		if !changed {
			h.broadcast()
		}
	})
}

// handleLicense: POST {"key": "..."} sets the license key and checks it with
// the license server before answering with the snapshot. An empty key removes
// it.
func (h *HAHub) handleLicense(w http.ResponseWriter, r *http.Request) {
	if h.lic == nil {
		http.Error(w, "this build has no license check", http.StatusNotFound)
		return
	}
	if !requirePost(w, r) {
		return
	}
	// The key is a secret: never over the cleartext listener.
	if r.TLS == nil {
		http.Error(w, "the license key is only set over TLS", http.StatusForbidden)
		return
	}
	var req struct {
		Key *string `json:"key"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Key == nil {
		http.Error(w, "nothing to set: send key", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := h.lic.SetKey(ctx, *req.Key); errors.Is(err, license.ErrRefused) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	} else if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}
