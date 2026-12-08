package main

import (
	"crypto/ed25519"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
)

// fakeLicenseServer grants "voice" to DA-GOOD for 30 days, signed with its
// own two keys, and knows no other key.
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
			"key": req.Key, "device": req.Device, "features": []string{"voice", "immich"},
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

// licensedHub is a hub with the voice assistant and the license check, wired
// as main does, against a fake license server.
func licensedHub(t *testing.T) (*HAHub, *fakeUnit) {
	t.Helper()
	srv, pub, mpub := fakeLicenseServer(t)
	mb, _ := mpub.MarshalBinary()
	t.Setenv("DASHBOARD_ASSISTANT_LICENSE_SERVER", srv.URL)
	t.Setenv("DASHBOARD_ASSISTANT_LICENSE_ED25519_KEY", base64.StdEncoding.EncodeToString(pub))
	t.Setenv("DASHBOARD_ASSISTANT_LICENSE_MLDSA65_KEY", base64.StdEncoding.EncodeToString(mb))
	var lic *License
	v, u, _ := newTestVoiceLicensed(t, func() bool { return lic != nil && lic.Has("voice") })
	lic = NewLicense() // after newTestVoiceLicensed: its state is in the test's temp dir
	h := voiceHub(v)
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

func TestALicenseKeyUnlocksVoice(t *testing.T) {
	h, u := licensedHub(t)
	if rec := voicePost(h, "tok", `{"on": true}`); rec.Code != http.StatusForbidden {
		t.Fatalf("voice on before a key = %d, want 403", rec.Code)
	}
	rec := licensePost(h, `{"key": "DA-GOOD"}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/ha/license = %d %s", rec.Code, rec.Body)
	}
	if l := licenseSection(t, rec); l["key_set"] != true || !strings.Contains(strings.Join(anyStrings(l["features"]), ","), "voice") {
		t.Fatalf("license section %v", l)
	}
	if strings.Contains(rec.Body.String(), "DA-GOOD") {
		t.Fatal("the snapshot shows the whole key")
	}
	if rec := voicePost(h, "tok", `{"on": true}`); rec.Code != http.StatusOK || !u.active {
		t.Fatalf("voice on with a key = %d %s, agent running %v", rec.Code, rec.Body, u.active)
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

func TestRemovingTheLicenseKeyStopsVoice(t *testing.T) {
	h, u := licensedHub(t)
	licensePost(h, `{"key": "DA-GOOD"}`, true)
	voicePost(h, "tok", `{"on": true}`)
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
	if !NewLicense().Has("voice") {
		t.Fatal("a factory reset took the device's license away")
	}
}
