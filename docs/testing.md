# Zeta 设备测试与模拟器参考

本文记录测试分层、模拟器环境、设备工具用法里脚本读不出的部分与完工标准。工具的用法、默认值与退出码看各脚本开头注释（`tools/emu`、`tools/gradle`、`tools/phone-lock`、`tools/phone-run`、`tools/devicetest`、`tools/acceptance`、`tools/tag-apk`）和 `vd` 不带参数的输出。

## 测试分层

一项检查放在哪一层，看它验的是谁的行为、在哪验才算数：

1. **Zeta 自己的逻辑和界面**：不用设备。跨端逻辑写 Go 测试（`helper/`、`client/`、`hub/`，要真核心时用假 Claude 起端到端），Android 纯逻辑写无框架依赖的纯 JVM 单元测试，涉及 Android 框架或界面渲染的写 Robolectric 测试（`app/src/test/`，注解要求由 `RobolectricCategoryTest` 守门）。哪些随 `wt land` 每次跑、哪些只在全量检查（`ZETA_GATE_FULL=1`，每晚 `ci.yml` 与发版）跑，见 `scripts/check.sh` 开头。
2. **原生 Android 就能代表的系统行为**（悬浮窗挂上、虚拟屏开、覆盖安装、force-stop、root 与挂载、真实输入法和相机等）：写仪器测试放 `devicetest/`（见第 5 节），只在模拟器上跑，只验这一段系统接线，逻辑留给第 1 层。成套验收（`tools/acceptance`）按改动挑着跑，每晚全跑。
3. **查实过澎湃系统（HyperOS）和原生 Android 不一样的**：系统结束与拉起进程、通知与超级岛、默认助理与语音识别、小米自带应用与数据。模拟器上没有这些行为，测试也不在手机上自动跑，由维护者手动验，清单和步骤在 `docs/manual-checks.md`。Zeta 对这些系统行为怎么应对，在第 1 层用模拟的系统输入测（例如给出退出原因 SwipeUpClean）。

判断第 2 层还是第 3 层只看有没有查实过的差别：没查实过的（密钥库、arm64、相机、输入法、网络切换等）留在模拟器上测；模拟器上测过、手机上却出了不一样的问题，查清是澎湃系统的行为差别后，才把那一项挪进手动清单，并在提交说明里写明证据。

测量和截图这类不是回归测试的设备脚本放 `tools/phone-probes/`（流式输出与等工具时的 CPU、三条链路的延迟、README 截图、R8 冒烟测试、用真 Claude 答一轮），按需单独运行，不进成套验收。

## 1. 测试设备与 Android 模拟器

设备测试一律在本机 Android 模拟器上装测试版（`com.dzshzx.zeta.dev`）跑。手机只用于维护者要求的测量（`tools/phone-probes/` 里的脚本加 `ZETA_DEVICE=phone`）和维护者自己的手动验证，不在手机上跑回归测试。正式版（`com.dzshzx.zeta`）只在手机上安装。

### 镜像与规格
- 系统镜像：Android 17 x86_64（`android-37.0;google_apis;x86_64`，4K 页，GKI 内核 `android16-6.12`，含 arm64 转译；需 Emulator 37.2 以上）。
- 屏幕参数：照手机设为 `1220×2656`、`520 dpi`（AVD `config.ini` 的 `hw.lcd.width`、`hw.lcd.height`、`hw.lcd.density`），主屏截图可直接与真机对比。
- 环境准备：模拟器内照手机装好 root、Zeta Debian、Linux 用户和 Claude Code。开启开发者选项（`settings put global development_settings_enabled 1`），否则把测试版压到后台使用的「系统跟踪」会一启动就退出。新装测试版须先授予通知权限（`pm grant com.dzshzx.zeta.dev android.permission.POST_NOTIFICATIONS`），防止冷启动弹窗挡住输入框。

模拟器的启动、登记、快照关机与 SukiSU 授权核对见 `tools/emu` 开头注释。

### SukiSU Root 补丁
- 模拟器 root 采用 SukiSU（KernelSU 分支）LKM 模式，使用对应架构（`x86_64`）的 `ksud` 与 `android16-6.12` 内核模块（`.ko`）。
- 始终以原始 `system-images/android-37.0/google_apis/x86_64/ramdisk.img.stock` 为输入源执行 `ksud boot-patch --ramdisk`（未内嵌模块时附 `-m <lkm.ko>`）输出覆盖 `ramdisk.img`；仅在 SDK 更新系统镜像后重新备份 `ramdisk.img.stock`。更换管理器分支或切换版本重启前，先删除模拟器内的 `/data/adb/ksud`（防止旧版本号导致卡第二屏）并清理旧的 `default_boot` 快照，冷启动验证后再执行 `tools/emu stop` 立即保存新快照。
- 在 SukiSU 管理器中为「Zeta 测试」授予一次超级用户，后续重装测试版无需再次授权。SukiSU-Nova 内核模块在 `on_boot_completed` 前触发 `packages.list` 变动会跳过按包清理（`boot not completed, skip prune`），但开机完成后若 `packages.list` 读取异常或未包含授权包，仍可能将 `/data/adb/ksu/.allowlist` 写回为仅含 8 字节文件头的空名单。

### MiSans 字体配置
- 模拟器语言设为简体中文（`persist.sys.locale=zh-Hans-CN`），字体通过 KernelSU 模块替换为手机的 `MiSansVF.ttf`。
- `/system/etc/font_fallback.xml` 与 `fonts.xml` 的 `sans-serif`、`zh-Hans` 组照手机配置编写（简体中文组保留 Noto Serif 衬线回退），各字重 `wght` 轴值比手机配置加 50（补偿 HyperOS 运行时的「字体粗细」加粗）。
- 模块在 `post-fs-data.sh` 中自行挂载：因 `/data` 支持大小写不敏感不能作为 overlayfs 下层，须先把字体拷到 `/dev` 再叠挂到 `/system/fonts`，两份 XML 直接 bind mount。注意同一字体族内同一字重不能重复出现（否则 `FontManagerService` 报 `already been added` 导致 `system_server` 无法启动），修改 `zh-Hans` 时须替换原有 Noto Sans 条目而非前插。

## 2. 并行开发与设备占用锁

- 构建排队见 `tools/gradle`，设备占用锁见 `tools/phone-lock` 开头注释。
- 排查 Gradle 与模拟器的内存用量（各自独立的 systemd 分组，见 `tools/own-scope.sh`）：`systemctl --user status 'zeta-gradle-*' 'zeta-emu-*'`。

## 3. 测试版与正式版隔离

- 正式版（`com.dzshzx.zeta`）与测试版（`com.dzshzx.zeta.dev`）可在手机上共存，互不替换。两个包共用同一个 Debian 与 Linux 用户，Claude Code 会话和登录态共享，测试版创建的测试会话须在测完后删除。
- Zeta 自身在 Linux 里的目录按包隔离（正式版 `~/.cache/zeta`、`~/.config/zeta`，测试版 `zeta-dev`，经环境变量 `ZETA_NAME` 传入），两包不会互相接管或清理后台对话。包名相关组件一律从 `AppVariant` 读取，不写死包名。
- `am force-stop <包名>` 会触发 AOSP `onPackagesForceStoppedLocked` 将该包从无障碍启用列表中移除，正式版操作红线见 `AGENTS.md`（`vd stop` 对正式版也只关虚拟屏）。测试版测完后由 `vd stop` 停止并恢复 `prefs-set` 修改过的设置。

## 4. 测量脚本（`tools/phone-run`）

用法、流程、退出码与脚本里能用的变量见 `tools/phone-run`、`tools/phone-probes/lib.sh` 开头注释。

### 几个专项脚本
- **远程主机**：仪器测试 `RemoteHostTest`（经 Debian 的 OpenSSH 连 `127.0.0.1:8022`，验应用经 su 在 chroot 里起 ssh）、`RemoteDirectTest`（直连，验密钥存进 AndroidKeyStore、冷启动后解密直连）、`RemoteNetworkChangeTest`（模拟器开关飞行模式，验系统的网络回调让 Zeta 关掉主连接）。重连、同一托管进程这些由 `hub/remote_e2e_linux_test.go` 等 Go 端到端测试管。把设备自己的回环 sshd 当远程主机只在模拟器上做（仪器测试只在模拟器上跑）：手机 Debian 的 sshd 与 `authorized_keys` 是用户在用的。
- **三条链路的延迟**：`tools/phone-probes/remote-latency.sh`（经 `core/diag/LatencyBench` 测量；手机上的远程链路用真实主机，`LATENCY_ALIAS`；`NETWORK=cellular` 仅手机测蜂窝，带 10 分钟恢复 Wi-Fi 兜底，勿在用户使用手机时运行）。
- **流式输出性能**：`tools/phone-probes/stream-cpu.sh`、`tool-wait-cpu.sh`（同一设备交替跑改动前后对比，模拟正式版加 `ZETA_R8=1`；帧率看真机，模拟器受 GPU 模拟限制约 25 fps）。
- **zeta-hub 子进程意外退出**：仪器测试 `HubExitTest`（经 root `kill -9` 子进程，验应用进程跟着退出、系统把应用重新拉起、无障碍服务仍启用）。连续启动失败的计数、运行日志和诊断页由 `ZetaHubClientTest`、`HubExitLogLinesTest`、`HubExitsPageTest` 管。

### 验收测试
- 用法与挑项规则见 `tools/acceptance` 开头注释与规则表。规则表漏掉的间接影响只有 `--all` 才看得出来，发现一处就把那个路径补进规则表。
- 每晚核对（`tools/nightly-acceptance`）由维护者机器上的定时任务跑，有一项失败就发告警邮件；CI 的 runner 账户用不了模拟器，所以不在每晚的 CI 里。
- 验收测试的各项都用假 Claude，结果不随账号、额度和网络变。要真 Claude 在本机 Debian 上答一轮时单独运行 `tools/phone-probes/real-claude.sh`（真机出口核对用它）。

### 升级测试
- 固定样例与覆盖安装测试的分工见 `devicetest/src/main/kotlin/com/dzshzx/zeta/devicetest/UpgradeTest.kt` 开头注释。动了存在设备上的数据的格式时，在样例 `hub/settings/testdata/upgrade-v0.7.35/` 里补上对应的字段和断言；旧格式不再需要兼容时，换用新版本写出的样例。

### 假 Claude 与 Haiku 默认测试模型
- **假 Claude**：只验界面、胶囊、通知、悬浮层、结果卡片或手机工具调用结果时用假 Claude（仪器测试 `FakeClaude.play(turn(...))`，测量脚本 `vd fake <剧本>`，剧本在 `tools/phone-probes/fake/`，步骤写法见 `tools/fake-claude/fake-claude.sh` 开头）；正式版永远用真 Claude。升级 Claude Code 后跑 `go test ./helper/tests/contract/fakeclaude` 核对协议一致性。
- **真 Claude 默认用 Haiku 5.5**：测试版新建、未指定模型的对话自动补 `--model claude-haiku-5-5`（何时不补见 `helper/host/env.go` 的 `resolveClaudeLaunch`）；正式版不补，要在正式版真跑一轮须先在对话模型菜单中手动选 Haiku。

## 5. 仪器测试（`devicetest/`）

用法、限时、产物与退出码见 `tools/devicetest` 开头注释；测试包自己给自己插桩的做法见 `devicetest/build.gradle.kts` 开头。

### 怎么做到的
- root：`tools/devicetest` 经 adb 以 root 跑 `am instrument`（模拟器的 adbd 是 root），`am instrument` 那个进程持有 UiAutomation 的连接，`UiAutomation.executeShellCommandRwe` 的命令在它里面执行，所以也是 root（`u:r:su:s0`）。测试包不用在 SukiSU 里授权；仅测试版启用的入口（如开新对话与打开主机页的启动参数、计时器调短，见「怎么写」）均受 `BuildConfig.TEST_BUILD` 控制，正式版里该开关为常量 `false`。
- 测试版开在模拟器的主屏（屏号 0）上，不建虚拟屏：模拟器的主屏没人用，UiAutomator、输入法都只认主屏；Zeta 的「主屏」（悬浮层、手机工具）也就是它，不用改 `phoneDisplay`。

### 怎么写
测试放在 `devicetest/src/main/kotlin/com/dzshzx/zeta/devicetest/`，一个主题一个类，类名以 `Test` 结尾（对应的验收项目名规则见 `tools/acceptance` 开头）。每个类挂 `@get:Rule val zeta = ZetaRule()`。辅助库在同目录的 `kit/`，各函数的用法见其注释。测试之间不冷启动、靠干净状态隔离（见 `kit/ZetaRule.kt`、`kit/Clean.kt`）；要改设置或调短计时器（`TestTimer`、`kit/Prefs.kt` 的 `shortenTimers`）的测试挂 `@ColdStart`。

**等事件，不等秒数**：要等的东西（控件出来、窗口挂上或收起、进程起来或没了、日志里出现某一行）一律写成 `waitUntil("说明", 上限) { 条件 }`，条件成立马上往下走，上限只是失败的兜底；等不到还要重试的用 `within`（返回 false 不失败）。不写 `Thread.sleep`、`SystemClock.sleep`。每次运行开头把模拟器的动画时长定好（窗口、切换动画关掉，其余 1 倍；被调成 10 倍时每次点按要卡 3 秒，动画途中的点按还会丢）。UiAutomator 已设成不等界面空闲（Zeta 流式出字、转圈时界面一直不闲，默认每一步白等 10 秒），要等的明着等。`By…` 选择器每次新建：它的 `text()`、`desc()` 是改自己再返回自己，存成字段共用会把条件越叠越多。

- 会串到下一个测试、收尾又收不掉的状态（比如要等很久才收起的悬浮窗口），在测试里自己收掉或调短计时器，不要留给下一个测试。

**新写一个测试**：失败信息写清楚在等什么、看到的是什么；失败现场由 `ZetaRule` 自动保存，测试只需断言结果。新测试在模拟器上连续运行 3 遍都过（`tools/devicetest --repeat 3 类名`），再和同一区域的别的测试类连在一起跑一遍（看前后不串）；新类要在 `tools/acceptance` 的规则表里写进它那一组。

## 6. 虚拟屏工具（`tools/vd`）

子命令与说明见 `vd` 不带参数的输出。以下是用法里没写的经验：

- **输入与动画**：冷启动后等约 10 秒再输入。`vd text` 仅支持 ASCII。若出现打字极慢或丢字，查 logcat 是否有 `Excessive delay in interceptKeyBeforeQueueing` / `Timed out waiting for animations`（多为主屏有应用动画卡死，例如 SukiSU 管理器，`am force-stop` 该应用即可）。
- **切后台与白屏排查**：切后台可在虚拟屏启动另一个 activity（如 `am start --display <屏号> -n com.android.traceur/.MainActivity`），拉回用 `vd launch`；自己调 `am start` 必须带 `--display <屏号>`。截图一片白时先查 `dumpsys activity activities`，确认是用户把 Zeta 切回主屏，还是 MIUI GreezeManager 冻结（`reason=tobg`，`vd launch` 可解冻）或一键清理。
- 通过 Intent 传入文件：`am start --display <屏号> -n <包名>/com.dzshzx.zeta.ui.MainActivity -a android.intent.action.SEND -t <mime> --eu android.intent.extra.STREAM file:///data/user/0/<包名>/files/<名字>`。
- 触发通知栏停止：`am startservice -n <包名>/com.dzshzx.zeta.core.AgentService -a <包名>.action.STOP`。

## 7. 完工标准

每一个工作项都按下面几条验收提交：

- `wt land` 通过；改动涉及 Robolectric 测试、Go 端到端或桌面预览逻辑时，合入前补跑对应测试类或包（全量回归由每晚 `ci.yml` 兜底）。
- 新写的测试按「测试分层」归位：纯逻辑单测保持无 Robolectric 依赖、无真实 SSH/假 Claude 依赖以直接进入快速合入前检查；需要 Android 框架的测试标 `@Category(RobolectricTests::class)`，需要真子进程/预览渲染的 Go 测试经公共夹具或 `testing.Short()` 归入全量层。
- 验收测试里受这次改动影响的项通过：不带参数跑 `tools/acceptance`，它按改动的文件挑项（见上文「验收测试」），说影响不到任何一项时不用跑。
- `tools/acceptance` 列出了要维护者手动验的项时，在汇报里写明是哪几项（标识和 `docs/manual-checks.md` 里的步骤），交维护者在手机上验；不自己在手机上跑。
- 动了存在设备上的数据（设置、设备清单、置顶、草稿、常用指令）的格式时：升级固定样例里补上对应字段和断言（见上文「升级测试」）；没挑出升级测试时把那个路径补进 `tools/acceptance` 的规则表。
- 用新的一份替换旧的一份时，旧的在同一次合入里删掉，没删不算完成。
- 一项在一个会话里做完；做不完的，已建 `docs/task/` 方案的在任务文件里更新进度，其余拆成几项写回 `TODO.md`。
