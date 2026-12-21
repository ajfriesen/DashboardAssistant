package main

import (
	"io"
	"net/http"
	"time"
)

// A doorbell automation borrows the screen saver window without selecting a
// new style. Only the current image lives in RAM. Tapping the preview, a SIP
// call or the timeout invalidates the session, including in-flight updates.
type doorbellPreview struct {
	id      string
	frame   []byte
	updated time.Time
	timer   *time.Timer
}

// Called with s.mu held.
func (s *Screensaver) clearDoorbell() {
	if s.preview != nil {
		s.preview.timer.Stop()
		s.preview = nil
	}
}

func (h *HAHub) handleDoorbell(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	if r.TLS == nil {
		http.Error(w, "doorbell requires TLS", http.StatusForbidden)
		return
	}
	s := h.scr
	id := r.URL.Query().Get("session")
	var frame []byte
	if id != "" {
		var err error
		frame, err = io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if err != nil {
			http.Error(w, "camera image exceeds 2 MiB", http.StatusRequestEntityTooLarge)
			return
		}
		switch http.DetectContentType(frame) {
		case "image/jpeg", "image/png", "image/webp":
		default:
			http.Error(w, "expected JPEG, PNG or WebP", http.StatusUnsupportedMediaType)
			return
		}
	}
	s.mu.Lock()
	if h.intercom != nil && h.intercom.Busy() {
		s.mu.Unlock()
		writeJSON(w, 200, map[string]string{"session": ""})
		return
	}
	if id != "" {
		if s.preview != nil && id == s.preview.id {
			s.preview.frame = frame
			s.preview.updated = time.Now()
		} else {
			id = ""
		}
		s.mu.Unlock()
		writeJSON(w, 200, map[string]string{"session": id})
		return
	}
	if s.preview == nil {
		if err := s.writeCmd("start doorbell"); err != nil {
			s.mu.Unlock()
			writeErr(w, err)
			return
		}
		if s.active {
			s.undim()
		}
		s.active = true
	}
	s.clearDoorbell()
	id = randomToken()
	s.preview = &doorbellPreview{id: id, timer: time.AfterFunc(30*time.Second, func() { _ = s.stop(id) })}
	obs := s.observer
	s.mu.Unlock()
	if h.disp != nil && !h.disp.On() {
		_ = h.disp.Set(true)
	}
	if obs != nil {
		obs()
	}
	writeJSON(w, 200, map[string]string{"session": id})
}

func (s *Screensaver) handleDoorbellFrame(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	s.mu.Lock()
	var frame []byte
	if s.preview != nil && time.Since(s.preview.updated) < 5*time.Second {
		frame = s.preview.frame
	}
	s.mu.Unlock()
	if len(frame) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(frame))
	_, _ = w.Write(frame)
}
