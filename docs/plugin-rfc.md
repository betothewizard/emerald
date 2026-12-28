# RFC 001 — Optional plugins for emerald

**Agreed direction · Planned work**
A pet first. Everything else is optional.

Without a Mac, internet access or subscriptions, the pet still responds to
touch. With no plugins, Home shows the pet and a small clock. During setup,
the Mac suggests providers it detects locally. Users choose what to install
and can skip every suggestion. No telemetry.

## What ships where?

| Part | Responsibility |
| --- | --- |
| Core | Pet, clock, sky, input, connectivity, shared renderer and resource limits |
| Mac companion | Local package manager, permissions, scheduling, cache and authenticated LAN API |
| Mac plugin | A separate executable in any language that speaks JSON over standard input and output |
| Board plugin | Declarative widgets, assets and actions supported by the firmware |
| Hybrid plugin | A Mac provider paired with a board presentation or local behavior |

A plugin declares its runtime needs in `emerald.json`. The board can run a
local timer while the Mac sleeps. Remote widgets keep their last reading,
show offline status and hide expired quotas. The ESP32 never runs downloaded
native code. Ordinary installs need no flash. New drivers or renderer
capabilities require a firmware update. Before adding persistent assets,
define a storage budget and migration for the [partition table](../firmware/partitions.csv).

## First release experiment

Ship an opt-in build with Codex outside the core. Keep Claude and Antigravity
built in for now. Preserve the default release and [v1 API](architecture.md).
A disabled or missing provider returns an unavailable snapshot with empty
windows. Existing displays show dashes until dynamic Home ships in phase 6.

```json
{"id":"emerald/codex","version":"0.1.0","protocol":1,"kind":"quota","runtime":"companion"}
```

See the [v1 wire format and Go example](plugin-protocol.md).

The trusted pilot package contains this manifest and a `provider` executable.
Verify both against pinned hashes in private staging. Reject symlinks, extra
files, path traversal and unsupported versions before atomic activation.

On refresh, run the adapter once against the installed Codex CLI. Accept one
[v1 snapshot](../companion/internal/usage/snapshot.go) on stdout, capped at
64 KiB. Validate allowed fields. Never log raw output or credentials. Test
sign-out, malformed output, real zero, stale readings and offline recovery.

## Lifecycle and trust

The CLI and future macOS menu bar share one local manager. LAN clients cannot
install packages. Proposed commands include `emerald plugin install ./codex`,
`list`, `disable`, `enable` and `remove emerald/codex`.

- **Disable** stops polling, cancels the process group, ignores late results
  and clears readings. Keep the package and settings.
- **Remove** also deletes managed files and revokes grants. Only
  `--keep-config` retains non-secret preferences. Leave user logins intact.
- **Failure** keeps the last valid reading with backoff. Limit retries,
  disable repeatedly crashing workers and notify the user. Other plugins
  and the pet continue running.
- **Updates** automatically apply verified compatible patches unless opted
  out. Ask before changing permissions or breaking compatibility. Roll back
  failed activation. Version core and packages independently with SemVer
  starting at 0.x. Version the protocol separately.
- **Permissions** belong to the companion. Broker access through signed-in
  CLIs or scoped grants. Deny arbitrary home directory and Keychain access.
  Sharing data requires an installed source and explicit consent. Never
  auto-install dependencies.

A separate process and a signature alone cannot enforce permissions. Limit
the pilot to trusted builds. Require tested sandbox enforcement before
allowing third-party code, including local developer packages.

## Life on a 320×240 display

Pin widgets around the pet on Home. Swipe sideways for plugin pages. The
renderer bounds widget count, nesting, drawing time and memory. Support
text, progress bars, images, icons, counters, charts, rows, columns, grids,
animations, buttons and spacers. Keep v1 available to older boards.

Plugins emit events such as `build.failed`. The pet chooses a reaction using
a preset or custom personality, independent of skin and accessories. Default
to a nonchalant glance. Prioritize events, merge duplicates and apply cooldowns.
Users choose the theme and can turn off temporary effects. Quiet hours and
sleep schedules can mute alerts, dim the screen and reduce motion while
quotas keep refreshing. Care is optional. The pet never dies or penalizes absence.

## Developer and community workflow

Keep official plugins in this repo with independent releases. Community
plugins use separate repos and names like `betothewizard/my-plugin`.
JSON is the contract. Offer an optional Go SDK and reference implementation.
Support `emerald plugin create`, `dev`, `test`, `pack` and a guided
`/create-plugin` skill. Developer mode reloads supported assets and manifests
on the simulator and paired board. Run headless screenshot comparisons in CI.

Open **emerald market** after three stable official plugins and verified
isolation. Use a static GitHub index in `emerald-registry` and GitHub Releases.
Require open source, automated checks, manual review and signed packages.
Allow optional donations. No emerald account required.

## Pilot acceptance criteria

Targets are provisional until measured. Compare release builds with identical
flags and report the fixed cost of the manager and renderer separately.

| Measure | Target |
| --- | --- |
| ESP32 core image and idle animation | Under 1 MiB, 8 FPS |
| Absent plugin | Zero package bytes, no bundled adapter or assets |
| Disabled plugin | Zero workers and polls |
| Manifest and provider timeout | At most 16 KiB and 15 seconds respectively |

Measure app and companion sizes, installed bytes, startup time, idle CPU and
RAM, peak refresh memory and Mac energy use. Separate executables can duplicate
runtime code. Compare the full installation too. Install, disable, re-enable
and remove during refresh without restart or reflash. Verify stable core hashes,
storage recovery, touch actions and manual refresh on both displays.

## Roadmap

Ship small, independently reviewable PRs. Keep existing installs working
through each phase. Start on macOS and keep the protocol and Go core portable.

| Phase | Deliverable | Issue |
| --- | --- | --- |
| 1 | Architecture and benchmark baseline | [#21](https://github.com/betothewizard/emerald/issues/21) |
| 2 | Manifest, protocol and validation | [#22](https://github.com/betothewizard/emerald/issues/22) |
| 3 | Local manager and CLI | [#23](https://github.com/betothewizard/emerald/issues/23) |
| 4 | Codex pilot | [#24](https://github.com/betothewizard/emerald/issues/24) |
| 5 | Claude and Antigravity migration | [#25](https://github.com/betothewizard/emerald/issues/25) |
| 6 | Dynamic Home, widgets and swipe | [#26](https://github.com/betothewizard/emerald/issues/26) |
| 7 | Personalities, reactions and themes | [#27](https://github.com/betothewizard/emerald/issues/27) |
| 8 | SDK, skill and hot reload | [#28](https://github.com/betothewizard/emerald/issues/28) |
| 9 | Registry and emerald market | [#29](https://github.com/betothewizard/emerald/issues/29) |
| 10 | Onboarding, macOS controls and distribution | [#30](https://github.com/betothewizard/emerald/issues/30) |
