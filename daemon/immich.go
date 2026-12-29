package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"dashboard-assistant-licensed/immich"
)

// Immich is the Immich screen saver. It lives in licensed/immich, under its
// own license (licensed/LICENSE.md); this file only wires it to the device API
// and to the screen saver (docs/adr/0021, 0022).
type Immich = immich.Immich

// NewImmich reads the settings kept from before.
func NewImmich(licensed func() bool) *Immich {
	return immich.New(immich.Config{StateFile: immichFile, Licensed: licensed})
}

// SetImmich gives the hub the Immich saver, set after SetScreensaver, and
// offers it among the savers while the device is licensed.
func (h *HAHub) SetImmich(i *Immich) {
	h.immich = i
	h.scr.AddSaver("immich", immich.Page(), func() bool { return i.Status().Licensed })
}

type immichRequest struct {
	URL    string `json:"url"`
	APIKey string `json:"api_key"`
	Album  string `json:"album"`
}

// immichRequestFrom reads the body of a POST that carries the API key: over
// TLS only, like the license key.
func (h *HAHub) immichRequestFrom(w http.ResponseWriter, r *http.Request) (*immichRequest, bool) {
	if h.immich == nil {
		http.Error(w, "this build has no Immich screen saver", http.StatusNotFound)
		return nil, false
	}
	if !requirePost(w, r) {
		return nil, false
	}
	if r.TLS == nil {
		http.Error(w, "the Immich API key is only sent over TLS", http.StatusForbidden)
		return nil, false
	}
	var req immichRequest
	if !decodeJSON(w, r, &req) {
		return nil, false
	}
	return &req, true
}

// handleImmich: POST {"url", "api_key", "album"} checks the settings with
// Immich and keeps them; an empty url removes them. An empty album is the
// whole library, and an empty api_key the one the device keeps for that url.
func (h *HAHub) handleImmich(w http.ResponseWriter, r *http.Request) {
	req, ok := h.immichRequestFrom(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	err := h.immich.Set(ctx, immich.Settings{URL: req.URL, APIKey: req.APIKey, Album: req.Album})
	switch {
	case errors.Is(err, immich.ErrNotLicensed):
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	case err != nil:
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	h.broadcast()
	writeJSON(w, http.StatusOK, h.snapshot())
}

// handleImmichAlbums: POST {"url", "api_key"} lists the albums the key can
// read, for Home Assistant to offer before it sets anything. An empty api_key
// is the one the device keeps for that url, so the album can change without
// the key.
func (h *HAHub) handleImmichAlbums(w http.ResponseWriter, r *http.Request) {
	req, ok := h.immichRequestFrom(w, r)
	if !ok {
		return
	}
	if !h.immich.Status().Licensed {
		http.Error(w, immich.ErrNotLicensed.Error(), http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	albums, err := h.immich.Albums(ctx, req.URL, req.APIKey)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"albums": albums})
}

// handleImmichPhoto serves GET /api/screensaver/immich/photo?dir=next|previous|current
// to the saver page, loopback only: the photo, never the key.
func handleImmichPhoto(i *Immich) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dir := r.URL.Query().Get("dir")
		if dir == "" {
			dir = "next"
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		p, err := i.Photo(ctx, dir)
		switch {
		case errors.Is(err, immich.ErrNotLicensed):
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		case errors.Is(err, immich.ErrNotConfigured):
			http.Error(w, err.Error(), http.StatusConflict)
			return
		case err != nil:
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", p.ContentType)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(p.Body)
	})
}
