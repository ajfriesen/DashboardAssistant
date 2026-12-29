// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

package main

import (
	"bufio"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeCtrlTCP stands in for baresip's ctrl_tcp module: it accepts one
// connection, answers every command with what reply returns, and lets the test
// push events.
type fakeCtrlTCP struct {
	ln       net.Listener
	conn     chan net.Conn
	commands chan map[string]string
	reply    func(cmd map[string]string) (ok bool, data string)
}

func newFakeCtrlTCP(t *testing.T) *fakeCtrlTCP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeCtrlTCP{
		ln:       ln,
		conn:     make(chan net.Conn, 1),
		commands: make(chan map[string]string, 16),
		reply:    func(map[string]string) (bool, string) { return true, "" },
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		f.conn <- c
		r := bufio.NewReader(c)
		for {
			b, err := readNetstring(r)
			if err != nil {
				return
			}
			var cmd map[string]string
			json.Unmarshal(b, &cmd)
			f.commands <- cmd
			ok, data := f.reply(cmd)
			resp, _ := json.Marshal(map[string]any{"response": true, "ok": ok, "data": data, "token": cmd["token"]})
			writeNetstring(c, resp)
		}
	}()
	return f
}

func (f *fakeCtrlTCP) event(t *testing.T, c net.Conn, ev map[string]any) {
	t.Helper()
	ev["event"] = true
	b, _ := json.Marshal(ev)
	if err := writeNetstring(c, b); err != nil {
		t.Fatal(err)
	}
}

func TestNetstringRoundTrip(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	go writeNetstring(a, []byte(`{"x":"Haustür"}`))
	got, err := readNetstring(bufio.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"x":"Haustür"}` {
		t.Fatalf("got %q", got)
	}
}

func TestNetstringRefusesNonsense(t *testing.T) {
	for _, in := range []string{"abc:x,", "3:abcd", "99999999999:x,", ":,"} {
		if _, err := readNetstring(bufio.NewReader(strings.NewReader(in))); err == nil {
			t.Errorf("%q: no error", in)
		}
	}
}

func TestCtrlCommandAndEvents(t *testing.T) {
	f := newFakeCtrlTCP(t)
	f.reply = func(cmd map[string]string) (bool, string) {
		return cmd["command"] != "hangup", "no active call"
	}
	c, err := DialCtrl(f.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	conn := <-f.conn

	if err := c.Command("sndcode", "1234#"); err != nil {
		t.Fatalf("sndcode: %v", err)
	}
	if got := <-f.commands; got["command"] != "sndcode" || got["params"] != "1234#" {
		t.Fatalf("sent %v", got)
	}
	if err := c.Command("hangup", ""); err == nil || !strings.Contains(err.Error(), "no active call") {
		t.Fatalf("hangup: %v, want the refusal", err)
	}

	f.event(t, conn, map[string]any{"class": "call", "type": "CALL_INCOMING", "id": "c1", "peeruri": "sip:100@fritz.box", "peerdisplayname": "Haustür"})
	select {
	case ev := <-c.Events():
		if ev.Type != "CALL_INCOMING" || ev.ID != "c1" || ev.PeerName != "Haustür" || ev.PeerURI != "sip:100@fritz.box" {
			t.Fatalf("event %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event")
	}

	conn.Close()
	select {
	case _, ok := <-c.Events():
		if ok {
			t.Fatal("an event after the connection closed")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("events did not close with the connection")
	}
	if err := c.Command("accept", ""); err == nil {
		t.Fatal("a command on a closed connection did not fail")
	}
}
