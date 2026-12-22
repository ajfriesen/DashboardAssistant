// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"os/exec"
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
	stateRinging      = "ringing"      // a call comes in: a ring, or anyone else's call
	stateCalling      = "calling"      // the device called out, and the far end has not answered
	stateInCall       = "in_call"      // answered: the microphone is open
	stateError        = "error"        // baresip is gone
)

// Status is what the agent publishes: the state, and who rings or talks.
// Number is the caller's number, the user part of its SIP address. Ring says
// the call is from the door station; any other call is answered and hung up
// the same, but the door is never opened to it. Outgoing says the device
// placed the call (Dial): Caller and Number are then the number called, and
// the call is never a ring, even to the door station's number.
type Status struct {
	State    string `json:"state"`
	Caller   string `json:"caller"`
	Number   string `json:"number"`
	Ring     bool   `json:"ring"`
	Outgoing bool   `json:"outgoing"`
}

// Baresip is the agent's view of baresip: its events, and its commands. A Ctrl
// in production.
type Baresip interface {
	Events() <-chan Event
	Command(cmd, params string) error
}

// Config is everything the agent needs from outside.
type Config struct {
	Camera, Decoder string
	DoorCode        string
	// The door station's number, as the registrar presents it: its calls are
	// rings, and the only ones the door code goes to. Empty, nobody's are.
	DoorStation string
	// The registration interval asked for, in seconds, and how often to ask
	// again while the registrar has not taken the account.
	RegInterval int
	RetryEvery  time.Duration
	// How long a call may last before the agent ends it; 0 is maxCall.
	MaxCall time.Duration
	// How long an outgoing call may last; 0 is maxOutgoingCall.
	MaxOutgoingCall time.Duration
}

// maxCall is how long a call may last: the microphone is open while it does,
// and a talk at the door is not a phone call. The ring overlay goes after the
// same time (STUCK in licensed/da-intercom-overlay), so a call never goes on
// without a Hang up on the screen.
const maxCall = 15 * time.Minute

// maxOutgoingCall is the same for a call the device placed: the person
// calling chose it, so it may go on longer. The ring overlay's limit for it
// is the same (STUCK in licensed/da-intercom-overlay).
const maxOutgoingCall = 60 * time.Minute

var (
	errNotRinging = errors.New("nothing is ringing")
	errNoCall     = errors.New("there is no call")
	errNotInCall  = errors.New("the call has not been answered")
	errNoDoorCode = errors.New("no door code is set")
	errNotARing   = errors.New("the call is not from the door station")

	errBusy          = errors.New("a call is already under way")
	errNotRegistered = errors.New("the registrar has not taken the account")
	errBadNumber     = errors.New("a number is 1 to 32 of 0-9, * and #, with an optional leading +")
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
	videoMu    sync.Mutex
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
	if cfg.MaxOutgoingCall == 0 {
		cfg.MaxOutgoingCall = maxOutgoingCall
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
		number := callerNumber(ev.PeerURI)
		caller := ev.PeerName
		if caller == "" {
			caller = number
		}
		if caller == "" {
			caller = ev.PeerURI
		}
		// Every call comes through the registrar (filter_registrar), which
		// puts the caller's number in its address: the door station cannot
		// be posed as by anyone but the registrar.
		ring := a.cfg.DoorStation != "" && number == a.cfg.DoorStation
		a.set(Status{State: stateRinging, Caller: caller, Number: number, Ring: ring})
	case "CALL_OUTGOING":
		if a.call != "" {
			// call_max_calls turns away only incoming calls, so baresip
			// places a dial while it holds a ring the agent has not yet
			// read, or a second dial racing the first. End that call by
			// its id, any state it is in, and leave the one the agent
			// follows alone: no call goes on that the screen does not show.
			id := ev.ID
			log.Printf("a second call went out: hanging it up")
			go func() {
				if err := a.b.Command("hangup", id); err != nil {
					log.Printf("hang up the second call: %v", err)
				}
			}()
			return
		}
		a.call = ev.ID
		number := callerNumber(ev.PeerURI)
		a.set(Status{State: stateCalling, Caller: number, Number: number, Outgoing: true})
	case "CALL_ESTABLISHED":
		if ev.ID == a.call {
			s := a.status
			s.State = stateInCall
			a.set(s)
			limit := a.cfg.MaxCall
			if s.Outgoing {
				limit = a.cfg.MaxOutgoingCall
			}
			time.AfterFunc(limit, func() { a.do(func() { a.endLongCall(ev.ID, limit) }) })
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
func (a *Agent) endLongCall(id string, limit time.Duration) {
	if a.call != id || a.status.State != stateInCall {
		return
	}
	outgoing := a.status.Outgoing
	log.Printf("the call has lasted %v: hanging up", limit)
	// Outside the loop, which goes on following events while baresip answers.
	go func() {
		if err := a.b.Command(hangupCommand(outgoing), ""); err != nil {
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
		return hangupCommand(a.status.Outgoing), "", nil
	})
}

// hangupCommand is baresip's command to end the call. Its "hangup" ends the
// call the menu selected, and an outgoing call is never selected ("no active
// call"), so those are ended with "hangupall"; the agent holds one call.
func hangupCommand(outgoing bool) string {
	if outgoing {
		return "hangupall"
	}
	return "hangup"
}

// Dial places a call to number through the registrar. The call itself shows
// as the CALL_OUTGOING event.
func (a *Agent) Dial(number string) error {
	return a.command(func() (string, string, error) {
		switch {
		case !validNumber(number):
			return "", "", errBadNumber
		case !a.registered:
			return "", "", errNotRegistered
		case a.call != "":
			return "", "", errBusy
		}
		// baresip completes a bare number with the account's registrar.
		return "dial", number, nil
	})
}

// validNumber is the rule for a number the device may dial: 1 to 32 of 0-9,
// * and #, with an optional leading +. The same rule lives in
// licensed/intercom/validate.go; keep the two alike.
func validNumber(n string) bool {
	if n == "" || len(n) > 32 {
		return false
	}
	for i := 0; i < len(n); i++ {
		c := n[i]
		if !(c >= '0' && c <= '9' || c == '*' || c == '#' || c == '+' && i == 0) {
			return false
		}
	}
	return len(n) > 1 || n != "+"
}

// Door sends the door code to the door station during a call from it, and
// never to anyone else: the code opens the door.
func (a *Agent) Door() error {
	return a.command(func() (string, string, error) {
		switch {
		case a.cfg.DoorCode == "":
			return "", "", errNoDoorCode
		case a.status.State != stateInCall:
			return "", "", errNotInCall
		case !a.status.Ring:
			return "", "", errNotARing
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
//	dial <n> → ok | error <why>; n is the rest of the line, as is
//	state    → {"state": …, "caller": …, "number": …, "ring": …, "outgoing": …, "door": …}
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
		cmd := strings.TrimSpace(line)
		number, isDial := strings.CutPrefix(cmd, "dial ")
		switch cmd {
		case "answer":
			reply = okOr(a.Answer())
		case "hangup":
			reply = okOr(a.Hangup())
		case "door":
			reply = okOr(a.Door())
		case "state":
			reply = a.statusLine(a.Status())
		case "video":
			a.video(conn, r)
			return
		case "watch":
			a.serveWatch(conn, r)
			return
		default:
			if isDial {
				reply = okOr(a.Dial(number))
				break
			}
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

// statusLine is one line of state and watch: the state, and whether the door
// can be opened from this call (a door code is set and the call is a ring), so
// the ring overlay offers it only when it can.
func (a *Agent) statusLine(s Status) string {
	b, _ := json.Marshal(struct {
		Status
		Video bool `json:"video,omitempty"`
		Door  bool `json:"door"`
	}{s, a.cfg.Camera != "" && s.Ring, a.cfg.DoorCode != "" && s.Ring})
	return string(b)
}

func okOr(err error) string {
	if err != nil {
		return "error " + err.Error()
	}
	return "ok"
}

// callerNumber is the user part of a SIP address, the number a registrar
// gives each phone and door station: "21" of "sip:21@fritz.box;user=phone".
// A tel: URI is all number. An address without a user part has none.
func callerNumber(uri string) string {
	uri = strings.Trim(strings.TrimSpace(uri), "<>")
	scheme, rest, ok := strings.Cut(uri, ":")
	if !ok {
		return ""
	}
	switch strings.ToLower(scheme) {
	case "tel":
		number, _, _ := strings.Cut(rest, ";")
		return number
	case "sip", "sips":
		user, _, ok := strings.Cut(rest, "@")
		if !ok {
			return ""
		}
		// A user part may carry a password (user:password@host).
		user, _, _ = strings.Cut(user, ":")
		return user
	}
	return ""
}

// video streams one preview over its own control connection. Never hold the
// call loop up behind a camera or a slow reader. End the decoder on hangup,
// disconnect or agent shutdown, even if it is waiting for its first packet.
func (a *Agent) video(conn net.Conn, r *bufio.Reader) {
	if a.cfg.Camera == "" || a.cfg.Decoder == "" || !a.videoMu.TryLock() {
		return
	}
	defer a.videoMu.Unlock()
	changes, current := a.watch()
	defer a.unwatch(changes)
	if !current.Ring {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, a.cfg.Decoder)
	cmd.Env = []string{}
	cmd.Stdin = strings.NewReader(a.cfg.Camera)
	cmd.Stdout = conn
	if cmd.Start() != nil {
		return
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	go func() { _, _ = r.ReadByte(); cancel() }()
	for {
		select {
		case s := <-changes:
			if s.Ring {
				continue
			}
		case <-a.stop:
		case <-ctx.Done():
		case <-done:
			return
		}
		cancel()
		conn.Close()
		<-done
		return
	}
}
