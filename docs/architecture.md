# how emerald works

**Proposal for the first prototype.** The pet lives on the display. The Mac
teaches it one trick, reading Codex usage. If the Mac sleeps or Codex signs
out, you can still wake the pet, tap it and change its name.

## one pet, two displays

```text
sample file ───────────────────────────► Mac simulator ──► shared UI
                                              ▲
Codex app-server ──stdio──► Go companion ──loopback
                                 └─────Wi-Fi──► ESP32-S3 ─► shared UI
```

| Part | Responsibility | Why |
| --- | --- | --- |
| Mac companion | Go, standard library, one process per user | JSON, subprocesses and HTTP fit the standard library. A single binary keeps setup small. |
| Shared screen | C++ with LVGL 9, built with CMake | Both targets compile the same layout, animations, touch actions and offline rules. |
| Mac simulator | SDL window and mouse input | Try the actual screen with a sample file before installing Codex or buying a board. |
| Device | ESP-IDF for the DIYMORE ES3C28P | Keep display, touch, Wi-Fi and flash storage behind board-specific code. |

The shared screen accepts a clock, a saved name, input events and usage
snapshots. It starts as `emerald`. Save renames in a local file on macOS
and in NVS on the board. Each display owns its name. No sync is needed.

## getting a reading

The companion starts the user's [Codex app-server](https://developers.openai.com/codex/app-server/)
over stdio, completes initialization and requests `account/rateLimits/read`.
Prefer the `codex` entry in `rateLimitsByLimitId`. Fall back to `rateLimits`
only for a compatible Codex reading. Never substitute another product's quota.

Start with one refresh per minute while a display is active. Share the last
successful reading in memory across clients. Back off on failure. A successful
HTTP poll alone must never advance the reading timestamp.

Build a fresh response from an allowlist. This synthetic example shows a
real zero, a missing window and an unknown reset time.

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
  durations and reset times. Never infer a five-hour or weekly window.
- A missing window renders as a dash. Preserve zero. Reject invalid percentages
  and unsupported versions. Never send raw provider responses or log credentials.
- On a provider failure, mark the source `unavailable`. Keep the last reading
  and timestamp, or use nulls if none exists. Show offline on transport loss.
- Once a known reset passes, hide that percentage until a reading observed
  at or after the reset arrives. This takes precedence over cached values.
  The board needs a valid clock before making that decision.

## connecting safely

Sample mode reads a file directly. Live mode starts with a loopback-only
`GET /v1/usage` on the Mac. The simulator and board poll the same read-only
resource. The pet renders independently of network requests.

LAN access is opt-in. Before enabling it, pair the board over USB, pin the
Mac's TLS certificate and provision a random device token. Require both TLS
and a valid token for LAN reads. Allow revocation on the Mac and erase pairing
data on factory reset. Keep the Codex process on stdio. Only the filtered
usage response crosses Wi-Fi. Pairing and clock setup need a hardware trial.

## how we'll test it

1. Run the simulator from a fixture with networking disabled. Rename the pet,
   restart, and check the saved name. Advance a fake clock across a reset.
2. Feed the same fixtures through the Go encoder and the C++ reader. Cover
   missing data, zero, both windows, provider failure and reconnect. Check
   that an injected account ID never appears in the output.
3. Compare a live reading with Codex on the same Mac. Stop the companion
   and verify that the pet still responds while the screen shows offline.
4. On the board, repeat the touch and reset checks, reject an unpaired client
   and a changed certificate, then reconnect after Mac sleep.

The first implementation can stop after step 1. A desktop settings app,
additional providers and a plugin API can wait for a working pet.
