# The x86 dev system as a QEMU VM in a window, for iterating on what the
# screen shows without building a disk image or flashing a board: `just vm`.
#
# NixOS' own build-vm (virtualisation.vmVariant): the VM mounts the host's
# /nix/store, so a change rebuilds only the system closure, in seconds, and
# no disko image. Only `config.system.build.vm` reads this, so the images and
# the system an update switches to are untouched.
#
# The root filesystem is a qcow2 that `just vm` keeps in .vm-disk.qcow2, so
# the device's state (region, seed, pairing) survives a rebuild. Delete the
# file to boot as a fresh device.
{ lib, pkgs, ... }:
let
  vmOutput = "/var/lib/dashboard-assistant-vm/output.conf";
  vmResolution = pkgs.writeShellApplication {
    name = "da-vm-resolution";
    runtimeInputs = [
      pkgs.sway
      pkgs.util-linux
      pkgs.coreutils
      pkgs.procps
    ];
    text = ''
      size=''${1:?usage: da-vm-resolution WxH [SCALE]}
      scale=''${2:-1}
      case "$size" in
        800x480 | 480x800 | 1024x600 | 600x1024 | 1280x720 | 720x1280 | 1920x1200 | 1200x1920) ;;
        *) echo "sizes: 800x480 1024x600 1280x720 1920x1200, or the same the other way round" >&2; exit 2 ;;
      esac
      line="output Virtual-1 mode --custom ''${size}@60Hz scale ''${scale}"
      echo "$line" > ${vmOutput}
      # The running Sway's: an ended session leaves its socket behind.
      pid=$(pgrep -u kiosk -x sway | head -n 1 || true)
      sock=''${pid:+/run/user/1000/sway-ipc.1000.$pid.sock}
      if [ -n "$sock" ]; then
        runuser -u kiosk -- env SWAYSOCK="$sock" swaymsg -- "$line" >/dev/null
        # The bar picks its labelled or compact layout by width when it starts.
        echo restart > /var/lib/dashboard-assistant/bar.fifo
      fi
      echo "$size at scale $scale"
    '';
  };
in
{
  virtualisation.vmVariant = {
    imports = [ ./vm-intercom.nix ];

    virtualisation.memorySize = 3072;
    virtualisation.cores = 2;
    virtualisation.diskSize = 4096;

    # A 7" 1024x600 panel, the size of the website's screenshots. Sway takes
    # the preferred mode the virtual GPU advertises.
    virtualisation.qemu.options = [
      "-vga none"
      "-device virtio-vga,xres=1024,yres=600"
      # A sound card on the host's PipeWire, to hear a call.
      "-audiodev pipewire,id=snd0"
      "-device intel-hda"
      "-device hda-duplex,audiodev=snd0"
    ];

    # One network card, and which one is up to the recipe:
    #
    #   * `just vm`: QEMU's user-mode network, which needs nothing on the host.
    #     Port 2222 is forwarded to SSH, the port `just qemu-ssh` connects to, so
    #     it and the recipes that need it (inject-token, cdp-eval) work against
    #     this VM as they do against qemu-run. Home Assistant cannot reach the VM.
    #   * `just vm-lan`: a host bridge, set in $QEMU_NETWORK. The VM takes an
    #     address on the LAN from its DHCP, and Home Assistant discovers it and
    #     pairs with it as with a real device.
    #
    # Never both: a device with a second card would announce its 10.0.2.15 over
    # mDNS too, and Home Assistant might take that address. The run script's
    # bash expands this line, so the choice is made at run time, not built in.
    virtualisation.qemu.networkingOptions = lib.mkForce [
      "\${QEMU_NETWORK:--nic user,model=virtio-net-pci,hostfwd=tcp::2222-:22}"
    ];

    # An identity of its own. modules/dev.nix pins the bench board's machine
    # ID, and a VM paired to the Home Assistant the bench uses would otherwise
    # be the same device as the bench board. The last systemd.machine_id= on
    # the command line wins.
    boot.kernelParams = [ "systemd.machine_id=5e1f7a0c2b9d4e83a6c4d0f1b2e3a4c5" ];

    # The screen size, switched with `just vm-res WxH [SCALE]` while the VM
    # runs. Kept on the VM's disk and included by the session's Sway config,
    # so it holds across session restarts and reboots. A custom mode, as the
    # virtual GPU offers only what fits the QEMU window.
    dashboardAssistant.kiosk.extraSwayConfig = "include ${vmOutput}";
    systemd.tmpfiles.rules = [
      "d /var/lib/dashboard-assistant-vm 0755 root root -"
      "f ${vmOutput} 0644 root root - output Virtual-1 mode --custom 1024x600@60Hz scale 1"
    ];
    environment.systemPackages = [ vmResolution ];
  };
}
