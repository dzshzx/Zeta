# Zeta 开发约束

默认分支为 `master`。架构、模块分工与产品背景见 `docs/architecture.md`；Go 核心协议与方法表见 `docs/core.md`。维护者本机环境信息不入库，记录在主工作区未跟踪的 `CLAUDE.local.md`（worktree 中取 `git rev-parse --path-format=absolute --git-common-dir` 的上级目录）。

## 架构与产品红线（变动前先征得确认）

- 跨端逻辑进 Go 核心与中枢（`helper/`、`client/`、`hub/`），各端（`app/`、`windows/`、`ios/`）只写原生界面与平台能力。
- `cmd/` 是 claude-switch 与 agent-usage 两个命令行工具，与仓里其他代码共一个仓根 Go 模块、同按 Apache-2.0 授权，守同一套规则。核心直接调用其中的账号逻辑、链接记读数的包，安装包不带这两个程序。
- Zeta 按 Apache-2.0 授权（`LICENSE`、`NOTICE`）。拷进仓里的第三方代码只收宽松许可证（Apache、MIT、BSD 等），登记在 `core/about/ThirdParty.kt` 的 `BUNDLED`；GPL 等 copyleft 项目（如 Eta）只参考设计与做法，不拷代码，也不照着逐行翻译。
- 不引入 Web UI，不自建终端或模型客户端；工具配置按 `harness` 直接读写真实配置文件（`~/.claude`、`~/.gemini`、`AGENTS.md`）。
- 正式版仅发版时递增 patch；递增 minor 须维护者确认；长期保持 `0.x.x`，不发 `1.0`。
- 改动 `hub/` 或 `windows/` 前先执行 `hub/scripts/assets.sh` 生成内嵌资源。
- iOS 客户端仅存在代码，无任何可用性验证：`ios/` 跟着另两端一起改，涉及 iOS 的协议适配、本地存储与配置直接按最新设计同步改动（共用层 `hub/mobile/`、`hub/settings/` 的升级与协议兼容面向 Android 与 Windows），提交时过合入前检查里的 SwiftLint。编译测试的 `ios-ci.yml`、打 ipa 的 `ios-build.yml`、装机和人工试用，都等维护者开口再做。

## 本机配置（`tools/config.sh`）

按「环境变量 → `git config zeta.<键>` → 默认值」读取：

| 环境变量 | git config | 用途 | 默认值 |
|---|---|---|---|
| `ZETA_PHONE_SSH` | `zeta.phoneSsh` | 连接手机 Debian 的 SSH 别名 | 无（用到时缺失报错） |
| `ZETA_AVD` | `zeta.avd` | `tools/emu` 启动的模拟器 | 本机唯一 AVD |
| `ZETA_EMU_DISPLAY` | `zeta.emuDisplay` | 模拟器使用的 X 显示 | 无窗口（`-no-window`） |
| `ZETA_LINUX_USER` | `zeta.linuxUser` | 设备 Debian 内的用户名 | `zeta` |
| `LATENCY_ALIAS` | `zeta.latencyAlias` | `remote-latency.sh` 测速用的 SSH 别名 | 无 |

## 构建、检查与测试

- **构建**：统一使用 `tools/gradle <任务>`，不直接运行 `./gradlew`。手机 Debian（arm64）同一时间只跑一个 Gradle 进程。
- **合入前检查**：`bash scripts/check.sh`（在 `agy` 中用 `setsid -w env -u LINES -u COLUMNS <命令> </dev/null` 脱离 PTY）。包含无 Python、ktfmt、SwiftLint `--strict`、detekt（认知复杂度 ≤15、单文件 ≤2000 行、不接受 `@Suppress` 豁免）、仓根 Go 模块（含 `cmd/`）、debug 构建与 JVM 单元测试。全量检查为 `ZETA_GATE_FULL=1 bash scripts/check.sh`。增删或升级依赖后，按 `ThirdPartyTest` 同步更新 `core/about/ThirdParty.kt` 与 `THIRD_PARTY.md`。
- **Go 测试缓存**：通过子进程读取本仓文件时，必须在测试进程内主动读一次（参考 `client/testinput`），防止缓存误判通过。
- **截图测试**：`tools/shots [过滤词]` 输出到 `app/build/shots/`，不提交基准图。滚动目标节点用 `ShotTest.scrollIntoView()`，禁止用 `performScrollTo`（时钟不自动推进会导致死循环 OOM）。
- **测试分层**：Zeta 自己的逻辑和界面写 Go 或 Robolectric 测试；原生 Android 就能代表的系统行为写仪器测试（`devicetest/`），只在本机模拟器上跑测试版（`com.dzshzx.zeta.dev`）；查实过澎湃系统和原生 Android 不一样的由维护者在手机上手动验（`docs/manual-checks.md`），不在手机上跑测试。手机只用于维护者要求的测量（`tools/phone-probes/` 加 `ZETA_DEVICE=phone`）。细则见 `docs/testing.md`「测试分层」。
- **设备占用锁**：仪器测试必须通过 `ZETA_PHONE_OWNER=<任务名> tools/devicetest [类名…]`、测量脚本必须通过 `ZETA_PHONE_OWNER=<任务名> tools/phone-run <脚本>` 排队获取占用锁，子代理不得绕过。细则见 `docs/testing.md`。
- **正式版与 R8**：修改 `proguard-rules.pro`、反射/服务入口或升级依赖前，先跑 `ZETA_R8=1 tools/phone-run tools/phone-probes/smoke.sh`（装过 R8 测试版后须装回普通测试版）。**禁止对正式版执行 `am force-stop`**（会清除系统无障碍服务启用状态）。
- **签名**：测试版用 `~/.android/zeta-debug.keystore`；正式版由 `release.yml` 经 lineage v3 签名（见 `docs/release.md`）。签名不匹配时严禁卸载重装（会清空用户设置）。

## 合入与发版

- 待办的工作项在 `TODO.md`，文件里只留没做的：开工前领一项，做完在同一次合入里删掉那一条；即将逐文件改造的模块或集中审计出的未复现清单先留在方案或报告里，改造收尾再将确认未修的转入 `TODO.md`。分节和 GitHub issue 的分工见该文件开头，完工标准见 `docs/testing.md`「完工标准」。
- 合入主分支用 `wt land`（不改版本号、不发版）；涉及设备行为的改动须先通过 `tools/acceptance` 按改动挑出的项，它列出的手动验证项写进汇报交维护者。
- 发版由维护者发起：`~/workspace/fleet-state/tools/rollout/rollout release Zeta`（默认不跑全量检查，需要时加 `--gate`，见 `docs/release.md`）。仅维护者明确要求时才由主会话执行 `ZETA_PHONE_OWNER=main tools/install.sh --release`。

## 操作规范

- 用户授权后可在 KernelSU 管理器中授予 root 权限。
- 修改 `settings put secure enabled_accessibility_services` 时只能追加 Zeta，不得丢失其他应用的无障碍服务。
- 手机界面测试优先在后台虚拟屏进行，占用主屏前台需用户要求或经用户同意；只读信息优先查文件或 `dumpsys`。
- 开发时不修改用户真实的 `~/.claude` 或 `~/.gemini`，验证 CLI 行为一律使用临时 `HOME`；不打印 MCP 真实令牌。
- 不盲目调用 `service call`（例如 `service call notification 1` 会清空全部用户通知）。

## 易错点

- `/workspace` 挂载自 `/data/local/zeta/workspace`，正式版与测试版共用，重装环境不动它；从 Android 侧移入 `/workspace` 的文件须保持 `system_data_file` SELinux 标签。
- 应用进程无法直接给 `su` 子进程发信号（uid 不同），必须通过 root 结束（`RootExec.kill`）。
- Android 上 `Process.waitFor(timeout)` 轮询间隔为 100 ms，等待进程结束统一使用 `Process.exitsWithin`（`core/ProcessWait.kt`）。
- Compose 在界面退到后台后仍会重组，流式高频状态须通过 `whileStarted`（`ui/components/Remembered.kt`）订阅。
- Kotlin 在 `VirtualDisplay.() -> Unit` 等带接收者的 lambda 中裸写 `surface` 会解析为 `VirtualDisplay.getSurface()`，而非外层字段。
