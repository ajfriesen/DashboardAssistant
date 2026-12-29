# Universal OS settings shared across every hardware target.
{ modulesPath, lib, ... }:
{
  imports = [
    "${modulesPath}/profiles/minimal.nix"
    ./kiosk.nix
    ./daemon.nix
    ./ha-api.nix
    ./update.nix
    ./configimport.nix
    ./seed.nix
    ./sendspin.nix
    ./bluetooth.nix
    ../../licensed/voice.nix
    ../../licensed/intercom.nix
    ../../licensed/license.nix
    ./audio.nix
    ./vnc.nix
    ./debug.nix
    ./cleanup.nix
    ./memory.nix
    ./flash-wear.nix
    ./binary-cache.nix
    ./btrfs-maintenance.nix

    # Impermanence (deferred / scaffold only). Every target today boots a
    # persistent root, so we do NOT declare `fileSystems."/"` as tmpfs here.
    # For a future ephemeral-root target, enable the input below and persist:
    #   inputs.impermanence.nixosModules.impermanence
    #   environment.persistence."/persist".directories = [
    #     "/etc/NetworkManager/system-connections"
    #     "/var/log"
    #     "/var/lib/dashboard-assistant"
    #   ];
  ];

  # documentation.* now lives in ./cleanup.nix.

  # One image serves every device, so the hostname is derived at runtime from the
  # primary NIC's MAC (dashboard-assistant-<last-6-hex>). Empty here so NixOS'
  # activation doesn't pin a static name; the service below sets it before the
  # network comes up.
  networking.hostName = "";
  systemd.services.set-hostname-from-mac = {
    description = "Derive hostname from the primary NIC MAC (dashboard-assistant-<mac>)";
    wantedBy = [ "network-pre.target" ];
    before = [ "network-pre.target" ];
    unitConfig.DefaultDependencies = false;
    serviceConfig = {
      Type = "oneshot";
      RemainAfterExit = true;
    };
    # Pure bash builtins + a /proc write, so no package deps. Picks the first
    # physical interface (a `device` symlink filters out lo/veth/etc.).
    script = ''
      mac=""
      for i in /sys/class/net/*; do
        [ -e "$i/device" ] || continue
        read -r a < "$i/address" || continue
        [ -n "$a" ] && { mac="$a"; break; }
      done
      hex="''${mac//:/}"
      suffix="''${hex: -6}"
      name="dashboard-assistant"
      [ -n "$suffix" ] && name="dashboard-assistant-$suffix"
      echo "$name" > /proc/sys/kernel/hostname
    '';
  };
  networking.networkmanager.enable = true;
  # Don't let NM set the transient hostname from DHCP / reverse-DNS — that would
  # override the MAC-derived name from set-hostname-from-mac above (e.g. a stale
  # router lease resurrecting the old "ha-dashboard").
  networking.networkmanager.settings.main.hostname-mode = "none";
  # Do NOT force networking.wireless.enable off here. It reads like the right
  # thing (NetworkManager owns Wi-Fi, so why run a second supplicant?) but the
  # NetworkManager module sets `wireless.enable = true` on purpose, with
  # dbusControlled = true and autoDetectInterfaces = false, precisely so it can
  # drive wpa_supplicant over D-Bus. Forcing it off removed the wpa_supplicant
  # D-Bus service, so NM logged "Couldn't initialize supplicant interface: Failed
  # to D-Bus activate wpa_supplicant service" and every Wi-Fi device sat in state
  # `unavailable` forever. The profiles/minimal.nix this used to cite does not
  # touch networking.wireless at all.

  # null, not "UTC": NixOS then leaves /etc/localtime to systemd-timedated
  # instead of pinning it, so the daemon can set the timezone Home Assistant
  # sends (daemon/region.go). The daemon puts it back on UTC when nothing was
  # sent, e.g. after a factory reset.
  time.timeZone = null;

  # Shared group for the state dir under /var/lib/dashboard-assistant: the daemon
  # (dashboard-assistant) writes runtime.env, the kiosk reads it. See daemon.nix / kiosk.nix.
  users.groups.dashboard-assistant = { };

  # Rebrand migration: an older build kept state under /var/lib/dashboard. Move
  # it to the new path once (preserving the token / provisioned marker / config)
  # and re-own it, since the daemon user+group were renamed too. cp -an never
  # clobbers anything tmpfiles already created at the new path. Runs after the
  # `users` activation so the new owner exists.
  system.activationScripts.migrateDashboardAssistantState = {
    deps = [ "users" ];
    text = ''
      if [ -d /var/lib/dashboard ]; then
        mkdir -p /var/lib/dashboard-assistant
        cp -an /var/lib/dashboard/. /var/lib/dashboard-assistant/ 2>/dev/null || true
        rm -rf /var/lib/dashboard
        chown -R dashboard-assistant:dashboard-assistant /var/lib/dashboard-assistant
      fi
    '';
  };

  # Dedicated unprivileged kiosk user. Auto-login onto the VT is handled by
  # services.cage (see kiosk.nix).
  users.users.kiosk = {
    isNormalUser = true;
    description = "Dashboard kiosk";
    extraGroups = [
      "video"
      "input"
      "dashboard-assistant"
    ];
  };

  system.stateVersion = "26.05";
}
