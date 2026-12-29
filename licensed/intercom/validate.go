// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

package intercom

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// forbidden ends a field of baresip's accounts line, starts a new line, or
// ends the single quotes of the agent's EnvironmentFile. They are refused
// rather than escaped: baresip has no quoting for auth_pass. The agent
// (licensed/da-intercom-agent/baresip.go) checks the same again.
const forbidden = ";<>\"'\\ \t\r\n,"

func checkField(name, v string) error {
	if strings.ContainsAny(v, forbidden) {
		return fmt.Errorf("the %s may not contain spaces or any of ; < > \" ' \\ ,", name)
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("the %s may not contain control characters", name)
		}
	}
	return nil
}

// maxQuickDial bounds the quick-dial list.
const maxQuickDial = 20

// maxName bounds a quick-dial name, in characters.
const maxName = 40

// validNumber is the rule for a number the device may dial: 1 to 32 of 0-9,
// * and #, with an optional leading +. The same rule lives in
// licensed/da-intercom-agent/agent.go; keep the two alike.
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

// validQuickDial checks a quick-dial list, whose names are already trimmed.
func validQuickDial(l []QuickDialEntry) error {
	if len(l) > maxQuickDial {
		return fmt.Errorf("the quick dial holds at most %d entries", maxQuickDial)
	}
	for _, e := range l {
		if n := utf8.RuneCountInString(e.Name); n < 1 || n > maxName {
			return fmt.Errorf("a quick-dial name is 1 to %d characters", maxName)
		}
		for _, r := range e.Name {
			if unicode.IsControl(r) {
				return errors.New("a quick-dial name may not contain control characters")
			}
		}
		if !validNumber(e.Number) {
			return errors.New("a quick-dial number is 1 to 32 of 0-9, * and #, with an optional leading +")
		}
	}
	return nil
}

// maxField bounds every setting; none is anywhere near it in practice.
const maxField = 256

// MaxDoorCode bounds the door code; door stations take a handful of digits.
const MaxDoorCode = 32

// validate checks settings that are about to be kept. An account may be
// incomplete (set one field at a time); the agent only runs once it is not.
func validate(s settings) error {
	for name, v := range map[string]string{
		"registrar": s.Registrar, "user name": s.Username, "password": s.Password, "door station": s.DoorStation,
	} {
		if len(v) > maxField {
			return fmt.Errorf("the %s is too long", name)
		}
		if err := checkField(name, v); err != nil {
			return err
		}
	}
	if s.Camera != "" {
		u, err := url.Parse(s.Camera)
		if err != nil || len(s.Camera) > 2048 || !strings.HasPrefix(s.Camera, "rtsp://") || u.Hostname() == "" || u.Fragment != "" || checkField("camera", s.Camera) != nil {
			return errors.New("use an rtsp:// camera URL with a host and percent-encoded credentials")
		}
	}
	if strings.ContainsAny(s.Registrar, "@/?#") {
		return errors.New("the registrar is a host name or address, optionally with a port")
	}
	if strings.ContainsAny(s.Username, "@:") {
		return errors.New("the user name may not contain @ or :")
	}
	// The number alone, as the registrar presents it: "11", not "11@fritz.box".
	if strings.ContainsAny(s.DoorStation, "@:") {
		return errors.New("the door station is its number, without @ or :")
	}
	if len(s.DoorCode) > MaxDoorCode {
		return fmt.Errorf("the door code is longer than %d digits", MaxDoorCode)
	}
	for _, r := range s.DoorCode {
		if !strings.ContainsRune("0123456789*#ABCD", r) {
			return errors.New("the door code may only contain 0–9, *, # and A–D")
		}
	}
	return validQuickDial(s.QuickDial)
}
