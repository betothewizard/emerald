# Agent activity on macOS

The companion combines T3 Code and [CLI events](cli-chime.md). The notch shows a running count or an amber waiting count. Each confirmed completion can chime while other agents continue. Cancelling a run or closing T3 never counts as success.

## T3 Code

**Integrations → T3 Code** is on by default. While the desktop app is open, emerald reads local run metadata once per second from `~/.t3/userdata/statev2.sqlite` or the equivalent under `T3CODE_HOME`. It uses a read-only connection and the [active run index](https://github.com/pingdotgg/t3code/blob/feb8f0253c521ba4ec920150109fbf9998592c00/apps/server/src/persistence/Migrations/OrchestrationV2/RecoveryIndexes.ts). Waiting includes pending input or approval on the same run. Archived, deleted and queued work is excluded. A very short run can fall between samples. T3's internal schema may change.

The expanded notch shows active T3 thread titles, newest run first. Titles stay in the Mac app and are excluded from the companion pipe. Terminal hooks supply no title, so those rows use the CLI name.

## Matching events

The Mac app sends run status and IDs through a private pipe. CLI helpers send metadata over a local Unix socket. The Go companion matches provider and native session, plus the native turn ID when available. T3 takes priority for overlapping activity. CLI completions wait an extra sample and recent matches expire after 15 seconds. Missing or incompatible IDs can result in duplicate chimes. Rapid turns sharing a session without a turn ID can be ambiguous. An orphaned CLI start expires after one hour.

Only counts and completion signals return to the Mac app. When ESP32 sound is selected, the Mac sends an empty POST to the private `~/.config/emerald/chime.sock` socket. A connected board waiting on `GET /v1/chime` receives only `done`. Thread titles, providers, session IDs, prompts and responses stay off the LAN. The usage API is unchanged.

## Standalone CLI research

**Default to unknown.** Without configuration, process presence can indicate that a CLI is open. An idle REPL, a pending approval and a running turn can all have a live process. Avoid command arguments, terminal buffers and session files. No common passive turn feed was established in this review.

## Opt-in command hooks

| CLI | Running evidence | Waiting evidence | Turn boundary |
| --- | --- | --- | --- |
| [Claude Code](https://code.claude.com/docs/en/hooks) | `UserPromptSubmit` starts a turn. Tool events refresh activity. | `PermissionRequest` signals a decision point. [Notification](https://code.claude.com/docs/en/hooks#notification) with `idle_prompt` is a conditional reminder about 60 seconds **after** a response. | `Stop` ends a response. Track `StopFailure` and `Interrupt` separately where supported. |
| [Codex CLI](https://developers.openai.com/codex/hooks/) | `UserPromptSubmit` starts a turn. `PostToolUse` indicates progress. | `PermissionRequest` precedes approval. Another hook may resolve it before the user sees anything. | `Stop` signals a response boundary. Separate `Interrupt` and ignore `SubagentStop` for parent completion. |
| [Google Antigravity CLI](https://antigravity.google/docs/hooks/) | `PreInvocation` fires per model call. A turn can contain several `PostInvocation` events. | No dedicated approval hook documented. Leave waiting unknown during silence. | Check `Stop.fullyIdle`. False means background work remains. True indicates quiescence, including background tasks. Errors can also end execution. |

Treat approval as tentative until progress resumes. Replace stale states with unknown. A stop can be followed by continuation and never proves the user's goal succeeded.

## Open-source precedents

- [Notchi’s Codex bridge](https://github.com/sk-ruban/notchi/blob/ae571bee713d2e3ec8ed5af5c3f95148e56fae09/notchi/notchi/Resources/notchi-codex-hook.sh#L18-L32) maps submit to processing and stop to waiting for the next prompt. Keep that distinct from pending approval. Its [attachment detection](https://github.com/sk-ruban/notchi/blob/ae571bee713d2e3ec8ed5af5c3f95148e56fae09/notchi/notchi/Resources/notchi-codex-hook.sh#L142-L199) reads prompts and transcript data, outside this scope.
- [Vibe Notch’s Claude installer](https://github.com/farouqaldori/vibe-notch/blob/10f1d240e2b4965c2e3c82a3a916458d0541b2be/ClaudeIsland/Services/Hooks/HookInstaller.swift#L174-L212) registers permission, parent stop and subagent stop separately and gates newer events by CLI version. Check installed capabilities before relying on failure signals.

Standalone CLI findings come from documentation and source review. No standalone hooks were installed or tested.
