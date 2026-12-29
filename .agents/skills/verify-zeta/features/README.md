# Zeta verification map

This directory is the maintained source for verifying the user-facing behavior of Zeta. Read this index before driving the app, then use the matching feature file as the recipe.

## Baseline preconditions

- Launch Zeta on the local Android 17 emulator (`emulator-5554`, AVD from `ZETA_AVD` / `git config zeta.avd`) via `.agents/skills/verify-zeta/scripts/verify-zeta.sh launch`.
- Let `launch` build or reuse `com.dzshzx.zeta.dev`, bind an isolated loopback `sshd` + `fake-agy` remote host (`r-verify`, named `验证主机`), seed `$RUN_HOME/demo/` (`README.md`, `route.go`, `sales.csv`, `report.html`, `brief.pdf`, `bundle.zip`), seed two persisted `agystore` sessions (`Quarterly Plan Review` and `Deployment Checklist`), and install the default 2-turn `fake-agy` scenario (with a `> 12`-line, 2-hunk `route.go` diff).
- Run `.agents/skills/verify-zeta/scripts/verify-zeta.sh doctor` and require every line to report `[OK]` before the first drive and after any unexpected failure.
- Keep `ZETA_DEVICE=emu`. Never drive the physical phone (`ZETA_DEVICE=phone`) or release package (`com.dzshzx.zeta`) from these recipes.
- Never start a second session while `${XDG_RUNTIME_DIR:-/tmp}/zeta-verify-session.env` points to a live `sshd` process.

## Driving conventions

- Start every UI recipe from the baseline blank chat (`verify-zeta.sh reset`) unless its preconditions specify a custom scenario or `--main`.
- Prefer accessible names (`desc`/`text`, quoted verbatim in Chinese as rendered by the default `zh-Hans` locale) and dev `testTag` handles over pixel coordinates.
- Treat every command as literal. Keep quoted names, regexes, and flags unchanged.
- Send UTF-8/Chinese prompts with `verify-zeta.sh send` or `share` (uses `ACTION_SEND`), not `text` (Android `input text` is ASCII-only).
- Run host CLI verification through `verify-zeta.sh helper-cli --evidence <name> -- <args...>` so every invocation uses an isolated temporary `HOME`.
- Always run `verify-zeta.sh cleanup` at the end of a run (including after failed iterations). Cleanup removes processes, ports, and scratch files but never deletes `build/verify-zeta/<run-id>/`.

## Proof and skip reporting

- Capture both the user action and the resulting state, not only a final landing screen.
- UI proof uses `verify-zeta.sh capture <label> [must_match_regex...]`, which writes `<label>.png`, `<label>.nodes.json`, and an entry in `manifest.jsonl` under `build/verify-zeta/<run-id>/`.
- Chat mutation proof pairs UI capture with host-side `wait-turn` confirming `"kind":"turn_result"` in `$RUN_HOME/.cache/zeta-dev/hosts/*/out.jsonl`.
- CLI mutation proof pairs the mutating command's evidence file with a separate read-only view (`switch <tool> list --json`) in the same isolated `HOME`.
- Report any unreachable path with the exact attempted command and unmet prerequisite (e.g., Windows WebView2 host, real HyperOS phone, live Antigravity/Codex OAuth account).
- Do not report a skipped entry point as verified through a different path.

## Feature entry contract

Each feature file starts with an H1 title and one paragraph describing the user-visible behavior. It then uses exactly four H2 sections in this order.

1. `Sub-features` lists short IDs with one line for each behavior.
2. `How to get to it (user POV)` lists every user entry point.
3. `Driving it with verify-zeta` starts with `Preconditions:` and uses labeled bullets that pair each user action with an exact command and observable result.
4. `Gotchas` lists traps that can waste or invalidate a verification run.

Keep internal implementation details out of the map. Name only user paths, stable handles, required state, commands, and observable proof.

## Features

- [Chat conversation and work steps](./chat-conversation.md) covers starting a new chat, sending prompts, streaming replies, expanding work-timeline steps, in-chat search, and host log persistence.
- [Session management drawer](./session-management.md) covers opening the session drawer, verifying listed sessions, switching between conversations, searching sessions, and inspecting the host switcher.
- [Rich diffs, previews, and prompt sheets](./rich-diff-and-previews.md) covers single-file and multi-file diff navigation, remote file previews (CSV/HTML/PDF/ZIP), and tool permission / structured question sheets.
- [Settings, remote hosts, and CLI harness config](./settings-and-host-config.md) covers the settings hub, sub-pages, remote host detail settings, Antigravity/Codex harness sub-pages, and SSH key / host addition pages.
- [Host CLI (zeta-helper)](./helper-cli.md) covers isolated execution of `usage`, `switch` (list + relay add/remove persistence), `session-start` hook behavior, and `serve` install-dir guard + protocol v11 handshake.
