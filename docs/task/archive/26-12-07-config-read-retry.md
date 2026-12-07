# 配置读取失败后的自动重试与恢复

目标：在设备上确认读取配置失败后的实际表现，并在中枢统一收口重试或恢复机制。

## 进度

- [x] 设备复现读取配置失败后的表现并统一收口重试逻辑（见「配置读取失败自动重试」）

## 配置读取失败自动重试

- **现状**：已在模拟器实机复现：将 Debian `~/.claude/settings.json` 临时设为非法 JSON 并重启测试版后，进入「本机（手机）设置页」（`HostSettingsScreen`），界面一直停留在「正在读取 Claude Code 的设置…」，没有任何失败原因说明或重试按钮，需退出并重进设置页才能再次触发读取。
- **做法**：
  - **中枢退避重试（`hub/claudecfg`）**：`ReadDefaults` 对瞬态错误按 300ms / 800ms 退避最多重试 2 次；遇到 `ctx.Err() != nil`、`coreapi.ErrNoResult`、`*hostlink.ReplyError`、`*sshlink.HostKeyChangedError`、`sshlink.ErrPassphraseMissing` 立即返回不重试；补充 `device_test.go` 单测并重跑 `hub/scripts/assets.sh`。
  - **Android**：`DeviceSettingsStore` 记录 `defaultsError` 并增加 `claudeDefaultsError` 与 `ensureClaudeDefaults`；`DefaultsGroupPending` 在存在 `defaultsError` 时改用 `ErrorRow` 展示失败原因和「重试」按钮，点击原地重读；`ChatScreen.SyncChatEntry` 回到前台（`RESUMED`）及 `ChatTopBar.AgentModelMenuBox` 展开模型菜单时按需调用 `ensureClaudeDefaults` 自动补读。补充 `ClaudeDefaultsTest` 与 `AppPagesTest` 单测。
  - **Windows**：`claudecfg/device.go` 抽出 `defaultsPendingRow`，`p.defaults == nil` 时出错改为展示 `widget.ErrorRow` 与「重试」按钮，加载中显示 `loadingRow`，不再把错误只拼在分组底部说明中；更新 `failures_test.go` 覆盖原地错误与重试恢复。
  - **iOS（仅写码并过 SwiftLint）**：`ClaudeConfigStore.refreshDefaults()` 开始即清空旧 `defaultsProblem` 并新增 `retryDefaults()`；`ClaudeConfigView` 与 `EffortView` 复用 `DefaultsPendingRow`，失败时显示 `TitledRow` 与「重试」按钮。
- **验收**：`scripts/format.sh --check`、`scripts/format.sh --lint`（含 SwiftLint `--strict`）、Go 单元测试（`hub/claudecfg`、`hub/claudecfg/cfgtest`、`hub/mobile`、`windows/internal/ui/claudecfg` 均加 `-race`）及 Android 单测（`ClaudeDefaultsTest`、`AppPagesTest`）全部通过；模拟器实机验收确认损坏 `settings.json` 时「本机设置页」原地显示具体解析报错与「重试」按钮，还原文件后点击重试无需离开页面即恢复正常默认值行；`tools/acceptance`（`local-chat`、`remote-host`）2 项全部通过。
