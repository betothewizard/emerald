# emerald

[![CI](https://github.com/betothewizard/emerald/actions/workflows/ci.yml/badge.svg)](https://github.com/betothewizard/emerald/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&logo=go&logoColor=white)
![LVGL](https://img.shields.io/badge/C%2B%2B17%20%2F%20LVGL-9.2-10bb87?style=flat)
![Target](https://img.shields.io/badge/target-macOS%20%2B%20ESP32--S3-6c5ce7?style=flat)

A pixel desk pet and live AI quota monitor for macOS and ESP32-S3.

<p align="center">
  <img src="docs/screenshots/emerald.png" alt="emerald showing live Codex, Claude, and Antigravity quotas" width="480" />
</p>

## Contents

- [Features](#features)
- [Customize Your Pet](#customize-your-pet)
- [macOS Menu Bar App](#macos-menu-bar-app)
- [Desktop Simulator](#desktop-simulator)
- [ESP32-S3 & LAN Mode](#esp32-s3--lan-mode)
- [Development](#development)
- [Acknowledgements](#acknowledgements)

## Features

- **Live AI quotas** — Reads 5h and 7d usage for **Codex**, **Claude**, and **Antigravity** via their official local CLIs (`codex app-server`, `claude` stdio control protocol, `agy usage --json`). No tokens spent, no credentials extracted.
- **Dynamic sky** — Follows your local clock through dawn, day, sunset, and night.
- **Interactive pet** — Tap the pet for a heart, tap `↻` to refresh, or rename it locally.
- **Clear status states** — `LIVE`, `SYNC...`, `OFFLINE` (last values kept), `-` (missing window), and `...` (reset passed, awaiting fresh data).

<p align="center">
  <img src="docs/screenshots/skies.png" alt="emerald skies across dawn, day, sunset, and night" width="640" />
</p>

See [docs/architecture.md](docs/architecture.md) for the data model and companion API.

## Customize Your Pet

The pet uses a shared 32×32 sprite in [`display/pet_sprite.hpp`](display/pet_sprite.hpp) across the macOS Menu Bar icon, Popover, simulator, and ESP32-S3 screen.

To design a custom pet skin and name with Claude Code, Codex, or Antigravity, open this repo in your agent and run:

```text
/custom-pet
```

Skill files live in [`.agents/skills/custom-pet/SKILL.md`](.agents/skills/custom-pet/SKILL.md) (symlinked to `.claude/skills`).

## macOS Menu Bar App

![Expanded notch with demo threads and remaining quotas](docs/screenshots/notch.png)

Build and launch `build/Emerald.app` with the bundled companion. By default, emerald sits beside a MacBook’s notch and falls back to the menu bar icon when none is present. Right-click **Display** to move the notch to an external screen or keep it in the menu bar only.

```sh
./scripts/menubar
```

- **Hover** — The shadow appears immediately. Hover for 300 ms to open the garden, or click to open it right away.
- **Click** — Open the garden. Click the pet for a heart, its name to rename it, or ↻ to refresh.
- **Quota** — See the percentage left for each provider’s 5h and weekly quotas. Hover over a bar for its reset time.
- **Threads** — Each page shows up to four threads. Hover for the full title or click the list to change pages. Standalone sessions show their CLI name.
- **Move away** — The garden closes after 100 ms. Press Esc or click outside to close it immediately.
- **Right-click → Display** — Choose Auto, a specific built-in or external display, or Menu Bar Only.
- **Right-click → Integrations** — Toggle [T3 Code activity](docs/agent-signals.md) or add [CLI hooks](docs/cli-chime.md). In Codex, trust the emerald hooks in `/hooks`.
- **Sound Effects** — Choose Mac, [ESP32](firmware/README.md#speaker), or Off. Use Test Sound to try the selected speaker.
- **Right-click → Preview Coding** — Try the headphones and activity bars.

Use `./scripts/menubar --menu-bar` for the original 320×240 popover.

- **Left-click the menu bar icon** — Toggle the popover.
- **Right-click** — Reload, preview sky, rename pet, or quit.
- Move `build/Emerald.app` to `/Applications` to keep it installed.

### Apple Silicon DMG

Run `./scripts/menubar --dmg` on Apple Silicon with Python 3 installed. The script installs packaging tools in a local virtual environment and writes the DMG and SHA-256 checksum to `build/`. Open the DMG and drag emerald to Applications.

The app targets macOS 13 or later. This build uses an ad-hoc signature and has no Apple notarization. Gatekeeper may block it on another Mac.

Right-click the notch or menu bar icon and choose **Check for Updates…**. On the second launch, [Sparkle](https://sparkle-project.org/) asks whether to check automatically. You can change this in the same menu. Only DMG builds include the updater. See [Signing updates](docs/updates.md) for release instructions.

### Now Playing

Open the music tab to see what’s playing on your Mac, including YouTube in Chrome. No extension required. macOS selects the player. If a track button is unavailable and the player supports seeking, that button skips 15 seconds instead.

emerald bundles [MediaRemote Adapter](https://github.com/ungive/mediaremote-adapter) on macOS. It uses a private Apple API that may change with system updates. Media stays on your Mac.

## Desktop Simulator

```sh
brew install sdl2
./scripts/simulator          # live mode (auto-starts companion)
./scripts/simulator --demo   # offline demo data
```

Shortcuts: **Click pet** (heart), **R** or `↻` (reload), **T** (cycle sky), **1–3** (zoom), **N** (rename), **Esc** (quit).

## ESP32-S3 & LAN Mode

Targets the **DIYMORE ES3C28P** (2.8" touchscreen) using ESP-IDF 5.4 and the same `display/` UI. See [firmware/README.md](firmware/README.md) to build and flash.

To expose the companion over local Wi-Fi (Bearer token auth) and start it at macOS login:

```sh
./build/emerald token init
./build/emerald serve --lan
./scripts/install-launchagent --lan
```

## Development

Requires Go 1.26.2+, a C++17 compiler, and Python 3:

```sh
python3 -m venv .tools
.tools/bin/pip install 'cmake>=3.22,<4' clang-format==18.1.8
git config --local core.hooksPath .githooks
./scripts/check
```

Useful commands: `./build/emerald usage codex|claude|agy`, `./build/emerald serve`, `SDL_VIDEODRIVER=dummy ./scripts/simulator --test`.

## Acknowledgements

Inspired by [ClawTicker](https://github.com/nateQQ/clawticker) by Nate.
