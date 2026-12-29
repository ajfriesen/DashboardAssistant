# Bluetooth proxy: does the hardware and the image support it?

Research notes for the Bluetooth proxy app (branch `codex/bluetooth-proxy`).
The question: can a Dashboard Assistant device forward Bluetooth Low Energy advertisements to Home Assistant on a Raspberry Pi 4, a Raspberry Pi 5 and an x86 mini-PC, with the NixOS image this repo builds? Passive forwarding comes first; active GATT connections come later.

Everything here was checked against the pins in `flake.lock` on 2026-12-21:

| Input | Pin |
| --- | --- |
| nixpkgs (`nixpkgs-unstable`, the system's nixpkgs) | `c555305170f8bdcc9d420912c04cdf3d6d61d08c` |
| nixos-hardware | `ec39df522f291a1da3bee80d3ff67d99c57a17b0` |
| Pi kernel (both boards) | `linux-rpi` 6.18.60, tag `stable_20261103` |
| x86 kernel | `linuxPackages_latest`, 7.3.7 |
| Raspberry Pi firmware (`config.txt`, DTBs) | `raspberrypi-firmware-1.20260915` |
| BlueZ | 5.87 |
| Home Assistant | 2026.12.3 (pins `habluetooth==7.2.1`, `bleak==3.0.2`) |

The kernel configs below come from the built kernels themselves, not from Nix expressions. The Pi kernels have `CONFIG_IKCONFIG=y`, so I extracted the config embedded in each `Image`: Pi 4 `/nix/store/z2hsw80j…-linux-rpi-6.18.60-stable_20261103`, Pi 5 `/nix/store/wmnvk1sh…-linux-rpi-6.18.60-stable_20261103`. For x86 I read the `linux-config-7.3.7` store path. The device trees were decompiled from the DTBs the firmware package ships. The firmware set is the `hardware.firmware` environment each configuration actually builds.

How the image acts on these findings is in `modules/core/bluetooth.nix` and [ADR 0025](../adr/0025-the-bluetooth-proxy-streams-bluez-advertisements-to-a-remote-scanner.md). The changes list below says what was taken up.

## Verdicts

### Raspberry Pi 4: works with the image as it stands, needs a bench check

The kernel, firmware, device tree and `config.txt` already have everything onboard Bluetooth needs. The kernel attaches the chip by itself through serdev and `hci_uart`'s Broadcom protocol, so the `hciattach` helper isn't needed. The firmware file `brcm/BCM4345C0.hcd` is in the image. Nothing in the repo takes the PL011 UART away from Bluetooth. Home Assistant lists the Pi 4B's CYW43455 as a "known working high-performance adapter".

What the image must change: nothing beyond `hardware.bluetooth.enable`. Don't switch on nixos-hardware's `hardware.raspberry-pi."4".bluetooth.enable`: it writes a Nix-side device-tree overlay, and this image never uses those (see Q1).

Confirm on a board (the bench has no Pi 4): that the adapter comes up with a real address and not as "unconfigured", and how well scanning holds up while Wi-Fi is busy.

### Raspberry Pi 5: works with `8250.nr_uarts=1`, confirmed on the bench

**Correction from the bench (2026-12-21).** The verdict below, "works with the image as it stands", was wrong. The Bluetooth UART is an 8250 port, and the Pi kernel is built with `CONFIG_SERIAL_8250_RUNTIME_UARTS=0`, so `serial8250_init` returns before it registers the 8250 driver (`8250_platform.c`, `if (nr_uarts == 0) return -ENODEV`). The UART's probe then fails in `serial_core_add_one_port` (`line >= drv->nr`): `bcm7271-uart 107d50c000.serial: error -EINVAL: unable to register 8250 port`, and there is no `hci0`. Raspberry Pi OS doesn't hit this because the firmware puts `8250.nr_uarts=1` on its command line, which never reaches a kernel booted through U-Boot and systemd-boot. `modules/hardware/rpi5.nix` now passes it. With it the bench Pi 5 brings up a configured `BCM4345C0` under its public address, and `labgrid/test_bluetooth.py` heard about 1,350 advertisements from 31 to 32 devices in 20 s over Ethernet. The Pi 4's Bluetooth is on its PL011, which isn't an 8250 port, so it shouldn't need the parameter, but no Pi 4 has been tried. What this missed: checking that a driver is built in is not checking that it can register.


It has the same kernel configuration and the same firmware set as the Pi 4. Its Bluetooth UART is a separate controller (`serial@7d50c000`, the `brcm,bcm7271-uart` 8250 driver, built in). That controller isn't the debug UART `ttyAMA10` this repo puts the console on, so they don't conflict. The "stripped" `linux-rpi` kernel does not drop any Bluetooth module: every module the Pi 4 kernel has is there.

What the image must change: nothing beyond `hardware.bluetooth.enable`.

Confirm on the bench: which BCM4345 revision it reports (C0 or C5; both firmware files are present), that the address is valid, and the scanning rate under Wi-Fi load. Home Assistant's adapter lists don't name the Pi 5 at all, neither as supported nor as unsupported.

### x86 mini-PC: works if the machine has a Linux-supported adapter

The 7.3.7 kernel builds `btusb`, `btintel`, `btintel_pcie`, `btrtl` and `btmtk`, and `hardware.enableRedistributableFirmware = true` is already set in `generic-x86-disk.nix`. That pulls in `linux-firmware` 20261124 with `intel/ibt-*`, `rtl_bt/*` and `mediatek/BT_RAM_CODE_*`.

The catch is the hardware, not the image. Mini-PCs ship with whatever combo card the vendor picked, or none, and Home Assistant's lists don't rate any Intel, MediaTek or onboard x86 adapter. The HA-listed USB dongles (CSR8510, BCM20702, RTL8761BU) are all supported by this kernel and firmware.

What the image must change: nothing beyond `hardware.bluetooth.enable`. This is the board to watch for the duplicate-filter problem in Q4, because Realtek and MediaTek controllers keep the controller's duplicate filter on during D-Bus discovery.

There is no x86 board on the bench, so nothing here has been run on x86 hardware.

### Concrete image changes, all boards

1. `hardware.bluetooth.enable = true` on every board. Done once, in `modules/core/bluetooth.nix`, not in the board modules.
2. `powerOnBoot = false`. It becomes BlueZ's `Policy.AutoEnable` ([nixpkgs bluetooth.nix L28-31](https://github.com/NixOS/nixpkgs/blob/c555305170f8bdcc9d420912c04cdf3d6d61d08c/nixos/modules/services/hardware/bluetooth.nix#L28-L31)). Done: the daemon powers the adapter only while the proxy is on.
3. Not taken up yet, the main open limit: for passive scanning, or to get every advertisement on Realtek and MediaTek adapters: `hardware.bluetooth.settings.General.Experimental = true`, which exposes `AdvertisementMonitorManager1`. See Q4.
4. Done, for the VM test (`tests/bluetooth-proxy.nix`): a `bluez` override built with `--enable-testing` that installs `emulator/btvirt`, plus `hci_vhci` loaded in the test VM. See Q6.
5. Nothing else. No extra kernel modules, firmware, `config.txt` overlay, `kernelParams` or D-Bus policy is needed for D-Bus scanning as a non-root user.

## Q1. Pi 4 and Pi 5 onboard Bluetooth

### Chip and how it is attached

- **Chip:** The Raspberry Pi documentation only says "Bluetooth 5.0 and Bluetooth Low Energy (BLE)" for the Pi 4 and Pi 5 and doesn't name the part ([sbc-models.adoc L58, L171](https://github.com/raspberrypi/documentation/blob/691dd2728542b8fe9942d92e195616a04547ee27/documentation/asciidoc/computers/sbcs/sbc-models.adoc#L58)). These sources do point to the CYW43455:
  - Home Assistant lists "Raspberry Pi 4B (CYW43455)" ([connectivity/bluetooth.markdown L126-131](https://github.com/home-assistant/home-assistant.io/blob/a741ef0cc80e939f071032697e439b48955cce75/source/_connectivity/bluetooth.markdown#L126-L131)).
  - The Wi-Fi board files that ship for both boards are `brcmfmac43455-sdio.raspberrypi,4-model-b.*` and `…,5-model-b.*`, from RPi-Distro firmware-nonfree via nixos-hardware ([raspberry-pi-wireless-firmware.nix](https://github.com/NixOS/nixos-hardware/blob/ec39df522f291a1da3bee80d3ff67d99c57a17b0/raspberry-pi/common/raspberry-pi-wireless-firmware.nix)).
  - The Pi 5 device tree's GPIO line names include `BT_RTS BT_CTS BT_TXD BT_RXD … BT_ON` next to `WIFI_SDIO_*` (decompiled `bcm2712-rpi-5-b.dtb`).

  The Bluetooth half reports its own revision at boot. `btbcm` maps subversion `0x6119` to `BCM4345C0` and `0x6606` to `BCM4345C5` ([btbcm.c L513-514](https://github.com/raspberrypi/linux/blob/stable_20261103/drivers/bluetooth/btbcm.c#L513-L514)). Which one the Pi 5 reports is a bench check (`journalctl -k | grep BCM`).
- **Pi 4 attachment:** The Bluetooth node is a child of the PL011 `uart0` (`serial@7e201000`), with `compatible = "brcm,bcm43438-bt"`, `max-speed = 3000000` and `status = "okay"`, in the firmware's `bcm2711-rpi-4-b.dtb`. The aliases are `serial1 = uart0` and `serial0 = serial@7e215040`, the mini UART. The Raspberry Pi docs say the same: on the Pi 3 and 4 the primary UART is UART1 (mini UART) and the secondary, Bluetooth, is UART0 ([interfaces.adoc L256-283](https://github.com/raspberrypi/documentation/blob/691dd2728542b8fe9942d92e195616a04547ee27/documentation/asciidoc/computers/configuration/interfaces.adoc#L256-L283), and [L376](https://github.com/raspberrypi/documentation/blob/691dd2728542b8fe9942d92e195616a04547ee27/documentation/asciidoc/computers/configuration/interfaces.adoc#L376): "the more capable PL011 UART0 is connected to the Bluetooth controller by default"). The vendor `.dts` is [bcm2711-rpi-4-b.dts L314-317, L408-419](https://github.com/raspberrypi/linux/blob/stable_20261103/arch/arm/boot/dts/broadcom/bcm2711-rpi-4-b.dts#L314-L317).
- **Pi 5 attachment:** The Bluetooth node is a child of `uarta`, `serial@7d50c000`, `compatible = "brcm,bcm7271-uart"`, in the firmware's `bcm2712-rpi-5-b.dtb`. That controller isn't the debug UART (`uart10 = serial@7d001000`, a PL011, `ttyAMA10`) and isn't the GPIO-header UART (`uart0`, on RP1). The Raspberry Pi docs table lists the Pi 5's Bluetooth UART as a "Dedicated UART" ([interfaces.adoc L276-278](https://github.com/raspberrypi/documentation/blob/691dd2728542b8fe9942d92e195616a04547ee27/documentation/asciidoc/computers/configuration/interfaces.adoc#L276-L278)).
- **Driver path on both boards:** The UART driver hands the child node to serdev, and `hci_uart`'s Broadcom protocol (`hci_bcm`) binds to `brcm,bcm43438-bt` ([hci_bcm.c L1596](https://github.com/raspberrypi/linux/blob/stable_20261103/drivers/bluetooth/hci_bcm.c#L1596)). It then calls `btbcm_initialize` and `btbcm_finalize`. This is why Raspberry Pi OS's `btuart` script exits early when the kernel has already done it: "Bail out if the kernel is managing the Bluetooth modem initialisation" ([pi-bluetooth btuart](https://github.com/RPi-Distro/pi-bluetooth/blob/6d8eeb2f3f400b94dbbab548e6a2c1278921506b/usr/bin/btuart)). NixOS needs no `hciattach` and no `pi-bluetooth`.

### Firmware

- `btbcm` asks for, in order: `brcm/<hw>.<board>.hcd`, then `brcm/<hw>.hcd`, then `brcm/BCM.<board>.hcd`, then `brcm/BCM.hcd`. `<board>` is the root `compatible`, for example `raspberrypi,4-model-b` ([btbcm.c L548-568, L655-700](https://github.com/raspberrypi/linux/blob/stable_20261103/drivers/bluetooth/btbcm.c#L655-L700)). A missing file isn't fatal: it logs "firmware Patch file not found" and carries on with the ROM firmware.
- On both Pis the image has `brcm/BCM4345C0.hcd.zst` and `brcm/BCM4345C5.hcd.zst`, from nixos-hardware's `raspberrypi-wireless-firmware-0-unstable-2026-11-09`. That package copies RPi-Distro `bluez-firmware/debian/firmware/broadcom` ([raspberry-pi-wireless-firmware.nix L42-43](https://github.com/NixOS/nixos-hardware/blob/ec39df522f291a1da3bee80d3ff67d99c57a17b0/raspberry-pi/common/raspberry-pi-wireless-firmware.nix#L42-L43)). The board modules add it through `hardware.firmware` ([4/default.nix L58](https://github.com/NixOS/nixos-hardware/blob/ec39df522f291a1da3bee80d3ff67d99c57a17b0/raspberry-pi/4/default.nix#L58), [5/default.nix L53](https://github.com/NixOS/nixos-hardware/blob/ec39df522f291a1da3bee80d3ff67d99c57a17b0/raspberry-pi/5/default.nix#L53)).
- nixpkgs' `raspberrypiWirelessFirmware` (2025-04-08) gets added too, because `enableRedistributableFirmware` adds it on aarch64 ([all-firmware.nix L85](https://github.com/NixOS/nixpkgs/blob/c555305170f8bdcc9d420912c04cdf3d6d61d08c/nixos/modules/hardware/all-firmware.nix#L85)). The newer nixos-hardware copy wins, because "the first package in the list takes precedence" ([udev.nix L306-308](https://github.com/NixOS/nixpkgs/blob/c555305170f8bdcc9d420912c04cdf3d6d61d08c/nixos/modules/services/hardware/udev.nix#L306-L308)). I confirmed this in the built environment: `BCM4345C0.hcd.zst` links to the 2026-11-09 package. `linux-firmware` doesn't ship `BCM4345C0.hcd`.
- The firmware is zstd-compressed (NixOS defaults to `zstd` for kernels 5.19 and newer, [udev.nix L321-333](https://github.com/NixOS/nixpkgs/blob/c555305170f8bdcc9d420912c04cdf3d6d61d08c/nixos/modules/services/hardware/udev.nix#L321-L333)). Both Pi kernels have `CONFIG_FW_LOADER_COMPRESS_ZSTD=y`.

### Kernel configuration (read from the built kernels)

The nixos-hardware kernel is `linux-rpi` tag `stable_20261103` with `bcm2711_defconfig` (Pi 4) or `bcm2712_defconfig` (Pi 5), plus nixpkgs' common config ([common/kernel.nix L14, L31-38](https://github.com/NixOS/nixos-hardware/blob/ec39df522f291a1da3bee80d3ff67d99c57a17b0/raspberry-pi/common/kernel.nix#L14)). These options are identical on the two boards:

```
CONFIG_BT=m  CONFIG_BT_LE=y  CONFIG_BT_BREDR=y
CONFIG_BT_HCIUART=m  CONFIG_BT_HCIUART_SERDEV=y  CONFIG_BT_HCIUART_BCM=y  CONFIG_BT_HCIUART_H4=y
CONFIG_BT_BCM=m  CONFIG_BT_HCIBTUSB=m  CONFIG_BT_HCIBTUSB_BCM=y  CONFIG_BT_HCIBTUSB_RTL=y  CONFIG_BT_HCIBTUSB_MTK=y
CONFIG_BT_INTEL=m  CONFIG_BT_RTL=m  CONFIG_BT_MTK=m  CONFIG_BT_HCIVHCI=m
CONFIG_SERIAL_DEV_BUS=y  CONFIG_SERIAL_DEV_CTRL_TTYPORT=y
CONFIG_SERIAL_AMBA_PL011=y  CONFIG_SERIAL_8250_BCM7271=y
CONFIG_FW_LOADER_COMPRESS_ZSTD=y
# CONFIG_BT_MSFTEXT is not set   # CONFIG_BT_AOSPEXT is not set
```

The module trees agree. Both have `hci_uart.ko.xz`, `btbcm.ko.xz`, `btusb.ko.xz` and `hci_vhci.ko.xz`, and `modules.alias` maps `of:…Cbrcm,bcm43438-bt` to `hci_uart`, so udev loads it on its own. The Pi 5's "stripped" kernel, which in `rpi5.nix` means `boot.initrd.allowMissingModules`, is missing initrd modules such as `tpm-crb`, but no Bluetooth module is missing.

USB dongles work on the Pis too: `btusb`, `btrtl`, `btintel` and `btmtk` are built for both.

### Can anything in this repo take the UART away from Bluetooth?

No. Checked one by one:

- **`config.txt`**, built from nixos-hardware's defaults: `[all] enable_uart=1` and `[pi5] enable_uart=0`, plus `dtoverlay=vc4-kms-v3d`. There's no `disable-bt`, no `miniuart-bt` and no `dtparam=krnbt=off`.
  - On the Pi 4, `enable_uart=1` turns on the mini UART on GPIO 14/15 as the primary UART and fixes the core clock ([interfaces.adoc L324-345](https://github.com/raspberrypi/documentation/blob/691dd2728542b8fe9942d92e195616a04547ee27/documentation/asciidoc/computers/configuration/interfaces.adoc#L324-L345)). It leaves the PL011 on Bluetooth. nixos-hardware sets it because U-Boot hangs on the Pi 4 without it ([config-txt-defaults.nix L25-27](https://github.com/NixOS/nixos-hardware/blob/ec39df522f291a1da3bee80d3ff67d99c57a17b0/raspberry-pi/common/config-txt-defaults.nix#L25-L27)).
  - On the Pi 5, `enable_uart=0` only concerns the GPIO-header UART.
- **`kernelParams`**: The Pis get `console=tty0` (`rpi-disk-image.nix`). The Pi 5 also gets `console=ttyAMA10,115200n8`, the debug connector (`rpi5.nix`). Neither touches `ttyAMA0` on the Pi 4 or `serial@7d50c000` on the Pi 5. `modules/dev.nix` adds `console=ttyS0` only on x86. Even on a Pi 4, `ttyS0` would be the mini UART, not Bluetooth.
- **Device tree:** This image deliberately leaves the DT to the GPU firmware (`boot.loader.systemd-boot.installDeviceTree = false`, `rpi-disk-image.nix`). The firmware DTB already has the Bluetooth node enabled. nixos-hardware's Pi 4 `bluetooth.enable` option only adds a `hardware.deviceTree.overlays` entry that rewrites `uart0_pins` to GPIO 30-33. It also forces `apply-overlays-dtmerge` and narrows `hardware.deviceTree.filter` ([4/bluetooth.nix](https://github.com/NixOS/nixos-hardware/blob/ec39df522f291a1da3bee80d3ff67d99c57a17b0/raspberry-pi/4/bluetooth.nix)). Here the overlay never reaches the board, so leave the option off. The firmware's own DT is the same one Raspberry Pi OS boots with.

### One thing that can still stop it: the Bluetooth address

The BCM4345C0 and C5 come up with a placeholder address. `btbcm` recognises it, tries an EFI variable, and otherwise sets `HCI_QUIRK_INVALID_BDADDR` ([btbcm.c L127-146](https://github.com/raspberrypi/linux/blob/stable_20261103/drivers/bluetooth/btbcm.c#L127-L146)). `hci_bcm` sets `HCI_QUIRK_USE_BDADDR_PROPERTY` ([hci_bcm.c L648](https://github.com/raspberrypi/linux/blob/stable_20261103/drivers/bluetooth/hci_bcm.c#L648)). The core then reads `local-bd-address` from the DT, and if it is still invalid it brings the controller up **unconfigured** ([hci_sync.c L5130-5160](https://github.com/raspberrypi/linux/blob/stable_20261103/net/bluetooth/hci_sync.c#L5130-L5160)). BlueZ ignores an unconfigured controller.

The DTB on disk has `local-bd-address = [00 00 00 00 00 00]`, and the Pi 4 node also has `fallback-bd-address`. The GPU firmware fills in the real address at boot. Raspberry Pi OS covers the case where it doesn't with `bthelper`, which writes an address derived from the serial number ([pi-bluetooth bthelper](https://github.com/RPi-Distro/pi-bluetooth/blob/6d8eeb2f3f400b94dbbab548e6a2c1278921506b/usr/bin/bthelper)). This image has no such helper.

Because the firmware's DT reaches Linux through U-Boot's EFI handoff (verified on the bench for `ttyAMA10`, see `rpi5.nix`), I expect the address to be there, but I have not seen it. **Bench check:** `btmgmt info` should list the controller under its real address and not as unconfigured. If it comes up unconfigured, the fix is a small `bthelper`-like unit, or `btmgmt public-addr`.

## Q2. Wi-Fi/Bluetooth coexistence, Home Assistant's rating, connection limits

- **One radio, time-shared.** The CYW43455 is a 1x1 combo chip. Infineon describes its Bluetooth receive path as shared with the WLAN receive path ("sLNA") to save an antenna, with on-chip coexistence logic. I could only read this in search summaries of [Infineon's product page](https://www.infineon.com/cms/de/product/wireless-connectivity/airoc-wi-fi-plus-bluetooth-combos/cyw43455/); the page itself did not render for me, and the datasheet's "Advanced Bluetooth/WLAN Coexistence" section is only on third-party mirrors. Treat the details as unverified. The Linux side backs up the principle: `brcmfmac` writes the firmware's `btc_params` coexistence registers, for example to protect DHCP ([brcmfmac btcoex.c](https://github.com/raspberrypi/linux/blob/stable_20261103/drivers/net/wireless/broadcom/brcm80211/brcmfmac/btcoex.c)). Home Assistant names the cost directly: bundling advertisements reduces "the time that Bluetooth and WiFi compete for air time for devices that share a radio" ([connectivity/bluetooth.markdown L278](https://github.com/home-assistant/home-assistant.io/blob/a741ef0cc80e939f071032697e439b48955cce75/source/_connectivity/bluetooth.markdown#L278)).
- **What this means for us:** A Pi on Wi-Fi uses the same radio to send every advertisement on to Home Assistant. Batch advertisements in what the device sends to Home Assistant rather than sending them one at a time. Ethernet removes the contention. **Bench check:** advertisements per second with Wi-Fi idle, with Wi-Fi busy (the dashboard streaming a camera), and with Ethernet.
- **Home Assistant's rating, exact:** Under "Known working high-performance adapters", "Cypress based adapters": "Raspberry Pi 3B+ (CYW43455)", "Raspberry Pi 4B (CYW43455)", and "These adapters are connected via the UART bus which may limit their performance" ([L126-131](https://github.com/home-assistant/home-assistant.io/blob/a741ef0cc80e939f071032697e439b48955cce75/source/_connectivity/bluetooth.markdown#L126-L131)). The Pi 5 isn't listed anywhere. In the "best to worst" ranking, "Onboard high performance adapter" with passive scanning and with active scanning comes below USB high-performance adapters and ESPHome proxies, and above "known working" adapters ([L300-311](https://github.com/home-assistant/home-assistant.io/blob/a741ef0cc80e939f071032697e439b48955cce75/source/_connectivity/bluetooth.markdown#L300-L311)).
- **The bar for "high performance":** Connect in about 1 s or less, at least one advertisement per second per device without drops, 95% of connections within two tries, and "Must be able to hold five (5) connections at the same time" ([L133-149](https://github.com/home-assistant/home-assistant.io/blob/a741ef0cc80e939f071032697e439b48955cce75/source/_connectivity/bluetooth.markdown#L133-L149)).
- **Connection slots:** For a local adapter, Home Assistant uses the adapter's reported slot count, or else `DEFAULT_CONNECTION_SLOTS = 5` ([HA bluetooth/__init__.py L457-460](https://github.com/home-assistant/core/blob/2026.12.3/homeassistant/components/bluetooth/__init__.py#L457-L460), [bluetooth-adapters const.py L14](https://github.com/Bluetooth-Devices/bluetooth-adapters/blob/v2.4.0/src/bluetooth_adapters/const.py#L14)). For a remote scanner the integration passes `connection_slots` itself (Q5). I found no primary source for the CYW43455's real LE connection limit. The safe number to advertise is the 5 Home Assistant's own test uses, to be measured on the bench.
- **Passive scanning on Linux** "needs BlueZ 5.63 or later with experimental features enabled" ([L242](https://github.com/home-assistant/home-assistant.io/blob/a741ef0cc80e939f071032697e439b48955cce75/source/_connectivity/bluetooth.markdown#L242)). Home Assistant wants BlueZ 5.63 or newer and kernel 5.15.62 or newer ([integrations/bluetooth.markdown L30-36](https://github.com/home-assistant/home-assistant.io/blob/a741ef0cc80e939f071032697e439b48955cce75/source/_integrations/bluetooth.markdown#L30-L36)). We have BlueZ 5.87 and kernels 6.18 and 7.3.

## Q3. x86 adapters, drivers and firmware

- **Kernel 7.3.7** (`linuxPackages_latest`, set in `generic-x86-disk.nix`): `CONFIG_BT_HCIBTUSB=m`, `CONFIG_BT_INTEL=m`, `CONFIG_BT_INTEL_PCIE=m`, `CONFIG_BT_RTL=m`, `CONFIG_BT_HCIBTUSB_RTL=y`, `CONFIG_BT_MTK=m`, `CONFIG_BT_HCIBTUSB_MTK=y`, `CONFIG_BT_HCIVHCI=m`, `CONFIG_FW_LOADER_COMPRESS_ZSTD=y`. `CONFIG_BT_MSFTEXT` is not set.
- **Intel (AX200, AX201, AX210, AX211 and newer):** Even the CNVi parts present their Bluetooth half as a USB device. `btusb` matches Intel IDs `8087:0025 … 0040, 0a2b, 0aaa` with `BTUSB_INTEL_COMBINED` ([btusb.c L496-519](https://github.com/raspberrypi/linux/blob/stable_20261103/drivers/bluetooth/btusb.c#L496-L519); the same driver sources build the x86 kernel). Newer Wi-Fi 7 parts use `btintel_pcie`. `btintel` picks firmware from what the chip reports, not from the product name: `intel/ibt-<hw_variant>-<…>.sfi/.ddc` or `intel/ibt-%04x-%04x.sfi` ([btintel.c L1993-2002, L2270-2308](https://github.com/raspberrypi/linux/blob/stable_20261103/drivers/bluetooth/btintel.c#L1993-L2002)). The image's linux-firmware has 125 `intel/ibt-*` files, including `ibt-20-1-3`, `ibt-19-0-4`, `ibt-0041-0041`, `ibt-0040-0041`, `ibt-0180-*`, `ibt-0190-*` and `ibt-0291-*` ([linux-firmware WHENCE @20261124](https://gitlab.com/kernel-firmware/linux-firmware/-/blob/20261124/WHENCE)). Which product needs which file I could only infer. The kernel logs the filename it loads, so check that on the machine.
- **Realtek (RTL8761B/BU dongles, RTL8852 combos):** `btusb` with `BTUSB_REALTEK` ([btusb.c L636, L821-830](https://github.com/raspberrypi/linux/blob/stable_20261103/drivers/bluetooth/btusb.c#L636)). `btrtl` loads `rtl_bt/rtl8761b_fw` and `rtl_bt/rtl8761bu_fw` plus `_config` ([btrtl.c L217-230, L1535-1537](https://github.com/raspberrypi/linux/blob/stable_20261103/drivers/bluetooth/btrtl.c#L217-L230)). All are in the image. One quirk: `rtl8761b_fw.bin` and `rtl8761b_config.bin` in the x86 firmware environment come from nixpkgs' separate `rtl8761b-firmware` package (Realtek's Android tree, `rtk1395`), added by `enableRedistributableFirmware` ([all-firmware.nix L79](https://github.com/NixOS/nixpkgs/blob/c555305170f8bdcc9d420912c04cdf3d6d61d08c/nixos/modules/hardware/all-firmware.nix#L79)), not from linux-firmware. `rtl8761bu_*`, which the HA-listed dongles use, comes from linux-firmware.
- **MediaTek (MT7921/MT7922/MT7925, common in AMD mini-PCs):** `btusb` plus `btmtk`, firmware `mediatek/BT_RAM_CODE_MT7961_1_2_hdr.bin`, `…MT7922_1_1_hdr.bin`, `mt7925/…` ([btmtk.h L7-12](https://github.com/raspberrypi/linux/blob/stable_20261103/drivers/bluetooth/btmtk.h#L7-L12)). These are in the image.
- **`enableRedistributableFirmware` covers all of the above** (`linux-firmware` and `rtl8761b-firmware`, [all-firmware.nix L66-85](https://github.com/NixOS/nixpkgs/blob/c555305170f8bdcc9d420912c04cdf3d6d61d08c/nixos/modules/hardware/all-firmware.nix#L66-L85)). The repo sets it in `generic-x86-disk.nix` and `rpi-disk-image.nix`. It doesn't cover the extra Broadcom USB patch files Home Assistant mentions for BCM20702 dongles (`broadcom-bt-firmware`). nixpkgs adds those only with `enableAllFirmware` (all-firmware.nix L87-93), and Home Assistant notes they "may require additional patch files" ([L97-104](https://github.com/home-assistant/home-assistant.io/blob/a741ef0cc80e939f071032697e439b48955cce75/source/_connectivity/bluetooth.markdown#L97-L104)).
- **Home Assistant's recommendations:**
  - CSR8510A10 dongles are its first group of "high-performance" adapters; the developers use a Feasycom FSC-BP119 ([L60-95](https://github.com/home-assistant/home-assistant.io/blob/a741ef0cc80e939f071032697e439b48955cce75/source/_connectivity/bluetooth.markdown#L60-L95)).
  - BCM20702 dongles are listed as high-performance too.
  - RTL8761BU dongles are only "known working". They "do not have a reset pin … may have to be physically unplugged" ([L151-185](https://github.com/home-assistant/home-assistant.io/blob/a741ef0cc80e939f071032697e439b48955cce75/source/_connectivity/bluetooth.markdown#L151-L185)).
  - Use a USB 2.0 port and an extension cable away from USB 3 ([L313-353](https://github.com/home-assistant/home-assistant.io/blob/a741ef0cc80e939f071032697e439b48955cce75/source/_connectivity/bluetooth.markdown#L313-L353)).
  - Intel and MediaTek onboard adapters aren't rated at all.
- Both Pi kernels and the x86 kernel set `CONFIG_BT_HCIBTUSB_AUTOSUSPEND=y`. USB dongles may be autosuspended between uses. If a dongle drops out on the bench, `btusb.enable_autosuspend=0` is the first knob to try. This is a hypothesis, not observed.

## Q4. BlueZ: what discovery does, and what reaches a D-Bus client

All references are BlueZ 5.87 ([GitHub mirror, tag 5.87](https://github.com/bluez/bluez/tree/5.87)) and the kernel at `raspberrypi/linux` `stable_20261103`. The Bluetooth core there matches mainline 6.18.

### StartDiscovery is active scanning

`StartDiscovery` becomes `MGMT_OP_START_DISCOVERY`. If any client has a filter, it becomes `MGMT_OP_START_SERVICE_DISCOVERY` instead ([adapter.c L1956-1985](https://github.com/bluez/bluez/blob/5.87/src/adapter.c#L1956-L1985)). In the kernel both run `hci_start_discovery_sync` → `hci_active_scan_sync`, which calls `hci_start_scan_sync(hdev, LE_SCAN_ACTIVE, …)` ([hci_sync.c L6109-6166, L6193-6232](https://github.com/raspberrypi/linux/blob/stable_20261103/net/bluetooth/hci_sync.c#L6109-L6166)). The duty cycle is 100% (window = interval = 11.25 ms, [hci_core.h L2383-2384](https://github.com/raspberrypi/linux/blob/stable_20261103/include/net/bluetooth/hci_core.h#L2383-L2384)).

Each LE scan stops after `DISCOV_LE_TIMEOUT` = 10.24 s ([hci_core.h L2399](https://github.com/raspberrypi/linux/blob/stable_20261103/include/net/bluetooth/hci_core.h#L2399)). bluetoothd restarts it straight away for filtered discovery (`no_scan_restart_delay`, [adapter.c L1913, L2124-2125](https://github.com/bluez/bluez/blob/5.87/src/adapter.c#L2124-L2125)) and after 5 s for unfiltered discovery (`IDLE_DISCOV_TIMEOUT`, L77). A filter removes that gap.

### Passive scanning only comes through the experimental AdvertisementMonitor API

`org.bluez.AdvertisementMonitorManager1` and `AdvertisementMonitor1` are marked `[experimental]` ([AdvertisementMonitorManager.rst L18](https://github.com/bluez/bluez/blob/5.87/doc/org.bluez.AdvertisementMonitorManager.rst), [AdvertisementMonitor.rst L30](https://github.com/bluez/bluez/blob/5.87/doc/org.bluez.AdvertisementMonitor.rst)). bluetoothd exposes them when `Experimental = true` is set in `main.conf` ([main.conf L125-127](https://github.com/bluez/bluez/blob/5.87/src/main.conf#L125-L127)) or it is started with `-E`.

On NixOS that's `hardware.bluetooth.settings.General.Experimental = true`. It's a runtime switch: nixpkgs' `bluez` `enableExperimental` configure flag is about building experimental extras and isn't needed ([bluez package.nix L10, L99](https://github.com/NixOS/nixpkgs/blob/c555305170f8bdcc9d420912c04cdf3d6d61d08c/pkgs/by-name/bl/bluez/package.nix#L99)).

With a monitor registered and no discovery running, the kernel scans passively. The duplicate filter is off, and the duty cycle is window 30 ms per 60 ms ([hci_sync.c L3252-3268, L3301-3340](https://github.com/raspberrypi/linux/blob/stable_20261103/net/bluetooth/hci_sync.c#L3252-L3268)). Our kernels have no MSFT extension (`CONFIG_BT_MSFTEXT` unset), so the pattern matching happens in bluetoothd, not on the controller.

NixOS gotcha: the `bluetooth` unit has `restartIfChanged = false` ([bluetooth.nix L147](https://github.com/NixOS/nixpkgs/blob/c555305170f8bdcc9d420912c04cdf3d6d61d08c/nixos/modules/services/hardware/bluetooth.nix#L147)). A `main.conf` change shipped in an in-place update only takes effect after a reboot or a manual restart.

### What `DuplicateData: true` really does

- **In bluetoothd:** With it set, `device_set_manufacturer_data` and `device_set_service_data` clear the stored values before adding the new ones. So every report that carries manufacturer or service data emits `PropertiesChanged`, even when nothing changed ([adapter.c L7241-7250, L7478-7491](https://github.com/bluez/bluez/blob/5.87/src/adapter.c#L7478-L7491); [device.c L2468-2475](https://github.com/bluez/bluez/blob/5.87/src/device.c#L2468-L2475)). Without it, a signal only fires on change. The doc string says the same ([Adapter.rst L136-141](https://github.com/bluez/bluez/blob/5.87/doc/org.bluez.Adapter.rst)). A report with only a name, flags or RSSI produces a signal only when one of those changes.
- **The controller's duplicate filter is a separate matter, and BlueZ's option doesn't control it.** `hci_active_scan_sync` turns the controller's filter **on** (`LE_SCAN_FILTER_DUP_ENABLE`) unless an advertisement monitor is registered, or unless the controller has `HCI_QUIRK_STRICT_DUPLICATE_FILTER` *and* the discovery uses result filtering ([hci_sync.c L6116, L6148-6161](https://github.com/raspberrypi/linux/blob/stable_20261103/net/bluetooth/hci_sync.c#L6148-L6161)). Service discovery, which is what a filtered D-Bus discovery becomes, sets `result_filtering = true` ([mgmt.c L6180](https://github.com/raspberrypi/linux/blob/stable_20261103/net/bluetooth/mgmt.c#L6180)). Which controllers have the quirk:
  - **Broadcom (both Pis):** `btbcm_finalize` sets the quirk ([btbcm.c L703-719](https://github.com/raspberrypi/linux/blob/stable_20261103/drivers/bluetooth/btbcm.c#L716)), so the controller's filter is **off** during our discovery. Every advertisement reaches bluetoothd.
  - **Intel:** set for every Intel device ([btintel.c L3488-3489](https://github.com/raspberrypi/linux/blob/stable_20261103/drivers/bluetooth/btintel.c#L3488-L3489)), so the filter is **off**.
  - **Realtek, MediaTek, CSR:** not set by `btrtl` or `btmtk` (grep finds none), so the filter stays **on**. The controller then reports each advertiser about once per 10.24 s scan. Whether "duplicate" means "same address" or "same address and same data" is up to the controller. For button presses and fast sensors this matters. The fix is to register an AdvertisementMonitor alongside the discovery, which makes the kernel turn the controller's filter off (L6148). That needs `Experimental = true`.

### Answering the coordinator's question: flagless and non-connectable advertisements during `{Transport: le, DuplicateData: true}`

They are **not dropped**:

1. **Kernel:** `process_adv_report` accepts `ADV_IND`, `ADV_DIRECT_IND`, `ADV_SCAN_IND`, `ADV_NONCONN_IND` and `SCAN_RSP`. It marks `ADV_NONCONN_IND` and `ADV_SCAN_IND` with `MGMT_DEV_FOUND_NOT_CONNECTABLE` and forwards them ([hci_event.c L6150-6170, L6255-6258](https://github.com/raspberrypi/linux/blob/stable_20261103/net/bluetooth/hci_event.c#L6255-L6258)). During active scanning it merges a scan response into the advertising report it follows. It flags a scan response that matches nothing as `MGMT_DEV_FOUND_SCAN_RSP` (L6290-6296). `mgmt_device_found` filters on discoverable flags only for *limited* discovery, and otherwise applies only the service-discovery RSSI and UUID filter ([mgmt.c L10608-10626](https://github.com/raspberrypi/linux/blob/stable_20261103/net/bluetooth/mgmt.c#L10608-L10626)). We set no RSSI and no UUIDs, so everything passes.
2. **bluetoothd:**
   - `device_is_discoverable` normally drops LE reports without the General or Limited Discoverable flag (`FilterDiscoverable`, default true, [main.conf L151-158](https://github.com/bluez/bluez/blob/5.87/src/main.conf#L151-L158)). But its first branch is `if (bdaddr_type == BDADDR_BREDR || adapter->filtered_discovery) discoverable = true;` ([adapter.c L7252-7263](https://github.com/bluez/bluez/blob/5.87/src/adapter.c#L7252-L7263)).
   - `filtered_discovery` is true once a discovery started with a merged filter ([adapter.c L1867-1875](https://github.com/bluez/bluez/blob/5.87/src/adapter.c#L1867-L1875)).
   - Our filter counts as a real filter because `merge_discovery_filters` only treats a filter as "regular" when `uuids`, `rssi` and `pathloss` are empty, `type` equals the adapter's scan type, `duplicate == false` and there's no pattern ([adapter.c L2206-2240](https://github.com/bluez/bluez/blob/5.87/src/adapter.c#L2225-L2237)). `DuplicateData: true` alone is enough, and `Transport: "le"` on a dual-mode adapter is enough too.
   - So the flag check is skipped, and the later "not discoverable" checks at L7389 and L7436 pass.
   - Non-connectable advertisements only affect `device_update_last_seen(…, !not_connectable)`.
3. **What is still dropped:** a lone `SCAN_RSP` for a device bluetoothd has never seen ("In case of being just a scan response don't attempt to create the device", [adapter.c L7373-7380](https://github.com/bluez/bluez/blob/5.87/src/adapter.c#L7373-L7380)). That's harmless, because the matching advertisement creates the device first.
4. **The trap to avoid:** If the daemon ever called `StartDiscovery` with *no* filter, or an empty one with `DuplicateData: false` on an LE-only adapter, bluetoothd would fall back to `FilterDiscoverable`. Most beacons and sensors, which advertise `ADV_NONCONN_IND` without a flags AD, would then vanish. A second, filterless client on the same adapter doesn't bring the trap back: with mixed clients bluetoothd clears the kernel filter to "report all devices" (L2280-2295), but `filtered_discovery` stays set as long as any filter is merged. **Bench check:** confirm with `btmon` plus the daemon's output while a non-connectable beacon is in range.

How Home Assistant's own local scanner gets past the same problem: it doesn't rely on bluetoothd's D-Bus signals when it can avoid them.

- `BluetoothManager.async_setup` opens the kernel management socket (`MGMTBluetoothCtl`). If that works it sets `has_advertising_side_channel = True` ([habluetooth manager.py L518-534](https://github.com/Bluetooth-Devices/habluetooth/blob/v7.2.1/src/habluetooth/manager.py#L518-L534)).
- Advertisements then come from `MGMT_EV_DEVICE_FOUND` (0x0012) and `MGMT_EV_ADV_MONITOR_DEVICE_FOUND` (0x002F) frames ([channels/bluez.py L42-43, L406-409](https://github.com/Bluetooth-Devices/habluetooth/blob/v7.2.1/src/habluetooth/channels/bluez.py#L406-L409)).
- The bleak scanner is created *without* a detection callback in that case ([scanner_bleak.py L426-431](https://github.com/Bluetooth-Devices/habluetooth/blob/v7.2.1/src/habluetooth/scanner_bleak.py#L426-L431)). bleak and D-Bus only switch the radio on.
- Starting the radio:
  - Active mode is bleak's `SetDiscoveryFilter({"Transport": "le", "DuplicateData": False})` plus `StartDiscovery` ([bleak v3.0.2 scanner.py L89-90](https://github.com/hbldh/bleak/blob/v3.0.2/bleak/backends/bluezdbus/scanner.py#L89-L90)).
  - Passive mode registers a BlueZ AdvertisementMonitor whose `or_patterns` match only the flags values `0x02, 0x04, 0x05, 0x06, 0x18, 0x1A` ([scanner_bleak.py L55-65](https://github.com/Bluetooth-Devices/habluetooth/blob/v7.2.1/src/habluetooth/scanner_bleak.py#L55-L65)).
- In passive mode a flagless advertisement wouldn't match that monitor in bluetoothd, but the kernel still reports *every* advertisement to management sockets while a software monitor is registered ([hci_event.c L6271-6283](https://github.com/raspberrypi/linux/blob/stable_20261103/net/bluetooth/hci_event.c#L6271-L6283), [mgmt.c L10596-10606](https://github.com/raspberrypi/linux/blob/stable_20261103/net/bluetooth/mgmt.c#L10596-L10606)). That's how HA sees them.
- The side channel needs CAP_NET_ADMIN. HA's check runs `MGMT_OP_GET_CONNECTIONS` and gives up with "Missing NET_ADMIN/NET_RAW capabilities" ([channels/bluez.py L700-749](https://github.com/Bluetooth-Devices/habluetooth/blob/v7.2.1/src/habluetooth/channels/bluez.py#L700-L749)). The kernel only delivers mgmt events to "trusted" sockets ([mgmt.c L344-347](https://github.com/raspberrypi/linux/blob/stable_20261103/net/bluetooth/mgmt.c#L344-L347)), and a control-channel socket is trusted only with `CAP_NET_ADMIN` ([hci_sock.c L1427-1444](https://github.com/raspberrypi/linux/blob/stable_20261103/net/bluetooth/hci_sock.c#L1438-L1444)).
- habluetooth 10.0.1 (not yet in Home Assistant) adds a scanner that drives discovery and connections entirely over mgmt and L2CAP. It's marked "EXPERIMENTAL … nothing in Home Assistant selects this scanner yet" ([scanner_mgmt.py, v10.0.1](https://github.com/Bluetooth-Devices/habluetooth/blob/v10.0.1/src/habluetooth/scanner_mgmt.py)).

What this means for our daemon:

- The planned D-Bus design gets flagless and non-connectable advertisements as long as it always sets a filter, which it does (`daemon/bluetooth.go`).
- It gets every advertisement on Broadcom and Intel controllers.
- It does not get every advertisement on Realtek and MediaTek unless it also registers an AdvertisementMonitor (needs `Experimental = true`).
- It never sees raw advertisement bytes. `Device1.AdvertisingData` exposes only "types considered safe to be handled by application" ([Device.rst L420-430](https://github.com/bluez/bluez/blob/5.87/doc/org.bluez.Device.rst)), so it has to rebuild the fields from `ManufacturerData`, `ServiceData`, `UUIDs`, `Name`, `TxPower` and `RSSI`.
- The mgmt-socket route (HA's approach) would give raw bytes and every report, at the price of `CAP_NET_ADMIN` on the daemon and parsing mgmt frames.

### D-Bus policy for a non-root user

nixpkgs installs BlueZ's upstream `share/dbus-1/system.d/bluetooth.conf` unchanged (`services.dbus.packages = [ package ]`, [bluetooth.nix L127](https://github.com/NixOS/nixpkgs/blob/c555305170f8bdcc9d420912c04cdf3d6d61d08c/nixos/modules/services/hardware/bluetooth.nix#L127)). The relevant part, read from `/nix/store/px744qb7…-bluez-5.87`:

```xml
<policy user="root">
  <allow own="org.bluez"/>
  <allow send_destination="org.bluez"/>
  <allow send_interface="org.bluez.AdvertisementMonitor1"/>
  …
</policy>
<policy context="default">
  <allow send_destination="org.bluez"/>
</policy>
```

So **any** local user can call every `org.bluez` method. No group is involved: no `bluetooth` group and no `lp` group. This is upstream behaviour; some distributions patch it, NixOS does not. bluetoothd, running as root, may call back into a client's `AdvertisementMonitor1` object, so a monitor registered by the non-root `dashboard-assistant` user works under the same policy. BlueZ has no polkit check on adapter methods.

### Other gotchas

- Discovery sessions belong to the D-Bus connection. bluetoothd ends a client's session when its connection closes, and merges all clients' filters (adapter.c L2206-2300). The daemon's one-connection-per-scan design in `daemon/bluetooth.go` fits this.
- bluetoothd keeps a `Device1` object per advertiser and removes it `TemporaryTimeout` (30 s, [main.conf L108](https://github.com/bluez/bluez/blob/5.87/src/main.conf#L108)) after it was last seen. Expect a steady stream of `InterfacesAdded` and `InterfacesRemoved` in a busy flat.
- RSSI with a filter set is emitted without the usual delta threshold (`device_set_rssi_with_delta(dev, rssi, 0)`, adapter.c L7448-7451).

## Q5. Home Assistant: registering a remote scanner

### API in Home Assistant 2026.12.3 (habluetooth 7.2.1), unchanged since 2025.8.0

The integration's floor is `"homeassistant": "2025.8.0"` (`hacs.json` in the pinned integration).

- **Register:** `homeassistant.components.bluetooth.async_register_scanner(hass, scanner, connection_slots=None, source_domain=None, source_model=None, source_config_entry_id=None, source_device_id=None) -> CALLBACK_TYPE` ([api.py L269-286](https://github.com/home-assistant/core/blob/2026.12.3/homeassistant/components/bluetooth/api.py#L269-L286)). It's the same in [2025.8.0 api.py L177-185](https://github.com/home-assistant/core/blob/2025.8.0/homeassistant/components/bluetooth/api.py#L177-L185). `connection_slots` registers the scanner with the slot manager ([habluetooth manager.py L2062-2098](https://github.com/Bluetooth-Devices/habluetooth/blob/v7.2.1/src/habluetooth/manager.py#L2062-L2098)).
- **Subclass:** `BaseHaRemoteScanner(source, adapter, connector=None, connectable=False, requested_mode=None, current_mode=None)` ([base_scanner.py L82-90, L798](https://github.com/Bluetooth-Devices/habluetooth/blob/v7.2.1/src/habluetooth/base_scanner.py#L82-L90)). It's re-exported from `homeassistant.components.bluetooth` together with `MONOTONIC_TIME` and `HaBluetoothConnector`. Call `scanner.async_setup()`, which starts the stale-device watchdog, and unload both returned callbacks.
- **Feed it parsed data:** `_async_on_advertisement(address, rssi, local_name, service_uuids, service_data, manufacturer_data, tx_power, details, advertisement_monotonic_time)` ([base_scanner.py L585-597](https://github.com/Bluetooth-Devices/habluetooth/blob/v7.2.1/src/habluetooth/base_scanner.py#L585-L597)). The signature is identical in habluetooth 4.0.2, which HA 2025.8.0 pins. The leading underscore is a convention only: Home Assistant's own Ruuvi Gateway integration calls it.
- **Feed it raw bytes:** `_async_on_raw_advertisement(address, rssi, raw, details, advertisement_monotonic_time)` (L539). This is what ESPHome uses for raw advertisements. We could only use it if the daemon read raw bytes over mgmt (Q4).
- **Timestamps:** `advertisement_monotonic_time` is Home Assistant's monotonic clock. A remote scanner has to translate "seen N seconds ago". Ruuvi does `monotonic_now - data_age_seconds`, so the device should send the advertisement's age, not a wall-clock time.
- **Manifest:** ESPHome, Shelly and Ruuvi Gateway declare `"dependencies": ["bluetooth"]` (for example the [ruuvi_gateway manifest](https://github.com/home-assistant/core/blob/2026.12.3/homeassistant/components/ruuvi_gateway/manifest.json)). Our integration's manifest has none, so it would need `bluetooth` there, or in `after_dependencies` with a guarded import.

### How the existing proxies do it

- **Ruuvi Gateway** (advertisements only): `RuuviGatewayScanner(BaseHaRemoteScanner)` with `connector=None, connectable=False`. On each poll it calls `_async_on_advertisement(...)`, and registers with `async_register_scanner` ([ruuvi_gateway/bluetooth.py L24-63, L71-95](https://github.com/home-assistant/core/blob/2026.12.3/homeassistant/components/ruuvi_gateway/bluetooth.py#L24-L63)). This is the closest model for the first phase.
- **Shelly** (advertisements only): `aioshelly.ble.create_scanner(...)`, then `async_register_scanner(hass, scanner, source_domain=…, …)` ([shelly/bluetooth/__init__.py L46-66](https://github.com/home-assistant/core/blob/2026.12.3/homeassistant/components/shelly/bluetooth/__init__.py#L46-L66)).
- **ESPHome** (advertisements and connections): `bleak_esphome.connect_scanner` builds an `HaBluetoothConnector(client=partial(ESPHomeClient, …), source, can_connect)` and an `ESPHomeScanner(source, name, connector, connectable)`. `connectable` follows the proxy's `ACTIVE_CONNECTIONS` feature flag ([bleak-esphome connect.py L60-105](https://github.com/Bluetooth-Devices/bleak-esphome/blob/v4.0.0/src/bleak_esphome/connect.py#L60-L105)). Home Assistant registers it with the free-slot count ([esphome/bluetooth.py L41-75](https://github.com/home-assistant/core/blob/2026.12.3/homeassistant/components/esphome/bluetooth.py#L41-L75)).

### Active connections need a bleak backend

Yes. `HaBluetoothConnector` is `client: type[BaseBleakClient], source, can_connect` ([models.py L65-70](https://github.com/Bluetooth-Devices/habluetooth/blob/v7.2.1/src/habluetooth/models.py#L65-L70)). When an integration connects to a device through `HaBleakClientWrapper`, habluetooth picks the best scanner and instantiates `scanner.connector.client` ([wrappers.py L296, L590-600](https://github.com/Bluetooth-Devices/habluetooth/blob/v7.2.1/src/habluetooth/wrappers.py#L590-L600)).

So the integration would need its own `BaseBleakClient` covering `connect`, `disconnect`, `pair`, `_get_services`, read and write characteristic and descriptor, `start_notify`, `stop_notify`, MTU and slot accounting. ESPHome's version is about 1,000 lines ([backend/client.py](https://github.com/Bluetooth-Devices/bleak-esphome/blob/v4.0.0/src/bleak_esphome/backend/client.py)). On top of that come:

- request/response calls that Home Assistant makes through the Device API, plus notifications the device pushes over the state stream. A one-way stream of advertisements isn't enough.
- the daemon side over BlueZ D-Bus: `Device1.Connect`, waiting for `ServicesResolved`, walking `GattService1`/`GattCharacteristic1`/`GattDescriptor1`, then `ReadValue`, `WriteValue` and `StartNotify` or `AcquireNotify`.

My estimate: several weeks for a robust version. It's a separate project from advertisement forwarding. Phase 1 should register with `connectable=False` and no connector, which is exactly what Shelly and Ruuvi do.

## Q6. Testing without hardware

- **Kernel:** `CONFIG_BT_HCIVHCI=m` in the default NixOS kernel (`linuxPackages`, 6.18.66), the x86 image kernel (7.3.7) and both Pi kernels. Load it with `boot.kernelModules = [ "hci_vhci" ];` in the test node.
- **`btvirt` isn't in nixpkgs' `bluez`.** BlueZ builds `emulator/btvirt` only `if TESTING`, as `noinst_PROGRAMS` ([Makefile.tools L83-103](https://github.com/bluez/bluez/blob/5.87/Makefile.tools#L83-L103); `--enable-testing` is off by default, [configure.ac L398-401](https://github.com/bluez/bluez/blob/5.87/configure.ac#L398-L401)). nixpkgs doesn't pass `--enable-testing`, and its `postInstall` copies only executables from `tools/` ([package.nix L97-122, L158-161](https://github.com/NixOS/nixpkgs/blob/c555305170f8bdcc9d420912c04cdf3d6d61d08c/pkgs/by-name/bl/bluez/package.nix#L158-L161)). The built package's `bin/` has `btmgmt`, `btmon`, `btattach` and others, but no `btvirt`. No NixOS test in nixpkgs uses vhci or btvirt. A test needs an override:

  ```nix
  bluez-btvirt = pkgs.bluez.overrideAttrs (old: {
    configureFlags = old.configureFlags ++ [ "--enable-testing" ];
    postInstall = old.postInstall + ''
      install -Dm755 emulator/btvirt $out/bin/btvirt
    '';
  });
  ```

  I have not built or run this; it's untested.
- **One advertising and one scanning controller:** `btvirt -l2` creates two virtual controllers (`hci0`, `hci1`) in one process ([emulator/main.c L42-70](https://github.com/bluez/bluez/blob/5.87/emulator/main.c#L42-L70)). The emulated controllers deliver advertising reports to every other controller in the same process that is scanning ([btdev.c L3953-3972, L5530-5565](https://github.com/bluez/bluez/blob/5.87/emulator/btdev.c#L5530-L5565)). The scanner VM's bluetoothd then sees both adapters. Advertise on one with `btmgmt --index 1 add-adv -d <AD hex> 1` (or a `LEAdvertisement1` object) and run the daemon against the other.
- **Caveats from the emulator source:**
  - Use the default controller type (BR/EDR+LE 6.0, `BTDEV_TYPE_BREDRLE60`, [main.c L97](https://github.com/bluez/bluez/blob/5.87/emulator/main.c#L97)), not `-L`. With extended advertising the emulator re-broadcasts on a timer (`ext_adv_broadcast` re-armed with `timeout_add(ext_adv->interval, …)`, btdev.c L5670-5680). The legacy path sends one report when advertising is switched on (L3953-3972), which is useless for a scanner that starts later.
  - vhci controllers don't set `HCI_QUIRK_STRICT_DUPLICATE_FILTER`, so the test exercises the duplicate-filter-on path from Q4, not the Pi's path.
  - The emulator is not a radio: no coexistence, no RSSI realism, no address problem (Q1).
- **What only the bench can confirm** (the labgrid bench has a Pi 5 only):
  - that the controller is configured with a valid address (`btmgmt info`)
  - which BCM4345 revision and firmware file loads (`journalctl -k | grep -i bcm`)
  - advertisements per second for a known beacon with Wi-Fi idle, Wi-Fi busy and Ethernet
  - that non-connectable, flagless beacons arrive (`btmon` next to the daemon log)
  - behaviour across an adapter power cycle
  - Pi 4 and x86 behaviour, for which there is no hardware here at all

## What is uncertain

- The Pi 5's Bluetooth revision (BCM4345C0 or C5). Both firmware files are present, so it shouldn't matter, but it hasn't been seen.
- Whether the firmware's `local-bd-address` survives the U-Boot EFI handoff (Q1). If not, the controller stays unconfigured until a helper writes an address.
- The CYW43455's real LE connection limit and how much Wi-Fi traffic costs scanning. I found no primary source for either.
- The Infineon coexistence description comes from search summaries of the vendor page, not the datasheet.
- Which Intel product needs which `ibt-*` file. The image has all of linux-firmware, so it shouldn't matter, but I couldn't tie product names to files from a primary source.
- Whether `btusb` autosuspend causes dongle drop-outs. This is a hypothesis only.
- The `btvirt` override and the two-controller VM test are designed from the source, not tried.
