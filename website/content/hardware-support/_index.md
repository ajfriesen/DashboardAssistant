---
# Hextra's docs layout (sidebar, breadcrumbs) for every page in this section.
cascade:
  type: docs
title: Hardware Support
toc: false
---

Dashboard Assistant ships flashable disk images for `x86_64` and Raspberry Pi 4
and 5 today.
The table below tracks the current state, and each target has its own page with the details.

| Target | Status | Notes |
|---|---|---|
| x86_64 (mini-PC, laptop, tablet) | {{< icon "check-circle" >}} Supported | Primary, tested target. Ships as a flashable disk image. |
| Raspberry Pi 5 (aarch64) | {{< icon "check-circle" >}} Supported | Tested and working. Ships as an SD-card image. |
| Raspberry Pi 4 (aarch64) | {{< icon "check-circle" >}} Supported | Tested and working. Ships as an SD-card image. |

## x86_64

Most mini-PCs, old laptops and x86 tablets qualify. The image bundles broad
hardware and firmware support rather than being trimmed to one board, so the same
file boots across a wide range of devices.

[x86_64 details&nbsp;→](x86.md)
{.da-buttons}

## Raspberry Pi

Raspberry Pi 4 and Raspberry Pi 5 are both tested and working, each shipping as a
separate SD-card image.

[Raspberry Pi details&nbsp;→](raspberry-pi.md)
{.da-buttons}

## Touchscreens

A touchscreen is recommended if you are mounting the screen. The official Raspberry Pi touch
displays are tested and working.

[Tested touchscreens&nbsp;→](touchscreens.md)
{.da-buttons .da-buttons--ghost}

## Monitor dimming

Real dimming depends on what your display supports. Dashboard Assistant picks the
best of three methods automatically: hardware backlight, DDC/CI, or a software
fallback.

[How dimming works&nbsp;→](dimming.md)
{.da-buttons .da-buttons--ghost}
