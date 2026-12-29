# One overlay (docs/adr/0024) from a Rust workspace: Rust and GTK4 with
# gtk4-layer-shell, the toolkit the image already carries. The workspace is
# this folder's, or another one in the repository that builds on da-overlay
# (licensed/, the intercom's). Its tests run in the build: the labels, and how
# it reads the agent's lines.
{
  lib,
  rustPlatform,
  pkg-config,
  wrapGAppsHook4,
  gtk4,
  gtk4-layer-shell,
  pname,
  description,
  # The workspace's folder, from the root of the repository.
  workspace ? "packages/overlays",
}:

let
  root = ../..;
in
rustPlatform.buildRustPackage {
  inherit pname;
  version = "0.1.0";

  # The Rust code of both workspaces' crates that this one needs, and nothing
  # else: a change to the Go code does not rebuild the overlays.
  src = lib.fileset.toSource {
    inherit root;
    fileset = lib.fileset.unions (
      map (lib.fileset.fileFilter (f: f.hasExt "rs" || f.name == "Cargo.toml" || f.name == "Cargo.lock"))
        (
          lib.unique [
            (root + "/packages/overlays")
            (root + "/${workspace}")
          ]
        )
    );
  };
  sourceRoot = "source/${workspace}";
  cargoLock.lockFile = root + "/${workspace}/Cargo.lock";

  cargoBuildFlags = [
    "-p"
    pname
  ];
  # da-overlay's own tests run with its workspace's overlay.
  cargoTestFlags = [
    "-p"
    pname
  ]
  ++ lib.optionals (workspace == "packages/overlays") [
    "-p"
    "da-overlay"
  ];

  nativeBuildInputs = [
    pkg-config
    wrapGAppsHook4
  ];
  buildInputs = [
    gtk4
    gtk4-layer-shell
  ];

  # GTK draws an overlay in software. Its default renderer loads the GPU's
  # driver into the process, which keeps it once the overlay has been on
  # screen: the ring screen took 61 MB after one ring instead of 30 MB on the
  # bench Pi 5 (docs/adr/0024). What an overlay draws is cheap in software.
  preFixup = ''
    gappsWrapperArgs+=(--set-default GSK_RENDERER cairo)
  '';

  meta = {
    inherit description;
    mainProgram = pname;
    platforms = lib.platforms.linux;
  };
}
