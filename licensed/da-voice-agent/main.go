// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

// da-voice-agent: the device's voice assistant (docs/adr/0018).
//
//	da-voice-agent run [flags]   the agent itself (licensed/voice.nix)
//	da-voice-agent ptt           start a request without the wake word, or end one
//	da-voice-agent state         print the current state
//	da-voice-agent bar           the Waybar module: one JSON line per state change
//
// The agent records from PipeWire's default source with pw-record, feeds
// da-wakeword, and serves the Wyoming satellite protocol on a Unix socket,
// which the daemon tunnels to Home Assistant. It plays replies with pw-play on
// the default sink. It needs no network, only Unix sockets.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	defaultSocket  = "/run/da-voice/wyoming.sock"
	defaultControl = "/run/da-voice/control.sock"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "run":
		run(os.Args[2:])
	case "ptt":
		os.Exit(command(os.Args[2:], "ptt"))
	case "state":
		os.Exit(command(os.Args[2:], "state"))
	case "bar":
		bar(os.Args[2:])
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: da-voice-agent run|ptt|state|bar [flags]")
	os.Exit(2)
}

func run(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	modelsDir := fs.String("models-dir", "", "directory of wake word manifests (<id>.json)")
	wakeWords := fs.String("wake-words", "", "comma-separated wake word ids to offer")
	defaultWake := fs.String("default-wake-word", "", "wake word when none is chosen")
	wakeWord := fs.String("wake-word", os.Getenv("DA_VOICE_WAKE_WORD"), "the active wake word (default $DA_VOICE_WAKE_WORD)")
	sensitivity := fs.Float64("sensitivity", envFloat("DA_VOICE_SENSITIVITY"), "offset to the model's cutoff (default $DA_VOICE_SENSITIVITY)")
	wakewordBin := fs.String("da-wakeword", "da-wakeword", "the wake word detector")
	recordCmd := fs.String("pw-record", "pw-record", "PipeWire's recorder")
	playCmd := fs.String("pw-play", "pw-play", "PipeWire's player")
	socket := fs.String("socket", defaultSocket, "Wyoming socket")
	control := fs.String("control", defaultControl, "control socket")
	group := fs.String("socket-group", "", "group to give the sockets (mode 0660)")
	controlGroup := fs.String("control-group", "", "group to give the control socket instead (default --socket-group)")
	name := fs.String("name", "Dashboard Assistant", "satellite name shown in Home Assistant")
	preRoll := fs.Duration("pre-roll", 300*time.Millisecond, "audio from before the wake word sent with the request")
	fs.Parse(args)

	words, err := loadWakeWords(*modelsDir, strings.Split(*wakeWords, ","))
	if err != nil {
		log.Fatal(err)
	}
	active := *wakeWord
	if !hasWakeWord(words, active) {
		if active != "" {
			log.Printf("wake word %q is not installed; using %q", active, *defaultWake)
		}
		active = *defaultWake
	}
	if *sensitivity < -maxSensitivity || *sensitivity > maxSensitivity {
		log.Printf("sensitivity %v is outside ±%v; using 0", *sensitivity, maxSensitivity)
		*sensitivity = 0
	}

	agent, err := NewAgent(Config{
		WakeWords:   words,
		WakeWord:    active,
		Sensitivity: *sensitivity,
		NewDetector: func(id string, offset float64) (Detector, error) {
			return startDetector(*wakewordBin, filepath.Join(*modelsDir, id+".json"), offset)
		},
		NewPlayer: func(rate, width, channels int) (Player, error) {
			return startPlayer(*playCmd, rate, width, channels)
		},
		PreRoll:         *preRoll,
		ListenTimeout:   15 * time.Second,
		ResponseTimeout: 30 * time.Second,
		ErrorHold:       3 * time.Second,
		Name:            *name,
		Version:         "1",
	})
	if err != nil {
		log.Fatal(err)
	}
	go agent.Run()

	gid := lookupGroup(*group)
	controlGid := gid
	if *controlGroup != "" {
		controlGid = lookupGroup(*controlGroup)
	}
	wyoming := listen(*socket, gid)
	ctl := listen(*control, controlGid)
	go accept(wyoming, agent.Serve)
	go accept(ctl, agent.ServeControl)

	mic, err := startMic(*recordCmd)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("listening for %s", active)

	done := make(chan error, 1)
	go func() { done <- mic.feed(agent) }()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	select {
	case err := <-done:
		agent.Stop()
		log.Fatalf("microphone: %v", err) // systemd restarts the agent
	case <-sig:
		mic.stop()
		agent.Stop()
	}
}

func envFloat(key string) float64 {
	f, _ := strconv.ParseFloat(os.Getenv(key), 64)
	return f
}

func hasWakeWord(words []WakeWord, id string) bool {
	for _, w := range words {
		if w.ID == id {
			return true
		}
	}
	return false
}

// loadWakeWords reads each wake word's phrase and languages from its manifest.
func loadWakeWords(dir string, ids []string) ([]WakeWord, error) {
	var words []WakeWord
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, id+".json"))
		if err != nil {
			return nil, fmt.Errorf("wake word %s: %w", id, err)
		}
		var m struct {
			WakeWord  string   `json:"wake_word"`
			Languages []string `json:"trained_languages"`
		}
		if err := json.Unmarshal(b, &m); err != nil {
			return nil, fmt.Errorf("wake word %s: %w", id, err)
		}
		if m.Languages == nil {
			m.Languages = []string{}
		}
		words = append(words, WakeWord{ID: id, Phrase: m.WakeWord, Languages: m.Languages})
	}
	if len(words) == 0 {
		return nil, fmt.Errorf("no wake words given")
	}
	return words, nil
}

// listen opens a Unix socket readable and writable by its owner and gid only.
// lookupGroup is a group's id, or -1 to leave the process's own.
func lookupGroup(name string) int {
	if name == "" {
		return -1
	}
	g, err := user.LookupGroup(name)
	if err != nil {
		log.Fatalf("socket group: %v", err)
	}
	gid, _ := strconv.Atoi(g.Gid)
	return gid
}

func listen(path string, gid int) net.Listener {
	os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		log.Fatal(err)
	}
	if gid >= 0 {
		if err := os.Chown(path, -1, gid); err != nil {
			log.Fatal(err)
		}
	}
	if err := os.Chmod(path, 0o660); err != nil {
		log.Fatal(err)
	}
	return l
}

func accept(l net.Listener, serve func(net.Conn)) {
	for {
		c, err := l.Accept()
		if err != nil {
			log.Fatal(err)
		}
		go serve(c)
	}
}

// --- the microphone: pw-record

type micProcess struct {
	cmd *exec.Cmd
	out io.ReadCloser
}

func startMic(bin string) (*micProcess, error) {
	cmd := exec.Command(bin, "--raw", "--rate", strconv.Itoa(micRate), "--channels", strconv.Itoa(micChannels), "--format", "s16", "-")
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", bin, err)
	}
	return &micProcess{cmd: cmd, out: out}, nil
}

// feed hands the agent 10 ms at a time until pw-record stops.
func (m *micProcess) feed(a *Agent) error {
	const chunk = micBytesPerSec / 100
	for {
		buf := make([]byte, chunk)
		if _, err := io.ReadFull(m.out, buf); err != nil {
			m.cmd.Wait()
			return fmt.Errorf("pw-record stopped: %w", err)
		}
		a.Mic(buf)
	}
}

func (m *micProcess) stop() {
	m.cmd.Process.Signal(syscall.SIGTERM)
}

// --- the wake word detector: da-wakeword

type processDetector struct {
	cmd        *exec.Cmd
	feed       chan []byte
	detections chan string
	once       sync.Once
}

func startDetector(bin, manifest string, offset float64) (*processDetector, error) {
	cmd := exec.Command(bin, "--model", manifest, "--cutoff-offset", strconv.FormatFloat(offset, 'f', -1, 64))
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", bin, err)
	}
	d := &processDetector{cmd: cmd, feed: make(chan []byte, 64), detections: make(chan string, 4)}
	go func() {
		for b := range d.feed {
			if _, err := in.Write(b); err != nil {
				break
			}
		}
		in.Close()
		for range d.feed {
		}
	}()
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			if id, ok := strings.CutPrefix(sc.Text(), "detected "); ok {
				d.detections <- id
			}
		}
		cmd.Wait()
		close(d.detections)
	}()
	return d, nil
}

func (d *processDetector) Feed(pcm []byte) error {
	select {
	case d.feed <- pcm:
		return nil
	default:
		return fmt.Errorf("da-wakeword is falling behind; dropping audio")
	}
}

func (d *processDetector) Detections() <-chan string { return d.detections }

func (d *processDetector) Close() error {
	d.once.Do(func() {
		close(d.feed)
		d.cmd.Process.Signal(syscall.SIGTERM)
	})
	return nil
}

// --- the reply: pw-play

type processPlayer struct {
	cmd *exec.Cmd
	in  io.WriteCloser
}

func startPlayer(bin string, rate, width, channels int) (*processPlayer, error) {
	format := map[int]string{1: "u8", 2: "s16", 3: "s24", 4: "s32"}[width]
	if format == "" {
		return nil, fmt.Errorf("cannot play %d-byte samples", width)
	}
	cmd := exec.Command(bin, "--raw", "--rate", strconv.Itoa(rate), "--channels", strconv.Itoa(channels), "--format", format, "-")
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", bin, err)
	}
	return &processPlayer{cmd: cmd, in: in}, nil
}

func (p *processPlayer) Write(b []byte) (int, error) { return p.in.Write(b) }

// Close ends the input and waits for the audio to finish playing.
func (p *processPlayer) Close() error {
	p.in.Close()
	return p.cmd.Wait()
}

// --- clients of the control socket

func dialControl(args []string) (net.Conn, error) {
	fs := flag.NewFlagSet("client", flag.ExitOnError)
	control := fs.String("control", defaultControl, "control socket")
	fs.Parse(args)
	return net.DialTimeout("unix", *control, 2*time.Second)
}

func command(args []string, cmd string) int {
	c, err := dialControl(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "voice assistant not running: %v\n", err)
		return 1
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprintln(c, cmd)
	reply, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	reply = strings.TrimSpace(reply)
	if msg, ok := strings.CutPrefix(reply, "error "); ok {
		fmt.Fprintln(os.Stderr, msg)
		return 1
	}
	if reply != "ok" {
		fmt.Println(reply)
	}
	return 0
}

// barLabels are the Waybar module's text per state. The icon comes from the
// bar's format-icons, keyed by the same state (modules/core/kiosk.nix).
var barLabels = map[string]string{
	stateIdle:       "Ask",
	stateListening:  "Listening",
	stateProcessing: "Thinking",
	stateResponding: "Speaking",
	stateError:      "Voice error",
}

// bar prints one Waybar JSON line per state change, and an empty text (which
// hides the module) while the agent is not running, i.e. voice is off.
func bar(args []string) {
	out := json.NewEncoder(os.Stdout)
	show := func(state string) {
		out.Encode(map[string]string{"text": barLabels[state], "alt": state, "class": state, "tooltip": "Voice assistant: " + state})
	}
	hidden := true
	out.Encode(map[string]string{"text": "", "alt": "off", "class": "off"})
	for {
		c, err := dialControl(args)
		if err == nil {
			fmt.Fprintln(c, "watch")
			sc := bufio.NewScanner(c)
			for sc.Scan() {
				if s, ok := strings.CutPrefix(sc.Text(), "state "); ok {
					show(s)
					hidden = false
				}
			}
			c.Close()
		}
		if !hidden {
			out.Encode(map[string]string{"text": "", "alt": "off", "class": "off"})
			hidden = true
		}
		time.Sleep(2 * time.Second)
	}
}
