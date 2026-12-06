// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

package main

import (
	"bufio"
	"bytes"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDetector stands in for da-wakeword: it records what it was fed and
// reports a detection when the test says so.
type fakeDetector struct {
	mu        sync.Mutex
	wakeWord  string
	offset    float64
	fed       int
	closed    bool
	detection chan string
}

func (d *fakeDetector) Feed(pcm []byte) error {
	d.mu.Lock()
	d.fed += len(pcm)
	d.mu.Unlock()
	return nil
}
func (d *fakeDetector) Detections() <-chan string { return d.detection }
func (d *fakeDetector) Close() error {
	d.mu.Lock()
	d.closed = true
	d.mu.Unlock()
	return nil
}
func (d *fakeDetector) bytesFed() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.fed
}

// fakePlayer stands in for pw-play.
type fakePlayer struct {
	mu                    sync.Mutex
	rate, width, channels int
	buf                   bytes.Buffer
	closed                bool
}

func (p *fakePlayer) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buf.Write(b)
}
func (p *fakePlayer) Close() error {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	return nil
}

type harness struct {
	t         *testing.T
	agent     *Agent
	mu        sync.Mutex
	detectors []*fakeDetector
	players   []*fakePlayer
	client    net.Conn
	reader    *bufio.Reader
}

var testWakeWords = []WakeWord{
	{ID: "okay_nabu", Phrase: "Okay Nabu", Languages: []string{"en"}},
	{ID: "alexa", Phrase: "Alexa", Languages: []string{"en"}},
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t}
	a, err := NewAgent(Config{
		WakeWords: testWakeWords,
		WakeWord:  "okay_nabu",
		NewDetector: func(id string, offset float64) (Detector, error) {
			d := &fakeDetector{wakeWord: id, offset: offset, detection: make(chan string, 1)}
			h.mu.Lock()
			h.detectors = append(h.detectors, d)
			h.mu.Unlock()
			return d, nil
		},
		NewPlayer: func(rate, width, channels int) (Player, error) {
			p := &fakePlayer{rate: rate, width: width, channels: channels}
			h.mu.Lock()
			h.players = append(h.players, p)
			h.mu.Unlock()
			return p, nil
		},
		PreRoll:         40 * time.Millisecond,
		ListenTimeout:   time.Hour,
		ResponseTimeout: time.Hour,
		ErrorHold:       10 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	h.agent = a
	go a.Run()
	t.Cleanup(a.Stop)
	return h
}

func (h *harness) detector() *fakeDetector {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.detectors[len(h.detectors)-1]
}

func (h *harness) player() *fakePlayer {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.players) == 0 {
		return nil
	}
	return h.players[len(h.players)-1]
}

// connect attaches a Wyoming client, as the daemon's tunnel does, and starts
// the satellite.
func (h *harness) connect() {
	h.t.Helper()
	server, client := net.Pipe()
	go h.agent.Serve(server)
	h.client = client
	h.reader = bufio.NewReader(client)
	h.send(Event{Type: "run-satellite"})
	h.waitFor(func() bool { return h.agent.satelliteRunning() })
}

func (h *harness) send(e Event) {
	h.t.Helper()
	if err := WriteEvent(h.client, e); err != nil {
		h.t.Fatalf("send %s: %v", e.Type, err)
	}
}

// next reads the next event the agent sent, skipping nothing.
func (h *harness) next() Event {
	h.t.Helper()
	h.client.SetReadDeadline(time.Now().Add(2 * time.Second))
	e, err := ReadEvent(h.reader)
	if err != nil {
		h.t.Fatalf("read event: %v", err)
	}
	return e
}

// none asserts the agent sends nothing for a moment.
func (h *harness) none() {
	h.t.Helper()
	h.client.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	if e, err := ReadEvent(h.reader); err == nil {
		h.t.Fatalf("unexpected event %s %v", e.Type, e.Data)
	}
	h.client.SetReadDeadline(time.Time{})
}

func (h *harness) waitFor(cond func() bool) {
	h.t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	h.t.Fatal("condition not met in time")
}

func (h *harness) waitState(want string) {
	h.t.Helper()
	h.waitFor(func() bool { return h.agent.State() == want })
}

// mic feeds 10 ms of audio filled with b.
func (h *harness) mic(b byte) { h.agent.Mic(bytes.Repeat([]byte{b}, 320)) }

func TestWyomingEventRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	in := Event{Type: "audio-chunk", Data: map[string]any{"rate": 16000.0}, Payload: []byte{1, 2, 3}}
	if err := WriteEvent(&buf, in); err != nil {
		t.Fatal(err)
	}
	header, _, _ := strings.Cut(buf.String(), "\n")
	if !strings.Contains(header, `"data_length"`) || !strings.Contains(header, `"payload_length":3`) {
		t.Fatalf("header %s lacks data_length/payload_length", header)
	}
	out, err := ReadEvent(bufio.NewReader(&buf))
	if err != nil {
		t.Fatal(err)
	}
	if out.Type != in.Type || out.Data["rate"] != 16000.0 || !bytes.Equal(out.Payload, in.Payload) {
		t.Fatalf("got %+v", out)
	}
}

func TestWyomingReadsInlineDataToo(t *testing.T) {
	// Older writers put data in the header line instead of after it.
	r := bufio.NewReader(strings.NewReader(`{"type":"transcript","data":{"text":"hi"}}` + "\n"))
	e, err := ReadEvent(r)
	if err != nil || e.Type != "transcript" || e.Data["text"] != "hi" {
		t.Fatalf("got %+v, %v", e, err)
	}
}

func TestDescribeListsTheActiveWakeWord(t *testing.T) {
	h := newHarness(t)
	h.connect()
	h.send(Event{Type: "describe"})
	e := h.next()
	if e.Type != "info" {
		t.Fatalf("got %s", e.Type)
	}
	sat, _ := e.Data["satellite"].(map[string]any)
	if sat == nil {
		t.Fatalf("info has no satellite: %v", e.Data)
	}
	if got := sat["active_wake_words"]; !equalJSON(got, []any{"okay_nabu"}) {
		t.Errorf("active_wake_words = %v", got)
	}
	if sat["supports_trigger"] != true {
		t.Errorf("supports_trigger = %v", sat["supports_trigger"])
	}
	wake, _ := e.Data["wake"].([]any)
	if len(wake) != 1 {
		t.Fatalf("wake = %v", e.Data["wake"])
	}
	models, _ := wake[0].(map[string]any)["models"].([]any)
	if len(models) != 2 || models[0].(map[string]any)["name"] != "okay_nabu" || models[0].(map[string]any)["phrase"] != "Okay Nabu" {
		t.Errorf("wake models = %v", models)
	}
}

func TestPingIsAnswered(t *testing.T) {
	h := newHarness(t)
	h.connect()
	h.send(Event{Type: "ping", Data: map[string]any{"text": "x"}})
	if e := h.next(); e.Type != "pong" || e.Data["text"] != "x" {
		t.Fatalf("got %s %v", e.Type, e.Data)
	}
}

func TestDetectionStreamsPreRollThenLiveAudio(t *testing.T) {
	h := newHarness(t)
	h.connect()
	for i := 0; i < 10; i++ {
		h.mic(byte(i)) // 100 ms of history; the pre-roll keeps the last 40
	}
	h.waitFor(func() bool { return h.detector().bytesFed() == 3200 })
	h.detector().detection <- "okay_nabu"

	if e := h.next(); e.Type != "detection" || e.Data["name"] != "okay_nabu" {
		t.Fatalf("want detection, got %s %v", e.Type, e.Data)
	}
	e := h.next()
	if e.Type != "run-pipeline" || e.Data["start_stage"] != "asr" || e.Data["end_stage"] != "tts" {
		t.Fatalf("want run-pipeline asr→tts, got %s %v", e.Type, e.Data)
	}
	if e := h.next(); e.Type != "audio-start" || e.Data["rate"] != 16000.0 || e.Data["width"] != 2.0 || e.Data["channels"] != 1.0 {
		t.Fatalf("want audio-start 16k/2/1, got %s %v", e.Type, e.Data)
	}
	var preroll []byte
	for len(preroll) < 1280 {
		e := h.next()
		if e.Type != "audio-chunk" {
			t.Fatalf("want audio-chunk, got %s", e.Type)
		}
		preroll = append(preroll, e.Payload...)
	}
	want := append(append(append(bytes.Repeat([]byte{6}, 320), bytes.Repeat([]byte{7}, 320)...), bytes.Repeat([]byte{8}, 320)...), bytes.Repeat([]byte{9}, 320)...)
	if !bytes.Equal(preroll, want) {
		t.Fatalf("pre-roll is not the last 40 ms before the detection")
	}
	h.waitState("listening")

	h.mic(42)
	if e := h.next(); e.Type != "audio-chunk" || !bytes.Equal(e.Payload, bytes.Repeat([]byte{42}, 320)) {
		t.Fatalf("live audio not streamed: %s", e.Type)
	}
	// Listening does not feed the wake word detector.
	if got := h.detector().bytesFed(); got != 3200 {
		t.Errorf("detector fed %d bytes while listening", got)
	}
}

func startListening(h *harness) {
	h.t.Helper()
	h.detector().detection <- "okay_nabu"
	for {
		if e := h.next(); e.Type == "audio-start" {
			break
		}
	}
	h.waitState("listening")
}

func TestTranscriptEndsTheRequest(t *testing.T) {
	h := newHarness(t)
	h.connect()
	startListening(h)
	h.send(Event{Type: "transcript", Data: map[string]any{"text": "turn on the light"}})
	if e := h.next(); e.Type != "audio-stop" {
		t.Fatalf("want audio-stop, got %s", e.Type)
	}
	h.waitState("processing")
	h.mic(1)
	h.none()
}

func TestVoiceStoppedEndsTheRequest(t *testing.T) {
	h := newHarness(t)
	h.connect()
	startListening(h)
	h.send(Event{Type: "voice-stopped"})
	if e := h.next(); e.Type != "audio-stop" {
		t.Fatalf("want audio-stop, got %s", e.Type)
	}
	h.waitState("processing")
}

func TestReplyIsPlayedThenReported(t *testing.T) {
	h := newHarness(t)
	h.connect()
	startListening(h)
	h.send(Event{Type: "transcript", Data: map[string]any{"text": "hi"}})
	h.next() // audio-stop
	fed := h.detector().bytesFed()

	h.send(Event{Type: "audio-start", Data: map[string]any{"rate": 22050, "width": 2, "channels": 1}})
	h.waitState("responding")
	h.send(Event{Type: "audio-chunk", Data: map[string]any{"rate": 22050, "width": 2, "channels": 1}, Payload: []byte("hello")})
	h.send(Event{Type: "audio-chunk", Data: map[string]any{"rate": 22050, "width": 2, "channels": 1}, Payload: []byte(" world")})
	h.mic(5) // the reply must not reach the wake word detector
	h.send(Event{Type: "audio-stop"})

	if e := h.next(); e.Type != "played" {
		t.Fatalf("want played, got %s", e.Type)
	}
	p := h.player()
	if p == nil || p.rate != 22050 || p.width != 2 || p.channels != 1 {
		t.Fatalf("player = %+v", p)
	}
	p.mu.Lock()
	got, closed := p.buf.String(), p.closed
	p.mu.Unlock()
	if got != "hello world" || !closed {
		t.Fatalf("played %q, closed %v", got, closed)
	}
	h.waitState("idle")
	if h.detector().bytesFed() != fed {
		t.Errorf("microphone fed to the detector while the reply played")
	}
	h.mic(6)
	h.waitFor(func() bool { return h.detector().bytesFed() == fed+320 })
}

func TestPipelineErrorReturnsToIdle(t *testing.T) {
	h := newHarness(t)
	h.connect()
	startListening(h)
	h.send(Event{Type: "error", Data: map[string]any{"text": "no stt", "code": "stt-no-text-recognized"}})
	h.waitState("idle")
}

func TestNothingIsStreamedWithoutAClient(t *testing.T) {
	h := newHarness(t)
	h.mic(1)
	h.detector().detection <- "okay_nabu"
	time.Sleep(50 * time.Millisecond)
	if s := h.agent.State(); s != "idle" {
		t.Fatalf("state %s without a client", s)
	}
}

func TestNothingIsStreamedWhileThePausedSatelliteIsConnected(t *testing.T) {
	h := newHarness(t)
	h.connect()
	h.send(Event{Type: "pause-satellite"})
	h.waitFor(func() bool { return !h.agent.satelliteRunning() })
	h.detector().detection <- "okay_nabu"
	h.none()
}

func TestPushToTalkRunsThePipelineWithoutADetection(t *testing.T) {
	h := newHarness(t)
	h.connect()
	if err := h.agent.PTT(); err != nil {
		t.Fatal(err)
	}
	e := h.next()
	if e.Type != "run-pipeline" || e.Data["start_stage"] != "asr" {
		t.Fatalf("want run-pipeline, got %s %v", e.Type, e.Data)
	}
	if e := h.next(); e.Type != "audio-start" {
		t.Fatalf("want audio-start, got %s", e.Type)
	}
	h.waitState("listening")
	// A second tap ends the request.
	if err := h.agent.PTT(); err != nil {
		t.Fatal(err)
	}
	if e := h.next(); e.Type != "audio-stop" {
		t.Fatalf("want audio-stop, got %s", e.Type)
	}
	h.waitState("processing")
}

func TestPushToTalkWithoutAClientFails(t *testing.T) {
	h := newHarness(t)
	if err := h.agent.PTT(); err == nil {
		t.Fatal("PTT without Home Assistant connected succeeded")
	}
}

func TestDisconnectGoesBackToIdle(t *testing.T) {
	h := newHarness(t)
	h.connect()
	startListening(h)
	h.client.Close()
	h.waitState("idle")
	h.waitFor(func() bool { return !h.agent.satelliteRunning() })
}

func TestChangingTheWakeWordRestartsTheDetector(t *testing.T) {
	h := newHarness(t)
	first := h.detector()
	if err := h.agent.SetWakeWord("alexa"); err != nil {
		t.Fatal(err)
	}
	h.waitFor(func() bool { return h.detector() != first })
	if d := h.detector(); d.wakeWord != "alexa" {
		t.Fatalf("detector for %s", d.wakeWord)
	}
	if !first.closed {
		t.Error("old detector left running")
	}
	if err := h.agent.SetWakeWord("hey_siri"); err == nil {
		t.Error("an unknown wake word was accepted")
	}
	if err := h.agent.SetSensitivity(-0.1); err != nil {
		t.Fatal(err)
	}
	h.waitFor(func() bool { return h.detector().offset == -0.1 })
	if err := h.agent.SetSensitivity(0.9); err == nil {
		t.Error("an out-of-range sensitivity was accepted")
	}
}

func TestControlProtocol(t *testing.T) {
	h := newHarness(t)
	h.connect()

	cmd := func(line string) string {
		t.Helper()
		server, client := net.Pipe()
		go h.agent.ServeControl(server)
		defer client.Close()
		client.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err := client.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
		reply, err := bufio.NewReader(client).ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(reply)
	}

	if got := cmd("wake-word alexa"); got != "ok" {
		t.Errorf("wake-word: %q", got)
	}
	if got := cmd("wake-word nope"); !strings.HasPrefix(got, "error ") {
		t.Errorf("unknown wake word: %q", got)
	}
	if got := cmd("sensitivity -0.05"); got != "ok" {
		t.Errorf("sensitivity: %q", got)
	}
	if got := cmd("frobnicate"); !strings.HasPrefix(got, "error ") {
		t.Errorf("unknown command: %q", got)
	}
	if got := cmd("state"); got != "state idle" {
		t.Errorf("state: %q", got)
	}

	// watch: the current state, then one line per change.
	server, client := net.Pipe()
	go h.agent.ServeControl(server)
	defer client.Close()
	client.SetDeadline(time.Now().Add(2 * time.Second))
	client.Write([]byte("watch\n"))
	r := bufio.NewReader(client)
	if line, _ := r.ReadString('\n'); line != "state idle\n" {
		t.Fatalf("watch first line %q", line)
	}
	if got := cmd("ptt"); got != "ok" {
		t.Fatalf("ptt: %q", got)
	}
	if line, _ := r.ReadString('\n'); line != "state listening\n" {
		t.Fatalf("watch after ptt %q", line)
	}
}

func equalJSON(a any, b []any) bool {
	l, ok := a.([]any)
	if !ok || len(l) != len(b) {
		return false
	}
	for i := range l {
		if l[i] != b[i] {
			return false
		}
	}
	return true
}
