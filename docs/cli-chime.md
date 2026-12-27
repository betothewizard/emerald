# Per-turn CLI chimes

Launch `./scripts/menubar` on macOS. Select the CLIs you want and choose **Enable**, or **Skip** to leave settings alone. Right-click the notch or menu bar icon and choose **Integrations** to add or remove individual hooks later. Restart open CLI sessions if needed. In Codex, review and trust the hooks in `/hooks`.

emerald copies the helper and sound to `~/Library/Application Support/emerald/hooks/`. It adds start and stop hooks to selected user configs. Codex and Claude use `UserPromptSubmit` and `Interrupt`, Claude also uses `StopFailure`, and Antigravity uses `PreInvocation`. The first upgrade adds these events to previously enabled emerald integrations. A checkmark means the entry is present. Other apps sharing that config may also trigger the chime. Disable integrations before deleting emerald. The JSON below illustrates only the Stop entries. No manual edits are needed.

The helper uses macOS `/usr/bin/jq` to parse hook JSON in memory. Payloads can contain private messages. The filter forwards only provider, session ID, turn ID when present and state to the [local activity monitor](agent-signals.md). Choose **Sound Effects → Mac**, **ESP32**, or **Off**. With the app closed, the CLI helper uses `afplay` for Mac or sends an empty request to the local [board companion](../firmware/README.md#speaker) for ESP32. Missing dependencies skip playback. Remove the hook entry to uninstall.

## Codex CLI 0.178.0

emerald updates `$CODEX_HOME/hooks.json` (default `~/.codex/hooks.json`). Review the command in `/hooks`. Codex skips untrusted hooks. Avoid registering it again in TOML or a project hook. [Codex hook locations and trust](https://developers.openai.com/codex/hooks/#review-and-trust-hooks)

```json
{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"/absolute/path/to/chime codex"}]}]}}
```

Listen for [Stop](https://developers.openai.com/codex/hooks/#stop), skip continuations and return an empty JSON object on a matching event. Ignore Interrupt and SubagentStop. The alternative [notify](https://developers.openai.com/codex/config-advanced/#notifications) reports `agent-turn-complete`, but puts the payload in process arguments and can conflict with an existing notifier.

## Antigravity CLI 1.5.32

Verified the installed version with `agy --version`. Google documents [hook configuration](https://antigravity.google/docs/settings/) in `~/.gemini/config/hooks.json` or workspace `.agents/hooks.json`. The CLI ignores hooks in `settings.json`.

```json
{"emerald-chime":{"Stop":[{"type":"command","command":"/absolute/path/to/chime agy"}]}}
```

- Require `hookEventName == "Stop"` and equal, nonempty `conversationId` and `rootConversationId`. Subagents have a different conversation ID. Google documents the root field from CLI 1.5.22.
- For a conservative success signal, require `terminationReason == "NO_TOOL_CALL"`, empty or absent `error`, and `fullyIdle == true`. This skips errors, cancellations, exhausted budgets and other terminal reasons. It can miss a reply while background work continues.
- Skip `continuationActive == true` or `executionNum > 0` to suppress repeat attempts. Never emit a continue decision. [Google hook schema and Stop inputs](https://antigravity.google/docs/hooks/)

## Claude Code

emerald updates [user settings](https://code.claude.com/docs/en/hooks#configuration) at `~/.claude/settings.json` or inside `CLAUDE_CONFIG_DIR` if set in the app environment.

```json
{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"/absolute/path/to/chime claude"}]}]}}
```

- Require `hook_event_name == "Stop"` and `stop_hook_active == false`. The stdin payload also includes `session_id` and `last_assistant_message`. A session spans multiple turns.
- [Stop](https://code.claude.com/docs/en/hooks#stop) covers the main response. Ignore [SubagentStop](https://code.claude.com/docs/en/hooks#subagentstop). [StopFailure](https://code.claude.com/docs/en/hooks#stopfailure) and [Interrupt](https://code.claude.com/docs/en/hooks#interrupt) clear state silently. Avoid exit 2, block decisions and additional context, which can resume work.

The continuation flags describe a **previous** hook decision. Another hook can still extend the first stop, so these filters may chime early. Neither guarantees exactly one chime at final completion or proves the task succeeded. These are documented contracts, untested in live turns.
