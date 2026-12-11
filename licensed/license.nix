# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# The license check for the licensed features in licensed/ (licensed/license,
# docs/adr/0021): where the daemon asks about a device's license key, and the
# license server's two public keys its grants are checked against.
{ config, lib, ... }:

let
  cfg = config.dashboardAssistant.license;
in
{
  options.dashboardAssistant.license = {
    server = lib.mkOption {
      type = lib.types.str;
      default = "https://license.dashboardassistant.org/v1/check";
      description = "The license server's check URL. A device asks it only once a license key is set.";
    };

    publicKeys = {
      ed25519 = lib.mkOption {
        type = lib.types.str;
        default = lib.fileContents ./keys/license-ed25519.pub;
        description = "The license server's Ed25519 public key, base64 of the raw 32 bytes.";
      };
      mldsa65 = lib.mkOption {
        type = lib.types.str;
        default = lib.fileContents ./keys/license-mldsa65.pub;
        description = ''
          The license server's ML-DSA-65 (FIPS 204) public key, base64 of the
          raw 1952 bytes. A grant needs both signatures.
        '';
      };
    };
  };

  config.systemd.services.dashboard-assistant-daemon.environment = {
    DASHBOARD_ASSISTANT_LICENSE_SERVER = cfg.server;
    DASHBOARD_ASSISTANT_LICENSE_ED25519_KEY = cfg.publicKeys.ed25519;
    DASHBOARD_ASSISTANT_LICENSE_MLDSA65_KEY = cfg.publicKeys.mldsa65;
  };
}
