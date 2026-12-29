"""The Bluetooth proxy on real hardware (docs/adr/0025).

The hardware counterpart of tests/bluetooth-proxy.nix, which runs on BlueZ's
emulator. What only a board can say: that its own Bluetooth comes up as a
usable adapter with a real address, and that it hears the advertisements
around it. The open questions are listed in
docs/research/bluetooth-proxy-hardware.md.
"""

import json
import re
import time

import pytest

#: The onboard CYW43455 is what this asserts on. QEMU's x86 machine has no
#: Bluetooth; tests/bluetooth-proxy.nix covers the journey on an emulated one.
pytestmark = pytest.mark.board("rpi4", "rpi5")

API = "https://localhost:8443/api/ha"


#: Written on the first use of the device token; closes pairing (daemon/pairing.go).
PAIRED = "/var/lib/dashboard-assistant/paired"


def reopen_pairing(shell):
    """Stopped first: the daemon also remembers in memory that it is paired."""
    shell.run_check("systemctl stop dashboard-assistant-daemon")
    shell.run_check(f"rm -f {PAIRED}")
    shell.run_check("systemctl start dashboard-assistant-daemon")
    shell.run_check(
        "curl -fsS --retry 30 --retry-delay 1 --retry-all-errors -o /dev/null"
        " http://localhost:8081/api/ha/identify"
    )


@pytest.fixture
def auth(shell):
    """The device token. Using it closes pairing, which test_journey.py needs
    open later in the run, so a device that was unpaired is left unpaired."""
    unpaired = shell.run(f"test -e {PAIRED}")[2] != 0
    token = shell.run_check("cat /var/lib/dashboard-assistant/api-token")[0].strip()
    yield f"-H 'Authorization: Bearer {token}'"
    if unpaired:
        reopen_pairing(shell)


def proxy(shell, auth, on):
    body = json.dumps({"on": on})
    out = shell.run_check(
        f"curl -fsSk {auth} -H 'Content-Type: application/json' -d '{body}' {API}/bluetooth"
    )
    return json.loads("".join(out))["bluetooth"]


def adapter_address(shell):
    info = "\n".join(shell.run_check("btmgmt --index 0 info"))
    match = re.search(r"addr ([0-9A-F:]{17})", info)
    assert match, f"hci0 has no address:\n{info}"
    return match.group(1)


def powered(shell, address):
    return "Powered: yes" in "\n".join(shell.run_check(f"bluetoothctl show {address}"))


def settles(check, seconds=10):
    """BlueZ powers an adapter down after the call that asked it to returns."""
    deadline = time.monotonic() + seconds
    while not check():
        if time.monotonic() > deadline:
            return False
        time.sleep(0.5)
    return True


def test_the_onboard_bluetooth_is_a_usable_adapter(shell):
    """The CYW43455 comes up through serdev and hci_uart, with its firmware, as
    a configured controller: one BlueZ ignores has no usable address."""
    unconfigured = "\n".join(shell.run_check("btmgmt config 2>&1 || true"))
    address = adapter_address(shell)
    assert address not in ("00:00:00:00:00:00", "AA:AA:AA:AA:AA:AA"), address
    assert "Unconfigured index list with 0 items" in unconfigured, unconfigured
    chip = shell.run_check("dmesg | grep -o 'BCM4345C[0-9]' | head -1 || true")
    print(f"adapter {address}, chip {chip}")
    assert chip and chip[0].startswith("BCM4345C"), "no Broadcom firmware loaded"


def test_the_proxy_powers_the_adapter_and_hears_what_is_around(shell, auth):
    address = adapter_address(shell)
    try:
        state = proxy(shell, auth, True)
        assert state["on"] is True and state["adapter"] == address, state
        assert powered(shell, address)

        # Twenty seconds of the stream, as Home Assistant reads it.
        shell.run_check(
            f"curl -sSkN --max-time 20 {auth} {API}/bluetooth/advertisements"
            " > /tmp/adverts || true"
        )
        head = shell.run_check("head -2 /tmp/adverts")
        assert head == ["event: adapter", f'data: {{"address":"{address}"}}'], head
        # Counted on the board: the console is too slow to carry them all.
        adverts = "grep '^data: {\"address\":\"[^\"]*\",\"rssi\"' /tmp/adverts"
        count = int(shell.run_check(f"{adverts} | wc -l")[0])
        devices = int(shell.run_check(f"{adverts} | cut -d'\"' -f4 | sort -u | wc -l")[0])
        uplink = shell.run_check("ip -o route get 1.1.1.1 | grep -o 'dev [^ ]*' || true")
        print(f"{count} advertisements from {devices} devices in 20 s, uplink {uplink}")
        assert count, "the adapter heard nothing in 20 s"
        sample = [json.loads(line[len("data: "):]) for line in shell.run_check(f"{adverts} | head -5")]
        print(sample)
        assert all(-127 < a["rssi"] < 20 for a in sample), "an RSSI out of range"
    finally:
        state = proxy(shell, auth, False)
        assert state["on"] is False
    assert settles(lambda: not powered(shell, address)), "the adapter stayed on after the proxy went off"
