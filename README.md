# emerald

*a little pixel soul for your desk.*

meet emerald, a tiny desk pet that keeps you company while you code,
naps when you're away, and silently judges your “one last commit” at 3 am.

pick a name, change the look, teach your little buddy new tricks.

your pet, your rules. 💚

**still cooking.** meet emerald in the desktop simulator. the numbers marked
DEMO are sample percentages used. Codex and Claude show 5h and 7d windows.
Antigravity shows illustrative Pro and Flash meters. live integrations and
ESP32 firmware are still ahead.

## say hi

on first boot, your pet will greet you with “hi, i’m emerald!”
keep the name or pick your own. you can rename your pet anytime in settings.

## first trick

you’re mid-refactor. do you have enough Codex quota left to finish?
a glance at emerald will tell you how much you’ve used and when each
limit resets, all without leaving your editor.

we’ll start with one Codex account on macOS. here’s how the first screen
should behave, even when the data gets weird.

| what’s happening | what you’ll see |
| --- | --- |
| fresh reading | percentage used for each limit, local reset date and time, and last update time |
| no usage yet | 0% used |
| one limit is missing | a dash for that limit, with the other reading still visible |
| connection lost | last known values marked offline, with a timestamp |
| reset time passed without a fresh reading | “awaiting data” for that limit until a new reading arrives |

your Mac will process session data locally. only usage figures, timing and
connection status will travel to the device. prompts, session files and
credentials stay on your Mac.

## build your own

1. **try the simulator on your Mac.** the 320 × 240 simulator lets you meet your
   pet with sample data before you buy hardware or connect a Codex account.
2. **make room on your desk.** the first hardware target is a DIYMORE ES3C28P
   with a 2.8-inch touchscreen, USB-C power and local Wi-Fi. the first
   milestone is the same pet and usage screen running on both displays.
3. **teach your pet new tricks.** we’d love to see custom outfits, Claude usage
   and a tiny victory dance when your agent finishes a task.

the DIY build and any future preassembled edition should share the same
core features. no emerald account or subscription required.

curious how the pet works? [read the architecture proposal](docs/architecture.md).

## developer setup

with Go 1.26.2+, a C++17 compiler and Python 3 installed, run these
commands from the repo root. the local tool environment keeps CMake and
clang-format out of your system packages.

```sh
python3 -m venv .tools
.tools/bin/pip install 'cmake>=3.22,<4' clang-format==18.1.8
git config --local core.hooksPath .githooks
./scripts/check
```

this builds the companion CLI and checks the shared display defaults.
try `./build/emerald --version`.

### meet emerald on your Mac

after the setup above, install SDL2 and start the simulator.

```sh
brew install sdl2
./scripts/simulator
```

the first build downloads LVGL 9.2.2. after that, the demo runs offline.
click the pet for a heart. press **1**, **2** or **3** to change the zoom.
press **N**, type a new name (up to 16 ASCII letters, digits, spaces,
hyphens or underscores) and press **Return** to save locally.
**Esc** cancels an edit or closes the window.

for a headless smoke test, use `SDL_VIDEODRIVER=dummy ./scripts/simulator --test`.

## acknowledgements

inspired by [ClawTicker](https://github.com/nateQQ/clawticker) by Nate.
