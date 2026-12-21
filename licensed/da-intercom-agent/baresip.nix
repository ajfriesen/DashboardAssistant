# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# baresip with only the modules the intercom loads (baresip.go lists them).
# nixpkgs' baresip builds every module it can, which brings ffmpeg, GTK,
# GStreamer and SDL into the image; this adds about 5.5 MiB on top of the
# image's PipeWire.
{
  baresip,
  libre,
  librem,
  libopus,
  openssl,
  pipewire,
  spandsp3,
  zlib,
}:
let
  modules = [
    "account"
    "auconv"
    "auresamp"
    "ctrl_tcp"
    "g711"
    "g722"
    "ice"
    "menu"
    "netroam"
    "opus"
    "pipewire"
    "stun"
  ];
in
baresip.overrideAttrs (old: {
  pname = "baresip-intercom";
  buildInputs = [
    libre
    librem
    libopus
    openssl
    pipewire
    spandsp3 # g722
    zlib
  ];
  cmakeFlags = old.cmakeFlags ++ [ "-DMODULES=${builtins.concatStringsSep ";" modules}" ];
  installCheckPhase = ''
    runHook preInstallCheck
    for m in ${toString modules}; do
      test -x $out/lib/baresip/modules/$m.so
    done
    runHook postInstallCheck
  '';
  passthru = (old.passthru or { }) // {
    inherit modules;
    modulesDir = "lib/baresip/modules";
  };
})
