# Go management daemon: Nix package + systemd service.
#
# The daemon owns first-boot provisioning, so unlike a stateless stub it needs a
# stable identity in the `networkmanager` group, write access to the shared state
# dir, and a scoped grant to restart the kiosk. See kiosk.nix for the launcher
# that polls /api/state, and default.nix for the shared `dashboard` group.
{ config, lib, pkgs, ... }:
let
  # Root helper that rolls the system profile back to a given generation and
  # reboots into it. Driven by the daemon over systemd (StartUnit) via the scoped
  # polkit rule below; `switch-to-configuration boot` only rewrites the bootloader
  # default (a file on the ESP, since canTouchEfiVariables = false), it does not
  # touch the running system, so it's safe to run and reboot.
  rollbackScript = pkgs.writeShellScript "dashboard-assistant-rollback" ''
    set -eu
    gen=''${1:-}
    case "$gen" in "" | *[!0-9]*) echo "invalid generation: $gen" >&2; exit 1 ;; esac
    link=/nix/var/nix/profiles/system-$gen-link
    if [ ! -e "$link" ]; then echo "no such generation: $gen" >&2; exit 1; fi
    echo "rolling back to generation $gen and rebooting"
    ${config.nix.package}/bin/nix-env -p /nix/var/nix/profiles/system --switch-generation "$gen"
    /nix/var/nix/profiles/system/bin/switch-to-configuration boot
    ${pkgs.systemd}/bin/systemctl reboot
  '';

  # The DMI serial (/sys/class/dmi/id/*_serial) is root-only (0400), so the
  # daemon (dashboard-assistant) can't read it. This runs as root via ExecStartPre=+ and
  # stashes a real serial in the state dir for the daemon to expose; junk BIOS
  # placeholders are skipped so the daemon falls back to the machine-id.
  dmiDump = pkgs.writeShellScript "ha-dmi-dump" ''
    serial=""
    for f in product_serial board_serial chassis_serial; do
      v=$(${pkgs.coreutils}/bin/tr -d '\0' < /sys/class/dmi/id/"$f" 2>/dev/null | ${pkgs.coreutils}/bin/tr -d '\n')
      case "$v" in
        "" | "Default string" | "To be filled by O.E.M." | "None" | "Not Specified" | "System Serial Number" | "0") continue ;;
      esac
      serial="$v"; break
    done
    ${pkgs.coreutils}/bin/printf 'SERIAL=%s\n' "$serial" > /var/lib/dashboard-assistant/dmi.env
    ${pkgs.coreutils}/bin/chown dashboard-assistant:dashboard-assistant /var/lib/dashboard-assistant/dmi.env
    ${pkgs.coreutils}/bin/chmod 0640 /var/lib/dashboard-assistant/dmi.env
  '';

  # The battery's charge thresholds (daemon/charge.go) are root-owned sysfs
  # attributes. Hand them to the daemon's group, as root before it starts. A
  # udev rule on the battery's add event can miss them: the laptop drivers
  # attach these attributes through a battery hook, after the battery is
  # registered.
  chargePerms = pkgs.writeShellScript "charge-threshold-perms" ''
    for f in /sys/class/power_supply/*/charge_control_start_threshold \
             /sys/class/power_supply/*/charge_control_end_threshold \
             /sys/class/power_supply/*/charge_types; do
      [ -e "$f" ] || continue
      ${pkgs.coreutils}/bin/chgrp dashboard-assistant "$f" && ${pkgs.coreutils}/bin/chmod g+w "$f"
    done
    exit 0
  '';

  dashboard-assistant-api = pkgs.buildGoModule {
    pname = "dashboard-assistant-api";
    version = "0.1.0";
    # The daemon and the licensed code it imports (licensed/go.mod, through a
    # replace in daemon/go.mod), but not licensed/'s other packages.
    src = lib.fileset.toSource {
      root = ../..;
      fileset = lib.fileset.unions [
        ../../daemon
        ../../licensed/go.mod
        ../../licensed/voice
        ../../licensed/license
        ../../licensed/immich
        ../../licensed/intercom
      ];
    };
    modRoot = "daemon";

    # godbus + yaml.v3 + go-qrcode + golang.org/x/*. Recompute after changing go.mod/go.sum
    # by setting this to a bogus hash (e.g. sha256-AAAA…) and reading the
    # expected hash from the build failure.
    vendorHash = "sha256-B9cuhTnnk/aqOfzLbfkIvscQYTnI6ejx2HSnmNWSMSI=";

    # go mod vendor copies the licensed module in as well. Keep it out of the
    # vendored dependencies, so vendorHash changes with go.mod and not with
    # every change to licensed/, and put the current copy back for the build.
    overrideModAttrs = _: {
      preBuild = "";
      postBuild = "rm -rf vendor/dashboard-assistant-licensed";
    };
    preBuild = ''
      chmod u+w vendor
      cp -r ../licensed vendor/dashboard-assistant-licensed
    '';

    # The tests check zone names against the system zoneinfo (zoneinfoDir in
    # daemon/config.go), which the build sandbox has none of.
    preCheck = ''
      export ZONEINFO=${pkgs.tzdata}/share/zoneinfo
    '';

    meta.mainProgram = "dashboard-assistant-api";
  };
in
{
  # Stable system identity: DynamicUser can't hold a predictable slot in the
  # networkmanager group, which NM's polkit policy keys off of.
  users.users.dashboard-assistant = {
    isSystemUser = true;
    group = "dashboard-assistant";
    extraGroups = [ "networkmanager" ];
  };

  systemd.services.dashboard-assistant-daemon = {
    description = "Dashboard Assistant management daemon";
    wantedBy = [ "multi-user.target" ];
    after = [
      "network.target"
      "dbus.service"
    ];
    wants = [ "network.target" ];

    serviceConfig = {
      # Runs as root (the `+` prefix) before the daemon to capture the root-only
      # DMI serial for the hardware-serial sensor.
      # Also as root: give the daemon the battery's charge thresholds.
      ExecStartPre = [
        "+${dmiDump}"
        "+${chargePerms}"
      ];
      ExecStart = "${dashboard-assistant-api}/bin/dashboard-assistant-api";
      Restart = "on-failure";
      RestartSec = 2;

      User = "dashboard-assistant";
      Group = "dashboard-assistant";

      # Locked down, but the daemon must talk to the system bus (NetworkManager,
      # systemd) and write the shared runtime config the kiosk reads.
      ProtectSystem = "strict";
      ProtectHome = true;
      NoNewPrivileges = true;
      ReadWritePaths = [ "/var/lib/dashboard-assistant" ];

      # /run/dashboard-assistant: tmpfs scratch for handoff buffers that are read
      # once and have no value across a reboot — today just the screenshot frame
      # the in-session grim agent drops for the daemon to pick up. Deliberately
      # not in the state dir: the capture rate is set by a Home Assistant
      # automation, not by us, so on flash it is unbounded wear (one grab per 30s
      # is ~860 MB/day) for a file nothing persists. Path must match
      # daemon/config.go's runtimeDir and the agent in kiosk.nix.
      #
      # 0775 because the writer is the grim agent running as `kiosk`, which is in
      # the dashboard-assistant group (default.nix). ProtectSystem = "strict"
      # needs no exception — RuntimeDirectory is made writable automatically.
      # Preserve so a daemon restart cannot delete the directory out from under a
      # capture already in flight.
      RuntimeDirectory = "dashboard-assistant";
      RuntimeDirectoryMode = "0775";
      RuntimeDirectoryPreserve = "yes";
    };

    environment.DASHBOARD_ASSISTANT_ADDR = ":8080";
    # The one path both sides of the Nix/Go boundary must agree on: the boot
    # importer (configimport.nix) records the applied seed file's hash there,
    # and the daemon deletes it on factory reset so a reset device re-imports
    # the card it is sitting on. Passed explicitly so a rename in
    # configimport.nix cannot silently leave the daemon deleting a stale path.
    environment.DASHBOARD_ASSISTANT_SEED_HASH_FILE = config.dashboard.configImport.seedHashFile;
  };

  # Roll back to generation %i and reboot. Instantiated per generation by the
  # daemon (dashboard-assistant-rollback@<n>.service); the script validates <n>.
  systemd.services."dashboard-assistant-rollback@" = {
    description = "Roll back to NixOS generation %i and reboot";
    serviceConfig = {
      Type = "oneshot";
      ExecStart = "${rollbackScript} %i";
    };
  };

  # Let the daemon manage *only* the greetd session unit (the Sway kiosk) and the
  # dashboard-assistant-rollback@ recovery units — nothing else on the system. Restarting greetd
  # relaunches the kiosk; starting dashboard-assistant-rollback@<n> rolls back and reboots. The
  # reboot / power-off actions back the HA power buttons (see daemon/power.go), and
  # set-timezone the timezone Home Assistant sends (daemon/region.go).
  security.polkit.extraConfig = ''
    polkit.addRule(function(action, subject) {
      if (subject.user == "dashboard-assistant") {
        if (action.id == "org.freedesktop.systemd1.manage-units") {
          var unit = action.lookup("unit");
          if (unit == "greetd.service") return polkit.Result.YES;
          if (unit && unit.indexOf("dashboard-assistant-rollback@") == 0) return polkit.Result.YES;
        }
        // reboot / power-off, plus logind's -multiple-sessions and
        // -ignore-inhibit variants: a kiosk has several concurrent sessions
        // (greeter + kiosk) and idle inhibitors, so logind checks those action
        // ids instead of the plain one — grant the whole family by prefix.
        if (action.id.indexOf("org.freedesktop.login1.reboot") == 0 ||
            action.id.indexOf("org.freedesktop.login1.power-off") == 0) {
          return polkit.Result.YES;
        }
        // The timezone Home Assistant sends (daemon/region.go).
        if (action.id == "org.freedesktop.timedate1.set-timezone") return polkit.Result.YES;
      }
    });
  '';
}
