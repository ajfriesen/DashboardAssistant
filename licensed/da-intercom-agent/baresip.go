// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

package main

import (
	"errors"
	"fmt"
	"strings"
)

// Paths is where baresip's modules are and where its ctrl_tcp listens.
type Paths struct {
	Modules string
	Control string // host:port on loopback
}

// The modules licensed/intercom.nix builds baresip with: codecs and audio,
// then the applications. menu brings the commands (accept, hangup, sndcode,
// uareg), ctrl_tcp the agent's connection, netroam re-registers when the
// network changes.
var (
	baresipModules    = []string{"auconv", "auresamp", "g711", "g722", "opus", "stun", "ice", "pipewire"}
	baresipAppModules = []string{"account", "menu", "ctrl_tcp", "netroam"}
)

// The PipeWire nodes of the intercom's echo canceller (licensed/intercom.nix):
// the call plays to its sink and records from its source, so the canceller
// knows what to take out of the microphone.
const (
	aecSink   = "intercom-aec-sink"
	aecSource = "intercom-aec-source"
)

// BaresipConfig is baresip's config file. See docs/adr/0023 for why each line
// is there.
func BaresipConfig(p Paths) (string, error) {
	if p.Modules == "" || p.Control == "" {
		return "", errors.New("baresip: module path and control address are needed")
	}
	var b strings.Builder
	line := func(k, v string) { fmt.Fprintf(&b, "%-20s %s\n", k, v) }
	line("module_path", p.Modules)
	line("sip_listen", "0.0.0.0:5060")
	// Requests from anyone but the registrar are refused (with the account's
	// check_origin, on by default): nobody on the LAN can ring the device
	// directly.
	line("filter_registrar", "udp")
	// One call at a time: a second ring during a call is answered busy.
	line("call_max_calls", "1")
	// Fixed, so the firewall can open them.
	line("rtp_ports", "10000-10099")
	// The system resolver: /etc/hosts and .local names work too.
	line("dns_getaddrinfo", "yes")
	// IPv4 only: the unit's LAN fence names the private IPv4 ranges, and a
	// home's global IPv6 prefix cannot be named ahead of time.
	line("net_af", "ipv4")
	line("audio_player", "pipewire,"+aecSink)
	line("audio_alert", "pipewire,"+aecSink)
	line("audio_source", "pipewire,"+aecSource)
	for _, m := range baresipModules {
		line("module", m+".so")
	}
	for _, m := range baresipAppModules {
		line("module_app", m+".so")
	}
	line("ctrl_tcp_listen", p.Control)
	return b.String(), nil
}

// Account is the SIP account the device registers with.
type Account struct {
	Registrar   string
	Username    string
	Password    string
	RegInterval int // seconds
}

// forbidden ends a field of baresip's accounts line or starts a new line.
// baresip has no quoting for them, so they are refused.
const forbidden = ";<>\"\\ \t\r\n,"

func checkField(name, v string, required bool) error {
	if v == "" {
		if required {
			return fmt.Errorf("the %s is missing", name)
		}
		return nil
	}
	if strings.ContainsAny(v, forbidden) {
		return fmt.Errorf("the %s may not contain spaces or any of ; < > \" \\ ,", name)
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("the %s may not contain control characters", name)
		}
	}
	return nil
}

// Validate refuses settings that would not make a sound accounts line.
func (a Account) Validate() error {
	if err := checkField("registrar", a.Registrar, true); err != nil {
		return err
	}
	if strings.ContainsAny(a.Registrar, "@/?#") {
		return errors.New("the registrar is a host name or address, optionally with a port")
	}
	if err := checkField("user name", a.Username, true); err != nil {
		return err
	}
	if strings.ContainsAny(a.Username, "@:") {
		return errors.New("the user name may not contain @ or :")
	}
	return checkField("password", a.Password, false)
}

// Line is the account's line in baresip's accounts file. It never answers by
// itself (answermode=manual).
func (a Account) Line() (string, error) {
	if err := a.Validate(); err != nil {
		return "", err
	}
	reg := a.RegInterval
	if reg <= 0 {
		reg = 600
	}
	// The SIP port unless one is given: with a port, baresip looks the
	// registrar up by address alone and skips the NAPTR and SRV queries of
	// RFC 3263, which a home's resolver may take seconds to refuse, or which
	// may go to a resolver outside the LAN the agent is kept to. IPv4 only,
	// so a colon is always a port.
	host := a.Registrar
	if !strings.Contains(host, ":") {
		host += ":5060"
	}
	line := fmt.Sprintf("<sip:%s@%s>", a.Username, host)
	if a.Password != "" {
		line += ";auth_pass=" + a.Password
	}
	return line + fmt.Sprintf(";answermode=manual;regint=%d", reg), nil
}

// MaxDoorCode bounds the door code; door stations take a handful of digits.
const MaxDoorCode = 32

// ValidDoorCode accepts DTMF digits only: 0–9, *, # and A–D. Empty is no code.
func ValidDoorCode(code string) error {
	if len(code) > MaxDoorCode {
		return fmt.Errorf("the door code is longer than %d digits", MaxDoorCode)
	}
	for _, r := range code {
		if !strings.ContainsRune("0123456789*#ABCD", r) {
			return errors.New("the door code may only contain 0–9, *, # and A–D")
		}
	}
	return nil
}
