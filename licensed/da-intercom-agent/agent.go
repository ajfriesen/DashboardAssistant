// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The states the agent publishes, to the daemon (and through it Home
// Assistant) and to the ring overlay.
const (
	stateUnregistered = "unregistered" // the registrar has not taken the account (yet)
	stateIdle         = "idle"         // registered, no call
	stateRinging      = "ringing"      // a door station rings
	stateInCall       = "in_call"      // answered: the microphone is open
	stateError        = "error"        // baresip is gone
)

// Status is what the agent publishes: the state, and who rings or talks.
type Status struct {
	State  string `json:"state"`
	Caller string `json:"caller"`
}

// Baresip is the agent's view of baresip: its events, and its commands. A Ctrl
// in production.
type Baresip interface {
	Events() <-chan Event
	Command(cmd, params string) error
}

// Config is everything the agent needs from outside.
type Config struct {
	DoorCode string
	// The registration interval asked for, in seconds, and how often to ask
	// again while the registrar has not taken the account.
	RegInterval int
	RetryEvery  time.Duration
	// How long a call may last before the agent ends it; 0 is maxCall.
	MaxCall time.Duration
}

// maxCall is how long a call may last: the microphone is open while it does,
// and a talk at the door is not a phone call. The ring overlay goes after the
// same time (STUCK in licensed/da-intercom-overlay), so a call never goes on
// without a Hang up on the screen.
const maxCall = 15 * time.Minute

var (
	errNotRinging = errors.New("nothing is ringing")
	errNoCall     = errors.New("there is no call")
	errNotInCall  = errors.New("the call has not been answered")
	errNoDoorCode = errors.New("no door code is set")
)

// Agent follows baresip and turns its events into one state. One goroutine
// (Run) owns the state; everything else posts to it.
type Agent struct {
	cfg Config
	b   Baresip

	calls chan func()
	stop  chan struct{}
	once  sync.Once

	// Owned by Run.
	registered bool
	call       string // the id of the call shown, "" when there is none
	status     Status
	watchers   map[chan Status]struct{}

	mu        sync.Mutex
	published Status
}

// NewAgent makes an agent for b. Run starts it.
func NewAgent(cfg Config, b Baresip) *Agent {
	if cfg.MaxCall == 0 {
		cfg.MaxCall = maxCall
	}
	a := &Agent{
		cfg:      cfg,
		b:        b,
		calls:    make(chan func()),
		stop:     make(chan struct{}),
		watchers: map[chan Status]struct{}{},
	}
	a.status = Status{State: stateUnregistered}
	a.published = a.status
	return a
}

var errBaresipGone = errors.New("baresip's control connection closed")

// Run is the agent's loop. It returns nil after Stop, and an error if baresip
// goes, which ends the agent: systemd starts it, and baresip, again.
func (a *Agent) Run() error {
	go a.register()
	retry := time.NewTicker(a.cfg.RetryEvery)
	defer retry.Stop()
	events := a.b.Events()
	for {
		select {
		case <-a.stop:
			return nil
		case f := <-a.calls:
			f()
		case ev, ok := <-events:
			if !ok {
				a.set(Status{State: stateError})
				return errBaresipGone
			}
			a.onEvent(ev)
		case <-retry.C:
			if !a.registered {
				go a.register()
			}
		}
	}
}

// Stop ends Run.
func (a *Agent) Stop() { a.once.Do(func() { close(a.stop) }) }

// register asks baresip to register the account now. Registration may already
// have happened before the agent connected, and baresip waits the whole
// interval before it tries a failed one again.
func (a *Agent) register() {
	if err := a.b.Command("uareg", strconv.Itoa(a.cfg.RegInterval)+" 0"); err != nil {
		log.Printf("register: %v", err)
	}
}

func (a *Agent) onEvent(ev Event) {
	switch ev.Type {
	case "REGISTER_OK":
		a.registered = true
		if a.call == "" {
			a.set(Status{State: stateIdle})
		}
	case "REGISTER_FAIL", "UNREGISTERING":
		if a.registered {
			log.Printf("registration: %s %s", ev.Type, ev.Param)
		}
		a.registered = false
		if a.call == "" {
			a.set(Status{State: stateUnregistered})
		}
	case "CALL_INCOMING":
		if a.call != "" {
			return // baresip turns it away: one call at a time
		}
		a.call = ev.ID
		caller := ev.PeerName
		if caller == "" {
			caller = ev.PeerURI
		}
		a.set(Status{State: stateRinging, Caller: caller})
	case "CALL_ESTABLISHED":
		if ev.ID == a.call {
			a.set(Status{State: stateInCall, Caller: a.status.Caller})
			time.AfterFunc(a.cfg.MaxCall, func() { a.do(func() { a.endLongCall(ev.ID) }) })
		}
	case "CALL_CLOSED":
		if ev.ID != a.call {
			return
		}
		a.call = ""
		if a.registered {
			a.set(Status{State: stateIdle})
		} else {
			a.set(Status{State: stateUnregistered})
		}
	}
}

// endLongCall hangs up call id if it is still going on at the call limit.
func (a *Agent) endLongCall(id string) {
	if a.call != id || a.status.State != stateInCall {
		return
	}
	log.Printf("the call has lasted %v: hanging up", a.cfg.MaxCall)
	// Outside the loop, which goes on following events while baresip answers.
	go func() {
		if err := a.b.Command("hangup", ""); err != nil {
			log.Printf("hang up a long call: %v", err)
		}
	}()
}

func (a *Agent) set(s Status) {
	if s == a.status {
		return
	}
	log.Printf("state: %s", s.State)
	a.status = s
	a.mu.Lock()
	a.published = s
	a.mu.Unlock()
	for w := range a.watchers {
		select {
		case w <- s:
		default:
		}
	}
}

// Status is the published state.
func (a *Agent) Status() Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.published
}

// do runs f on the loop.
func (a *Agent) do(f func()) bool {
	select {
	case a.calls <- f:
		return true
	case <-a.stop:
		return false
	}
}

// command checks on the loop that cmd makes sense in the current state, then
// sends it to baresip outside the loop, which goes on following events while
// baresip answers.
func (a *Agent) command(check func() (cmd, params string, err error)) error {
	var cmd, params string
	var err error
	done := make(chan struct{})
	if !a.do(func() { cmd, params, err = check(); close(done) }) {
		return errors.New("the intercom agent stopped")
	}
	<-done
	if err != nil {
		return err
	}
	return a.b.Command(cmd, params)
}

// Answer takes the ringing call.
func (a *Agent) Answer() error {
	return a.command(func() (string, string, error) {
		if a.status.State != stateRinging {
			return "", "", errNotRinging
		}
		return "accept", "", nil
	})
}

// Hangup ends the call, or turns away the one ringing.
func (a *Agent) Hangup() error {
	return a.command(func() (string, string, error) {
		if a.call == "" {
			return "", "", errNoCall
		}
		return "hangup", "", nil
	})
}

// Door sends the door code to the door station during a call.
func (a *Agent) Door() error {
	return a.command(func() (string, string, error) {
		switch {
		case a.cfg.DoorCode == "":
			return "", "", errNoDoorCode
		case a.status.State != stateInCall:
			return "", "", errNotInCall
		}
		return "sndcode", a.cfg.DoorCode, nil
	})
}

func (a *Agent) watch() (chan Status, Status) {
	ch := make(chan Status, 8)
	var cur Status
	done := make(chan struct{})
	if !a.do(func() { a.watchers[ch] = struct{}{}; cur = a.status; close(done) }) {
		return ch, a.Status()
	}
	<-done
	return ch, cur
}

func (a *Agent) unwatch(ch chan Status) {
	a.do(func() { delete(a.watchers, ch) })
}

// ServeControl speaks the control protocol with one client, one command per
// line:
//
//	answer   → ok | error <why>
//	hangup   → ok | error <why>
//	door     → ok | error <why>
//	state    → {"state": …, "caller": …}
//	watch    → the state as above, then a line per change until the client goes
func (a *Agent) ServeControl(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		var reply string
		switch cmd := strings.TrimSpace(line); cmd {
		case "answer":
			reply = okOr(a.Answer())
		case "hangup":
			reply = okOr(a.Hangup())
		case "door":
			reply = okOr(a.Door())
		case "state":
			reply = a.statusLine(a.Status())
		case "watch":
			a.serveWatch(conn, r)
			return
		default:
			reply = "error unknown command " + strconv.Quote(cmd)
		}
		if _, err := io.WriteString(conn, reply+"\n"); err != nil {
			return
		}
	}
}

func (a *Agent) serveWatch(conn net.Conn, r *bufio.Reader) {
	ch, cur := a.watch()
	defer a.unwatch(ch)
	gone := make(chan struct{})
	go func() {
		io.Copy(io.Discard, r)
		close(gone)
	}()
	if _, err := io.WriteString(conn, a.statusLine(cur)+"\n"); err != nil {
		return
	}
	for {
		select {
		case s := <-ch:
			if _, err := io.WriteString(conn, a.statusLine(s)+"\n"); err != nil {
				return
			}
		case <-gone:
			return
		case <-a.stop:
			return
		}
	}
}

// statusLine is one line of state and watch: the state, and whether there is
// a door code to send, so the ring overlay offers to open the door only when
// it can.
func (a *Agent) statusLine(s Status) string {
	b, _ := json.Marshal(struct {
		Status
		Door bool `json:"door"`
	}{s, a.cfg.DoorCode != ""})
	return string(b)
}

func okOr(err error) string {
	if err != nil {
		return "error " + err.Error()
	}
	return "ok"
}
