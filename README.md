# emerald

[![CI](https://github.com/betothewizard/emerald/actions/workflows/ci.yml/badge.svg)](https://github.com/betothewizard/emerald/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&logo=go&logoColor=white)
![LVGL](https://img.shields.io/badge/C%2B%2B17%20%2F%20LVGL-9.2-10bb87?style=flat)
![Target](https://img.shields.io/badge/target-macOS%20%2B%20ESP32--S3-6c5ce7?style=flat)

*a little pixel soul for your desk.*

<p align="center">
  <img src="docs/screenshots/emerald.png" alt="emerald live desktop screen showing Mầm lá and live Codex, Claude, and Antigravity quotas" width="480" />
</p>

meet emerald, a tiny desk pet that keeps you company while you code, watches
the sky shift from dawn to midnight, and silently judges your “one last commit”
at 3 am.

pick a name, tap for a heart, glance at your live AI quotas — in your **macOS
Menu Bar**, in the **desktop simulator**, or on a **2.8-inch ESP32-S3
touchscreen**.

your pet, your rules. 💚

## contents

- [say hi](#say-hi)
- [live AI quotas](#live-ai-quotas)
- [customize your pet](#customize-your-pet)
- [macOS menu bar app](#macos-menu-bar-app)
- [desktop simulator](#desktop-simulator)
- [ESP32-S3 hardware & LAN mode](#esp32-s3-hardware--lan-mode)
- [developer setup](#developer-setup)
- [acknowledgements](#acknowledgements)

## say hi

on first boot, your pet starts as `emerald` (Mầm lá). rename it anytime (press
**N** in the simulator or right-click the Menu Bar icon → **Rename Pet...**) —
it saves locally and sticks across restarts.

the sky behind your pet automatically follows your local clock through
**dawn**, **day** (with soft clouds), **sunset**, and **night** (with a
crescent moon and stars).

<p align="center">
  <img src="docs/screenshots/skies.png" alt="emerald dynamic skies across dawn, day, sunset, and night" width="640" />
</p>

## live AI quotas

you’re mid-refactor. do you have enough **Codex**, **Claude**, or
**Antigravity** quota left to finish? a glance at emerald tells you how much
you’ve used across all three providers, without leaving your editor.

| what’s happening | what you’ll see |
| --- | --- |
| fresh reading (`LIVE`) | 5h and 7d percentages used across Codex, Claude, and Antigravity |
| manual refresh (`SYNC...`) | spinning pixel reload icon (`↻`) while the companion refreshes all providers |
| no usage yet | `0%` used |
| one limit is missing | `-` for that limit, with other readings still visible |
| connection lost (`OFFLINE`) | last known values dimmed/preserved while the pet stays responsive |
| reset time passed without a fresh reading | `...` (awaiting data) until a new reading arrives |

your Mac reads provider quotas locally through each tool’s official CLI
(`codex app-server`, `claude` stdio control protocol, `agy usage --json`) — no
tokens spent, no credentials extracted. only allowlisted usage figures and
timestamps leave the companion; prompts, session files, account IDs, and OAuth
tokens stay untouched.

curious how it works under the hood? [read the architecture guide](docs/architecture.md).

## customize your pet

the pet art lives in a single 32 × 32 pixel-art header
([`display/pet_sprite.hpp`](display/pet_sprite.hpp)), shared across the macOS
Menu Bar icon (1:1 Retina), Popover, SDL simulator, and ESP32-S3 screen.

want a cat, mushroom, ghost, or wizard-hat bean instead of Mầm lá? this repo
ships a built-in agent skill
([`.agents/skills/custom-pet/SKILL.md`](.agents/skills/custom-pet/SKILL.md),
symlinked to `.claude/skills` for Claude Code) that works with **Claude Code**,
**Codex**, **Antigravity**, and other Agent Skills–compatible tools.

open the repo in your AI coding agent and run:

```text
/custom-pet
```

your agent will ask a few quick questions (shape, colors, head accessory, eye
vibe, and pet name), render a side-by-side 32 × 32 preview (including the 1:1
Retina macOS Menu Bar icon), update `display/pet_sprite.hpp`, and verify the
build automatically.

## macOS menu bar app

want emerald tucked into your macOS Menu Bar with **no Dock icon**? build and
launch the native Cocoa popover (`Emerald.app`, reusing the exact same
`display/scene.cpp` with zero Electron or SDL2):

```sh
./scripts/menubar                    # builds build/Emerald.app and opens it in the menu bar
```

- **Left-click the pet icon** — drops down the 320 × 240 live pet popover (0% CPU while closed).
- **Right-click the pet icon** — Reload, preview Sky (`Auto / Dawn / Day / Sunset / Night`), Rename Pet, Quit.
- Drag `build/Emerald.app` to `/Applications` (and optionally add it to macOS **Login Items**) — the Go companion is bundled right inside.

## desktop simulator

install SDL2 and launch the standalone simulator window:

```sh
brew install sdl2
./scripts/simulator                  # live mode (auto-starts companion)
./scripts/simulator --demo           # offline demo mode
```

the first build downloads LVGL 9.2.2; after that, offline builds work without
network access.

- **Click pet** — happy jump and heart.
- **Click `↻`** (top-right) or press **R** — trigger a live refresh (`POST /v1/refresh`).
- **T** — cycle sky preview (**Auto → Dawn → Day → Sunset → Night**).
- **1, 2, 3** — change window zoom.
- **N** — rename your pet (up to 16 ASCII letters, digits, spaces, hyphens, or underscores; **Return** saves, **Esc** cancels).
- **Esc** — close the window.

for a headless smoke test, run `SDL_VIDEODRIVER=dummy ./scripts/simulator --test`.

## ESP32-S3 hardware & LAN mode

the first hardware target is a **DIYMORE ES3C28P** (ESP32-S3, 2.8-inch
touchscreen, USB-C power, local Wi-Fi). the ESP-IDF 5.4 firmware compiles the
exact same `display/` code — see [firmware/README.md](firmware/README.md) for
wiring, build (`./scripts/firmware build`), and flashing instructions.

to serve usage readings over local Wi-Fi (opt-in, constant-time Bearer token
auth, optional TLS) and auto-start the companion at macOS login:

```sh
./build/emerald token init           # generate 256-bit device token (0600)
./build/emerald serve --lan          # opt-in Wi-Fi LAN mode with Bearer auth
./scripts/install-launchagent --lan  # auto-start companion at login (omit --lan for loopback-only)
./scripts/uninstall-launchagent      # stop and remove the LaunchAgent
```

the DIY build and any future preassembled edition share the same core features.
no emerald account or subscription required. mood reactions and an agent
victory dance hook are next on the roadmap.

## developer setup

with Go 1.26.2+, a C++17 compiler, and Python 3 installed, run these commands
from the repo root. the local tool environment keeps CMake and clang-format out
of your system packages:

```sh
python3 -m venv .tools
.tools/bin/pip install 'cmake>=3.22,<4' clang-format==18.1.8
git config --local core.hooksPath .githooks
./scripts/check
```

this builds the companion CLI and runs all Go and C++ checks:

```sh
./build/emerald --version
./build/emerald usage codex          # or: claude, antigravity (alias: agy)
./build/emerald usage codex --json   # allowlisted v1 JSON snapshot
./build/emerald serve                # loopback HTTP API on 127.0.0.1:8787
```

## acknowledgements

inspired by [ClawTicker](https://github.com/nateQQ/clawticker) by Nate.
