// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

// da-intercom-agent: the device's intercom (docs/adr/0023).
//
// The agent writes baresip's configuration from its environment (set by the
// daemon, through licensed/intercom.nix's EnvironmentFile), runs baresip as
// its child and drives it over ctrl_tcp. It serves a control socket for the
// daemon and the ring overlay. When baresip goes, the agent ends too, and
// systemd starts both again.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

const defaultControl = "/run/da-intercom/control.sock"

func main() {
	log.SetFlags(0)
	fs := flag.NewFlagSet("da-intercom-agent", flag.ExitOnError)
	baresipBin := fs.String("baresip", "baresip", "the baresip binary")
	modules := fs.String("modules", "", "baresip's module directory")
	dir := fs.String("dir", "/run/da-intercom/baresip", "where baresip's configuration is written")
	ctrlAddr := fs.String("ctrl", "127.0.0.1:4444", "where baresip's ctrl_tcp listens (loopback; the firewall lets only this user reach it)")
	control := fs.String("control", defaultControl, "control socket")
	group := fs.String("control-group", "", "group to give the control socket (mode 0660)")
	regInterval := fs.Int("reg-interval", 600, "registration interval asked for, in seconds")
	fs.Parse(os.Args[1:])

	acc := Account{
		Registrar:   os.Getenv("DA_INTERCOM_REGISTRAR"),
		Username:    os.Getenv("DA_INTERCOM_USERNAME"),
		Password:    os.Getenv("DA_INTERCOM_PASSWORD"),
		RegInterval: *regInterval,
	}
	camera := os.Getenv("DA_INTERCOM_CAMERA")
	os.Unsetenv("DA_INTERCOM_CAMERA")
	doorCode := os.Getenv("DA_INTERCOM_DOOR_CODE")
	if err := ValidDoorCode(doorCode); err != nil {
		log.Printf("%v; no door code", err)
		doorCode = ""
	}
	if err := writeConfig(*dir, Paths{Modules: *modules, Control: *ctrlAddr}, acc); err != nil {
		log.Fatal(err)
	}

	bs := exec.Command(*baresipBin, "-f", *dir)
	bs.Stdout, bs.Stderr = os.Stderr, os.Stderr
	// baresip goes with the agent, however the agent ends.
	bs.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	if err := bs.Start(); err != nil {
		log.Fatalf("baresip: %v", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- bs.Wait() }()

	ctrl, err := dialRetry(*ctrlAddr, 10*time.Second, exited)
	if err != nil {
		bs.Process.Signal(syscall.SIGTERM)
		log.Fatalf("baresip's ctrl_tcp: %v", err)
	}

	agent := NewAgent(Config{
		Camera: camera, Decoder: os.Getenv("DA_INTERCOM_DECODER"),
		DoorCode:    doorCode,
		DoorStation: os.Getenv("DA_INTERCOM_DOOR_STATION"),
		RegInterval: *regInterval,
		RetryEvery:  30 * time.Second,
	}, ctrl)
	ctl := listen(*control, lookupGroup(*group))
	go accept(ctl, agent.ServeControl)
	log.Printf("registering %s@%s", acc.Username, acc.Registrar)

	done := make(chan error, 1)
	go func() { done <- agent.Run() }()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	select {
	case err := <-done:
		bs.Process.Signal(syscall.SIGTERM)
		log.Fatal(err) // systemd starts the agent, and baresip, again
	case err := <-exited:
		agent.Stop()
		log.Fatalf("baresip exited: %v", err)
	case <-sig:
		agent.Stop()
		ctrl.Close()
		bs.Process.Signal(syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			bs.Process.Kill()
		}
	}
}

// writeConfig writes baresip's config and accounts files, readable by the
// agent's user alone: the accounts file holds the SIP password.
func writeConfig(dir string, p Paths, acc Account) error {
	conf, err := BaresipConfig(p)
	if err != nil {
		return err
	}
	line, err := acc.Line()
	if err != nil {
		return fmt.Errorf("the intercom's account: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for name, data := range map[string]string{"config": conf, "accounts": line + "\n"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path+".tmp", []byte(data), 0o600); err != nil {
			return err
		}
		if err := os.Rename(path+".tmp", path); err != nil {
			return err
		}
	}
	return nil
}

// dialRetry connects to ctrl_tcp once baresip listens, unless baresip exits
// first.
func dialRetry(addr string, timeout time.Duration, exited <-chan error) (*Ctrl, error) {
	deadline := time.Now().Add(timeout)
	for {
		c, err := DialCtrl(addr)
		if err == nil {
			return c, nil
		}
		if time.Now().After(deadline) {
			return nil, err
		}
		select {
		case err := <-exited:
			return nil, errors.Join(errors.New("baresip exited"), err)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// lookupGroup is a group's id, or -1 to leave the process's own.
func lookupGroup(name string) int {
	if name == "" {
		return -1
	}
	g, err := user.LookupGroup(name)
	if err != nil {
		log.Fatalf("control group: %v", err)
	}
	gid, _ := strconv.Atoi(g.Gid)
	return gid
}

// listen opens a Unix socket readable and writable by its owner and gid only.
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
