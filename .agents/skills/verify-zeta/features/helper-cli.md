# Host CLI (zeta-helper)

Host CLI (`zeta-helper`) lets a user inspect local AI usage stats, list and configure tool accounts or relays (`agy` and `codex`), handle terminal `SessionStart` handoff hooks, and serve core protocol v13 connections over SSH — plus host/bridge utilities (`phone-wake`, `phone-use`/`zeta-phone-use`, `peers-mcp`/`zeta-peers`, `phone-mcp`, `file-asset`, `archive-entry`, `host-run`) — all testable on Linux inside an isolated temporary `HOME`.

## Sub-features

- `helper-usage-offline` prints valid version (`zeta-helper usage <ver>`) and offline usage status JSON without touching real `~/.gemini` or `~/.codex`.
- `helper-switch-list` prints valid JSON account/relay inventory for both `agy` and `codex` (`AllStatus`) in an empty isolated `HOME`.
- `helper-switch-relay-crud` adds a named relay, verifies persistence via a second read-only `switch codex list --json` call, and removes it cleanly.
- `helper-session-start` parses real harness hook payloads (`thread_id` for `codex`, `conversation_id` for `agy`), exits `0`, and keeps stdout clean for non-busy startup hooks.
- `helper-serve-guard-and-hello` rejects `serve` outside `<realpath(HOME/.cache)>/<ZETA_NAME>/bin` (`exit 1`), and emits `zeta_hello` (`protocol: 13`) when launched from that install directory.

## How to get to it (user POV)

- Run `zeta-helper usage [status|history|daily|prices|segments|sync|version|...] [flags]` in a Linux shell on the remote host.
- Run `zeta-helper switch [...]` in a Linux shell on the remote host.
- Configure `zeta-helper session-start` as an Antigravity or Codex `SessionStart` hook (reads JSON with `conversation_id`/`conversationId` or `thread_id`/`threadId` on stdin).
- Let Zeta desktop/Android launch `~/.cache/<ZETA_NAME>/bin/zeta-helper serve` over SSH (and run `zeta-helper phone-wake` / `phone-use` / `peers-mcp` where configured).

## Driving it with verify-zeta

Preconditions:

- Go toolchain installed (`go version` matches repo `go.mod`).
- No emulator session is required (works both standalone and inside an active `verify-zeta` session; if a session is active, evidence lands in `$EVIDENCE_DIR/cli/`, otherwise `build/verify-zeta/cli-<timestamp>/cli/`).

- **Usage version and offline status.** Run `.agents/skills/verify-zeta/scripts/verify-zeta.sh helper-cli --evidence usage-version -- usage version` and `.agents/skills/verify-zeta/scripts/verify-zeta.sh helper-cli --evidence usage-status -- usage status --offline`. Both exit `0`; `usage version` prints `zeta-helper usage ...` and `usage status --offline` prints valid JSON.
- **Account and relay listing in empty `HOME`.** Run `.agents/skills/verify-zeta/scripts/verify-zeta.sh helper-cli --evidence switch-list -- switch --json`. Exit code `0`; stdout is valid JSON containing top-level `"agy"` and `"codex"` objects.
- **Relay add, read-back persistence, and remove.** Create a disposable directory (`CLI_HOME=$(mktemp -d /tmp/zv-relay-XXXXXX)`), add a relay, read it back with a separate read-only `switch codex list --json` call, remove it, and delete `$CLI_HOME`:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh helper-cli --home "$CLI_HOME" --evidence switch-relay-add -- switch codex relay add demo-relay --url http://127.0.0.1:18080/v1 --key dummy-relay-value --model gpt-5 --json`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh helper-cli --home "$CLI_HOME" --evidence switch-relay-readback -- switch codex list --json`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh helper-cli --home "$CLI_HOME" --evidence switch-relay-remove -- switch codex relay remove demo-relay --json`
  - `rm -rf "$CLI_HOME"`
  - Add exits `0` (`"action":"relay_add"`), readback exits `0` and lists `demo-relay`, and remove exits `0` (`"action":"relay_remove"`).
- **SessionStart hook behavior (Codex & Antigravity payloads).** Pipe real harness payloads into `session-start` using `thread_id` (Codex) and `conversation_id` (Antigravity). Run:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh helper-cli --evidence session-start-codex --stdin '{"thread_id":"verify-codex-1","source":"startup"}' -- session-start`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh helper-cli --evidence session-start-agy --stdin '{"conversation_id":"verify-agy-1","source":"startup"}' -- session-start`
  - Both exit `0` and produce empty stdout (no hook output pollution on non-busy startup).
- **Serve install-dir guard (negative proof).** Run `serve` from outside `<HOME>/.cache/zeta-dev/bin`: `.agents/skills/verify-zeta/scripts/verify-zeta.sh helper-cli --evidence serve-guard-reject -- serve` (expect non-zero exit). Exit code is `1` and stderr reports `拒绝启动，请从 ... 运行 zeta-helper`.
- **Serve protocol v13 handshake (positive proof).** Run `serve` from `<HOME>/.cache/zeta-dev/bin` with empty 0-byte stdin (`--stdin ''`): `.agents/skills/verify-zeta/scripts/verify-zeta.sh helper-cli --from-install-dir --evidence serve-hello --stdin '' -- serve`. First (and only) line of stdout is JSON containing `"type":"zeta_hello"` and `"protocol":13`, and `helper-cli` reaps the spawned `core` daemon before exiting.

## Gotchas

- Always verify CLI behavior inside a temporary `HOME` (handled automatically by `verify-zeta.sh helper-cli`); never run mutating `switch` commands against the user's real `$HOME`.
- `session-start` ignores unknown keys like `session_id` and returns early as a no-op; always pass `thread_id`/`threadId` (Codex) or `conversation_id`/`conversationId` (Antigravity). When `source` is `""` or `"resume"` and Zeta reports the session is busy, `session-start` intentionally writes `injectSteps` (`agy`) or `systemMessage` (`codex`) JSON to stdout.
- `serve` and `core` enforce `checkInstallDir`: the executable's parent directory must equal `<realpath(HOME/.cache)>/<ZETA_NAME>/bin` (handled by `--from-install-dir`). Once `checkInstallDir` passes, `serve` exits `0` even if `dialCore` fails (reporting `"protocol":0` in `zeta_hello`).
- Unix socket paths (`$ZETA_CORE_DIR/core.sock`) are capped at 107 bytes; `verify-zeta.sh helper-cli` keeps `HOME` under `/tmp/zv-cli-XXXXXX/h` and sets short `ZETA_CORE_DIR` automatically.
- `zeta-helper switch` requires the `switch` subcommand before `<agy|codex>` (e.g., `switch codex relay add ...`), and `relay add|set` flags must be space-separated (`--url <v> --key <v> --model <v>`, not `--url=<v>`).
