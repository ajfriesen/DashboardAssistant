"""First-boot health on real hardware.

The hardware counterpart of tests/first-boot.nix. The assertions that a VM can
make are deliberately the same ones, and for the same reasons — those comments are
worth reading before changing anything here. What this file adds is everything a
VM cannot reach: the Pi's boot chain (GPU firmware -> U-Boot's UEFI loader ->
systemd-boot -> Linux), first-boot growfs on a real SD card, the ESP that
carries both the Raspberry Pi firmware and the bootloader, and whether the board
is drawing current at all.

    just hw-preflight                   is the bench healthy?
    just hw-test                        flash, boot, assert on the Pi 5 bench
    just qemu-test                      the same assertions, x86_64 under QEMU
    pytest labgrid/ --lg-initial-state shell    skip the flash, board already up

A headless bench needs no marker expression: tests whose hardware is absent
skip themselves. See labgrid/README.md, "Skipping is derived, never selected".
"""

import hashlib
import json
import os
import shlex

import pytest


#: The FAT partition a user sees when they put the card in a laptop, and the
#: only place they can drop a seed file before first boot. It is now the EFI
#: system partition, mounted at /boot on every target — under the old sd-image
#: layout it was a separate, never-mounted partition at /boot/firmware, which is
#: why these helpers used to have to mount it by hand (and mkdir the mount point
#: first, because nothing created it).
BOOT_MNT = "/boot"

#: The sha256 of the last seed file the boot importer applied, written only
#: once the daemon accepted it (modules/core/configimport.nix).
SEED_HASH_FILE = "/var/lib/dashboard-assistant/seed-hash"


def write_seed(shell, path, tag):
    """Write a seed file that differs only by `tag`, and return its sha256.

    A seed file carries Wi-Fi and nothing else, and a Wi-Fi block is no use as
    a witness here: provisioning activates the network, which would take the
    board off the bench Wi-Fi it is reached over. So the file is a comment, and
    the witness is the importer's own record of it (see `imported`).
    """
    content = f"# {tag}\n"
    shell.run_check(
        f"printf '# %s\\n' {shlex.quote(tag)} > {path}/dashboard-assistant.yaml"
    )
    return hashlib.sha256(content.encode()).hexdigest()


def imported(digest):
    """The shell check that the importer last applied the file hashing to `digest`."""
    return f"grep -qx {digest} {SEED_HASH_FILE}"


def kiosk_uid(shell):
    """The kiosk user's uid, for the paths under its logind runtime dir.

    Not hardcoded: the user is declared without an explicit uid
    (modules/core/default.nix), so NixOS allocates it and the number is not
    part of any contract.
    """
    return shell.run_check("id -u kiosk")[0]


def mount_fat(shell):
    """Return the mounted FAT partition.

    Kept as a function so the seed-file tests below read the same as they did
    when this had real work to do. /boot is a normal fstab entry now, so the
    only thing worth doing is failing loudly if it somehow is not mounted.
    """
    shell.run_check(f"mountpoint -q {BOOT_MNT}")
    return BOOT_MNT


def umount_fat(shell):
    """No-op: /boot stays mounted. Retained so callers need no restructuring."""


# --------------------------------------------------------------------------- #
# Boot chain — only observable on the serial console
#
# These four are about the *Pi's* boot chain and GPU specifically — the GPU
# firmware chainloading U-Boot, U-Boot's EFI bootmanager, the firmware-merged
# device tree, and VideoCore's render node. Everything below this section holds
# on any board and runs on the QEMU x86_64 target too; these carry a `board`
# marker and skip themselves there. See labgrid/capability.py.
# --------------------------------------------------------------------------- #


@pytest.mark.board("rpi4", "rpi5")
def test_uboot_ran(console_log):
    """The GPU firmware must chainload U-Boot.

    U-Boot is here to provide the UEFI environment systemd-boot runs in, so
    rpi-disk-image.nix sets hardware.raspberry-pi.firmware.uboot.enable to stage
    u-boot.bin onto the ESP and point config.txt's kernel= at it. Without that
    there is no kernel on the FAT partition and the board flashes the green LED
    seven times against a black screen — a failure with no other symptom
    reachable from software.
    """
    assert "U-Boot 2" in console_log, "no U-Boot banner on the console"


@pytest.mark.board("rpi4", "rpi5")
def test_uboot_handed_off_to_systemd_boot(console_log):
    """U-Boot's EFI bootmanager must find \\EFI\\BOOT\\BOOTAA64.EFI.

    This is the hinge of the whole boot chain and it is only visible here: if
    `bootctl install` wrote the loader somewhere U-Boot does not scan, or the ESP
    came out with the wrong partition type, U-Boot drops to its prompt instead
    and the board never reaches Linux.
    """
    assert "efi_mgr" in console_log, "U-Boot did not boot a bootflow via efi_mgr"


@pytest.mark.board("rpi4", "rpi5")
def test_kernel_got_the_firmware_device_tree(shell):
    """The firmware-merged device tree has to survive the U-Boot -> EFI handoff.

    start*.elf merges the config.txt dtoverlays (vc4-kms-v3d among them) into the
    DTB and hands it to U-Boot, which passes it on through the EFI configuration
    table. systemd-boot's installDeviceTree is deliberately off so that nothing
    replaces it with a single flat DTB, which would silently drop every overlay.

    Asserted against the running system rather than the console log on purpose.
    The kernel does announce this ("efi: EFI v2.11 by Das U-Boot", "Machine
    model: Raspberry Pi 5 Model B Rev 1.1") but both are KERN_INFO, so at the
    default loglevel=4 neither reaches the console — and grepping dmesg for them
    would make this test a hostage of how verbose the image happens to be.
    /sys is the state itself.

    The failure mode is quiet: the kernel boots on a generic device tree, the
    machine model is wrong and v3d never probes, so the kiosk falls back to
    software rendering with nothing logged as an error. See also
    test_gpu_render_node below.
    """
    # Booted through UEFI (U-Boot's EFI loader), not via extlinux.
    shell.run_check("test -d /sys/firmware/efi")

    # ...and the device tree it was handed is the board's, not a generic one.
    model = shell.run_check("tr -d '\\0' < /sys/firmware/devicetree/base/model")
    assert model and model[0].startswith("Raspberry Pi"), model


@pytest.mark.board("rpi4", "rpi5")
def test_gpu_render_node(shell):
    """v3d must have probed, which only happens if the vc4-kms-v3d overlay from
    config.txt made it into the device tree the kernel booted on.

    This is the overlay that costs the most if it is silently lost: Chromium
    falls back to software rendering and the panel just feels slow, with nothing
    in the logs calling it an error.
    """
    shell.run_check("test -e /dev/dri/renderD128")
    drivers = shell.run_check("cat /sys/class/drm/card*/device/uevent | grep ^DRIVER=")
    assert any("v3d" in d or "vc4" in d for d in drivers), drivers


# --------------------------------------------------------------------------- #
# The same failure classes tests/first-boot.nix guards, re-checked on hardware
# --------------------------------------------------------------------------- #


def test_no_systemd_ordering_cycle(shell):
    """A systemd ordering cycle "resolves" by deleting jobs — half the boot
    quietly never happens. This exact failure shipped once (journal-flush ordered
    against tmpfiles-setup); never again.
    """
    out, _, _ = shell.run("journalctl -b | grep -c 'Breaking ordering cycle'")
    assert out == ["0"], f"ordering cycle in the boot journal: {out}"
    out, _, _ = shell.run("journalctl -b | grep -c 'Deleting job'")
    assert out == ["0"], f"systemd deleted jobs during boot: {out}"


#: Units that only work with a display attached. greetd/sway/Chromium crash-loop
#: with nothing plugged into HDMI or DSI, so on a headless bench their failure
#: says nothing about the code under test. Everything *else* failing is a defect
#: wherever it is found — which is why the general check below is not marked
#: needs_display. It used to be, and that hid a storage bug on every headless
#: run: see "growpart raced the /tmp mount" in README.md.
KIOSK_UNITS = ("greetd", "sway", "chromium", "cage", "dashboard-assistant-kiosk")


def value(sh, cmd):
    """First line of a command's output, without the console's stray CRs.

    Lines come back off the serial console carrying `\r`, which int() happens to
    tolerate and string comparison does not — so an exact `== "success"` fails
    against `"\rsuccess"` and reads like a real defect. Anything comparing
    output to a literal goes through here.
    """
    out = sh.run_check(cmd)
    return out[0].strip("\r") if out else ""


def failed_units(sh):
    """Units in the failed state, as unit names."""
    out, _, _ = sh.run("systemctl --failed --no-legend --plain --no-pager")
    names = []
    for line in out:
        # "● foo.service loaded failed failed Some description", and the bullet
        # arrives with a stray CR from the serial console.
        fields = line.strip("\r").lstrip("●×*").split()
        if fields:
            names.append(fields[0])
    return names


def test_no_failed_units(shell):
    """Nothing may sit in the failed state after a clean boot.

    Display-dependent units are excluded rather than this whole test being
    skipped on a headless bench, because the failures worth catching here have
    nothing to do with the screen.
    """
    failed = [u for u in failed_units(shell) if not u.startswith(KIOSK_UNITS)]
    assert failed == [], f"failed units: {failed}"


@pytest.mark.needs_display
def test_kiosk_units_not_failed(shell):
    """The kiosk session itself came up, which needs a real display."""
    failed = [u for u in failed_units(shell) if u.startswith(KIOSK_UNITS)]
    assert failed == [], f"failed kiosk units: {failed}"


def test_growpart_succeeded(shell):
    """The partition-growing step must not fail on the boot where it has work.

    Named by its unit on purpose. `test_no_failed_units` catches the symptom but
    reports "something failed"; this says which thing, and it is the regression
    test for the race described in README.md — growpart kept its scratch
    directory under /tmp, the tmpfs from flash-wear.nix was mounted over it
    mid-run, and pt_resize died with exit 2. The damage was not deterministic:
    the same image sometimes grew the filesystem anyway, so a test asserting
    only on the end state passes by luck. This one does not.
    """
    result = value(shell, "systemctl show growpart.service -p Result --value")
    status = value(shell, "systemctl show growpart.service -p ExecMainStatus --value")
    assert result == "success", (
        f"growpart.service Result={result!r}, ExecMainStatus={status!r} — "
        "journalctl -b -u growpart on the device for why"
    )


def test_daemon_state_dir(shell):
    """tmpfiles must have run and produced the daemon's state dir with the right
    owner and the session FIFOs. A root-owned dir here means the unprivileged
    daemon cannot persist anything (token, config, markers) and first-boot
    provisioning collapses.
    """
    owner = shell.run_check("stat -c %U /var/lib/dashboard-assistant")
    assert owner == ["dashboard-assistant"], owner
    shell.run_check("test -p /var/lib/dashboard-assistant/display.fifo")


def test_mdns_advertisement(shell):
    """How Home Assistant discovers the device."""
    shell.run_check("systemctl is-active avahi-daemon.service")
    shell.run_check(
        "grep -q _dashboard-assistant._tcp "
        "/etc/avahi/services/dashboard-assistant.service"
    )


def test_ha_api_identity(shell):
    """The HA API answers on the LAN port with the device identity, and advertises
    where TLS lives — which is how the integration knows to stop using the
    cleartext port.
    """
    out = shell.run_check("curl -fsS http://localhost:8081/api/ha/identify")
    ident = json.loads("".join(out))
    assert ident["node_id"].startswith("da_"), ident
    assert ident["tls_port"] == 8443, ident


def test_tls_listener(shell):
    """The TLS listener serves the same API, which proves the daemon generated and
    loaded a keypair on first boot. -k because the certificate is self-signed by
    design; the integration pins its fingerprint rather than validating a chain.
    """
    plain = json.loads(
        "".join(shell.run_check("curl -fsS http://localhost:8081/api/ha/identify"))
    )
    tls = json.loads(
        "".join(shell.run_check("curl -fsSk https://localhost:8443/api/ha/identify"))
    )
    assert tls["node_id"] == plain["node_id"], tls


def test_tls_key_not_world_readable(shell):
    """Unlike the HA token, nothing else on the device needs the private key."""
    mode = shell.run_check("stat -c %a /var/lib/dashboard-assistant/tls-key.pem")
    assert mode == ["600"], mode


def test_seed_file_provisioning(shell):
    """The headless field-provisioning path, exercised the way a user does it.

    Writes to /boot, which is where modules/core/configimport.nix actually looks,
    and confirms the import machinery works end to end on real hardware.

    Note that on this board /boot is a directory on the btrfs root, *not* the FAT
    partition a user can write to from another computer — so passing here does not
    mean seeding works in the field. That gap is
    test_seed_file_from_flashed_partition below.
    """
    fat = "/boot"
    digest = write_seed(shell, fat, "provisioning")
    try:
        shell.run_check("systemctl restart dashboard-assistant-boot-import.service")
        shell.run_check(imported(digest))
    finally:
        # The card is reflashed next run anyway, but leaving a seed file behind
        # makes a --lg-initial-state session lie to the next one.
        shell.run(f"rm -f {fat}/dashboard-assistant.yaml")


# --------------------------------------------------------------------------- #
# Hardware-only
# --------------------------------------------------------------------------- #


def test_board_draws_power(plug):
    """The plug measures real current, so this separates "the board is not
    running" from "the console is misconfigured" — the two failures that otherwise
    look identical from a silent serial port.
    """
    watts = plug("draw")
    assert watts > 0.5, f"board drawing {watts} W — is it plugged into the bench plug?"


def test_root_filesystem_grew(shell, image):
    """First boot resizes the root filesystem to fill the card, so one image fits
    any capacity (see rpi5.nix). No VM test covers it: there is no card to grow
    into. If growfs silently no-ops the device ships full.

    Measured against the *medium*, not the image. "Bigger than the image" was
    the old bar and it is too low: a partial growth — partition resized, btrfs
    not — clears it on a large enough card while leaving most of the device
    unreachable. The real claim is that the filesystem fills the thing it was
    flashed onto.
    """
    # The whole medium, found from the mount rather than hardcoded: SOURCE on a
    # btrfs root carries a "[/@]" subvolume suffix, and PKNAME is lsblk's own
    # answer to "which disk is this partition on" — no guessing at mmcblk0p2 vs
    # sda2 naming.
    size_cmd = (
        'src=$(findmnt -no SOURCE / | cut -d"[" -f1); '
        'lsblk -bndo SIZE "/dev/$(lsblk -no PKNAME "$src" | head -1)"'
    )
    device_bytes = int(shell.run_check(size_cmd)[0])
    esp_bytes = int(
        shell.run_check("lsblk -bno SIZE $(findmnt -no SOURCE /boot)")[0]
    )
    fs_bytes = int(shell.run_check("findmnt -bno SIZE /")[0])

    # The ESP is a fixed 1 GiB (512 MiB on older flashes), which on QEMU's
    # 8 GiB disk is already more than 10% of the medium, so it comes off first.
    # 90% of the rest: the GPT and btrfs' own metadata are not available to the
    # filesystem either.
    assert fs_bytes > (device_bytes - esp_bytes) * 0.9, (
        f"root filesystem is {fs_bytes} B on a {device_bytes} B medium with a "
        f"{esp_bytes} B ESP — first-boot growth did not finish "
        "(check growpart.service)"
    )
    if image is not None:
        assert fs_bytes > os.path.getsize(image), "filesystem smaller than the image"


def test_boot_partition_is_the_esp(shell):
    """/boot is the vfat EFI system partition, on every board.

    No VM test can cover this: first-boot.nix has no disk layout at all and just
    mkdir's a plain /boot. And the partition *type* is load-bearing rather than
    cosmetic — `bootctl` refuses to install into anything that is not an ESP
    ("has wrong type for an EFI System Partition"), so a layout change that
    quietly reverted partition 1 to Microsoft basic data would break the next
    update rather than this boot.

    Deliberately board-agnostic. One disk layout on every board is the whole
    point of ADR 0003, so the assertion that proves it has to run everywhere —
    what each board then *puts* on that partition is the next test's business.
    """
    assert shell.run_check("findmnt -no FSTYPE /boot") == ["vfat"]
    assert shell.run_check(
        "lsblk -no PARTTYPENAME $(findmnt -no SOURCE /boot)"
    ) == ["EFI System"]

    fat = mount_fat(shell)
    shell.run_check(f"test -d {fat}/loader/entries")


@pytest.mark.board("rpi4", "rpi5")
def test_boot_partition_carries_the_pi_firmware(shell):
    """On a Pi the ESP carries both halves of the boot chain: the Raspberry Pi
    firmware the GPU reads, and the UEFI loader it chainloads.

    Split from the ESP assertion above because `config.txt`, `u-boot.bin` and
    `overlays/` are Raspberry Pi firmware and exist on no other board — bundling
    them together made a universal claim unprovable anywhere but the Pi. Which
    is how it showed up: the x86_64 target failed on `test -f /boot/config.txt`
    while the ESP itself was perfectly correct.
    """
    fat = mount_fat(shell)
    shell.run_check(f"test -f {fat}/config.txt")
    shell.run_check(f"test -f {fat}/u-boot.bin")
    shell.run_check(f"test -d {fat}/overlays")
    # The UEFI half, at the removable fallback path U-Boot scans for.
    shell.run_check(f"test -f {fat}/EFI/BOOT/BOOTAA64.EFI")


def test_root_has_subvolumes(shell):
    """The root is btrfs with the same @ / @nix / @swap split as the x86 image.

    Under the sd-image builder the Pi root was a flat btrfs — make-btrfs-fs
    could not emit subvolumes — so this is the assertion that the Pi really is
    on the shared disko layout now and not on something that merely resembles
    it.
    """
    assert shell.run_check("findmnt -no FSTYPE /") == ["btrfs"]
    subvols = shell.run_check("btrfs subvolume list / | awk '{print $NF}'")
    assert "@" in subvols, subvols
    assert "@nix" in subvols, subvols
    assert "@swap" in subvols, subvols


def test_memory_pressure_is_tracked_so_oomd_runs(shell):
    """The Raspberry Pi kernel ships pressure tracking switched off.

    Without /proc/pressure/memory systemd skips oomd at boot ("unmet condition
    check"), so a browser that runs out of memory freezes the screen instead of
    the kiosk session restarting. The VM's kernel has it on by default, so only
    a board can catch this.
    """
    shell.run_check("test -e /proc/pressure/memory")
    assert shell.run_check("systemctl is-active systemd-oomd") == ["active"]


def test_the_swap_file_backs_zram_from_its_own_subvolume(shell):
    """A swap file on @swap catches what zram cannot hold, and only that.

    zram must keep the higher priority, or the kernel writes to flash first.
    The file must be NOCOW (which also leaves it uncompressed), or btrfs
    refuses to swap to it.
    """
    source = shell.run_check("findmnt -no SOURCE /swap")
    assert source and source[0].endswith("[/@swap]"), source
    swaps = {
        line.split()[0]: int(line.split()[4])
        for line in shell.run_check("tail -n +2 /proc/swaps")
    }
    zram = [prio for name, prio in swaps.items() if "zram" in name]
    assert "/swap/swapfile" in swaps, swaps
    assert zram and min(zram) > swaps["/swap/swapfile"], swaps
    attrs = shell.run_check("lsattr /swap/swapfile")
    assert "C" in attrs[0].split()[0], attrs


def test_journal_is_in_ram(shell):
    """The journal lives on tmpfs, not on the card.

    Hardware matters here in a way it does not for most of this file: the VM
    counterpart asserts the same thing, but a VM has no flash to wear and no
    real card to lose. On a board this is the single biggest write source there
    is — 2.87 GB in one boot, once (modules/core/sendspin.nix) — so the
    assertion is cheap and the regression is expensive and invisible.
    """
    assert shell.run_check("findmnt -no FSTYPE -T /run/log/journal") == ["tmpfs"]
    shell.run_check("grep -qx 'Storage=volatile' /etc/systemd/journald.conf")

    # journald itself must not be writing to flash. The sync unit archives
    # sealed files there, so the directory may well exist by now — what must
    # never exist is a LIVE journal on the card, which is what Storage=persistent
    # would give back.
    mid = shell.run_check("cat /etc/machine-id")[0]
    shell.run_check(f"test ! -e /var/log/journal/{mid}/system.journal")

    # Both halves of the mechanism have to be armed, not merely installed.
    shell.run_check("systemctl is-active dashboard-assistant-journal-sync.timer")
    shell.run_check(
        "systemctl is-active dashboard-assistant-journal-sync-shutdown.service"
    )


def test_nix_builds_outside_the_tmpfs(shell):
    """A substituter miss during an on-device update must not build in RAM.

    This is the one failure in the flash-wear work that bricks a board instead
    of merely wearing it: /tmp on tmpfs, plus a 2 GB board, plus one
    unsubstituted derivation equals ENOSPC in the middle of nixos-rebuild
    switch, on something screwed to a wall. No VM test can see it — the VM has
    as much RAM as we hand it and no binary cache to miss.
    """
    assert shell.run_check("findmnt -no FSTYPE /tmp") == ["tmpfs"]
    # Nix's default build-dir, /nix/var/nix/builds, is left alone: it is on the
    # /nix filesystem. 1.0.0 pointed build-dir at the world-writable /var/tmp,
    # which Nix refuses, so every on-device build failed and every update with
    # it. A real build proves it, where reading the setting back would not.
    assert shell.run_check("findmnt -no FSTYPE -T /nix/var/nix") == ["btrfs"]
    probe = (
        'derivation { name = "build-dir-probe"; system = builtins.currentSystem; '
        'builder = "/bin/sh"; args = [ "-c" "echo ok > $out" ]; }'
    )
    shell.run_check(
        f"nix-build --no-out-link --option substituters '' -E '{probe}'",
        timeout=120,
    )
    _, _, code = shell.run("grep -q '^build-dir' /etc/nix/nix.conf")
    assert code != 0, "nix.conf sets build-dir; leave it at Nix's default"


def kiosk_cache(shell, timeout=180):
    """The kiosk's browser cache directory, once the kiosk session has made it.

    It is in the session's runtime directory (XDG_CACHE_HOME in kiosk.nix), so
    it exists only once greetd has logged the kiosk in. On a first boot these
    tests can get there before that: the bench once ran them while the session
    was still starting, and both failed on a healthy device. Waited for,
    bounded, so a session that never starts still fails, saying so.
    """
    cache = f"/run/user/{kiosk_uid(shell)}/kiosk-cache"
    _, _, code = shell.run(
        f"for i in $(seq {timeout}); do [ -d {cache} ] && break; sleep 1; done; [ -d {cache} ]",
        timeout=timeout + 30,
    )
    assert code == 0, f"no kiosk session after {timeout}s: {cache} never appeared"
    return cache


@pytest.mark.needs_display
def test_browser_cache_is_in_ram(shell):
    """Chromium's caches are on tmpfs, and nothing cache-shaped is left on flash.

    Hardware only, and not incidentally: tests/first-boot.nix force-disables
    greetd (without a GPU Chromium crash-loops and buries the signals that test
    is about), so no VM test ever starts a browser. checks.kiosk-flash-flags
    asserts the flags are *passed*; only a real session proves they took effect.
    """
    cache = kiosk_cache(shell)
    assert shell.run_check(f"findmnt -no FSTYPE -T {cache}") == ["tmpfs"]
    # Waited for, bounded: Chromium creates its disk cache lazily, and on a
    # first boot the kiosk can still be on the local waiting page when this
    # runs. Asserting at once failed a healthy device whose cache turned up a
    # minute later, exactly where it should.
    find = f"find {cache} -maxdepth 4 -type d -name '*Cache*'"
    dirs = shell.run_check(
        f'for i in $(seq 120); do [ -n "$({find})" ] && break; sleep 1; done; '
        f"{find} || true",
        timeout=150,
    )
    assert any("Cache" in d for d in dirs), (
        f"no Chromium cache under {cache} after 120s — either the browser never "
        f"started or it is caching somewhere else: {dirs}"
    )

    # The old on-flash location must not be filling up behind our back. A few
    # stray KiB from an earlier build are fine; a real cache is not.
    out = shell.run_check("du -sk /home/kiosk/.cache/chromium 2>/dev/null || echo 0")
    assert int(out[0].split()[0]) < 1024, out


@pytest.mark.needs_display
def test_no_gpu_shader_cache_in_the_profile(shell):
    """Chromium keeps no GPU shader cache in its profile on flash.

    These caches live in the profile, not under XDG_CACHE_HOME, so moving the
    cache to RAM missed them. They are memory-mapped and written back on every
    cache hit: on a Pi 5 sitting on one dashboard they were the only profile
    files that changed, and with btrfs' copy-on-write and DUP metadata they
    cost the card 100-120 MiB an hour, against about 12 with them in RAM.
    """
    profile = "/home/kiosk/.config/chromium/Default"
    found = shell.run_check(
        f"find {profile}/GPUCache {profile}/DawnGraphiteCache {profile}/DawnWebGPUCache "
        "-type f -name 'data_*' 2>/dev/null || true"
    )
    assert found == [], found


@pytest.mark.needs_display
def test_browser_cache_stays_within_its_cap(shell):
    """--disk-cache-size has to actually bound the tmpfs footprint.

    Those pages are only reclaimable because zram exists (memory.nix), and shmem
    is charged to the cgroup that faults it in — so an uncapped cache in /tmp
    becomes the memory pressure systemd-oomd then kills the kiosk session for,
    in a loop, with the files surviving the kill. Only reproducible with a real
    session rendering a real dashboard.
    """
    cache = kiosk_cache(shell)
    out = shell.run_check(f"du -sm {cache} | cut -f1")
    assert int(out[0]) < 96, f"browser cache is {out[0]} MiB, cap is 64 MiB"


@pytest.mark.needs_display
def test_screenshot_lands_on_tmpfs(shell):
    """The grim handoff frame goes to /run, never to the state dir on flash.

    Needs a Wayland session by construction: the writer is an in-session agent
    running as `kiosk` and the reader is the daemon running as
    dashboard-assistant, in two languages and two users. The VM test can assert
    the directory exists; only hardware can assert the handoff happens.

    Poked through the FIFO directly rather than over the HTTP API because the
    HA screenshot endpoint is authenticated — this is the same poke the daemon makes.
    """
    shell.run("rm -f /run/dashboard-assistant/screenshot.jpg")
    shell.run_check(
        "printf 'shot\n' > /var/lib/dashboard-assistant/screenshot.fifo"
    )
    shell.run_check(
        "sh -c 'for i in $(seq 50); do "
        "test -s /run/dashboard-assistant/screenshot.jpg && exit 0; "
        "sleep 0.2; done; exit 1'"
    )
    assert shell.run_check("findmnt -no FSTYPE -T /run/dashboard-assistant") == [
        "tmpfs"
    ]
    # ...and the old path stays empty. A frame here means the Nix writer and the
    # Go reader drifted apart and the card is taking a JPEG per HA poll again.
    shell.run_check("test ! -e /var/lib/dashboard-assistant/screenshot.jpg")


def test_seed_file_from_flashed_partition(shell):
    """Provisioning the way website/content/getting-started.md tells a user to do it.

    Drop dashboard-assistant.yaml in the root of the FAT partition the user sees,
    then make the importer read it. The file lands where a user would put it, on
    the real artifact built for this board — which is what matters here, and is
    what no VM test reaches. The one thing it is not is the literal user gesture:
    the partition is mounted on the board over the shell rather than through the
    SD-Mux with the card in the host's hands.

    It used to be a strict xfail. modules/core/configimport.nix read only /boot,
    which on this board is a directory on the btrfs root — so the file landed
    somewhere the importer never looked, the unit was skipped by a
    ConditionPathExists, and nothing was logged. bootImport now falls back to
    mounting the FAT partition read-only (by the label configimport.nix takes from
    sdImage.firmwarePartitionName, so the two cannot drift), which is what this
    proves.

    Nothing is cleared before the import. The provisioned marker no longer gates
    the unit — re-import is gated on the seed file's content hash — and this file
    is new content, so the importer must act on it unprompted. A `rm -f
    .../provisioned` here would hide a regression in exactly that.

    The partition is unmounted before the importer runs, both because that is what
    ejecting a card looks like and because the importer mounts it itself.
    """
    fat = mount_fat(shell)
    try:
        digest = write_seed(shell, fat, "from-partition")
    finally:
        umount_fat(shell)

    try:
        shell.run_check("systemctl restart dashboard-assistant-boot-import.service")
        # The hash of what was imported is recorded; that is what makes the next
        # boot a no-op instead of a re-import.
        shell.run_check(imported(digest))

        # And immediately re-running it must now do nothing, because the file has
        # not changed. Same mechanism a reboot relies on, without costing a boot.
        shell.run_check("systemctl restart dashboard-assistant-boot-import.service")
        log = shell.run_check(
            "journalctl -u dashboard-assistant-boot-import -n 5 --no-pager"
        )
        assert any("unchanged" in line for line in log), log
    finally:
        fat = mount_fat(shell)
        shell.run(f"rm -f {fat}/dashboard-assistant.yaml")
        umount_fat(shell)


def test_firmware_dropzone_files(shell):
    """The FAT partition explains itself.

    A user who opens this card sees 40-odd .dtb files, start.elf and u-boot.bin,
    and nothing saying a seed file belongs here — so the image stages a README
    and a commented example onto it (modules/core/configimport.nix). Hardware
    only: the staging rides on systemd-boot's extraFiles, i.e. on the bootloader
    installer having run inside disko's image build, which is worth asserting on
    the real artifact.
    """
    fat = mount_fat(shell)
    try:
        shell.run_check(f"test -f {fat}/README.txt")
        shell.run_check(f"test -f {fat}/dashboard-assistant.yaml.example")

        # The README has to name the file a user must create.
        shell.run_check(f"grep -q dashboard-assistant.yaml {fat}/README.txt")

        # The example must not be able to provision anything if it is renamed
        # without being edited: every non-blank line is a comment.
        out = shell.run_check(
            f"grep -cvE '^[[:space:]]*(#|$)' {fat}/dashboard-assistant.yaml.example"
            " || true"
        )
        assert out == ["0"], f"example has uncommented keys: {out}"

        # The ESP must stay big enough for the firmware *plus* a kernel and
        # initrd per retained generation (~70 MiB each, configurationLimit 3),
        # with room for unified kernel images later.
        # dashboardAssistant.diskLayout.espSize is 1 GiB for that reason, and
        # a silent revert to a smaller ESP would not fail until an update ran
        # out of space. Devices flashed before the bump keep 512 MiB.
        size = shell.run_check("lsblk -bno SIZE $(findmnt -no SOURCE /boot)")
        assert int(size[0]) >= 1024 * 1024 * 1024, f"ESP is only {size[0]} B"
    finally:
        umount_fat(shell)


@pytest.mark.needs_display
def test_kiosk_not_restarted_by_unchanged_seed(shell):
    """An import that applies nothing must not relaunch the session.

    The daemon restarts the kiosk whenever an import applies something
    (daemon/main.go handleImport), and its 8-second coalescing window does not
    cover the first restart after a daemon start — lastKioskRestart is the zero
    Time then, so the window has long since "expired". Hash-gating plus the
    importer's Before=greetd.service is what keeps a routine boot from visibly
    tearing the screen down and bringing it back.

    Deliberately measured as a *delta* around one no-op import rather than as
    "greetd started once this boot". An absolute count only holds on a boot
    where nothing was ever imported, and the seed tests above import twice on
    purpose — so the absolute form passed in the VM, failed here with
    greetd started 2 times, and was measuring test order rather than behaviour.

    No VM test can make this assertion at all: greetd is disabled there.
    """
    fat = mount_fat(shell)
    try:
        write_seed(shell, fat, "no-restart")
    finally:
        umount_fat(shell)

    def greetd_starts():
        out = shell.run_check(
            "journalctl -b -u greetd --no-pager | grep -c 'Started ' || true"
        )
        return int(out[0])

    try:
        # Import once so the file's hash is on record.
        shell.run_check("systemctl restart dashboard-assistant-boot-import.service")
        # Outlast the coalescing window (8 s) so that restart has actually
        # landed and cannot be counted against the no-op below.
        shell.run_check("sleep 12")
        before = greetd_starts()
        # Guard against the delta below passing vacuously: on a board where
        # greetd never came up at all, 0 -> 0 satisfies the assertion for
        # entirely the wrong reason.
        assert before >= 1, (
            "greetd has not started this boot, so a restart delta proves "
            "nothing — is the display attached?"
        )

        # Now the same file again. Unchanged, so the importer must skip it
        # outright: no POST, so nothing to restart the session for.
        shell.run_check("systemctl restart dashboard-assistant-boot-import.service")
        log = shell.run_check(
            "journalctl -u dashboard-assistant-boot-import -n 5 --no-pager"
        )
        assert any("unchanged" in line for line in log), log

        # Long enough that a deferred restart would have fired by now.
        shell.run_check("sleep 10")
        after = greetd_starts()
        assert after == before, (
            f"greetd restarted during a no-op import ({before} -> {after}): the "
            "seed file was unchanged, so nothing should have been applied"
        )
    finally:
        fat = mount_fat(shell)
        shell.run(f"rm -f {fat}/dashboard-assistant.yaml")
        umount_fat(shell)


def kiosk_browsers(shell):
    """PIDs of the kiosk's Chromium browser processes (not its renderers/helpers)."""
    out = shell.run_check(
        "ps -u kiosk -o pid=,args= | grep '[c]hromium/chromium ' | grep -v -- '--type=' || true"
    )
    return [line.split()[0] for line in out if line.strip()]


def wait_for_kiosk_browser(shell, not_pid=None, timeout=90):
    """Wait until a kiosk Chromium other than `not_pid` is up, and return its PID."""
    for _ in range(timeout):
        pids = [p for p in kiosk_browsers(shell) if p != not_pid]
        if pids:
            return pids[0]
        shell.run_check("sleep 1")
    raise AssertionError(f"no new kiosk browser within {timeout}s")


def sway_window_names(shell):
    """Every window title in the running kiosk Sway's tree."""
    uid = kiosk_uid(shell)
    pid = shell.run_check("pgrep -u kiosk -x sway | tail -1")[0]
    out = shell.run_check(
        f"swaymsg -s /run/user/{uid}/sway-ipc.{uid}.{pid}.sock -t get_tree "
        "| grep '\"name\":' || true"
    )
    return [line.split(":", 1)[1].strip().strip('",') for line in out]


@pytest.mark.needs_display
def test_kiosk_restart_never_runs_two_browsers_on_one_profile(shell):
    """Restarting the kiosk session brings back one browser, with its profile intact.

    The daemon relaunches the kiosk by restarting greetd (restartKiosk in
    daemon/config.go). Stopping greetd does not wait for the old session's
    Chromium to exit, and the launcher clears Chromium's SingletonLock, so the
    new browser used to start while the old one still held the profile: its
    databases came up "locked", Chromium tiled one "Profile error occurred"
    window per database beside the dashboard, and the old browser kept
    127.0.0.1:9222, leaving the new one only [::1]. Hardware only: no VM test
    starts a browser.

    A settled browser exits within a second of the restart, so the overlap
    needs one that is slow to let go. On the bench that was a browser seconds
    old, mid-autologin, after pairing — not reproducible on demand. Freezing
    the old browser with SIGSTOP stands in for it deterministically.
    """
    old = wait_for_kiosk_browser(shell)
    # Let the dashboard settle so the old browser has its databases open, as it
    # would on a device that has been up for a while.
    shell.run_check("sleep 20")

    shell.run_check(f"kill -STOP {old}")
    try:
        shell.run_check("systemctl restart greetd.service")
        new = wait_for_kiosk_browser(shell, not_pid=old)
        old_alive = shell.run(f"kill -0 {old}")[2] == 0
        # Profile errors surface once the new browser opens its databases.
        shell.run_check("sleep 20")
        windows = sway_window_names(shell)
        listeners = shell.run_check("ss -ltnp 'sport = :9222' | tail -n +2 || true")
    finally:
        # Let a still-frozen old browser go, so a failure here cannot wedge the
        # rest of the run.
        shell.run(f"kill -CONT {old} 2>/dev/null")

    assert not old_alive, "the new browser started while the old one still held the profile"
    assert "Profile error occurred" not in windows, windows
    assert any("127.0.0.1:9222" in l and f"pid={new}," in l for l in listeners), listeners


def test_seed_file_reimported_after_edit(shell, _bench):
    """Editing the seed file on the card re-provisions the device on the next boot.

    This is the behaviour the old provisioned-marker gate made impossible, and
    silently so. Costs a real boot, so it goes last — it invalidates where the
    console transcript is sitting for anything after it.
    """
    fat = mount_fat(shell)
    try:
        digest = write_seed(shell, fat, "edited")
    finally:
        umount_fat(shell)

    try:
        # The same ShellDriver instance comes back: reboot() deactivates and
        # re-activates it rather than rebuilding it, so `shell` stays valid.
        _bench.reboot()
        shell.run_check(imported(digest))
    finally:
        fat = mount_fat(shell)
        shell.run(f"rm -f {fat}/dashboard-assistant.yaml")
        umount_fat(shell)


def test_journal_archive_survives_a_reboot(shell, _bench):
    """The journal is in RAM, and the previous boot is still readable afterwards.

    This is the half of modules/core/flash-wear.nix with no upstream NixOS
    module behind it, so it is the half that has to be exercised rather than
    declared. The payoff being asserted is specifically that a *plain*
    `journalctl -b -1` finds the archive — no -D, no --merge — because "send me
    journalctl -b -1" is the entire remote-support story for a misbehaving
    device, and Storage=volatile is exactly the setting that would quietly end
    it.

    Costs a real boot, so it goes after test_seed_file_reimported_after_edit
    and invalidates the console transcript for anything following it.
    """
    mid = shell.run_check("cat /etc/machine-id")[0]
    shell.run_check("systemctl start dashboard-assistant-journal-sync.service")

    # Sealed files archived...
    shell.run_check(f"ls /var/log/journal/{mid}/*@*.journal")
    # ...the live one not (copying an mmap-written journal yields a torn file
    # journalctl reports as corrupt, so the `@` in the glob is load-bearing)...
    shell.run_check(f"test ! -e /var/log/journal/{mid}/system.journal")
    # ...and no half-written temp file left behind, which is what the
    # copy-to-temp-then-rename in the sync script buys.
    leftovers = shell.run_check(
        f"find /var/log/journal/{mid} -maxdepth 1 -name '.*.tmp'"
    )
    assert leftovers == [], leftovers

    # On btrfs the archive directory must be NOCOW, or the journal becomes the
    # worst case the filesystem has: many small appends, each a fresh extent.
    # This is the trick that finally works -- journald never creates anything
    # under /var/log/journal when Storage=volatile, so the sync script owns the
    # directory and can set +C before the first file lands. See the three
    # reverted attempts named in flash-wear.nix's header.
    attrs = shell.run_check(f"lsattr -d /var/log/journal/{mid}")
    assert "C" in attrs[0].split()[0], attrs

    _bench.reboot()

    out = shell.run_check("journalctl -b -1 --no-pager | wc -l")
    assert int(out[0]) > 0, "previous boot's journal was lost across a reboot"
