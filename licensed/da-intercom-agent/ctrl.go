// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"
)

// Event is one message from baresip's ctrl_tcp module: an event, or the
// response to a command.
type Event struct {
	Event    bool   `json:"event"`
	Class    string `json:"class"`
	Type     string `json:"type"`
	ID       string `json:"id"`
	PeerURI  string `json:"peeruri"`
	PeerName string `json:"peerdisplayname"`
	Param    string `json:"param"`

	Response bool   `json:"response"`
	OK       bool   `json:"ok"`
	Data     string `json:"data"`
	Token    string `json:"token"`
}

// maxNetstring bounds one message, so a broken peer cannot make the agent
// allocate without limit. baresip's own messages are a few hundred bytes.
const maxNetstring = 1 << 20

func readNetstring(r *bufio.Reader) ([]byte, error) {
	head, err := r.ReadString(':')
	if err != nil {
		return nil, err
	}
	head = head[:len(head)-1]
	if head == "" || len(head) > 7 {
		return nil, fmt.Errorf("netstring: bad length %q", head)
	}
	n, err := strconv.Atoi(head)
	if err != nil || n < 0 || n > maxNetstring {
		return nil, fmt.Errorf("netstring: bad length %q", head)
	}
	b := make([]byte, n+1)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	if b[n] != ',' {
		return nil, errors.New("netstring: missing ','")
	}
	return b[:n], nil
}

func writeNetstring(w io.Writer, b []byte) error {
	_, err := fmt.Fprintf(w, "%d:%s,", len(b), b)
	return err
}

// Ctrl is a connection to baresip's ctrl_tcp. ctrl_tcp takes one connection at
// a time and a new one replaces the old, so the agent holds the only one: the
// device's firewall rejects anyone else's (licensed/intercom.nix).
type Ctrl struct {
	conn   net.Conn
	events chan Event

	mu      sync.Mutex
	seq     int
	pending map[string]chan Event
	closed  bool
}

// DialCtrl connects to ctrl_tcp at addr.
func DialCtrl(addr string) (*Ctrl, error) {
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return nil, err
	}
	c := &Ctrl{conn: conn, events: make(chan Event, 64), pending: map[string]chan Event{}}
	go c.read()
	return c, nil
}

// Events delivers baresip's events. It closes when the connection does.
func (c *Ctrl) Events() <-chan Event { return c.events }

// Close ends the connection.
func (c *Ctrl) Close() error { return c.conn.Close() }

func (c *Ctrl) read() {
	r := bufio.NewReader(c.conn)
	for {
		b, err := readNetstring(r)
		if err != nil {
			break
		}
		var ev Event
		if err := json.Unmarshal(b, &ev); err != nil {
			continue
		}
		if ev.Response {
			c.mu.Lock()
			ch := c.pending[ev.Token]
			delete(c.pending, ev.Token)
			c.mu.Unlock()
			if ch != nil {
				ch <- ev
			}
			continue
		}
		if ev.Event {
			c.events <- ev
		}
	}
	c.conn.Close()
	c.mu.Lock()
	c.closed = true
	for tok, ch := range c.pending {
		close(ch)
		delete(c.pending, tok)
	}
	c.mu.Unlock()
	close(c.events)
}

var errCtrlClosed = errors.New("baresip is not reachable")

// Command runs one of baresip's commands and returns its refusal, if any.
func (c *Ctrl) Command(cmd, params string) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errCtrlClosed
	}
	c.seq++
	tok := strconv.Itoa(c.seq)
	ch := make(chan Event, 1)
	c.pending[tok] = ch
	c.mu.Unlock()

	b, _ := json.Marshal(map[string]string{"command": cmd, "params": params, "token": tok})
	c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := writeNetstring(c.conn, b); err != nil {
		return err
	}
	select {
	case ev, ok := <-ch:
		if !ok {
			return errCtrlClosed
		}
		if !ev.OK {
			return fmt.Errorf("baresip refused %s: %s", cmd, ev.Data)
		}
		return nil
	case <-time.After(5 * time.Second):
		c.mu.Lock()
		delete(c.pending, tok)
		c.mu.Unlock()
		return fmt.Errorf("baresip did not answer %s", cmd)
	}
}
