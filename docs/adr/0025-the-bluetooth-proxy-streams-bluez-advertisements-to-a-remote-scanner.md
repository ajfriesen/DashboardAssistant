---
status: proposed
---

# The Bluetooth proxy streams BlueZ advertisements to a remote scanner

The Bluetooth proxy is an app: a device that is powered all day and sits in a room of its own can extend Home Assistant's Bluetooth to that room. Home Assistant turns it on per device, and then every Bluetooth integration sees the sensors, plant monitors and beacons near the device, as it sees those near an ESPHome or Shelly proxy.

**1. BlueZ on the device, read by the daemon.** `modules/core/bluetooth.nix` turns BlueZ on, and `daemon/bluetooth.go` drives it over D-Bus, as the daemon already drives systemd and logind. The daemon starts a discovery session of its own (`SetDiscoveryFilter {Transport: le, DuplicateData: true}`, then `StartDiscovery`) on a connection of its own. It follows each `Device1` under the adapter through `InterfacesAdded` and `PropertiesChanged`. This is how Home Assistant's own local adapters scan on Linux (bleak on BlueZ), so a device's adapter behaves like one plugged into Home Assistant. BlueZ's D-Bus policy lets any local user call `org.bluez`, so the daemon needs no grant. The kiosk's browser keeps Web Bluetooth blocked (`DefaultWebBluetoothGuardSetting`).

**2. Over the device API, to a remote scanner.** `GET /api/ha/bluetooth/advertisements` is a server-sent event stream, the same shape as the state stream. Its first event, `adapter`, names the adapter's address. After that, one event per advertisement carries address, RSSI, name, service UUIDs, manufacturer data, service data and TX power, with bytes in hex. The integration registers a `BaseHaRemoteScanner` with Home Assistant's Bluetooth integration (`async_register_scanner`), whose source is the adapter's address, and hands each advertisement to it. Shelly and ESPHome hand theirs over the same way, so Home Assistant lists the device with its Bluetooth adapters, under the device.

**3. Off by default, and the radio with it.** BlueZ does not power the adapter at boot (`powerOnBoot = false`). The daemon powers it when Home Assistant turns the proxy on and powers it down when it is turned off, and turning it off ends every stream. The choice is kept in `/var/lib/dashboard-assistant/bluetooth`, and the daemon applies it at start. Advertisements say which devices are in the house, so the switch and the stream are TLS only.

**4. Nothing else of BlueZ.** Nothing pairs with the device, so BlueZ's storage, where it also caches the name of every device it hears, is a tmpfs (`TemporaryFileSystem=`): no flash writes for it ([0004](0004-compressed-btrfs-root-and-keeping-writes-off-flash.md)). With BlueZ running, WirePlumber would offer the device to anyone nearby as a Bluetooth speaker and headset. Its BlueZ monitor is off.

## The wire

The snapshot gains a `bluetooth` section, omitted on builds without the app, and `info` gains `has_bluetooth_proxy`:

```json
"bluetooth": { "on": true, "adapter": "D8:3A:DD:12:34:56", "scanning": true }
```

`adapter` is empty when the device has no adapter that can scan for LE. `scanning` says Home Assistant is reading the stream. `POST /api/ha/bluetooth` takes `{"on"}` and answers with the snapshot.

```
event: adapter
data: {"address":"D8:3A:DD:12:34:56"}

data: {"address":"A4:C1:38:12:34:56","rssi":-61,"name":"ATC_123456","service_uuids":[],"manufacturer_data":{},"service_data":{"0000181a-0000-1000-8000-00805f9b34fb":"0102…"},"tx_power":null}
```

Manufacturer data is keyed by the company id in decimal, as Home Assistant keys it. The stream answers 409 while the proxy is off and 503 without an adapter.

## Considered Options

- **The ESPHome native API.** A device would pretend to be an ESPHome Bluetooth proxy, and Home Assistant's ESPHome integration would adopt it. That gets active connections for free. But it means a second, unauthenticated or Noise-keyed API on the device next to the one Home Assistant already pairs with ([0002](0002-home-assistant-talks-to-devices-over-https-not-mqtt.md)), a second device in Home Assistant for one unit, and following a protocol that ESPHome owns and changes with its firmware.
- **Raw HCI through the kernel's management socket.** It sees every advertisement, without what BlueZ does to them. But it needs `CAP_NET_ADMIN` and `CAP_NET_RAW` for the daemon and takes the adapter away from BlueZ. Not needed until BlueZ's discovery is shown to miss what Home Assistant needs.
- **Passive scanning** (BlueZ's `AdvertisementMonitor`, experimental in bluetoothd). Better for battery-powered sensors that answer scan requests. Active discovery is what BlueZ offers without experimental features, and what Home Assistant's local adapters use by default.

## Consequences

- **Passive only.** The scanner cannot connect to a device, so integrations that need a connection (a lock, a light, some thermometers' history) do not work through the proxy yet. Active connections would need a bleak backend on the integration's side and GATT over the device API: a later step.
- **The discovery filter is load-bearing.** bluetoothd drops advertisements without a discoverable flag, which most sensors and beacons send, unless the discovery is filtered, and `{Transport: le, DuplicateData: true}` makes it filtered. A bare `StartDiscovery` would lose them.
- **Realtek and MediaTek adapters report each device only about once per scan window** (10.24 s). `DuplicateData` makes BlueZ pass on every report it gets, but the kernel turns off the controller's own duplicate filter during discovery only for Broadcom (the Pis) and Intel controllers, or while an AdvertisementMonitor is registered. Registering one needs bluetoothd's experimental features. Not done yet: many recommended USB dongles are Realtek, so this is the first thing to add.
- **The hardware.** No board needs more than BlueZ, except one kernel parameter on the Pi 5: the Pi 4's and Pi 5's onboard CYW43455 comes up through the kernel's serdev and `hci_uart` with firmware already in the image. The Pi 5's Bluetooth UART is an 8250 port, and its kernel registers no 8250 ports without `8250.nr_uarts=1`, which Raspberry Pi OS gets from the firmware and this image sets in `rpi5.nix`. On x86, adapters from Intel, Realtek and MediaTek are covered by the kernel and `enableRedistributableFirmware`. The CYW43455 shares its radio and antenna with Wi-Fi, so a Pi on Wi-Fi may hear less while Wi-Fi is busy. The bench Pi 5 hears about 1,350 advertisements from some 30 devices in 20 s over Ethernet (`labgrid/test_bluetooth.py`); no Pi 4 or x86 board has run it yet. [docs/research/bluetooth-proxy-hardware.md](../research/bluetooth-proxy-hardware.md) has the sources, and what to check on the bench.
- `tests/bluetooth-proxy.nix` runs the journey on BlueZ's emulator (`btvirt`): two LE controllers that hear each other, the device scanning with one, the other advertising as a sensor nearby.
