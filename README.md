# Emerald

A DIY desk display for developers who use AI coding tools.

Emerald will show how much of your coding quota you've used and when it
resets. The idea is to glance at the display between tasks without leaving
your editor.

**Status** — Design stage. The simulator and firmware are planned. There
is no build to install yet.

## Build it yourself

The goal is an open-source project you can try before buying hardware.

- **On your Mac** — Run a 320 × 240 simulator with sample readings, then
  connect it to local usage data.
- **On your desk** — Flash the firmware to a DIYMORE ES3C28P, power it over
  USB-C and connect it to the Mac over local Wi-Fi. The first build needs
  no battery, speaker or enclosure.
- **Make it yours** — Change the layout in the simulator and use the same
  screen on the device. New data sources should work without rewriting
  the display.

A future preassembled edition would offer the same core features as the
DIY build. Neither should require an Emerald account or subscription.

## First milestone

Start with one Codex account on macOS and one screen. The simulator is the
first checkpoint. The milestone is complete when the same view also works
on the 2.8-inch touchscreen.

| Situation | What the display should show |
| --- | --- |
| Current reading | Percentage used for each reported limit, its next reset in local date and time, and the last update time |
| Genuine zero | 0% used |
| Missing limit | A dash for that limit, leaving any other reading visible |
| Connection lost | Last known values marked offline with their timestamp |
| Reset passed without a new reading | Awaiting data for that limit until a fresh reading arrives |

The companion processes session data on the Mac. Only usage figures, timing
and connection status belong on the device. Prompts, session files and
credentials stay off the display and out of its network payload.

Claude support, agent alerts and a pixel companion can follow once the
usage screen is reliable.

## Acknowledgements

Inspired by [ClawTicker](https://github.com/nateQQ/clawticker) by Nate.
