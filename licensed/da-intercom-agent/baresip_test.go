// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

package main

import (
	"os"
	"strings"
	"testing"
)

func testAccount() Account {
	return Account{Registrar: "fritz.box", Username: "dashboard-kitchen", Password: "s3cret!", RegInterval: 600}
}

func TestBaresipConfig(t *testing.T) {
	conf, err := BaresipConfig(Paths{Modules: "/mods", Control: "127.0.0.1:4444"})
	if err != nil {
		t.Fatal(err)
	}
	lines := map[string]bool{}
	for l := range strings.SplitSeq(conf, "\n") {
		lines[strings.Join(strings.Fields(l), " ")] = true
	}
	for _, want := range []string{
		"module_path /mods",
		"ctrl_tcp_listen 127.0.0.1:4444",
		"sip_listen 0.0.0.0:5060",
		// Only the registrar may ring the device (with the account's
		// check_origin, which is on unless switched off).
		"filter_registrar udp",
		"call_max_calls 1",
		"rtp_ports 10000-10099",
		"dns_getaddrinfo yes",
		// IPv4 only: the unit's LAN fence names the private IPv4 ranges, and a
		// home's global IPv6 prefix cannot be named ahead of time.
		"net_af ipv4",
		"audio_player pipewire,intercom-aec-sink",
		"audio_alert pipewire,intercom-aec-sink",
		"audio_source pipewire,intercom-aec-source",
		"module_app ctrl_tcp.so",
		"module_app netroam.so",
		"module g722.so",
	} {
		if !lines[want] {
			t.Errorf("config lacks %q:\n%s", want, conf)
		}
	}
}

func TestBaresipAccount(t *testing.T) {
	got, err := testAccount().Line()
	if err != nil {
		t.Fatal(err)
	}
	// With a port, baresip looks the registrar up by address alone. Without
	// one it first asks DNS for NAPTR and SRV records (RFC 3263), which a home
	// resolver may take seconds to refuse each time, or which may live outside
	// the LAN the agent is kept to.
	want := `<sip:dashboard-kitchen@fritz.box:5060>;auth_pass=s3cret!;answermode=manual;regint=600`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// Never answered by itself, and the origin check is never switched off.
	if !strings.Contains(got, "answermode=manual") || strings.Contains(got, "check_origin=no") {
		t.Fatal(got)
	}
}

func TestBaresipAccountKeepsAGivenPort(t *testing.T) {
	a := testAccount()
	a.Registrar = "192.168.178.1:5070"
	got, err := a.Line()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "<sip:dashboard-kitchen@192.168.178.1:5070>;") {
		t.Fatal(got)
	}
}

// Anything that would end a field of the accounts line, or start a new line,
// is refused rather than escaped: baresip has no quoting for auth_pass.
func TestBaresipAccountRefusesWhatWouldBreakTheLine(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*Account)
	}{
		{"no registrar", func(a *Account) { a.Registrar = "" }},
		{"no user", func(a *Account) { a.Username = "" }},
		{"semicolon in password", func(a *Account) { a.Password = "a;check_origin=no" }},
		{"newline in password", func(a *Account) { a.Password = "a\nmodule_app x.so" }},
		{"angle bracket in user", func(a *Account) { a.Username = "a>b" }},
		{"space in registrar", func(a *Account) { a.Registrar = "fritz box" }},
		{"at in registrar", func(a *Account) { a.Registrar = "x@fritz.box" }},
		{"quote in user", func(a *Account) { a.Username = `a"b` }},
	} {
		a := testAccount()
		tc.set(&a)
		if line, err := a.Line(); err == nil {
			t.Errorf("%s: accepted: %s", tc.name, line)
		}
	}
}

func TestDoorCodeIsDTMF(t *testing.T) {
	for _, ok := range []string{"", "1234", "#9", "*0#", "A1"} {
		if err := ValidDoorCode(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"12 34", "x", "1;2", strings.Repeat("1", 33)} {
		if err := ValidDoorCode(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// The accounts file holds the SIP password: the agent's user alone reads it.
func TestWriteConfigKeepsThePasswordPrivate(t *testing.T) {
	dir := t.TempDir() + "/baresip"
	if err := writeConfig(dir, Paths{Modules: "/mods", Control: "127.0.0.1:4444"}, testAccount()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"config", "accounts"} {
		fi, err := os.Stat(dir + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("%s is %v", name, fi.Mode().Perm())
		}
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("the directory is %v", fi.Mode().Perm())
	}
	a := testAccount()
	a.Password = "a;b"
	if err := writeConfig(t.TempDir(), Paths{Modules: "/mods", Control: "127.0.0.1:4444"}, a); err == nil {
		t.Fatal("wrote an account that breaks the line")
	}
}
