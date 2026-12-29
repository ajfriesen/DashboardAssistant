# VM test for the Bluetooth proxy (modules/core/bluetooth.nix,
# daemon/bluetooth.go): turned on from Home Assistant, the daemon powers the
# adapter, scans, and streams what it hears over the device API.
#
# A VM has no radio, so BlueZ's own emulator stands in: btvirt makes two LE
# controllers through /dev/vhci that hear each other's advertising, as BlueZ's
# own tests use them. hci0 is the device's adapter; hci1 is a sensor nearby.
# nixpkgs builds BlueZ without its test tools, so this test builds btvirt for
# itself; the device's BlueZ stays the stock one.
{
  pkgs,
  version,
  ...
}:
let
  btvirt = pkgs.bluez.overrideAttrs (old: {
    pname = "bluez-btvirt";
    configureFlags = old.configureFlags ++ [ "--enable-testing" ];
    doCheck = false;
    postInstall = old.postInstall + ''
      install -Dm755 emulator/btvirt $out/bin/btvirt
    '';
  });
in
pkgs.testers.runNixOSTest {
  name = "bluetooth-proxy";

  node.specialArgs = {
    inherit version;
    impermanence = null;
  };

  nodes.machine =
    { lib, ... }:
    {
      imports = [ ../modules/core/default.nix ];

      systemd.services.greetd.enable = lib.mkForce false;
      virtualisation.memorySize = 2048;
      boot.kernelModules = [ "hci_vhci" ];
      environment.systemPackages = [ pkgs.curl ];

      systemd.services.btvirt = {
        wantedBy = [ "multi-user.target" ];
        before = [ "bluetooth.service" ];
        serviceConfig.ExecStart = "${btvirt}/bin/btvirt -L -l2";
      };
    };

  testScript = ''
    import json

    machine.wait_for_unit("dashboard-assistant-daemon.service")
    machine.wait_for_unit("bluetooth.service")
    token = machine.wait_until_succeeds("cat /var/lib/dashboard-assistant/api-token").strip()
    auth = f"-H 'Authorization: Bearer {token}'"
    api = "https://localhost:8443/api/ha"

    def snapshot():
        return json.loads(machine.succeed(f"curl -fsSk {auth} {api}/state"))["bluetooth"]

    def switch(on):
        body = json.dumps({"on": on})
        return json.loads(machine.succeed(
            f"curl -fsSk {auth} -H 'Content-Type: application/json' -d '{body}' {api}/bluetooth"
        ))["bluetooth"]

    machine.wait_until_succeeds("btmgmt info | grep -q '^hci1:'", timeout=60)
    adapter = machine.succeed("btmgmt --index 0 info | sed -n 's/^\\s*addr \\([0-9A-F:]*\\).*/\\1/p'").strip()
    assert adapter

    with subtest("BlueZ is for the proxy only: no Bluetooth audio"):
        machine.wait_for_unit("wireplumber.service")
        machine.sleep(3)
        machine.fail("journalctl -u bluetooth | grep -q MediaEndpoint")

    with subtest("off until Home Assistant turns it on, and the adapter with it"):
        assert json.loads(machine.succeed(f"curl -fsSk {auth} {api}/info"))["has_bluetooth_proxy"] is True
        assert snapshot()["on"] is False
        machine.succeed(f"bluetoothctl show {adapter} | grep -q 'Powered: no'")
        machine.fail(f"curl -fsSk {auth} {api}/bluetooth/advertisements")

    with subtest("on: the adapter is powered and named"):
        state = switch(True)
        assert state["on"] is True and state["adapter"] == adapter, state
        machine.wait_until_succeeds(f"bluetoothctl show {adapter} | grep -q 'Powered: yes'", timeout=15)

    with subtest("a sensor's advertisement reaches the stream"):
        # Manufacturer data for Apple's company id (0x004c): 02 15 12 34.
        machine.succeed("btmgmt --index 1 power on")
        machine.succeed("btmgmt --index 1 add-adv -g -d 07ff4c0002151234 1")
        machine.succeed(
            f"systemd-run --unit adverts sh -c \"${pkgs.curl}/bin/curl -sSkN {auth} {api}/bluetooth/advertisements > /tmp/adverts\""
        )
        try:
            machine.wait_until_succeeds("grep -q '^event: adapter' /tmp/adverts", timeout=15)
        except Exception:
            print(machine.execute("cat /tmp/adverts; journalctl -u adverts -u dashboard-assistant-daemon -u bluetooth --no-pager | tail -60")[1])
            raise
        machine.succeed(f"grep -q '\"address\":\"{adapter}\"' /tmp/adverts")
        # Sent non-connectable, so from a random private address rather than
        # hci1's own: it is known by its data.
        machine.wait_until_succeeds("grep '^data: ' /tmp/adverts | grep -q '\"76\":\"02151234\"'", timeout=60)
        line = machine.succeed("grep '\"76\":\"02151234\"' /tmp/adverts | tail -1").strip()
        advert = json.loads(line.removeprefix("data: "))
        # The emulator has no radio, so no signal strength: 127, "unknown".
        assert advert["address"] and isinstance(advert["rssi"], int), advert
        assert snapshot()["scanning"] is True

    with subtest("off ends the stream and powers the adapter down"):
        switch(False)
        machine.wait_until_fails("systemctl is-active adverts.service", timeout=15)
        machine.wait_until_succeeds(f"bluetoothctl show {adapter} | grep -q 'Powered: no'", timeout=15)
        state = snapshot()
        assert state["on"] is False and state["scanning"] is False, state

    with subtest("on again after a restart of the daemon"):
        switch(True)
        # As after a reboot: BlueZ has the adapter off, and the daemon puts
        # back the choice it kept.
        machine.succeed("btmgmt --index 0 power off")
        machine.succeed("systemctl restart dashboard-assistant-daemon.service")
        machine.wait_for_unit("dashboard-assistant-daemon.service")
        machine.wait_until_succeeds(f"bluetoothctl show {adapter} | grep -q 'Powered: yes'", timeout=60)
  '';
}
