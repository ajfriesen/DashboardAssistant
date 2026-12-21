# The Bluetooth proxy app (docs/adr/0025): BlueZ on the device, so the daemon
# can scan for Bluetooth Low Energy advertisements and hand them to Home
# Assistant (daemon/bluetooth.go).
#
# The adapter stays off until Home Assistant turns the proxy on: BlueZ is told
# not to power it at boot, and the daemon powers it with the switch. Nothing
# pairs with the device, so BlueZ has nothing to keep. Its storage, where it
# also caches the name of each device it hears, lives in RAM rather than on
# flash (ADR 0004).
{ config, lib, ... }:
let
  cfg = config.dashboardAssistant.bluetoothProxy;
in
{
  options.dashboardAssistant.bluetoothProxy.enable = lib.mkOption {
    type = lib.types.bool;
    default = true;
    description = ''
      Ship the Bluetooth proxy app: BlueZ, and a switch in Home Assistant that
      makes the device one more of Home Assistant's Bluetooth adapters. Off on
      every device until Home Assistant turns it on.
    '';
  };

  config = lib.mkIf cfg.enable {
    hardware.bluetooth = {
      enable = true;
      powerOnBoot = false;
    };

    systemd.services.bluetooth.serviceConfig.TemporaryFileSystem = "/var/lib/bluetooth:mode=0700";

    # BlueZ is here for the proxy only. With it running, WirePlumber would
    # offer the device as a Bluetooth speaker and headset to anyone nearby.
    services.pipewire.wireplumber.extraConfig."10-no-bluetooth-audio" = {
      "wireplumber.profiles".main."monitor.bluez" = "disabled";
    };

    # Tell the daemon the proxy exists, so it offers the switch.
    systemd.services.dashboard-assistant-daemon.environment.DASHBOARD_ASSISTANT_BLUETOOTH = "1";
  };
}
