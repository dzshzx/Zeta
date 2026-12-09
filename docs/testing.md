# Zeta 设备测试与模拟器参考

本文记录测试分层、Android 模拟器环境搭建、并行开发与设备占用锁、`tools/phone-run`、`tools/vd` 及假 Claude 剧本的详细用法，以及每个工作项的完工标准。

## 测试分层

一项检查放在哪一层，看它验的是谁的行为、在哪验才算数：

1. **Zeta 自己的逻辑和界面**：不用设备，内部按耗时分为快速与全量两档。跨端逻辑写 Go 测试（`helper/`、`client/`、`hub/`，需要真核心时用假 Claude 起端到端），Android 纯逻辑写无框架依赖的纯 JVM 单元测试，涉及 Android 框架或界面渲染的写 Robolectric 单元测试（`app/src/test/`，类上须同时标注 `@RunWith(RobolectricTestRunner::class)` 与 `@Category(RobolectricTests::class)`，由纯 JVM `RobolectricCategoryTest` 守门）。合入前检查（`wt check` / `bash scripts/check.sh`）每次必跑全部纯 JVM 测试（含跨端线格式严格契约 `HubWireTest`）与 Go `-short` 测试；全量检查（`ZETA_GATE_FULL=1 bash scripts/check.sh`，每晚 `ci.yml` 与发版 `--gate`）补齐全部 Robolectric、截图测试（`*Shots`）、Go 端到端与无图桌面预览及 `helper/client/hub` `-race -count=1`。
2. **原生 Android 就能代表的系统行为**（悬浮窗挂上、虚拟屏开、覆盖安装、force-stop、root 与挂载、真实输入法和相机等）：写仪器测试放 `devicetest/`（见第 5 节），只在模拟器上跑，只验这一段系统接线，逻辑留给第 1 层。成套验收（`tools/acceptance`）按改动挑着跑，每晚全跑。
3. **查实过澎湃系统（HyperOS）和原生 Android 不一样的**：系统结束与拉起进程、通知与超级岛、默认助理与语音识别、小米自带应用与数据。模拟器上没有这些行为，测试也不在手机上自动跑，由维护者手动验，清单和步骤在 `docs/manual-checks.md`。Zeta 对这些系统行为怎么应对，在第 1 层用模拟的系统输入测（例如给出退出原因 SwipeUpClean）。

判断第 2 层还是第 3 层只看有没有查实过的差别：没查实过的（密钥库、arm64、相机、输入法、网络切换等）留在模拟器上测；模拟器上测过、手机上却出了不一样的问题，查清是澎湃系统的行为差别后，才把那一项挪进手动清单，并在提交说明里写明证据。

测量和截图这类不是回归测试的设备脚本放 `tools/phone-probes/`（流式输出与等工具时的 CPU、三条链路的延迟、README 截图、R8 冒烟测试、用真 Claude 答一轮），按需单独运行，不进成套验收。

## 1. 测试设备与 Android 模拟器

设备测试一律在本机 Android 模拟器上装测试版（`com.dzshzx.zeta.dev`）跑。手机只用于维护者要求的测量（`tools/phone-probes/` 里的脚本加 `ZETA_DEVICE=phone`）和维护者自己的手动验证，不在手机上跑回归测试。正式版（`com.dzshzx.zeta`）只在手机上安装。

### 镜像与规格
- 系统镜像：Android 17 x86_64（`android-37.0;google_apis;x86_64`，4K 页，GKI 内核 `android16-6.12`，含 arm64 转译；需 Emulator 37.2 以上）。
- 渲染与核数：配了窗口（`zeta.emuDisplay`）时 `tools/emu` 用宿主显卡渲染（`-gpu host`，经 Mesa 的 d3d12 驱动走 Windows 的显卡）、6 核；没配窗口时只能用软件渲染 `swangle_indirect`、AVD 默认核数，没窗口时显卡渲染开不了机。
- 屏幕参数：照手机设为 `1220×2656`、`520 dpi`（AVD `config.ini` 的 `hw.lcd.width`、`hw.lcd.height`、`hw.lcd.density`），主屏截图可直接与真机对比。
- 环境准备：模拟器内照手机装好 root、Zeta Debian、Linux 用户和 Claude Code。开启开发者选项（`settings put global development_settings_enabled 1`），否则把测试版压到后台使用的「系统跟踪」会一启动就退出。新装测试版须先授予通知权限（`pm grant com.dzshzx.zeta.dev android.permission.POST_NOTIFICATIONS`），防止冷启动弹窗挡住输入框。

### 启动、登记与快照休眠
- `tools/install.sh`、`tools/vd`、`tools/phone-run` 默认连接模拟器；未启动时运行 `tools/emu start`（联网通过宿主代理 `-http-proxy` 传入）。
- 模拟器按登记机制即开即用、用完保存快照关机（释放约 6 GB 内存）：最后一份登记结束后满 5 分钟（`ZETA_EMU_GRACE_SEC`，默认 300 秒）无人登记则自动关机，下次快照恢复约 15–25 秒。关机记录在 `$XDG_RUNTIME_DIR/zeta-emu-stop.log`。
- 登记方式：
  - `phone-run` 自动按进程登记，运行结束撤销。
  - 直接用 `install.sh`、`vd` 时，`tools/emu start` 记一份 15 分钟登记（每次调用顺延），测完跑 `tools/phone-lock --release` 一并撤销。
  - 其他项目使用时用 `ZETA_EMU_FOR=<名字> tools/emu start` / `tools/emu release`，或 `tools/emu hold -- <命令>`；人工操作窗口（扫码、登录）先跑 `tools/emu hold`，Ctrl-C 结束。
  - `tools/emu status` 查看当前登记；仍有他人登记时 `tools/emu stop` 会拒绝。
- 如果其他项目带着不同代理启动了模拟器，`tools/emu` 会提示，离线假 Claude 测试不受影响，需联网时先 `tools/emu stop` 再重开。

### SukiSU Root 补丁
- 模拟器 root 采用 SukiSU（KernelSU 分支）LKM 模式，使用对应架构（`x86_64`）的 `ksud` 与 `android16-6.12` 内核模块（`.ko`）。
- 始终以原始 `system-images/android-37.0/google_apis/x86_64/ramdisk.img.stock` 为输入源执行 `ksud boot-patch --ramdisk`（未内嵌模块时附 `-m <lkm.ko>`）输出覆盖 `ramdisk.img`；仅在 SDK 更新系统镜像后重新备份 `ramdisk.img.stock`。更换管理器分支或切换版本重启前，先删除模拟器内的 `/data/adb/ksud`（防止旧版本号导致卡第二屏）并清理旧的 `default_boot` 快照，冷启动验证后再执行 `tools/emu stop` 立即保存新快照。
- 在 SukiSU 管理器中为「Zeta 测试」授予一次超级用户，后续重装测试版无需再次授权。SukiSU-Nova 内核模块在 `on_boot_completed` 前触发 `packages.list` 变动会跳过按包清理（`boot not completed, skip prune`），但开机完成后若 `packages.list` 读取异常或未包含授权包，仍可能将 `/data/adb/ksu/.allowlist` 写回为仅含 8 字节文件头的空名单。
- 模拟器上已安装 `com.dzshzx.zeta.dev` 时，`tools/emu start` 开机后会自动以该应用的 uid 校验 `su -c "id -u"`；缺失授权时报错并打印恢复步骤（不带命令的 `tools/emu hold` 仅警告，便于开窗进 SukiSU 管理器重新授权后执行 `tools/emu stop` 保存快照）。

### MiSans 字体配置
- 模拟器语言设为简体中文（`persist.sys.locale=zh-Hans-CN`），字体通过 KernelSU 模块替换为手机的 `MiSansVF.ttf`。
- `/system/etc/font_fallback.xml` 与 `fonts.xml` 的 `sans-serif`、`zh-Hans` 组照手机配置编写（简体中文组保留 Noto Serif 衬线回退），各字重 `wght` 轴值比手机配置加 50（补偿 HyperOS 运行时的「字体粗细」加粗）。
- 模块在 `post-fs-data.sh` 中自行挂载：因 `/data` 支持大小写不敏感不能作为 overlayfs 下层，须先把字体拷到 `/dev` 再叠挂到 `/system/fonts`，两份 XML 直接 bind mount。注意同一字体族内同一字重不能重复出现（否则 `FontManagerService` 报 `already been added` 导致 `system_server` 无法启动），修改 `zh-Hans` 时须替换原有 Noto Sans 条目而非前插。

## 2. 并行开发与设备占用锁

- 多个 `worktree` 并行构建时，`tools/gradle` 默认串行执行（`ZETA_GRADLE_SLOTS` 默认为 `1`），其余自动排队；需要并发构建时可显式调大该环境变量。
- 在 agent 会话中，Gradle 守护进程与 `tools/emu` 启动的模拟器各自运行在独立的 systemd 内存分组中（`tools/own-scope.sh`），避免单个会话触发内存上限波及其他构建或共享模拟器；排查用量用 `systemctl --user status 'zeta-gradle-*' 'zeta-emu-*'`。
- 每台设备的每个包名（模拟器测试版、手机测试版、手机正式版）各有一把独占的设备占用锁（`tools/phone-lock`）：
  - `tools/phone-run` 按先来先到排队获取占用锁，脚本内调用的 `vd` 继承该锁。
  - 主会话在 `phone-run` 外直接运行 `tools/install.sh` 或 `tools/vd` 时，工具会先尝试加锁，若已被占用则以退出码 75 失败（15 分钟无操作自动过期），用完跑 `tools/phone-lock --release` 释放。
  - 占用者名称取 `ZETA_PHONE_OWNER`（默认 `main`）；子代理一律使用独立的 `ZETA_PHONE_OWNER=<任务名>`，经 `tools/devicetest` 或 `tools/phone-run` 排队操作设备。

## 3. 测试版与正式版隔离

- 正式版（`com.dzshzx.zeta`）与测试版（`com.dzshzx.zeta.dev`）可在手机上共存，互不替换。两个包共用同一个 Debian 与 Linux 用户，Claude Code 会话和登录态共享，测试版创建的测试会话须在测完后删除。
- Zeta 自身在 Linux 里的目录按包隔离（正式版 `~/.cache/zeta`、`~/.config/zeta`，测试版 `zeta-dev`，经环境变量 `ZETA_NAME` 传入），两包不会互相接管或清理后台对话。包名相关组件一律从 `AppVariant` 读取，不写死包名。
- `am force-stop <包名>` 会触发 AOSP `onPackagesForceStoppedLocked` 将该包从无障碍启用列表中移除，正式版操作红线见 `AGENTS.md`（`vd stop` 对正式版也只关虚拟屏）。测试版测完后由 `vd stop` 停止并恢复 `prefs-set` 修改过的设置。

## 4. 测量脚本（`tools/phone-run`）

回归测试都是仪器测试（第 5 节）；`tools/phone-run` 只跑 `tools/phone-probes/` 里的测量、截图脚本。

调用方式：
```bash
ZETA_PHONE_OWNER=<任务名> [ZETA_DEVICE=phone [ZETA_ALLOW_PHONE_MAIN=1]] tools/phone-run [--no-build] <脚本>
```

- 在排队外完成测试版构建与启动模拟器，随后排队拿锁；轮到后装包、在后台虚拟屏冷启动 Zeta、将 Zeta 的「主屏」指向测试屏并等待 10 秒，然后限时执行脚本（`ZETA_PHONE_RUN_TIMEOUT`，默认 300 秒）。
- 需弹出系统输入法的测试在脚本中写一行 `# phone-run: --main`，改在设备主屏冷启动（输入法只服务全局焦点所在的屏）。模拟器上直接跑；手机的主屏是用户在用的，须先经维护者同意占用主屏，再加 `ZETA_ALLOW_PHONE_MAIN=1`（只认 `1`），不加时 `phone-run` 开跑前就拒绝。这个开关经环境变量传给脚本里调用的 `vd`，脚本不用改。
- 结束时自动截 `final.png`、收集崩溃日志 `crash.txt`、执行 `vd stop` 清理测试版并释放占用锁。退出码 `124` 为脚本超时，`75` 为排队超时。
- 脚本运行目录为 `build/phone-run/<时间>`，可用 `vd <命令>`、`android '<命令>'` 以及 `$PKG`、`$DISPLAY_ID`、`$ZETA_ROOT`。测量、截图脚本放 `tools/phone-probes/`，可先 `source tools/phone-probes/lib.sh` 复用 `send`、`find_log`、`wait_result`、`HOSTS` 等工具函数，假 Claude 的剧本放 `tools/phone-probes/fake/`。

### 几个专项脚本
- **远程主机**：仪器测试 `RemoteHostTest`（经 Debian 的 OpenSSH 连 `127.0.0.1:8022`，验应用经 su 在 chroot 里起 ssh）、`RemoteDirectTest`（直连，验密钥存进 AndroidKeyStore、冷启动后解密直连）、`RemoteNetworkChangeTest`（模拟器开关飞行模式，验系统的网络回调让 Zeta 关掉主连接）。重连、同一托管进程这些由 `hub/remote_e2e_linux_test.go` 等 Go 端到端测试管。把设备自己的回环 sshd 当远程主机只在模拟器上做（仪器测试只在模拟器上跑）：手机 Debian 的 sshd 与 `authorized_keys` 是用户在用的。
- **三条链路的延迟**：`tools/phone-probes/remote-latency.sh`（经 `core/diag/LatencyBench` 测量；手机上的远程链路用真实主机，`LATENCY_ALIAS`；`NETWORK=cellular` 仅手机测蜂窝，带 10 分钟恢复 Wi-Fi 兜底，勿在用户使用手机时运行）。
- **流式输出性能**：`tools/phone-probes/stream-cpu.sh`、`tool-wait-cpu.sh`（同一设备交替跑改动前后对比，模拟正式版加 `ZETA_R8=1`；帧率看真机，模拟器受 GPU 模拟限制约 25 fps）。
- **zeta-hub 子进程意外退出**：仪器测试 `HubExitTest`（经 root `kill -9` 子进程，验应用进程跟着退出、系统把应用重新拉起、无障碍服务仍启用）。连续启动失败的计数、运行日志和诊断页由 `ZetaHubClientTest`、`HubExitLogLinesTest`、`HubExitsPageTest` 管。

### 验收测试
- 用法：`ZETA_PHONE_OWNER=<任务名> tools/acceptance [--all | --list | 项目名…]`，只在模拟器上跑。`devicetest/` 里的每个仪器测试类（文件名以 `Test.kt` 结尾）是一项，项目名是类名去掉 `Test` 的短横线写法（`LocalChatTest` 是 `local-chat`）。规则表里改了仪器测试类只影响它那一项，改了 `devicetest/` 的辅助库和构建配置影响全部仪器测试类。其中 `local-chat`（本机 Debian 对话：假 Claude 答三轮，其中一轮真调手机工具）是所有对话主干改动都跑的一项。
- 不带参数时只跑这次改动影响得到的项：改动的文件（相对 `origin/master` 的分叉点，和合入前检查用同一份算法，`scripts/changed-files.sh`）对着 `tools/acceptance` 里的规则表挑。文档、别的端、测试代码影响不到任何一项，这时不构建、不碰设备；Antigravity 和界面的改动只跑 `local-chat`；对话主干（核心、中枢、Android 其余代码）跑 `local-chat`、`remote-host`；远程连接、进程与启动、存在设备上的数据、悬浮层、数字助理、手机工具、输入栏、磁盘镜像各加跑自己那几项；设备工具、构建配置和规则表里没写的路径全部都跑。改动为空（在 master 自己的提交上）时也全部都跑。`--list` 只打印会跑哪几项、各因为哪个文件。
- 同时按规则表 `manual_rules` 列出本次改动命中的手动验证项（步骤见 `docs/manual-checks.md`）；若规则里的标识与清单三级标题对不上，`tools/acceptance` 直接报错。
- `--all` 不看改动跑全部各项，每晚核对和发版前用；给了名字只跑那几项，失败后单独重跑用。规则表漏掉的间接影响只有全部跑一遍才看得出来，发现一处就把那个路径补进规则表。
- 每晚核对：`tools/nightly-acceptance` 在专用的 worktree（`${XDG_DATA_HOME:-~/.local/share}/zeta-nightly-acceptance`，头一回自动建）里检出 `origin/master`，跑 `tools/acceptance --all`。维护者的机器上由定时任务每晚跑一次，有一项失败就发告警邮件；也可以手动跑。CI 的 runner 账户用不了模拟器，所以它不在每晚的 CI 里。
- 测试版和测试包只构建一次，选中的类一起交给一次 `tools/devicetest --no-build`（一个类里的测试都过才算这一项通过，用时是这些测试之和），不在第一个失败处停。结束时打印每项的结果、用时和产物目录（也存在 `build/acceptance/<时间>/summary.txt`，完整输出在同目录的 `devicetest.log`），有失败时退出码为 1。
- 验收测试的各项都用假 Claude，结果不随账号、额度和网络变。要真 Claude 在本机 Debian 上答一轮时单独运行 `tools/phone-probes/real-claude.sh`（真机出口核对用它）。

### 升级测试
- 数据能不能被新版本读出来，由固定样例测：`hub/settings/testdata/upgrade-v0.7.35/` 保存基线正式版（`v0.7.35`）写出的持久化数据（`files/hub/zeta.json`、`files/hub/zeta_drafts.json`、`home/.config/zeta-dev/pinned` 与 `shared_prefs/zeta.xml`），Go 的 `TestReadsDataFromPreviousRelease`、`TestReadsPinsFromPreviousRelease` 和 Robolectric 的 `UpgradeFixtureTest` 读它核对五类数据。动了存在设备上的数据的格式时，在样例里补上对应的字段和断言；旧格式不再需要兼容时，再换用新版本写出的样例。
- 仪器测试 `UpgradeTest` 只验覆盖安装这件系统行为。用法：`ZETA_PHONE_OWNER=<任务名> tools/devicetest UpgradeTest`，`tools/devicetest` 跑它（或跑全部）时自己经 `tools/tag-apk` 准备上一个正式版的包并推到模拟器上（设备上已有同一份就不再推）。
- 「上一个正式版」是当前提交之前最近一个 `vX.Y.Z` tag 的代码按测试版构建的包：模拟器上只有测试版，正式版签名不同、不能和测试版互相覆盖安装。`tools/tag-apk [vX.Y.Z]` 在临时 worktree 里按 tag 构建，缓存到 `~/.cache/zeta/tag-apk/<tag>.apk`（同一个 tag 只编一次），打印路径；`ZETA_UPGRADE_FROM=vX.Y.Z` 让测试从别的 tag 升级。
- 测试先装上一个正式版，覆盖安装当前构建（测试包自己给自己插桩，换装测试版不结束测试进程），核对数据目录里的记号文件内容和所有者不变，uid、通知权限、数字助理角色、无障碍服务都还在，新版本能冷启动。换装时被系统拿掉的无障碍服务只追加回测试版这一项。

### 假 Claude 与 Haiku 默认测试模型
- **假 Claude**：仅验证界面、胶囊、通知、悬浮层、结果卡片或手机工具调用结果时，仪器测试用 `FakeClaude.play(turn(...))`（见第 5 节），测量脚本用 `vd fake <剧本>`，测试版会改用 `tools/fake-claude/fake-claude.sh` 按剧本回复（支持文字、思考、真调手机工具、等批准、等仪器测试 `FakeClaude.mark` 放下的标记、报错与打断），不写会话记录；`ZetaRule`、`vd stop` 自动清理恢复，正式版永远用真 Claude。测量脚本的剧本在 `tools/phone-probes/fake/`；升级 Claude Code 后跑 `go test ./helper/tests/contract/fakeclaude` 核对协议一致性。
- **真 Claude 测试默认用 Haiku 5.5**：测试版启动真 Claude 时，新建且未指定模型的对话会由 `host-run`（`helper/host`）自动补上 `--model claude-haiku-5-5`（走中转、续接旧会话、分支、对话内显式选模型、数字助理/定时任务指定模型时不补）。正式版不自动补参数，若需在正式版真跑一轮，须先在对话模型菜单中手动选 Haiku。

## 5. 仪器测试（`devicetest/`）

模拟器上的回归测试都是 Android 仪器测试（instrumented tests）：一次运行只构建、安装一次，各测试在同一次 `am instrument` 里依次跑，测试之间不冷启动（见下文「测试之间不冷启动」）。

### 怎么跑
```bash
ZETA_PHONE_OWNER=<任务名> tools/devicetest [--no-build] [--repeat <遍数>] [类名[#方法] …]
```
- 构建一次（`:app:assembleDebug :devicetest:assembleDebug`，在排队之外），排队拿模拟器的锁（和 `tools/phone-run` 同一套 `tools/phone-lock`、`tools/emu` 登记），测试版和测试包和设备上的不一样才装，然后一次 `am instrument` 跑完选中的测试。不给类名时跑全部；类名写短名（`LocalChatTest`）或全名都行，`类名#方法` 只跑一个方法。`--repeat 3` 在一次排队里连续运行 3 遍（每遍一次 `am instrument`），一遍没过也跑完，最后列出各遍的结果；新测试「连续运行 3 遍都过」用它，不用排 3 次队。
- 只在模拟器上跑，设了 `ZETA_DEVICE=phone` 直接拒绝。整次运行限时 `ZETA_DEVICETEST_TIMEOUT`（默认 600 秒，`--repeat` 时按每遍计），排队上限 `ZETA_PHONE_RUN_WAIT`（默认 2700 秒，超时退出码 75），每个测试另限 120 秒（`ZetaRule`）。
- 产物在 `build/devicetest/<时间>/`：`run.log`（全部输出，含构建、装包、每个测试的用时）、`instrument.txt`（`am instrument -r` 的原始输出；`--repeat` 连续运行多遍时为 `instrument-<遍>.txt`）、`summary.tsv`（每个测试一行：类、方法、结果、毫秒、第几遍）、失败测试的现场 `<类>.<方法>-screen.png`（主屏截图）、`-ui.xml`（界面树）、`-windows.txt`（`dumpsys window windows`）、`-nodes.txt`（Zeta 自己读到的控件，含悬浮层）、`-events.jsonl`（测试版运行日志末尾）、`-logcat.txt`（测试版进程的 logcat；`--repeat` 连续运行多遍时各遍现场分放在 `<遍>/` 子目录下），以及测试版或测试包崩溃时的 `crash.txt`。慢在哪一步看 `trace.txt`（logcat 的 `ZetaDeviceTest` 标签）：每条 shell 命令、每次等待各一行，带毫秒。
- 收尾照样跑 `tools/vd stop`：测试进程半路没了时，由它照设备上记下的原值改回设置、撤下假 Claude、force-stop 测试版。

### 怎么做到的
- 测试包 `com.dzshzx.zeta.devicetest`（`com.android.test` 模块，`targetProjectPath = ":app"`）自己给自己插桩、跑在自己的进程里：测试版是另一个进程，测试可以 force-stop、冷启动它而不把自己杀掉（Macrobenchmark 的做法）。测试代码不链接测试版的类，只经 shell、界面和文件跟它打交道。
- root：`tools/devicetest` 经 adb 以 root 跑 `am instrument`（模拟器的 adbd 是 root），`am instrument` 那个进程持有 UiAutomation 的连接，`UiAutomation.executeShellCommandRwe` 的命令在它里面执行，所以也是 root（`u:r:su:s0`）。测试包不用在 SukiSU 里授权；仅测试版启用的入口（如开新对话与打开主机页的启动参数、计时器调短，见下）均受 `BuildConfig.TEST_BUILD` 控制，正式版里该开关为常量 `false`。
- 测试版开在模拟器的主屏（屏号 0）上，不建虚拟屏：模拟器的主屏没人用，UiAutomator、输入法都只认主屏；Zeta 的「主屏」（悬浮层、手机工具）也就是它，不用改 `phoneDisplay`。

### 怎么写
测试放在 `devicetest/src/main/kotlin/com/dzshzx/zeta/devicetest/`，一个主题一个类，类名以 `Test` 结尾（对应的验收项目名见上面「验收测试」）。每个类挂 `@get:Rule val zeta = ZetaRule()`。辅助库在同目录的 `kit/`：

| 写法 | 做什么 |
|---|---|
| `ZetaRule()` | 开头把中枢设置 `backend` 定成 `local`（`HubPrefs.baseline`，不记原值、不改回：模拟器上的测试版只给测试用）、备好测试版（见下面「测试之间不冷启动」）、放记号（`FakeLog` 只认比它新的托管日志）；失败时存现场；结束时收回干净状态并核对 |
| `@ColdStart` | 挂在类或方法上：这个测试自己冷启动测试版（先改设置再 `Zeta.coldStart()`） |
| `Zeta.newChat()`、`Clean.leftovers()`、`Clean.reset()` | 开空的新对话（测试版认启动参数 `com.dzshzx.zeta.extra.NEW_CHAT`，不走菜单）；列出不干净的东西；收回干净状态（`ZetaRule` 已经在每个测试前后用） |
| `Zeta.coldStart()` | force-stop 后在主屏打开测试版，等聊天页的输入框出来 |
| `Zeta.launch(参数名 to 值…)`、`Zeta.forceStop()` | 打开（已在跑就拉到前台，可带启动参数：`Zeta.EXTRA_NEW_CHAT`、`EXTRA_SETTINGS_HOST`、`EXTRA_SETTINGS_PAGE`、`EXTRA_CONVERSATION`；开新对话、打开主机页两个只有测试版认，开关 `BuildConfig.TEST_BUILD`）、结束测试版 |
| `Zeta.send(文字)` | 在输入框里填好（任意文字，不限 ASCII）、点发送，等输入框清空才算发出 |
| `Zeta.background()` | 主屏上盖一个「系统跟踪」，等测试版不在前台、界面也停下 |
| `Zeta.hasWindow(标题)` | 窗口列表里有这个标题的窗口（悬浮层 `ZetaCapsule`、`ZetaResultCard` 等） |
| `Zeta.displaysWith("包名/")`、`Zeta.pid()`、`Zeta.hubPid()`、`Zeta.alive(进程号)`、`Zeta.resumed()`、`Zeta.uiStopped()`、`Zeta.events()` | Activity 在哪几块屏、进程、zeta-hub 子进程、前台与否、运行日志 |
| `Nodes.on(屏号)`、`Nodes.matching(正则)`、`node.tap()` | 测试版自己的无障碍服务读到的控件（`core/diag/UiNodes`，含悬浮层；UiAutomator 读不到悬浮层） |
| `Device.ui` | 主屏上的 UiAutomator（`UiDevice`），读点 Zeta 自己的界面 |
| `Device.sh(脚本)`、`Device.run(脚本)` | 以 root 跑一段 shell（可多行），`sh` 失败即断言失败、`run` 返回输出与退出码；脚本里的命令不要读标准输入 |
| `Device.writeFile(路径, 字节)`、`Device.screenshot(路径)` | 以 root 写设备上的文件、截主屏 |
| `Zeta.whileStopped(脚本)`、`Zeta.putFile(路径, 字节)` | 停下测试版、跑脚本或改它的数据文件、再停（防系统半路把它拉起来、读到旧数据又写回去）；文件已在时原地写，保住所有者与 SELinux 标签 |
| `ZetaPrefs.set("键" to 值)`、`HubPrefs.set("键" to 值)`、`HubPrefs.get("键")` | 改 Android 设置（`zeta.xml`）、中枢设置（`files/hub/zeta.json`），同 `vd prefs-set`、`vd hub-prefs-set`：改完测试版是停着的，再 `coldStart()` 生效；`ZetaRule` 结束时改回 |
| `FakeClaude.play(turn(标题, Step.text(…), Step.phone("open_app", "app" to …), Step.wait("标记"), Step.error(…, 529)))`、`FakeClaude.mark("标记")` | 放假 Claude 和剧本（步骤写法见 `tools/fake-claude/fake-claude.sh` 开头）、放下剧本等的标记；剧本写在测试里，不另放 `.jsonl` |
| `FakeLog().awaitResult(n, 毫秒)`、`.toolResults()`、`.lines(type)` | 这次测试里假 Claude 的托管日志：等第 n 轮结束、取工具结果 |
| `waitFor(说明, 毫秒) { 值或 null }`、`waitUntil(说明, 毫秒, seen = { 现场 }) { 条件 }`、`within(说明, 毫秒) { 条件 }` | 等事件；`seen` 给了时，等不到的失败信息带上当时看到的现场 |

**等事件，不等秒数**：要等的东西（控件出来、窗口挂上或收起、进程起来或没了、日志里出现某一行）一律写成 `waitUntil("说明", 上限) { 条件 }`，条件成立马上往下走，上限只是失败的兜底；等不到还要重试的用 `within`（返回 false 不失败）。不写 `Thread.sleep`、`SystemClock.sleep`。每次运行开头把模拟器的动画时长定好（窗口、切换动画关掉，其余 1 倍；被调成 10 倍时每次点按要卡 3 秒，动画途中的点按还会丢）。UiAutomator 已设成不等界面空闲（Zeta 流式出字、转圈时界面一直不闲，默认每一步白等 10 秒），要等的明着等。`By…` 选择器每次新建：它的 `text()`、`desc()` 是改自己再返回自己，存成字段共用会把条件越叠越多。

**测试之间不冷启动**：一次运行（一次 `am instrument`）里只在第一个测试前冷启动测试版，之后的测试接着用开着的测试版，靠「干净状态」隔离，不靠杀进程。每个测试开跑时测试版已经在主屏前台、停在一个空的新对话上，测试里直接 `Zeta.send(…)`，不用再 `coldStart()`。`ZetaRule` 每个测试结束后收回干净（`Clean.reset`）：撤下假 Claude 并等它退出（它的托管日志不再变，下一个测试的 `FakeLog` 不会认错）、改回改过的设置、移走主屏以外的屏上别的应用的任务（手机工具在后台屏幕上开的）、把测试版拉回前台开一个新对话、等 Zeta 的悬浮窗口（`ZetaCapsule`、`ZetaResultCard`、`ZetaEdgeGlow`、`ZetaGestureIndicator`）收起。只收拾 `Clean.leftovers` 列出来的项，已经干净就直接返回；然后再核对一遍，还剩什么就让这个测试失败、说出剩下的是什么，并结束测试版，下一个测试冷启动；开跑前也核对一遍。测试失败、收尾出错时一律结束测试版，下一个测试冷启动；测试版停着时（系统可能马上把它的进程拉起来，但没有界面）收尾不核对它的界面，开跑时测试版不在前台就冷启动。
- 要改设置、调短计时器的测试：在类或方法上挂 `@ColdStart`，`ZetaRule` 在它之前只结束测试版、不打开，测试自己先改设置再 `Zeta.coldStart()`。没挂的测试也可以照旧调 `Zeta.coldStart()`，只是白启动一次。改过的设置在测试结束时改回，改回会结束测试版，下一个测试冷启动。
- 测试自己开的页面、菜单不用自己关：收尾时最多按 3 次返回键退回聊天页再开新对话；退不回去就算收不干净。测试把测试版压到后台、开了别的应用也一样，收尾会把测试版拉回前台。
- 会串到下一个测试、收尾又收不掉的状态（比如要等很久才收起的悬浮窗口），在测试里自己收掉或调短计时器，不要留给下一个测试。

**计时器调短**：测试里要等的几个产品计时器在测试版里可以调短（`app` 的 `core/TestTimers.kt`；正式版里开关 `BuildConfig.TEST_BUILD` 是常量 false，不认），测试照样验同一件系统行为，只是不用干等：

| `TestTimer` | 正式版的时长 | 管什么 |
|---|---|---|
| `BridgeLinger` | 30 秒 | 外部入口的胶囊在最后一个调用结束后停留多久 |
| `HubStable` | 30 秒 | zeta-hub 子进程运行满多久算稳定、连续启动失败归零 |
| `AgentDisplayIdle` | 10 分钟 | 一轮结束后后台屏幕闲置多久睡下 |

写法：测试挂 `@ColdStart`，先 `shortenTimers(TestTimer.BridgeLinger to 2_000)`，再 `Zeta.coldStart()`（测试版进程起来时读一次）；测试结束随 `ZetaRule` 改回。要调短别的计时器时，在 `app/src/shared/kotlin/com/dzshzx/zeta/core/TestTimer.kt` 加一项（应用和设备测试两边都编进这一份），用处改成 `TestTimer.<名字>.ms(默认值)`。

**新写一个测试**：失败信息写清楚在等什么、看到的是什么；失败现场由 `ZetaRule` 自动保存，测试只需断言结果。新测试在模拟器上连续运行 3 遍都过（`tools/devicetest --repeat 3 类名`），再和同一区域的别的测试类连在一起跑一遍（看前后不串）；新类要在 `tools/acceptance` 的规则表里写进它那一组。

## 6. 虚拟屏工具（`tools/vd`）

`tools/vd` 是 `tools/vdisplay` 下的 Go 工具（不带参数运行打印全部子命令），用于在后台虚拟屏（`1220×2656`）上驱动测试版，不打扰用户主屏。

- **控件定位**：优先用 `vd tap-text <正则>` 与 `vd nodes [正则]`（经测试版无障碍服务 `core/diag/UiNodes` 读取，包含悬浮层胶囊与结果卡片，避免 uiautomator 冲突）。
- **主屏（`--main`）**：`launch`、`nodes`、`tap-text`、`shot` 带 `--main` 时对设备的主屏做。模拟器上随便用；手机上只读截图 `vd shot --main` 不用开关，其余三个要经维护者同意占用主屏后设 `ZETA_ALLOW_PHONE_MAIN=1`（与 `phone-run` 认同一个开关），不设时拒绝。
- **输入与动画**：冷启动后等约 10 秒再输入。`vd text` 仅支持 ASCII。若出现打字极慢或丢字，查 logcat 是否有 `Excessive delay in interceptKeyBeforeQueueing` / `Timed out waiting for animations`（多为主屏有应用动画卡死，例如 SukiSU 管理器，`am force-stop` 该应用即可）。
- **切后台与白屏排查**：切后台可在虚拟屏启动另一个 activity（如 `am start --display <屏号> -n com.android.traceur/.MainActivity`），拉回用 `vd launch`；自己调 `am start` 必须带 `--display <屏号>`。截图一片白时先查 `dumpsys activity activities`，确认是用户把 Zeta 切回主屏，还是 MIUI GreezeManager 冻结（`reason=tobg`，`vd launch` 可解冻）或一键清理。
- **读写设置与触发 Intent**：
  - 读 Android 设置用 `vd prefs <键名…>`（或 root 查 `/data/user/0/<包名>/shared_prefs/zeta.xml`，只 grep 键名，勿整份 cat）；读中枢设置用 `vd hub-prefs [键名]`（`/data/user/0/<包名>/files/hub/zeta.json`）。
  - 临时改设置用 `vd prefs-set`（Android 独有键）和 `vd hub-prefs-set`（中枢键，首次改动自动备份原状态，`vd stop` 自动恢复）。
  - 通过 Intent 传入文件：`am start --display <屏号> -n <包名>/com.dzshzx.zeta.ui.MainActivity -a android.intent.action.SEND -t <mime> --eu android.intent.extra.STREAM file:///data/user/0/<包名>/files/<名字>`。
  - 触发通知栏停止：`am startservice -n <包名>/com.dzshzx.zeta.core.AgentService -a <包名>.action.STOP`。

## 7. 完工标准

每一个工作项都按下面几条验收提交：

- `wt check` 通过；改动涉及 Robolectric 测试、Go 端到端或桌面预览逻辑时，合入前补跑对应测试类或包（全量回归由每晚 `ci.yml` 兜底）。
- 新写的测试按「测试分层」归位：纯逻辑单测保持无 Robolectric 依赖、无真实 SSH/假 Claude 依赖以直接进入快速合入前检查；需要 Android 框架的测试标 `@Category(RobolectricTests::class)`，需要真子进程/预览渲染的 Go 测试经公共夹具或 `testing.Short()` 归入全量层。
- 验收测试里受这次改动影响的项通过：不带参数跑 `tools/acceptance`，它按改动的文件挑项（见上文「验收测试」），说影响不到任何一项时不用跑。
- `tools/acceptance` 列出了要维护者手动验的项时，在汇报里写明是哪几项（标识和 `docs/manual-checks.md` 里的步骤），交维护者在手机上验；不自己在手机上跑。
- 动了存在设备上的数据（设置、设备清单、置顶、草稿、常用指令）的格式时：升级固定样例里补上对应字段和断言（见上文「升级测试」）；没挑出升级测试时把那个路径补进 `tools/acceptance` 的规则表。
- 用新的一份替换旧的一份时，旧的在同一次合入里删掉，没删不算完成。
- 一项在一个会话里做完；做不完的，已建 `docs/task/` 方案的在任务文件里更新进度，其余拆成几项写回 `TODO.md`。
