# The intercom dials out: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A device places an outgoing call through its intercom: a 📞 on the bar opens a full-screen dialer with a keypad and a quick-dial list set from Home Assistant, and the ring screen shows the call.

**Architecture:** The baresip agent gains `dial <number>`, a `calling` state and an `outgoing` flag. The daemon maps `calling` to `in_call` for Home Assistant, blanks the number, and keeps the quick-dial list, which it writes to a file the kiosk user can read. A new Rust/GTK4 overlay, `da-dialer`, shows the keypad, and its `bar` mode drives the Waybar button. The ring screen learns `calling`. The integration gains a quick-dial field in the intercom's options.

**Tech Stack:** Go (agent, daemon, `licensed/intercom`), Rust with gtk4-rs and gtk4-layer-shell (`da-overlay`), NixOS modules and VM tests, Asterisk as test registrar, Python (Home Assistant integration, pytest).

**Spec:** `docs/adr/0025-the-intercom-dials-out.md`. Read it, ADR 0023 and ADR 0024 before starting. The throwaway prototype is on branch `prototype/dialer` (commits `a15b865`, `cd7c933`): copy from it where a task says so, never merge it.

## Global Constraints

- Work on branch `feat/intercom`, in this repo and in `../integration` (also on `feat/intercom`). Conventional Commits with a scope (`feat(core):`, `chore:`, `test(core):`, `docs:`), ending with the session's `Co-Authored-By` line. Never write a skip-ci marker anywhere.
- Words from `CONTEXT.md`: **outgoing call**, **dialer**, **quick dial**, **ring**, **call**, **registrar**, **device**. Never "phone", "softphone", "contacts", "speed dial" in code, comments, labels or commits.
- A number is 1 to 32 of `0`–`9`, `*`, `#`, with an optional leading `+`. The same rule is in the agent (its own Go module) and in `licensed/intercom`. Both copies carry a comment naming the other.
- Quick dial: at most 20 entries. A name is 1 to 40 characters once trimmed, with no control characters. The list is refused whole if any entry is invalid, and an empty list clears it.
- Time limits: a ring or an incoming call lasts 15 min, an outgoing call 60 min (agent `MaxCall`, `MaxOutgoingCall`; ring screen `stuck`). `calling` gets out of the way after 120 s, as `ringing` does.
- Home Assistant never sees `calling`, and never sees the number of an outgoing call.
- Every label is in English and German. German follows the website's wording (`website/content-de/`).
- Every Go file in `licensed/` keeps the copyright header the existing files carry.
- Test-first: each step that adds behaviour starts with a failing test that is run and seen to fail. The NixOS VM subtests are written red in the task that owns their code, and run green together in Task 9, because each VM run takes minutes.

## Review Focus

1. **A quick-dial entry whose number happens to be the door station's.** It must still be an outgoing call: no door code, no Open door, not counted as a ring (Task 2 test `TestAgentOutgoingCallToTheDoorStationIsNoRing`).
2. **A ring arriving while the dialer is open, or while the device is calling.** The dialer hides, the ring screen shows the ring, and while calling baresip answers it busy (Task 2 `TestAgentTurnsAwayARingWhileCalling`; Task 6 overlay subtest "a ring hides the dialer").
3. **A quick-dial file that is missing, empty, not JSON, or has a bad entry.** The dialer shows the keypad alone, or the good entries, and never crashes (Task 6 `read_quick_dial_*` tests).
4. **The far end never answers, or rejects at once.** `calling` → `idle`, and the ring screen leaves (Task 2 `TestAgentOutgoingCallRejected`; Task 5 overlay subtest "calling, then closed").
5. **The `dial` command sent with extra spaces or a SIP address** (`dial  600`, `dial sip:600@x`, `dial 600;x`). Refused, and nothing reaches baresip (Task 2 `TestControlDialRefusesWhatIsNotANumber`).

---

### Task 0: Branch

**Files:** none

- [ ] **Step 1:** `git switch feat/intercom && git cherry-pick f42872f ea20773`, which brings the ADR and the `CONTEXT.md` terms. Then copy this plan file from `prototype/dialer`: `git checkout prototype/dialer -- docs/superpowers/plans/2026-12-22-the-intercom-dials-out.md`.
- [ ] **Step 2:** Commit the plan: `docs: the plan for ADR 0025`.

### Task 1: The dev VM's screen sizes and sound card

**Files:**
- Modify: `modules/core/kiosk.nix` (option `dashboardAssistant.kiosk.extraSwayConfig`, `lines`, default `""`, internal; interpolated after `seat * hide_cursor 5000` in `swayConfig`)
- Modify: `modules/vm.nix` (the `da-vm-resolution` script, the tmpfiles rules, the include, the QEMU sound card)
- Modify: `justfile` (recipe `vm-res SIZE SCALE="1"` and its help line)

Copy these from `cd7c933` and `a15b865`, without `vm-dialer-prototype.nix` and its import. That means the `extraSwayConfig` option and its use, `vmOutput` and `vmResolution` as in `cd7c933` (Sway's socket found by `pgrep -u kiosk -x sway`), and the three QEMU audio options. The default in the tmpfiles rule stays `1024x600@60Hz scale 1`.

- [ ] **Step 1:** Build: `nix build .#nixosConfigurations.dashboard-assistant-x86-disk-dev.config.system.build.vm --out-link result-vm`. Expected: success.
- [ ] **Step 2:** Check that no image changes: `nix eval --raw .#nixosConfigurations.dashboard-assistant-x86-disk.config.dashboardAssistant.kiosk.swayConfig` builds a config with no `include` line. Run `grep -c include` on the built file; expected `0`.
- [ ] **Step 3:** In `just vm`, run `just vm-res 480x800`. Expected: it prints `480x800 at scale 1`, the window turns portrait, and after `systemctl restart greetd` in the guest it is still 480×800.
- [ ] **Step 4:** Commit: `chore: switch the dev VM's screen size, and give it a sound card`.

### Task 2: The agent places a call

**Files:**
- Modify: `licensed/da-intercom-agent/agent.go`
- Test: `licensed/da-intercom-agent/agent_test.go`

**Interfaces:**
- Produces:
  - control command `dial <number>`, which answers `ok` or `error <why>`
  - state `"calling"`
  - `Status.Outgoing bool` with JSON `"outgoing"`, carried in every `state` and `watch` line
  - `Config.MaxOutgoingCall time.Duration`, where 0 means `maxOutgoingCall = 60 * time.Minute`
  - `func (a *Agent) Dial(number string) error`
  - `func validNumber(n string) bool`
  - errors `errBusy`, `errNotRegistered`, `errBadNumber`

- [ ] **Step 1: Write the failing tests** in `agent_test.go`. Add a helper `dialled(number string) Status` returning `Status{State: "calling", Caller: number, Number: number, Outgoing: true}`.
  - `TestAgentDialPlacesACall`: with the agent registered, `a.Dial("600")` gives nil. Then `b.commands()` contains `"dial"` with params `"600"` (extend `fakeBaresip` to record params). `CALL_OUTGOING` ID `o1`, PeerURI `sip:600@fritz.box` → `waitStatus(dialled("600"))`. `CALL_ESTABLISHED o1` → state `in_call`, `Outgoing` true, `Caller` `"600"`. `CALL_CLOSED o1` → `Status{State: "idle"}`.
  - `TestAgentDialRefusals`: unregistered → `errNotRegistered`. During a ring → `errBusy`. During an outgoing call → `errBusy`. For each of `""`, `"6 0"`, `"1+2"`, `"sip:600@x"`, `"600;x"` and a 33-digit string → `errBadNumber`. None of these sends a `dial` to baresip.
  - `TestValidNumber`: `"600"`, `"+4930123"` and `"*21#"` are true. The bad numbers above are false, and so is `"++1"`.
  - `TestAgentOutgoingCallToTheDoorStationIsNoRing`: `Config.DoorStation "100"` and `DoorCode "1234"`. Dial `"100"`, then `CALL_OUTGOING` to `sip:100@fritz.box`, then `CALL_ESTABLISHED`. `Status.Ring` is false, `a.Door()` gives `errNotARing`, and the state line has `"door":false`.
  - `TestAgentTurnsAwayARingWhileCalling`: during `calling`, a `CALL_INCOMING c2` leaves the status `dialled("600")`.
  - `TestAgentOutgoingCallRejected`: `CALL_OUTGOING` then `CALL_CLOSED` with no `ESTABLISHED` → idle.
  - `TestAgentEndsAnOutgoingCallAfterItsOwnLimit`: `MaxCall 50ms` and `MaxOutgoingCall 300ms`. An established outgoing call has seen no `hangup` after 150 ms, and has one by 1 s.
  - `TestAgentHasAnOutgoingCallLimitByDefault`: `NewAgent(Config{}, …).cfg.MaxOutgoingCall == 60*time.Minute`.
  - `TestControlDialRefusesWhatIsNotANumber`: over `ServeControl`, `dial 600` gives `ok`. `dial  600`, `dial sip:600@x`, `dial` and `dial 600;x` each give a line starting `error `.
- [ ] **Step 2:** Run `cd licensed/da-intercom-agent && go test ./...`. Expected: FAIL (undefined `Dial`, `Outgoing`, …).
- [ ] **Step 3: Implement** in `agent.go`.
  - `Dial(number string) error` checks, in order: `validNumber`, then not registered, then a call under way. It then sends baresip `dial` with the number as params.
  - `onEvent` handles `"CALL_OUTGOING"`: it is ignored while `a.call != ""`. Otherwise it sets `a.call`, and the status to `calling` with `Caller` and `Number` from `callerNumber(ev.PeerURI)`, `Ring` false and `Outgoing` true.
  - `CALL_ESTABLISHED` keeps `Outgoing`, and arms `MaxOutgoingCall` instead of `MaxCall` when it is set.
  - `ServeControl`: exactly `dial ` plus the rest of the line, with the rest passed as-is to `Dial`. So a leading space makes it invalid.
  - `statusLine` carries `outgoing`. `door` stays `DoorCode != "" && s.Ring`.
- [ ] **Step 4:** Run `go test ./...` and `go vet ./...`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(core): the intercom agent places an outgoing call`.

### Task 3: The daemon reports an outgoing call as `in_call`

**Files:**
- Modify: `licensed/intercom/intercom.go`
- Test: `daemon/intercom_test.go`

**Interfaces:**
- Consumes: the `outgoing` field and the `calling` state from Task 2
- Produces: `agentStatus.Outgoing bool` (`json:"outgoing"`). `Busy()` is true for `ringing`, `calling` and `in_call`.

- [ ] **Step 1: Write the failing test.** Add a fake-agent helper `sendOutgoing(state, number string)` that sends `{"state": state, "caller": number, "number": number, "ring": false, "outgoing": true}`. Then write `TestIntercomReportsAnOutgoingCallAsInACall`:
  - `sendOutgoing("calling", "600")` → `Snapshot()` is `State "in_call"`, `Caller ""`, `Number ""`, `Ring false`, and `Busy()` is true.
  - `sendOutgoing("in_call", "600")` → the same blanks.
  - `idle` → `Busy()` is false.
  - `Rings` and `Calls` are unchanged throughout, and no display `on` command was sent.
- [ ] **Step 2:** Run `cd daemon && go test -run TestIntercomReportsAnOutgoingCall ./...`. Expected: FAIL.
- [ ] **Step 3: Implement** in `Snapshot()`: `calling` becomes `in_call`, and `agent.Outgoing` blanks `Caller` and `Number`. Extend `Busy()` with `calling`. Update the `State` doc comment to cite ADR 0025.
- [ ] **Step 4:** Run `cd daemon && go test ./...` and `cd licensed && go test ./intercom/`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(core): Home Assistant sees an outgoing call as in a call, without its number`.

### Task 4: Quick dial set from Home Assistant

**Files:**
- Modify: `licensed/intercom/intercom.go`, `licensed/intercom/validate.go`
- Modify: `daemon/intercom.go` (Config wiring, the `handleIntercom` doc comment), `daemon/config.go` (`quickDialFile = stateDir + "/quick-dial.json"`, added to the factory-reset list next to `intercomFile`)
- Test: `daemon/intercom_test.go`

**Interfaces:**
- Produces:
  - `type QuickDialEntry struct { Name string \`json:"name"\`; Number string \`json:"number"\` }`
  - `Change.QuickDial *[]QuickDialEntry` (`json:"quick_dial"`)
  - `settings.QuickDial []QuickDialEntry`
  - `State.QuickDial []QuickDialEntry` (`json:"quick_dial"`), always non-nil, so the integration can feature-detect it with `"quick_dial" in intercom`
  - `Config.QuickDialFile string`
  - `Config.WriteQuickDial func(path string, data []byte) error`
  - `func validNumber(n string) bool` in `validate.go`
  - the file `/var/lib/dashboard-assistant/quick-dial.json`: a JSON array of `{"name","number"}`, mode 0640, group `intercom-control`

- [ ] **Step 1: Write the failing tests.**
  - `TestIntercomQuickDialIsKeptAndWrittenForTheDialer`: over TLS, POST `{"quick_dial": [{"name": "Kitchen", "number": "21"}, {"name": "  Garage ", "number": "+4930123"}]}` → 200. The snapshot's `quick_dial` equals the list with names trimmed. `WriteQuickDial` was called with `quickDialFile` and that JSON. The list survives `NewIntercom` (a restart). The fake unit saw no restart (the agent keeps running).
  - `TestIntercomQuickDialIsEmptyNotMissing`: on a fresh intercom the snapshot JSON has `"quick_dial":[]`.
  - `TestIntercomRefusesABadQuickDial`: each of 21 entries, an empty name, a 41-character name, a name with `\n`, and number `"sip:1@x"` → 400, with the kept list unchanged.
  - `TestIntercomQuickDialClears`: posting `[]` leaves the snapshot `[]`, and the file written is `[]`.
  - `TestIntercomQuickDialOnlyOverTLS`: cleartext POST → 403.
  - Extend `TestAFactoryResetForgetsTheIntercomAtOnce` so that `quickDialFile` is in the reset list.
- [ ] **Step 2:** Run `cd daemon && go test -run 'QuickDial|FactoryReset' ./...`. Expected: FAIL.
- [ ] **Step 3: Implement.**
  - `validate()` checks the quick-dial rules from Global Constraints, and `Apply` trims names.
  - `save()` writes `QuickDialFile` through `WriteQuickDial` on every save, `[]` when empty.
  - A change to the quick dial is not an account change.
  - `Change.empty()` counts `QuickDial`, and the "nothing to set" message names `quick_dial`.
  - In `daemon/intercom.go`, `WriteQuickDial` uses `writeAtomic(path, data, 0o640)`, then `os.Chown(path, -1, gid)` with the gid of `user.LookupGroup("intercom-control")`. If the group is missing, it logs and leaves the file 0640 to the daemon's own group.
- [ ] **Step 4:** Run `cd daemon && go test ./...` and `cd licensed && go test ./intercom/`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(core): a quick-dial list for the intercom, set from Home Assistant`.

### Task 5: The ring screen shows an outgoing call

**Files:**
- Modify: `licensed/da-intercom-overlay/src/main.rs`
- Modify: `tests/intercom-overlay.nix`

**Interfaces:**
- Consumes: the state line's `calling` and `outgoing`
- Produces: `fn stuck(state: &str, outgoing: bool) -> Option<u64>` and `Words.calling`

- [ ] **Step 1: Write the failing unit tests** in `main.rs`:
  - `stuck("calling", true) == Some(120)`
  - `stuck("in_call", true) == Some(3600)`
  - `stuck("in_call", false) == Some(900)`
  - `stuck("idle", false) == None`
  - `parse` reads `outgoing` (true only for JSON `true`)
- [ ] **Step 2: Write the failing VM subtests** in `tests/intercom-overlay.nix`, using its `set_raw` and `buttons` helpers:
  - "calling: the number, Calling…, and Hang up alone": with `{"state":"calling","caller":"600","number":"600","ring":false,"outgoing":true,"door":false}`, `buttons("hangup")` matches and no Answer or Open door is shown. OCR `says()` contains `600` and `Calling`. A tap on Hang up sends `hangup`.
  - "calling, then closed": `calling` then `idle` → hidden.
- [ ] **Step 3:** Run `cd licensed && cargo test -p da-intercom-overlay`. Expected: FAIL. The VM subtests run in Task 9.
- [ ] **Step 4: Implement.**
  - `Status.outgoing`. `stuck` as tested, used with the status's `outgoing`.
  - `calling` shows the caller, `words.calling` (en "Calling…", de "Wird angerufen…") and Hang up, labelled `hangup`.
  - Open door only for `in_call && ring && door && !outgoing`.
  - Update the module doc comment.
- [ ] **Step 5:** Run `cargo test -p da-intercom-overlay`. Expected: PASS.
- [ ] **Step 6:** Commit: `feat(core): the ring screen shows an outgoing call`.

### Task 6: The dialer

**Files:**
- Create: `licensed/da-dialer/Cargo.toml`, `licensed/da-dialer/src/main.rs`, `licensed/da-dialer/da-dialer.nix`. Start from `prototype/dialer`'s `da-dialer-proto`, without layout A, the Layout button and the PROTOTYPE label.
- Modify: `licensed/Cargo.toml` (workspace member), `licensed/Cargo.lock` (`cargo metadata --offline`), `licensed/da-overlay/package.nix` (fileset)
- Modify: `tests/intercom-overlay.nix`

**Interfaces:**
- Consumes: control commands `watch` and `dial <n>` (Task 2), and the quick-dial file (Task 4)
- Produces:
  - binary `da-dialer [--control PATH] [--quick-dial PATH] [--idle-seconds N]`, with defaults `/run/da-intercom/control.sock`, `/var/lib/dashboard-assistant/quick-dial.json` and `60`
  - `da-dialer bar [--control PATH]`, which prints one Waybar JSON line per state change: `{"text": "📞"}` while `idle`, `{"text": ""}` otherwise, including while the socket is unreachable
  - toggle socket `$XDG_RUNTIME_DIR/da-dialer.sock`
  - log lines on stdout: `layout <name> <x> <y>` once per show, for each key (`1`…`9`, `*`, `0`, `#`, `call`, `close`, `back`) and each quick-dial entry (`quick:<number>`), at the centre of its allocation in window coordinates; `dial <number>`; `hidden <why>`
  - pure functions `read_quick_dial(path: &Path) -> Vec<Entry>`, `bar_line(state: &str) -> String`, `push_key(number: &str, key: &str) -> String` (at most 32 characters), `can_call(state: &str, number: &str) -> bool`

- [ ] **Step 1: Write the failing unit tests** in `main.rs`:
  - `read_quick_dial_reads_the_list`: two entries in order.
  - `read_quick_dial_*`: a missing file, an empty file, `not json`, `{}` and an entry with number `"sip:x"` → that entry dropped, the others kept.
  - `bar_line("idle") == r#"{"text": "📞"}"#`, and for `"in_call"`, `"calling"`, `"ringing"`, `"unregistered"` and `"gone"` it is `r#"{"text": ""}"#`.
  - `push_key` stops at 32.
  - `can_call` is true only for `idle` with a number that isn't empty.
  - German is spoken: the `LABELS` table has `de`.
- [ ] **Step 2: Write the failing VM subtests** in `tests/intercom-overlay.nix`. Start `da-dialer` as kiosk with `--control /run/fake-agent/control.sock --quick-dial /run/fake-agent/quick-dial.json --idle-seconds 5`. The file holds `[{"name":"Garage","number":"700"}]`, 0640, group of the kiosk user. Tap positions come from the `layout` lines in its log.
  - "the bar button only while idle": `da-dialer bar --control …` prints `{"text": "📞"}` while idle. With the fake state `in_call` the next line is `{"text": ""}`. Read with `timeout 5 … | head -n 2`.
  - "keypad: 6 0 0 and Call dials 600": OCR says `Ready`/`Bereit`. Tap `6`, `0`, `0` and `call` → the fake agent logs `dial 600`, and the dialer logs `hidden`.
  - "quick dial calls at once": show again, tap `quick:700` → `dial 700`.
  - "a ring hides the dialer": show, set the state to ringing → `hidden`, and the ring screen's Answer is visible.
  - "left alone it hides": show, wait 7 s → `hidden`.
  - "a second run toggles": running `da-dialer` again while shown → `hidden`, and the process count stays 1.
- [ ] **Step 3:** Run `cd licensed && cargo test -p da-dialer`. Expected: FAIL.
- [ ] **Step 4: Implement** from the prototype, changed as the interfaces say:
  - the list is wrapped in a `gtk::ScrolledWindow` (vertical scrolling only)
  - the quick dial is read on every show, and the list is hidden when empty
  - the idle timer restarts on any tap
  - status labels en/de: ready, not registered, in a call, intercom off, could not call
  - in portrait (surface `layout`, height > width) the box turns vertical with spacing 24, otherwise horizontal with 64
- [ ] **Step 5:** Run `cargo test -p da-dialer` and `nix build .#checks.x86_64-linux.intercom-overlay --dry-run`. Expected: PASS, and the check evaluates.
- [ ] **Step 6:** Commit: `feat(core): a dialer that places an outgoing call`.

### Task 7: The bar's 📞 and the packaging

**Files:**
- Modify: `licensed/intercom.nix` (option `dialer`, `package`, internal, readOnly, default `callPackage ./da-dialer/da-dialer.nix { }`)
- Modify: `modules/core/kiosk.nix`:
  - `callModule` on intercom builds: `"custom/call": { "exec": "<da-dialer> bar", "return-type": "json", "format": "{}", "hide-empty-text": true, "on-click": "<da-dialer>", "tooltip": false }`
  - its ref sits before `custom/voice` in `modules-right` of the labelled and compact bars
  - `#custom-call` in the pill CSS rules next to `#custom-voice`, including the compact rule
- Modify: `flake.nix` (the `boards-ship-intercom` size budget, if the dialer pushes the total past 10 MiB: measure it and report, don't raise it silently)

- [ ] **Step 1: Write the failing check.** Extend the eval-time assertions at the top of `tests/intercom.nix`: the shipped x86 bar configs contain `custom/call`, and `withoutIntercom`'s do not. Read both through `dashboardAssistant.kiosk.waybarConfigs`.
- [ ] **Step 2:** Run `nix build .#checks.x86_64-linux.intercom --dry-run`. Expected: evaluation fails on the new assertion.
- [ ] **Step 3: Implement** the option, the module and the CSS.
- [ ] **Step 4:** Run the evaluation again (it passes), then build `nix build .#checks.x86_64-linux.boards-ship-intercom`. Expected: PASS, or a measured overrun reported to your human partner.
- [ ] **Step 5:** Commit: `feat(core): a Call button on the bar while the intercom is idle`.

### Task 8: The dev VM calls out through Asterisk

**Files:**
- Create: `modules/vm-intercom.nix`. Start from `prototype/dialer`'s `modules/vm-dialer-prototype.nix`:
  - unit `da-intercom-dev` with the same account and extensions (600 echo, 601 tone, 602 rings 5 s then echo, 700 rings back as `"Haustür" <100>`, door code 1234)
  - Asterisk on the dummy `proto0` at 192.168.250.1, renamed `dev-sip0`
  - a oneshot writing `/var/lib/dashboard-assistant/quick-dial.json` (0640, `dashboard-assistant:intercom-control`) with Echo test 600, Rings then echo 602 and Door rings back 700, if the file is missing
  - no `dialerPrototype` option
- Modify: `modules/vm.nix` (import it inside `vmVariant`)

- [ ] **Step 1:** Build the VM (as in Task 1). Expected: success.
- [ ] **Step 2:** In `just vm`, tap 📞, tap "Rings, then echo", and confirm "Calling…", then the call, then Hang up. Then run `just vm-res 720x1280` and check the list sits under the keypad.
- [ ] **Step 3:** Commit: `chore: the dev VM places outgoing calls through its own Asterisk`.

### Task 9: The journey against Asterisk, and every VM test green

**Files:**
- Modify: `tests/intercom.nix`

- [ ] **Step 1: Write the failing subtests.** Add to `door`'s `extensions.conf` `[from-device]`: `exten => 600,1,Answer()` then `same => n,Wait(60)`, and `exten => 601,1,Ringing()` then `same => n,Wait(30)`. Then:
  - "an outgoing call rings, then talks": `dial 601` over the control socket, run as root → the agent's `state` line says `calling` with `"outgoing":true`. Home Assistant's snapshot says `in_call` with `caller ""` and `number ""`, and `rings` and `calls` are unchanged. `POST /api/ha/intercom/call {"action":"door"}` is refused, and `/tmp/door-code` is not written. Hang up → `idle`.
  - "an answered outgoing call": `dial 600` → the agent says `in_call` and `asterisk -rx 'core show channels'` lists `dashboard-kitchen`. The microphone is capturing (`capturing() == 1`). Hang up → `capturing() == 0`.
  - "dial refuses what is not a number": `dial sip:600@door` → `error`.
  - "quick dial from Home Assistant": POST a two-entry list → the snapshot has it. `stat -c '%a %G' /var/lib/dashboard-assistant/quick-dial.json` is `640 intercom-control`, and `runuser -u kiosk -- cat` reads it. A 21-entry list → 400. Cleartext → 403.
- [ ] **Step 2:** Run every VM test touched: `nix build -L .#checks.x86_64-linux.intercom .#checks.x86_64-linux.intercom-overlay .#checks.x86_64-linux.kiosk-bar .#checks.x86_64-linux.licensed`. Expected: PASS. A failure here goes back to the owning task, fixed test-first.
- [ ] **Step 3:** Commit: `test(core): an outgoing call against Asterisk, and the quick dial`.

### Task 10: The integration's quick-dial field (repo `../integration`)

**Files:**
- Modify: `custom_components/dashboard_assistant/config_flow.py` (`async_step_intercom`, a helper `parse_quick_dial(text: str) -> list[dict[str, str]]` that raises `ValueError(line_number)`), `const.py` (`CONF_INTERCOM_QUICK_DIAL = "quick_dial"`), `strings.json`, `translations/en.json`, `translations/de.json`
- Test: `tests/test_intercom.py`

- [ ] **Step 1: Write the failing tests:**
  - `test_quick_dial_field_only_when_the_device_has_it`: the schema has `quick_dial` only when the snapshot's `intercom` has the key `quick_dial`.
  - `test_quick_dial_is_shown_one_per_line`: a snapshot list renders as `Kitchen = 21\nGarage = 22`.
  - `test_quick_dial_is_sent_as_a_list`: the input `"Kitchen = 21\n\n  Garage=+4930 \n"` sends `quick_dial=[{"name":"Kitchen","number":"21"},{"name":"Garage","number":"+4930"}]`. The split is on the last `=`, and blank lines are skipped.
  - `test_quick_dial_bad_line`: `"Kitchen 21"` gives the form error `quick_dial_invalid` with placeholder `line` = `1`, and nothing is sent.
  - `test_quick_dial_unchanged_is_not_sent`.
  - `test_quick_dial_cleared`: empty text sends `[]`.
- [ ] **Step 2:** Run `nix develop -c pytest tests/test_intercom.py -q`. Expected: FAIL.
- [ ] **Step 3: Implement.** A multiline `TextSelector` with default from the snapshot. The labels:
  - en: "Quick dial", with the description "One per line: Name = number"
  - de: "Kurzwahl", with the description "Eine pro Zeile: Name = Nummer"
  - the error, en: "Line {line} is not Name = number"; de: "Zeile {line} ist nicht Name = Nummer"
- [ ] **Step 4:** Run `nix develop -c pytest -q` and `nix develop -c ruff check`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat: a quick-dial list under Configure → Intercom`.

### Task 11: Docs

**Files:**
- Modify: the intercom page in `website/content/` and its twin in `website/content-de/` (find it with `grep -rl -i intercom website/content`). Add a section on calling out: the 📞 button, the keypad and quick dial, setting quick dial under Configure → Intercom, and the 60-minute limit. Keep the heading ids identical across the two languages.
- Modify: `docs/adr/0025-the-intercom-dials-out.md`: `status: accepted`.

- [ ] **Step 1:** `just website-serve`. Both pages render, and the German one is under `/de/`.
- [ ] **Step 2:** Commit: `docs: calling out from the intercom, on the website`.
