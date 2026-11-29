# Zeta 开发指南

Zeta 是面向多个 Code Agent（目前支持 Claude Code 与 Antigravity CLI `agy`）的跨平台原生客户端，主力场景是经 SSH 连接远程 Linux 主机开发，Android 端另提供手机操作与可选的本机 Debian 环境；默认分支为 `master`。各端共用 Go 核心（`helper/`、`client/`、`hub/`），界面分别使用各平台原生框架。

新增功能前先明确归属：
- **多端共有**：远程 Linux（或手机本机 Debian）的双工具会话管理、工具配置页、MCP、Swarm、子代理与后台任务、账号额度与中转、诊断、终端交接。逻辑写在 Go 核心（见 `docs/core.md`），各端只负责界面。
- **Android 独有（`app/`）**：手机操作与后台虚拟屏、语音与数字助理、定时任务与通知触发、超级岛、本机 Debian 环境（完整清单见 `docs/desktop.md` 开头）。正式版包名 `com.dzshzx.zeta`，测试版 `com.dzshzx.zeta.dev`。
- **Windows（`windows/`）与 iOS（`ios/`）**：Windows 使用 Go + mygo（见 `docs/desktop.md`）；iOS 使用 Swift + SwiftUI 与灵动岛（见 `docs/ios.md`）。

维护者本机环境信息不入库，记录在主工作区未跟踪的 `CLAUDE.local.md`（在工作树中通过 `git rev-parse --path-format=absolute --git-common-dir` 的上级目录读取）。

## 产品取舍（改动前先征得确认）

- Android 界面用 Kotlin + Jetpack Compose + Miuix（不引入 Web UI；组件参数以 Miuix 上游源码为准，补充件与用法见 `docs/ui.md`）；Windows 用 Go + mygo；iOS 用 Swift + SwiftUI。
- 不自建终端，不自建模型客户端；第三方供应商统一做为各工具原生的「中转」接入点。工具配置页按 `harness` 直接读写各自真实配置文件（`~/.claude`、`~/.gemini`、`AGENTS.md`），不另造配置体系。
- SSH 直连远程主机不要求 root；Android 本机 Debian、手机操作与一键授权默认具备 root，不做无 root 兼容。
- 版本号长期保持在 `0.x.x`，不发布 `1.0`；正式版仅在发版时递增 patch，递增 minor 须维护者确认（`0.8.0` 留给 Go 核心迁移完成并移除 `shared/` 后）。

## 模块与文档导航

- `helper/`（Go）：Linux 端守护与工具 `zeta-helper`（`serve` 核心、`agy-bridge`、`claudecfg`、`agystore`、`agyacct` 及托管脚本 `helper/host/zeta_host.sh`）。详见 `docs/core.md`。
- `client/`（Go）：客户端共用的 SSH、hostlink、草稿及 Android 直连程序 `zeta-ssh`。
- `hub/`（Go）：Windows 与 iOS 共用中枢；改动 `hub/` 或 `windows/` 前先执行 `hub/scripts/assets.sh` 生成内嵌资源。
- `app/` 与 `shared/`（Kotlin）：Android 端（`shared/` 随 Go 核心迁移逐步移除）；数字助理与 LSPosed 模块见 `docs/assistant.md`。通过 `META-INF/services` 登记的实现类必须在 `app/proguard-rules.pro` 中保留。
- `windows/`（Go + mygo）：在 Linux 上开发与测试，详见 `docs/desktop.md`。
- `ios/`（Swift）：仅在 GitHub macOS CI（`ios-ci.yml`）编译测试；打 ipa 的 `ios-build.yml` 须等维护者通知后触发。本机仅运行 SwiftLint，汇报时须注明编译结果以 iOS CI 为准。

## 本机配置

`tools/` 脚本按「环境变量 → `git config zeta.<键>` → 默认值」依次读取（见 `tools/config.sh`）：

| 环境变量 | git config | 用途 | 默认值 |
|---|---|---|---|
| `ZETA_PHONE_SSH` | `zeta.phoneSsh` | 连接手机 Debian 的 SSH 别名 | 无（用到时缺失报错） |
| `ZETA_AVD` | `zeta.avd` | `tools/emu` 启动的模拟器 | 本机唯一 AVD |
| `ZETA_EMU_DISPLAY` | `zeta.emuDisplay` | 模拟器使用的 X 显示 | 无窗口（`-no-window`） |
| `ZETA_LINUX_USER` | `zeta.linuxUser` | 设备 Debian 内的用户名 | `zeta` |
| `LATENCY_ALIAS` | `zeta.latencyAlias` | `remote-latency.sh` 测速用的 SSH 别名 | 无 |

## 构建、检查与测试

- **构建**：统一使用 `tools/gradle <任务>`，不直接运行 `./gradlew`。手机 Debian（arm64）内存紧张，同一时间只运行一个 Gradle 进程。
- **合入前检查**：`bash scripts/check.sh`（在 `agy` 宿主中运行检查或 `wt land` 时，用 `setsid -w env -u LINES -u COLUMNS <命令> </dev/null` 脱离 PTY）。检查无 Python、ktfmt、SwiftLint `--strict`、detekt（认知复杂度 ≤15、单文件 ≤2000 行、不接受 `@Suppress` 豁免）、六个 Go 模块、debug 构建与 JVM 本地测试。全量检查为 `ZETA_GATE_FULL=1 bash scripts/check.sh`。增删或升级依赖后，按 `ThirdPartyTest` 要求同步更新 `core/about/ThirdParty.kt` 与 `THIRD_PARTY.md`。
- **Go 测试缓存陷阱**：测试如果通过子进程或跨模块读取本仓文件，必须先在测试进程内主动读取一次（跨模块文件经本模块 `testdata` 符号链接读取，参考 `client/testinput`），否则会导致缓存误判通过。
- **截图测试**：`tools/shots [过滤词]` 输出到 `app/build/shots/`，修改界面前后各跑一次看对照图，不提交基准图。滚动目标节点用 `ShotTest.scrollIntoView()`，禁止用 `performScrollTo`（时钟不自动推进会导致死循环 OOM）。
- **设备测试与占用锁**：开发测试默认在本机模拟器上安装测试版（`com.dzshzx.zeta.dev`）；仅验证 HyperOS 专属功能、真机性能或正式版时才加 `ZETA_DEVICE=phone`。设备脚本通过 `ZETA_PHONE_OWNER=<任务名> tools/phone-run <脚本>` 排队获取设备占用锁，子代理不得绕过 `phone-run` 直接操作设备。模拟器搭建、假 Claude 与 `tools/vd` 细则见 `docs/testing.md`。
- **正式版与 R8**：正式版（`com.dzshzx.zeta`）启用 R8 裁剪，仅在部署正式版时由主会话加 `--release` 并设置 `ZETA_PHONE_OWNER=main` 安装。修改 `proguard-rules.pro`、反射/服务入口或升级依赖前，须先用 `ZETA_R8=1 tools/phone-run tools/phone-tests/smoke.sh` 做 R8 冒冒烟测试试（手机装过 R8 测试版后须装回普通测试版，否则后续降版本安装会失败）。**禁止对正式版执行 `am force-stop`**（会清除系统无障碍服务的启用状态）。
- **签名**：debug 与测试版使用 `~/.android/zeta-debug.keystore`；正式版不在本机签名，由 `release.yml` 经 lineage v3 签名（见 `docs/release.md`）。签名不匹配时严禁卸载重装（会清空用户设置）。

## 发版与部署

- 合入主分支用 `wt land`（不改版本号、不发版）；改动涉及设备行为时，合入前须先通过对应的 `tools/phone-tests/`。
- 发版由维护者发起：`~/workspace/fleet-state/tools/rollout/rollout release Zeta`（维护者明确要求才加 `--bump minor`，默认不跑全量检查，需要时加 `--gate`，详见 `docs/release.md`）。发版后由用户应用内更新；仅维护者明确要求时才执行 `tools/install.sh --release` 安装正式版。

## 操作红线

- 不替用户在 KernelSU 管理器中授予 root 权限。
- 修改 `settings put secure enabled_accessibility_services` 时只能追加 Zeta，不得丢失其他应用的无障碍服务。
- 手机界面测试一律在后台虚拟屏进行，不占用主屏前台；只读信息优先查文件或 `dumpsys`。
- 开发时不修改用户真实的 `~/.claude` 或 `~/.gemini`，验证 CLI 行为一律使用临时 `HOME`；不打印 MCP 真实令牌。
- 不盲目调用 `service call`（例如 `service call notification 1` 会清空全部用户通知）。

## 易错点与硬性约束

- `/workspace` 挂载自 `/data/local/zeta/workspace`，正式版与测试版共用，重装环境不动它；Zeta 内部目录放在 rootfs 内。从 Android 侧移入 `/workspace` 的文件须保持 `system_data_file` SELinux 标签，否则开机 `restorecon` 每次都会全盘重扫。
- 应用进程无法直接给 `su` 子进程发信号（uid 不同），必须通过 root 结束（`LinuxEnv.kill`）。
- Android 上 `Process.waitFor(timeout)` 轮询间隔为 100 ms，等待进程结束统一使用 `Process.exitsWithin`（`core/ProcessWait.kt`）。
- Compose 在界面退到后台后仍会重组，流式高频状态须通过 `whileStarted`（`ui/components/Remembered.kt`）订阅。
- `zeta_host.sh` 看门狗运行在 `setsid bash -c '…'` 中，该代码段内禁止出现单引号。
- Kotlin 在 `VirtualDisplay.() -> Unit` 等带接收者的 lambda 中裸写 `surface` 会解析为 `VirtualDisplay.getSurface()`，而非外层字段。
- Claude Code `stream-json` 控制协议与终端交接的实测细节见 `docs/claude-protocol.md`。
