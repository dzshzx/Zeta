# Zeta 设备测试与模拟器参考

本文记录 Android 模拟器环境搭建、并行开发与设备占用锁、`tools/phone-run`、`tools/vd` 及假 Claude 剧本的详细用法，以及每个工作项的交回标准。

## 1. 测试设备与 Android 模拟器

开发测试默认将测试版（`com.dzshzx.zeta.dev`）安装在本机 Android 模拟器上，只有必须真机验证的场景才切到手机（设置 `ZETA_DEVICE=phone`）。正式版（`com.dzshzx.zeta`）只在手机上安装。

### 镜像与规格
- 系统镜像：Android 17 x86_64（`android-37.0;google_apis;x86_64`，4K 页，GKI 内核 `android16-6.12`，含 arm64 转译；需 Emulator 37.2 以上）。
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

### 模拟器 vs 真机分工
- **模拟器可验**：对话通知的焦点参数、保活通知不带焦点参数、均未误带 `PROMOTED_ONGOING`（`alerts.sh`、`live-updates.sh`、`capsule-live.sh`）、KernelSU 授权流程、MiSans 字体与毛玻璃。
- **必须上真机（`ZETA_DEVICE=phone`）**：HyperOS 专属特性（电源键助理与 LSPosed 模块、小米语音识别、GreezeManager 冻结、超级岛实际样式）、真机性能/耗电/休眠，以及正式版。

## 2. 并行开发与设备占用锁

- 多个工作树并行构建时，`tools/gradle` 最多同时运行 2 个构建（`ZETA_GRADLE_SLOTS`），其余自动排队。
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
- 脚本运行目录为 `build/phone-run/<时间>`，可用 `vd <命令>`、`android '<命令>'` 以及 `$PKG`、`$DISPLAY_ID`、`$ZETA_ROOT`。回归脚本放在 `tools/phone-tests/`（可先 `source tools/phone-tests/lib.sh` 复用 `send`、`find_log`、`wait_result`、`HOSTS` 等工具函数）。

### 常用专项回归脚本
- **远程主机**：`tools/phone-tests/remote-host.sh`（经 Debian OpenSSH 连 `127.0.0.1:8022`）、`remote-direct.sh`（直连）、`remote-network-change.sh`（模拟器飞行模式断网重连）、`remote-latency.sh`（经 `core/diag/LatencyBench` 测量三条链路延迟；`NETWORK=cellular` 仅手机测蜂窝，带 10 分钟恢复 Wi-Fi 兜底，勿在用户使用手机时运行）。把设备自己的回环 sshd（`127.0.0.1:8022`）当远程主机的脚本只在模拟器上跑（`remote-host.sh`、`remote-direct.sh`、`remote-network-change.sh` 整个脚本，`handoff-external.sh`、`handoff-wrapped.sh`、`end-external.sh` 的远程主机那一段），`lib.sh` 的回环辅助函数在手机上直接退出：手机 Debian 的 sshd 与 `authorized_keys` 是用户在用的。手机上的远程链路用真实主机验（`remote-latency.sh` 的 `LATENCY_ALIAS`）。
- **流式输出性能**：`tools/phone-tests/stream-cpu.sh`（同一设备交替跑改动前后对比，模拟正式版加 `ZETA_R8=1`；帧率看真机，模拟器受 GPU 模拟限制约 25 fps）。
- **zeta-hub 子进程意外退出**：`tools/phone-tests/hub-exit.sh`（只在模拟器上跑测试版，经 root 按进程号 `kill -9` 子进程：运行满 30 秒后被杀，核对应用进程跟着退出、系统把应用重新拉起、无障碍服务仍启用、退出记录在 `files/diag/hub-exits.json` 和诊断页；新起的子进程不到 30 秒就被杀，前两次应用照样跟着退出并被拉起，连续第 3 次应用不退出、不再起子进程、诊断页记着连续启动失败 3 次；收尾时结束应用进程让新的子进程稳定运行满 30 秒，连续启动失败归零）。

### 成套验收
- 用法：`ZETA_PHONE_OWNER=<任务名> tools/acceptance [--all | --list | 项目名…]`，只在模拟器上跑。一共七项：`local-chat`（本机 Debian 对话，`fake-claude.sh`：假 Claude 答三轮，其中一轮真调手机工具）、`remote-host`（经 Debian 连远程主机）、`remote-direct`（直连）、`remote-network-change`（中途换网络）、`handoff-external`（和终端交接）、`hub-exit`（子进程被杀后应用退出并由系统拉起）、`upgrade`（升级测试）。
- 不带参数时只跑这次改动影响得到的项：改动的文件（相对 `origin/master` 的分叉点，和合入前检查用同一份算法，`scripts/changed-files.sh`）对着 `tools/acceptance` 里的规则表挑。文档、别的端、测试代码影响不到任何一项，这时不构建、不碰设备；Antigravity 和界面的改动只跑 `local-chat`；对话主干（核心、中枢、Android 一侧其余代码）跑 `local-chat`、`remote-host`、`handoff-external`；远程连接、交接与占用、进程与启动、存在设备上的数据各加跑自己那几项；设备工具、构建配置和规则表里没写的路径全部都跑。改动为空（在 master 自己的提交上）时也全部都跑。`--list` 只打印会跑哪几项、各因为哪个文件。
- `--all` 不看改动跑全部七项，每晚核对和发版前用；给了名字只跑那几项，失败后单独重跑用。规则表漏掉的间接影响只有全部跑一遍才看得出来，发现一处就把那个路径补进规则表。
- 每晚核对：`tools/nightly-acceptance` 在专用的工作树（`${XDG_DATA_HOME:-~/.local/share}/zeta-nightly-acceptance`，头一回自动建）里检出 `origin/master`，跑 `tools/acceptance --all`。维护者的机器上由定时任务每晚跑一次，有一项失败就发告警邮件；也可以手动跑。CI 的 runner 账户用不了模拟器，所以它不在每晚的 CI 里。
- 测试版只构建一次，各项经 `tools/phone-run --no-build` 排队；不在第一个失败处停，脚本不存在的项记为失败。结束时打印每项的结果、用时和产物目录（也存在 `build/acceptance/<时间>/summary.txt`，各项完整输出在同目录的 `<项目名>.log`），有失败时退出码为 1。
- 成套验收的各项都用假 Claude，结果不随账号、额度和网络变。要真 Claude 在本机 Debian 上答一轮时单跑 `tools/phone-tests/local-chat.sh`（真机出口核对用它）。
- 各项之间不串：`phone-run` 在脚本开跑前在设备上放一个记号（`ZETA_RUN_MARK`），`lib.sh` 的 `find_log` 默认只认比它新的托管日志。托管目录不随 `vd stop` 删掉，前面各项留下的、已经答过的日志不会被后面的脚本当成自己的。

### 升级测试
- 用法：`tools/tag-apk && ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/upgrade.sh`，只在模拟器上跑。动了用户已经存在设备上的数据（设置、设备清单、置顶、草稿、常用指令）时跑它。
- 「上一个正式版」是当前提交之前最近一个 `vX.Y.Z` tag 的代码按测试版构建的包：模拟器上只有测试版，正式版签名不同、不能和测试版互相覆盖安装。`tools/tag-apk [vX.Y.Z]` 在临时工作树里按 tag 构建，缓存到 `~/.cache/zeta/tag-apk/<tag>.apk`（同一个 tag 只编一次），打印路径；`ZETA_UPGRADE_FROM=vX.Y.Z` 让脚本从别的 tag 升级。
- 脚本把测试版的 `shared_prefs`、`files/hub`、`files/drafts` 挪到一边，以测试版自己的身份按共用中枢的存法放进测试数据（`files/hub/zeta.json`、`zeta_drafts.json`、`drafts/`、核心的 `~/.config/zeta-dev/pinned`，以及 `zeta.xml` 里的 Linux 环境与 Android 独有设置），冷启动旧版本确认它认得，再覆盖安装当前构建，逐类核对五类数据与界面上的草稿、常用指令列表。收尾挪回原来的数据，删掉测试会话和核心里它的置顶，换装时被系统拿掉的无障碍服务只追加回测试版这一项。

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

## 6. 交回标准

每一个工作项都按下面几条交回：

- `wt land` 通过。
- 成套验收里受这次改动影响的项通过：不带参数跑 `tools/acceptance`，它按改动的文件挑项（见上文「成套验收」），说影响不到任何一项时不用跑。
- 动了用户已经存在设备上的数据（设置、设备清单、置顶、草稿、常用指令）而没挑出升级测试时：把那个路径补进 `tools/acceptance` 的规则表，再跑。
- 动了 `ios/`：本机过 SwiftLint 即可；iOS CI 只手动跑，等维护者要求时再跑（见 `AGENTS.md`），交回时注明 iOS 改动未经编译。
- 用新的一份替换旧的一份时，旧的在同一次合入里删掉，没删不算完成。
- 一项在一个会话里做完；做不完就先拆成几项写回它所在的清单。
