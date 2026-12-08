# 三大 Agent 适配与设置页遗漏补齐

目标：补齐 Claude Code、Antigravity 与 Codex 在能力表、配置页、账号邮箱与原生扩展功能上的已核实适配遗漏（`claude 2.1.339`、`agy 1.5.25`、`codex-cli 0.174.0`）。Codex 的 `approvals_reviewer` 与权限分离由 `docs/task/26-12-07-codex-fixes.md` 跟踪，钩子保存数据安全与并发锁由 `docs/task/26-12-07-hooks-save-safety.md` 跟踪，不在此重复。

## 进度

- [x] 三端接通 Claude Code 插件与钩子管理页（见「Claude Code 插件与钩子页接线」）
- [x] 三端接入 Claude Code 权限扩展与自动整理记忆（见「Claude Code 权限扩展与自动整理记忆」）
- [x] 修复 Antigravity 与 Codex 账号行未显示邮箱的问题（见「Antigravity 与 Codex 账号邮箱显示」）
- [x] 补齐 Codex 会话分支能力位与 Subagent TOML 适配（见「Codex 会话分支与 Subagent 格式」）
- [x] 补齐 Codex 0.174.0 原生插件、钩子、自动压缩阈值与 Skills 启停（见「Codex 原生配置与扩展能力」）

## Claude Code 插件与钩子页接线

- **现状**：`helper/claudecfg/claudehooks.go`（覆盖 25 种事件，读写用户与项目级 `settings.json`，仅支持通过 `name="*"` 切换全局 `disableAllHooks`）与 `helper/claudecfg/claudeplugins.go`（调用 `claude plugin` 列表/启停/安装/卸载/更新）均已实现并接入 `helper/internal/configrpc/config.go`，但 `helper/harnessdef/harnessdef.go` 中 `claude.Caps().Pages` 未声明插件与钩子页，`helper/harnessdef/info.go` 也未填 `Hooks` / `ProjectHooks` 路径。界面层存在三处缺口：Android 的 `app/src/main/kotlin/com/dzshzx/zeta/ui/setup/AgyHooksScreen.kt` 与 `AgyPluginsScreen.kt` 写死了 `rememberAgyConfigClient`，未按当前 `harness` 建客户端；Android、Windows（`windows/internal/ui/claudecfg/hooks.go`）与 iOS（`ios/Zeta/Views/ClaudeConfig/HooksView.swift`）三端钩子页均硬编码 Antigravity 的 6 种事件且按单条钩子展示启停开关，直接对 Claude Code 放开会导致单条开关报错且事件列表不匹配。
- **做法**：
  - 在 `sessionproto.HarnessInfo` / `HarnessCaps` 补充按工具下发的钩子事件清单与钩子开关粒度（单条 vs 全局），`claude.Caps().Pages` 启用插件与钩子页，`claudeInfo.Files` 补全 `~/.claude/settings.json` 与 `.claude/settings.json`。
  - Android 钩子页与插件页改按 `harness` 构造配置客户端，三端钩子页改按能力表渲染事件选项；对仅支持全局开关的 Claude Code 改为顶部统一开关（调用 `name="*"` 写 `disableAllHooks`），隐藏单条启停开关。
- **验收**：三端切至 Claude Code 标签均可打开「插件」与「钩子」页，列出真实插件与钩子并完成增删改、插件启停与全局钩子开关，不误读写 Antigravity 配置；`helper/harnessdef`、`helper/claudecfg` 及三端对应单测通过。

## Claude Code 权限扩展与自动整理记忆

- **现状**：`helper/claudecfg/permissions.go`、`helper/claudecfg/memory.go` 与 `helper/internal/configrpc/config.go` 已支持读写 `autoMode` 规则集（`allow` / `environment` / `hard_deny` / `soft_deny`）、`permissions.additionalDirectories`、`permissions.disableBypassPermissionsMode` 与 `autoDreamEnabled`，并已通过视图与 RPC 透出，但 Android、Windows、iOS 三端设置界面尚未接入展示和编辑入口。
- **做法**：
  - 在三端「工具权限」页针对透出对应字段的工具补充 `autoMode` 四组规则、额外工作目录列表与禁用跳过权限模式的展示和编辑入口。
  - 在「记忆」页针对支持自动记忆的工具补充「自动整理记忆（`autoDreamEnabled`）」开关。
- **验收**：三端可正确读取、编辑并保存上述四项设置，写回 `~/.claude/settings.json` 时保留无关字段与原顺序；覆盖读取与写回的单测通过。

## Antigravity 与 Codex 账号邮箱显示

- **现状**：
  - **Antigravity**：`~/.gemini/antigravity-cli/antigravity-oauth-token` 包含 `id_token_email`，`helper/accounts/agy/agy.go` 的 `parseAgyCred` 仅将其赋给 `AccountID`；`helper/accounts/slotstore/store.go` 的 `CredInfo` 缺少 `Email` 字段，且 `agy.SaveCurrentPlan` 传空邮箱，导致账号列表与主机页摘要始终回退显示「已登录」。
  - **Codex**：单账号未建槽位时（`state.json` 中 `current` 为空），`slotstore.Store.buildAccountList` 的无槽位分支不带邮箱，`applyEmailMeta` 遇到 `cur.Current == ""` 也直接跳过写入；`helper/codexbridge/bridge.go` 对话内查额度调用 `helper/accounts/codex/quota.go` 的 `FormatUsageFromRaw` 时未调用 `SaveCurrentMeta`；且 `parseCodexCred` 未从 `~/.codex/auth.json` 的 `tokens.id_token` 提取邮箱。
- **做法**：
  - `slotstore.CredInfo` 增加 `Email` 字段：`parseAgyCred` 直接填入 `id_token_email`，`parseCodexCred` 从 `auth.json` 的 `tokens.id_token` JWT payload 只读解析 `email`（不保留、不输出任何令牌原文）。
  - `buildAccountList` 无槽位分支优先回填 `CredInfo.Email` 与按稳定身份键持久化的邮箱元数据；`SaveCurrentMeta` 支持在无槽位单账号状态下按身份键保存邮箱；`codexbridge` 走 `FormatUsageFromRaw` 时同步回写邮箱与套餐元数据。
- **验收**：单账号与多账号切换场景下，Antigravity 与 Codex 在主机设置页与账号页均显示真实邮箱；单测覆盖无槽位单账号、多槽位切换、JWT payload 解析与对话内额度查询路径。

## Codex 会话分支与 Subagent 格式

- **现状**：
  - `helper/harnessdef/harnessdef.go`（`LaunchArgs`）与 `helper/codexbridge/bridge.go`（`thread/fork`）已实现 Codex 会话分支，但 `codex.Caps()` 漏标 `Fork: true`，导致 `helper/conv/fork.go` 与 `helper/conv/rounds.go` 将 Codex 会话判定为不可分支。
  - `codex-cli 0.174.0` 的自定义子代理存放在 `~/.codex/agents/` 与项目 `.codex/agents/` 下，格式为 `.toml`（字段含 `name`、`description`、`model`、`model_reasoning_effort`、`sandbox_mode`、`developer_instructions`）；`helper/claudecfg/agents.go` 写死仅扫描 `.md` 并按 Markdown frontmatter 读写，且 `codexSpec` 的 `workspaceAgentsRel` 为空，导致 Codex Subagent 页读不到真实子代理且新建会写出 Codex 无法识别的 `.md` 文件。
- **做法**：
  - 在 `helper/harnessdef/harnessdef.go` 为 `codex.Caps()` 补上 `Fork: true`，并补充 `harnessdef_test.go` 与会话分支测试。
  - 在 `helper/claudecfg` 按 `harnessPaths` 为 Codex 增加 `.toml` 子代理读写适配（映射 `name` / `description` / `model` / `model_reasoning_effort` / `developer_instructions`，保留 `sandbox_mode` 等其余 TOML 键），并配置项目级 `.codex/agents` 只读扫描。
- **验收**：Codex 对话可从末尾正常分支出新会话；Subagent 页能正确列出、编辑、新建 `~/.codex/agents/*.toml` 并只读列出项目 `.codex/agents/*.toml`，未知 TOML 字段保存后无损保留。

## Codex 原生配置与扩展能力

- **现状**：`codex-cli 0.174.0` 已稳定提供以下配置与协议能力，但 Zeta 尚未适配：
  1. 插件管理（`plugins` 已 stable，支持 `codex plugin list --json` / `add` / `remove` 与 `plugin/*` RPC）。
  2. 钩子管理（`hooks` 已 stable，`config.toml` 的 `[[hooks.*]]` 与 `hooks/list` RPC，共 14 种事件）。
  3. 自动压缩阈值（`config.toml` 的 `model_auto_compact_token_limit` 与 `model_auto_compact_token_limit_scope`），当前仅接了 `model_context_window`。
  4. Skills 启停（`skills/config/write` RPC 及对应配置），当前 `codex.Caps().SkillToggle` 为假。
  注：`codex` 协议的 `thread/revert` 仅截断持久化历史、不回滚本地文件，不等价于包含代码还原的完整 `Caps.Rewind`，暂不纳入本任务。
- **做法**：
  - 在 `helper/claudecfg` 依次补齐 Codex 的插件命令封装、TOML 钩子读写（支持 14 种事件）、`model_auto_compact_token_limit` 配置读写与 Skills 启停适配。
  - 在 `helper/harnessdef` 为 Codex 开启对应能力位与配置页入口，三端按能力表自动展示并复用统一配置页。
- **验收**：使用临时 `HOME` 与单元测试覆盖 Codex 插件、钩子、自动压缩阈值与 Skills 启停读写，写回 `~/.codex/config.toml` 不破坏其余节；三端 Codex 设置页可正常展示与操作。
