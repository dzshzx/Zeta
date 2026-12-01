# Go 核心

Zeta 的核心逻辑统一放在 Go 核心里：每台远程 Linux 主机（以及可选的手机本机 Debian）上运行 `zeta-helper serve` / `zeta-helper core`，统一承载多个 Code Agent（Claude Code、Antigravity CLI `agy`）的会话与业务状态；Windows（Go + mygo）、Android（Kotlin + Jetpack Compose + Miuix）、iOS（Swift + SwiftUI）三端共用 `client/` 与 `hub/` 逻辑层，各端只保留原生界面与各自平台能力。

## 架构

- 核心：`zeta-helper serve`（`helper/`）。客户端经一条常驻连接与它通信：远程主机上是一条 SSH 通道（经手机 Debian 的 OpenSSH 或直连均可），手机本机是进 Debian 的管道，不开端口。状态在核心内存里（会话列表、对话输出流归约、确认与提问排队、后台任务），会话目录用 inotify 监听，只推送变化部分。工具配置读写（记忆、Skills、MCP、Subagent、工具权限、新对话默认值）与账号、额度也在核心中统一实现。
- 一个服务端：每台主机、每个用户、每个包（`ZETA_NAME`：正式版 `zeta`，测试版 `zeta-dev`）只运行一个核心进程，监听 `~/.cache/<ZETA_NAME>/core/core.sock`。`serve` 只负责连接、拉起核心与心跳，所有方法（含 `sessions.`、`config.`、`accounts.`、`quota.`、`storage.`、`files.`、`images.`、`system.`、`diag.`）均转发给核心，由 `core.Mux`（`helper/corehandlers.go`）按方法前缀分发。
- 新的接手：helper 编进构建序号（`helper/` 最后一次提交的时间，`git log -1 --format=%ct -- helper`，经 `-ldflags` 写入），`zeta_hello` 带 `build`（序号）和 `version`（内容哈希）。serve 比在跑的核心新时发 `core.handover`：旧核心停止接新连接，关掉到全部托管进程的连接（进程照跑），删套接字退出；serve 随即用自己的程序拉起核心，新核心扫托管进程，把在回答、等确认、有后台任务的接上，闲着的不动（看门狗按闲置超时收），客户端下次发消息时照常接回。serve 比核心旧、或序号相同（同一份 helper 源码的不同开发构建）时直接用在跑的核心，不交班。
- 换一个看得到新挂载的核心：手机上每次进 Debian 都在一个新的私有挂载环境里（`zeta_enter.sh` 的 `unshare -m`），共享文件夹在进入时挂上，常驻的核心和它起的 Claude Code 只看得到核心启动那一刻的挂载和组。共享文件夹增删以后，客户端经一次新的进入跑 `zeta-helper core-takeover`：在跑的核心不论版本都交班，由这个进程拉起新核心（`helper/takeover.go`）。进行中的对话照「新的接手」接上；已经在跑、看不到新文件夹的 Claude Code 由客户端按 `host_key` 判断要不要重起：先结束它（`conv.end`），再跑 `core-takeover`，下次发消息时由新核心起。顺序不能反：新核心不接闲着的托管进程，先换核心的话结束不到它，下次 start 又会接回这个看不到的（Android 的引用文件夹、路径对话框，`ui/chat/AttachPathDialogs.kt`）。
- 协议只做加法：新方法、新字段可以加，已有的不改不删；客户端忽略不认识的字段，核心对缺的字段按零值处理。非改不可的不兼容改动提升 `protocol`，比核心旧的客户端连上时明说「主机上的 Zeta 服务比这个客户端新，请更新」。
- 托管层：`zeta_host.sh` 托管对话子进程，serve 重启、升级或崩溃都不结束进行中的对话；serve 里存的只是能重建的状态。
- 三端接入：客户端共用、与界面无关的 Go 代码在 `client/`（SSH 直连 `client/sshlink`、主机命令与 serve 连接 `client/hostlink`、草稿 `client/drafts`）与 `hub/`（中枢状态机、`hub/mobile`、`hub/androidbridge`、`hub/cmd/zeta-ios`）。Windows 桌面端直接链接 `hub/`；iOS 经 XCFramework 链接 `hub/`；Android 经应用子进程 `zeta-hub`（`hub/cmd/zeta-hub`，打包为 `libzeta_hub.so`）驱动会话、对话、账号、额度、配置、草稿与远程主机连接，Kotlin 层只保留原生界面、系统能力（手机工具、悬浮层、无障碍、虚拟屏、数字助理、语音、通知与前台服务、闹钟、应用内更新）以及手机本机 Debian 单次命令通道（`EnvShell`、`LocalHelper`）。
- 手机工具：Claude 调手机工具时，serve 把请求转给给这个对话登记了手机能力的客户端（`PhoneBridge`）。
- 测试：核心与中枢逻辑由 Go 测试覆盖；Android 界面测试使用假桥接与录好的状态数据驱动，不依赖真核心。

## 协议

一行一个 JSON，写法和方法清单以 `helper/serve.go` 开头为准。要点：

- 连上先收到 `zeta_hello`，带协议版本 `protocol`（`helper/serve.go` 的 `serveProtocol`）、这个 serve 的构建序号 `build` 和版本 `version`，以及主机名 `hostname`（`os.Hostname`，和 `uname -n` 同一个值；查不到时是空串）。`protocol` 在改已有消息的含义时加一，只加方法、字段不加。中枢每次连上时拿 `hostname` 自动更新设备的主机名（`hub/hostname.go`，界面上没起名字的设备就叫它），不另跑 `uname -n`；加设备时的检查（`hub/mobile` 的 `probe.via`、Windows 的 `host.Probe`）在装 zeta-helper 之前跑，照旧自己查。
- 客户端认得这些新方法、新字段，就说明它连的核心也有：客户端起的是自己带的那个版本的 serve，核心不比 serve 旧（见下一条和「架构」的新的接手）。所以客户端不用先探测核心支不支持。
- 客户端报自己是哪台设备：对话连接收到 `zeta_hello` 后先发 `core.client`（`{"device":"<设备名>","lang":"<界面语言>"}`，设备名手机是系统设置里的设备名、取不到时是型号，桌面版是 Windows 的计算机名；`lang` 是客户端界面当前的语言，`zh-Hans` 或 `en`），排在别的请求前面，每次连上都发，换了界面语言时再发一次。核心按 `lang` 出只回给这条连接的文字（见 `docs/i18n.md`）；`device` 为空的那次只更新语言，不算报了设备。serve 转发它时补上自己环境里的 `SSH_CONNECTION`（`ssh`，每个客户端一条 serve，所以就是这个客户端连进来的那条；不经 SSH 时没有，客户端自己写的换掉）。核心自己答它（`helper/core` 的 `Client.Introduced`，不经 `core.Mux`，所以不在下面的方法表里），记在这条连接上，按和终端一样的规矩定是哪台设备（`helper/occupantwhere.go` 的 `placeOf`）：没有 `ssh`、来源是回环地址（Windows 上的桌面版连本机 WSL）的是本机；来源地址在 `tailscale status --json` 里对得上的用那里的机器名；对不上时用报的设备名，没报时用地址。对话记下最近一个发消息（或要起进程）的客户端是哪台，写进托管目录的 `client`（`{"name":…}` 或 `{"local":true}`，`helper/conv/device.go`），另一个包查别处占用时读它。不报的旧客户端记成不知道（`{}`）。
- 请求带 `id` 和 `method`，每个请求回一行 `zeta_reply`；订阅类的方法之后另有推送。客户端要按原因分别处理的错误带 `code`（各方法的说明里列着），没带的只给人看。慢的方法（`config.`、`accounts.`、`quota.`、`storage.`、`files.`、`images.`、`system.`，以及 `conv.` 里要等 Claude Code 应答或等别处进程的：`conv.earlier`、`conv.quota`、`conv.task_output`、`conv.code_changes`、`conv.mcp_status` 等管理 MCP 服务器的几个、`conv.occupant`、`conv.handoff`，`sessions.` 里订阅以外的，见「会话」）各自做完再答，不挡着同一条连接后面的请求，应答的先后不一定和请求一样，客户端按 `id` 对应答。
- 客户端每 30 秒发一次 `ping`；serve 输入结束或 90 秒收不到任何一行就退出，不在主机上留下没人用的进程。
- 版本：每个客户端起自己那个版本的 serve（程序按内容哈希装，见 `client/hostlink`），serve 只转发；同一个包只有一个核心，版本新的接手（见「架构」）。
- 会话列表：`sessions.watch` 订阅，先推一行整份的 `zeta_sessions`（`full` 为真），之后会话目录有变化时只推变了的几项（`helper/watch.go`）；再发一次再给一份整份的；`sessions.unwatch` 退订，同一条连接上可以接着做别的。每一项是 `{id, file, cwd, title, preview, updated, created, replied, rank, harness, external, archived, pinned, live}`（`harness` 为 `claude` 或 `agy`；`updated` 是记录文件的修改时刻，工具结果、元数据写进去也会变；侧栏排序用的三个：`created` 发起时间，取记录里第一条带 `timestamp` 的行；`replied` 最新回答时间，取最后一条主线上回答完的 assistant 消息（`stop_reason` 有值且不是 `tool_use`、`pause_turn`，子代理的不算）的 `timestamp`，工具结果和正在进行的一轮都不改它，还没回答过时同 `created`，读法见 `helper/sessiontimes.go`；`rank` 手动排序的位置，大的在上面，拖过的是 `sessions.order` 记下的，没拖过的同 `created`，所以新会话在最上面、几台设备的会话能放在一起比。时刻都是毫秒。`live`：有还活着的 Claude Code 或 Antigravity 进程占着这个会话，Zeta 托管的、终端里的都算（Antigravity 的：终端里的按它开着的 `presence/<会话号>.lock` 认，两个包托管的按托管目录认，`harness` 为 `agy`、进程还在、没留下退出码，因为经 ACP 起的 agy 不开这个锁，见 `helper/sessions.go` 的 `agyRegistrations`；`external` 和「别处运行」用的是同一份）；为假是已结束的会话，侧栏灰着显示。进程被杀时登记文件常常留着，所以订阅每 10 秒还核对一次登记的进程在不在，变了就推）；列的是最新的 100 个会话，加上置顶了却不在这 100 个里的（排在最后），所以置顶的总在列表里。
- 协议里的类型和客户端也要照着做的规则（导出文件名与几份导出的合成、标题怎么清理、图片的类型与保存用的文件名、接管的类型与状态、错误代号、任务清单的项、子代理页的状态）在 `helper/sessionproto`：只放类型、常量和纯函数，不依赖核心的其余部分，核心和 Go 写的客户端（Windows）都导入它，不各写一份。
- Go 写的客户端调核心经 `helper/coreapi`：下面各表里的每个请求方法在那里有一个带类型的函数（参数是 Go 参数或结构体，结果解成结构体），客户端不自己拼方法名、参数和结果类型；推送不经它，客户端自己解。加方法、改名时这里的表和 `coreapi` 一起改，`TestMethodsMatchTheDocs` 核对两边一一对上。

## 对话

对话的状态在核心进程 `zeta-helper core` 里（服务端框架在 `helper/core`，对话逻辑是挂在上面的处理器 `helper/conv`）：每台主机上每个 Linux 用户、每个包（`ZETA_NAME`）一个，监听 `~/.cache/<ZETA_NAME>/core/core.sock`（目录只有本人能进；测试用环境变量 `ZETA_CORE_DIR` 换个目录）。只起一个靠同目录的 `core.lock`：正在跑的核心持着它（flock，里面写着进程号），已有核心在听时新起的直接退出，上一个崩溃留下的套接字文件由拿到锁的那个清掉再听。连上时核心先发一行 `core_hello`（`build`、`version`），serve 读掉它决定用这个核心还是让它交班，不转给客户端。客户端不直接连核心：serve 收到 ping 以外的第一个请求时连上它，没人在听就用自己的程序拉起一个（`core` 子命令，自成一个会话，标准错误追加到同目录的 `core.log`），等它听上，约 5 秒为限，连不上时这个请求答出错；几个 serve 同时拉起时由锁保证只留一个。之后请求原样转过去，核心的应答和推送原样写回客户端。核心没了（崩溃、被结束、交班）时 serve 跟着退出，客户端照常重连，重新订阅、打开它的对话。

- 托管不变：核心经 `zeta_host.sh`（随 zeta-helper 编进程序里，`helper/host/`）起和接 Claude Code 进程，自己算一个接着的一方。核心重启、升级、崩溃都不结束进行中的对话：核心起来时扫一遍托管进程（`helper/hosts.go` 的 `hostedProcesses`），在回答、等确认、有后台任务的接上（有会话记录的先载入历史，从输出日志的下一行读起，还没答的确认重新排上，用户在这个对话里的权限模式照托管目录的 `user_mode` 恢复、`agy` 对话的本对话全部放行照 `allow_all` 恢复：核心在它们变了时写），闲着的断开；客户端之后打开同一个会话号拿到的就是接上的那个；Android 客户端收到 `conv.activity` 时，把在进行、自己还没打开的会话按会话号打开放在后台（`ConversationHub.openRunning`，每个会话只开一次），提醒和胶囊跟得上它。闲着被断开的，下次发消息时 `zeta_host.sh start` 照常接回同一个进程。
- 谁接着：一个对话被打开它的客户端「拿着」（`conv.open` 到 `conv.close`，连接断了也算放开）。没人拿着、又闲着（不在回答、不在等确认、没有后台任务）满 30 秒（还没发过消息的分支满 10 分钟：它没有会话号，收掉就没了，客户端断线重连时按 `key` 重开），核心断开那个托管进程（`Link.Leave`：只关连接，进程照跑；没有别的客户端接着时，看门狗过这台主机设的闲置时长后收掉它，默认十分钟，见「主机」的 `system.idle`；这之前打开那个会话发消息，接回的是同一个进程）；没人拿着但还在进行的，核心接着归约，进行完了再这样断开。核心没有连接、也没有接着的对话（处理器说自己闲着）满 60 秒就退出；收到 SIGTERM 时也干净退出，都会删掉自己的套接字文件。
- 同一个会话只有一份状态：几个客户端（手机、电脑）打开同一个会话号拿到的是同一个对话，各自收到同样的推送，谁发的消息、谁答的确认都对所有人生效。

请求都带 `conv`：客户端自己给对话起的名字，在这条连接里不重复，`conv.open` 时起好，之后的请求和推送都用它（名字先定下来，打开后紧跟着的推送就不会比应答先到却对不上号）。参数和 `id`、`method` 平级，请求的写法以 `helper/conv/manager.go` 的 `request` 为准：

| 方法 | 参数 | 做什么 |
|---|---|---|
| `conv.open` | `session`（接着已有会话时）、`file`（它的会话记录，可省：只给会话号时核心自己找）、`key`、`cwd`、`title`、`harness`（`claude` 或 `agy`，可省：打开已有会话时按记录或托管进程自动识别，新对话缺省 `claude`）、`options`、`choices` | 打开一个对话。带 `key`（`conv.state` 里的）时重新打开核心里的那个对话，它已经不在时：带了会话号就按会话号打开，没带就答出错，`code` 为 `conversation_gone`。有会话号且核心里已有这个会话时拿到的就是它；接着推一份整份的 `conv.state` 和 `conv.items`。历史只载入最近一段（约 800 条事件），更早的有多少记在 `earlier`。`choices`（`harness` 同 `conv.harness`，`model`、`effort`、`mode` 写法同 `conv.model` 等的 `value`，`hint` 同 `conv.preset` 的，`agy` 对话另有 `allow_all` 同 `conv.set_allow_all` 的；选回默认写空串，没选过的不写）是客户端记着的、用户在这个对话里选过的和定时任务、数字助理预设的：这个对话还没有会话号时，核心照它定（和现在一样的不动），补上核心收掉对话、换了核心或选的那次请求没送到时丢掉的选择；有了会话号就不看（`helper/conv` 的 `Choices`） |
| `conv.close` | | 这个客户端放开它 |
| `conv.options` | `options` | 改起进程用的设置（见下），下次起进程时生效 |
| `conv.send` | `text`、`images`（`[{media_type, data, original}]`：`original` 可选，是 `files` 里的一项，表示这张图是那个图片文件的缩小图；核心把单独的图排在前、这些缩小图按 `files` 的顺序排在后，起 Claude Code 时的系统提示说明这个对应，模型看不清时去读原文件。`original` 不在 `files` 里的当单独的图。排队、撤回的消息和聊天条目里的图都带着它，会话记录载入的消息由核心按末尾几张对上图片附件推回来，客户端按它把图和文件画成一张）、`files`（主机上的路径：客户端自己先把本地文件传到主机上，核心照终端版在消息前加 `@"路径"`）、`mode`、`allow_all`、`rules` | 发一条消息；回答进行中时排队。`!` 开头的一行（没有附件时）照终端版直接执行命令（`bash_command`）；输出回放出来以后，核心照终端版把命令和输出两行原样交回去，进上下文和会话记录：命令那行带 `shouldQuery` 为假，不算一轮；输出那行是普通的用户消息，模型照它回一轮，回答进行中时并进那一轮（`helper/conv` 的 `shellIntoContext`）。整条只是 `/exit` 或 `/quit`（Claude Code 的 exit 命令和别名，没有附件时）不发给 Claude Code（它在 stream-json 下不认），照 `conv.end` 结束进程，不进会话记录。`mode`、`allow_all`、`rules` 是后台运行（定时任务、通知触发）这一条用的权限模式、全部放行开关（只有 `agy`）和叠加的规则，用户自己发的不带 |
| `conv.interrupt` | | 停止这一轮，排队的消息撤回 |
| `conv.steer` | | 立即插话，同终端的 send now：Claude Code 认 `interrupt_send_now_v1`（init 的 capabilities）时发带 `send_now` 和排队第一条 `message_uuid` 的 interrupt。应答 `delivering` 时正在跑的工具挪到后台、消息并进这一轮，这一轮不停；`stopped`、`interrupted` 时这一轮以「已打断，先处理插话」这条提示收尾、排队的消息接着开始（被打断的那一轮不单推 `conv.turn` finished，插话答完时推一次）；`nothing_waiting` 时什么也不做。不认时发普通的 interrupt |
| `conv.cancel` | `uuid`、`recall` | 撤回一条排队的消息；`recall` 时放回输入框（`recalled`） |
| `conv.take_recalled` | | 输入框取走 `recalled`，`result` 是那条消息（`{uuid, text, images, files}`，没有时为 `null`） |
| `conv.answer` | `request_id`、`reply` | 回应工具确认、计划审批、提问（`reply` 见下） |
| `conv.elicit` | `request_id`、`action`、`values` | 回应 MCP 表单（`action` 是 accept、decline、cancel）。`values` 是字段键 → 字符串数组（多选几项就几个，其余一个），核心按表单的类型换成 Claude Code 要的值；有字段不合要求时不交出去，`result` 是 `{errors: {键: 原因}}` |
| `conv.model`、`conv.effort`、`conv.mode` | `value` | 只管这个对话的模型、思考强度、权限模式；`null` 回到默认。`agy` 对话的模式是 `default`、`acceptEdits`、`plan`、`auto` 四种 |
| `conv.set_allow_all` | `allow_all` | 开关 `agy` 对话的「本对话全部放行」：开着时工具确认由桥自动批准（提问类照常问），和模式任意搭配；只管这个对话，不写设置文件，桥换了进程（闲置收掉后 `--resume` 再起）照样开着。设置里 `toolPermission` 已是 `always-proceed` 时开着且关不掉。Claude Code 对话答出错，`code` 为 `errAllowAllAgyOnly` |
| `conv.harness` | `value` | 在对话尚未开始（无会话号、无消息条目、无活跃子进程）时切换引擎（`claude` 或 `agy`），更新默认权限模式与该引擎缓存的斜杠命令并推 `conv.state`；对话已开始时答出错 |
| `conv.set_agent`、`conv.set_extra_dirs`、`conv.set_sandbox` | `value` / `extra_dirs` / `sandbox` | 在新对话尚未开始（没有会话号、没有条目、不在回答）时设置 `--agent`、可重复的 `--add-dir` 附加目录（两种工具都有）与 `--sandbox` 终端沙箱（只有 `agy`）启动项并推 `conv.state`；值变了而有为斜杠命令、MCP 面板预先起好的进程时先收掉它，下次照新的启动项起。对话已开始时答出错，`code` 为 `errLaunchLocked`；Claude Code 对话设 `sandbox` 答出错，`code` 为 `errSandboxAgyOnly` |
| `conv.artifacts`、`conv.artifact_read` | 无 / `name` | 列出或读取 Antigravity 会话 `brain/<session>` 下的可见产物（排除 `.system_generated`、`.zeta_*` 与目录外符号链接）。每份带 `kind`，按内容认：`image`（图片，另带 `image`：`{kind: "session", file, ref}`，原样交给 `sessions.image` 取，不读成文字）、`markdown`、`text`（这两种在清单里另带 `preview`：正文开头的一小段，最多 14 行、700 字节，截在整行上，给界面的卡片预览）、`binary`（认不出的二进制，不能预览）。`conv.artifact_read` 只给 `markdown`、`text` 带 `content`（最多 512 KiB，截在完整的字上，截了时 `truncated` 为真），别的种类 `content` 为空 |
| `conv.preset` | `model`、`effort`、`hint` | 定时任务、数字助理给这个对话预设模型、思考强度，`hint` 追加进 `--append-system-prompt`（下次起进程时生效）；空的那项照旧 |
| `conv.compact` | | 压缩上下文 |
| `conv.prepare` | | 只起好进程、不发消息（不开一轮），`commands`、`models` 随 initialize 的应答到来，输入斜杠命令、看模型清单前用。按这个客户端的 `options` 起；已有进程、会话被别处占着（`blocked`）、历史还在载入、正在剪会话时什么也不做；起不来时同发消息时一样在列表里加一条「启动失败」。起好的进程闲着，没人拿着时照常满 30 秒断开 |
| `conv.stop_task` | `task` | 停一个后台任务 |
| `conv.task_output` | `task`、`watch` | 不带 `watch` 时读一次后台命令的最后 8 KiB，`result` 是 `{text, total_bytes, truncated, error}`；对话没接着进程时为 `null`。带 `watch` 时立即应答（`result` 为 `null`）：为真时开始给这个客户端推这个任务的 `conv.task_output`，为假时停；放开对话、断开时也停。有人看着时核心每秒问一次 Claude Code，输出变了才推；任务结束后再读一次就不再问。客户端不用自己定时拉 |
| `conv.end` | | 结束这个会话的进程（等于终端里 `/exit`），对话内容留着，下次发消息时 `--resume` 接上。对话没接着进程（没人拿着闲满 30 秒后核心放开了它、交班时新核心不接闲着的）而本包托管的进程还在跑这个会话时，照样经 `zeta_host.sh stop` 结束它（`helper/conv` 的 `Deps.EndHosted`）。客户端手上没有核心里的那份对话时（闲着放开过）改发 `sessions.end` |
| `conv.occupant` | | Zeta 之外占着这个会话的进程（终端里的 Claude Code，或另一个包托管的）的样子：`result` 是 `{status, waiting_for, hands_over, app, device, local}`（`helper/sessionproto` 的 `Occupancy`），没人占着时 `status` 为 `null`。`app` 是什么应用：`terminal`（登记的 entrypoint 是 `cli`）、`zeta`、`zeta-dev`（Zeta 托管的，给托管它的包名），别的给 Claude Code 登记的 entrypoint 原样（`claude-vscode`、`claude-desktop`、`sdk-ts` 等）。`local`、`device` 是用户在哪台设备上用它：`local` 为真是这台主机本机，`device` 省掉；不是本机时 `device` 是那台的名字；都省掉是不知道。终端里的按进程环境里的 `SSH_CONNECTION` 定（规矩同「协议」里 `core.client` 的：没有或回环是本机，tailscale 对得上用机器名，对不上用地址；tmux 里起的带的是开 tmux 那次的，不准）；Zeta 托管的只看托管目录里的 `client`，不看进程环境（那是拉起核心的第一个客户端的那条 SSH 连接，换了客户端也不变），没有时不知道。几项都可省，几个进程占着时取 `status` 那个的（`helper/occupantwhere.go`）。客户端拿它们拼卡片标题：「会话正在本机终端里运行」「会话正在 work-pc 的 Zeta 测试版里运行」「会话正在终端里运行」（不知道在哪），连应用都说不出时是「会话正在别处运行」。`blocked` 时核心自己盯着，推在 `conv.state` 的 `occupant` 里，「别处运行」卡片照那份画，不用轮询这个方法 |
| `conv.handoff` | | 用户点「接管」时发：把会话从别处接过来（那边闲着或在等确认时让它退出，正忙时不动），要等那边退出，最多十几秒。`result` 是 `{handed, status}`（`sessionproto.Handoff`）；交出来了（没人占着也算）就解开 `blocked` 并推 `conv.state`，没交出来时 `status` 是那边的状态，发了中断还不退的是 `stuck`。那边自己退出时核心自动解开，客户端不用代发 |
| `conv.mcp_reply` | `request_id`、`response` | 手机工具的应答（见 `conv.mcp`） |
| `conv.earlier` | `rest` | 载入更早的一页接到最前面（`rest` 为真时载完剩下的全部，对话内查找用）。新的一页经 `conv.items` 推成一次替换（`at` 0、`remove` 0），不推整份，客户端据此保住正看着的位置；读完才回应答。同一时间只读一页，正在读时答出错。会话记录在别处被改过（比如终端里剪到了更早的地方）时答出错，`code` 为 `history_changed`（「会话记录在别处改过，重新打开这个对话再看更早的内容」），重试没用 |
| `conv.rewrite` | `target`、`text`、`images`、`files`、`resend` | 编辑或重新生成：`target` 是那条用户消息的条目 `id`。请 Claude Code 剪掉它和之后的内容（`rewind_conversation`，会话号不变），剪成了再发新消息；没剪成时列表恢复原样、新消息放回 `recalled`，列表里加一条出错提示，这一轮以 `failed` 结束。`resend` 为真时是重新生成：照 `target` 那条消息原样重发，文字、图片（会话记录里的由核心自己取回）和附件路径都由核心从那一项取，`text`、`images`、`files` 不看；取不回图片时答出错、什么也不剪。`can_rewind` 为假、找不到这一项时答出错；剪的期间 `conv.send` 也答出错，客户端把字留在输入框里 |
| `conv.drop` | `target` | 删掉这一轮和之后的（只剪不发），没剪成时恢复并提示原因 |
| `conv.code_changes` | `target` | 把文件改回这条消息之前会动到哪些（`rewind_files` 的 dry_run，只看不改），`result` 是 `{files, insertions, deletions}`，没有可还原的为 `null` |
| `conv.restore_code` | `target`、`drop`、`text`、`images`、`files`、`resend` | 把文件改回这条消息之前（终端 `/rewind` 的 Restore code）。还原成了再接着做：带了新消息（`text`、`images`、`files` 同 `conv.rewrite`）或 `resend` 为真（照 `target` 原样重发，同 `conv.rewrite`）时照 `conv.rewrite` 剪掉这一轮再发，剪不成同样放回 `recalled`；没带新消息、`drop` 为真时删这一轮。没还原成时不剪，带着的新消息放回 `recalled`（还没开始一轮，不推 `conv.turn`）。结果以列表里的提示告知 |
| `conv.title` | `title` | 改名：往会话记录里追加一行 custom-title（空白压成一个空格、最多 200 字），写成了才换 `title` 并推送；进程开着时也请 Claude Code 改名（`rename_session`）。这是用户起的名字，之后不再自动起标题。还没有会话号（新对话、分支还没发过消息）时答出错 |
| `conv.fork` | `as`、`last`、`options` | 从条目 `last` 所在那一轮之后分支：新对话由这个客户端以名字 `as` 拿着（同 `conv.open`，推整份；不带 `options` 时沿用这个客户端给原对话的），原对话不动。原对话还没有会话号、或下一轮剪不准时答出错。新对话先显示到那一轮为止的内容，标题是「分支 · 原标题」（重名时编号），发出第一条消息时 Claude Code 才从原会话复制出新会话（`--fork-session`）；从中间分支时先剪掉下一轮 |
| `conv.quota` | | 借这个对话开着的进程问一次订阅额度（`get_usage`），`result` 是应答里的 `response` 原样（交给 `quota.usage`，见「账号与额度」）；没有进程、进程没等到应答就结束时出错，`code` 为 `errNoProcess`（客户端改把空的应答交给 `quota.usage`）。核心自己也会存额度（见「账号与额度」），这个方法只在客户端要马上刷新时用 |
| `conv.mcp_status` | | 这个对话的 Claude Code 进程连着的 MCP 服务器（`mcp_status`，含 `--mcp-config` 传进来的），`result` 是 `{servers: [{name, status, action, can_logout, builtin, summary}]}`（`helper/conv/mcp.go` 的 `MCPStatus`），每台怎么显示由核心定，客户端照字段画：`status` 是 Claude Code 原值（`connected`、`failed`、`needs-auth`、`pending`、`disabled`），画状态点、定开关开没开；`action` 是这一行给的操作（`toggle`、`login`、`reconnect`，没有时省掉）；`can_logout` 为真时可以 `conv.mcp_logout`；`builtin` 为真是 Zeta 自己挂的（`transport` 为 `sdk`，如手机工具），放最后一组、不给操作；`summary` 是那一行的小字，已按这条连接的语言写好（出错时是 Claude Code 的原文）。不带服务器配置（请求头里可能有令牌）。还没起进程时照 `conv.prepare` 起一个。下面几个 MCP 方法同样：`agy` 对话答出错，`code` 为 `errMcpClaudeOnly`；Claude Code 答了出错时 `code` 为 `errMcpFailed`，`detail` 是原文；最多等 2 分钟 |
| `conv.mcp_toggle`、`conv.mcp_reconnect`、`conv.mcp_logout` | `name`，`mcp_toggle` 另有 `enabled` | 开关、重连一台服务器，或清掉它的登录（`mcp_toggle`、`mcp_reconnect`、`mcp_clear_auth`），只对这个进程生效，不改配置文件；成了再取一次状态，`result` 同 `conv.mcp_status` |
| `conv.mcp_login` | `name` | 登录一台要 OAuth 的服务器（`mcp_authenticate`）。要用户去登录时 `result` 是 `{auth_url, callback_expected}`：客户端打开 `auth_url`，`callback_expected` 为真时登录后让用户把浏览器最后跳到的网址（`localhost` 回调，远程主机上打不开也不要紧）交给 `conv.mcp_login_callback`。不用用户登录时 `auth_url` 为空，核心已重连，`servers` 是状态 |
| `conv.mcp_login_callback` | `name`、`callback_url` | 交回登录后浏览器最后跳到的网址（`mcp_oauth_callback_url`）。网址不对（不是这次登录的、没有授权码）时答出错，这次登录还等着，可以再交；交对了核心接着重连这台（Claude Code 换到令牌后不自己重连）再取状态，`result` 同 `conv.mcp_status` |
| `conv.subagent` | `tool_use_id`、`watch` | 子代理查看页：`watch` 为真时开始给这个客户端推这个子代理（`tool_use_id` 是发起它的 Agent 调用；若不是普通子代理且为合法会话号，核心严格核对它位于本对话当前 Antigravity swarm 名册中后再按成员会话号读取，不在名册中时拒绝）的 `conv.subagent`，为假时停；放开对话、断开时也停。有人看着时核心增量读它的记录。哪一步能这样看由核心定：`conv.items` 里工具那一步带 `subagent` 为真（发起子代理的工具一开始就带；在子代理里跑的技能，等输出流的 `task_started` 或结果里的 `agentId` 报了才带），客户端不看工具名 |
| `conv.swarm` | `watch` | 协同工作板看板订阅：`watch` 为真时先推整份 `conv.swarm`（默认最新 200 条帖子、省略条数 `omitted`、总条数 `total` 与全部快变字段），之后在有人看着时按轮询节奏检查落盘并推变化；`watch` 为假、放开对话或断开连接时自动停看。再发一次 `watch: true` 从整份重推 |
| `conv.swarm_earlier` | `beforeSeq`、`limit`（可省，默认 200、上限 500）、`fromSeq`（可省）、`boardEpoch`（可省） | 取协同工作板中严格早于 `beforeSeq` 的更早帖子（升序）。指定 `fromSeq` 时拉取覆盖 `[fromSeq, beforeSeq)` 的全部帖子，供 `#序号` 引用一次定位；`result` 为 `{messages, omitted, total, boardEpoch, stale}`，其中 `omitted` 为本次返回之前还剩多少更早帖子，落盘读取出错或与传入 `boardEpoch` 不一致时 `stale` 为真 |
| `conv.image` | `key`（`conv.state` 的 `key`）、`image`（图的 `key`） | 取核心里那个对话条目中一张实时收到的图（`kind` 为 `inline`）的原文，`result` 同 `sessions.image`（`{media_type, data}`）。声明了 `options.image_refs` 的客户端收到的条目里这些图只有 `key`，画到时用它取。不带 `conv`、不要求这条连接拿着那个对话：客户端从取大块数据的那条连接上取，几百 KB 的应答不挡对话的推送。对话已经不在核心里时答出错，`code` 为 `conversation_gone`；没有这张图时答出错 |
| `conv.activity` | `watch` | 不带 `conv`。订阅（`watch` 省掉或为真，可以和 `sessions.watch` 一样只发方法名）或退订这个核心里各会话的忙闲，见推送 `conv.activity` |

`options`（都可省，写法见 `helper/conv/conv.go` 的 `Options`）：`env`（只给这个 Claude Code 进程的环境变量，比如自动压缩）、`system_prompt`（`--append-system-prompt`）、`mcp_config`（`--mcp-config`，手机工具）、`phone`（这个客户端处理手机工具的调用）、`auto_title`（一轮后请 Claude Code 起标题）、`compact_percent`（自动压缩的百分比，用量条用）、`desk`（这台主机是远程主机，不是客户端所在的设备：新会话拿到会话号时、之后每次起进程时，核心在远程的「Zeta」tmux 会话里补开它的窗口，回到电脑前 `tmux attach -t zeta` 接着；删除、归档时由 `sessions.delete`、`sessions.archive` 关窗口，见「会话」）、`image_refs`（推给这个客户端的 `conv.items` 里实时收到的图只带 `key`、不带 `data`，要看时用 `conv.image` 取：截了几十张图的对话整份推一次就是几十 MB，打开对话、每次重推一组工作过程都要带上；没声明的照旧带原文）。

`options` 按客户端分开记：起进程时用发起这次起进程的那个客户端的（发消息、压缩等），`mcp_config` 只在有声明 `phone` 的客户端拿着这个对话时才带上。

`reply`（`helper/prompt/reply.go` 的 `Reply`）：`{"kind":"allow"}`、`{"kind":"allow_always"}`（照建议以后不再问）、`{"kind":"deny","feedback":…}`（不写理由时和终端里按 Esc 一样停下这一轮）、`{"kind":"approve_plan","mode":…}`、`{"kind":"answer","answers":{问题:回答},"notes":{问题:备注}}`、`{"kind":"clarify","answers":…,"notes":…}`。

`agy` 对话的进程是 `zeta-helper agy-bridge`（`helper/agybridge`），对核心说和 Claude Code 一样的 stream-json，权限这块另有：模式只有 `default`、`acceptEdits`、`plan`、`auto` 四种（对应 ACP 的 `default`、`accept-edits`、`plan`、`auto`），没指定时照设置里的 `agentMode`；「本对话全部放行」是单独的开关，开着时桥对工具确认自动批准（`AskUserQuestion`、`ask_question` 照常交给用户），不改模式。核心起桥时开着就带 `--allow-all`，之后用控制请求 `set_allow_all`（`allow_all` 布尔）开关，应答是 `{allow_all, allow_all_locked}`；`system` 的 `init`、`status` 行除 `permissionMode` 外带 `allowAll`、`allowAllLocked`，`initialize` 的应答带 `allow_all`、`allow_all_locked`。`allowAll` 是开着（用户开的或锁定的），锁定是会话开始时设置里 `toolPermission` 已是 `always-proceed`：这时关了也照样开着。桥不写设置文件。 ACP 不带工具读到的图片数据（1.5.20 上 `read_file` 读图片只推一句文字），图在会话的 `logs/media` 目录里、由会话记录那一步的 `media` 字段指过去：工具完成时桥按调用把图补进结果（`helper/agybridge/toolmedia.go`），读历史时结果里带图的位置（`agy-media:<文件名>`）。

推送（都带 `conv`）：

- `conv.state`：对话的状态。`full` 为真时是整份，否则只有变了的字段。字段：`key`（这个对话在核心里的标识，整个核心里不重复，`conv.open` 可带它重开）、`harness`（`claude` 或 `agy`）、`session`、`title`、`cwd`、`process`（有没有接着进程）、`busy`、`status`（等待指示旁的一句，比如正在重试；另带 `status_code`、`status_args`，见 `docs/i18n.md`「核心种类码清单」）、`tasks`（后台任务清单，每项是 `helper/tasks/task.go` 的 `Task`）、`queued`（排队的消息）、`steering`、`prompts`（等用户回应的请求，按到达顺序，界面弹第一个；每项是 `helper/prompt/prompt.go` 的 `Prompt`，`kind` 为 `permission` 或 `elicitation`；后台子代理发起的带 `agent_id` 和 `agent_label`：确认框上它的叫法，是发起它的 Agent 调用写的说明，找不到时是「后台子代理」）、`recalled`、`model`（这个对话指定的）、`reported_model`（Claude Code 报的）、`effort`（没选时为 `null`，同 `model`）、`agent`（Antigravity 新对话 `--agent` 启动项，未设时为 `null`）、`extra_dirs`（Antigravity 新对话 `--add-dir` 附加目录列表）、`sandbox`（Antigravity 新对话 `--sandbox` 终端沙箱开关）、`artifacts`（Antigravity 会话 `brain/<session>` 下的可见产物摘要列表）、`swarm`（从 Antigravity 原生落盘读取的协同工作板慢变状态 `{title, members, workingCount, alertCount, remoteUnsupported, backend, readError}`，无时为 `null`）、`mode`（`{user, process, shown}`：用户在这个对话里的、进程现在用的、输入栏显示的；`shown` 是 `user`，没有时是对应引擎设置里的默认，都不知道时为空串）、`allow_all`（`agy` 对话的本对话全部放行 `{on, locked}`：`on` 是开着（用户开的或设置锁定的），`locked` 是设置里 `toolPermission` 已是 `always-proceed`、关不掉，有进程时以桥报的为准；Claude Code 对话为 `null`）、`model_from_session`（模型由 Claude Code 照会话记录定：接着已有会话或是分支，又没在这个对话里指定模型；模型菜单这时不勾任何一项）、`commands`（斜杠命令，initialize 应答里那份，`__` 开头的内部命令和没有名字的项已滤掉。核心按引擎和工作目录分桶记着每台主机上最近一次拿到的，存在核心目录的 `commands.json`（丢了只是少一份提示），所以还没起进程时打开对话也直接给出来：先找同一引擎同一工作目录的，没有时用同一引擎最近拿到的那份；都没有时为 `null`）、`models`、`usage`（用量条，`helper/usage/snapshot.go` 的 `Usage`）、`todos`（当前的任务清单，没有时是空数组。每项 `{key, content, active_form, status}`（`sessionproto.Todo`）：`status` 是 `pending`、`in_progress`、`completed`，`active_form` 是进行中时的说法，没有时同 `content`。核心归约时顺手维护：TaskCreate、TaskUpdate、TodoWrite 和 `agy` 的 `update_steps` 都算，任务工具的清单不空就用它，否则用最后一次整表写入；旧清单全部做完后又新建任务算开了一份新清单；接着旧会话时连同没载入的更早历史一起还原。规则在 `helper/conv/todos.go`）、`loading_history`、`earlier`（会话记录里还没载入的更早事件数，0 是全载入了）、`earlier_loading`（正在载入更早的一页）、`can_rewind`（现在能不能编辑、重新生成、删除一轮、还原代码、分支：这一轮结束了，没有等确认、排队的消息，没在剪、没在载入历史，会话没被别处占着；`agy` 会话恒为假）、`blocked`（会话正被 Zeta 之外的进程占着：打开时有别处的进程占着就为真（核心里已有这个会话、又接着自己的进程时不查：终端里接回时 SessionStart hook 让这边的进程退出，核心随之锁上），起进程时才发现被占着也会变真；已有的对话因为另一个客户端打开而锁上时，拿着它的客户端一起收到；为真时发消息、压缩答出错，`conv.handoff` 接过来后解开，那边自己退出了核心也自动解开）、`occupant`（`blocked` 时占着会话的那个进程的样子，同 `conv.occupant` 的 `result`：`{status, waiting_for, hands_over, app, device, local}`，「别处运行」卡片的标题照 `app`、`device`、`local` 说在哪，正文照 `status` 说、`hands_over` 为真时给「接管」；不 `blocked` 或还没查到时为 `null`。`blocked` 期间核心每 3 秒查一次，每个对话只查一份，变了才推；查到没人占着就解开 `blocked`）、`host_key`（接着的托管进程的标识，托管目录是 `~/.cache/<ZETA_NAME>/hosts/<host_key>`，客户端拿它找那个进程，比如看新挂上的共享文件夹它看不看得到；没接着进程时为空）、`rewinding`（正在等 Claude Code 剪会话或还原代码，谁发起的都算；这期间输入栏不收字）、`last_activity`（最近一次有动静的时刻，Unix 毫秒，取整到秒：发出消息、一轮开始、输出改了列表、重试、压缩；客户端拿它算「已等待 N 秒」，0 是还没有过）。
- `conv.items`：聊天条目（格式见 `helper/transcript/items.go`）。带文字的思考块是 `thought` 条目（`text`、`streaming`），单独一项排在工作过程之间，客户端照回答排正文、不带复制，不折进工作组；没文字的思考（多数只有签名）仍是工作组里的一步。`full` 为真时 `items` 是整份；否则是一次替换：从下标 `at` 起去掉 `remove` 项、换成 `items`。流式回答时通常只换最后一两项。用户消息（`kind` 为 `user`）另有核心算好的这一轮能做什么，规则同 `conv.rewrite`、`conv.fork` 执行时的核对（`helper/conv/rounds.go`），变了随条目推：`rewindable`（Claude Code 认得这条消息，能编辑、重新生成、删除这一轮、还原代码）、`forkable`（对话有会话号，能从这一轮之后分支：是最后一轮，或下一轮的用户消息 Claude Code 认得）、`round_last`（这一轮的操作行挂在哪一项下面：这一轮最后一项不是灰色提示的，即回答、中间说明、工作过程或出错提示；这一轮除了用户消息只有灰色提示时省掉，只能从用户消息的菜单操作）。一轮从一条用户消息起到下一条用户消息之前，第一条用户消息之前的内容不属于任何一轮。这几个只看列表，真能做还要 `conv.state` 的 `can_rewind` 为真；`conv.fork` 的 `last` 给这一轮里任何一项都行。之后还有几轮（确认框里说一起丢掉多少）由客户端数后面的用户消息，不放进条目：每加一轮前面每一项都要变、要重推整个列表。另一个 Claude Code 会话发来的消息（会话互通：记录里是 `queued_command` 附件，`origin.kind` 为 `peer`）也是用户条目，带 `peer`（发信会话的名字），`text` 是不带 `<cross-session-message>` 外壳的正文；客户端把它画成「来自会话 名字」的卡片，不当成用户亲手写的。Zeta 托管的进程（`-p` 模式）不注册会话互通的套接字，收不到这种消息，所以只在历史里出现（终端里跑过的会话）。
- `conv.turn`：一轮的起止，客户端据此提醒。`phase` 是 `started` 或 `finished`；结束时带 `outcome`（`done`、`stopped`、`failed`、`interrupted`：进程意外没了）和一句 `text`。
- `conv.mcp`：Claude Code 调了手机工具（`request_id`、`message`），只发给 `options.phone` 为真的客户端；那边处理完用 `conv.mcp_reply` 答。没有这样的客户端时核心直接答出错。
- `conv.reply`：新的一条回复开始了（`message_id`，子代理的也算），只发给 `options.phone` 为真的客户端：手机工具的控件编号从这时起换成上一批结果里的那份。
- `conv.phone_cancel`：这一轮被停了，只发给 `options.phone` 为真的客户端，那边把暂停、接管着的手机操作一并作废。
- `conv.subagent`：看着的那个子代理（`tool_use_id`）的记录，只发给用 `conv.subagent` 看着它的客户端。条目和 `conv.items` 同格式、同增量规则（第一次 `full`）；另有 `meta`（`{agent_id, agent_type, description, model, effort, finished, stopped, background}`；`model`、`effort` 是记录里最近一次回答实际用的模型和思考强度，还没有回答时是派它时指定的（meta.json、Agent 调用参数或 swarm 名册里的，可能是 `sonnet` 这样的别名，没指定时省掉）；记录旁的 meta 还没读到时核心先用发起它的 Agent 调用参数或本对话 swarm 名册填上 `description`（swarm 成员为「成员名」或「成员名 · 任务」）、`agent_type`、`model`、`effort`，都找不到时为 `null`）、`outcome`（`completed`、`failed`、`stopped`，还没结束时省掉）、`prompt`（交给它的任务；记录还没读到时同样先用 Agent 调用的 `prompt`；swarm 成员用消息板上交给它的最近一帖交办（`kind` 为 `brief`、以「@成员名」开头）去掉开头 @ 后的正文，成员记录里的第一条是唤醒通知，不是任务；没有交办帖的成员（协调者）仍用记录里的第一条输入）、`tool_uses`、`running`、`loaded`、`missing`（记录文件还没有）、`failure`（读失败的原因）、`file`、`skipped`（只留最近一段，前面略去了几条），以及 `state`：查看页显示的状态，核心按先后定好，客户端只把它换成文案。取值（`sessionproto` 的 `Subagent*`）依次是 `running`（在跑，优先）、`loading`（还没读到记录）、`read_failed`（还没读到、读失败了，原因在 `failure`）、`missing`（记录文件没有）、`completed`、`failed`、`stopped`（结局）、`waiting`（swarm 成员在看板上等着被唤醒），都不是时 `unfinished`（不在跑又不知道结局：进程没等它做完就没了）。swarm 成员另带 `swarm_status`：它在看板上的状态（`working`、`waiting`、`killed`），客户端照看板的说法显示（工作中、等待、已终止），不是成员时省掉。客户端认不出的值（核心以后加的）和缺了这个字段时都当 `unfinished`。Windows 和 Android 都照它显示，不自己从别的字段推。条目以外的字段每次都是整份；只有那些字段变了时条目部分是空的替换（`at` 0、`remove` 0、`items` 空）。对同一个子代理再发一次 `watch` 为真时从整份重新推。
- `conv.swarm`：协同工作板的实时看板快照与增量，只发给用 `conv.swarm` 订阅它的客户端。顶层字段：`full`、`id`、`title`、`backend`、`remoteUnsupported`、`head`、`boardEpoch`、`workingCount`、`alertCount`、`omitted`、`total`、`readError`、`stale`、`lastPostTime`、`plan`（`{goal: {title, line}, tasks: {成员: 任务}, threads: [{id, title, goal, tasks}]}`）、`channels`（`[{name, topic, createdBy, archived}]`）、`alerts`（`[{id, kind, member, conversationId, detail, since}]`）、`members`（`[{name, role, model, status, wakeMode, conversationId, steps, activity, activityKind, posts, lastPostSeq, lastPostTime, unread, channels, failure, isRoleWorker}]`）、`messages`（每条保留已解析的 `seq`、`agent`、`text`、`time`、`timestamp`、`kind`、`requestId`、`channel`、`control`、`mentions`、`all`、`channelMentions`、`viaChannel`、`seqRefs`）。首次推送、重订、`boardEpoch` 变化（如 `board.jsonl` 重写/截断）、有控制消息追加或新增超过单窗 200 条时推 `full: true`（携带最新 200 条帖子与准确 `omitted`）；正常仅追加新帖或仅成员状态/步骤/计划/告警/出错状态变化时推增量（`full: false`，`messages` 仅带上次之后新增的帖子，无新帖时省略 `messages`，客户端保留本地已拉取的 `omitted` 基线并覆盖最新状态字段）。落盘文件损坏或超限时保留上一份良好快照并带上 `readError` 与 `stale: true`；`backend` 非 `local` 时 `remoteUnsupported` 为真。
- `conv.task_output`：看着的那个后台任务（`task`）的输出，只发给用 `conv.task_output` 带 `watch` 看着它的客户端。字段同那个方法不带 `watch` 时的 `result`（`text`、`total_bytes`、`truncated`、`error`），每次都是整份（最多 8 KiB）；开始看时先推一份，之后输出变了才推。
- `conv.activity`（不带 `conv`，只发给订阅了的客户端）：`{sessions: {会话号: {activity, tasks, turn_end}}}`，每次变了推整份，订阅时先给一份。`activity` 是 `waiting`（等用户回应）、`answering`（在回答）、`background`（这一轮答完了，后台任务还在跑）、`idle`（进程开着、没在干活），进程没了时省掉；`tasks` 是还在跑的后台任务数；`turn_end` 是最后一轮结束的时刻（Unix 毫秒），客户端拿它算「不在眼前时答完了一轮、还没看」。只报 Zeta 的核心接着的对话，终端里自己开的 Claude Code 不在里面。

## 会话

侧栏对会话的操作（改名、归档、删除、导出、按会话号查、搜索、看图、别处占用与接管、远程主机上的 tmux 窗口）都是核心的 `sessions.` 方法（`helper/sessionmethods.go`），几个客户端读写同一份，改完的结果经 `sessions.watch` 推给所有订阅的客户端，不用另外重读：改名、归档、置顶、删除做成以后核心马上推这个会话（删除推 `remove`），不等 2 秒的防抖，也不管和上次推过的同不同，两个客户端先后改同一个会话时先改的那边才收得到改回去的这一项。参数和 `id`、`method` 平级，不带 `conv`；结果在 `zeta_reply` 的 `result`。`session` 是会话号（会话记录的文件名去掉 `.jsonl`），样子不对时答出错。除订阅外都异步应答：各自做完再答，不挡同一条连接后面的请求。改名、接管、删除的会话在核心里开着对话时，核心自己经那个对话做（同 `conv.title`、`conv.handoff`、`conv.end`），客户端不用先调 `conv.*`。

出错时认得出的另带 `code`（常量在 `helper/sessionproto`）：`no_session`（这个会话号没有会话记录，或 `sessions.image` 给的记录已经不在：会话在别处被删了，客户端把它从列表里拿掉）、`active`（`sessions.delete` 要删的会话正在进行，见那一行）。

| 方法 | 参数 | 结果 |
|---|---|---|
| `sessions.watch` | | 订阅会话列表：先推一行整份的 `zeta_sessions`，之后只推变了的几项，见「协议」 |
| `sessions.unwatch` | | 退订会话列表，同一条连接上可以接着做别的 |
| `sessions.rename` | `session`、`title` | 往会话记录末尾追加一行 custom-title（与 Claude Code 自己的 `/rename` 写的一样）（`sessionproto.CleanTitle`：空白压成一个空格、最多 200 字；同一个会话号在几个项目目录里都有记录时写最新的那份）。`result` 是 `{title}`：实际写下的标题。压完是空的答出错。核心里开着这个会话的对话时同 `conv.title`：对话的标题跟着变，开着的 Claude Code 也改名 |
| `sessions.archive` | `session`、`archived` | 归档（`archived` 为真）或取消归档（为假）：只是列表里不显示，记录不动，标记在 `~/.config/<ZETA_NAME>/archived`（顺手清掉记录已经不在的；改这个文件时持着同目录的 `archived.lock`）。归档时顺手关掉它在 tmux 会话 `zeta` 里的窗口。`result` 是 `{archived}` |
| `sessions.pin` | `session`、`pinned` | 置顶（`pinned` 为真）或取消置顶（为假）：只是 Zeta 的标记，记录不动。标记在 `~/.config/<ZETA_NAME>/pinned`，做法同归档（一行一个会话号，顺手清掉记录已经不在的，改时持着 `pinned.lock`），所以置顶按主机、按包分开，几个客户端看到的是同一份。`zeta_sessions` 和 `sessions.lookup` 的每一项带 `pinned`；置顶的会话不在最新的 100 个里时也列出来。`result` 是 `{pinned}` |
| `sessions.delete` | `session` | 会话正在进行时不删，答出错，`code` 为 `active`（「对话正在进行，结束后再删」）。正在进行指：核心里开着它的对话在回答、等确认或还有后台任务（`conv.activity` 的 `answering`、`waiting`、`background`）；Zeta 之外的进程占着它（列表里 `external` 为真）；本包托管、核心没接着的进程在 `~/.claude/sessions` 登记着它，状态是 busy、waiting 或 shell。不在进行时：先同 `sessions.end` 结束本包占着它的进程、等进程退出，再删掉这个会话号的会话记录（各项目目录里同名的都删），连同 Claude Code 存在同名目录里的东西（目录里的符号链接只删链接），再关掉它在 tmux 会话 `zeta` 里的窗口。`result` 是 `{deleted: [{file, dir}], closed}`：删掉的每份记录和它的同名目录删没删掉，`closed` 是关掉的窗口数。已经没有记录时 `deleted` 为空，不算出错 |
| `sessions.export` | `session` 或 `sessions`（会话号的数组）、`utc_offset` | 把会话导出成 Markdown（照 Eta 的格式）。`result` 是 `{title, markdown, file_name}`：`file_name` 是建议的文件名 `Zeta-<标题>-<年月日>-<时分>.md`（`sessionproto.ExportFileName`：标题去掉文件名里不能用的字符、最多 40 字）。时刻按 `utc_offset`：客户端所在时区比 UTC 快多少分钟（东八区是 480，西五区是 -300）；不带时按主机的本地时间。带 `sessions`（至少一个，带了就不看 `session`）时同一台主机上的几个会话由核心合成一份：按给的顺序，导不出来的跳过；只导出成一个时和单个导出一样，几个时 `title` 是「N个对话」（N 是导出成的个数），`markdown` 是各自的导出去掉末尾空白、各补一个换行，中间用 `\n---\n\n` 隔开（`sessionproto.CombineExports`）。这时 `result` 另带 `exported`、`failed`（导出成的、没导出成的会话号）和 `parts`（各自的导出 `[{session, title, markdown}]`，`sessionproto.ExportPart`，按给的顺序）。选了几台设备上的会话时，客户端对每台发一次带 `sessions` 的请求，把各台的 `parts` 按用户选的顺序排好，用 `CombineExports` 合成、用 `ExportFileName` 起文件名（时刻是客户端的本地时间）；只选了一台、一个会话时也走这一条，客户端不另写一种。一个都没导出成时答出错，都是因为记录不在时 `code` 为 `no_session`。客户端自己把结果存到本地 |
| `sessions.order` | `session`、`rank` | 手动排序：把会话的位置记成 `rank`（有限的数，大的在上面），只是 Zeta 的标记，记录不动。标记在 `~/.config/<ZETA_NAME>/order`，一行「会话号 位置」，改时持着 `order.lock`，顺手清掉记录已经不在的。客户端拖动时取拖到的上下两个邻居的 `rank` 的中间值（拖到最上面、最下面时比邻居大、小一截），只发给被拖的会话所在的那台；几台设备的会话都按 `rank` 放在一起排。`result` 是 `{rank}` |
| `sessions.lookup` | `sessions`（会话号的数组） | `result` 是会话摘要的数组，每项和 `zeta_sessions` 推送里 `upsert` 的一项相同（`{id, file, cwd, title, preview, updated, harness, external, archived, pinned, live}`），按请求的顺序，找不到的不在里面 |
| `sessions.search` | `query`、`search` | 在全部去重后的会话里搜索（10 秒、80 个为限）：先搜会话列表里的那些（和 `zeta_sessions` 列出的是同一批：最新的 100 个加置顶的），搜用户和助手说的话（每个会话取第一处命中）；还有更旧的会话时这一段最多用一半时间，剩下的时间和名额再扫旧会话的标题和首句预览（不含 `cwd`）。命中只经推送给：边找边推 `{"type":"sessions.match","search":<名字>,"id":<会话号>,"role":"title"\|"user"\|"assistant","snippet":…}`，不在会话列表里的会话命中时另带 `item`（同 `zeta_sessions` 的列表项）；`search` 是客户端给这次搜索起的名字（任意 JSON 值，原样带回），所以客户端在写出请求之前就知道该认哪些命中；没带时是这个请求的 `id`。找完答汇总 `{scanned, total, matched, complete}`，`complete` 为假是到了时限、个数被截断，或被取消。同一条连接再发 `sessions.search` 时取消上一个还在跑的（上一个照样答汇总，`complete` 为假），客户端断开时也停；客户端按推送的 `search` 只认最新那次的命中。关键词是空白时答出错 |
| `sessions.image` | `file`（会话记录的路径）、`ref`（图片的位置：Claude Code 记录里是 `conv.items` 给的 `行号.块序号[.内层序号]`；Antigravity 会话里是 `agy:<文件名>`（随消息发的图）、`agy-media:<文件名>`（工具结果里的图，agy 存在会话的 `logs/media` 下；会话记录里读出来的和 Antigravity 实时推来的工具结果都只带这个位置，不带图的数据）、`agy-artifact:<文件名>/<版本>`（图片产物；版本跟着文件的修改时刻和大小变，取图时不看、可以不带））；可选 `max_edge`（要缩略图：最长边最多多少像素，产物页的图片格子用） | `result` 是 `{media_type, data}`（base64）。带了 `max_edge` 且原图最长边超过它时，PNG、JPEG、GIF（取第一帧）按比例缩小后重新编码：不透明的编成 JPEG（质量 85），有透明的编成 PNG，`media_type` 随之变；别的格式、超过 64 Mi 像素的、缩完反而更大的照旧给原图；没带或不大于 0 时给原图。位置不对、那一块不是图时答出错 |
| `sessions.occupant` | `session` | Zeta 之外占着这个会话的进程的样子（同 `conv.occupant`）：`{status, waiting_for, hands_over, app, device, local}`，没人占着时 `status` 为 `null` |
| `sessions.handoff` | `session` | 最多十几秒。把会话从别处接过来（同 `conv.handoff`）：`{handed, status}`。核心里开着这个会话的对话时，交出来了就解开它的 `blocked` 并推 `conv.state` |
| `sessions.end` | `session` | 最多十几秒。结束本包占着这个会话的 Claude Code 进程（等于终端里 `/exit`，对话内容留着，下次发消息时 `--resume` 接上）：核心里开着这个会话时同 `conv.end`，没开着、本包托管的进程还在时照 `zeta_host.sh` 的 `end_claude` 结束它；等进程退出再答，马上推的列表项里 `live` 已经为假。`result` 是 `{ended}`：结束了几个，没有时是 0。Zeta 之外占着的不管，那是 `sessions.end_elsewhere` |
| `sessions.end_elsewhere` | `session` | 最多十几秒。结束 Zeta 之外占着这个会话的 Claude Code 进程（先 SIGTERM，十秒不退 SIGKILL），不管那边闲不闲；`sessions.handoff` 只接管闲着（或在等确认）的。`result` 是 `{ended}`：结束了几个，没有时是 0 |
| `sessions.desk_open` | `session` | 在 tmux 会话 `zeta` 里给它开窗口，已经有就不动；窗口的工作目录是会话记录里的 `cwd`，还没有记录时是家目录。`result` 是 `{window}`：tmux 的窗口号，主机上没有 tmux 时为 `null` |
| `sessions.desk_close` | `session` | 关掉它的窗口，`result` 是 `{closed}`：关掉了几个 |

三端（Windows、Android、iOS）的会话列表订阅与操作均经共用中枢 `hub/` 调核心的 `sessions.*` 方法（Android 经 `zeta-hub` + `HubSessionBridge`，Windows 直接链接 `hub/`，iOS 经 XCFramework 链接 `hub/`）：

- 置顶：核心在各台主机保存 `pinned` 标记并在列表项中下发；`hub/pins.go` 统一调用 `sessions.pin`，并负责把旧版客户端本地设置里的置顶键一次性迁到核心（迁完前取核心与本地的并集，删的时机见 `hub/pins.go`）。
- 导出：中枢（`hub.Export`）发 `sessions.export`（带 `sessions` 和 `utc_offset`），按 `parts` 用 `sessionproto.CombineExports` 合成、用 `sessionproto.ExportFileName` 起文件名；Android 侧 `ui/pane/SessionTools.kt` 的 `exportMarkdown` / `exportMarkdowns` 也经 `hub.callCore` 调核心的 `sessions.export`。
- 删除：调用 `sessions.delete`，会话正在进行时核心答 `active` 并提示「对话正在进行，结束后再删」。
- 搜索：中枢（`hub/search.go`）调用 `sessions.search` 并带上递增的 `search` 编号，只认推送里 `search` 等于最新编号的命中；未带 `search` 时核心回退到请求 `id`（`helper/sessionmethods.go` 的 `searchName`）。
- 主机名：见「协议」里 `zeta_hello` 的 `hostname`。
- Go 中枢与 Windows 客户端用到导出文件名、标题清理、图片类型与文件名、接管的 `Occupancy`、`Handoff` 和状态时统一导入 `helper/sessionproto`。

## Claude Code 配置

在聊天输入栏单独发送 `/config`，打开当前对话所在设备的设置；单独发送 `/permissions`，打开工具权限页，用当前对话的工作目录查 MCP 服务器，权限规则仍只读写设备上的用户设置。两条命令是客户端导航，不发给 Claude Code。带参数的 `/config key=value` 仍交给 Claude Code 执行。

设置里各设备页上的新对话默认和配置各页（记忆、Skills、MCP、Subagent、工具权限）读写的是那台主机上 Claude Code（`~/.claude`、`~/.claude.json`）或 Antigravity CLI（`~/.gemini/antigravity-cli/settings.json`、`~/.gemini/config/`）自己的配置，那边终端里的 `claude` / `agy` 同样生效。逻辑在 `helper/claudecfg`，核心的 `config.` 方法（`helper/config.go`）把它交给客户端：所有 `config.*` 请求都可带可选参数 `harness`（`claude` 或 `agy`，缺省 `claude`）；每个请求在自己的 goroutine 里做，做完回复，结果在应答的 `result` 里；失败时 `error` 是给人看的中文说明（不含 Token）。参数和 `id`、`method` 平级。`cwd` 是默认工作目录，省掉时是家目录。标「慢」的要跑 `claude` / `agy` 或连 MCP 服务器，十几秒到一分钟。

| 方法 | 参数 | 结果 |
|---|---|---|
| `config.models.read` | 可选 `harness` | `{relay, model, models: [{id, displayName, supportsEffort, supportedEffortLevels}]}`。使用已保存的中转时，返回中转名、有效默认模型和上游清单；拉不到清单时保留中转名和默认模型，不把官方别名当作上游返回的模型。`relay` 为空时，`claude` 由客户端用 initialize 清单，`agy` 返回缓存或临时 ACP 会话探测到的基础模型目录及各模型支持的思考强度档位。 |
| `config.defaults.read` | | 新对话默认 `{model, permissionMode, toolPermission, efforts: [{model, level}], effort, compactWindow}`。Antigravity 的 `permissionMode` 只看 `agentMode`（`default`、`acceptEdits`、`plan`、`auto`，没写读作 `auto`），`toolPermission` 是默认工具放行（`request-review`、`proceed-in-sandbox`、`always-proceed`、`strict`，没写读作 `request-review`；是 `always-proceed` 时各对话的本对话全部放行开着且关不掉）；Claude Code 没有 `toolPermission`。中转设置里的 `model` 优先，没设时继承设备的 `settings.json`；Claude Code 的其他字段对应 `permissions.defaultMode`、`modelSettings.*.effortLevel`、`effortLevel`、`autoCompactWindow`；Antigravity（非中转）按模型目录把 `settings.json` 里的 `model` 展示名解析成基础模型 `model` 与当前档位 `effort`。 |
| `config.defaults.setModel` | `value`（空串是删掉） | 修改当前来源的默认模型，返回同上。清除中转的模型只恢复继承，不清除设备的模型。Antigravity（非中转）按所选基础模型与沿用/默认档位写入对应的原生展示名。 |
| `config.defaults.setPermissionMode` | `value`（不能为空；Claude Code 的 `bypassPermissions` 是完全放行，写入设备的 Claude Code 用户设置，对新对话生效；Antigravity 只写 `agentMode`，只收四种模式，`toolPermission` 不动） | 同上 |
| `config.defaults.setToolPermission` | `value`（`request-review`、`proceed-in-sandbox`、`always-proceed`、`strict`） | 同上。只写 Antigravity 的 `toolPermission`，`agentMode` 不动；Claude Code 答出错，`code` 为 `cfgToolPermissionAgyOnly` |
| `config.defaults.setEffort` | `model`（完整模型 ID，空串是顶层那一档）、`value`（空串是删掉） | 同上。Antigravity（非中转）只更新 `settings.json` 的 `model` 键为当前默认模型对应档位的原生展示名。 |
| `config.defaults.setCompactWindow` | `value`（token 数，0 是删掉，最小 100000） | 同上 |
| `config.memory.read` | `cwd`、`project` | 记忆页：自动记忆开关、CLAUDE.md、可选的项目（默认工作目录所在的排第一，worktree 算主仓库）、选中项目的 MEMORY.md 和每条记忆 |
| `config.memory.readFile` | `path` | `{content, sha, exists}`；只认 CLAUDE.md 和记忆目录里的 .md |
| `config.memory.writeFile` | `path`、`content`、`sha`（读到时的；原来不存在时空串）、`force` | `{sha}`；编辑期间被别人改过时 `{conflict: true}`，什么都不写 |
| `config.memory.delete` | `path` | 删一条记忆，连同 MEMORY.md 里指向它的那一行 |
| `config.memory.setAuto` | `on` | |
| `config.skills.list` | | `{user: [{name, title, description, enabled, valid}], synced: [{name, description, enabled}]}` |
| `config.skills.import` | `fileName`、`zip`（base64）、`replace` | `{name, exists, existingDescription, replaced, enabled}`；同名的已有又没 `replace` 时 `exists` 为真，什么都不装 |
| `config.skills.setEnabled` | `name`、`title`、`enabled` | 写 skillOverrides |
| `config.skills.delete` | `name` | |
| `config.agents.list` | | `[{file, name, description, model, effort, tools, prompt, extraKeys, sha}]`（`tools` 为 null 是全部工具；`effort` 是前言里 effort 的原值，没写为空，不在 low、medium、high、xhigh、max 里的也照原样带出来；Antigravity 不管 effort，那边的 effort 算在 `extraKeys` 里，`effort` 总为空） |
| `config.agents.save` | `original`（编辑时是读到的那一项，新建为 null）、`draft`（`{name, description, model, effort, tools, prompt}`） | `{file}`；改名时旧文件删掉，不认识的 frontmatter 字段原样留着。`effort` 为空时不写这一行（原来有的去掉），否则只能是 low、medium、high、xhigh、max 之一，或原文件里没改动的原值，别的值报错；Antigravity 下忽略 `effort` |
| `config.agents.delete` | `file` | |
| `config.permissions.read` | `cwd`、`server`、`tools` | 工具权限页：`rules`、`builtin`（每个内置工具的状态；`own` 是它自己那条规则，`rule` 是改它时交给 `setTool` 的名字）、`builtinBulk`、`servers`（每个 MCP 服务器整体的状态和一键开关会加删的规则）；给了 `server` 时 `serverTools` 是它这几个工具的状态，`focus` 是它整体的设置（同 `servers` 的一项；不在配置里的服务器也有，比如手机版的手机工具 `phone`，这时 `scope` 为空），没给时 `focus` 为 null |
| `config.permissions.setTool` | `tool`、`behavior`（allow、ask、deny，空串是去掉），和 read 的参数 | 同 read |
| `config.permissions.add`、`config.permissions.remove` | `behavior`、`rule`，和 read 的参数 | 同 read |
| `config.permissions.replace` | `old`、`new`（各是 `{behavior, rule}`），和 read 的参数 | 同 read；`old` 已经不在了时出错 |
| `config.permissions.bulk` | `group`（`{tools}` 或 `{server}`，两样都空时出错）、`enable`，和 read 的参数 | 同 read |
| `config.mcp.list` | `cwd` | `[{name, scope, type, url, command, args, envKeys, headerKeys, bearer, authHeader, oauth, shadowedBy}]`，密钥只说有没有 |
| `config.mcp.status` | `cwd` | 慢。`claude mcp list` 的结果 `{servers: {"范围/名字": {state, issue}}, connectors}` |
| `config.mcp.tools` | `cwd`、`scope`、`name` | 慢。连上服务器取工具清单 `[{name, description}]`：HTTP、SSE 从主机连，stdio 经登录 shell 起 |
| `config.mcp.addHttp` | `name`、`type`（http、sse）、`url`、`token` | 慢。加到用户配置（`claude mcp add-json`，Token 只走标准输入） |
| `config.mcp.addStdio` | `name`、`command`、`args`、`env` | 慢。同上 |
| `config.mcp.remove` | `cwd`、`scope`、`name` | 慢 |
| `config.mcp.setToken` | `cwd`、`scope`（user、local）、`name`、`token`（空串是去掉） | 慢。删掉重加，重加失败时放回原样 |
| `config.agy.settings.read` | 无 | 读 `~/.gemini/antigravity-cli/settings.json` 中的 Antigravity 专有设置（权限策略、终端沙箱、工作区外访问、产物审查策略、AI Credits、排队消息、规划/执行双模型——除原串 `planner`/`executor` 外按模型目录解析返回 `plannerModel`/`plannerEffort`/`executorModel`/`executorEffort`、沙箱代理仅返回 `hasPassword` 不返回密码明文、可信工作区、自定义模型配置、GCP） |
| `config.agy.settings.update` | `patch` | 局部更新 `~/.gemini/antigravity-cli/settings.json`，保留未知键；`orchestrator` 支持按角色局部更新结构化字段（`plannerModel`/`plannerEffort`/`executorModel`/`executorEffort`，空串清除、拒绝把 Orchestrator 预设自身设为角色、仅终端 `agy` 使用 Orchestrator 模式时生效，当前 `agy acp` 仍按所选预设运行）或兼容原始 `planner`/`executor` 字符串；沙箱代理支持 `password` 与 `clearPassword` |
| `config.plugins.list` | 无 | 跑 `agy plugin list --json`，返回已安装插件列表 |
| `config.plugins.setEnabled` | `name`、`enabled` | 跑 `agy plugin enable|disable <name>` 并返回最新插件列表 |
| `config.plugins.install`、`config.plugins.uninstall` | `target` / `name` | 慢。跑 `agy plugin install|uninstall` 并返回最新插件列表 |
| `config.hooks.read` | `cwd` | 聚合读用户级（`~/.gemini/config/hooks.json`）、项目级（`<cwd>/.agents/hooks.json`）与插件只读钩子 |
| `config.hooks.setEnabled`、`config.hooks.save`、`config.hooks.delete` | `cwd`、`scope`、`name`、`enabled` / `draft` | 切换、保存或删除用户级/项目级钩子（插件钩子只读） |
| `config.sidecars.list`、`config.sidecars.setEnabled` | 无 / `id`、`enabled`、可选 `projectId` | 发现用户与插件 `sidecar.json` 并读写 `~/.gemini/config/config.json` 中 `sidecars.<id>` 启停状态 |
## 账号与额度

核心答 `accounts.` 和 `quota.` 开头的方法（Claude 逻辑在 `helper/accounts`，Antigravity 逻辑在 `helper/agyacct`，入口是 `helper/accounts.go` 的 `handleAccounts`；订阅 `quota.watch` 在 `helper/corehandlers.go` 的 `accountsHandler`），所有 `accounts.*` 与 `quota.*` 请求均可带可选参数 `harness`（`claude` 或 `agy`，缺省 `claude`）。每个请求在自己的 goroutine 里做、做完再答，不挡同一连接上别的请求。参数和 `id`、`method` 平级，结果在 `zeta_reply` 的 `result`；出错时 `ok` 为假，认得出的另带 `code`：`busy`（有会话进程开着，没换）、`no_account`（要换、要删的号不在了）。

账号的存档、换号、加号、删号是仓根 `cli/claude-switch/claudeswitch` 包的账号逻辑，核心在进程里直接调它，终端里的 `claude-switch` 命令调的是同一套：令牌只在主机上搬，结果里只有账号名、邮箱、组织和套餐。改登录状态的请求一个一个来，开着的 Claude Code 都是调用方自己的对话时先等它们退出（最多约 8 秒，刚收掉的要几秒；等到进程真退出：Claude Code 收到 end_session 先删 `~/.claude/sessions` 里的登记、约半秒后才退出，账号逻辑按进程认，所以核心叫停前记下本包登记着的进程，连它们一起等），有别人的就不等（那些不会自己退），不管等没等到都交给账号逻辑，它自己会拒绝（只有换到的就是在用的号时照做：不搬令牌，只把切换记录改对，重新登录回原来的号靠它）。客户端要先收掉自己闲着的对话。换号做到一半进程被结束会留下没做完的 `pending.json`、之后每次换号都被拒绝，所以核心退出、换核心之前先等手上改登录状态的操作做完（`helper/accounts` 的 `Gate`，经 `core.Drainer` 接在核心退出的路上），这期间新到的这类请求、还在等进程退出没开始做的请求都答「核心正在退出」；已经在做的那一次会做完，但它的应答不保证送到（连接随核心退出关掉），客户端重连后重读账号状态；账号请求里出了 panic 时答一句内部出错并记下调用栈，核心不退出。

| 方法 | 参数 | 做什么 |
|---|---|---|
| `accounts.list` | | `result` 是 `{current, accounts, procs, blocker, relays}`：在用的登录（未登录为 `null`，认不出是哪个号时 `name` 为空）、要列的账号（在用的在前，每项 `{name, email, organization, displayName, subscription, plan, refreshExpiresAt, loginEnded, current, parked}`，`refreshExpiresAt` 是续期凭证的到期时刻（Unix 毫秒，不知道时省略），`loginEnded` 为真是 Claude Code 已经结束了这个号的登录（凭据里续期令牌字段还在、值是空字符串；为假时省略），在用的和存着档的都报；`loginEnded` 或续期凭证已到期的号只能重新登录，界面说「登录已失效」，`subscription` 是订阅类型（pro、max、team…，Max 与 Ultra 都是 max），`plan` 是套餐的展示名（Pro、Max、Ultra…，claude-switch 取 Claude Code 存在 `~/.claude.json` 里的服务器资料，旧存档里没有时省略，界面回落到订阅类型）；、`~/.claude/sessions` 登记的还开着的 Claude Code（`{pid, owner, status, kind}`，`owner` 是托管它的 Zeta 包，按进程身上的 `ZETA_HOST` 认）、别的包或终端里的进程挡着换号时的一句说明、中转（见下，每项 `{name, baseUrl, model, hasKey, keyEditable, current}`，没有密钥的值；在用中转时 `current` 为 `null`、那一项的 `current` 为真） |
| `accounts.switch` | `name` | 换成存着的这个号或这个中转 |
| `accounts.save` | | 在用的登录还没记过（在终端里登录了新号）时给它起个空闲的名字记下，`result` 是 `{name}`；在用的是记过的号、切换记录却指着别的账号名（登录时登回了记过的号，比如重新登录失效的号）时把切换记录改回这个号的名字、删掉它登录前存下的旧存档，`name` 是它原来的名字 |
| `accounts.prepare_login` | | 登录另一个号之前：起好新号的名字，把在用的号存档并退出登录，`result` 是 `{name}`；之后的登录（`claude auth login`）由调用方自己跑，登录后的新号由 claude-switch 记成这个名字。手机版和桌面版都用 `accounts.login_start`，这个方法留给自己跑登录命令的调用方（Kotlin 的 `ClaudeCodeQuotaContractTest` 就这样用：真的 `claude auth login` 会打开浏览器） |
| `accounts.remove` | `name` | 删掉一个不在用的号在这台主机上的存档与记录（服务端仍是登录状态） |
| `accounts.login_start` | | 在这台主机上登录一个新号：先同 `accounts.prepare_login` 把在用的号存档并退出登录，再起 `claude auth login`（登录 shell 的环境），`result` 是 `{url, name}`：授权网址和登录后新号的名字（没登录过时 `name` 为空）。客户端打开网址、让用户把授权码贴回来。账号页上在用的号登录已失效时的「重新登录」走的也是它：失效的号照常存档，同一个号登回来时 `accounts.login_code` 记下新号用的是 `accounts.save` 的做法，仍记在原来的名字下。核心里同时只有一个登录，再开始时结束上一个；15 分钟没交成授权码就结束它 |
| `accounts.login_code` | `code` | 把授权码交给在等的登录命令，最多等 1 分钟。成功时记下新号（同 `accounts.save`），`result` 是 `{name}`。出错时 `code` 为 `login_incomplete`：授权码不完整（少了 `#` 和后半段），登录还在等，改了再交；`no_login`：没有在等的登录（没开始、取消了、超时），要重新开始；不带 `code` 的（码没被接受、登录命令出错）登录已经结束，也要重新开始 |
| `accounts.login_cancel` | | 结束正在进行的登录，没有时什么也不做。在用的号已经存档，换号能换回去 |
| `accounts.relay_save` | `name`、`baseUrl`、`key`、`model`、`create` | 添加（`create` 为真；名字不能和已有的账号、中转重名，要填 `key`）或修改一个中转：`baseUrl` 要是 http(s)，`key` 修改时为空表示不改，`model` 为空是不设默认模型 |
| `accounts.relay_remove` | `name` | 删掉一个不在用的中转（在用的拒绝）：设置文件和 Zeta 给它写的密钥文件（别的中转也读它时留着） |
| `accounts.relay_models` | `name`、`baseUrl`、`key` | 用这组地址和密钥拉中转的模型列表（`GET <baseUrl>/v1/models`，`x-api-key` 和 `Authorization: Bearer` 两个头都带，同 Claude Code），`result` 是 `{models}`，每项 `{id, displayName}`；`key` 为空时用已保存的中转 `name` 的密钥文件。Anthropic（`data[].id`、`display_name`）和 OpenAI（`data[].id`）两种返回都认，响应最多 4 MB、20 秒超时、跨源的重定向不跟；出错说原因（鉴权失败、没有这个接口、别的状态码、超时、连不上、不是模型列表），不带密钥。结果不存 |

中转是 claude-switch 的非账号目标（`~/.config/claude-switch/targets/<名字>.json`，一份 Claude Code 设置）：换过去时 claude-switch 把在用的号存档并退出登录，核心之后起 Claude Code（对话进程、tmux 窗口里的 `claude --resume`）都带上 `--settings <这份文件>`（`helper/hostlink.go` 的 `launchArgs`、`helper/accounts` 的 `Settings`，每次起进程时看切换记录），不带时 Claude Code 当成没登录。用户自己配了地址时不带。这条规则在账号逻辑里只有一份（`cli/claude-switch/account` 的 `Launch.Settings`），终端里给 `claude` 包的 shell 函数经 `claude-switch settings` 用同一份：环境里的 `ANTHROPIC_BASE_URL` 不为空，或配置目录（`CLAUDE_CONFIG_DIR`，没设时 `~/.claude`）里 `settings.json` 的 `env.ANTHROPIC_BASE_URL` 是不全是空白的字符串时不带。核心看不到登录环境，配置目录按 `~/.claude` 算，环境里的地址交给起进程的一方：登录环境里有 `ANTHROPIC_BASE_URL` 时托管脚本 `zeta_host.sh` 去掉核心放在参数最前面的那一对，tmux 窗口里的命令也不带（`--settings` 的 `env` 和 `model` 盖过 settings.json 的同名项，2.1.330 实测）。这时仍算在用中转，没有订阅额度。Zeta 写的设置只有 `env.ANTHROPIC_BASE_URL`、`apiKeyHelper`（`cat ~/.local/state/claude-switch/<名字>-key`，密钥文件 0600）和选了默认模型时的 `model`；协议只有 Claude Code 会说的 Anthropic Messages，Zeta 不做协议翻译，OpenAI 协议的上游经能翻译的中转接入。Claude Code 用 apiKeyHelper 的密钥时 `x-api-key` 和 `Authorization: Bearer` 两个头都发（2.1.330 实测；`env` 里的 `ANTHROPIC_API_KEY` 只发前者，`ANTHROPIC_AUTH_TOKEN` 只发后者），所以只认其中一种头的中转也都能用，不用选鉴权方式。设置里的 `model` 盖过这台的 settings.json 里的默认模型，对话里选的（`--model`）又盖过它。用户自己放的目标照样列出、切换、改地址和默认模型，别的设置原样留着；它的 `apiKeyHelper` 是 `cat <家目录里的文件>` 时按那个文件改密钥，别的写法（或密钥写在 `env` 里）只读（`keyEditable` 为假）。密钥的值不回传、不进日志和出错。在用中转时没有订阅额度，见下面额度一段末尾。

额度都是 Claude Code 给的。各账号最近一次的数存在 `~/.cache/zeta-quota/`（按 `~/.claude.json` 里的登录编号分开，同一台上各个包共用），换了号读到的就是新号的。这一组只读写小文件，快。数从三条路进来，存进同一份：

- 对话输出里的 `rate_limit_event`（模型请求的响应头带着 5 小时和每周窗口，数变了 Claude Code 就发一条）：核心收到就把 `rate_limit_info` 并进存着的额度（`conv.Deps.Quota` → `helper/accounts.go` 的 `quotaSink` → `QuotaStore.Event`），客户端不用转交。
- 核心起或接上对话进程时顺便问一次 get_usage（排在 initialize 之后），成功的应答存进去（`QuotaStore.Usage`）；这台主机上同一份登录 5 分钟内只问一次（`autoQuotaEvery`），Claude Code 取额度的接口会限流；登录换了（重新登录、换号，`QuotaStore.LoginStamp` 变了）以后起的头一个进程照问；问了但进程的连接先结束、没等到应答的（取模型清单的临时对话拿到清单就结束）不算问过（`Quota.QueryDropped`）。
- 客户端要马上刷新时（打开额度页、点刷新）：`conv.quota` 借开着的进程问，应答交给 `quota.usage`；没有开着的进程可借，或借的进程没等到应答就结束了（`conv.quota` 答 `errNoProcess`）时，交给 `quota.usage` 的是空的应答，核心自己单起一个只答这个问题的 Claude Code（`accounts.QueryUsage`：不发消息、不存会话、不起 MCP 服务器，带着 `ZETA_HOST=<包>/quota` 的记号，全程拿着换号的锁；没登录时不起，答存着的），问到的同样存进去。

三条路进来的数（`QuotaStore.Event`、`QuotaStore.Usage`）也都交给 agent-usage（仓根 `cli/agent-usage`）的 `reading` 包，在进程内记进那台主机上它的数据目录（`~/.local/share/agent-usage`，按 claude-switch 的切换记录分账号，每周读数有变化才追加一行）：agent-usage 统计各账号的用量和折算金额，靠这些读数估算每周额度，Claude Code 不把额度写进文件，别处拿不到。记不下只写日志，不影响这边的额度。

要跟着变的客户端发 `quota.watch` 订阅（可选 `harness`，不带 `watch` 或为真；`watch` 为假时退订，断开连接也退订，`claude` 与 `agy` 按客户端分开订阅）：先推一行 `{"type":"quota.snapshot","harness":"claude"|"agy","snapshot":…,"relay":…,"loginEnded":…}`（同 `quota.get` 的结果），之后这个核心存了新的数或换了号时，存着的额度（连同 `updatedAt`）和上次推的不一样就再推一行。别的包的核心、终端里的 claude-switch 改的推不到，只读一次的用 `quota.get`。

| 方法 | 参数 | 做什么 |
|---|---|---|
| `quota.get` | 可选 `harness` | `result` 是 `{harness, snapshot, relay, loginEnded}`：在用的账号最近一次的额度，没有时为 `null`；`relay`、`loginEnded` 见下 |
| `quota.watch` | `watch`、可选 `harness` | 订阅（省掉或为真）、退订（为假）对应引擎额度的推送 `quota.snapshot`，见上 |
| `quota.usage` | `response`（get_usage 的应答，control_response 的 `response.response`；为空时核心自己问：Claude 单起一个 Claude Code，`agy` 直接查询）、可选 `harness` | 读成额度并存起来，`result` 是 `{harness, snapshot, fresh}`；这次没取到服务器的数而已有窗口时留着已有的，`fresh` 为假 |
| `quota.event` | `info`（rate_limit_event 的 `rate_limit_info`）、可选 `harness` | 并进存着的额度，`result` 是 `{harness, snapshot, changed}`；核心接着的对话里的事件核心已经存了，不用再交 |

`snapshot` 照 `helper/accounts/quota.go` 的 `Snapshot`：`windows`（每项 `{kind, group, scope, used, resetsAt, severity, active, label}`，`used` 是 0～1 的比例，`severity` 是 `normal`、`warning`、`critical`，`label` 是界面上的名字）、`extra`（额外用量）、`subscription`（订阅类型）、`plan`（套餐的展示名，核心收下额度、读出额度时都取在用登录的 `oauthAccount.planDisplayName`，登录资料里没有时留着快照里已有的，都没有就省略）、`unavailable`（这种登录没有订阅额度；是答话的进程照自己的登录状态说的，凭据文件 `~/.claude/.credentials.json` 在那以后改写过就不再算数，读出来是还没有数）、`blocked`、`blockedUntil`、`updatedAt`。过了重置时刻的窗口怎么显示由客户端按自己的时钟算。

在用中转（切换记录指着非账号目标，`accounts.CurrentRelay`）时没有订阅额度：核心不问也不存（起进程时不顺便问 get_usage，对话里的 rate_limit_event 不存，`conv.quota` 答出错、`code` 为 `errNoSubscription`，即 `sessionproto.CodeNoSubscription`，Go 客户端用 `coreapi.CodeNoSubscription`），`quota.get`、`quota.usage`、`quota.event` 的结果和 `quota.snapshot` 推送里 `snapshot` 为 `null`、`relay` 是那个中转的名字（在用账号时 `relay` 为空串），不推上一个号的旧数。客户端只看 `relay` 决定显不显示订阅额度（账号页、聊天页的用量、侧栏、胶囊、通知），不在各个界面自己猜；换回账号后推来的又是那个号存着的额度。

在用的登录已经结束（Claude Code 把凭据里的续期令牌清成空字符串，`accounts.LoginEnded`，经账号逻辑 `claudeswitch.Switcher.LoginEnded` 判：先读凭据文件，续期令牌被清空了才读 `~/.claude.json`）时同样没有订阅额度可问：核心不问也不存，Claude Code 这时答的「这种登录没有订阅额度」也不存（不然 `unavailable` 会被当成 API Key 这类登录），`conv.quota` 同样答 `errNoSubscription`；`quota.get`、`quota.usage`、`quota.event` 的结果和 `quota.snapshot` 推送里 `snapshot` 为 `null`、`relay` 为空串、`loginEnded` 为 `true`（别的时候为 `false`）。客户端看到 `loginEnded` 就在额度那里只说「登录已失效」，没有窗口和「刷新」，和 `snapshot.unavailable`（这种登录没有订阅额度）分开说。重新登录后推来的又是那个号存着的额度。中枢把它交给各端：`hub/accounts` 的 `Quota.LoginEnded`（`Footnote` 这时是「登录已失效」），手机桥的账号页 JSON 里额度视图 `quota.login_ended`，每个账号 `expired`（`loginEnded` 或续期凭证已到期，由中枢判，各端照着显示）；在用的号 `current` 与 `expired` 都为真时界面把「当前」换成「重新登录」（`accounts.login`）。

## 存储与文件

设置里的存储页、文件浏览和按路径取图片，做完就答（`helper/oneshots.go`），各在自己的 goroutine 里做，慢的不挡同一条连接后面的请求。`files.ls`、`files.read`、`images.file` 和同名的子命令（`ls`、`read`、`file-image`）共用一份实现。参数和 `id`、`method` 平级；不合要求（会话号不像会话号、路径不是绝对路径、类别不认识）时整个请求出错，什么也不做。

| 方法 | 参数 | 结果 |
|---|---|---|
| `storage.scan` | `keep`（客户端认为正在进行、要保护的会话号） | `{kinds, projects, cleanupPeriodDays}`：各类（`{key, bytes, files, freeable, items, busy, parts: [{name, bytes, items}], error}`，`busy` 是正在运行、这类先不清的工具，`error` 为真是这一类没统计成）、`~/.claude/projects` 下各项目（`{dir, bytes, files, sessions, cwd}`）、settings.json 的 `cleanupPeriodDays`（没设为 `null`）。慢，几秒到几分钟 |
| `storage.sessions` | `project`、`keep` | `{sessions: [{id, file, bytes, updated, live}], rest}`：一个项目里每个会话（记录加同名目录）占多少，`rest` 是不属于任何会话的 |
| `storage.clean` | `kind`（`storage.scan` 的 `key`，`apt` 除外：它要 root）、`keep` | `{key, freed, removed, failed, busy}`：清掉这类里能安全删的（规矩见 `helper/storage.go` 开头），`busy` 不为 `null` 时整类没清 |
| `files.ls` | `path`（绝对路径） | `{path, total, truncated, entries}`：目录在前、再按名字排，只给前 2000 项；每项 `{name, dir, kind, size, mtime, target, broken}`（`kind` 是 dir、file、link、other；`dir` 为真的能点进去；`target`、`broken` 只有符号链接有） |
| `files.read` | `path`、`bytes`（读多少，省掉是 256 KiB，最多 4 MiB） | `{size, truncated, text}`；看着像二进制时 `{size, binary: true}` |
| `images.file` | `path`（`~` 开头的从家目录算） | `{media_type, data}`：主机上的一个图片文件（按扩展名认类型，最大 30 MB），`data` 是 base64 |

`files.ls`、`files.read` 读不了时答出错，`code` 是 `missing`（不存在）、`not_dir`（不是目录）、`not_file`（不是普通文件）、`denied`（没有权限）或 `error`。

看到的是核心进程自己的文件系统。手机上核心只看得到它启动那一刻挂着的共享文件夹和组，共享文件夹页增删以后才换一个新的（`core-takeover`，见「架构」）；单起的子命令每次进 Debian 时现挂，总是现在的样子。所以手机客户端浏览本机文件、读本机的图片文件仍各起一次子命令，不依赖换核心是否及时；查共享文件夹（`zeta-helper mounts`）要看的正是新进入的进程挂不挂得上，而且在换核心之前做，也走子命令，核心里不设 `files.mounts`。远程主机上没有这回事。

## 主机

| 方法 | 参数 | 结果 |
|---|---|---|
| `system.cpu` | 无 | `{percent, cores}`：这台主机整机的 CPU 忙碌百分比（0～100 的整数，读不了 `/proc/stat` 时为 `null`）和逻辑核数。最多等 0.1 秒 |
| `system.idle` | 无 | `{minutes}`：这台主机设的闲置超时（多久结束进程，分钟，0 是不自动结束），没设时是 10 |
| `system.set_idle` | `minutes`（0～1440 的整数） | 写下这台主机的闲置时长，结果同 `system.idle`；不合要求时出错、不写 |
| `system.claude` | 无 | `{version}`：这台主机上 Claude Code 的版本（`claude --version` 的版本号），没装或跑不起来时为 `null`。和对话起的是同一个 claude：登录 shell 的环境，PATH 末尾补 `~/.local/bin`（`helper/claudeupdate.go`） |
| `system.claude_update` | 无 | 在这台主机上跑 `claude update`（最多 5 分钟），`{ok, before, version, output}`：`ok` 是它退出码为 0，`before`、`version` 是更新前后的版本（没装为 `null`），`output` 是输出的最后 8 行。同一个核心里同时只跑一次，后到的答出错。已在跑的 Claude Code 进程不受影响，之后起的用新版本。设置页每台远程主机一行「Claude Code」（`ClaudeCodeUpdateRow`）；手机本机的在 Linux 环境页，走 Debian 里的同一条命令 |
| `system.claude_install` | 无 | 在这台主机上下载并执行 Claude Code 官方安装脚本（`https://claude.ai/install.sh`，最多 5 分钟），返回格式同 `system.claude_update`；与 `system.claude_update` 共用互斥锁，装完读不到可执行版本时 `ok` 为假 |
| `system.agy` | 无 | `{version}`：这台主机上 Antigravity CLI 的版本（`agy --version` 提取的版本号），没装或跑不起来时为 `null` |
| `system.agy_update` | 无 | 在这台主机上跑 `agy update`（最多 5 分钟），`{ok, before, version, output}`，独立互斥锁防止并发更新；已在跑的 `agy` 进程不受影响 |
| `system.agy_install` | 无 | 在这台主机上下载并执行 Antigravity CLI 官方安装脚本（`https://antigravity.google/cli/install.sh`，最多 5 分钟），返回格式同 `system.agy_update`；与 `system.agy_update` 共用互斥锁，成功时清掉模型目录缓存，装完读不到可执行版本时 `ok` 为假 |

闲置时长存在主机上的 `~/.config/<ZETA_NAME>/idle-minutes`（`helper/idle.go`），托管脚本的看门狗每轮（一分钟）重读（`zeta_host.sh` 的 `idle_limit`）：没有客户端接着、又闲着的 Claude Code 进程数满这么多分钟就结束，改了对已经在跑的进程马上生效；几个客户端连同一台主机看到的是同一个值。设置页每台主机一项「闲置超时」。客户端只在有人看着时拿着对话：切走的、Zeta 切到后台时的当前对话，闲着就在几秒后放开（`ConversationHub.retireWhenIdle`）；手机上的前台服务只在有对话在忙时保着 Zeta，闲着的进程不靠它（托管的进程不随应用退出），所以进程什么时候结束只看这一个时长。例外是等不了的几处：换账号、登录前（`accounts.*` 里改登录的，claude-switch 有 Claude Code 开着就不换，留着的进程以后被接回时还用着旧登录）和 `core-takeover` 换核心看新挂载时，核心先结束本包闲着的托管进程（`endIdleHosted`），在忙的不动。

算法和 Claude Code 状态栏常用的 cpu% 一样（`helper/cpu.go`）：两次读 `/proc/stat` 汇总行，忙碌占比是 1 减去空闲增量除以总增量，空闲含 iowait。上一次的读数在核心的内存里，几个客户端共用；离上一次不到 0.5 秒直接答上一次的数，没有上一次或上一次超过 5 分钟时就地采样 0.1 秒。聊天页输入栏上的负载标识（`ui/chat/HostLoad.kt`）在聊天页看得见时每 5 秒借那台主机对话用的连接问一次（对话里有了消息以后才显示、才问；还没发过消息的新对话不显示，也不为它连主机），显示的是对话所在那台主机（手机本机的 Debian 或远程主机）的负载；问不到时显示一道横线。

## 诊断

这台主机上 Claude Code 与 Antigravity CLI 那边的日志，给客户端的诊断页看、打包（`helper/diag.go`，做完就答，同「存储与文件」那几个）。只读，读的位置：在跑的对话进程的标准错误（托管目录的 `err.log`）、结束的对话进程留下的那份（`zeta_host.sh` 存到 `~/.cache/<ZETA_NAME>/stderr/`）、Claude Code 的调试日志（`~/.claude/debug/`）与 Antigravity CLI 的运行日志（`~/.gemini/antigravity-cli/log/*.log`，跳过 `cli.log` 等符号链接；存储清理项 `agy-logs` 同样只清理超过 10 分钟的普通日志文件，不碰会话数据）。

| 方法 | 参数 | 结果 |
|---|---|---|
| `diag.files` | 无 | `{files: [{kind, path, size, modified, title}]}`：`kind` 是 `running`（在跑的，`title` 是托管目录记的对话标题）、`finished`（结束的，最近 20 份）、`debug`（调试日志，最近 30 个），按这个顺序列，同一类里新的在前；`modified` 是毫秒。符号链接不列（`~/.claude/debug/latest`） |
| `diag.tail` | `path`（`diag.files` 列的那几处之一）、`redact`（为真时打码） | `{text, size, truncated}`：文件的最后 64 KiB，按 UTF-8 解，开头被切开的半个字丢掉、坏字节换成替代符；`size` 是整个文件多大，`truncated` 为真是前面还有没取的。别处的路径、带 `.` 或 `..` 的、符号链接都答出错 |

打码（`redact` 为真）用 `helper/redact`：token、密码、Cookie、私钥块、网址里的密码这类值换成「[已打码]」，规则和用例同手机版诊断包的 `Redact.kt`。桌面版与手机版的诊断页均经 `diag.files` / `diag.tail` 读取任意设备（手机本机、经 Debian 远程或直连远程）的日志并按需打码导出（手机版在 `core/diag/DiagCore.kt`，另由 `DiagScripts.PROBE` 探测本机 Debian 版本号）；各自的环境信息和安装记录在本地打码。

## Android 共用中枢（zeta-hub）

Android 端通过独立 Go 子进程 `zeta-hub`（`hub/cmd/zeta-hub`，协议桥接在 `hub/androidbridge` 与 `app/.../core/hub/`）接入三端共用的 `hub/mobile` 与 `client/` 逻辑层，涵盖会话列表、对话、账号与额度、工具配置、草稿与常用指令、远程主机直连/探测与 `core` 方法转发。

- 打包与启动：Gradle 任务 `zetaHub` 以 `CGO_ENABLED=0`、`-tags "no_embed_assets no_mathtex"` 将其编译为 `android/arm64` 原生可执行库 `lib/arm64-v8a/libzeta_hub.so`（段对齐 64 KB，`useLegacyPackaging = true` 安装时解至 `nativeLibraryDir`）。测试版（debug 变体）另带 `linux/amd64` 的 `libzeta_hub_x86_64.so` 供 x86_64 模拟器运行，正式版由 `mergeReleaseNativeLibs` 校验仅包含 `libzeta_hub.so`。JVM 单元测试使用宿主机版 `zetaHubHost`。
- Android 回调：Ed25519 主密钥存放在 Android Keystore，`zeta-hub` 经 JSON-RPC 反向回调请求应用提供公钥（`key`）、签名（`sign`）与系统 DNS 解析（`resolve`）；手机工具调用与界面语言变更（`set_lang`）也经同一进程通道往返。
- 本机 Debian 单次命令：手机本机文件浏览、共享文件夹校验（`ls`/`read`/`mounts`/`file-image`/`core-takeover`）与本机 Debian 环境安装维护（`EnvController`）保留 `EnvShell` / `LocalHelper` 单次进 Debian 执行，确保每次反映最新挂载状态。
- 子进程意外退出：一个应用进程里至多有一个就绪过的 `zeta-hub`，`ZetaHubClient` 不重启它。每次意外退出（`shutdown` 关掉的不算）记一条退出记录（`files/diag/hub-exits.json`：原因、退出码或信号、已运行多久、标准错误末尾；诊断页「zeta-hub 子进程」一组与诊断包的 `hub-exits.txt`）。就绪过的子进程意外退出时，记录落盘、运行日志写完后结束应用进程（`Process.killProcess`），系统因为绑着无障碍服务和数字助理把应用重新拉起，核心在主机上不受影响，新进程拉起新的 `zeta-hub`；起来不到 30 秒（`ZetaHubClient.STABLE_UPTIME_MS`）就退出的另记一次连续启动失败。防止「拉起、再崩、再拉起」循环：连续启动失败达到 3 次（`ZetaHubClient.MAX_START_FAILURES`）时不再结束应用，弹提示，这个应用进程里不再起 `zeta-hub`，之后的调用都以带原因的报错失败（诊断页可见连续启动失败次数和原因）。就绪之前就失败的（起不来、握手或 `init` 不成）不结束应用，记一次连续启动失败，下一次调用再试。连续启动失败次数在子进程稳定运行满 30 秒后归零。设备上核对用 `tools/phone-tests/hub-exit.sh`。
- 对话编号：中枢交出的对话编号（`conv_id`，形如 `<设备>/<序号>`）在一个 `zeta-hub` 进程里只发一次。`open`、`new`、`fork` 都在核心循环上立即返回 `{ok, conv_id}`（应答严格早于本次产生的 `changed` / `event` 写出），远端打开或分支尚未完成期间的聊天页操作经 `Hub.WaitChatReady` 排队等待就绪。`bg.send`、`bg.stop`、`bg.reply_prompt`、`bg.leave` 只收 `conv_id`，按编号精确查找已打开的对话（`bg.leave` 找不到或为空时只清理记录与在途后台打开，既不为关它去打开，也不会碰聊天窗格；其余找不到或为空时直接报未打开，需要按会话号或 key 在后台打开或接回由界面先调 `bg.open_and_send`）。聊天页的方法（`hub/mobile` 里经 `inChat` 登记的，如 `chat.send`、`chat.prepare`、`stoptask`、`composer.model`）参数带 `conv_id` 时同样按编号精确查找，对那个对话做、不换聊天窗格，找不到时报未打开；Android 对不在聊天页上的对话调这些方法一律带上它（`HubConversationBridge.chatTarget`），只有聊天页上的对话才会让聊天窗格打开它。`bg.open_and_send` 的 `images` 随 `text` 一起发出（数字助理带的截图），`model`、`effort`、`hint` 先经 `conv.preset` 定好。`conv.mcp_reply` 也只收 `conv_id`，`conv_id` 为空时指向当前聊天窗格，非空时严格按编号匹配。`new` 带 `key`（`conv.state` 的 key）时接回核心里那个还没有会话号的对话，核心里已经没有时照新对话打开；连接断开重连时还没有会话号的对话同样按 key 接回。点开或按 key 接回的对话已在后台开着时（按核心推来的忙闲先在后台打开了）换到聊天窗格，不另开一份。
- 统一推送序号：`hub/androidbridge` 推送的 `changed` 与 `event` 顶层均携带共用 `mobile.Core` 的单调递增 `seq`。`ZetaHubClient` 在单线程（`zeta-hub-push`）里串行处理快照、增量拉取与事件派发（按 `(seq, arrivalOrder)` 排序，仅在快照/增量成功落地时推进 `syncedSeq`，确保 `state.delta` 的 `since` 与服务端 `baseline.seq` 对齐）；`HubConversationBridge` 严格按 `conv_id` 分发补丁与事件，并按各对话的 `lastProjectionSeq` 防止合并高序号增量后被旧序号事件回退状态。
- 订阅后台对话的实时内容：`state` / `state.delta` 的 `chat` 只是聊天窗格里的那个对话。界面要看不在聊天窗格里的对话的实时内容时调 `bg.watch {conv_ids: [...]}`（整份替换上一次的订阅，空数组是都不订阅），之后 `state`、`state.snapshot` 带 `background`：每个订阅着、开着、又不在聊天窗格里的对话一份 `Chat`（字段同 `chat`，没有 `composer`）；`state.delta` 的 `background` 只带这期间变了的那几个，条目是各自的增量，没带的照旧。一个对话的条目同一时刻只从一处交：换进聊天窗格后归 `chat`（整份开始），换出来回到后台时 `background` 从整份重新开始；订阅时、全量回退时、`resync` 后也都从整份开始（`chat.Conversation.TakeAll` 在同一把锁里取整份与清掉未取的变化，整份和之后的增量之间不漏不重）。没订阅时没有这一块，iOS、桌面版不订阅，收到的不变。Android 上 `Conversation.watchLive` 按次数计订阅（数字助理面板、顶部胶囊开始看时订阅，不看了退订），`HubConversationBridge` 在订阅的对话或它们的编号变了、`zeta-hub` 新起时把此刻的整份编号经 `bg.watch` 交过去，收到的 `background` 按 `conv_id` 用 `applyHubProjection` 套到对应的对话上。没被订阅的后台对话一轮答完时由 `turnFinished` 事件带的最终回答补一条（`Conversation.withFinalAnswer`：最后一条已是这段回答时不补，最后一条是推来的、还在出字的那段时换成完整的，其余接在后面）；被订阅的靠增量，不补。
