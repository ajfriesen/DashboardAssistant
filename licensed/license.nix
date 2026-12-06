# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# The license check for the features in licensed/ (licensed/license,
# docs/adr/0021): where the daemon asks about a device's license key, and the
# public key the license server's grants are checked against.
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

    publicKey = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      description = ''
        The license server's Ed25519 public key, base64. Grants signed with any
        other key are refused; with none, nothing in licensed/ is licensed.
      '';
    };
  };

  config.systemd.services.dashboard-assistant-daemon.environment =
    {
      DASHBOARD_ASSISTANT_LICENSE_SERVER = cfg.server;
    }
    // lib.optionalAttrs (cfg.publicKey != null) {
      DASHBOARD_ASSISTANT_LICENSE_PUBLIC_KEY = cfg.publicKey;
    };
}
