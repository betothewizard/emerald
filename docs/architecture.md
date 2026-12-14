# how emerald works

The pet lives on the display. The Mac companion teaches it to read live AI
quotas from **Codex**, **Claude**, and **Antigravity**. If the Mac sleeps or a
provider signs out, you can still wake the pet, tap it, watch the sky shift,
and change its name.

## one pet, two displays

```text
Codex app-server (stdio) ────┐
Claude CLI control (stdio) ──┼──► Go companion (127.0.0.1:8787) ──► Mac simulator ──► shared UI
Antigravity (`agy usage`) ───┘             │                                           (display/)
                                           └────────── Wi-Fi (planned) ──► ESP32-S3 ──► shared UI
```

| Part | Responsibility | Why |
| --- | --- | --- |
| Mac companion (`companion/`) | Go, standard library only, zero external deps | Subprocesses, JSON, concurrency, and HTTP fit the standard library cleanly in a single binary. |
| Shared screen (`display/`) | Portable C++17 with LVGL 9, built with CMake | Both desktop simulator and ESP32-S3 compile the same layout, pixel art, dynamic time-of-day sky, touch actions, and offline rules. |
| Mac simulator (`simulator/`) | SDL2 window, local clock, POSIX loopback HTTP thread | Live desktop preview and headless CI verification without hardware. |
| Mac menu bar (`menubar/`) | Native Cocoa (`NSStatusItem` + `NSPopover`) Objective-C++ app (`Emerald.app`) | Lives in the macOS menu bar with no Dock icon, zero Electron/SDL2, and 0% idle CPU while hidden. |
| Device (`firmware/`) | ESP-IDF 5.4 for the DIYMORE ES3C28P | Keeps display driver, touch, Wi-Fi, NTP clock, and NVS storage behind board-specific code. |

The shared screen accepts a local clock (`set_local_minutes`), a saved name
(`show_name`), touch input (`tap` → `Action::Pet` / `Action::Reload`), and
usage snapshots (`update_usage`). It starts as `emerald`. Renames save locally
on macOS and in NVS on the board; no sync is needed.

## reading providers safely

Emerald **never** extracts consumer OAuth tokens from Keychain or sends
synthetic prompts to undocumented HTTP endpoints. Every provider delegates
authentication to its own official local CLI with zero inference tokens spent:

| Provider | Official mechanism | Notes |
| --- | --- | --- |
| **Codex** (`internal/codex`) | `codex app-server` JSON-RPC over stdio (`initialize` → `account/read` → `account/rateLimits/read`) | Prefers `rateLimitsByLimitId["codex"]`; falls back to `rateLimits` only when compatible (`limitId` empty or `"codex"`). Never substitutes another product’s quota. |
| **Claude** (`internal/claude`) | `claude --print --input-format stream-json --output-format stream-json` control request (`initialize` → `get_usage` with `skipBehaviors: true`) | Runs with `--no-session-persistence`, `--strict-mcp-config`, `--tools ""`, and `disableAllHooks: true`; no user prompt is submitted. Extracts `five_hour` and `seven_day`. |
| **Antigravity** (`internal/antigravity`) | `agy usage --json` (`agy >= 1.5.22`) | Maps `Gemini Models` 5h/weekly to `primary`/`secondary` and preserves separate pools (e.g. `Claude/GPT`) in optional `extra`. Converts `remaining_fraction` to `usedPercent` and hides Unix-epoch resets. |

Each provider response is filtered through a strict allowlist (`internal/usage`)
before leaving the process. Raw payloads, `accountId`, emails, org UUIDs,
conversation IDs, and upsell text are discarded and never serialized or logged.

```json
{
  "version": 1,
  "observedAt": 1800000000,
  "source": "ok",
  "primary": { "usedPercent": 0, "windowDurationMins": 300, "resetsAt": null },
  "secondary": null
}
```

- Times are Unix seconds. Format reset dates in local time. Hide unknown
  durations and reset times; never infer a 5-hour or 7-day window.
- Missing windows render as `-`. Real `0%` is preserved. Invalid percentages
  and unsupported schema versions are rejected.
- On a provider failure, mark `source: "unavailable"`, preserve the last known
  reading and `observedAt` (or `null`s if none exists), and back off
  exponentially. Show `OFFLINE` on transport loss.
- Once a known `resetsAt` passes without a reading observed at or after the
  reset, hide the stale percentage (`...` / awaiting data).

## companion HTTP API & reload flow

`emerald serve` binds strictly to loopback (`127.0.0.1:8787` by default;
non-loopback bind addresses are rejected).

- `GET /v1/health` — liveness check (`{"status":"ok"}`).
- `GET /v1/usage` — returns the cached allowlisted bundle across all providers
  from memory without spawning provider CLIs or advancing `observedAt`.
- `POST /v1/refresh` — triggered by the on-screen touch Reload button (`↻`) or
  the `R` key; refreshes all providers in parallel and coalesces concurrent
  requests (singleflight) so rapid taps never spawn duplicate subprocesses.

Background refreshes run every 60 seconds (`--refresh 60s`). Displays poll
`GET /v1/usage` from a background thread (or FreeRTOS task on ESP32-S3) so
rendering and pet interactions stay responsive even while reloading or offline.

### opt-in LAN mode & macOS LaunchAgent

LAN access is opt-in (`emerald serve --lan`):

- Generate a 256-bit random device token (`emerald token init`, saved to
  `~/.config/emerald/device.token` with `0600` permissions). Rotate anytime
  with `emerald token rotate` to revoke paired devices.
- Non-loopback requests to `/v1/usage` and `/v1/refresh` must supply
  `Authorization: Bearer <token>`, verified in constant time
  (`crypto/subtle.ConstantTimeCompare`). Loopback (`127.0.0.1` / `::1`)
  requests from the local simulator continue working without friction (or pass
  `--require-auth-loopback` to enforce auth everywhere).
- Optional HTTPS is supported via `--tls-cert` and `--tls-key` (TLS 1.2+).
- `./scripts/install-launchagent [--lan]` installs the companion to
  `~/.local/bin/emerald` and registers a macOS LaunchAgent (`RunAtLoad`,
  `KeepAlive`) capturing the user’s `codex`, `claude`, and `agy` CLI paths.
- Only allowlisted usage JSON crosses Wi-Fi.

## verification

1. **Host checks (`./scripts/check`)**: `gofmt`, `go vet`, `go test -race ./...`
   across all companion packages (allowlist invariants, secret-stripping tests,
   stdio subprocess helpers, server caching/coalescing/backoff, loopback guard),
   `clang-format`, and C++ `display_defaults`.
2. **Headless simulator (`SDL_VIDEODRIVER=dummy ./scripts/simulator --test`)**:
   verifies idle animation, pet tap reaction, touch Reload button hit-testing,
   live JSON bundle parsing (real zero, missing window, passed reset, invalid
   version rejection), dynamic time-of-day sky transitions, and pet name
   validation without networking.
3. **Live macOS smoke check**: run `./scripts/simulator` against the real local
   `codex`, `claude`, and `agy` CLIs, verify `LIVE` readings, trigger `↻` / `R`
   reload, and cycle `T` across Dawn, Day, Sunset, and Night.
4. **Hardware checks (planned)**: repeat touch, reload, dynamic sky (with NTP),
   offline recovery, and TLS/token rejection on the DIYMORE ES3C28P.
