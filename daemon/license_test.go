package main

import (
	"crypto/ed25519"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
)

// fakeLicenseServer grants DA-GOOD for 30 days, signed with its own two keys,
// and knows no other key.
func fakeLicenseServer(t *testing.T) (*httptest.Server, ed25519.PublicKey, *mldsa65.PublicKey) {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(nil)
	mpub, mpriv, _ := mldsa65.GenerateKey(nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Key, Device string }
		json.NewDecoder(r.Body).Decode(&req)
		if req.Key != "DA-GOOD" {
			http.Error(w, "unknown license key", http.StatusNotFound)
			return
		}
		now := time.Now()
		payload, _ := json.Marshal(map[string]any{
			"key": req.Key, "device": req.Device,
			"issued_at": now, "valid_until": now.Add(30 * 24 * time.Hour),
		})
		msig := make([]byte, mldsa65.SignatureSize)
		mldsa65.SignTo(mpriv, payload, nil, false, msig)
		json.NewEncoder(w).Encode(map[string]string{
			"grant":             base64.StdEncoding.EncodeToString(payload),
			"signature_ed25519": base64.StdEncoding.EncodeToString(ed25519.Sign(priv, payload)),
			"signature_mldsa65": base64.StdEncoding.EncodeToString(msig),
		})
	}))
	t.Cleanup(srv.Close)
	return srv, pub, mpub
}

// licensedTo is a license check that says what lic says.
func licensedTo(lic *atomic.Bool) func() bool { return lic.Load }

// licensed is a license check that always says yes.
func licensed() bool { return true }

// licensedHub is a hub with the intercom, set up but off, and the license
// check, wired as main does, against a fake license server.
func licensedHub(t *testing.T) (*HAHub, *fakeUnit) {
	t.Helper()
	srv, pub, mpub := fakeLicenseServer(t)
	mb, _ := mpub.MarshalBinary()
	t.Setenv("DASHBOARD_ASSISTANT_LICENSE_SERVER", srv.URL)
	t.Setenv("DASHBOARD_ASSISTANT_LICENSE_ED25519_KEY", base64.StdEncoding.EncodeToString(pub))
	t.Setenv("DASHBOARD_ASSISTANT_LICENSE_MLDSA65_KEY", base64.StdEncoding.EncodeToString(mb))
	var lic *License
	ic, u, _ := newTestIntercom(t, func() bool { return lic != nil && lic.Valid() })
	lic = NewLicense() // after newTestIntercom: its state is in the test's temp dir
	h := intercomHub(ic)
	h.SetLicense(lic)
	return h, u
}

func licensePost(h *HAHub, body string, overTLS bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/ha/license", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok")
	if overTLS {
		req.TLS = &tls.ConnectionState{}
	}
	rec := httptest.NewRecorder()
	h.routes().ServeHTTP(rec, req)
	return rec
}

func licenseSection(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var snap map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode snapshot: %v (%s)", err, rec.Body)
	}
	l, _ := snap["license"].(map[string]any)
	if l == nil {
		t.Fatalf("snapshot has no license section: %s", rec.Body)
	}
	return l
}

func TestALicenseKeyUnlocksTheIntercom(t *testing.T) {
	h, u := licensedHub(t)
	if rec := intercomPost(h, "/api/ha/intercom", `{"on": true}`, true); rec.Code != http.StatusForbidden {
		t.Fatalf("intercom on before a key = %d, want 403", rec.Code)
	}
	rec := licensePost(h, `{"key": "DA-GOOD"}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/ha/license = %d %s", rec.Code, rec.Body)
	}
	if l := licenseSection(t, rec); l["key_set"] != true || l["licensed"] != true {
		t.Fatalf("license section %v", l)
	}
	if strings.Contains(rec.Body.String(), "DA-GOOD") {
		t.Fatal("the snapshot shows the whole key")
	}
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	if rec := intercomPost(h, "/api/ha/intercom", `{"on": true}`, true); rec.Code != http.StatusOK || !u.active {
		t.Fatalf("intercom on with a key = %d %s, agent running %v", rec.Code, rec.Body, u.active)
	}
}

func TestAnUnknownLicenseKeyIsRefused(t *testing.T) {
	h, _ := licensedHub(t)
	rec := licensePost(h, `{"key": "DA-BAD"}`, true)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "unknown license key") {
		t.Fatalf("POST an unknown key = %d %s, want 400 with the server's reason", rec.Code, rec.Body)
	}
}

func TestTheLicenseKeyIsOnlyTakenOverTLS(t *testing.T) {
	h, _ := licensedHub(t)
	if rec := licensePost(h, `{"key": "DA-GOOD"}`, false); rec.Code != http.StatusForbidden {
		t.Fatalf("POST over cleartext = %d, want 403", rec.Code)
	}
}

func TestRemovingTheLicenseKeyStopsTheIntercom(t *testing.T) {
	h, u := licensedHub(t)
	licensePost(h, `{"key": "DA-GOOD"}`, true)
	intercomPost(h, "/api/ha/intercom", testAccountJSON, true)
	if intercomPost(h, "/api/ha/intercom", `{"on": true}`, true); !u.active {
		t.Fatal("the agent did not start with a key")
	}
	if rec := licensePost(h, `{"key": ""}`, true); rec.Code != http.StatusOK {
		t.Fatalf("POST an empty key = %d %s", rec.Code, rec.Body)
	}
	if u.active {
		t.Fatal("the agent kept running after the key was removed")
	}
}

func anyStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestAFactoryResetKeepsTheLicense(t *testing.T) {
	h, _ := licensedHub(t)
	licensePost(h, `{"key": "DA-GOOD"}`, true)
	if err := clearProvisioningState(); err != nil {
		t.Fatal(err)
	}
	if !NewLicense().Valid() {
		t.Fatal("a factory reset took the device's license away")
	}
}

// The voice assistant is free (docs/adr/0021): no key switches it on, and
// removing one leaves it running.
func TestVoiceNeedsNoLicense(t *testing.T) {
	h, _ := licensedHub(t)
	v, u, _ := newTestVoice(t)
	h.SetVoice(v)
	rec := voicePost(h, "tok", `{"on": true}`)
	if rec.Code != http.StatusOK || !u.active {
		t.Fatalf("voice on without a key = %d %s, agent running %v", rec.Code, rec.Body, u.active)
	}
	if s := voiceSection(t, rec); s["state"] == "unlicensed" || s["licensed"] != nil {
		t.Fatalf("the voice section speaks of a license: %v", s)
	}
	for _, key := range []string{"DA-GOOD", ""} {
		if rec := licensePost(h, `{"key": "`+key+`"}`, true); rec.Code != http.StatusOK {
			t.Fatalf("POST key %q = %d %s", key, rec.Code, rec.Body)
		}
	}
	if !u.active {
		t.Fatal("removing the license key stopped the voice assistant")
	}
}
