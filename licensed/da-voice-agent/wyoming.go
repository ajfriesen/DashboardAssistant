// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

package main

// The Wyoming wire format (https://github.com/OHF-Voice/wyoming, wyoming/event.py):
// one JSON header line per event, optionally followed by data_length bytes of
// JSON data and payload_length bytes of binary payload (audio).

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"maps"
)

// wyomingVersion is the protocol version this speaks, sent in every header as
// the Python package does. Receivers do not check it.
const wyomingVersion = "1.9.0"

// Limits on what a peer may make us allocate. Audio chunks are a few KB.
const (
	maxHeaderBytes  = 64 << 10
	maxDataBytes    = 1 << 20
	maxPayloadBytes = 4 << 20
)

// Event is one Wyoming event.
type Event struct {
	Type    string
	Data    map[string]any
	Payload []byte
}

type header struct {
	Type          string         `json:"type"`
	Version       string         `json:"version,omitempty"`
	Data          map[string]any `json:"data,omitempty"`
	DataLength    int            `json:"data_length,omitempty"`
	PayloadLength int            `json:"payload_length,omitempty"`
}

// WriteEvent writes e in one Write, so events from concurrent writers sharing
// a lock never interleave.
func WriteEvent(w io.Writer, e Event) error {
	h := header{Type: e.Type, Version: wyomingVersion, PayloadLength: len(e.Payload)}
	var data []byte
	if len(e.Data) > 0 {
		var err error
		if data, err = json.Marshal(e.Data); err != nil {
			return fmt.Errorf("wyoming: encode %s data: %w", e.Type, err)
		}
		h.DataLength = len(data)
	}
	line, err := json.Marshal(h)
	if err != nil {
		return fmt.Errorf("wyoming: encode %s header: %w", e.Type, err)
	}
	buf := make([]byte, 0, len(line)+1+len(data)+len(e.Payload))
	buf = append(append(append(append(buf, line...), '\n'), data...), e.Payload...)
	_, err = w.Write(buf)
	return err
}

// ReadEvent reads one event. Data may come inline in the header, after it as
// data_length bytes, or both (merged, as the Python reader does).
func ReadEvent(r *bufio.Reader) (Event, error) {
	line, err := readLine(r)
	if err != nil {
		return Event{}, err
	}
	var h header
	if err := json.Unmarshal(line, &h); err != nil {
		return Event{}, fmt.Errorf("wyoming: bad header: %w", err)
	}
	if h.Type == "" {
		return Event{}, fmt.Errorf("wyoming: header has no type")
	}
	if h.DataLength < 0 || h.DataLength > maxDataBytes || h.PayloadLength < 0 || h.PayloadLength > maxPayloadBytes {
		return Event{}, fmt.Errorf("wyoming: %s: data or payload too large", h.Type)
	}
	e := Event{Type: h.Type, Data: h.Data}
	if e.Data == nil {
		e.Data = map[string]any{}
	}
	if h.DataLength > 0 {
		buf := make([]byte, h.DataLength)
		if _, err := io.ReadFull(r, buf); err != nil {
			return Event{}, err
		}
		var more map[string]any
		if err := json.Unmarshal(buf, &more); err != nil {
			return Event{}, fmt.Errorf("wyoming: %s: bad data: %w", h.Type, err)
		}
		maps.Copy(e.Data, more)
	}
	if h.PayloadLength > 0 {
		e.Payload = make([]byte, h.PayloadLength)
		if _, err := io.ReadFull(r, e.Payload); err != nil {
			return Event{}, err
		}
	}
	return e, nil
}

func readLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		chunk, isPrefix, err := r.ReadLine()
		if err != nil {
			return nil, err
		}
		line = append(line, chunk...)
		if len(line) > maxHeaderBytes {
			return nil, fmt.Errorf("wyoming: header line too long")
		}
		if !isPrefix {
			return line, nil
		}
	}
}

// intField reads a numeric field JSON decoded as float64.
func intField(d map[string]any, key string, def int) int {
	if v, ok := d[key].(float64); ok {
		return int(v)
	}
	return def
}
