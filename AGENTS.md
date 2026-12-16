# Zeta 开发约束

默认分支为 `master`。维护者本机环境信息不入库，记录在主工作区未跟踪的 `CLAUDE.local.md`（worktree 取 `git rev-parse --path-format=absolute --git-common-dir` 的上级目录）。

## 架构与产品红线（变动前先征得确认）

- 跨端逻辑进 Go 核心与中枢（`helper/`、`client/`、`hub/`），各端（`app/`、`windows/`）只写原生界面与平台能力。
- Zeta 按 Apache-2.0 授权（`LICENSE`、`NOTICE`）；拷进仓里的第三方代码只收宽松许可证，登记在 `app/src/main/kotlin/com/dzshzx/zeta/core/about/ThirdParty.kt` 的 `BUNDLED`；GPL 等 copyleft 项目（如 Eta）只参考设计与做法，不拷代码，不逐行翻译。
- 不引入 Web UI，不自建终端或模型客户端；工具配置按 `harness` 直接读写真实配置文件（`~/.claude`、`~/.gemini`、`~/.codex`、`AGENTS.md`）。

## 本机配置（`tools/config.sh`）

| 环境变量 | git config | 用途 | 默认值 |
|---|---|---|---|
| `ZETA_PHONE_SSH` | `zeta.phoneSsh` | 连接手机 Debian 的 SSH 别名 | 无（用到时缺失报错） |
| `ZETA_AVD` | `zeta.avd` | `tools/emu` 启动的模拟器 | 本机唯一 AVD |
| `ZETA_EMU_DISPLAY` | `zeta.emuDisplay` | 模拟器使用的 X 显示 | 无窗口（`-no-window`） |
| `ZETA_LINUX_USER` | `zeta.linuxUser` | 设备 Debian 内的用户名 | `zeta` |
| `LATENCY_ALIAS` | `zeta.latencyAlias` | `remote-latency.sh` 测速用的 SSH 别名 | 无 |

## 构建、检查与测试

- **合入前检查**：`bash scripts/check.sh`（强制执行 `scripts/source-rules.sh` 源码禁令、格式化、静态检查、Go 依赖方向、多语言表与纯 JVM 单测；全量 `ZETA_GATE_FULL=1`；无 PTY 代理环境用 `setsid -w env -u LINES -u COLUMNS <命令> </dev/null`）。改动 `hub/` 或 `windows/` 前先执行 `hub/scripts/assets.sh` 生成内嵌资源。
- **Go 测试缓存**：通过子进程读取本仓文件时，必须在测试进程内主动读一次（参考 `client/testinput`），防止缓存误判通过。
- **设备占用锁与验收**：手机仅用于维护者要求的测量（`tools/phone-probes/` 加 `ZETA_DEVICE=phone`）；操作设备统一经 `ZETA_PHONE_OWNER=<任务名> tools/devicetest [类名…]` 或 `tools/phone-run <脚本>` 排队取锁，设备行为改动合入前跑 `tools/acceptance` 并汇报命中的手动验项（细则见 `docs/testing.md`）。
- **正式版与 R8**：修改 `proguard-rules.pro`、反射/服务入口或升级依赖前，先跑 `ZETA_R8=1 tools/phone-run tools/phone-probes/smoke.sh`（装过 R8 测试版后须装回普通测试版）。**严禁对正式版执行 `am force-stop`**（会清除系统无障碍服务启用状态）。
- **签名**：签名不匹配时严禁卸载重装（会清空用户设置）；签名方式与发版命令见 `docs/release.md`。

## 高危操作与跨模块避坑

- 修改 `settings put secure enabled_accessibility_services` 时先读出现有列表，仅在末尾追加 Zeta，保留其他应用的无障碍服务。
- 手机界面测试优先在后台虚拟屏进行，占用主屏前台须用户要求或同意；验证 CLI 行为一律使用临时 `HOME`，保持用户真实的 `~/.claude`、`~/.gemini`、`~/.codex` 原样。
- 操作系统服务优先使用具名 `cmd` 或 `dumpsys` 子命令；确需 `service call` 时先核对当前系统的交易号（例如 `service call notification 1` 会清空全部用户通知）。
- `/workspace` 挂载自 `/data/local/zeta/workspace`，正式版与测试版共用，重装环境不动它；从 Android 侧移入 `/workspace` 的文件须保持 `system_data_file` SELinux 标签。
- 应用进程无法直接给 `su` 子进程发信号（uid 不同），必须通过 root 结束（`RootExec.kill`）。
- Compose 在界面退到后台后仍会重组，流式高频状态须通过 `whileStarted`（`ui/components/Remembered.kt`）订阅。

## 文档路由

- Go 核心协议与非显性边界：`docs/core.md`（RPC 方法与类型以 `helper/coreapi/`、`helper/corehandlers.go` 为准）。
- 测试分层、模拟器与完工标准：`docs/testing.md`（HyperOS 真机清单 `docs/manual-checks.md`）；发版与密钥运维：`docs/release.md`。
- 各端与专项约定：`docs/desktop.md`、`docs/ui.md`、`docs/assistant.md`、`docs/i18n.md`；待办登记与 `docs/task/` 规则见 `TODO.md` 开头。
