# RFC 001 — Optional plugins for emerald

**Proposed.** Start with one optional Codex provider on the Mac. Keep the
[existing companion API](architecture.md) and ESP32 firmware working throughout
the experiment. All commands below are proposals.

## What changes for a user?

Install a provider once on the Mac. Both displays pick it up on their next
refresh. Remove it and the companion stops polling it. The pet, sky, touch
controls and other providers keep working.

```sh
emerald plugin install ./codex
emerald plugin list
emerald plugin disable codex
emerald plugin enable codex
emerald plugin remove codex
```

| State | Mac storage | Work on the Mac | ESP32 |
| --- | --- | --- | --- |
| Absent | No plugin files | No plugin process or polling | Existing quota row shows dashes |
| Disabled | Package retained | No plugin process or polling | Same as absent |
| Enabled | Package retained | One short-lived process per refresh | Existing row shows usage when available |

The manager and shared renderer have a fixed cost. Each optional package ships
separately from the companion and app bundle. Installing one changes disk usage
on the Mac. The same firmware image serves all three states.

## First plugin

Build a separate Codex executable from the existing adapter. The companion
owns scheduling, validation, caching and HTTP. A plugin only reads one provider.

```text
Codex CLI → Codex plugin → Go companion → /v1/usage → desktop or ESP32
```

A local package contains a manifest and one executable named `provider`.

```json
{"id":"codex","version":"0.1.0","protocol":1,"kind":"quota"}
```

1. Accept only the known Codex ID and protocol for the pilot. Verify both
   regular files against hashes pinned for the trusted build. Reject symlinks,
   extra files and unsupported versions before execution. Stage a private copy
   outside the app bundle and switch versions atomically.
2. On refresh, launch the verified executable directly with a minimal
   environment. It calls the user's installed Codex CLI. Return one
   [v1 snapshot](../companion/internal/usage/snapshot.go) on stdout and exit.
   Cap output at 64 KiB and use the companion's provider timeout. Kill the
   process group on cancellation. Never log raw output.
3. Decode only allowed fields and validate the snapshot. On timeout, bad data
   or nonzero exit, apply the existing last-reading and backoff rules. Other
   providers continue independently.
4. On disable or removal, cancel pending work, discard late results and clear
   cached readings. Publish an unavailable Codex snapshot with empty windows
   on both usage and refresh endpoints. Removal also deletes the managed
   package and settings. Leave the user's CLI and login untouched.

Only the local CLI can manage packages. Keep LAN authentication unchanged.
A subprocess runs with the user's privileges. Pinning identifies a trusted
build but provides no sandbox. Defer third-party executables and a public
marketplace until isolation and update verification are designed and tested.

## Compatibility and rollout

Today the [shared scene](../display/scene.cpp) has three fixed rows. A provider
outside those slots needs a new display contract. Later, a versioned widget
feed could describe a bounded list of labels, bars and counters. Older boards
would keep using v1. Adding a new widget type would require a firmware update.
The board would never execute downloaded code.

Start with an opt-in build that excludes the built-in Codex adapter. Keep
Claude and Antigravity built in and leave the default release unchanged.
Compare both builds before deciding whether to migrate more providers.
Separate Go executables may duplicate runtime code and increase total disk
usage for users who install everything.

## Acceptance checks

- Compare release builds with identical flags. Report companion and app sizes,
  installed package bytes, idle memory and peak memory during refresh. Verify
  the pilot core excludes the Codex adapter.
- Install, disable, enable and remove Codex without rebuilding or restarting.
  Check that core hashes stay fixed, package storage returns to baseline and
  no worker remains after removal, including removal during refresh.
- Test a corrupt package, timeout, malformed snapshot and CLI sign-out. Verify
  other rows still update and no credentials appear in logs or LAN responses.
- Run the same simulator and ESP32 image through each state. Check real zero,
  expired and missing quotas, offline recovery, pet taps and manual refresh.

**Review question:** Is a fixed row with dashes acceptable for the pilot, or
should hiding unused rows be required before the first public release?
