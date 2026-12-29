# Session management drawer

Session management lets a user open the left conversation drawer, see persisted conversations with their harness and optional status indicators, switch between conversations with full history reload, search conversations, inspect the host filter, and access session actions (new chat, settings, archives, background tasks, and row long-press/multi-select operations).

## Sub-features

- `session-drawer-open` opens the conversation list via the top-bar `历史对话` button or horizontal drag outside the left 24dp system-back edge yield zone.
- `session-list-visible` lists persisted `agystore` conversations with titles and dev `session_harness_<harness>` tags (plus `session_status_<activity>` only when a session has an active status).
- `session-switch` switches to a persisted conversation, closes the drawer, and restores message history from disk.
- `session-search` opens the drawer `搜索对话` capsule, filters sessions into `搜索结果`, and exits cleanly via `取消`.
- `session-host-switcher` opens the drawer host switcher showing `验证主机` (`全部设备` appears only when `> 1` remote host is configured).

## How to get to it (user POV)

- Tap the top-left `历史对话` button on the chat screen.
- Drag right across the chat screen starting outside the left 24dp system-back edge zone (on tablets/foldables `>= 840dp × >= 480dp`, the list is rendered as a collapsible permanent dual pane).
- Inside the drawer: tap `新对话` (top right), `设置` / `已归档 · {count}` (bottom right), `后台运行` (top card when tasks exist), or long-press any conversation row for `置顶`/`选择`/`归档`/`更多` (`重命名`/`删除`/`导出`).

## Driving it with verify-zeta

Preconditions:

- Session launched and `verify-zeta.sh doctor` exits `0`.
- Two persisted `agystore` sessions (`Quarterly Plan Review` and `Deployment Checklist`) are seeded under `$RUN_HOME/.gemini/antigravity-cli/brain/` by `verify-zeta.sh launch`.

- **Open drawer via top-bar button.** Reset to blank chat, tap `历史对话`, wait for both seeded sessions, and capture the drawer. Run:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh reset`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^历史对话$" 0`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^搜索对话$" 10`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "Quarterly Plan Review" 15`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture session-drawer "Quarterly Plan Review" "Deployment Checklist" "session_harness_agy"`
  - Both persisted conversations appear with `session_harness_agy` tags.
- **Inspect host switcher.** With the drawer confirmed open, tap `^验证主机$`, capture the switcher menu, and dismiss it. Run:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^验证主机$" 0`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture session-host-switcher "验证主机"`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh key KEYCODE_BACK`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^搜索对话$" 10`
  - The switcher opens for `验证主机` and dismisses back to the drawer.
- **Filter conversations via drawer search.** Tap `搜索对话`, type `Quarterly`, wait for `搜索结果`, capture, and tap `取消` to exit search cleanly. Run:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^搜索对话$" 0`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh text "Quarterly"`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "搜索结果" 10`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture session-search-quarterly "搜索结果" "Quarterly Plan Review"`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^取消$" 0`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "Deployment Checklist" 10`
  - Filtered results show `Quarterly Plan Review`, and `取消` restores the full drawer list.
- **Switch to persisted conversation.** Tap `Quarterly Plan Review` in the drawer and verify its message history loads from `agystore`. Run:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "Quarterly Plan Review" 1`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "Quarterly architecture plan verified from agystore\." 15`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture session-switched-quarterly "Quarterly architecture plan verified from agystore\."`
  - The drawer closes and the persisted conversation's history renders.
- **Drag-open drawer gesture.** Swipe right starting outside the left 24dp (`~78px` at 520 dpi) system-back yield band, verify the drawer opens, then close it. Run:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh swipe 200 1200 950 1200 240`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^搜索对话$" 10`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh key KEYCODE_BACK`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^历史对话$" 10`
  - The pushing drawer slides open and closes back to the chat screen.

## Gotchas

- `tools/fake-agy` runs in memory and does not write `~/.gemini/antigravity-cli/brain/<id>/` transcripts on disk, so previously created `fake-agy` chats are not listed by `agystore` after you open a new chat (only the currently open foreground chat is synthesized in the drawer). Use the seeded `agystore` sessions (`Quarterly Plan Review` and `Deployment Checklist`) to prove persisted listing, search, and history reload.
- Do not start a drawer-open swipe near `x=0..78` on the 520 dpi emulator: the left 24dp strip yields to Android's system back gesture (`SystemBackEdgeYield`), so start at `x >= 200`.
- On the single-host `r-verify` baseline, `全部设备` is omitted (only shown when `remoteHosts.size > 1`). Also note that blank chats show a separate `验证主机` switcher in the chat top bar — confirm the drawer is open (`^搜索对话$`) before tapping `^验证主机$`.
- The search field's `contentDescription` (`搜索对话`) is only present while the query is empty; use `tap-node "^取消$" 0` (rather than guessing how many `KEYCODE_BACK` presses dismiss IME vs search) to leave drawer search deterministically.
- On phone screens (`1220×2656`), the drawer pushes the chat pane right and shows a scrim whose accessible name is `关闭` (`key KEYCODE_BACK` or tapping `^关闭$` dismisses it).
- `session_status_<activity>` only renders when a session has an active status (`waiting`/`answering`/`background`/`unread`/`idle`), and `UiNodes` does not export `stateDescription` text.
