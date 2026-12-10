# Zeta 开发约束

默认分支为 `master`。Go 核心非显性约束见 `docs/core.md`（RPC 方法与类型以 `helper/coreapi/`、`helper/corehandlers.go` 为准）。维护者本机环境信息不入库，记录在主工作区未跟踪的 `CLAUDE.local.md`（worktree 中取 `git rev-parse --path-format=absolute --git-common-dir` 的上级目录）。

## 架构与产品红线（变动前先征得确认）

- 跨端逻辑进 Go 核心与中枢（`helper/`、`client/`、`hub/`），各端（`app/`、`windows/`）只写原生界面与平台能力。
- Zeta 按 Apache-2.0 授权（`LICENSE`、`NOTICE`）。拷进仓里的第三方代码只收宽松许可证（Apache、MIT、BSD 等），登记在 `core/about/ThirdParty.kt` 的 `BUNDLED`；GPL 等 copyleft 项目（如 Eta）只参考设计与做法，不拷代码，也不照着逐行翻译。
- 不引入 Web UI，不自建终端或模型客户端；工具配置按 `harness` 直接读写真实配置文件（`~/.claude`、`~/.gemini`、`~/.codex`、`AGENTS.md`）。
- 正式版仅发版时递增 `patch`，版本号保持 `0.x.x`；递增 `minor` 须维护者确认。
- 改动 `hub/` 或 `windows/` 前先执行 `hub/scripts/assets.sh` 生成内嵌资源。

## 本机配置（`tools/config.sh`）

| 环境变量 | git config | 用途 | 默认值 |
|---|---|---|---|
| `ZETA_PHONE_SSH` | `zeta.phoneSsh` | 连接手机 Debian 的 SSH 别名 | 无（用到时缺失报错） |
| `ZETA_AVD` | `zeta.avd` | `tools/emu` 启动的模拟器 | 本机唯一 AVD |
| `ZETA_EMU_DISPLAY` | `zeta.emuDisplay` | 模拟器使用的 X 显示 | 无窗口（`-no-window`） |
| `ZETA_LINUX_USER` | `zeta.linuxUser` | 设备 Debian 内的用户名 | `zeta` |
| `LATENCY_ALIAS` | `zeta.latencyAlias` | `remote-latency.sh` 测速用的 SSH 别名 | 无 |

## 构建、检查与测试

- **合入前检查**：`bash scripts/check.sh`（检查项与 `ZETA_GATE_FULL=1` 全量模式见脚本开头注释；在 `agy` 中用 `setsid -w env -u LINES -u COLUMNS <命令> </dev/null` 脱离 PTY）。
- **Go 测试缓存**：通过子进程读取本仓文件时，必须在测试进程内主动读一次（参考 `client/testinput`），防止缓存误判通过。
- **测试分层**：见 `docs/testing.md`「测试分层」；手机仅用于维护者要求的测量（`tools/phone-probes/` 加 `ZETA_DEVICE=phone`）。
- **设备占用锁**：统一经 `ZETA_PHONE_OWNER=<任务名> tools/devicetest [类名…]` 或 `tools/phone-run <脚本>` 排队取锁，子代理按此排队执行。细则见 `docs/testing.md`。
- **正式版与 R8**：修改 `proguard-rules.pro`、反射/服务入口或升级依赖前，先跑 `ZETA_R8=1 tools/phone-run tools/phone-probes/smoke.sh`（装过 R8 测试版后须装回普通测试版）。**禁止对正式版执行 `am force-stop`**（会清除系统无障碍服务启用状态）。
- **签名**：签名不匹配时严禁卸载重装（会清空用户设置）；签名方式见 `docs/release.md`。

## 合入与发版

- `TODO.md` 是待办看板，登记、删除与 `docs/task/` 建档规则见其开头。
- 合入主分支用 `wt land`；涉及设备行为的改动按 `docs/testing.md`「完工标准」跑 `tools/acceptance` 并汇报命中的手动验项。
- 发版由维护者发起：`~/workspace/fleet-state/tools/rollout/rollout release Zeta`（流程与选项见 `docs/release.md`）。

## 操作规范

- 用户授权后可在 KernelSU 管理器中授予 root 权限。
- 修改 `settings put secure enabled_accessibility_services` 时先读出现有列表，仅在末尾追加 Zeta，保留其他应用的无障碍服务。
- 手机界面测试优先在后台虚拟屏进行，占用主屏前台需用户要求或经用户同意；只读信息优先查文件或 `dumpsys`。
- 验证 CLI 行为一律使用临时 `HOME`，保持用户真实的 `~/.claude` 与 `~/.gemini` 原样；日志与输出只检查键名或状态，保持 MCP 令牌脱敏。
- 操作系统服务优先使用具名的 `cmd` 或 `dumpsys` 子命令；确需 `service call` 时先核对当前系统的交易号（例如 `service call notification 1` 会清空全部用户通知）。

## 易错点

- `/workspace` 挂载自 `/data/local/zeta/workspace`，正式版与测试版共用，重装环境不动它；从 Android 侧移入 `/workspace` 的文件须保持 `system_data_file` SELinux 标签。
- 应用进程无法直接给 `su` 子进程发信号（uid 不同），必须通过 root 结束（`RootExec.kill`）。
- Compose 在界面退到后台后仍会重组，流式高频状态须通过 `whileStarted`（`ui/components/Remembered.kt`）订阅。
- Kotlin 在 `VirtualDisplay.() -> Unit` 等带接收者的 lambda 中裸写 `surface` 会解析为 `VirtualDisplay.getSurface()`，而非外层字段。

## 规则与强制执行

| 规则 | 强制执行位置 |
|---|---|
| 禁止手工写入或覆盖设备端 `~/.cache/<zeta\|zeta-dev>/bin/zeta-helper*` 与 `zeta-phone-use`；须经正式发版（`rollout release Zeta`）或测试版装机（`tools/install.sh`）由客户端 `Program.Ensure` 部署 | `dotfiles/programs/internal/hooks/worktreeguard/zetahelper.go`（三端 `PreToolUse` 钩子 `agent-hooks worktree-guard`）与 `client/hostlink/program.go` |
| 禁止跨目录反向依赖及 `windows/` 直连 CLI 协议包 | `scripts/check.sh`（`check_main_deps`、`check_desktop_no_cli_protocol`） |
| 禁止在仓内引入 Python 脚本、禁用 `--resume-session-at` 等源码约束 | `scripts/check.sh`、`scripts/source-rules.sh` |
| Go/Kotlin 认知复杂度上限与格式化/多语言表一致性 | `scripts/check.sh`（`gate_gocognit`、`format.sh`、`mygo i18n check`） |
