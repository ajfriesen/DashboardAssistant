// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

// Package immich is the Immich screen saver: photos from the owner's Immich
// server, from one album or the whole library, shown in the saver's own window
// (docs/adr/0022). The device talks to Immich itself with an API key Home
// Assistant sets; the key stays in the daemon, and the saver page only ever
// sees the photos.
package immich

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	batch   = 10 // photos asked for per random search
	history = 50 // photos kept for going back
)

var (
	ErrNotLicensed   = errors.New("the Immich screen saver needs a license for this device")
	ErrNotConfigured = errors.New("Immich is not set up: set it in Home Assistant, Configure → Immich screen saver")
	ErrKeyNeeded     = errors.New("enter the API key: the device keeps one only for the Immich address it was set with")
)

//go:embed immich.html
var page []byte

// Page is the saver page (immich.html).
func Page() []byte { return page }

// Settings are what Home Assistant sets. An empty Album means the whole library.
type Settings struct {
	URL    string `json:"url"`
	APIKey string `json:"api_key"`
	Album  string `json:"album"`
	// The album's name when it was set, for Home Assistant to show.
	AlbumName string `json:"album_name,omitempty"`
}

// Album is one album the API key can read.
type Album struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Photos int    `json:"photos"`
}

// Status is what the snapshot shows: never the API key.
type Status struct {
	Licensed   bool   `json:"licensed"`
	Configured bool   `json:"configured"`
	URL        string `json:"url,omitempty"`
	Album      string `json:"album,omitempty"`
	AlbumName  string `json:"album_name,omitempty"`
}

// Photo is one photo, ready to serve.
type Photo struct {
	ContentType string
	Body        []byte
}

type Config struct {
	StateFile string      // where the settings are kept, 0600: they hold the API key
	Licensed  func() bool // whether the device is licensed
	Client    *http.Client
}

type Immich struct {
	cfg Config

	mu       sync.Mutex
	settings Settings
	gen      int      // counts changes of settings: photos searched for before one are dropped
	queue    []string // photos asked for, not shown yet
	shown    []string // photos shown, oldest first
	pos      int      // the one showing, an index into shown
}

// errChanged is a search that finished after the settings changed.
var errChanged = errors.New("the Immich settings changed")

func New(cfg Config) *Immich {
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 15 * time.Second}
	}
	i := &Immich{cfg: cfg}
	if b, err := os.ReadFile(cfg.StateFile); err == nil {
		_ = json.Unmarshal(b, &i.settings)
	}
	return i
}

func (i *Immich) licensed() bool { return i.cfg.Licensed != nil && i.cfg.Licensed() }

func (i *Immich) Status() Status {
	i.mu.Lock()
	defer i.mu.Unlock()
	s := i.settings
	return Status{Licensed: i.licensed(), Configured: s.URL != "", URL: s.URL, Album: s.Album, AlbumName: s.AlbumName}
}

// withKey fills an empty API key with the one the device keeps, so Home
// Assistant can change the album without sending the key again. Only for the
// server the key was kept for: it never goes to another one.
func (i *Immich) withKey(server, key string) (string, error) {
	if key != "" {
		return key, nil
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.settings.URL == "" || i.settings.URL != server {
		return "", ErrKeyNeeded
	}
	return i.settings.APIKey, nil
}

func trimURL(server string) string { return strings.TrimRight(strings.TrimSpace(server), "/") }

// Albums lists the albums an API key can read on an Immich server, for Home
// Assistant to offer before anything is set. An empty key is the one the
// device keeps for that server.
func (i *Immich) Albums(ctx context.Context, server, key string) ([]Album, error) {
	server = trimURL(server)
	key, err := i.withKey(server, key)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		ID         string `json:"id"`
		AlbumName  string `json:"albumName"`
		AssetCount int    `json:"assetCount"`
	}
	if err := i.call(ctx, server, key, http.MethodGet, "/api/albums", nil, &raw); err != nil {
		return nil, err
	}
	out := make([]Album, 0, len(raw))
	for _, a := range raw {
		out = append(out, Album{ID: a.ID, Name: a.AlbumName, Photos: a.AssetCount})
	}
	return out, nil
}

// Set checks the settings with Immich and keeps them. An empty URL removes
// them, with or without a license: the API key must not stay on the device
// because the license went. An empty key keeps the one the device has for
// the same server.
func (i *Immich) Set(ctx context.Context, s Settings) error {
	s.URL = trimURL(s.URL)
	if s.URL != "" && !i.licensed() {
		return ErrNotLicensed
	}
	if s.URL == "" {
		i.mu.Lock()
		defer i.mu.Unlock()
		i.settings = Settings{}
		i.reset()
		if err := os.Remove(i.cfg.StateFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if u, err := url.Parse(s.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%q is not an Immich address: want http(s)://host[:port]", s.URL)
	}
	var err error
	if s.APIKey, err = i.withKey(s.URL, s.APIKey); err != nil {
		return err
	}
	albums, err := i.Albums(ctx, s.URL, s.APIKey)
	if err != nil {
		return err
	}
	s.AlbumName = ""
	if s.Album != "" {
		for _, a := range albums {
			if a.ID == s.Album {
				s.AlbumName = a.Name
			}
		}
		if s.AlbumName == "" {
			return fmt.Errorf("Immich has no album %q that this API key can read", s.Album)
		}
	}
	// The key must also find photos, which is a permission of its own.
	if _, err := i.search(ctx, s, 1); err != nil {
		return err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := writeFile(i.cfg.StateFile, b); err != nil {
		return err
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.settings = s
	i.reset()
	return nil
}

// reset forgets the photos of the settings before; caller holds the lock.
func (i *Immich) reset() {
	i.queue, i.shown, i.pos = nil, nil, 0
	i.gen++
}

// Photo moves to the next or the previous photo ("next", "previous") or stays
// ("current"), and fetches it in the size Immich makes for screens.
func (i *Immich) Photo(ctx context.Context, dir string) (*Photo, error) {
	if !i.licensed() {
		return nil, ErrNotLicensed
	}
	p, err := i.photo(ctx, dir)
	if errors.Is(err, errChanged) {
		// Once more, with the new settings.
		p, err = i.photo(ctx, dir)
	}
	return p, err
}

func (i *Immich) photo(ctx context.Context, dir string) (*Photo, error) {
	i.mu.Lock()
	s, gen := i.settings, i.gen
	if s.URL == "" {
		i.mu.Unlock()
		return nil, ErrNotConfigured
	}
	var id string
	switch {
	case dir == "previous" && len(i.shown) > 0:
		i.pos = max(0, i.pos-1)
		id = i.shown[i.pos]
	case dir == "current" && len(i.shown) > 0:
		id = i.shown[i.pos]
	case i.pos+1 < len(i.shown):
		i.pos++
		id = i.shown[i.pos]
	}
	i.mu.Unlock()

	if id == "" {
		var err error
		if id, err = i.fresh(ctx, s, gen); err != nil {
			return nil, err
		}
	}
	return i.thumbnail(ctx, s, id)
}

// fresh takes the next photo nobody has seen yet, asking Immich for more when
// none are left, and appends it to the history. s and gen are the settings
// the caller read; it gives up with errChanged once they are not current.
func (i *Immich) fresh(ctx context.Context, s Settings, gen int) (string, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for len(i.queue) == 0 {
		// Unlocked while Immich answers. Another request may fill the
		// queue meanwhile, or Set empty it, so it is checked again after.
		i.mu.Unlock()
		ids, err := i.search(ctx, s, batch)
		i.mu.Lock()
		switch {
		case i.gen != gen:
			return "", errChanged
		case err != nil:
			return "", err
		case len(ids) == 0:
			return "", errors.New("Immich found no photos to show")
		}
		i.queue = append(i.queue, ids...)
	}
	if i.gen != gen {
		return "", errChanged
	}
	id := i.queue[0]
	i.queue = i.queue[1:]
	i.shown = append(i.shown, id)
	if len(i.shown) > history {
		i.shown = i.shown[len(i.shown)-history:]
	}
	i.pos = len(i.shown) - 1
	return id, nil
}

func (i *Immich) search(ctx context.Context, s Settings, n int) ([]string, error) {
	body := map[string]any{"size": n, "type": "IMAGE"}
	if s.Album != "" {
		body["albumIds"] = []string{s.Album}
	}
	var found []struct {
		ID string `json:"id"`
	}
	if err := i.call(ctx, s.URL, s.APIKey, http.MethodPost, "/api/search/random", body, &found); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(found))
	for _, a := range found {
		ids = append(ids, a.ID)
	}
	return ids, nil
}

func (i *Immich) thumbnail(ctx context.Context, s Settings, id string) (*Photo, error) {
	resp, err := i.do(ctx, s.URL, s.APIKey, http.MethodGet, "/api/assets/"+url.PathEscape(id)+"/thumbnail?size=preview", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = http.DetectContentType(b)
	}
	return &Photo{ContentType: ct, Body: b}, nil
}

func (i *Immich) call(ctx context.Context, server, key, method, path string, in, out any) error {
	resp, err := i.do(ctx, server, key, method, path, in)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("Immich answered %s with something that is not its API: %w", path, err)
	}
	return nil
}

// do sends one request and turns Immich's refusals into errors a person can act on.
func (i *Immich) do(ctx context.Context, server, key, method, path string, in any) (*http.Response, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(server, "/")+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", key)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := i.cfg.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach Immich at %s: %w", server, err)
	}
	if resp.StatusCode/100 == 2 {
		return resp, nil
	}
	defer resp.Body.Close()
	var msg struct {
		Message any `json:"message"`
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = json.Unmarshal(b, &msg)
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return nil, errors.New("Immich does not take this API key")
	case http.StatusForbidden:
		return nil, fmt.Errorf("the API key lacks a permission Immich needs for %s (%v): give it album.read, asset.read and asset.view", path, msg.Message)
	}
	return nil, fmt.Errorf("Immich answered %s %s with %s", method, path, resp.Status)
}

// writeFile replaces the file in one step, readable by its owner alone.
func writeFile(name string, b []byte) error {
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}
