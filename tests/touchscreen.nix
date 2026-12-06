# A uinput touchscreen for the VM tests that tap (touch-rotation.nix,
# voice-overlay.nix). Sway sees it through its libinput backend and seatd.
{ pkgs }:
# A 1920x1080 touchscreen, the size of the output. Taps at the points
# written to the FIFO (device coordinates, "x y" per line).
pkgs.writers.writePython3 "fake-touchscreen" {
  libraries = [ pkgs.python3Packages.evdev ];
} ''
  import time

  from evdev import AbsInfo, UInput
  from evdev import ecodes as e

  W, H = 1920, 1080
  caps = {
      e.EV_KEY: [e.BTN_TOUCH],
      e.EV_ABS: [
          (e.ABS_X, AbsInfo(0, 0, W - 1, 0, 0, 10)),
          (e.ABS_Y, AbsInfo(0, 0, H - 1, 0, 0, 10)),
          (e.ABS_MT_SLOT, AbsInfo(0, 0, 9, 0, 0, 0)),
          (e.ABS_MT_TRACKING_ID, AbsInfo(0, 0, 65535, 0, 0, 0)),
          (e.ABS_MT_POSITION_X, AbsInfo(0, 0, W - 1, 0, 0, 10)),
          (e.ABS_MT_POSITION_Y, AbsInfo(0, 0, H - 1, 0, 0, 10)),
      ],
  }
  ui = UInput(
      caps, name="Fake USB Touchscreen", input_props=[e.INPUT_PROP_DIRECT]
  )
  tid = 0
  while True:
      with open("/run/touch.fifo") as f:
          for line in f:
              x, y = (int(v) for v in line.split())
              tid += 1
              ui.write(e.EV_ABS, e.ABS_MT_SLOT, 0)
              ui.write(e.EV_ABS, e.ABS_MT_TRACKING_ID, tid)
              ui.write(e.EV_ABS, e.ABS_MT_POSITION_X, x)
              ui.write(e.EV_ABS, e.ABS_MT_POSITION_Y, y)
              ui.write(e.EV_KEY, e.BTN_TOUCH, 1)
              ui.write(e.EV_ABS, e.ABS_X, x)
              ui.write(e.EV_ABS, e.ABS_Y, y)
              ui.syn()
              time.sleep(0.05)
              ui.write(e.EV_ABS, e.ABS_MT_TRACKING_ID, -1)
              ui.write(e.EV_KEY, e.BTN_TOUCH, 0)
              ui.syn()
''
