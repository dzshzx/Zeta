# Rich diffs, previews, and prompt sheets

Rich diffs, previews, and prompt sheets let a user inspect single-file and multi-file code edits with hunk navigation, preview remote CSV/HTML/PDF/ZIP files linked from an assistant answer, and approve or answer interactive tool permission and structured question sheets.

## Sub-features

- `diff-single-view` opens a single-file diff (`> 12` lines triggers `查看完整 Diff`) and verifies `diff_single_page` plus hunk jumping (`diff_jump_bar`, `diff_next_hunk`).
- `diff-multi-switch` opens a multi-file diff via `diff_multi_summary`, switches file tabs (`diff_file_tab_N`), and jumps hunks via `diff_next_hunk`.
- `preview-remote-files` opens CSV, HTML, PDF, and ZIP links hosted on the isolated remote workspace (`sales.csv`, `report.html`, `brief.pdf`, `bundle.zip`).
- `prompt-permission` renders an interactive tool permission bottom sheet (`@scenario:permission`, title `允许这次操作？`) and resumes the turn upon choosing `Allow once`.
- `prompt-question` renders a structured question sheet (`@scenario:elicitation_question`, translated to `QuestionSheet` with title `请选择` and `确定` button) and delivers the selected answer.

## How to get to it (user POV)

- Expand a work-timeline group, expand an edit step (`编辑 <file>`), and tap `查看完整 Diff` (rendered when the diff exceeds 12 lines), or tap the multi-file summary row (`查看全部改动（N 个文件）`) when a work group edits `>= 2` files.
- Tap a `file://` link for a remote CSV, HTML, PDF, or ZIP file inside an assistant message.
- Interact with the bottom prompt sheet (`允许这次操作？` / `请选择` / `{server} 需要你填写信息`) that appears automatically when the remote CLI requests approval or input.

## Driving it with verify-zeta

Preconditions:

- Session launched and `verify-zeta.sh doctor` exits `0`.
- Seeded demo files exist in `$RUN_HOME/demo/` (`sales.csv`, `report.html`, `brief.pdf`, `bundle.zip`, `route.go`) and default Turn One includes a `> 12`-line, 2-hunk `route.go` diff.

- **Single-file full diff and hunk jump.** Reset to default scenario, send Turn One, expand the work group and `编辑 route.go`, tap `查看完整 Diff`, verify `diff_single_page` and `diff_jump_bar`, advance hunk via `diff_next_hunk`, capture, and return. Run:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh reset`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh mark-turn && .agents/skills/verify-zeta/scripts/verify-zeta.sh send "inspect single diff" && .agents/skills/verify-zeta/scripts/verify-zeta.sh wait-turn 1 30`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "Verification reply from fake-agy" 20`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "思考.*调用" 1`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "编辑 route\.go" 10`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "编辑 route\.go" 1`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^查看完整 Diff$" 10`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^查看完整 Diff$" 1`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^diff_single_page$" 15`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^diff_next_hunk$" 0`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture diff-single "^diff_single_page$" "^diff_jump_bar$"`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh key KEYCODE_BACK`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "思考.*调用" 1`
  - The full-screen single-file diff opens (`diff_single_page` + `diff_jump_bar`), advances hunks, and returns cleanly to the chat.
- **Remote file previews (CSV, HTML, PDF, ZIP).** From Turn One's reply, open each of the four remote preview links, assert its top-bar filename, capture, press back, and wait for the chat link list before the next tap:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^CSV Preview$" 2 && .agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "sales\.csv" 15 && .agents/skills/verify-zeta/scripts/verify-zeta.sh capture preview-csv "sales\.csv" && .agents/skills/verify-zeta/scripts/verify-zeta.sh key KEYCODE_BACK && .agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^HTML Preview$" 10`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^HTML Preview$" 2 && .agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "report\.html" 15 && .agents/skills/verify-zeta/scripts/verify-zeta.sh capture preview-html "report\.html" && .agents/skills/verify-zeta/scripts/verify-zeta.sh key KEYCODE_BACK && .agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^PDF Preview$" 10`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^PDF Preview$" 2 && .agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "brief\.pdf" 15 && .agents/skills/verify-zeta/scripts/verify-zeta.sh capture preview-pdf "brief\.pdf" && .agents/skills/verify-zeta/scripts/verify-zeta.sh key KEYCODE_BACK && .agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^ZIP Preview$" 10`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^ZIP Preview$" 2 && .agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "bundle\.zip" 15 && .agents/skills/verify-zeta/scripts/verify-zeta.sh capture preview-zip "bundle\.zip" && .agents/skills/verify-zeta/scripts/verify-zeta.sh key KEYCODE_BACK && .agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^更多$" 10`
  - Each preview page loads its remote file from `r-verify` without error and returns cleanly.
- **Interactive tool permission sheet.** Switch `fake-agy` to built-in preset mode, open a new chat, trigger `@scenario:permission`, capture the 5-option sheet, tap `Allow once`, and confirm turn completion:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh set-scenario builtin`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh new-chat`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh mark-turn && .agents/skills/verify-zeta/scripts/verify-zeta.sh send "@scenario:permission"`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "允许这次操作？" 20`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture prompt-permission "允许这次操作？" "^Allow once$"`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^Allow once$" 0`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-turn 1 30`
  - The permission sheet blocks until `Allow once` is tapped, then the turn finishes on the host.
- **Interactive structured question sheet.** Open a new chat, trigger `@scenario:elicitation_question`, capture `QuestionSheet`, pick `Fast`, confirm with `确定`, and verify turn completion:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh new-chat`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh mark-turn && .agents/skills/verify-zeta/scripts/verify-zeta.sh send "@scenario:elicitation_question"`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^Fast$" 20`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture prompt-question "请选择|Choose strategy" "^Fast$" "^确定$"`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^Fast$" 0`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^确定$" 0`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-turn 1 30`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh reset`
  - Selecting `Fast` and tapping `确定` delivers the answer back to `fake-agy` and completes the turn.
- **Multi-file diff switching (dedicated probe).** For 3-file / multi-hunk diff tab & `diff_jump_bar` coverage (`diff_multi_summary`, `diff_file_tab_0..2`, `diff_next_hunk`), release the `verify-zeta` session (`cleanup`) first and run `ZETA_UI_CAPTURE_SCOPE=diff ZETA_PHONE_OWNER=main tools/phone-run --no-build tools/phone-probes/ui-capture.sh`.

## Gotchas

- `FileChangeCard` only shows `查看完整 Diff` when `diff.lineCount > 12` (`PREVIEW_MAX`). Tapping the file path bar (`route.go`) opens the remote file viewer instead of `DiffPreviewPage`.
- `@scenario:elicitation_question` is translated by `agybridge` into `ask_question` (`QuestionSheet`), whose confirm button is `确定` (`Strings.composerOk()`), not `提交` (`提交` belongs to generic MCP forms like `@scenario:elicitation_form`).
- `@scenario:permission` sends 5 options, so `PromptSheet` renders `PermissionOptionsCard` with verbatim backend option names (`Allow once`, `Allow for session`, etc.); there is no `本次允许` label.
- Built-in presets (`@scenario:*`) only activate when `scenario.jsonl` is absent (`verify-zeta.sh set-scenario builtin`); always run `verify-zeta.sh reset` afterward to restore the default scenario.
- CSV/HTML/PDF/ZIP preview pages have no Compose `testTag`s, and WebView/PDF inner canvases may not expose inner text to `UiNodes`; assert the top-bar filename (`sales.csv`, `report.html`, `brief.pdf`, `bundle.zip`) in `nodes.json` and visually inspect the captured `.png`.
- Do not run `tools/phone-run` while a `verify-zeta.sh` session holds the `emu` lease; `cleanup` first.
