---
name: verify-zeta
description: "Drive and verify the real Zeta Android app (com.dzshzx.zeta.dev on the local Android 17 emulator with an isolated SSH + fake-agy host) and the zeta-helper host CLI. Use when proving user-facing UI flows, checking regressions against the feature map, or capturing screenshot + semantic-tree + host-log evidence."
---

# Verify Zeta

This skill drives the real Zeta application end to end and captures durable verification evidence. Read [features/README.md](./features/README.md) before driving a feature, then execute the matching recipe in `features/`.

## Surfaces

- **Primary (interactive UI + real SSH/hub stack):** Android debug build `com.dzshzx.zeta.dev` on the local Android 17 x86_64 emulator (`emulator-5554`, AVD from `ZETA_AVD` / `git config zeta.avd`, `1220×2656`, `520 dpi`), backed by embedded `zeta-hub` (`libzeta_hub.so`) connected over loopback SSH (`adb reverse`) to an isolated workstation `sshd` running real `zeta-helper` + deterministic `fake-agy`.
- **Secondary (host CLI):** `zeta-helper` (`usage`, `switch`, `session-start`, `serve`/`core`) driven directly on Linux inside a fresh disposable `HOME` via `scripts/verify-zeta.sh helper-cli`.
- **Other surfaces (outside this interactive harness; verify with their own prerequisites):**
  - **Windows desktop (`windows/`, Go + mygo):** Headless Go UI/layout tests run on Linux via `go test ./windows/...` (`uitest/tester` + `hub/hubtest`). Native `.exe` / WebView2 (`TestWebView2Preview`) requires cross-compiling on Linux (`GOOS=windows GOARCH=amd64 CGO_ENABLED=0 bash windows/installer/with-mygo.sh go test -c -tags webview2test -o preview.test.exe ./windows/internal/ui/chatpage`) and executing on a Windows host with WebView2.
  - **Physical HyperOS phone (`com.dzshzx.zeta`):** Confirmed HyperOS-only checks live in `docs/manual-checks.md`. Never run this skill against `ZETA_DEVICE=phone` or the release package, and never run `am force-stop com.dzshzx.zeta` (revokes system accessibility state).

## Isolation and Single-Instance Rule

Only one `com.dzshzx.zeta.dev` instance runs on `emulator-5554`. Concurrent driving corrupts the emulator display, `shared_prefs/zeta.xml`, and `files/hub/zeta.json`.

- **Coordinator owns all driving:** `scripts/verify-zeta.sh` acquires the exclusive `emu` lease via `tools/phone-lock` (as `ZETA_PHONE_OWNER=main`) and refuses to start a second session while an active session state file exists (`${XDG_RUNTIME_DIR:-/tmp}/zeta-verify-session.env`).
- **One long-lived UI session driven serially** across features; reset between journeys with `reset` rather than launching a second instance.
- **Short-lived CLI drives (`helper-cli`)** each run in their own fresh `/tmp/zv-cli-XXXXXX` `HOME` and never touch the user's `~/.gemini`, `~/.codex`, or `~/.config/zeta`.
- **Virtual display by default:** `launch` puts Zeta on an isolated background virtual display (`tools/vd start`, `phoneDisplay` routed there) per `AGENTS.md`. Pass `--main` only when verifying main-display-only interactions (real IME keyboard inset, system gestures) on the emulator.

## Launch

Start one verified, isolated Android + fake-host session from the repo root:

```bash
.agents/skills/verify-zeta/scripts/verify-zeta.sh launch
```

Options:
- `--no-build` — skip `:app:assembleDebug` and `tools/vd --build-only` when `app/build/outputs/apk/debug/app-debug.apk` is already fresh (still builds isolated `fake-agy` and `zeta-helper` into the session scratch dir).
- `--main` — launch on emulator display `0` instead of the background virtual display (for IME / gesture flows).
- `--clean-data` — wipe `com.dzshzx.zeta.dev` data (`pm clear`) on the emulator before bootstrapping to prove startup from an empty data directory.
- `--evidence-dir <dir>` — override the evidence directory (default: `build/verify-zeta/<run-id>`).

What `launch` does to reach a usable state (even from an empty data dir):
1. Refuses to double-drive if an existing `verify-zeta` session is live.
2. Acquires the `emu` lease (`tools/phone-lock emu`) and boots/verifies the emulator (`tools/emu start`).
3. Builds `:app:assembleDebug`, `tools/vd`, and isolated `fake-agy` + `zeta-helper` (`zeta-phone-use`) binaries into `/tmp/zv-<run-id>/`.
4. Installs `app-debug.apk` (`tools/install.sh --no-build`), grants `POST_NOTIFICATIONS`, starts the target display, ensures `shared_prefs/zeta.xml` exists, and points `phoneDisplay` at the virtual display.
5. Seeds `/tmp/zv-<run-id>/home/demo/` (`README.md`, `route.go`, `sales.csv`, `report.html`, `brief.pdf`, `bundle.zip`), two persisted `agystore` sessions (`Quarterly Plan Review` and `Deployment Checklist` under `.gemini/antigravity-cli/brain/`), and a default 2-turn `fake-agy` scenario (with a `> 12`-line, 2-hunk diff), starts loopback `sshd` on an ephemeral free port, and wires `adb reverse tcp:<port> tcp:<port>`.
6. Points `files/hub/zeta.json` at single host `r-verify` (`验证主机`), ensures Zeta generates `/data/user/0/com.dzshzx.zeta.dev/files/zeta_ssh.pub` if absent, authorizes it into the temporary `authorized_keys`, launches `MainActivity`, safely appends `com.dzshzx.zeta.dev/com.dzshzx.zeta.phone.ZetaAccessibilityService` to `enabled_accessibility_services` (preserving all other services), and opens a blank new chat.

**Ready signal:** `launch` exits `0` only after ALL four gates pass:
- `sshd.log` records `Accepted publickey` (SSH + `zeta-helper` connected)
- `ZetaAccessibilityService` is enabled and `UiNodes` broadcast returns valid JSON with non-empty nodes
- `com.dzshzx.zeta.dev` and its `libzeta_hub.so` child are alive
- The blank chat surface (`开始新对话` or composer input) is rendered; stdout prints `READY` with `RUN_ID`, `EVIDENCE_DIR`, `DISPLAY_ID`, `SSH_PORT`, `SSHD_PID`, and `APP_PID`.

If any step in `launch` fails, its `EXIT` trap tears down partial processes, ports, virtual displays, and leases before exiting non-zero.

**Teardown:** Always finish the run with:

```bash
.agents/skills/verify-zeta/scripts/verify-zeta.sh cleanup
```

## Doctor

Run the strictly read-only health check before the first drive and after any unexpected failure:

```bash
.agents/skills/verify-zeta/scripts/verify-zeta.sh doctor
```

`doctor` mutates nothing (no lease writes, no emulator boot, no app commands) and exits `0` only if every check prints `[OK]`:
1. Session state file exists and parses cleanly.
2. `emulator-5554` is online (`adb get-state == device`), `sys.boot_completed == 1`, and `adbd` runs as root (`id -u == 0`).
3. `${XDG_RUNTIME_DIR:-/tmp}/zeta-emu.lease` is held by `main` and unexpired.
4. Recorded `SSHD_PID` is alive with matching `/proc/<pid>/stat` start ticks and listens on `127.0.0.1:<SSH_PORT>`.
5. `adb reverse --list` contains `tcp:<SSH_PORT> tcp:<SSH_PORT>`.
6. Temporary `authorized_keys` is non-empty and `sshd.log` contains `Accepted publickey`.
7. `com.dzshzx.zeta.dev` PID and its `libzeta_hub.so` child PID are alive.
8. Installed `base.apk` sha256 matches the session's `APK_SHA256` (and current workspace `app-debug.apk` when present).
9. Target display exists (`0` in `--main` mode, or virtual display `DISPLAY_ID`).
10. `enabled_accessibility_services` includes `com.dzshzx.zeta.dev/com.dzshzx.zeta.phone.ZetaAccessibilityService` and `accessibility_enabled == 1`.
11. Live read-only `UiNodes` broadcast returns `result=0`, valid JSON, and `nodes.length > 0`.
12. `EVIDENCE_DIR` exists and is writable.

If `doctor` fails with a wedged UI on a healthy process, run `reset` and re-check `doctor`; if process/SSH/display checks fail, run `cleanup` and re-`launch`.

## Drive

Drive the running instance with `.agents/skills/verify-zeta/scripts/verify-zeta.sh`. Always prefer accessible names (`desc`/`text`) and dev `testTag` handles over raw pixel coordinates.

Core interaction commands:
- **Inspect UI tree:** `scripts/verify-zeta.sh nodes [--json] [regex]`
- **Wait for element:** `scripts/verify-zeta.sh wait-node <regex> [timeout_sec]`
- **Tap by tag/text/desc:** `scripts/verify-zeta.sh tap-node [--max-x <px>] <regex> [scroll_attempts]` (`--max-x 500` restricts matches to left-column labels when a right-column dropdown shows the same text)
- **Raw tap / swipe / key:** `scripts/verify-zeta.sh tap <x> <y>`, `swipe <x1> <y1> <x2> <y2> [ms]`, `key <KEYCODE>`
- **Enter text:**
  - UTF-8 / Chinese into composer via real Android Share intent: `scripts/verify-zeta.sh share "<text>"`
  - Send full chat message (share → dismiss `选择目标对话` if shown → tap `^发送$`): `scripts/verify-zeta.sh send "<text>"`
  - ASCII into focused field (e.g. search bar): `scripts/verify-zeta.sh text "<ascii>"`
- **Navigation shortcuts (real Activity intents):**
  - Blank new chat: `scripts/verify-zeta.sh new-chat`
  - Settings sub-page (`Appearance|Permissions|Phone|Diagnostics|Storage|Backup|RemoteHosts|SshKeys|License|OpenSource|Credits|Update`): `scripts/verify-zeta.sh open-settings <page>`
  - Host settings page: `scripts/verify-zeta.sh open-host-settings [r-verify]`
- **Deterministic fake-agy control:**
  - Load custom NDJSON scenario: `scripts/verify-zeta.sh set-scenario <path.jsonl>`
  - Switch to built-in `@scenario:<preset>` mode (`permission`, `elicitation_question`, `elicitation_form`, `subagent`, `all7`, etc.): `scripts/verify-zeta.sh set-scenario builtin`
  - Restore baseline 2-turn scenario: `scripts/verify-zeta.sh set-scenario default`
  - Mark turn timestamp before sending: `scripts/verify-zeta.sh mark-turn`
  - Wait for host-side `turn_result` in `out.jsonl`: `scripts/verify-zeta.sh wait-turn [turn_n] [timeout_sec]`
- **Inspect isolated remote host:** `scripts/verify-zeta.sh host-sh '<shell cmd>'`
- **Reset between features (without relaunching):** `scripts/verify-zeta.sh reset`
- **Drive host CLI in isolated temp `HOME`:** `scripts/verify-zeta.sh helper-cli [--evidence <name>] [--from-install-dir] [--stdin '<str>'] -- <zeta-helper args...>`

Existing repo regression harnesses (complementary, managed by `tools/`):
- Targeted Android instrumentation suite: `ZETA_PHONE_OWNER=<task> tools/acceptance --list` or `tools/devicetest <TestClass>`
- One-shot probe script (≤300s): `ZETA_PHONE_OWNER=<task> tools/phone-run [--no-build] <script.sh>`

## Evidence

All proof artifacts are written to `build/verify-zeta/<run-id>/` (gitignored under `build/`, never removed by `cleanup`).

Capture UI proof with:

```bash
.agents/skills/verify-zeta/scripts/verify-zeta.sh capture <label> [must_match_regex...]
```

Each `capture` saves:
- `build/verify-zeta/<run-id>/<label>.png` — full screen PNG from the active display
- `build/verify-zeta/<run-id>/<label>.nodes.json` — full semantic tree JSON (`display`, `width`, `height`, `nodes[]` with `tag`, `text`, `desc`, `bounds`, interaction flags)
- Appends a JSON line to `build/verify-zeta/<run-id>/manifest.jsonl` recording timestamp, label, display, node count, and asserted regexes.

Proof standards:
- **Real user path:** Drive visible buttons, drawers, menus, and real intents; never mutate internal state to fake UI results.
- **Action + resulting state:** Capture before/after or transition states (e.g., expanded timeline, switched diff tab, reopened conversation) — not just a landing screen.
- **Verify side effects:** For chat sends, prove host-side persistence via `wait-turn` (`out.jsonl` contains `turn_result`) in addition to the rendered reply. For `zeta-helper switch relay`, confirm persistence via a separate read-only `switch <tool> list --json` call in the same isolated `HOME`.
- **CLI proof:** Always pass `--evidence <name>` to `helper-cli` so command, exit code, stdout, and stderr are saved in `build/verify-zeta/<run-id>/cli/<name>.txt`.
- **Production mock boundary only:** Only the upstream LLM CLI (`ZETA_AGY_BIN`) is replaced by `tools/fake-agy`. Compose UI, `zeta-hub`, Android Keystore SSH, OpenSSH `sshd`, and `zeta-helper` all run real production code.

## Cleanup

Tear down the active session once all drives and re-proofs finish (and after any failed iteration):

```bash
.agents/skills/verify-zeta/scripts/verify-zeta.sh cleanup
```

What `cleanup` does:
1. Saves any crash log for `com.dzshzx.zeta.dev` from the run into `<EVIDENCE_DIR>/crash.txt` (omitted if empty).
2. Restores backed-up drafts, runs `tools/vd stop` (destroys virtual display, force-stops `com.dzshzx.zeta.dev`, revokes its notification listener, clears its recents entries, and restores `shared_prefs/zeta.xml` and `files/hub/zeta.json`), and removes `adb reverse --remove tcp:<SSH_PORT>` first so the app cannot reconnect or respawn `core`.
3. Stops ONLY the `sshd` process started by this run (verified by recorded `SSHD_PID` + `/proc/<pid>/stat` start ticks) and reaps detached fixture daemons (`zeta-helper core`, `host-run`, `fake-agy`) via `core.lock`, `hosts/*/meta.json`, and exact `/proc/<pid>/exe` prefix inside `/tmp/zv-<run-id>/` (never kills by generic process name).
4. Releases the `emu` lease and emulator hold (`tools/phone-lock --release`).
5. Removes scratch directory `/tmp/zv-<run-id>` and session state file `${XDG_RUNTIME_DIR:-/tmp}/zeta-verify-session.env`.
6. **Preserves `<EVIDENCE_DIR>` (`build/verify-zeta/<run-id>/`) intact** and prints its path and surviving file count.

After `cleanup`, verify `<EVIDENCE_DIR>` still contains the captured `.png`, `.nodes.json`, `manifest.jsonl`, and `cli/*.txt` files.

## Helpers

| Helper | Purpose | Example invocation |
|---|---|---|
| `.agents/skills/verify-zeta/scripts/verify-zeta.sh` | Executable Bash driver for launch, doctor, UI actions, evidence capture, isolated `zeta-helper` CLI execution, and cleanup | `.agents/skills/verify-zeta/scripts/verify-zeta.sh launch` |
| | Health check (read-only) | `.agents/skills/verify-zeta/scripts/verify-zeta.sh doctor` |
| | Inspect or tap semantic UI nodes | `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^历史对话$"` |
| | Send message & wait for host log proof | `.agents/skills/verify-zeta/scripts/verify-zeta.sh send "hello" && .agents/skills/verify-zeta/scripts/verify-zeta.sh wait-turn 1 30` |
| | Capture PNG + semantic JSON + regex assertions | `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture chat-reply "验证主机|开始新对话"` |
| | Run `zeta-helper` CLI in isolated temp `HOME` | `.agents/skills/verify-zeta/scripts/verify-zeta.sh helper-cli --evidence usage-status -- usage status --offline` |
| | Tear down session while keeping evidence | `.agents/skills/verify-zeta/scripts/verify-zeta.sh cleanup` |

## Feature Map

Start at [features/README.md](./features/README.md) for baseline preconditions, driving conventions, and the maintained index of user-facing feature recipes.
