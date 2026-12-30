# 设备测试分层、模拟器环境与完工标准

- **脚本索引**：用法、默认值与退出码见各脚本开头注释（`tools/emu`、`gradle`、`phone-lock`、`phone-run`、`devicetest`、`acceptance`、`vd`）。
- **静态规则**：禁用写法与命名规则由 `scripts/source-rules.sh` 守门。
- **无 PTY 环境**：执行检查或脚本时用 `setsid -w env -u LINES -u COLUMNS <命令> </dev/null`。

## 测试分层

1. **Zeta 自身逻辑与核心状态（无设备）**：跨端逻辑写 Go 测试（含纯 Go `tools/fake-agy` / `helper/tests/contract/fakeagy` 端到端），Android 纯逻辑写纯 JVM 单测，涉及 Android 框架/导航栈/异步 RPC 绑定/无障碍语义底线才写 Robolectric 测试。
   - **Robolectric 红线**：禁止用 Robolectric 伪造系统手势、软键盘/IME 焦点与 `imeNestedScroll`、系统预测性返回、动画中间帧、大字号排版、像素采样或视觉渐变/阴影；这些在 Robolectric 中既测不出真机缺陷又制造虚假安全感，且不得为了凑 48dp 单测断言而拉散信息密度。
   - **测试替身与上游契约（`fake-agy` / `cli-contracts`）**：使用零外部依赖的纯 Go `tools/fake-agy`（与 `helper/tests/contract/fakeagy` 共用 ACP 协议与剧本引擎）。CI 的 `cli-contracts` 覆盖 **Antigravity 与 Codex** 双引擎契约与真机握手，包括 `helper/tests/contract/agy`（含 `TestLiveAgyMCPMode`：`fakeagy` 路径恒跑，`live` 路径仅在 `ZETA_REQUIRE_LIVE_CLI=1` 时跑）、`helper/agybridge` 的 `TestLiveAgyACPHandshake` 与 `TestLiveAgyMCPMode`，以及 `TestLiveCodexAppServerHandshake`；执行时强制 `ZETA_REQUIRE_LIVE_CLI=1`，凡出现 `--- SKIP:`、`[no tests to run]` 或前提假设不成立一律判为失败。
2. **原生 Android 系统接线与真实 UI 交互动效（模拟器 `devicetest/`）**：悬浮窗、虚拟屏、覆盖安装、force-stop、root 提权、真实输入法（含底端上拉聚焦打字与下拉跟手收起）、系统手势预测性返回与全宿主解遮挡、相机等，只在模拟器装测试版（`com.dzshzx.zeta.dev`）跑，不在真机跑回归。凡涉及视觉观感、间距、渐隐、阴影或动效的改动，必须同步在模拟器实拍截图/录屏并逐帧肉眼核对。访问 `:app` `internal` 对象的极少数 ART 运行时核验测试可放在 `app/src/androidTest/`（受 `scripts/source-rules.sh` 扫描）。
3. **查实过的 HyperOS 差异（真机手动 `docs/manual-checks.md`）**：仅当查清真机与模拟器确属 HyperOS 行为差异时才迁入手动清单并附证据；未查实的留在模拟器。

## 本机配置

`tools/config.sh` 依次读取环境变量与仓内 `.git/config`（`zeta.<键>`），均未设置时使用默认值：

| 环境变量 | git config | 用途 | 默认值 |
|---|---|---|---|
| `ZETA_PHONE_SERIAL` | `zeta.phoneSerial` | 真机的 adb 序列号（`ZETA_DEVICE=phone` 或 `--release` 时必须显式指定） | 无（用到时缺失报错） |
| `ZETA_AVD` | `zeta.avd` | `tools/emu` 启动的模拟器 | 本机唯一 AVD |
| `ZETA_EMU_DISPLAY` | `zeta.emuDisplay` | 模拟器使用的 X 显示（需桌面可见窗时设为 `:0`） | 按需自动拉起后台 `Xvfb`（无弹窗；仅软件渲染时 `-no-window`） |
| `ZETA_EMU_GPU` | `zeta.emuGpu` | 模拟器渲染器（`auto` / `host` / `swangle_indirect` 等） | `auto`（优先宿主硬件 GPU `-gpu host`，WSL 自动设 `GALLIUM_DRIVER=d3d12`，无可用硬件 GL 时回退 `swangle_indirect`） |
| `LATENCY_ALIAS` | `zeta.latencyAlias` | `remote-latency.sh` 真机测速用的工作站 SSH 别名 | 无 |
| `ZETA_PROBE_SSH` | `zeta.probeSsh` | 实测远端真实 CLI（Antigravity / Codex）用的工作站 SSH 别名 | 无 |

维护者本机环境信息不入库，记录在主工作区根目录未跟踪的 `AGENTS.local.md`（在 `worktree` 中取 `git rev-parse --path-format=absolute --git-common-dir` 的上级目录）。

## 模拟器环境与坑

- **规格**：Android 17 x86_64（`android-37.0;google_apis;x86_64`，`1220×2656`、`520 dpi`）；默认走宿主硬件 GPU 加速（`-gpu host`，WSL 下经 Mesa `d3d12` 驱动与自动拉起/回收的后台 `Xvfb`，无可用硬件 GL 时自动回退 `swangle_indirect`，也可设 `ZETA_EMU_GPU=swangle_indirect` 显式回退）；需开启开发者选项（否则系统跟踪立即退出）并授予测试版 `POST_NOTIFICATIONS`。
- **SukiSU Root**：始终以原始 `ramdisk.img.stock` 为输入 `ksud boot-patch --ramdisk` 覆盖 `ramdisk.img`；换管理器/版本前删模拟器内 `/data/adb/ksud` 与旧 `default_boot` 快照，冷启验证后 `tools/emu stop` 存快照。
- **MiSans 字体模块**：`/data` 大小写不敏感不能做 overlayfs 下层，须先拷到 `/dev` 再叠挂 `/system/fonts`；`zh-Hans` 字重 `wght` 比手机加 50，且同族同字重不可重复（否则 `FontManagerService` 令 `system_server` 启动失败）。
- **测试版共享与隔离**：正式版与测试版连同一远程主机时共用该主机的 CLI 登录态（测完须删测试会话），但 `~/.cache/<ZETA_NAME>` 与 `~/.config/<ZETA_NAME>` 按包隔离。严禁对真机正式版 `com.dzshzx.zeta` 执行 `am force-stop`（会触发 AOSP `onPackagesForceStoppedLocked` 吊销无障碍权限）。
- **仪器测试编写**：`By...` 选择器每次新建（会就地叠加条件）；会串到下一用例的状态自行清理或挂 `@ColdStart`；新测试须 `tools/devicetest --repeat 3 <类名>` 连续通过并登记进 `tools/acceptance` 规则表。
- **`vd` 常见坑**：冷启后等 ~10s 再输入，`vd text` 仅支持 ASCII；打字极慢多为主屏应用动画卡死（`am force-stop` 卡死应用）；白屏查 `dumpsys activity activities` 区分切回主屏、GreezeManager 冻结（`vd launch` 解冻）或一键清理。

## 完工标准

- 提交前先按 `scripts/check.sh` 的 `gofmt` / `ktfmt` 规则格式化已改文件并通过合入前检查（`bash scripts/check.sh`，默认含受影响域的完整 Go `-race` 测试与 Robolectric 单元测试，按 `scripts/changed-files.sh` 物理盲区跳过无关端并以 `ZETA_DEBUGGABLE=1` 省去 R8 整包压缩；`ZETA_GATE_FULL=1` 跑全量；真实上游 CLI 用例仅在 `ZETA_REQUIRE_LIVE_CLI=1` 时跑）。
- 跑无参数 `tools/acceptance` 确认受影响项通过；若列出手动核对项，在汇报中列出标识交维护者真机验。
- 修改持久化数据格式时，同步更新 `hub/settings/testdata/upgrade-v0.7.35/` 样例与断言。
- 替换旧实现时同次合入删掉旧代码；做不完的更新 `docs/task/` 进度或写回 `TODO.md`。
