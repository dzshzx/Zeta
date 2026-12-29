# Settings, remote hosts, and CLI harness config

Settings and host config let a user inspect device preferences across four top-level groups, open remote host details and SSH key management, launch the built-in browser, and browse Antigravity and Codex harness configuration pages fetched live from the connected remote host.

## Sub-features

- `settings-home` displays the four top-level groups (`设备`, `手机与工具`, `通用`, `关于`) with live host status (`验证主机`).
- `settings-subpages` navigates across grouped sub-pages — `设备` (`添加远程设备`, `SSH 密钥`), `手机与工具` (`手机操作`, `浏览器`, `权限健康`), `通用` (`外观与主题`, `存储`, `备份与恢复`), and `关于` (`Update`, `许可证`, `开源许可`, `鸣谢`, `诊断与日志`).
- `host-settings` opens `验证主机` settings showing `命令行工具` (`新对话默认工具`, `Antigravity`, `Codex`), `这台设备` entries (`自动生成对话标题`, `下一句建议`, `思维链翻译`, `手机工具（zeta-phone-use）`, `手机快速操作（FastGUI）`, `跨对话互通（zeta-peers）`, `闲置超时`, `定时任务`, `通知触发`), and host connection details.
- `harness-config` opens `Antigravity` (or `Codex`) harness settings showing `账号与额度`, `新对话默认设置`, and `{tool} 配置` (`规则与指令`, `Skills`, `MCP 服务器`, `子代理`, plus `工具权限`/`Antigravity 高级设置`/`插件`/`Hook`/`Sidecar 服务`), and verifies sub-pages load from the isolated host without error.
- `settings-builtin-browser` launches `BrowserActivity` from `设置` → `浏览器` and returns cleanly.

## How to get to it (user POV)

- Tap the top-right `更多` menu on the chat screen and choose `设置`.
- Open the left `历史对话` drawer and tap the `设置` icon button at the bottom.
- From an empty no-host state, tap `连接远程设备` or `打开设置`.
- Jump directly to a settings sub-page via `com.dzshzx.zeta.extra.SETTINGS_PAGE` (all builds; notification deep links) or to a host screen via `com.dzshzx.zeta.extra.SETTINGS_HOST` (test builds only).

## Driving it with verify-zeta

Preconditions:

- Session launched and `verify-zeta.sh doctor` exits `0`.
- Active remote host `r-verify` (`验证主机`) is connected over SSH.

- **Open settings from chat More menu.** Reset to chat, tap `更多`, tap `设置`, and capture the settings home screen. Run:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh reset`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^更多$" 0`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^设置$" 5`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^设置$" 0`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^添加远程设备$" 15`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture settings-home "^设备$" "^添加远程设备$" "^SSH 密钥$" "验证主机"`
  - Settings home renders with `验证主机` connected under `设备`.
- **Inspect Appearance, SSH Keys, and built-in Browser.** Navigate to `外观与主题`, wait for target-page-only theme choices, capture and back out; then open `SSH 密钥`, wait for key-management content, capture and back out; then open `浏览器`, verify `BrowserActivity` renders, and back out:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^外观与主题$" 2`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "跟随系统|浅色|深色" 10`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture settings-appearance "^外观与主题$" "跟随系统|浅色|深色"`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh key KEYCODE_BACK`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh open-settings SshKeys`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "导入|公钥|指纹|SHA256" 10`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture settings-ssh-keys "^SSH 密钥$"`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh key KEYCODE_BACK`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^浏览器$" 2`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "https?://|输入网址|浏览器|刷新|后退|关闭" 15`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture settings-browser`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh key KEYCODE_BACK`
  - Each sub-page and `BrowserActivity` opens cleanly and returns to settings home.
- **Open remote host settings for `验证主机`.** Open `r-verify` host settings and capture the `命令行工具` and `这台设备` sections. Run:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh open-host-settings r-verify`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^新对话默认工具$" 15`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture host-settings "^命令行工具$" "^新对话默认工具$" "^Antigravity$" "^Codex$" "^这台设备$"`
  - Both `Antigravity` and `Codex` rows appear under `命令行工具`, followed by `这台设备` entries.
- **Open Antigravity harness configuration.** Tap the left-column `Antigravity` row (`--max-x 500` avoids the right-column dropdown value of `新对话默认工具`), wait for target-page-only `^账号与额度$`, capture the harness overview, then open `MCP 服务器`, wait for target-page-only empty/add state, capture, and unwind via the top-bar `返回` button:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node --max-x 500 "^Antigravity$" 1`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^账号与额度$" 15`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture harness-agy "^账号与额度$" "^规则与指令$" "^MCP 服务器$"`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^MCP 服务器$" 2`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^添加服务器$|暂无 MCP 服务器" 15`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture harness-agy-mcp "^MCP 服务器$" "^添加服务器$|暂无 MCP 服务器"`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^返回$" 0`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^账号与额度$" 10`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^返回$" 0`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^新对话默认工具$" 10`
  - The harness overview and MCP configuration sub-page load from the isolated host without showing a load-error placeholder.
- **Inspect FastGUI settings page.** From `验证主机` host settings, tap `^fastgui_entry$`, wait specifically for `^fastgui_enable_switch$` (confirming remote `coreSettings` finished loading), capture, and navigate back:
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^fastgui_entry$" 3`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^fastgui_enable_switch$" 15`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture host-fastgui "^fastgui_enable_switch$" "^fastgui_max_turns_field$"`
  - `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^返回$" 0`
  - FastGUI loads remote host settings and renders `fastgui_enable_switch` and `fastgui_max_turns_field` in default off state.

## Gotchas

- On `HostSettingsScreen`, the `新对话默认工具` dropdown renders its current value (`Antigravity`) on the right column (`x > 500`) above the `Antigravity` harness row on the left column (`x < 500`); always pass `--max-x 500` when tapping `^Antigravity$` so you open the harness screen instead of the dropdown.
- Prefer tapping the top-bar `^返回$` button (and waiting for a parent-page node) over rapid consecutive `KEYCODE_BACK` events on nested slide-in sub-pages.
- `BrowserActivity` (`设置` → `浏览器`) has `android:exported="false"` in `AndroidManifest.xml`, so it cannot be launched via raw `adb am start`; always open it by tapping `^浏览器$` from settings home.
- Do not wait on a label that also appears on the source list (e.g. `^外观与主题$`, `^SSH 密钥$`, `手机快速操作`) — wait on a target-page-only node (`跟随系统|浅色|深色`, `^账号与额度$`, `^fastgui_enable_switch$`) so slide-in transitions and remote `coreSettings` loads actually complete first.
- `SettingsSubPage.PermissionHealth` uses intent link string `"Permissions"` (`open-settings Permissions`).
- Do not enable real third-party API endpoints (Thinking Translate or FastGUI) with external URLs during verification; keep them disabled or pointed only at local mock servers.
- Do not modify `添加远程设备` to point at real production hosts during verification; `r-verify` is restored cleanly on `cleanup`.
