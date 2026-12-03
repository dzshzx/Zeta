# Zeta 设备测试与模拟器参考

本文记录测试分层、Android 模拟器环境搭建、并行开发与设备占用锁、`tools/phone-run`、`tools/vd` 及假 Claude 剧本的详细用法，以及每个工作项的完工标准。

## 测试分层

一项检查放在哪一层，看它验的是谁的行为、在哪验才算数：

1. **Zeta 自己的逻辑和界面**：不用设备。跨端逻辑写 Go 测试（`helper/`、`client/`、`hub/`，需要真核心时用假 Claude 起端到端），Android 的界面和平台接线写 Robolectric 单元测试（`app/src/test/`）。合入前检查每次都跑。
2. **原生 Android 就能代表的系统行为**（悬浮窗挂上、虚拟屏开、覆盖安装、force-stop、root 与挂载、真实输入法和相机等）：写设备脚本放 `tools/phone-tests/`，只在模拟器上跑，脚本只验这一段系统接线，逻辑留给第 1 层。成套验收（`tools/acceptance`）按改动挑着跑，每晚全跑。
3. **查实过澎湃系统（HyperOS）和原生 Android 不一样的**：系统结束与拉起进程、通知与超级岛、默认助理与语音识别、小米自带应用与数据。模拟器上没有这些行为，测试也不在手机上自动跑，由维护者手动验，清单和步骤在 `docs/manual-checks.md`。Zeta 对这些系统行为怎么应对，在第 1 层用模拟的系统输入测（例如给出退出原因 SwipeUpClean）。

判断第 2 层还是第 3 层只看有没有查实过的差别：没查实过的（密钥库、arm64、相机、输入法、网络切换等）留在模拟器上测；模拟器上测过、手机上却出了不一样的问题，查清是澎湃系统的行为差别后，才把那一项挪进手动清单，并在提交说明里写明证据。

测量和截图这类不是回归测试的设备脚本放 `tools/phone-probes/`（流式输出与等工具时的 CPU、三条链路的延迟、README 截图、R8 冒烟、用真 Claude 答一轮），按需单跑，不进成套验收。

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
- 模拟器 root 采用 SukiSU Ultra（KernelSU 分支）LKM 模式，管理器 APK 内含 x86_64 的 `ksud` 与 `android16-6.12` 模块。
- 对 SDK 的 `system-images/android-37.0/google_apis/x86_64/ramdisk.img` 执行 `ksud boot-patch --ramdisk --kmi android16-6.12` 打补丁（原件保留为 `ramdisk.img.stock`）；SDK 更新镜像后须重新打补丁。
- 在 SukiSU 管理器中为「Zeta 测试」授予一次超级用户，后续重装测试版无需再次授权。

### MiSans 字体配置
- 模拟器语言设为简体中文（`persist.sys.locale=zh-Hans-CN`），字体通过 KernelSU 模块替换为手机的 `MiSansVF.ttf`。
- `/system/etc/font_fallback.xml` 与 `fonts.xml` 的 `sans-serif`、`zh-Hans` 组照手机配置编写（简体中文组保留 Noto Serif 衬线回退），各字重 `wght` 轴值比手机配置加 50（补偿 HyperOS 运行时的「字体粗细」加粗）。
- 模块在 `post-fs-data.sh` 中自行挂载：因 `/data` 支持大小写不敏感不能作为 overlayfs 下层，须先把字体拷到 `/dev` 再叠挂到 `/system/fonts`，两份 XML 直接 bind mount。注意同一字体族内同一字重不能重复出现（否则 `FontManagerService` 报 `already been added` 导致 `system_server` 无法启动），修改 `zh-Hans` 时须替换原有 Noto Sans 条目而非前插。

## 2. 并行开发与设备占用锁

- 多个 `worktree` 并行构建时，`tools/gradle` 最多同时运行 2 个构建（`ZETA_GRADLE_SLOTS`），其余自动排队。
- 在 agent 会话中，Gradle 守护进程与 `tools/emu` 启动的模拟器各自运行在独立的 systemd 内存分组中（`tools/own-scope.sh`），避免单个会话触发内存上限波及其他构建或共享模拟器；排查用量用 `systemctl --user status 'zeta-gradle-*' 'zeta-emu-*'`。
- 每台设备的每个包名（模拟器测试版、手机测试版、手机正式版）各有一把独占的设备占用锁（`tools/phone-lock`）：
  - `tools/phone-run` 按先来先到排队获取占用锁，脚本内调用的 `vd` 继承该锁。
  - 主会话在 `phone-run` 外直接运行 `tools/install.sh` 或 `tools/vd` 时，工具会先尝试加锁，若已被占用则以退出码 75 失败（15 分钟无操作自动过期），用完跑 `tools/phone-lock --release` 释放。
  - 占用者名称取 `ZETA_PHONE_OWNER`（默认 `main`），非 `main` 的子代理不得在 `phone-run` 外直接操作设备。

## 3. 测试版与正式版隔离

- 正式版（`com.dzshzx.zeta`）与测试版（`com.dzshzx.zeta.dev`）可在手机上共存，互不替换。两个包共用同一个 Debian 与 Linux 用户，Claude Code 会话和登录态共享，测试版创建的测试会话须在测完后删除。
- Zeta 自身在 Linux 里的目录按包隔离（正式版 `~/.cache/zeta`、`~/.config/zeta`，测试版 `zeta-dev`，经环境变量 `ZETA_NAME` 传入），两包不会互相接管或清理后台对话。包名相关组件一律从 `AppVariant` 读取，不写死包名。
- `am force-stop <包名>` 会导致系统从无障碍启用列表中移除该包（AOSP `onPackagesForceStoppedLocked`），因此**禁止对正式版执行 `force-stop`**（`vd stop` 对正式版也只关虚拟屏）。测试版测完后由 `vd stop` 停止并恢复 `prefs-set` 修改过的设置。

## 4. 设备脚本（`tools/phone-run`）

调用方式：
```bash
ZETA_PHONE_OWNER=<任务名> [ZETA_DEVICE=phone [ZETA_ALLOW_PHONE_MAIN=1]] tools/phone-run [--no-build] <脚本>
```

- 在排队外完成测试版构建与启动模拟器，随后排队拿锁；轮到后装包、在后台虚拟屏冷启动 Zeta、将 Zeta 的「主屏」指向测试屏并等待 10 秒，然后限时执行脚本（`ZETA_PHONE_RUN_TIMEOUT`，默认 300 秒）。
- 需弹出系统输入法的测试在脚本中写一行 `# phone-run: --main`，改在设备主屏冷启动（输入法只服务全局焦点所在的屏）。模拟器上直接跑；手机的主屏是用户在用的，须先经维护者同意占用主屏，再加 `ZETA_ALLOW_PHONE_MAIN=1`（只认 `1`），不加时 `phone-run` 开跑前就拒绝。这个开关经环境变量传给脚本里调用的 `vd`，脚本不用改。
- 结束时自动截 `final.png`、收集崩溃日志 `crash.txt`、执行 `vd stop` 清理测试版并释放占用锁。退出码 `124` 为脚本超时，`75` 为排队超时。
- 脚本运行目录为 `build/phone-run/<时间>`，可用 `vd <命令>`、`android '<命令>'` 以及 `$PKG`、`$DISPLAY_ID`、`$ZETA_ROOT`。回归脚本放在 `tools/phone-tests/`，放进去就是成套验收的一项（见下文）；测量、截图工具放 `tools/phone-probes/`。两处都可先 `source tools/phone-tests/lib.sh` 复用 `send`、`find_log`、`wait_result`、`HOSTS` 等工具函数。设备脚本只验第 2 层的系统接线（见「测试分层」），能在 Go 或 Robolectric 里测的断言不写进脚本。

### 几个专项脚本
- **远程主机**：`tools/phone-tests/remote-host.sh`（经 Debian 的 OpenSSH 连 `127.0.0.1:8022`，验应用经 su 在 chroot 里起 ssh）、`remote-direct.sh`（直连，验密钥存进 AndroidKeyStore、冷启动后解密直连）、`remote-network-change.sh`（模拟器开关飞行模式，验系统的网络回调让 Zeta 关掉主连接）。重连、同一托管进程这些由 `hub/remote_e2e_linux_test.go` 等 Go 端到端测试管。把设备自己的回环 sshd 当远程主机的脚本只在模拟器上跑，`lib.sh` 的回环辅助函数在手机上直接退出：手机 Debian 的 sshd 与 `authorized_keys` 是用户在用的。
- **三条链路的延迟**：`tools/phone-probes/remote-latency.sh`（经 `core/diag/LatencyBench` 测量；手机上的远程链路用真实主机，`LATENCY_ALIAS`；`NETWORK=cellular` 仅手机测蜂窝，带 10 分钟恢复 Wi-Fi 兜底，勿在用户使用手机时运行）。
- **流式输出性能**：`tools/phone-probes/stream-cpu.sh`、`tool-wait-cpu.sh`（同一设备交替跑改动前后对比，模拟正式版加 `ZETA_R8=1`；帧率看真机，模拟器受 GPU 模拟限制约 25 fps）。
- **zeta-hub 子进程意外退出**：`tools/phone-tests/hub-exit.sh`（只在模拟器上跑测试版，经 root `kill -9` 子进程，验应用进程跟着退出、系统把应用重新拉起、无障碍服务仍启用）。连续启动失败的计数、运行日志和诊断页由 `ZetaHubClientTest`、`HubExitLogLinesTest`、`HubExitsPageTest` 管。

### 验收测试
- 用法：`ZETA_PHONE_OWNER=<任务名> tools/acceptance [--all | --list | 项目名…]`，只在模拟器上跑。`tools/phone-tests/` 下的每个脚本就是一项（名字以 `lib.sh` 结尾的是共用函数库，不算），项目名是去掉 `.sh` 的文件名。其中 `local-chat`（本机 Debian 对话：假 Claude 答三轮，其中一轮真调手机工具）是所有对话主干改动都跑的一项。
- 不带参数时只跑这次改动影响得到的项：改动的文件（相对 `origin/master` 的分叉点，和合入前检查用同一份算法，`scripts/changed-files.sh`）对着 `tools/acceptance` 里的规则表挑。文档、别的端、测试代码影响不到任何一项，这时不构建、不碰设备；Antigravity 和界面的改动只跑 `local-chat`；对话主干（核心、中枢、Android 其余代码）跑 `local-chat`、`remote-host`；远程连接、进程与启动、存在设备上的数据、悬浮层、数字助理、手机工具、输入栏、磁盘镜像各加跑自己那几项；设备工具、构建配置和规则表里没写的路径全部都跑。改动为空（在 master 自己的提交上）时也全部都跑。`--list` 只打印会跑哪几项、各因为哪个文件。
- 同时列出这次改动碰到的手动验证项（规则表 `manual_rules`，步骤在 `docs/manual-checks.md`）。这几项交维护者在手机上验，不自动跑；规则里的标识和清单的三级标题对不上时 `tools/acceptance` 报错。
- `--all` 不看改动跑全部各项，每晚核对和发版前用；给了名字只跑那几项，失败后单独重跑用。规则表漏掉的间接影响只有全部跑一遍才看得出来，发现一处就把那个路径补进规则表。
- 每晚核对：`tools/nightly-acceptance` 在专用的 worktree（`${XDG_DATA_HOME:-~/.local/share}/zeta-nightly-acceptance`，头一回自动建）里检出 `origin/master`，跑 `tools/acceptance --all`。维护者的机器上由定时任务每晚跑一次，有一项失败就发告警邮件；也可以手动跑。CI 的 runner 账户用不了模拟器，所以它不在每晚的 CI 里。
- 测试版只构建一次，各项经 `tools/phone-run --no-build` 排队；不在第一个失败处停，脚本不存在的项记为失败。结束时打印每项的结果、用时和产物目录（也存在 `build/acceptance/<时间>/summary.txt`，各项完整输出在同目录的 `<项目名>.log`），有失败时退出码为 1。
- 验收测试的各项都用假 Claude，结果不随账号、额度和网络变。要真 Claude 在本机 Debian 上答一轮时单跑 `tools/phone-probes/real-claude.sh`（真机出口核对用它）。
- 各项之间不串：`phone-run` 在脚本开跑前在设备上放一个记号（`ZETA_RUN_MARK`），`lib.sh` 的 `find_log` 默认只认比它新的托管日志。托管目录不随 `vd stop` 删掉，前面各项留下的、已经答过的日志不会被后面的脚本当成自己的。

### 升级测试
- 数据能不能被新版本读出来，由固定样例测：`hub/settings/testdata/upgrade-v0.7.35/` 是上一个正式版写出的 `zeta.json`、`zeta_drafts.json`、`pinned` 与 `zeta.xml`，Go 的 `TestReadsDataFromPreviousRelease`、`TestReadsPinsFromPreviousRelease` 和 Robolectric 的 `UpgradeFixtureTest` 读它核对五类数据。动了存在设备上的数据的格式时，在样例里补上对应的字段和断言；发了新的正式版、旧格式不再需要兼容时，换成新版本写出的样例。
- 设备脚本只验覆盖安装这件系统行为。用法：`tools/tag-apk && ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/upgrade.sh`，只在模拟器上跑。
- 「上一个正式版」是当前提交之前最近一个 `vX.Y.Z` tag 的代码按测试版构建的包：模拟器上只有测试版，正式版签名不同、不能和测试版互相覆盖安装。`tools/tag-apk [vX.Y.Z]` 在临时 worktree 里按 tag 构建，缓存到 `~/.cache/zeta/tag-apk/<tag>.apk`（同一个 tag 只编一次），打印路径；`ZETA_UPGRADE_FROM=vX.Y.Z` 让脚本从别的 tag 升级。
- 脚本先装上一个正式版，覆盖安装当前构建，核对数据目录里的记号文件内容和所有者不变，uid、通知权限、数字助理角色、无障碍服务都还在，新版本能冷启动。换装时被系统拿掉的无障碍服务只追加回测试版这一项。

### 假 Claude 与 Haiku 默认测试模型
- **假 Claude**：仅验证界面、胶囊、通知、悬浮层、结果卡片或手机工具调用结果时，在脚本中先运行 `vd fake <剧本>`，测试版会改用 `tools/fake-claude/fake-claude.sh` 按剧本回复（支持文字、思考、真调手机工具、等批准、等 `vd fake --mark <名>` 标记、报错与打断），不写会话记录；`vd stop` 自动清理恢复，正式版永远用真 Claude。样例见 `tools/phone-tests/fake/`；升级 Claude Code 后跑 `FakeClaudeContractTest` 核对协议一致性。
- **真 Claude 测试默认用 Haiku 5.5**：测试版启动真 Claude 时，新建且未指定模型的对话会由 `zeta_host.sh` 自动补上 `--model claude-haiku-5-5`（走中转、续接旧会话、分支、对话内显式选模型、数字助理/定时任务指定模型时不补）。正式版不自动补参数，若需在正式版真跑一轮，须先在对话模型菜单中手动选 Haiku。

## 5. 虚拟屏工具（`tools/vd`）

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

## 6. 完工标准

每一个工作项都按下面几条验收提交：

- `wt land` 通过。
- 新写的检查放在它该在的那一层（见「测试分层」）：能在 Go 或 Robolectric 里测的不写成设备脚本。
- 验收测试里受这次改动影响的项通过：不带参数跑 `tools/acceptance`，它按改动的文件挑项（见上文「验收测试」），说影响不到任何一项时不用跑。
- `tools/acceptance` 列出了要维护者手动验的项时，在汇报里写明是哪几项（标识和 `docs/manual-checks.md` 里的步骤），交维护者在手机上验；不自己在手机上跑。
- 动了存在设备上的数据（设置、设备清单、置顶、草稿、常用指令）的格式时：升级固定样例里补上对应字段和断言（见上文「升级测试」）；没挑出升级测试时把那个路径补进 `tools/acceptance` 的规则表。
- 动了 `ios/`：过 SwiftLint。
- 用新的一份替换旧的一份时，旧的在同一次合入里删掉，没删不算完成。
- 一项在一个会话里做完；做不完就先拆成几项写回它所在的清单。
