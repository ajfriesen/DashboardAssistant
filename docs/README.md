# Developer Documentation

For working on Dashboard Assistant OS. Everything in this directory is for contributors and is read on GitHub; none of it is published. The public website is a separate tree, [`website/`](../website/), built with Hugo and the Hextra theme in English and German — `just website-serve` to preview both with live reload (German under `/de/`), `just website-build` to build them.

- **[`CONTEXT.md`](../CONTEXT.md)**: the project's vocabulary. Use these terms in code, commits and docs.
- **[`adr/`](adr/)**: architecture decisions and why they were made. Read the relevant one before changing something it covers.

## Layout

| Path | What |
|---|---|
| `flake.nix` | Boards, images, checks and the version release-please bumps |
| `modules/core/` | The OS: kiosk, daemon service, seeding, updates, flash wear |
| `modules/hardware/` | Per-board config and the shared disk layout (`disk-layout.nix`) |
| `modules/dev.nix` | What makes a dev image: root SSH and a root password |
| `daemon/` | Go daemon: the Home Assistant API, pairing, recovery, updates, screenshots |
| `tests/` | NixOS VM tests |
| `labgrid/` | The bench: flash and test a real Raspberry Pi 5 ([README](../labgrid/README.md)) |
| `ops/` | R2 image bucket, release channels, secrets ([README](../ops/README.md)) |
| `website/` | The public site at dashboardassistant.org: Hugo config (`hugo.yaml`, Hextra pinned in `go.mod`), the English pages in `website/content/` and their German twins in `website/content-de/` (served under `/de/`), images and fonts in `website/static/`, the site's CSS in `website/assets/css/custom.css` and its templates in `website/layouts/` |

## Building and running

`just` lists every recipe. The common ones:

- `just build-disk-image` / `just build-rpi4` / `just build-rpi5`: build a board's image
- `just build-disk-image-dev` / `just build-rpi5-dev`: dev images with root SSH
- `just vm`: the x86 dev system in a QEMU window at 1024x600, for working on what the screen shows. It builds no disk image (the VM mounts the host's Nix store), so a change is back on screen in about two minutes rather than a flash. Close the window and run it again to pick up a change; delete `.vm-disk.qcow2` to start as a fresh device. Home Assistant cannot reach it.
- `just vm-lan`: the same VM on the LAN through a host bridge (`br0` unless you name another), so Home Assistant discovers it and pairs with it like a real device. The host needs the bridge and QEMU's bridge helper allowed onto it; the recipe's comment in the `justfile` lists what.
- `just qemu-run`, then `just qemu-ssh`: boot the x86 image in QEMU and get a shell (`just qemu-ssh` reaches `just vm` too)
- `just deploy-rpi5-dev HOST`: push the working tree to a dev Pi without reflashing
- `just options`: list the `dashboardAssistant.*` NixOS options

## Testing

- **VM tests** run in CI (`.github/workflows/vm-tests.yml`); locally with `nix build .#checks.x86_64-linux.<name>`.
- **Bench**: `just hw-test` flashes the Pi 5 dev image to the bench board and asserts first boot. The hardware hangs off the bench host and is reached through a labgrid coordinator ([ADR 0010](adr/0010-the-bench-is-driven-through-a-labgrid-coordinator.md)), so this needs non-interactive ssh to it; `just hw-status` shows the place and who holds it. There is no x86 hardware on the bench yet.

## Screenshots

The website's screenshots of the device's screen and of Home Assistant are generated, not hand-made. `just screenshots` takes them all again, in English and German, and copies them over `website/static/img/screenshots/{en,de}/`. Look over the result with `git diff` before you commit it. It needs about 6 GB of RAM and a few minutes, so it is a package (`.#screenshots`) rather than a check, and CI does not run it.

[`tests/screenshots.nix`](../tests/screenshots.nix) boots two VMs: Home Assistant from nixpkgs, and a device running the image's own configuration with Sway on a headless output. Home Assistant pairs the device, and the kiosk signs itself in, as it would on real hardware. Hardware a VM lacks (a battery, a temperature sensor, a btrfs root, a sound card) is faked where the daemon looks for it, so every entity appears. The Home Assistant pages are taken with Playwright ([`tests/screenshots/ha.py`](../tests/screenshots/ha.py)).

- **A new Home Assistant page**: add it to `PAGES` in `ha.py`.
- **A new step of the integration's Configure dialog**: add it to `DIALOGS` in `ha.py`. Pairing gives the device a Home Assistant page and a website besides its own, so the page list has both kinds to show.
- **A new screen on the device**: add a `grim` shot to `shoot_device` in the test.
- **A new integration release**: the screenshots show the release pinned by the `dashboard-assistant-integration` flake input. Change the tag in `flake.nix` and run `nix flake update dashboard-assistant-integration`.
- **When a shot fails**: build the driver with `nix build .#screenshots.test.driver -o result-shots-driver` and run `result-shots-driver/bin/nixos-test-driver -o <existing dir>`. Its output survives the failure, including a capture of what the screen showed instead.

## Bumping nixpkgs

Every board builds from a pinned `nixos-unstable` ([ADR 0008](adr/0008-every-board-builds-from-pinned-nixos-unstable.md)). Bump it about once a month, on purpose:

1. On a branch: `nix flake update nixpkgs-unstable`
2. VM tests green in CI, and `just hw-test` green on the bench
3. Run the branch's `dev/` image (CI publishes one per commit, [ops/README.md](../ops/README.md)) on a real x86 device for a few days
4. Merge

## Releasing

Versioning, the changelog and GitHub Releases are automated with [release-please](https://github.com/googleapis/release-please), driven by [Conventional Commits](https://www.conventionalcommits.org/). Never edit the changelog or bump the version by hand. Write good commit messages instead. A CI check validates each PR title as a Conventional Commit, since the squash-merge message is what release-please reads.

The commit type decides the version bump:

- `feat:` → minor
- `fix:` / `docs:` / `chore:` / `refactor:` / … → patch
- `feat!:` or a `BREAKING CHANGE:` footer → major

release-please keeps one release PR open with the next version. Merging it bumps the version in `flake.nix`, updates `CHANGELOG.md`, tags the release and uploads the images. The notes list every commit since the previous release.

**Every release starts as a candidate** ([ADR 0011](adr/0011-a-release-is-promoted-after-the-release-gate.md)). The new GitHub release is marked a pre-release and not latest, so no device is offered it as an update. Then:

1. **Test the update from Home Assistant.** The integration's release picker lists candidates as `vX.Y.Z (pre-release)`; pick it on a test device. To prove the upgrade devices in the field take, flash that device with the release they run first.
2. **Run the release gate:** `BENCH_CANDIDATE=vX.Y.Z just hw-test`.
3. **Promote it:** `gh release edit vX.Y.Z --prerelease=false --latest`. Devices now see the update.

A candidate that fails is never promoted; the fix ships as the next patch version. Test before merging with dev images (`just hw-test`, `just deploy-rpi5-dev HOST`, or CI's `dev/` builds), not release candidates.

A version with a SemVer hyphen still works for early access, by hand. Its images go to the R2 `pre-release/` channel ([ADR 0007](adr/0007-releases-come-from-commits-and-images-live-in-r2.md), [ops/README.md](../ops/README.md)):

```sh
git commit --allow-empty -m "chore: release 1.3.0-rc.1" -m "Release-As: 1.3.0-rc.1"
```

The final release after such a candidate only lists the commits since the candidate.
