# emerald

[![CI](https://github.com/betothewizard/emerald/actions/workflows/ci.yml/badge.svg)](https://github.com/betothewizard/emerald/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&logo=go&logoColor=white)
![LVGL](https://img.shields.io/badge/C%2B%2B17%20%2F%20LVGL-9.2-10bb87?style=flat)
![Target](https://img.shields.io/badge/target-macOS%20%2B%20ESP32--S3-6c5ce7?style=flat)

*a little pixel soul for your desk.*

<p align="center">
  <img src="docs/screenshots/emerald.png" alt="emerald live desktop simulator showing Mầm lá and live Codex, Claude, and Antigravity quotas" width="480" />
</p>

meet emerald, a tiny desk pet that keeps you company while you code,
watches the sky shift from dawn to midnight, and silently judges your
“one last commit” at 3 am.

pick a name, tap for a heart, glance at your live AI quotas.

your pet, your rules. 💚

**live on macOS, ESP32-S3 firmware ready to flash.** the desktop simulator
connects to a loopback Go companion that reads real **Codex**, **Claude**,
and **Antigravity** 5h / 7d quotas directly from their official CLIs — no
tokens spent, no credentials extracted. the ESP-IDF firmware compiles the
same `display/` code for the **DIYMORE ES3C28P** (`./scripts/firmware build`,
see [firmware/README.md](firmware/README.md)).

## say hi

on first boot, your pet starts as `emerald` (Mầm lá). press **N** anytime to
give it your own name — it saves locally and sticks across restarts.

the sky behind your pet automatically follows your local clock through
**dawn**, **day** (with soft clouds), **sunset**, and **night** (with a
crescent moon and stars).

<p align="center">
  <img src="docs/screenshots/skies.png" alt="emerald dynamic skies across dawn, day, sunset, and night" width="640" />
</p>

## first trick

you’re mid-refactor. do you have enough Codex, Claude, or Antigravity quota
left to finish? a glance at emerald tells you how much you’ve used across
all three providers, all without leaving your editor.

| what’s happening | what you’ll see |
| --- | --- |
| fresh reading (`LIVE`) | 5h and 7d percentages used across Codex, Claude, and Antigravity |
| manual refresh (`SYNC...`) | spinning pixel reload icon (`↻`) while the companion refreshes all providers |
| no usage yet | `0%` used |
| one limit is missing | `-` for that limit, with other readings still visible |
| connection lost (`OFFLINE`) | last known values dimmed/preserved while the pet stays responsive |
| reset time passed without a fresh reading | `...` (awaiting data) until a new reading arrives |

your Mac processes provider data locally via each tool’s official CLI
(`codex app-server`, `claude` stdio control protocol, `agy usage --json`).
only allowlisted usage figures and timestamps leave the companion — prompts,
session files, account IDs, and OAuth tokens stay untouched.

## build your own

1. **try emerald on your Mac.** the 320 × 240 simulator renders the same
   shared C++ / LVGL screen planned for the board. run live against your
   local CLIs or pass `--demo` for offline sample data.
2. **make room on your desk.** the first hardware target is a DIYMORE
   ES3C28P with a 2.8-inch touchscreen, USB-C power, and local Wi-Fi. the
   shared `display/` code (including the touch reload button and dynamic sky)
   is kept portable for the board.
3. **teach your pet new tricks.** mood reactions, custom outfits, and a
   tiny victory dance when your agent finishes a task are on the horizon.

the DIY build and any future preassembled edition share the same core
features. no emerald account or subscription required.

### customize your pet with `/custom-pet`

want a cat, mushroom, ghost, or wizard-hat bean instead of Mầm lá? this repo
ships a built-in agent skill ([`.agents/skills/custom-pet/SKILL.md`](.agents/skills/custom-pet/SKILL.md),
symlinked to `.claude/skills` for Claude Code) that works with Claude Code,
Codex, Antigravity, and other Agent Skills–compatible tools.

open the repo in your AI coding agent and ask:

```text
/custom-pet
```

your agent will ask a few quick questions (shape, colors, head accessory, eye
vibe, and pet name), render a side-by-side 32 × 32 preview (including the 1:1
Retina macOS menu bar icon), update the shared `display/pet_sprite.hpp`, and
verify the build automatically.

curious how the pet works? [read the architecture guide](docs/architecture.md).

## developer setup

with Go 1.26.2+, a C++17 compiler, and Python 3 installed, run these
commands from the repo root. the local tool environment keeps CMake and
clang-format out of your system packages.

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
./build/emerald token init           # generate 256-bit device token (0600)
./build/emerald serve --lan          # opt-in Wi-Fi LAN mode with Bearer auth
```

### auto-start on macOS

install the companion as a macOS LaunchAgent so it starts automatically at
login (and stays running in the background for the simulator or ESP32-S3):

```sh
./scripts/install-launchagent --lan  # omit --lan for loopback-only
./scripts/uninstall-launchagent      # stop and remove the LaunchAgent
```

### macOS menu bar popover (`Emerald.app`)

want emerald tucked into your macOS menu bar with **no Dock icon**? build
and launch the native Cocoa popover (reusing the exact same `display/scene.cpp`
with zero Electron or SDL2):

```sh
./scripts/menubar                    # builds build/Emerald.app and opens it in the menu bar
```

- **Left-click the sprout icon** — drops down the 320 × 240 live pet popover (0% CPU while closed).
- **Right-click the sprout icon** — Reload, preview Sky (`Auto / Dawn / Day / Sunset / Night`), Rename Pet, Quit.
- Drag `build/Emerald.app` to `/Applications` (and optionally add it to macOS **Login Items**) — the Go companion is bundled right inside.

### meet emerald on your Mac (SDL simulator)

after the setup above, install SDL2 and launch the simulator:

```sh
brew install sdl2
./scripts/simulator                  # live mode (auto-starts companion)
./scripts/simulator --demo           # offline demo mode
```

the first build downloads LVGL 9.2.2. after that, offline builds work
without network access.

- **Click Mầm lá** — happy jump and heart.
- **Click `↻`** (top-right) or press **R** — trigger a live refresh (`POST /v1/refresh`).
- **T** — cycle sky preview (**Auto → Dawn → Day → Sunset → Night**).
- **1, 2, 3** — change window zoom.
- **N** — rename your pet (up to 16 ASCII letters, digits, spaces, hyphens, or underscores; **Return** saves, **Esc** cancels).
- **Esc** — close the window.

for a headless smoke test, use `SDL_VIDEODRIVER=dummy ./scripts/simulator --test`.

## acknowledgements

inspired by [ClawTicker](https://github.com/nateQQ/clawticker) by Nate.
