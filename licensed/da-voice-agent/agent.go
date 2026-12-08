// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The states the agent publishes, to the daemon (and through it Home
// Assistant) and to the Waybar module.
const (
	stateIdle       = "idle"       // listening locally for the wake word
	stateListening  = "listening"  // streaming the microphone to Home Assistant
	stateProcessing = "processing" // request sent, waiting for the reply
	stateResponding = "responding" // playing the reply
	stateError      = "error"      // the last request failed, or the detector is down
)

// The microphone format: what pw-record is asked for, what da-wakeword reads,
// and what goes to Home Assistant.
const (
	micRate        = 16000
	micWidth       = 2
	micChannels    = 1
	micBytesPerSec = micRate * micWidth * micChannels
)

// WakeWord is one wake word the device ships, as the snapshot lists it.
type WakeWord struct {
	ID        string   `json:"id"`
	Phrase    string   `json:"phrase"`
	Languages []string `json:"languages"`
}

// Detector is the wake word detector: da-wakeword in production. Its
// Detections channel closes if it stops.
type Detector interface {
	Feed(pcm []byte) error
	Detections() <-chan string
	Close() error
}

// Player plays one reply: pw-play in production. Close returns once the audio
// has played.
type Player interface {
	io.Writer
	Close() error
}

// Config is everything the agent needs from outside.
type Config struct {
	WakeWords   []WakeWord
	WakeWord    string
	Sensitivity float64

	NewDetector func(wakeWord string, sensitivity float64) (Detector, error)
	NewPlayer   func(rate, width, channels int) (Player, error)

	// Audio from before the detection sent along with the request, so the
	// first syllable of a command said straight after the wake word is not
	// lost.
	PreRoll time.Duration
	// How long a request may stream before the agent ends it, and how long it
	// waits for a reply after that.
	ListenTimeout   time.Duration
	ResponseTimeout time.Duration
	// How long the error state shows before going back to idle.
	ErrorHold time.Duration

	// Shown in Home Assistant's Wyoming info.
	Name    string
	Version string
}

// maxSensitivity bounds the offset to the model's probability cutoff, as
// da-wakeword's --cutoff-offset does.
const maxSensitivity = 0.5

var errNoClient = errors.New("Home Assistant is not connected to the voice assistant")

type wyomingClient struct {
	conn    net.Conn
	out     chan Event
	running bool // between run-satellite and pause-satellite
}

// Agent is the voice assistant: it feeds the microphone to the wake word
// detector, and once the wake word is heard streams the request to the
// Wyoming client (Home Assistant, through the daemon's tunnel) and plays its
// reply. One goroutine (Run) owns all of the state; everything else posts to
// it.
type Agent struct {
	cfg Config

	calls chan func()
	mic   chan []byte
	stop  chan struct{}
	once  sync.Once

	// Owned by Run.
	state       string
	client      *wyomingClient
	detector    Detector
	detections  <-chan string
	wakeWord    string
	sensitivity float64
	preroll     []byte
	streamed    int // bytes of microphone audio sent in this request
	playback    chan []byte
	timerGen    int
	watchers    map[chan string]struct{}

	// Read from any goroutine.
	mu         sync.Mutex
	published  string
	runningPub bool
}

// NewAgent checks the configuration and starts the detector.
func NewAgent(cfg Config) (*Agent, error) {
	if !slices.ContainsFunc(cfg.WakeWords, func(w WakeWord) bool { return w.ID == cfg.WakeWord }) {
		return nil, fmt.Errorf("wake word %q is not one of the installed models", cfg.WakeWord)
	}
	if cfg.Sensitivity < -maxSensitivity || cfg.Sensitivity > maxSensitivity {
		return nil, fmt.Errorf("sensitivity %v is outside ±%v", cfg.Sensitivity, maxSensitivity)
	}
	a := &Agent{
		cfg:         cfg,
		calls:       make(chan func(), 16),
		mic:         make(chan []byte, 64),
		stop:        make(chan struct{}),
		state:       stateIdle,
		published:   stateIdle,
		wakeWord:    cfg.WakeWord,
		sensitivity: cfg.Sensitivity,
		watchers:    map[chan string]struct{}{},
	}
	if err := a.startDetector(); err != nil {
		return nil, err
	}
	return a, nil
}

// Run is the agent's loop. It returns after Stop.
func (a *Agent) Run() {
	for {
		select {
		case <-a.stop:
			if a.detector != nil {
				a.detector.Close()
			}
			if a.playback != nil {
				close(a.playback)
				a.playback = nil
			}
			if a.client != nil {
				a.client.conn.Close()
			}
			return
		case f := <-a.calls:
			f()
		case chunk := <-a.mic:
			a.onMic(chunk)
		case id, ok := <-a.detections:
			if !ok {
				a.detections = nil
				a.detectorFailed()
				continue
			}
			a.onDetection(id)
		}
	}
}

// Stop ends Run.
func (a *Agent) Stop() { a.once.Do(func() { close(a.stop) }) }

// do runs f on the loop.
func (a *Agent) do(f func()) {
	select {
	case a.calls <- f:
	case <-a.stop:
	}
}

// call runs f on the loop and returns its error.
func (a *Agent) call(f func() error) error {
	done := make(chan error, 1)
	a.do(func() { done <- f() })
	select {
	case err := <-done:
		return err
	case <-a.stop:
		return errors.New("voice agent stopped")
	}
}

// Mic hands the agent the next piece of microphone audio. It never blocks: if
// the loop falls behind, audio is dropped rather than letting pw-record's
// buffer overflow.
func (a *Agent) Mic(chunk []byte) {
	select {
	case a.mic <- chunk:
	default:
	}
}

// State is the published state.
func (a *Agent) State() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.published
}

func (a *Agent) satelliteRunning() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.runningPub
}

func (a *Agent) setState(s string) {
	if a.state == s {
		return
	}
	log.Printf("state: %s", s)
	a.state = s
	a.mu.Lock()
	a.published = s
	a.mu.Unlock()
	for w := range a.watchers {
		select {
		case w <- s:
		default:
		}
	}
	if s == stateError {
		a.arm(a.cfg.ErrorHold)
	}
}

func (a *Agent) setRunning(on bool) {
	if a.client != nil {
		a.client.running = on
	}
	a.mu.Lock()
	a.runningPub = on
	a.mu.Unlock()
}

// arm (re)starts the one timer the current state has; a timer from an earlier
// state is ignored when it fires.
func (a *Agent) arm(d time.Duration) {
	a.timerGen++
	gen := a.timerGen
	time.AfterFunc(d, func() {
		a.do(func() {
			if gen == a.timerGen {
				a.onTimeout()
			}
		})
	})
}

func (a *Agent) disarm() { a.timerGen++ }

func (a *Agent) onTimeout() {
	switch a.state {
	case stateListening:
		log.Printf("no end of speech after %s; ending the request", a.cfg.ListenTimeout)
		a.stopStreaming()
	case stateProcessing:
		log.Printf("no reply after %s", a.cfg.ResponseTimeout)
		a.setState(stateIdle)
	case stateError:
		a.setState(stateIdle)
	}
}

// --- the microphone and the detector

func (a *Agent) onMic(chunk []byte) {
	max := int(a.cfg.PreRoll.Seconds() * micBytesPerSec)
	max -= max % (micWidth * micChannels)
	if max > 0 {
		a.preroll = append(a.preroll, chunk...)
		if over := len(a.preroll) - max; over > 0 {
			a.preroll = append(a.preroll[:0], a.preroll[over:]...)
		}
	}

	switch a.state {
	case stateIdle, stateError:
		if a.detector != nil {
			if err := a.detector.Feed(chunk); err != nil {
				log.Printf("wake word detector: %v", err)
			}
		}
	case stateListening:
		a.sendAudio(chunk)
	}
	// Processing and responding: the microphone is ignored, so the reply
	// cannot wake the assistant again.
}

func (a *Agent) startDetector() error {
	d, err := a.cfg.NewDetector(a.wakeWord, a.sensitivity)
	if err != nil {
		return fmt.Errorf("start wake word detector: %w", err)
	}
	a.detector = d
	a.detections = d.Detections()
	return nil
}

func (a *Agent) restartDetector() error {
	if a.detector != nil {
		a.detections = nil
		a.detector.Close()
		a.detector = nil
	}
	return a.startDetector()
}

// detectorFailed handles a detector that stopped by itself: show the error and
// try again shortly.
func (a *Agent) detectorFailed() {
	log.Printf("wake word detector stopped; restarting it")
	a.detector = nil
	a.setState(stateError)
	time.AfterFunc(2*time.Second, func() {
		a.do(func() {
			if a.detector != nil {
				return
			}
			if err := a.startDetector(); err != nil {
				log.Print(err)
				a.detectorFailed()
			}
		})
	})
}

func (a *Agent) onDetection(id string) {
	if a.state != stateIdle {
		return
	}
	if a.client == nil || !a.client.running {
		log.Printf("heard %s, but Home Assistant is not connected", id)
		return
	}
	log.Printf("heard %s", id)
	a.send(Event{Type: "detection", Data: map[string]any{"name": id, "timestamp": 0}})
	a.startStreaming(true)
}

// --- a request

func (a *Agent) startStreaming(withPreroll bool) {
	a.streamed = 0
	a.send(Event{Type: "run-pipeline", Data: map[string]any{
		"start_stage":    "asr",
		"end_stage":      "tts",
		"restart_on_end": false,
	}})
	a.send(Event{Type: "audio-start", Data: audioData(0)})
	if withPreroll && len(a.preroll) > 0 {
		a.sendAudio(slices.Clone(a.preroll))
	}
	a.setState(stateListening)
	a.arm(a.cfg.ListenTimeout)
}

func (a *Agent) sendAudio(chunk []byte) {
	ms := a.streamed * 1000 / micBytesPerSec
	a.streamed += len(chunk)
	a.send(Event{Type: "audio-chunk", Data: audioData(ms), Payload: chunk})
}

func audioData(timestampMs int) map[string]any {
	return map[string]any{"rate": micRate, "width": micWidth, "channels": micChannels, "timestamp": timestampMs}
}

// stopStreaming ends the request's audio and waits for the reply.
func (a *Agent) stopStreaming() {
	a.send(Event{Type: "audio-stop", Data: map[string]any{"timestamp": a.streamed * 1000 / micBytesPerSec}})
	a.setState(stateProcessing)
	a.arm(a.cfg.ResponseTimeout)
}

// --- the reply

func (a *Agent) startPlayback(e Event) {
	if a.state == stateListening {
		a.send(Event{Type: "audio-stop"})
	}
	a.endPlayback()
	rate := intField(e.Data, "rate", 22050)
	width := intField(e.Data, "width", 2)
	channels := intField(e.Data, "channels", 1)
	p, err := a.cfg.NewPlayer(rate, width, channels)
	if err != nil {
		log.Printf("play reply: %v", err)
		a.setState(stateError)
		return
	}
	queue := make(chan []byte, 1024)
	a.playback = queue
	a.disarm()
	a.setState(stateResponding)
	// Writes to the player block at the speed the audio plays; Home Assistant
	// sends faster than that, so a goroutine of its own takes them.
	go func() {
		for b := range queue {
			if _, err := p.Write(b); err != nil {
				log.Printf("play reply: %v", err)
				for range queue {
				}
				break
			}
		}
		if err := p.Close(); err != nil {
			log.Printf("play reply: %v", err)
		}
		a.do(func() { a.played(queue) })
	}()
}

func (a *Agent) played(queue chan []byte) {
	if a.playback != nil && a.playback != queue {
		return // a newer reply has started
	}
	a.playback = nil
	a.send(Event{Type: "played"})
	if a.state == stateResponding {
		a.setState(stateIdle)
	}
}

// endPlayback lets the current reply finish what it has and stop.
func (a *Agent) endPlayback() {
	if a.playback != nil {
		close(a.playback)
		a.playback = nil
	}
}

// --- the Wyoming client

// Serve speaks Wyoming with one client (the daemon's tunnel, i.e. Home
// Assistant) until it goes away. A second client while one is connected is
// turned away.
func (a *Agent) Serve(conn net.Conn) {
	c := &wyomingClient{conn: conn, out: make(chan Event, 256)}
	if err := a.call(func() error {
		if a.client != nil {
			return errors.New("another client is connected")
		}
		a.client = c
		return nil
	}); err != nil {
		log.Printf("wyoming: refusing a client: %v", err)
		conn.Close()
		return
	}
	log.Printf("wyoming: client connected")

	go func() {
		for e := range c.out {
			if err := WriteEvent(conn, e); err != nil {
				conn.Close()
				for range c.out {
				}
				return
			}
		}
	}()

	r := bufio.NewReader(conn)
	for {
		e, err := ReadEvent(r)
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
				log.Printf("wyoming: %v", err)
			}
			break
		}
		a.do(func() { a.onClientEvent(c, e) })
	}
	a.do(func() { a.dropClient(c) })
	conn.Close()
	log.Printf("wyoming: client gone")
}

func (a *Agent) send(e Event) {
	c := a.client
	if c == nil {
		return
	}
	select {
	case c.out <- e:
	default:
		// The client is not reading. Audio can be lost; anything else losing
		// its place in the conversation means starting over.
		if e.Type != "audio-chunk" {
			log.Printf("wyoming: client not reading; dropping it")
			c.conn.Close()
		}
	}
}

func (a *Agent) dropClient(c *wyomingClient) {
	if a.client != c {
		return
	}
	a.setRunning(false)
	a.client = nil
	close(c.out)
	a.endPlayback()
	a.disarm()
	a.setState(stateIdle)
}

func (a *Agent) onClientEvent(c *wyomingClient, e Event) {
	if a.client != c {
		return
	}
	switch e.Type {
	case "run-satellite":
		a.setRunning(true)
	case "pause-satellite":
		a.setRunning(false)
		if a.state == stateListening {
			a.send(Event{Type: "audio-stop"})
		}
		a.endPlayback()
		a.disarm()
		a.setState(stateIdle)
	case "describe":
		a.send(a.info())
	case "ping":
		a.send(Event{Type: "pong", Data: map[string]any{"text": e.Data["text"]}})
	case "transcript", "voice-stopped":
		if a.state == stateListening {
			a.stopStreaming()
		}
	case "error":
		log.Printf("Home Assistant: %v (%v)", e.Data["text"], e.Data["code"])
		if a.state == stateListening {
			a.send(Event{Type: "audio-stop"})
		}
		a.endPlayback()
		if a.state != stateIdle {
			a.setState(stateError)
		}
	case "audio-start":
		if a.state != stateIdle {
			a.startPlayback(e)
		}
	case "audio-chunk":
		if a.playback != nil && len(e.Payload) > 0 {
			select {
			case a.playback <- e.Payload:
			default:
				log.Printf("play reply: falling behind; dropping audio")
			}
		}
	case "audio-stop":
		a.endPlayback()
	}
	// Everything else (detect, transcribe, voice-started, synthesize, timers)
	// needs no answer from a satellite that plays the reply it is sent.
}

func (a *Agent) info() Event {
	attribution := map[string]any{"name": "Dashboard Assistant", "url": "https://dashboardassistant.org"}
	models := []any{}
	for _, w := range a.cfg.WakeWords {
		models = append(models, map[string]any{
			"name":        w.ID,
			"attribution": map[string]any{"name": "microWakeWord", "url": "https://github.com/kahrendt/microWakeWord"},
			"installed":   true,
			"description": w.Phrase,
			"version":     nil,
			"languages":   w.Languages,
			"phrase":      w.Phrase,
		})
	}
	return Event{Type: "info", Data: map[string]any{
		"asr":    []any{},
		"tts":    []any{},
		"handle": []any{},
		"intent": []any{},
		"wake": []any{map[string]any{
			"name":        "da-wakeword",
			"attribution": attribution,
			"installed":   true,
			"description": "microWakeWord on the device",
			"version":     a.cfg.Version,
			"models":      models,
		}},
		"mic": []any{},
		"snd": []any{},
		"satellite": map[string]any{
			"name":                  a.cfg.Name,
			"attribution":           attribution,
			"installed":             true,
			"description":           "Dashboard Assistant voice assistant",
			"version":               a.cfg.Version,
			"area":                  nil,
			"has_vad":               false,
			"active_wake_words":     []string{a.wakeWord},
			"max_active_wake_words": 1,
			"supports_trigger":      true,
		},
	}}
}

// --- commands from the daemon and the Waybar module

// PTT starts a request without the wake word, or ends the one that is
// streaming.
func (a *Agent) PTT() error {
	return a.call(func() error {
		if a.client == nil || !a.client.running {
			return errNoClient
		}
		switch a.state {
		case stateIdle, stateError:
			a.startStreaming(false)
		case stateListening:
			a.stopStreaming()
		}
		return nil
	})
}

// SetWakeWord switches to another installed wake word.
func (a *Agent) SetWakeWord(id string) error {
	if !slices.ContainsFunc(a.cfg.WakeWords, func(w WakeWord) bool { return w.ID == id }) {
		return fmt.Errorf("no wake word %q", id)
	}
	return a.call(func() error {
		if id == a.wakeWord && a.detector != nil {
			return nil
		}
		a.wakeWord = id
		return a.restartDetector()
	})
}

// SetSensitivity changes the offset to the model's probability cutoff.
func (a *Agent) SetSensitivity(s float64) error {
	if s < -maxSensitivity || s > maxSensitivity {
		return fmt.Errorf("sensitivity %v is outside ±%v", s, maxSensitivity)
	}
	return a.call(func() error {
		if s == a.sensitivity && a.detector != nil {
			return nil
		}
		a.sensitivity = s
		return a.restartDetector()
	})
}

// watch subscribes to state changes. The channel gets the state after each
// change; a slow reader misses intermediate ones.
func (a *Agent) watch() (chan string, string) {
	ch := make(chan string, 16)
	var cur string
	a.call(func() error {
		a.watchers[ch] = struct{}{}
		cur = a.state
		return nil
	})
	return ch, cur
}

func (a *Agent) unwatch(ch chan string) {
	a.do(func() { delete(a.watchers, ch) })
}

// ServeControl speaks the control protocol with one client, one command per
// line:
//
//	wake-word <id>     → ok | error <why>
//	sensitivity <f>    → ok | error <why>
//	ptt                → ok | error <why>
//	state              → state <state>
//	watch              → state <state>, then a line per change until the client goes
func (a *Agent) ServeControl(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd, arg, _ := strings.Cut(strings.TrimSpace(line), " ")
		var reply string
		switch cmd {
		case "wake-word":
			reply = okOr(a.SetWakeWord(arg))
		case "sensitivity":
			s, err := strconv.ParseFloat(arg, 64)
			if err != nil {
				reply = "error sensitivity is not a number"
			} else {
				reply = okOr(a.SetSensitivity(s))
			}
		case "ptt":
			reply = okOr(a.PTT())
		case "state":
			reply = "state " + a.State()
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
	if _, err := io.WriteString(conn, "state "+cur+"\n"); err != nil {
		return
	}
	for {
		select {
		case s := <-ch:
			if _, err := io.WriteString(conn, "state "+s+"\n"); err != nil {
				return
			}
		case <-gone:
			return
		case <-a.stop:
			return
		}
	}
}

func okOr(err error) string {
	if err != nil {
		return "error " + err.Error()
	}
	return "ok"
}
