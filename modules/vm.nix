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
{ lib, ... }:
{
  virtualisation.vmVariant = {
    virtualisation.memorySize = 3072;
    virtualisation.cores = 2;
    virtualisation.diskSize = 4096;

    # A 7" 1024x600 panel, the size of the website's screenshots. Sway takes
    # the preferred mode the virtual GPU advertises.
    virtualisation.qemu.options = [
      "-vga none"
      "-device virtio-vga,xres=1024,yres=600"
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
  };
}
