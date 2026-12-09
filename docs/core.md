# Go 核心

Zeta 的核心逻辑统一放在 Go 核心里：每台远程 Linux 主机（以及可选的手机本机 Debian）上运行 `zeta-helper serve` / `zeta-helper core`，统一承载多个 Code Agent（Claude Code、Antigravity CLI `agy`、Codex）的会话与业务状态；两端共用 `client/` 与 `hub/` 逻辑层（各端原生框架与目录分工见 `docs/architecture.md`）。

## 架构

- 核心：`zeta-helper serve`（`helper/`）。客户端经一条常驻连接与它通信：远程主机上是 SSH 通道（经手机 Debian 的 OpenSSH 或直连），手机本机是进 Debian 的管道，不开端口。会话列表、对话归约、确认与提问排队、后台任务、工具配置、账号与额度都在核心里；会话目录用 inotify 监听，只推变化部分。
- 新的接手：helper 编进构建序号（`helper/`、`go.mod`、`go.sum` 最后一次提交的时间，经 `-ldflags` 写入）。serve 比在跑的核心新时发 `core.handover`：旧核心停接新连接、关掉到托管进程的连接（进程照跑）、删套接字退出；serve 用自己的程序拉起新核心，新核心只接上在回答、等确认、有后台任务的托管进程，闲着的留给看门狗或下次发消息时接回。serve 不比核心新（含序号相同的开发构建）时不交班。
- 换一个看得到新挂载的核心：手机上每次进 Debian 是新的挂载命名空间（`zeta_enter.sh` 的 `unshare -m`），常驻核心和它起的 Claude Code 只看得到启动那刻的挂载和组。共享文件夹增删后，客户端经新的进入跑 `zeta-helper core-takeover`（`helper/takeover.go`），不论版本都交班。看不到新文件夹的 Claude Code（客户端按 `host_key` 判断）要先 `conv.end`、再 `core-takeover`：反过来的话新核心不接闲着的托管进程、结束不到它，下次 start 又接回这个看不到的（`ui/chat/AttachPathDialogs.kt`）。
- 协议只做加法：新方法、新字段可以加，已有的不改不删；客户端忽略不认识的字段，核心对缺的字段按零值处理。非改不可的不兼容改动提升 `protocol`，比核心旧的客户端连上时明说「主机上的 Zeta 服务比这个客户端新，请更新」。
- 模块边界：`helper/accounts/slotstore` 是 Agy 与 Codex 共用的槽位状态机、文件锁、中转与额度缓存内核（Claude 沿用零依赖的 `helper/claudeswitch`）；`helper/bridgekit` 是 `agybridge` 与 `codexbridge` 共用的 stdio JSON-RPC 传输与协议内核；`helper/claudestore`、`agystore`、`codexstore` 对等，经 `harness` 接缝提供历史、子代理与存储清理；`helper/conv` 经 `conv.Deps` 的 `HostRuntime`、`SessionStore`、`SessionCoord` 与外围解耦。中枢端口见 `docs/architecture.md`。

## 协议

一行一个 JSON（`helper/serve.go`），方法按前缀分发（`helper/corehandlers.go`）。要点：

- 连上先收到 `zeta_hello`（字段见 `helper/serve.go` 发出它的那行）。`protocol` 仅在变更已有消息语义时递增。中枢每次连上用 `hostname` 更新设备主机名（`hub/hostname.go`，作未命名设备的默认名）；加设备时的探测（`hub/mobile` 的 `probe.via`、Windows 的 `host.ProbeWithTZ`）在装 `zeta-helper` 前另查主机名。
- 客户端报自己是哪台设备：收到 `zeta_hello` 后、别的请求之前发 `core.client`（`{"device":"<设备名>","lang":"zh-Hans|en"}`），每次连上都发，换界面语言时再发；`device` 为空的只更新语言。核心按 `lang` 出只回给这条连接的文字（`docs/i18n.md`）。serve 转发时补上自己环境里的 `SSH_CONNECTION`（`ssh`）。核心自己答它（`helper/core` 的 `Client.Introduced`，不经 `core.Mux`，所以不在方法表里），按 `helper/occupancy/where.go` 定设备：无 `ssh` 或来源是回环的是本机；来源在 `tailscale status --json` 里对得上的用机器名；否则用报的设备名，没报用地址。对话把最近发消息的客户端写进托管目录 `meta.json` 的 `client`（`helper/conv/device.go`），别的包查占用时读它；不报的旧客户端记成 `{}`。
- 请求带 `id` 和 `method`，每个请求回一行 `zeta_reply`；订阅类方法之后另有推送。要按原因处理的错误带 `code`（各方法里列着），没带的只给人看。慢的方法（`config.`、`accounts.`、`quota.`、`storage.`、`files.`、`images.`、`system.`、订阅以外的 `sessions.`，以及 `conv.` 里要等 Claude Code 或别处进程的几个）各自做完再答，不挡同一连接后面的请求；应答顺序不一定同请求，客户端按 `id` 对。
- 版本：每个客户端起自己那个版本的 serve（程序按内容哈希装，见 `client/hostlink`），serve 只转发；同一个包只有一个核心，版本新的接手（见「架构」）。
- 会话列表：`sessions.watch` 订阅，先推整份 `zeta_sessions`（`full` 为真），之后只推变了的几项（`helper/internal/sessions/watch.go`）；再发一次给整份，`sessions.unwatch` 退订。每项 `{id, file, cwd, title, preview, preview_code, updated, created, replied, rank, harness, external, archived, pinned, live}`，时刻都是毫秒：`updated` 是记录文件修改时刻；`created` 取第一条带 `timestamp` 的行；`replied` 取最后一条主线上答完的 assistant 消息（`stop_reason` 有值且不是 `tool_use`、`pause_turn`），没答过同 `created`（`helper/claudestore/summary.go`）；`rank` 是侧栏手动排序位置，大的在上，没拖过的同 `created`。`live`：有活着的 Claude Code、Antigravity 或 Codex 进程占着这个会话，托管的、终端里的都算（认法见 `helper/occupancy/scan.go`；`external` 同源）；登记文件常在进程被杀后留着，所以订阅每 10 秒核对一次。列的是最新 100 个会话加不在其中的置顶会话。
- 协议里的类型和客户端也要照着做的规则（导出文件名与几份导出的合成、标题怎么清理、图片的类型与保存用的文件名、接管的类型与状态、错误代号、任务清单的项、子代理页的状态）在 `helper/sessionproto`：只放类型、常量和纯函数，不依赖核心的其余部分，核心和 Go 写的客户端（Windows）都导入它，不各写一份。

## 对话

对话的状态在核心进程 `zeta-helper core` 里（框架 `helper/core`，对话处理器 `helper/conv`）：每台主机每个 Linux 用户、每个包（`ZETA_NAME`）一个，监听 `~/.cache/<ZETA_NAME>/core/core.sock`（目录只有本人能进；测试用 `ZETA_CORE_DIR` 换目录）。同目录的 `core.lock`（flock，写着进程号）保证只有一个：已有核心在听时新起的直接退出，崩溃留下的套接字由拿到锁的清掉。核心连上先发 `core_hello`（`build`、`version`），serve 据此决定用它还是让它交班，不转给客户端。serve 收到 ping 以外的第一个请求时才连核心，没人听就拉起一个（`core` 子命令，标准错误追加到 `core.log`），约 5 秒连不上时这个请求答出错。核心没了时 serve 跟着退出，客户端重连、重新订阅。

- 托管不变：核心经 `zeta-helper host-run`（`helper/host/`，`host.sock` 与原子 `meta.json`）起和接 CLI / 进程内桥接，serve/core 重启、升级、崩溃都不结束进行中的对话，core 里只存能重建的状态。核心起来时扫托管进程（`helper/internal/harness/env.go` 的 `HostedProcesses`），接上在回答、等确认、有后台任务的（载入历史、从输出日志下一行读起、重排没答的确认，按 `meta.json` 的 `user_mode`/`user_effort`/`allow_all` 恢复），闲着的断开，下次发消息时 `host.Manager.Start` 接回。Android 收到 `conv.activity` 时把本地没打开的进行中会话接入后台。会话显式覆盖的思考强度另存 `~/.config/<ZETA_NAME>/session-efforts.json`（`helper/conv/effort_store.go`），与历史里实际用的档位分开：没显式覆盖的会话打开时只用历史档位占 `usage.applied_effort`，`conv.state.effort` 保持 `null`；复用的空闲托管进程带着旧 `user_effort` 时经 `OnJoinFor` 下发 `effortLevel: null` 解除。
- 谁接着：对话被打开它的客户端「拿着」（`conv.open` 到 `conv.close`，断线也算放开）。没人拿着又闲着满 30 秒（还没发过消息的分支满 10 分钟：没有会话号，收掉就没了，重连时按 `key` 重开），核心断开托管进程（`Link.Leave`：只关连接，进程照跑，由看门狗按「主机」的 `system.idle` 收掉）；没人拿着但还在进行的，做完再断。核心没有连接、处理器也闲着满 60 秒就退出；SIGTERM 时也干净退出并删套接字。
- 同一个会话只有一份状态：几个客户端（手机、电脑）打开同一个会话号拿到的是同一个对话，各自收到同样的推送，谁发的消息、谁答的确认都对所有人生效。
- 编号唯一：确认、提问、MCP 表单、手机工具的 `request_id` 和流式消息的 `message.id` 在核心运行期间不重复（客户端按它记草稿与提醒，核心按它交回回答、对上流式片段）。Claude Code 自己发 UUID；进程内桥接经 `helper/bridgekit` 的 `IDSource` 取号（每个桥接进程一段随机标识、序号不清零），断线重放的确认沿用原号。

请求都带 `conv`：客户端自己给对话起的名字，在这条连接里不重复，`conv.open` 时起好，之后的请求和推送都用它（名字先定下来，打开后紧跟着的推送就不会比应答先到却对不上号）。参数和 `id`、`method` 平级，请求的写法以 `helper/conv/manager.go` 的 `request` 为准：

| 方法 | 参数 | 做什么 |
|---|---|---|
| `conv.open` | `session`（接着已有会话时）、`file`（可省）、`key`、`cwd`、`title`、`harness`（`claude`、`agy`、`codex`；打开已有会话时自动识别，新对话缺省 `claude`）、`options`、`choices` | 打开一个对话。带 `key` 时重开核心里那个对话；它已不在时有会话号就按会话号开，没有答 `conversation_gone`。核心里已有这个会话时拿到的就是它；接着推整份 `conv.state` 和 `conv.items`。历史只载入最近约 800 条事件，更早的数记在 `earlier`。`choices`（写法同 `conv.harness`、`conv.model` 等的 `value`、`conv.preset` 的 `hint`，`agy` 另有 `allow_all`；选回默认写空串）是客户端记着的用户选择与定时任务、数字助理预设：只在对话还没有会话号时照它定，补上核心收掉对话、换核心或请求没送到时丢掉的选择（`helper/conv` 的 `Choices`） |
| `conv.close` | | 这个客户端放开它 |
| `conv.options` | `options` | 改起进程用的设置（`helper/conv/conv.go` 的 `Options`；按客户端分开记，起进程时用发起它的那个客户端的），下次起进程时生效 |
| `conv.send` | `text`、`images`（`[{media_type, data, original}]`：`original` 指向 `files` 里那张原图，表示这是它的缩小图；核心把单独的图排前、缩小图按 `files` 顺序排后，系统提示说明这个对应）、`files`（主机上的路径，客户端先上传；核心照终端版加 `@"路径"`）、`mode`、`allow_all`、`rules` | 发一条消息；回答进行中时排队。没有附件时 `!` 开头一行在三家下都直接执行命令，命令（`shouldQuery` 为假）与输出两行交回上下文，输出那行让模型回一轮（`helper/conv` 的 `shellIntoContext`）。只有 `/exit` 或 `/quit` 时不发给 Claude Code（stream-json 下不认），照 `conv.end` 结束进程。`mode`、`allow_all`（只 `agy`）、`rules` 只给后台运行（定时任务、通知触发）用 |
| `conv.interrupt` | | 停止这一轮，排队的消息撤回 |
| `conv.steer` | | 立即插话，同终端的 send now：支持 `interrupt_send_now_v1`（init 的 capabilities）的进程（如 Claude Code 与 Codex）发带 `send_now` 和排队第一条 `message_uuid` 的 interrupt。应答 `delivering` 时正在跑的工具挪到后台、消息并进这一轮，这一轮不停；`stopped`、`interrupted` 时这一轮以「已打断，先处理插话」这条提示收尾、排队的消息接着开始（被打断的那一轮不单推 `conv.turn` finished，插话答完时推一次）；`nothing_waiting` 时什么也不做。不认时发普通的 interrupt |
| `conv.cancel` | `uuid`、`recall` | 撤回一条排队的消息；`recall` 时放回输入框（`recalled`） |
| `conv.take_recalled` | | 输入框取走 `recalled`，`result` 是那条消息（`{uuid, text, images, files}`，没有时为 `null`） |
| `conv.answer` | `request_id`、`reply` | 回应工具确认、计划审批、提问（`reply` 是 `helper/prompt/reply.go` 的 `Reply`） |
| `conv.elicit` | `request_id`、`action`、`values` | 回应 MCP 表单（`action` 是 accept、decline、cancel）。`values` 是字段键 → 字符串数组（多选几项就几个，其余一个），核心按表单的类型换成 Claude Code 要的值；有字段不合要求时不交出去，`result` 是 `{errors: {键: 原因}}` |
| `conv.model`、`conv.effort`、`conv.mode` | `value` | 只管这个对话的模型、思考强度、权限模式；`null` 回到默认。`agy` 对话的模式是 `default`、`acceptEdits`、`plan`、`auto` 四种，`codex` 对话的模式是 `read-only`、`on-request`、`full-auto`、`danger-full-access` 四种（实际选项以工具描述为准） |
| `conv.set_allow_all` | `allow_all` | 开关 `agy` 对话的「本对话全部放行」：开着时工具确认由桥自动批准（提问类照常问），和模式任意搭配；只管这个对话，不写设置文件，桥换了进程（闲置收掉后 `--resume` 再起）照样开着。设置里 `toolPermission` 已是 `always-proceed` 时开着且关不掉。非 `agy` 对话答出错，`code` 为 `errAllowAllAgyOnly` |
| `conv.harness` | `value` | 在对话尚未开始（无会话号、无消息条目、无活跃子进程）时切换引擎（`claude`、`agy` 或 `codex`），更新默认权限模式与该引擎缓存的斜杠命令并推 `conv.state`；对话已开始时答出错 |
| `conv.set_agent`、`conv.set_extra_dirs`、`conv.set_sandbox` | `value` / `extra_dirs` / `sandbox` | 在新对话尚未开始（没有会话号、没有条目、不在回答）时设置 `--agent`、可重复的 `--add-dir` 附加目录（三家工具都有）与 `--sandbox` 终端沙箱（`agy` 与 `codex` 支持）启动项并推 `conv.state`；值变了而有为斜杠命令、MCP 面板预先起好的进程时先收掉它，下次照新的启动项起。对话已开始时答出错，`code` 为 `errLaunchLocked`；不支持沙箱的工具（如 Claude Code）设 `sandbox` 答出错，`code` 为 `errSandboxAgyOnly` |
| `conv.artifacts`、`conv.artifact_read` | 无 / `name` | 列出或读取 Antigravity 会话 `brain/<session>` 下的可见产物（排除 `.system_generated`、`.zeta_*` 与目录外符号链接）。每份带真实路径 `path`、按内容认的 `kind`（`image` 另带交给 `sessions.image` 的 `image` 位置；`markdown`、`text` 在清单里带最多 14 行、700 字节的 `preview`；`binary`）和分组 `group`（`image`、`document`、`other`，规则见 `helper/agystore/artifacts.go` 的 `artifactGroup`；认不出的当 `other`）。`conv.artifact_read` 只给 `markdown`、`text` 带 `content`（最多 512 KiB，截了时 `truncated` 为真） |
| `conv.preset` | `model`、`effort`、`hint` | 定时任务、数字助理给这个对话预设模型、思考强度，`hint` 追加进 `--append-system-prompt`（下次起进程时生效）；空的那项不改 |
| `conv.compact` | | 压缩上下文 |
| `conv.prepare` | | 只起好进程、不发消息（不开一轮），`commands`、`models` 随 initialize 的应答到来，输入斜杠命令、看模型清单前用。按这个客户端的 `options` 起；已有进程、会话被别处占着（`blocked`）、历史还在载入、正在剪会话时什么也不做；起不来时同发消息时一样在列表里加一条「启动失败」。起好的进程闲着，没人拿着时照常满 30 秒断开 |
| `conv.stop_task` | `task` | 停一个后台任务 |
| `conv.task_output` | `task`、`watch` | 不带 `watch` 时读一次后台命令的最后 8 KiB，`result` 是 `{text, total_bytes, truncated, error}`；对话没接着进程时为 `null`。带 `watch` 时立即应答（`result` 为 `null`）：为真时开始给这个客户端推这个任务的 `conv.task_output`，为假时停；放开对话、断开时也停。有人看着时核心每秒问一次 Claude Code，输出变了才推；任务结束后再读一次就不再问。客户端不用自己定时拉 |
| `conv.end` | | 结束这个会话的进程（等于终端里 `/exit`），对话内容留着，下次发消息时 `--resume` 接上。对话没接着进程（没人拿着闲满 30 秒后核心放开了它、交班时新核心不接闲着的）而本包托管的进程还在跑这个会话时，照样经 `host.sock` 发送 `stop` 结束它（`helper/conv` 的 `Deps.EndHosted`）。客户端手上没有核心里的那份对话时（闲着放开过）改发 `sessions.end` |
| `conv.occupant` | | Zeta 之外占着这个会话的进程（终端 CLI 或另一个包托管的）的状态：`result` 是 `helper/sessionproto` 的 `Occupancy`，没人占着时 `status` 为 `null`。`app` 为 `terminal`、`zeta`、`zeta-dev` 或原样 entrypoint；设备归属规则同「协议」的 `core.client`（`helper/occupancy/where.go`）。`blocked` 期间核心每 3 秒更新并随 `conv.state.occupant` 推送，卡片文案由中枢 `hub/chat` 生成 |
| `conv.handoff` | | 用户点「接管」时发：把会话从别处接过来（那边闲着或在等确认时让它退出，正忙时不动），要等那边退出，最多十几秒。`result` 是 `{handed, status}`（`sessionproto.Handoff`）；交出来了（没人占着也算）就解开 `blocked` 并推 `conv.state`（锁着期间会话记录变了时先重读历史，见 `conv.state` 的 `blocked`），没交出来时 `status` 是那边的状态，发了中断还不退的是 `stuck`。那边自己退出时核心自动解开，客户端不用代发 |
| `conv.earlier` | `rest` | 载入更早的一页接到最前面（`rest` 为真时载完剩下的全部，对话内查找用）。新的一页经 `conv.items` 推成一次替换（`at` 0、`remove` 0），不推整份，客户端据此保住正看着的位置；读完才回应答。同一时间只读一页，正在读时答出错。会话记录在别处被改过（比如终端里剪到了更早的地方）时答出错，`code` 为 `history_changed`（「会话记录在别处改过，重新打开这个对话再看更早的内容」），重试没用 |
| `conv.rewrite` | `target`、`text`、`images`、`files`、`resend` | 编辑或重新生成：`target` 是那条用户消息的条目 `id`。请 Claude Code 剪掉它和之后的内容（`rewind_conversation`，会话号不变），剪成了再发新消息；没剪成时列表恢复原样、新消息放回 `recalled`，列表里加一条出错提示，这一轮以 `failed` 结束。`resend` 为真时是重新生成：照 `target` 那条消息原样重发，文字、图片（会话记录里的由核心自己取回）和附件路径都由核心从那一项取，`text`、`images`、`files` 不看；取不回图片时答出错、什么也不剪。`can_rewind` 为假、找不到这一项时答出错；剪的期间 `conv.send` 也答出错，客户端把字留在输入框里 |
| `conv.drop` | `target` | 删掉这一轮和之后的（只剪不发），没剪成时恢复并提示原因 |
| `conv.code_changes` | `target` | 把文件改回这条消息之前会动到哪些（`rewind_files` 的 dry_run，只看不改），`result` 是 `{files, insertions, deletions}`，没有可还原的为 `null` |
| `conv.restore_code` | `target`、`drop`、`text`、`images`、`files`、`resend` | 把文件改回这条消息之前（终端 `/rewind` 的 Restore code）。还原成了再接着做：带了新消息（`text`、`images`、`files` 同 `conv.rewrite`）或 `resend` 为真（照 `target` 原样重发，同 `conv.rewrite`）时照 `conv.rewrite` 剪掉这一轮再发，剪不成同样放回 `recalled`；没带新消息、`drop` 为真时删这一轮。没还原成时不剪，带着的新消息放回 `recalled`（还没开始一轮，不推 `conv.turn`）。结果以列表里的提示告知 |
| `conv.fork` | `as`、`last`、`options` | 从条目 `last` 所在那一轮之后分支：新对话由这个客户端以名字 `as` 拿着（同 `conv.open`，推整份；不带 `options` 时沿用这个客户端给原对话的），原对话不动。原对话还没有会话号、或下一轮剪不准时答出错。新对话先显示到那一轮为止的内容，标题是「分支 · 原标题」（重名时编号），发出第一条消息时对话进程才从原会话复制出新会话（`--fork-session`）；从中间分支时先剪掉下一轮 |
| `conv.quota` | | 借这个对话开着的进程问一次订阅额度（`get_usage`），`result` 是应答里的 `response` 原样（交给 `quota.usage`，见「账号与额度」）；没有进程、进程没等到应答就结束时出错，`code` 为 `errNoProcess`（客户端改把空的应答交给 `quota.usage`）。核心自己也会存额度（见「账号与额度」），这个方法只在客户端要马上刷新时用 |
| `conv.mcp_status` | | 这个 Claude Code 进程连着的 MCP 服务器，`result` 是 `{servers: [...]}`（`helper/conv/mcp.go` 的 `MCPStatus`），怎么显示由核心定，客户端照字段画；`builtin` 为真的（`transport` 为 `sdk`）放最后一组、不给操作，用户级 stdio 的 `zeta-phone-use` 不算 builtin；不带服务器配置（可能有令牌）。还没起进程时照 `conv.prepare` 起一个。以下 MCP 方法同样：非 Claude Code 对话答 `errMcpClaudeOnly`；Claude Code 答出错时 `code` 为 `errMcpFailed`、`detail` 是原文；最多等 2 分钟 |
| `conv.mcp_toggle`、`conv.mcp_reconnect`、`conv.mcp_logout` | `name`，`mcp_toggle` 另有 `enabled` | 开关、重连一台服务器，或清掉它的登录（`mcp_toggle`、`mcp_reconnect`、`mcp_clear_auth`），只对这个进程生效，不改配置文件；成了再取一次状态，`result` 同 `conv.mcp_status` |
| `conv.mcp_login` | `name` | 登录一台要 OAuth 的服务器（`mcp_authenticate`）。要用户去登录时 `result` 是 `{auth_url, callback_expected}`：客户端打开 `auth_url`，`callback_expected` 为真时登录后让用户把浏览器最后跳到的网址（`localhost` 回调，远程主机上打不开也不要紧）交给 `conv.mcp_login_callback`。不用用户登录时 `auth_url` 为空，核心已重连，`servers` 是状态 |
| `conv.mcp_login_callback` | `name`、`callback_url` | 交回登录后浏览器最后跳到的网址（`mcp_oauth_callback_url`）。网址不对（不是这次登录的、没有授权码）时答出错，这次登录还等着，可以再交；交对了核心接着重连这台（Claude Code 换到令牌后不自己重连）再取状态，`result` 同 `conv.mcp_status` |
| `conv.subagent` | `tool_use_id`、`watch` | 子代理查看页：`watch` 为真时开始推该子代理的 `conv.subagent`，为假、放开对话或断开时停。传入会话号时核心先核对它属于本对话执行树或 Antigravity swarm 名册，不在范围内拒绝；同一子代理经 `callID` 与 `UUID` 打开的共享状态。可查看的步骤由核心在 `conv.items` 上标 `subagent: true`；Claude Code 2.1.333 起在子代理里跑的斜杠命令只记成 `local_command`，核心补出 Skill 步骤，`tool_use_id` 为 `zeta-fork-<子代理 id>`（`helper/transcript/forked.go`） |
| `conv.swarm` | `watch` | 协同工作板看板订阅：`watch` 为真时先推整份 `conv.swarm`（默认最新 200 条帖子、省略条数 `omitted`、总条数 `total` 与全部快变字段），之后在有人看着时按轮询节奏检查磁盘状态并推变化；`watch` 为假、放开对话或断开连接时自动停看。再发一次 `watch: true` 从整份重推 |
| `conv.swarm_earlier` | `beforeSeq`、`limit`（可省，默认 200、上限 500）、`fromSeq`（可省）、`boardEpoch`（可省） | 取协同工作板中严格早于 `beforeSeq` 的更早帖子（升序）。指定 `fromSeq` 时拉取覆盖 `[fromSeq, beforeSeq)` 的全部帖子，供 `#序号` 引用一次定位；`result` 为 `{messages, omitted, total, boardEpoch, stale}`，其中 `omitted` 为本次返回之前还剩多少更早帖子，磁盘文件读取出错或与传入 `boardEpoch` 不一致时 `stale` 为真 |
| `conv.agent_tree` | `watch` | 多代理执行树看板订阅：`watch` 为真时异步读盘并推送完整 `conv.agent_tree`（扁平 `nodes`、系统告警 `alerts` 与确定性裁剪后带截断预览的 `messages`），之后在有订阅者时按轮询节奏检查磁盘状态并推变化；`watch` 为假、放开对话或断开连接时自动停看 |
| `conv.agent_tree_message` | `key`（`conv.state` 的 `key`）、`node_id`、`message_id` | 按需取核心里那个对话执行树中某节点的一条消息全文 `{id, nodeId, fromId, fromLabel, toId, toLabel, title, content, truncated, timestamp, time}`；不带 `conv`、免持对话走大块通道调用。核心先核对 `node_id` 归属本会话树（含 `pastSessions` 与 `forkSource`），再限制读取在该节点消息目录内；越权或非法文件名均拒绝，对话不在核心里时答 `conversation_gone` |
| `conv.image` | `key`（`conv.state` 的 `key`）、`image`（图的 `key`） | 取核心里那个对话条目中一张实时收到的图（`kind` 为 `inline`）的原文，`result` 同 `sessions.image`（`{media_type, data}`）。声明了 `options.image_refs` 的客户端收到的条目里这些图只有 `key`，画到时用它取。不带 `conv`、不要求这条连接拿着那个对话：客户端从取大块数据的那条连接上取，几百 KB 的应答不挡对话的推送。对话已经不在核心里时答出错，`code` 为 `conversation_gone`；没有这张图时答出错 |
| `conv.tool_detail` | `key`（`conv.state` 的 `key`）、可选 `step_id`、`subagent_id`、`prompt_id`、`lang` | 按需取核心里那个对话中指定工具步骤或待确认请求的完整展开详情 `{text}`：`prompt_id` 非空时查待确认的权限请求；`subagent_id` 非空时查该子代理的 `step_id`；否则查主对话的 `step_id`；`lang` 省掉时用这条连接的语言。声明了 `options.lean_steps` 的客户端只收摘要，展开或确认时从大块连接调用它；对话不在核心里时答 `conversation_gone` |
| `conv.activity` | `watch` | 不带 `conv`。订阅（`watch` 省掉或为真，可以和 `sessions.watch` 一样只发方法名）或退订这个核心里各会话的忙闲，见推送 `conv.activity` |

`options`（都可省，写法见 `helper/conv/conv.go` 的 `Options`）：`env`（只给这个 Claude Code 进程的环境变量，比如自动压缩）、`system_prompt`（`--append-system-prompt`）、`auto_title`（一轮后请 Claude Code 起标题）、`compact_percent`（自动压缩的百分比，用量条用）、`image_refs`（推给这个客户端的 `conv.items` 里实时收到的图只带 `key`、不带 `data`，要看时用 `conv.image` 取：截了几十张图的对话整份推一次就是几十 MB，打开对话、每次重推一组工作过程都要带上；没声明的带原文）、`item_append`（流式回答与思考追加增量）、`away`（亮屏退后台状态控制，单客户端独立按 2 秒节流推送）、`silent`（息屏静默态控制，暂停流式 `conv.items` 与非紧急 `conv.state` 推送，仅即时放行关键状态与 `conv.turn`，切回时整份补齐）、`lean_steps`（除直连手机工具外的工具步骤与工具确认请求在推送中省去完整 `input`，客户端展开时按需经 `conv.tool_detail` 拉取）、`step_patch`（已有工作组内单步变更或尾部追加新步骤时改为推 `step_patch` 增量，避免工作组整组重推）。

`options` 按客户端分开记：起进程时用发起这次起进程的那个客户端的（发消息、压缩等）。

`reply`（`helper/prompt/reply.go` 的 `Reply`）：`{"kind":"allow"}`、`{"kind":"allow_always"}`（照建议以后不再问）、`{"kind":"deny","feedback":…}`（不写理由时和终端里按 Esc 一样停下这一轮）、`{"kind":"approve_plan","mode":…}`、`{"kind":"answer","answers":{问题:回答},"notes":{问题:备注}}`、`{"kind":"clarify","answers":…,"notes":…}`。

`agy` 对话由 `host-run` 在进程内直接运行 `helper/agybridge`（经 `helper/bridgekit` 公共内核），对核心说和 Claude Code 一样的 stream-json，权限这块另有：模式只有 `default`、`acceptEdits`、`plan`、`auto` 四种（对应 ACP 的 `default`、`accept-edits`、`plan`、`auto`），没指定时照设置里的 `agentMode`；「本对话全部放行」是单独的开关，开着时桥对工具确认自动批准（`AskUserQuestion`、`ask_question` 照常交给用户），不改模式。核心起桥时开着就带 `--allow-all`，之后用控制请求 `set_allow_all`（`allow_all` 布尔）开关，应答是 `{allow_all, allow_all_locked}`；`system` 的 `init`、`status` 行除 `permissionMode` 外带 `allowAll`、`allowAllLocked`，`initialize` 的应答带 `allow_all`、`allow_all_locked`。`allowAll` 是开着（用户开的或锁定的），锁定是会话开始时设置里 `toolPermission` 已是 `always-proceed`：这时关了也照样开着。桥不写设置文件。 ACP 不带工具读到的图片数据（`read_file` 读图片只推一句文字），图在会话的 `logs/media` 目录里、由会话记录那一步的 `media` 字段指过去：桥看那个目录里新写入的文件，到记录里找它属于哪次调用，把图的位置（`agy-media:<文件名>`，同读历史时给的）补进那次调用的结果（`helper/agybridge/toolmedia.go`）。「工具完成」的通知和图、记录行写入磁盘没有固定的先后（1.5.21 实测前后只差几毫秒）：通知先到时桥先发不带图的结果，之后定时复查、每个工具完成和一轮结束前再查，配上图就用同一个调用号把带图的结果再发一遍，核心用后一份盖掉前一份；一轮结束以后才写入磁盘的不再补，重新打开对话读历史时有。

推送（都带 `conv`）：

- `conv.state`：对话的状态。`full` 为真时是整份，否则只有变了的字段。字段：`key`（这个对话在核心里的标识，整个核心里不重复，`conv.open` 可带它重开）、`harness`（`claude`、`agy` 或 `codex`）、`session`、`title`、`cwd`、`process`（有没有接着进程）、`busy`、`status`（等待指示旁的一句，比如正在重试；另带 `status_code`、`status_args`，见 `docs/i18n.md`「核心种类码清单」）、`tasks`（后台任务清单，每项是 `helper/tasks/task.go` 的 `Task`）、`queued`（排队的消息）、`steering`、`prompts`（等用户回应的请求，按到达顺序，界面弹第一个；每项是 `helper/prompt/prompt.go` 的 `Prompt`，`kind` 为 `permission` 或 `elicitation`；后台子代理发起的带 `agent_id` 和 `agent_label`：确认框上它的叫法，是发起它的 Agent 调用写的说明，找不到时是「后台子代理」）、`recalled`、`model`（这个对话指定的）、`reported_model`（进程报的模型）、`effort`（没选时为 `null`，同 `model`）、`agent`（新对话 `--agent` 启动项，未设时为 `null`）、`extra_dirs`（新对话 `--add-dir` 附加目录列表）、`sandbox`（新对话 `--sandbox` 终端沙箱开关）、`artifacts`（Antigravity 会话 `brain/<session>` 下的可见产物摘要列表，每项同 `conv.artifacts`，带 `kind`、`group`）、`swarm`（从 Antigravity 原生磁盘文件读取的协同工作板慢变状态 `{title, members, workingCount, alertCount, remoteUnsupported, backend, readError}`，无时为 `null`）、`agent_tree`（引擎无关的多代理执行树慢变摘要 `{roots, totalNodes, activeCount, alertCount, activeLabel, activeAction}`，无子节点时为 `null`）、`mode`（`{user, process, shown}`：用户在这个对话里的、进程现在用的、输入栏显示的；`shown` 是 `user`，没有时是对应引擎设置里的默认，都不知道时为空串）、`allow_all`（`agy` 对话的本对话全部放行 `{on, locked}`：`on` 是开着（用户开的或设置锁定的），`locked` 是设置里 `toolPermission` 已是 `always-proceed`、关不掉，有进程时以桥报的为准；其他工具对话为 `null`）、`model_from_session`（模型由进程照会话记录定：接着已有会话或是分支，又没在这个对话里指定模型；模型菜单这时不勾任何一项）、`commands`（斜杠命令与技能，initialize 应答或 `commands_updated` 报的那份，`__` 开头的内部命令和没有名字的项已滤掉，技能项可带 `kind: "skill"`。Codex 桥接把内置 `/compact`、`/review`、`/clear` 与 `skills/list` 已启用技能汇总到同一清单，并随 `skills/changed` 刷新；用户发出的 `/技能名` 与 `$技能名` 均按技能引用块转发给 Codex。核心按引擎和工作目录分桶记着每台主机上最近一次拿到的原始清单，存在核心目录的 `commands.json`（丢了只是少一份提示），并按引擎全局使用记录稳定重排后下发：Codex 双向读写原生 `~/.codex/slash_command_usage.json` 与 `~/.codex/mention_usage.json`，Claude Code 只读合并 `~/.claude.json` 的 `skillUsage` 并用同目录 `command-usage.json` 补记内置命令，Antigravity 用 `command-usage.json` 独立维护。还没起进程时打开对话也直接给出来：先找同一引擎同一工作目录的，没有时用同一引擎最近拿到的那份；都没有时为 `null`）、`models`、`usage`（用量条，`helper/usage/snapshot.go` 的 `Usage`）、`todos`（当前的任务清单，没有时是空数组。每项 `{key, content, active_form, status}`（`sessionproto.Todo`）：`status` 是 `pending`、`in_progress`、`completed`，`active_form` 是进行中时的说法，没有时同 `content`。核心归约时顺手维护：TaskCreate、TaskUpdate、TodoWrite 和 `agy` 的 `update_steps` 都算，任务工具的清单不空就用它，否则用最后一次整表写入；旧清单全部做完后又新建任务算开了一份新清单；接着旧会话时连同没载入的更早历史一起还原。规则在 `helper/conv/todos.go`）、`loading_history`、`earlier`（会话记录里还没载入的更早事件数，0 是全载入了）、`earlier_loading`（正在载入更早的一页）、`can_rewind`（现在能不能编辑、重新生成、删除一轮、还原代码、分支：这一轮结束了，没有等确认、排队的消息，没在剪、没在载入历史，会话没被别处占着；仅 Claude Code 支持，其他工具恒为假）、`blocked`（会话正被 Zeta 之外的进程占着：打开时有别处的进程占着就为真（核心里已有这个会话、又接着自己的进程时不查：终端里接回时 SessionStart hook 让这边的进程退出，核心随之锁上），起进程时才发现被占着也会变真；已有的对话因为另一个客户端打开而锁上时，拿着它的客户端一起收到；为真时发消息、压缩答出错，`conv.handoff` 接过来后解开，那边自己退出了核心也自动解开。锁上时核心记下会话记录文件的大小和修改时刻，解开前对照：变了（比如终端里又答了几轮）就重读最近一段历史，换掉整个列表，用量、任务清单、`earlier` 和模型、思考强度一起换，同重新打开对话；之后 `--resume` 起的进程只送新输出，不重读就看不到那边答的。客户端收到的是一次整段替换的 `conv.items`，照常重画。读的时候还锁着，列表里没有记录以外要留的东西（`helper/conv/occupant.go`））、`occupant`（`blocked` 时占着会话的那个进程的样子，同 `conv.occupant` 的 `result`：`{status, waiting_for, hands_over, app, harness, device, local}`，「别处运行」卡片的标题照 `app`、`device`、`local` 说在哪，正文照 `status` 说、`hands_over` 为真时给「接管」；不 `blocked` 或还没查到时为 `null`。`blocked` 期间核心每 3 秒查一次，每个对话只查一份，变了才推；查到没人占着就解开 `blocked`）、`host_key`（接着的托管进程的标识，托管目录是 `~/.cache/<ZETA_NAME>/hosts/<host_key>`，客户端拿它找那个进程，比如看新挂上的共享文件夹它看不看得到；没接着进程时为空）、`rewinding`（正在等 Claude Code 剪会话或还原代码，谁发起的都算；这期间输入栏不收字）、`last_activity`（最近一次有动静的时刻，Unix 毫秒，取整到秒：发出消息、一轮开始、输出改了列表、重试、压缩；客户端拿它算「已等待 N 秒」，0 是还没有过）。
- `conv.items`：聊天条目（格式见 `helper/transcript/items.go`）。带文字的思考块是 `thought` 条目（`text`、`streaming`），单独一项排在工作过程之间，客户端照回答排正文、不带复制，不折进工作组；没文字的思考（多数只有签名）仍是工作组里的一步。`full` 为真时 `items` 是整份；`append` 非空时是单条文本/思考的流式追加；`step_patch` 非空时是对下标 `at` 处工作组（核对 `id`）的单步更新（`updates: [{index, step}]`）与尾部新步骤追加（`append`）；否则是一次替换：从下标 `at` 起去掉 `remove` 项、换成 `items`。流式回答时通常只换最后一两项。用户消息（`kind` 为 `user`）另有核心算好的这一轮能做什么，规则同 `conv.rewrite`、`conv.fork` 执行时的核对（`helper/conv/rounds.go`），变了随条目推：`rewindable`（Claude Code 认得这条消息，能编辑、重新生成、删除这一轮、还原代码）、`forkable`（对话有会话号，能从这一轮之后分支：是最后一轮，或下一轮的用户消息 Claude Code 认得）、`round_last`（这一轮的操作行挂在哪一项下面：这一轮最后一项不是灰色提示的，即回答、中间说明、工作过程或出错提示；这一轮除了用户消息只有灰色提示时省掉，只能从用户消息的菜单操作）。一轮从一条用户消息起到下一条用户消息之前，第一条用户消息之前的内容不属于任何一轮。这几个只看列表，真能做还要 `conv.state` 的 `can_rewind` 为真；`conv.fork` 的 `last` 给这一轮里任何一项都行。之后还有几轮（确认框里说一起丢掉多少）由客户端数后面的用户消息，不放进条目：每加一轮前面每一项都要变、要重推整个列表。另一个 Claude Code 会话发来的消息（会话互通：记录里是 `queued_command` 附件，`origin.kind` 为 `peer`）也是用户条目，带 `peer`（发信会话的名字），`text` 是不带 `<cross-session-message>` 外壳的正文；客户端把它画成「来自对话 名字」的卡片，不当成用户亲手写的。Zeta 托管的进程（`-p` 模式）不注册会话互通的套接字，收不到这种消息，所以只在历史里出现（终端里跑过的会话）。
- 工具调用的样子：`conv.items` 里工具那一步（`helper/transcript` 的 `Step`）和 `conv.state` 的 `prompts` 里 `kind` 为 `permission` 的每一项（`helper/prompt` 的 `Prompt`）都带核心按工具名和参数算好的样子（`helper/transcript/present.go` 的 `Look`），客户端直接按这些字段渲染：`icon`（图标类别：`terminal`、`file`、`image`（读的是图片文件）、`edit`、`search`、`globe`、`agent`、`checklist`、`question`、`sparkle`、`timer`、`puzzle`、`phone`、`tap`、`swipe`、`link`、`wrench`；认不出的当 `wrench`）、`title`（一行标题，源语言）、`title_code` 和 `title_args`（标题在核心文字表里的种类码和参数，客户端按自己的语言出字；标题是原文时没有：命令的说明或首行、MCP 工具名、没认出的工具名）、`phone_tool`（手机工具去掉 `mcp__zeta-phone-use__`、`mcp__zeta_phone_use__` 或旧 `mcp__phone__` 前缀后的名字，不是手机工具时没有）、`phone_args`（手机工具的参数不在 `input` 顶层时的那份：Antigravity 经 `call_mcp_tool` 调手机工具，参数在 `Arguments` 里；直接调的手机工具没有，参数就是 `input`）、`path`（读写文件工具操作的文件路径，如 Read、Write、Edit、MultiEdit 等，别的不填，客户端据此提供复制路径）、`has_detail`（布尔，表示这次工具调用是否有可展开的详情正文，与详情渲染同口径计算；开启 `options.lean_steps` 后客户端不收完整 `input`，据此决定是否显示可展开样式）。步骤的样子随名字、参数到达重算，还没收到参数时按名字算。展开后的详情（整份参数、Write 的整个文件内容）不随推送下发，客户端展开时另取：核心客户端调 `conv.tool_detail`（或兼容进程内参数调 `transcript.PresentToolMap`），手机版经中枢的 `tool.detail`（见「移动端中枢（hub/mobile）」）。改文件的工具那一步另带 `diff`（`helper/transcript` 的 `Diff`，规则在 `diff.go` 的 `diffOf`），客户端照着画红绿对比：Claude Code 在结果里给了 `structuredPatch` 时照它（带文件里的真实行号），没给时（会话记录里读来的、还在跑的、Antigravity 的）核心按工具名和参数里的新旧内容对比出来，名字、参数、结果到达时跟着重算，没改成（`failed`）时没有。认的工具：Claude Code 的 Write、Edit、MultiEdit、NotebookEdit，Antigravity 的 write_file、write_to_file、edit_file、replace_file_content、multi_replace_file_content。工具调用名按做的事分的类别和各样参数在哪个键，每种工具一张表（`helper/harnessdef` 的 `Tools`，合起来查用 `ToolNamed`），样子、对比、读到的图和导出里的一行摘要都查它。字段：`path`（改的文件）、`created`（画成新文件，`hunks` 是整份内容：Claude Code 说新建了，或还不知道是不是新建的 Write）、`overwrite`（Write 整份重写了已有的文件；两个都不是时是改了其中几处）、`numbered`（行号是文件里的真实行号；为假时只是两段新旧文字里的行号，不显示）、`truncated`（参数被截断过，对比只到截断处）、`replace_all`（所有相同的片段都换了）、`hunks`（每段 `{lines}`，一行 `{kind, text, old, new}`，`kind` 是 `context`、`added`、`removed`，不适用的行号省掉）。Claude Code 结果里的 `structuredPatch` 与 Antigravity 实时 diff 块只在核心内部解析为 `Patch` 供 `diffOf` 计算 `diff`。读图片的工具（Claude Code 的 Read，Antigravity 的 read_file、view_file）结果里的图带 `read_from`：读的那个文件，回答里写的图片路径读不到时客户端拿它找这张图代替。MCP 工具名的认法：`mcp__<服务器>__<工具>`（Claude Code 的写法）按第一个 `__` 分成「服务器 · 工具」，服务器是 `zeta-phone-use`、`zeta_phone_use` 或旧 `phone` 的是手机工具。Antigravity 直接调的 MCP 工具名是 `mcp_<服务器>_<工具>`，服务器名、工具名照原样拼起来，两边都可能带下划线，只凭名字分不出服务器名在哪结束；`helper/agystore` 的 `NormalizeMCPToolNameFor` 按用户级（`~/.gemini/config/mcp_config.json`）、未停用的用户级插件（`~/.gemini/config/plugins/*/mcp_config.json`）、工作区插件（`<工作区根目录>/.agents/plugins/*/mcp_config.json`）里生效的服务器名（加上内置保留的 `zeta-phone-use` 与旧 `phone`）取对得上的最长那个，规范成 `mcp__<服务器>__<工具>`（经 `call_mcp_tool` 调的也规范成这样）；对不上的剩下的部分恰好一个下划线时只有一种分法，照样规范，否则原样留着，展示时整段作标题，也不按这种写法认手机工具。
- `conv.turn`：一轮的起止，客户端据此提醒。`phase` 是 `started` 或 `finished`；结束时带 `outcome`（`done`、`stopped`、`failed`、`interrupted`：回答中进程没了，包括意外退出、结束进程、会话被别处接走或要起进程时发现被别处占着）、一句 `text`（配种类码 `code`）、本轮回复（或失败提示）的纯文本开头 `preview` 以及本轮最终回答正文 `answer`（叫停、中断或无文字内容时省掉）。中枢照它记着对话在不在回答（`hub/chat` 的 `Conversation.Busy`：收到 `started` 后到 `finished` 为止都算），所以回答中进程没了时核心也推一条 `finished`。
- `conv.subagent`：看着的那个子代理（`tool_use_id`）的记录，只发给用 `conv.subagent` 看着它的客户端。条目和 `conv.items` 同格式、同增量规则（第一次 `full`）；另有 `meta`（`{agent_id, agent_type, description, model, effort, finished, stopped, background}`；`model`、`effort` 是记录里最近一次回答实际用的模型和思考强度，还没有回答时是派它时指定的（meta.json、Agent 调用参数或 swarm 名册里的，可能是 `sonnet` 这样的别名，没指定时省掉）；记录旁的 meta 还没读到时核心先用发起它的 Agent 调用参数或本对话 swarm 名册填上 `description`（swarm 成员为「成员名」或「成员名 · 任务」）、`agent_type`、`model`、`effort`，都找不到时为 `null`）、`outcome`（`completed`、`failed`、`stopped`，还没结束时省掉；依次看输出流的 `task_notification`、记录旁 meta 的 `finished`/`stoppedByUser`、发起它的技能那一步的结果：在子代理里跑的技能和直接输入的命令，Claude Code 不往 meta 里写 `finished`，载入历史后只有那一步的结果说得出它答完了）、`prompt`（交给它的任务；记录还没读到时同样先用 Agent 调用的 `prompt`；swarm 成员用消息板上交给它的最近一帖交办（`kind` 为 `brief`、以「@成员名」开头）去掉开头 @ 后的正文，成员记录里的第一条是唤醒通知，不是任务；没有交办帖的成员（协调者）仍用记录里的第一条输入）、`tool_uses`、`running`、`loaded`、`missing`（记录文件还没有）、`failure`（读失败的原因）、`error`（子代理执行失败的原因，区别于读记录失败的 `failure`）、`file`、`skipped`（只留最近一段，前面略去了几条），以及 `state`：查看页显示的状态，核心按先后定好，客户端只把它换成文案。取值（`sessionproto` 的 `Subagent*`）依次是 `running`（在跑，优先）、`loading`（还没读到记录）、`read_failed`（还没读到、读失败了，原因在 `failure`）、`missing`（记录文件没有）、`completed`、`failed`、`stopped`（结局）、`waiting`（swarm 成员在看板上等着被唤醒），都不是时 `unfinished`（不在跑又不知道结局：进程没等它做完就没了）。swarm 成员另带 `swarm_status`：它在看板上的状态（`working`、`waiting`、`killed`），客户端照看板的说法显示（工作中、等待、已终止），不是成员时省掉。客户端在缺了这个字段或为空串时（核心首次推送尚未到达）当 `loading`，认不出的非空值（核心以后加的）当 `unfinished`。各端直接按 `state` 字段映射文案显示。条目以外的字段每次都是整份；只有那些字段变了时条目部分是空的替换（`at` 0、`remove` 0、`items` 空）。对同一个子代理再发一次 `watch` 为真时从整份重新推。
- `conv.swarm`：协同工作板的实时看板快照与增量，只发给用 `conv.swarm` 订阅它的客户端。顶层字段：`full`、`id`、`title`、`backend`、`remoteUnsupported`、`head`、`boardEpoch`、`workingCount`、`alertCount`、`omitted`、`total`、`readError`、`stale`、`lastPostTime`、`plan`（`{goal: {title, line}, tasks: {成员: 任务}, threads: [{id, title, goal, tasks}]}`）、`channels`（`[{name, topic, createdBy, archived}]`）、`alerts`（`[{id, kind, member, conversationId, detail, since}]`）、`members`（`[{name, role, model, status, wakeMode, conversationId, steps, activity, activityKind, posts, lastPostSeq, lastPostTime, unread, channels, failure, isRoleWorker}]`）、`messages`（每条保留已解析的 `seq`、`agent`、`text`、`time`、`timestamp`、`kind`、`requestId`、`channel`、`control`、`mentions`、`all`、`channelMentions`、`viaChannel`、`seqRefs`）。首次推送、重订、`boardEpoch` 变化（如 `board.jsonl` 重写/截断）、有控制消息追加或新增超过单窗 200 条时推 `full: true`（携带最新 200 条帖子与准确 `omitted`）；正常仅追加新帖或仅成员状态/步骤/计划/告警/出错状态变化时推增量（`full: false`，`messages` 仅带上次之后新增的帖子，无新帖时省略 `messages`，客户端保留本地已拉取的 `omitted` 基线并覆盖最新状态字段）。磁盘文件损坏或超限时保留上一份良好快照并带上 `readError` 与 `stale: true`；`backend` 非 `local` 时 `remoteUnsupported` 为真。
- `conv.agent_tree`：多代理执行树的实时看板快照，只发给用 `conv.agent_tree` 订阅它的客户端。顶层字段：`sessionId`、`nodes`（扁平节点列表，每项含 `id`、`parentId`、`depth`、`typeName`、`role`、`label`、`model`、`status`（`running`/`waiting`/`completed`/`failed`/`stopped`/`killed`）、`waitReason`、`killed`、`swarmMember`、`steps`、`toolUses`、`activity`、`activityKind`、`summary`、`failure`、`spawnStepIndex`、`startedAt`、`updatedAt`、`transcriptMtime`）、`messages`（白名单过滤并确定性裁剪的节点间消息/汇报/报错/通知预览，每项含 `id`、`nodeId`、`fromId`、`fromLabel`、`toId`、`toLabel`、`kind`、`title`、`preview`、`truncated`、`read`、`timestamp`、`time`）、`alerts`（`[{id, kind, nodeId, label, detail, since}]`）、`totalNodes`、`activeCount`、`alertCount`、`totalMessages`、`readError`、`stale`。单条完整正文按需经 `conv.agent_tree_message` 拉取。
- `conv.task_output`：看着的那个后台任务（`task`）的输出，只发给用 `conv.task_output` 带 `watch` 看着它的客户端。字段同那个方法不带 `watch` 时的 `result`（`text`、`total_bytes`、`truncated`、`error`），每次都是整份（最多 8 KiB）；开始看时先推一份，之后输出变了才推。
- `conv.activity`（不带 `conv`，只发给订阅了的客户端）：`{sessions: {会话号: {activity, tasks, turn_end, turn_outcome, turn_preview}}}`，每次变了推整份，订阅时先给一份。`activity` 是 `waiting`（等用户回应）、`answering`（在回答）、`background`（这一轮答完了，后台任务还在跑）、`idle`（进程开着、没在干活），进程没了时省掉；`tasks` 是还在跑的后台任务数；`turn_end` 是最后一轮结束的时刻（Unix 毫秒），客户端拿它算「不在眼前时答完了一轮、还没看」；`turn_outcome` 与 `turn_preview` 分别是最后一轮的结局与纯文本回复开头，供后台完成通知展示。只报 Zeta 的核心接着的对话，终端里自己开的 CLI 进程不在里面。

## 会话

侧栏对会话的操作都是核心的 `sessions.` 方法（`helper/internal/sessions/methods.go`），几个客户端读写同一份，结果经 `sessions.watch` 推给所有订阅者：改名、归档、置顶、删除做成后马上推这一项（删除推 `remove`），不等 2 秒防抖、也不比对上次推的，这样两个客户端先后改同一会话时先改的那边能收到改回去的。参数与 `id`、`method` 平级，不带 `conv`。`session` 是会话号（记录文件名去掉 `.jsonl`）。除订阅外都异步应答。改名、接管、删除的会话在核心里开着时，核心自己经那个对话做。

出错时认得出的另带 `code`（常量在 `helper/sessionproto`）：`no_session`（这个会话号没有会话记录，或 `sessions.image` 给的记录已经不在：会话在别处被删了，客户端把它从列表里拿掉）、`active`（`sessions.delete` 要删的会话正在进行，见那一行）。

| 方法 | 参数 | 结果 |
|---|---|---|
| `sessions.watch` | | 订阅会话列表：先推一行整份的 `zeta_sessions`，之后只推变了的几项，见「协议」 |
| `sessions.unwatch` | | 退订会话列表，同一条连接上可以接着做别的 |
| `sessions.rename` | `session`、`title` | 往会话记录末尾追加一行 custom-title（与 Claude Code 自己的 `/rename` 写的一样）（`sessionproto.CleanTitle`：空白压成一个空格、最多 200 字；同一个会话号在几个项目目录里都有记录时写最新的那份）。`result` 是 `{title}`：实际写下的标题。压完是空的答出错。核心里开着这个会话的对话时，对话的标题跟着变，开着的 Claude Code 也改名 |
| `sessions.archive` | `session`、`archived` | 归档（`archived` 为真）或取消归档（为假）：只是列表里不显示，记录不动，标记在 `~/.config/<ZETA_NAME>/archived`（顺手清掉记录已经不在的；改这个文件时持着同目录的 `archived.lock`）。`result` 是 `{archived}` |
| `sessions.pin` | `session`、`pinned` | 置顶（`pinned` 为真）或取消置顶（为假）：只是 Zeta 的标记，记录不动。标记在 `~/.config/<ZETA_NAME>/pinned`，做法同归档（一行一个会话号，顺手清掉记录已经不在的，改时持着 `pinned.lock`），所以置顶按主机、按包分开，几个客户端看到的是同一份。`zeta_sessions` 和 `sessions.lookup` 的每一项带 `pinned`；置顶的会话不在最新的 100 个里时也列出来。`result` 是 `{pinned}` |
| `sessions.delete` | `session` | 会话正在进行时不删，答出错，`code` 为 `active`（「对话正在进行，结束后再删」）。正在进行指：核心里开着它的对话在回答、等确认或还有后台任务（`conv.activity` 的 `answering`、`waiting`、`background`）；Zeta 之外的进程占着它（列表里 `external` 为真）；本包托管、核心没接着的进程在 `~/.claude/sessions` 登记着它，状态是 busy、waiting 或 shell。不在进行时：先同 `sessions.end` 结束本包占着它的进程、等进程退出，再删掉这个会话号的会话记录（各项目目录里同名的都删），连同 Claude Code 存在同名目录里的东西（目录里的符号链接只删链接）。`result` 是 `{deleted: [{file, dir}]}`：删掉的每份记录和它的同名目录删没删掉。已经没有记录时 `deleted` 为空，不算出错 |
| `sessions.export` | `session` 或 `sessions`（会话号数组）、`utc_offset` | 把会话导出成 Markdown（照 Eta 的格式）。`result` 是 `{title, markdown, file_name}`，文件名见 `sessionproto.ExportFileName`。时刻按 `utc_offset`（比 UTC 快多少分钟，东八区 480），不带时按主机本地时间。带 `sessions` 时核心把同一台的几个会话按给的顺序合成一份（`sessionproto.CombineExports`，导不出的跳过），另带 `exported`、`failed`、`parts`。跨设备时客户端对每台发一次，把各台 `parts` 按用户顺序用 `CombineExports` 合成、`ExportFileName` 起名；单台单个也走这条。一个都没导出成时答出错，都因记录不在时 `code` 为 `no_session` |
| `sessions.order` | `session`、`rank` | 全局手动排序：把会话位置记成 `rank`（大的在上；没拖过的取 `created`），只是 Zeta 的标记，存在 `~/.config/<ZETA_NAME>/order`（改时持着 `order.lock`，顺手清掉记录已不在的）。中枢（`hub/order.go`）取拖到的上下邻居 `rank` 的中间值；跨组拖进置顶/拖回时先 `sessions.pin` 再 `sessions.order`，任一步失败回滚；只发给被拖会话所在那台。`result` 是 `{rank}` |
| `sessions.lookup` | `sessions`（会话号的数组） | `result` 是会话摘要的数组，每项和 `zeta_sessions` 推送里 `upsert` 的一项相同（`{id, file, cwd, title, preview, preview_code, updated, created, replied, rank, harness, external, archived, pinned, live}`），按请求的顺序，找不到的不在里面 |
| `sessions.search` | `query`、`search` | 在去重后的全部会话里搜（10 秒、80 个为限）：先搜列表里那批（最新 100 个加置顶）用户和助手说的话（每会话取第一处），还有更旧的会话时这段最多用一半时间，剩下的扫旧会话的标题和首句预览。命中只经推送 `{"type":"sessions.match","search":…,"id":…,"role":"title"\|"user"\|"assistant","snippet":…}`，不在列表里的另带 `item`；`search` 是客户端起的名字（原样带回，没带时是请求 `id`）。找完答 `{scanned, total, matched, complete}`。同一连接再发 `sessions.search` 时取消上一个，客户端只认最新那次的命中。关键词是空白时答出错 |
| `sessions.image` | `file`（会话记录的路径）、`ref`（图片的位置：Claude Code 记录里是 `conv.items` 给的 `行号.块序号[.内层序号]`；Antigravity 会话里是 `agy:<文件名>`（随消息发的图）、`agy-media:<文件名>`（工具结果里的图，agy 存在会话的 `logs/media` 下；会话记录里读出来的和 Antigravity 实时推来的工具结果都只带这个位置，不带图的数据）、`agy-artifact:<文件名>/<版本>`（图片产物；版本跟着文件的修改时刻和大小变，取图时不看、可以不带））；可选 `max_edge`（要缩略图：最长边最多多少像素，产物页的图片格子用） | `result` 是 `{media_type, data}`（base64）。带了 `max_edge` 且原图最长边超过它时，PNG、JPEG、GIF（取第一帧）按比例缩小后重新编码：不透明的编成 JPEG（质量 85），有透明的编成 PNG，`media_type` 随之变；别的格式、超过 64 Mi 像素的、缩完反而更大的给原图；没带或不大于 0 时给原图。位置不对、那一块不是图时答出错 |
| `sessions.handoff` | `session` | 最多十几秒。把会话从别处接过来（同 `conv.handoff`）：`{handed, status}`。核心里开着这个会话的对话时，交出来了就解开它的 `blocked` 并推 `conv.state` |
| `sessions.end` | `session` | 最多十几秒。结束本包占着这个会话的 CLI 进程（等于终端里 `/exit`，对话内容留着，下次发消息时 `--resume` 接上）：核心里开着这个会话时同 `conv.end`，没开着、本包托管的进程还在时经 `host.sock` 结束它；等进程退出再答，马上推的列表项里 `live` 已经为假。`result` 是 `{ended}`：结束了几个，没有时是 0。Zeta 之外占着的不管，那是 `sessions.end_elsewhere` |
| `sessions.end_elsewhere` | `session` | 最多十几秒。结束 Zeta 之外占着这个会话的 CLI 进程（先 SIGTERM，十秒不退 SIGKILL），不管那边闲不闲；`sessions.handoff` 只接管闲着（或在等确认）的。`result` 是 `{ended}`：结束了几个，没有时是 0 |

两端（Windows、Android）的会话列表订阅与操作均经共用中枢 `hub/` 调核心的 `sessions.*` 方法（Android 经 `zeta-hub` + `HubSessionOps`，Windows 直接链接 `hub/`）：

- 置顶：核心在各台主机保存 `pinned` 标记并在列表项中下发；`hub/pins.go` 统一调用 `sessions.pin`，并暂存尚未同步到核心的本地/备份恢复置顶，待设备重连后自动补同步（同步完成前取核心与本地的并集）。

## Claude Code 配置

在聊天输入栏单独发送 `/config`，打开当前对话所在设备的设置；单独发送 `/permissions`，打开工具权限页，用当前对话的工作目录查 MCP 服务器，权限规则仍只读写设备上的用户设置。两条命令是客户端导航，不发给 Claude Code。带参数的 `/config key=value` 仍交给 Claude Code 执行。

设置里各设备页的新对话默认和配置各页读写的是那台主机上 Claude Code（`~/.claude`、`~/.claude.json`）、Antigravity CLI（`~/.gemini/antigravity-cli/settings.json`、`~/.gemini/config/`）或 Codex CLI（`~/.codex/`）自己的配置，终端里同样生效。逻辑在 `helper/claudecfg`，经核心的 `config.` 方法（`helper/internal/configrpc/config.go`）给客户端：都可带 `harness`（缺省 `claude`），各自异步应答，失败时 `error` 是给人看的说明（不含 Token）。`cwd` 省掉时是家目录。标「慢」的要跑 CLI 或连 MCP 服务器，十几秒到一分钟。

| 方法 | 参数 | 结果 |
|---|---|---|
| `config.models.read` | 可选 `harness` | `{relay, model, models: [{id, displayName, supportsEffort, supportedEffortLevels}]}`。用中转时返回中转名、默认模型和上游清单，拉不到时不把官方别名当上游模型。`relay` 为空时 `claude` 由客户端用 initialize 清单，`agy` 返回缓存或临时 ACP 会话探测的模型目录，`codex` 读 `~/.codex/models_cache.json` |
| `config.defaults.read` | | 新对话默认 `{model, permissionMode, toolPermission, approvalPolicy, sandboxMode, efforts: [{model, level}], effort, compactWindow}`。Antigravity 的 `permissionMode` 取 `agentMode`（没写读作 `auto`），`toolPermission` 没写读作 `request-review`；Codex 的 `approvalPolicy`、`sandboxMode`、`compactWindow` 对应 `config.toml` 的 `approval_policy`、`sandbox_mode`、`model_context_window`，`permissionMode` 是前两者归约的快捷档；Claude Code 对应 `permissions.defaultMode`、`modelSettings.*.effortLevel`、`effortLevel`、`autoCompactWindow`。中转设置里的 `model` 优先，没设时继承设备的。Antigravity（非中转）把 `model` 展示名解析成基础模型与档位 |
| `config.defaults.setModel` | `value`（空串是删掉） | 修改当前来源的默认模型，返回同上。清除中转的模型只恢复继承，不清除设备的模型。Antigravity（非中转）按所选基础模型与沿用/默认档位写入对应的原生展示名。 |
| `config.defaults.setPermissionMode` | `value`（不能为空；Claude Code 的 `bypassPermissions` 是完全放行，写入设备的 Claude Code 用户设置，对新对话生效；Antigravity 只写 `agentMode`，只收四种模式，`toolPermission` 不动；Codex 把原生快捷档映射并写入 `approval_policy` 与 `sandbox_mode`） | 同上 |
| `config.defaults.setToolPermission` | `value`（`request-review`、`proceed-in-sandbox`、`always-proceed`、`strict`） | 同上。只写 Antigravity 的 `toolPermission`，`agentMode` 不动；非 Antigravity 工具答出错，`code` 为 `cfgToolPermissionAgyOnly` |
| `config.defaults.setApprovalPolicy` | `value`（`untrusted`、`on-request`、`never`；空串是删掉） | 同上。只写 Codex 的 `approval_policy`，`sandbox_mode` 不动；非 Codex 工具答出错 |
| `config.defaults.setSandboxMode` | `value`（`read-only`、`workspace-write`、`danger-full-access`；空串是删掉） | 同上。只写 Codex 的 `sandbox_mode`，`approval_policy` 不动；非 Codex 工具答出错 |
| `config.defaults.setEffort` | `model`（完整模型 ID，空串是顶层那一档）、`value`（空串是删掉） | 同上。Antigravity（非中转）只更新 `settings.json` 的 `model` 键为当前默认模型对应档位的原生展示名。 |
| `config.defaults.setCompactWindow` | `value`（token 数，0 是删掉，最小 100000；Claude Code 写 `autoCompactWindow`，Codex 写 `model_context_window`） | 同上 |
| `config.defaults.setAutoCompact` | `value`（布尔值） | 同上。写入 settings.json 的 `autoCompactEnabled`，与终端设置保持同步；不支持自动压缩的工具答出错 |
| `config.defaults.setAutoCompactLimit` | `value`（token 数，0 是删掉）、可选 `scope`（空串、`"total"` 或 `"body_after_prefix"`） | 同上。写入或清除 Codex `~/.codex/config.toml` 的 `model_auto_compact_token_limit` 与 `model_auto_compact_token_limit_scope`；不支持自动压缩阈值的工具答出错 |
| `config.memory.read` | `cwd`、`project` | 记忆页：自动记忆开关、CLAUDE.md、可选的项目（默认工作目录所在的排第一，worktree 算主仓库）、选中项目的 MEMORY.md 和每条记忆 |
| `config.memory.readFile` | `path` | `{content, sha, exists}`；只认 CLAUDE.md 和记忆目录里的 .md |
| `config.memory.writeFile` | `path`、`content`、`sha`（读到时的；原来不存在时空串）、`force` | `{sha}`；编辑期间被别人改过时 `{conflict: true}`，什么都不写 |
| `config.memory.delete` | `path` | 删一条记忆，连同 MEMORY.md 里指向它的那一行 |
| `config.memory.setAuto` | `on` | |
| `config.memory.setAutoDream` | `on` | 开关 Claude Code 的自动整理记忆（`autoDreamEnabled`） |
| `config.skills.list` | | `{user: [{name, title, description, enabled, valid}], synced: [{name, description, enabled}]}` |
| `config.skills.import` | `fileName`、`zip`（base64）、`replace` | `{name, exists, existingDescription, replaced, enabled}`；同名的已有又没 `replace` 时 `exists` 为真，什么都不装 |
| `config.skills.setEnabled` | `name`、`title`、`enabled` | 写 skillOverrides |
| `config.skills.delete` | `name` | |
| `config.agents.list` | | `[{file, name, description, model, effort, tools, toolLabels, prompt, extraKeys, sha}]`（`tools` 为 null 是全部工具；`toolLabels` 同下标、按连接语言，规则见 `sessionproto.HarnessInfo.ToolLabel`；`effort` 是前言里的原值，不合法的也照样带出；Antigravity 的 effort 算在 `extraKeys` 里，`effort` 总为空） |
| `config.agents.save` | `original`（编辑时是读到的那一项，新建为 null）、`draft`（`{name, description, model, effort, tools, prompt}`） | `{file}`；改名时旧文件删掉，不认识的 frontmatter 字段原样留着。`effort` 为空时不写这一行（原来有的去掉），否则只能是 low、medium、high、xhigh、max 之一，或原文件里没改动的原值，别的值报错；Antigravity 下忽略 `effort` |
| `config.agents.delete` | `file` | |
| `config.permissions.read` | `cwd`、`server`、`tools` | 工具权限页：`version`（权限配置内容哈希，写回时并发校验用）、`rules`、`builtin`（各内置工具状态；`rule` 是交给 `setTool` 的名字）、`builtinBulk`、`servers`（含一键开关会加删的规则与 `summary`）；给了 `server` 时另有 `serverTools` 和 `focus`（不在配置里的服务器如手机工具 `phone` 也有，`scope` 为空），没给时 `focus` 为 null |
| `config.permissions.setTool` | `tool`、`behavior`（allow、ask、deny，空串是去掉）、可选 `expectedVersion`，和 read 的参数 | 同 read；所有权限写操作在核心按 `Store` 共享互斥锁串行化，带 `expectedVersion` 且与持久化配置内容版本不符时报错不写 |
| `config.permissions.add`、`config.permissions.remove` | `behavior`、`rule`、可选 `expectedVersion`，和 read 的参数 | 同 read |
| `config.permissions.replace` | `old`、`new`（各是 `{behavior, rule}`）、可选 `expectedVersion`，和 read 的参数 | 同 read；`old` 已经不在了时出错 |
| `config.permissions.bulk` | `group`（`{tools}` 或 `{server}`，两样都空时出错）、`enable`、可选 `expectedVersion`，和 read 的参数 | 同 read |
| `config.permissions.setAutoMode` | `autoMode`（`{allow, environment, hard_deny, soft_deny}` 或 null）、可选 `expectedVersion`，和 read 的参数 | 同 read。仅 Claude Code 支持 |
| `config.permissions.setAdditionalDirectories` | `directories`（路径字符串数组）、可选 `expectedVersion`，和 read 的参数 | 同 read。仅 Claude Code 支持 |
| `config.permissions.setDisableBypassPermissions` | `value`（`""` 或 `"disable"`）、可选 `expectedVersion`，和 read 的参数 | 同 read。仅 Claude Code 支持 |
| `config.mcp.list` | `cwd` | `[{name, scope, type, url, command, args, envKeys, headerKeys, bearer, authHeader, oauth, shadowedBy, state}]`，密钥只说有没有；被更高优先级同名服务器遮蔽时直接带 `state: {state: "shadowed", issue}` |
| `config.mcp.status` | `cwd` | 慢。`claude mcp list` 的结果 `{servers: {"范围/名字": {state, issue}}, connectors}`（含被遮蔽服务器的 `shadowed` 终态）；`connectors` 每项 `{name, label, state}`，`name` 是它报的名字（`claude.ai Gmail`），`label` 是给人看的（去掉 `claude.ai ` 前缀的 `Gmail`） |
| `config.mcp.tools` | `cwd`、`scope`、`name` | 慢。连上服务器取工具清单 `[{name, description}]`：HTTP、SSE 从主机连，stdio 经登录 shell 起 |
| `config.mcp.addHttp` | `name`、`type`（http、sse）、`url`、`token` | 慢。由核心统一校验名称与地址格式后加到用户配置（`claude mcp add-json`，Token 只走标准输入） |
| `config.mcp.addStdio` | `name`、`command`、`args` 或原始参数串 `argsText`、`env` 或多行 `KEY=VALUE` 文本 `envText` | 慢。由核心统一解析参数与环境变量并校验后加到用户配置 |
| `config.mcp.remove` | `cwd`、`scope`、`name` | 慢 |
| `config.mcp.setToken` | `cwd`、`scope`（user、local）、`name`、`token`（空串是去掉） | 慢。删掉重加，重加失败时放回原样 |
| `config.phone_mcp.status` | 无 | 查询主机上 `zeta-phone-use` 软链接、本地缓存工具数与三家工具的用户级配置状态及旧版 `phone` 规则数 |
| `config.phone_mcp.install` | 可选 `harnesses`（为空时安装到全部已安装 CLI 工具） | 慢。防御性原子补齐 `zeta-phone-use` 软链接并幂等写入三家工具用户级配置，返回分工具结果与最新状态 |
| `config.phone_mcp.uninstall` | 可选 `harnesses`（为空时移除全部已配置工具） | 慢。幂等从用户级配置中移除 `zeta-phone-use`，返回分工具结果与最新状态 |
| `config.agy.settings.read` | 无 | 读 `~/.gemini/antigravity-cli/settings.json` 里的 Antigravity 专有设置（权限策略、终端沙箱、工作区外访问、产物审查、AI Credits、排队消息、规划/执行双模型、自定义模型、GCP）：双模型另按模型目录解析出 `plannerModel` 等，沙箱代理只给 `hasPassword`，可信工作区总是非 null 数组 |
| `config.agy.settings.update` | `base` 加 `draft`，或 `patch` | 更新 settings.json，保留未知键。带 `base` 时核心算出相对 `base` 改过的字段再按 `patch` 写，别处改过、用户没动的项不被盖掉（没改时不写文件）；只带 `draft` 是旧客户端整页写入（`toolPermission` 为 null 时保留原值）；密码留空不变、`clearPassword` 清空 |
| `config.plugins.list` | 无 | 跑 `agy plugin list --json`，返回已安装插件列表 |
| `config.plugins.setEnabled` | `name`、`enabled` | 跑 `agy plugin enable|disable <name>` 并返回最新插件列表 |
| `config.plugins.install`、`config.plugins.uninstall` | `target` / `name` | 慢。跑 `agy plugin install|uninstall` 并返回最新插件列表 |
| `config.hooks.read` | `cwd` | 按工具聚合读用户级、项目级钩子（Antigravity：`~/.gemini/config/hooks.json`、`<cwd>/.agents/hooks.json` 与插件只读钩子；Codex：`~/.codex/hooks.json`、`<cwd>/.codex/hooks.json`；Claude Code：`~/.claude/settings.json`、`<cwd>/.claude/settings.json`） |
| `config.hooks.setEnabled`、`config.hooks.save`、`config.hooks.delete` | `cwd`、`scope`、`name`、`enabled` / `draft` | 切换、保存或删除用户级/项目级钩子（插件钩子只读） |
| `config.sidecars.list`、`config.sidecars.setEnabled` | 无 / `id`、`enabled`、可选 `projectId` | 发现用户与插件 `sidecar.json` 并读写 `~/.gemini/config/config.json` 中 `sidecars.<id>` 启停状态 |
## 账号与额度

核心答 `accounts.` 和 `quota.` 方法（Claude 在 `helper/accounts`，Antigravity 与 Codex 在 `helper/accounts/agy`、`helper/accounts/codex` 并共用 `slotstore`；入口 `helper/internal/acctrpc/accounts.go` 的 `Handle`），都可带 `harness`（缺省 `claude`），各自异步应答。出错时 `ok` 为假，认得出的带 `code`：`busy`（有会话进程开着，没换）、`no_account`（要换、要删的号不在了）。

账号的存档、换号、加号、删号是 `helper/claudeswitch` 的逻辑，终端 `zeta-helper switch` 调同一套；令牌只在主机上搬，结果里只有账号名、邮箱、组织和套餐。改登录状态的请求串行；开着的 Claude Code 都是调用方自己的对话时先等它们退出（最多约 8 秒；Claude Code 收到 end_session 先删 `~/.claude/sessions` 登记、约半秒后才退出，所以核心叫停前记下本包登记的进程一起等），有别人的就不等，交给账号逻辑自己拒绝（换到的就是在用的号时照做，只改切换记录）。客户端要先收掉自己闲着的对话。换号做到一半被结束会留下 `pending.json`、之后每次换号都被拒，所以核心退出、换核心前先等手上改登录的操作做完（`helper/accounts` 的 `Gate`，经 `core.Drainer`），这期间新到的这类请求答「核心正在退出」，已在做的应答不保证送到，客户端重连后重读。账号请求 panic 时答内部出错并记调用栈，核心不退出。

| 方法 | 参数 | 做什么 |
|---|---|---|
| `accounts.list` | | `result` 是 `{current, accounts, procs, blocker, relays}`：在用的登录（未登录为 `null`，认不出是哪个号时 `name` 为空）、要列的账号（在用的在前，每项 `{name, email, organization, displayName, subscription, plan, planCode, refreshExpiresAt, loginEnded, current, parked}`，`refreshExpiresAt` 是续期凭证的到期时刻（Unix 毫秒，不知道时省略），`loginEnded` 为真是该工具已经结束了这个号的登录（凭据里续期令牌字段还在、值是空字符串；为假时省略），在用的和存着档的都报；`loginEnded` 或续期凭证已到期的号只能重新登录，界面说「登录已失效」，`subscription` 是订阅类型（pro、max、team…，Max 与 Ultra 都是 max），`plan` 是套餐的展示名（Pro、Max、Ultra…，核心内的账号逻辑从工具存在 `~/.claude.json` 等处的登录资料读取，旧存档里没有时省略，界面回落到订阅类型；`planCode` 为 `planUnknown` 时还不知道这个号的套餐，`plan` 只是占位名（Antigravity 的 `Antigravity`、Codex 网页登录的 `Codex`），界面说「套餐未知」。Antigravity 只在开会话（ACP `session/new`）时报套餐，所以登录收尾记下新号后核心起一次临时会话问一次（`agybridge.ProbeTier`，问完删掉临时会话），问不到不影响登录）；还在运行、按工具探测到的对应 CLI 进程（`{pid, owner, status, kind}`，`owner` 是托管它的 Zeta 包，按进程身上的 `ZETA_HOST` 认，Claude Code 来自 `~/.claude/sessions`）、别的包或终端里的进程挡着换号时的一句说明、中转（见下，每项 `{name, baseUrl, model, hasKey, keyEditable, current}`，没有密钥的值；在用中转时 `current` 为 `null`、那一项的 `current` 为真） |
| `accounts.switch` | `name` | 换成存着的这个号或这个中转。Codex 自管的常驻后台服务（远程控制用的 `codex app-server --managed-daemon` 与它的看门进程 `codex app-server daemon pid-update-loop`）不算挡着换号的进程；登录变动后（换号、换中转、登录、退出）核心对本账号目录下正在运行的后台服务执行 `codex app-server daemon restart`，让它按新登录重启，没在跑时不拉起（`helper/accounts/codex/daemon.go`） |
| `accounts.save` | | 在用的登录还没记过（在终端里登录了新号）时给它起个空闲的名字记下，`result` 是 `{name}`；在用的是记过的号、切换记录却指着别的账号名（登录时登回了记过的号，比如重新登录失效的号）时把切换记录改回这个号的名字、删掉它登录前存下的旧存档，`name` 是它原来的名字 |
| `accounts.prepare_login` | | 登录另一个号之前：起好新号的名字，把在用的号存档并退出登录，`result` 是 `{name}`；之后的登录（`claude auth login`）由调用方自己跑，登录后的新号由核心的账号逻辑（`helper/claudeswitch` / `helper/accounts`；终端子命令为 `zeta-helper switch`）记成这个名字。手机版和桌面版都用 `accounts.login_start`，这个方法留给自己跑登录命令的调用方（`helper/tests/contract/quota` 就这样用：真的 `claude auth login` 会打开浏览器） |
| `accounts.remove` | `name` | 删掉一个不在用的号在这台主机上的存档与记录（服务端仍是登录状态） |
| `accounts.login_start` | | 在这台主机上登录新号：先同 `accounts.prepare_login` 存档并退出在用的号，再起对应 CLI 登录流程（登录 shell 环境），`result` 是 `{url, name, id}`（授权网址、新号名字、这次登录的编号）。客户端打开网址、让用户贴回授权码或回调网址。重新登录失效的号也走它，同一个号登回来时仍记在原名下。核心同时只有一个登录，再开始时结束上一个，15 分钟没交码就结束。登录命令自己收到回调完成登录时（如 WSL 镜像网络下的 `codex login`），核心照样记下新号并推一行 `quota.snapshot` 的 `login`，中枢据此关掉添加账号对话框。收尾时往切换日志记一条 `login`（`harness.WatchLogins`） |
| `accounts.login_code` | `code` | 把授权码交给在等的登录命令，最多等 1 分钟。成功时记下新号（同 `accounts.save`），`result` 是 `{name}`。出错时 `code` 为 `login_incomplete`：授权码不完整（少了 `#` 和后半段），登录还在等，改了再交；`no_login`：没有在等的登录（没开始、取消了、超时），要重新开始；不带 `code` 的（码没被接受、登录命令出错）登录已经结束，也要重新开始 |
| `accounts.login_cancel` | | 结束正在进行的登录，没有时什么也不做。在用的号已经存档，换号能换回去 |
| `accounts.logout` | | 退出这台主机上在用的登录：Claude Code 在登录 shell 里跑 `claude auth logout`；Antigravity 与 Codex 删掉在用的凭据、撤下在用的中转并恢复中转前的设置（等它的对话进程都闲下来）。手机版本机环境页的「退出登录」经中枢的同名方法用它（做完中枢重读账号与额度） |
| `accounts.relay_save` | `name`、`baseUrl`、`key`、`model`、`create` | 添加（`create` 为真；名字不能和已有的账号、中转重名，要填 `key`）或修改一个中转：`baseUrl` 要是 http(s)，`key` 修改时为空表示不改，`model` 为空是不设默认模型 |
| `accounts.relay_remove` | `name` | 删掉一个不在用的中转（在用的拒绝）：设置文件和 Zeta 给它写的密钥文件（别的中转也读它时留着） |
| `accounts.relay_models` | `name`、`baseUrl`、`key` | 用这组地址和密钥拉中转的模型列表（`GET <baseUrl>/v1/models`，`x-api-key` 和 `Authorization: Bearer` 两个头都带，同 Claude Code），`result` 是 `{models}`，每项 `{id, displayName}`；`key` 为空时用已保存的中转 `name` 的密钥文件。Anthropic（`data[].id`、`display_name`）和 OpenAI（`data[].id`）两种返回都认，响应最多 4 MB、20 秒超时、跨源的重定向不跟；出错说原因（鉴权失败、没有这个接口、别的状态码、超时、连不上、不是模型列表），不带密钥。结果不存 |

中转是非账号目标（`~/.config/claude-switch/targets/<名字>.json`，一份 Claude Code 设置）：换过去时 `helper/claudeswitch` 存档并退出在用的号，核心起 Claude Code 时带 `--settings <这份文件>`（`helper/internal/harness/claude.go` 的 `LaunchClaudeArgs`），不带时 Claude Code 当成没登录。规则只有一份（`helper/claudeswitch/account` 的 `Launch.Settings`），终端 shell 函数经 `zeta-helper switch claude settings` 共用：环境里有 `ANTHROPIC_BASE_URL`，或配置目录 `settings.json` 的 `env.ANTHROPIC_BASE_URL` 非空白时不带。核心看不到登录环境，登录环境里有该变量时由 host-run 去掉那对参数（`helper/host/env.go` 的 `parseLaunchArgs`）。这时仍算在用中转，没有订阅额度。Zeta 写的设置只有 `env.ANTHROPIC_BASE_URL`、`apiKeyHelper`（`cat ~/.local/state/claude-switch/<名字>-key`，0600）和可选 `model`；只支持 Anthropic Messages 协议，OpenAI 上游要经能翻译的中转。Claude Code 用 apiKeyHelper 时 `x-api-key` 与 `Authorization: Bearer` 都发（2.1.330 实测），所以不用选鉴权方式。模型优先级：`--model` > 中转 `model` > settings.json。用户自己放的目标照样可用；其 `apiKeyHelper` 是 `cat <家目录里的文件>` 时可改密钥，否则只读（`keyEditable` 为假）。密钥不回传、不进日志和出错。

额度都是 Claude Code 给的。各账号最近一次的数存在 `~/.cache/zeta-quota/`（按 `~/.claude.json` 里的登录编号分开，同一台上各个包共用），换了号读到的就是新号的。这一组只读写小文件，快。数从三条路进来，存进同一份：

- 对话输出里的 `rate_limit_event`（模型请求的响应头带着 5 小时和每周窗口，数变了 Claude Code 就发一条）：核心收到就把 `rate_limit_info` 并进存着的额度（`conv.Harness.Quota` → `helper/internal/acctrpc/accounts.go` 的 `QuotaSink` → `QuotaStore.Event`），客户端不用转交。
- 核心起或接上对话进程时顺便问一次 get_usage（排在 initialize 之后），成功的应答存进去（`QuotaStore.Usage`）；这台主机上同一份登录 5 分钟内只问一次（`AutoQuotaEvery`），Claude Code 取额度的接口会限流；登录换了（重新登录、换号，`QuotaStore.LoginStamp` 变了）以后起的头一个进程照问；问了但进程的连接先结束、没等到应答的（取模型清单的临时对话拿到清单就结束）不算问过（`Quota.QueryDropped`）。
- 客户端要马上刷新时（打开额度页、点刷新）：`conv.quota` 借开着的进程问，应答交给 `quota.usage`；没有开着的进程可借，或借的进程没等到应答就结束了（`conv.quota` 答 `errNoProcess`）时，交给 `quota.usage` 的是空的应答，核心自己单起一个只答这个问题的 Claude Code（`accounts.QueryUsage`：不发消息、不存会话、不起 MCP 服务器，带着 `ZETA_HOST=<包>/quota` 的记号，全程拿着换号的锁；没登录时不起，答存着的），问到的同样存进去。

三条路进来的数（`accounts.QuotaStore` 与 `slotstore.QuotaStore` 的 `Event`、`Usage`）也都交给 `helper/reading` 包，在进程内记进那台主机上的数据目录（`~/.local/share/agent-usage`，按工具与账号分文件，读数有变化才追加一行）：`zeta-helper usage`（`helper/usagestats`）统计各工具与各账号的用量和订阅等值美元，靠这些带精度步长的读数估算周期总额度。记不下只写日志，不影响这边的额度。

要跟着变的客户端发 `quota.watch` 订阅（可选 `harness`，不带 `watch` 或为真；`watch` 为假时退订，断开连接也退订，`claude`、`agy` 与 `codex` 按客户端分开订阅）：先推一行 `{"type":"quota.snapshot","harness":"claude"|"agy"|"codex","snapshot":…,"relay":…,"loginEnded":…,"login":…}`（同 `quota.get` 的结果，另带 `login`），之后这个核心存了新的数、换了号、登录收尾记下了新号或登录中止恢复了原来的号时，推的内容（存着的额度连同 `updatedAt`、`login`）和上次推的不一样就再推一行。`login` 是这个核心里这种工具最近一次收尾记下了新号的登录 `{id, name}`（`id` 同 `accounts.login_start` 结果里的 `id`），还没有过时省略：登录命令自己完成了登录（浏览器把回调直接送到了主机上的登录命令）时，客户端靠它得知，不必等用户贴码；旧核心不给 `id`，客户端照旧等用户贴码。别的包的核心、终端里的 `zeta-helper switch` 改的推不到，只读一次的用 `quota.get`。

| 方法 | 参数 | 做什么 |
|---|---|---|
| `quota.get` | 可选 `harness` | `result` 是 `{harness, snapshot, relay, loginEnded}`：在用的账号最近一次的额度，没有时为 `null`（`snapshot` 是 `helper/accounts/quota.go` 的 `Snapshot`）；`relay`、`loginEnded` 见下 |
| `quota.watch` | `watch`、可选 `harness` | 订阅（省掉或为真）、退订（为假）对应引擎额度的推送 `quota.snapshot`，见上 |
| `quota.usage` | `response`（get_usage 的应答，control_response 的 `response.response`；为空时核心自己问：Claude 单起一个 Claude Code，`agy` 并发执行 `agy usage --json` 与 `agy -p "/credits" --output-format json`，`codex` 经 `codex app-server` 查询账号、限额与积分余额）、可选 `harness` | 读成额度并存起来，`result` 是 `{harness, snapshot, fresh}`；这次没取到窗口而已有窗口时窗口留着已有的（这次带的 `extra` 照样换上），`fresh` 为假；这次没带 `extra` 时只沿用已有的积分余额，金额型的跟着这次的应答走。Claude 的预付余额不在 get_usage 里：存完额度后核心用在用登录的令牌只读问一次 `/api/oauth/organizations/<组织>/prepaid/credits`（令牌过期时不问、不续期），并进 `extra.balanceMinor`；应答与 `rate_limit_event` 没带余额时沿用已有的。对话进程顺便问的额度在后台补问余额，问到后再通知一次额度变化 |
| `quota.event` | `info`（rate_limit_event 的 `rate_limit_info`）、可选 `harness` | 并进存着的额度，`result` 是 `{harness, snapshot, changed}`；核心接着的对话里的事件核心已经存了，不用再交 |

`snapshot` 照 `helper/accounts/quota.go` 的 `Snapshot`：`windows`（每项 `{kind, group, scope, step, used, resetsAt, severity, active, label}`，`step` 是上游读数精度步长（百分点：整数为 1、精确读数为 0.1、连续浮点或不知道时省略），界面显示的百分数按它取小数位（`coreapi.FormatPercent`），`used` 是 0～1 的比例，`severity` 是 `normal`、`warning`、`critical`，`label` 是界面上的名字）、`extra`（额外用量：`enabled`，金额 `usedMinor`、`limitMinor`、`balanceMinor` 按 `currency` 的最小单位计，`decimalPlaces` 是小数位数、没有时按 2 位；`currency` 为 `credits` 时是积分余额，放在 `balanceMinor`、`decimalPlaces` 为 0；界面上的文字由中枢 `hub/accounts` 的 `FormatExtra` 统一生成）、`subscription`（订阅类型）、`plan`（套餐的展示名，核心收下额度、读出额度时都取在用登录的 `oauthAccount.planDisplayName`，登录资料里没有时留着快照里已有的，都没有就省略；Antigravity、Codex 还不知道套餐时同账号带 `planCode`）、`unavailable`（这种登录没有订阅额度；是答话的进程照自己的登录状态说的，凭据文件 `~/.claude/.credentials.json` 在那以后改写过就不再算数，读出来是还没有数）、`blocked`、`blockedUntil`、`updatedAt`。过了重置时刻的窗口怎么显示由客户端按自己的时钟算。

在用中转（切换记录指着非账号目标，`accounts.CurrentRelay`）时没有订阅额度：核心不问也不存（起进程时不顺便问 get_usage，对话里的 rate_limit_event 不存，`conv.quota` 答出错、`code` 为 `errNoSubscription`，即 `sessionproto.CodeNoSubscription`，Go 客户端用 `coreapi.CodeNoSubscription`），`quota.get`、`quota.usage`、`quota.event` 的结果和 `quota.snapshot` 推送里 `snapshot` 为 `null`、`relay` 是那个中转的名字（在用账号时 `relay` 为空串），不推上一个号的旧数。各端统一依据 `relay` 字段决定是否展示订阅额度（账号页、聊天页用量、侧栏、胶囊、通知）；换回账号后推来的又是那个号存着的额度。

在用的登录已经结束（Claude Code 把续期令牌清成空字符串，`claudeswitch.Switcher.LoginEnded`：先读凭据文件，清空了才读 `~/.claude.json`）时同样没有订阅额度：核心不问也不存，Claude Code 这时答的「没有订阅额度」也不存（否则 `unavailable` 会被当成 API Key 登录），`conv.quota` 答 `errNoSubscription`；结果和推送里 `snapshot` 为 `null`、`relay` 为空串、`loginEnded` 为 `true`。客户端看到 `loginEnded` 只说「登录已失效」，不给窗口和「刷新」，与 `snapshot.unavailable` 分开说。中枢经 `hub/accounts` 的 `Quota.LoginEnded`、手机账号页 JSON 的 `quota.login_ended` 与每个账号的 `expired` 交给各端；在用的号 `current` 与 `expired` 都为真时界面把「当前」换成「重新登录」。

## 存储与文件

设置里的存储页、文件浏览和按路径取图片，做完就答（`helper/internal/sessions/oneshots.go`），各在自己的 goroutine 里做，慢的不挡同一条连接后面的请求。`files.ls`、`files.read`、`images.file` 和同名的子命令（`ls`、`read`、`file-image`）共用一份实现。参数和 `id`、`method` 平级；不合要求（会话号不像会话号、路径不是绝对路径、类别不认识）时整个请求出错，什么也不做。

| 方法 | 参数 | 结果 |
|---|---|---|
| `storage.scan` | `keep`（客户端认为正在进行、要保护的会话号） | `{kinds, projects, cleanupPeriodDays}`：各类（`{key, bytes, files, freeable, items, busy, parts: [{name, bytes, items}], error}`，`busy` 是正在运行、这类先不清的工具，`error` 为真是这一类没统计成）、`~/.claude/projects` 下各项目（`{dir, bytes, files, sessions, cwd}`）、settings.json 的 `cleanupPeriodDays`（没设为 `null`）。慢，几秒到几分钟 |
| `storage.sessions` | `project`、`keep` | `{sessions: [{id, file, bytes, updated, live}], rest}`：一个项目里每个会话（记录加同名目录）占多少，`rest` 是不属于任何会话的 |
| `storage.clean` | `kind`（`storage.scan` 的 `key`，`apt` 除外：它要 root）、`keep` | `{key, freed, removed, failed, busy}`：清掉这类里能安全删的（规矩见 `helper/internal/storage/storage.go`），`busy` 不为 `null` 时整类没清 |
| `files.ls` | `path`（绝对路径）、可选 `dirs_only`（为真时先只保留 `dir` 为真的文件夹，再排序、截断到 2000 项） | `{path, total, truncated, entries}`：目录在前、再按名字排，只给前 2000 项（`total` 为过滤后的数量）；每项 `{name, dir, kind, size, mtime, target, broken}`（`kind` 是 dir、file、link、other；`dir` 为真的能点进去；`target`、`broken` 只有符号链接有） |
| `files.read` | `path`、`bytes`（读多少，省掉是 256 KiB，最多 4 MiB） | `{size, truncated, text}`；看着像二进制时 `{size, binary: true}` |
| `images.file` | `path`（`~` 开头的从家目录算） | `{media_type, data}`：主机上的一个图片文件（按扩展名认类型，最大 30 MB），`data` 是 base64 |

`files.ls`、`files.read` 读不了时答出错，`code` 是 `missing`（不存在）、`not_dir`（不是目录）、`not_file`（不是普通文件）、`denied`（没有权限）或 `error`。

看到的是核心进程自己的文件系统。手机上核心只看得到它启动那一刻挂着的共享文件夹和组，共享文件夹页增删以后才换一个新的（`core-takeover`，见「架构」）；单起的子命令每次进 Debian 时现挂，始终反映最新挂载状态。因此手机端浏览本机文件、读取本机图片及校验共享文件夹（`zeta-helper mounts`）均通过单次进入 Debian 的子命令执行。

## 主机

| 方法 | 参数 | 结果 |
|---|---|---|
| `system.cpu` | 无 | `{percent, cores}`：这台主机整机的 CPU 忙碌百分比（0～100 的整数，读不了 `/proc/stat` 时为 `null`）和逻辑核数。最多等 0.1 秒 |
| `system.idle` | 无 | `{minutes}`：这台主机设的闲置超时（多久结束进程，分钟，0 是不自动结束），没设时是 10 |
| `system.set_idle` | `minutes`（0～1440 的整数） | 写下这台主机的闲置时长，结果同 `system.idle`；不合要求时出错、不写 |
| `system.cli` | 可选 `harness`（空为默认工具 `claude`） | `{version}`：这台主机上对应 CLI 的版本（`--version` 提取的版本号，没装或跑不起来时为 `null`；Claude Code 另附 `installMethod`、`autoUpdatesChannel`、`lastUpdateResult`）。和对话起的是同一个 CLI：登录 shell 的环境，PATH 末尾补 `~/.local/bin`（`helper/internal/sysops/cli.go`，核心同步兼容按工具名调用的旧别名） |
| `system.cli_update` | 可选 `harness` | 在这台主机上更新对应 CLI（Claude Code 跑 `claude update`，Antigravity 跑 `agy update`，Codex 跑 `codex update`；最多 5 分钟），`{ok, before, version, output, note}`：`ok` 是退出码为 0，`before`、`version` 是更新前后的版本（没装为 `null`），`output` 是输出的最后 8 行，`note` 是核心按客户端语言生成的结果说明文案。各工具独立互斥锁，已在跑的对话进程不受影响 |
| `system.cli_install` | 可选 `harness` | 在这台主机上安装对应 CLI（三者均走各自官方独立版安装脚本；最多 5 分钟），返回格式同 `system.cli_update`；与对应工具的更新共用互斥锁，Antigravity 成功时清掉模型目录缓存，装完读不到可执行版本时 `ok` 为假 |
| `system.harnesses` | 无 | `{harnesses: [...]}`：核心认得的每种工具的描述，按界面名字母序，见下面「工具描述」 |

闲置时长存在 `~/.config/<ZETA_NAME>/idle-minutes`（`helper/internal/sysops/idle.go`），`host-run` 的闲置计时器每轮重读（`helper/host` 的 `ReadIdleLimit`）：没有客户端附着又闲着满这么多分钟就优雅结束，改了马上生效。客户端只在有人看着时拿着对话（切走或切到后台的当前对话闲着几秒后放开，`ConversationStore.retireWhenIdle`）；手机前台服务只在有对话忙时保着 Zeta，托管进程不随应用退出，所以进程何时结束只看这个时长。例外：换账号、登录前（对应工具仍有对话进程时不换）和 `core-takeover` 时，核心先结束本包闲着的托管进程（`Env.EndIdleHosted`），忙的不动。

负载算法见 `helper/internal/sysops/cpu.go`（读 `/proc/stat` 汇总行，上一次读数在核心内存里几个客户端共用）。聊天页输入栏的负载标识（`ui/chat/HostLoad.kt`）在聊天页看得见时每 5 秒借对话的连接问一次对话所在主机（发过消息后才显示、才问），问不到时显示一道横线。

## 工具描述

Claude Code、Antigravity CLI 与 Codex 的名称、文件路径、能力开关与配置表由核心经 `system.harnesses` 下发，中枢与各端数据驱动渲染。类型是 `helper/sessionproto/harness.go` 的 `HarnessInfo`（各字段含义见那里的注释），内容由 `helper/harnessdef` 各工具的 `Info`（能力从 `Caps` 来）给出；核心按界面名（`names.title`，不分大小写）字母序排好答（`harnessdef.Infos`），各端照这个先后，排序规则只在这一处；`helper/harnessdef/harnessdef.go` 的 `All` 自己的先后不变（决定谁先认领钩子输入、探测时推荐哪个当默认）。协同工作板的入口不在描述里：各端看对话状态里有没有 `swarm`。

前后兼容：客户端会一直连着比自己新的核心（规则同「架构」的协议只做加法；缺的能力为假、表为空）。`harnesses` 里不认识的工具整项忽略（中枢存描述时就去掉；额度只给编进去的那几种订阅），按名字查用 `sessionproto.FindHarness`。

中枢（`hub/harnesses.go`）每次连上一台设备另起一路要描述（不挡重开对话和订阅额度），存在那台的对话连接上（`Hub.Harnesses`、`Hub.Harness`），取到前或核心没答成时用编进去的那份（`hub.BuiltinHarnesses`）。有设备的地方查那台的；`hub/chat`、`hub/accounts` 等不分设备的地方查编进去的那份。编进去的那份另存为 `helper/harnessdef/harnesses.json`（测试核对它和 `Info` 一致），手机版构建时打进包（`app/build.gradle.kts` 的 `catalogResources`），`Harnesses` 启动时同步读、照它的先后（`Harnesses.DISPLAY`），不起 `zeta-hub` 也读得到，不调中枢的 `harnesses`。

## 手机工具

独立 MCP 服务器 `zeta-phone-use`（`argv[0]` 为 `zeta-phone-use` 或子命令 `phone-use`，`helper/internal/phoneuse`）本地无阻塞答 `initialize`、`tools/list`、`ping`（清单读自 `~/.cache/<ZETA_NAME>/core/phone-tools-cache.json`，不支持的方法答 `-32601`），只在 `tools/call` 时短连 `core.sock` 经 `phone.*` 中转到当前注册的手机提供端（`helper/internal/phonehub`）。核心只保留一个活跃提供端（后注册的接管），`phone.call` 时按 `ZETA_HOST` 反查对话、拦截本回合 `conv.send` 规则禁用的工具。

| 方法 | 参数 | 结果 |
|---|---|---|
| `phone.register` | `tools`（MCP 工具定义数组）、`instructions`、可选 `device` | 注册当前连接为活跃手机提供端，并将工具清单原子写入核心目录的 `phone-tools-cache.json` |
| `phone.unregister` | 无 | 取消当前连接的手机提供端注册，并立即报错结束其上全部在途 `phone.call` |
| `phone.tools` | 无 | `{tools, instructions, registered}`：返回核心内存或磁盘缓存中的手机工具清单及提供端在线状态 |
| `phone.call` | `message`（MCP JSON-RPC 原文）、可选 `host`（`ZETA_HOST`）、可选 `client_key` | `{response}`：反查对话并核对本回合禁用规则后转发给提供端，异步等待 `phone.reply`；提供端离线或断连时立即报错，在途断连不重发 |
| `phone.reply` | `request_id`、`response`（MCP JSON-RPC 应答） | 手机提供端交回对应 `phone.call` 的结果 |
| `phone.client_closed` | `client_key`、可选 `host` | 外部独立 MCP 进程退出时通知手机提供端回收外部客户端状态 |

主机级手机推送（发给当前注册的手机提供端连接）：`phone.call`（带 `request_id`、`message`、解析出的 `conv_key`/`host_key`/`session_id`/`harness`/`client_key` 及提供端持有该对话时附带的 `conv`）、`phone.reply_started`（带 `message_id` 及对话标识，替代旧的 `conv.reply`）、`phone.cancel`（对话打断/插话或调用方断连取消，替代旧的 `conv.phone_cancel`）、`phone.client_closed`（外部独立客户端退出）。

## 诊断

这台主机上 Claude Code、Antigravity CLI 与 Codex CLI 那边的日志，给客户端的诊断页看、打包（`helper/internal/sysops/diag.go`，做完就答，同「存储与文件」那几个）。只读，读的位置：在跑的对话进程的标准错误（托管目录的 `err.log`）、结束的对话进程留下的那份（`host-run` 存到 `~/.cache/<ZETA_NAME>/stderr/`）、Claude Code 的调试日志（`~/.claude/debug/`）、Antigravity CLI 的运行日志（`~/.gemini/antigravity-cli/log/*.log`，跳过 `cli.log` 等符号链接；存储清理项 `agy-logs` 同样只清理超过 10 分钟的普通日志文件，不碰会话数据）与 Codex CLI 的运行日志（`~/.codex/log/*.log`；存储清理项 `codex-logs`）。

| 方法 | 参数 | 结果 |
|---|---|---|
| `diag.files` | 无 | `{files: [{kind, harness, path, size, modified, title}]}`：`kind` 是 `running`（在跑的，`title` 是托管目录记的对话标题）、`finished`（结束的，最近 20 份）、`debug`（调试日志，每种工具最近 30 个；`harness` 是它属于哪种工具，诊断包按它分组，日志在哪由各工具的实现给出：`helper/internal/harness/harness.go` 的 `DebugLogs`），按这个顺序列，同一类里新的在前；`modified` 是毫秒。符号链接不列（`~/.claude/debug/latest`） |
| `diag.tail` | `path`（`diag.files` 列的那几处之一）、`redact`（为真时打码） | `{text, size, truncated}`：文件的最后 64 KiB，按 UTF-8 解，开头被切开的半个字丢掉、坏字节换成替代符；`size` 是整个文件多大，`truncated` 为真是前面还有没取的。别处的路径、带 `.` 或 `..` 的、符号链接都答出错 |

打码（`redact` 为真）用 `helper/redact`：token、密码、Cookie、私钥块、网址里的密码这类值换成「[已打码]」，规则和用例同手机版诊断包的 `Redact.kt`。桌面版与手机版的诊断页均经 `diag.files` / `diag.tail` 读取任意设备（手机本机、经 Debian 远程或直连远程）的日志并按需打码导出（手机版在 `core/diag/DiagCore.kt`，另由 `DiagScripts.PROBE` 探测本机 Debian 版本号）；各自的环境信息和安装记录在本地打码。

## 移动端中枢（hub/mobile）

Android 经 `zeta-hub` 使用 `hub/mobile`，路由各在领域文件的 `init` 里登记（`hub/mobile/routes.go` 的 `register`；`onLoop` 在核心 goroutine 上跑，`inChat` 按 `conv_id` 等对话就绪后执行，`blocking` 在调用方线程上等网络，`reading` 只读、不触发状态变更通知）。

- **单一活跃对话表与并发寻址**：中枢在单一 `convTable` 中按唯一 `conv_id`（形如 `<设备>/<序号>`）管理全部活跃对话，前台焦点（`foreground_conv_id`）与后台保活（`keepAlive`）相互独立。`open`/`new` 在核心循环上立即返回 `{ok, conv_id}`，`fork` 阻塞等待远端成功后再切前台并返回新 `{ok, conv_id}`。`chat.send`、`interrupt`、`answer`、`earlier`、`rewrite`、`regenerate`、`drop`、`restorecode`、`fork` 等对话操作统一按 `conv_id`（空则解析为当前聊天窗格）经 `Hub.WaitReady` 在共享超时预算内阻塞执行，失败直接经 RPC 错误回传。
- **统一活跃对话单通道与无副作用游标增量**：`State` 与 `StateDelta` 使用 `foreground_conv_id` + `conversations`（仅前台对话带 `composer`）统一承载前后台活跃对话，`Device` 统一携带 `needs_debian` 与按语言本地化的 `harnesses`。内部在 `conv.mu` 锁内以非破坏性有界日志（`Conversation.ReadSince`）原子锚定每条活跃对话的 `itemSeq`/`turnSeq` 与各块版本号，未变化的 9 个大字段经 `OptionalField` 自动省略（经路由 `state.delta` 拉取：`since: 0` 取整份，之后回传 `seq` 与 `cursor` 只取变化块，超窗回退整份）。
- **中枢预处理展示字段**：推送条目与确认请求的 `title` 已按界面语言经 `title_code` 重填（详情按需调 `tool.detail`）；协同工作板成员另带本地化 `statusText`（`hub/chat` 的 `SwarmStatusText`）；`accounts` 的 `quota`（`hub/mobile/accounts.go` 的 `QuotaView`）由中枢按读取时刻生成相对时间与 `headline`（在用中转或非订阅账号时为 `null`），Android 展示额度时每分钟经 `QuotaService.reread` 重读一次 `accounts`。

## Android 共用中枢（zeta-hub）

Android 端通过独立 Go 子进程 `zeta-hub`（`hub/cmd/zeta-hub`，协议桥接在 `hub/androidbridge` 与 `app/.../core/hub/`）接入上述 `hub/mobile` 与 `client/` 逻辑层。

- 单一接缝与分层：Kotlin 侧以 `HubTransport` 为唯一跨进程接缝（生产实现驱动 `libzeta_hub.so`，单元测试使用 `InMemoryHubTransport`），协议载荷定义在 `core/hub/wire/` 的 `@Serializable` DTO 中。状态管理与写操作拆分为内聚模块：`ConversationStore` 经单一有序归约器维护活跃对话态、前台状态与 `retireWhenIdle`，并按字段发布细粒度 Compose 状态；`ZetaHubClient` 在 `zeta-hub-push` 线程按 `(seq, arrival)` 顺序排队派发推送事件，`HubConversationOps` 按 `conv_id` 分发对话指令与推送事件并校验 `lastProjectionSeq`；`HubSessionOps` 承接会话列表操作；设备与设置缓存独立成模块。
- Android 回调：Ed25519 主密钥存放在 Android Keystore，`zeta-hub` 经 JSON-RPC 反向回调请求应用提供公钥（`key`）、签名（`sign`）与系统 DNS 解析（`resolve`）；手机工具调用与界面语言变更（`set_lang`）也经同一进程通道往返。
- 本机 Debian 单次命令：手机本机文件浏览、共享文件夹校验（`ls`/`read`/`mounts`/`file-image`/`core-takeover`）与本机 Debian 环境安装维护（`EnvController`）保留 `EnvShell` / `LocalHelper` 单次进 Debian 执行，确保每次反映最新挂载状态；`zeta-helper` 由中枢经 `local.ensure_helper` 安装（同 `client/hostlink.Program.Ensure`）。
- 子进程意外退出：一个应用进程里至多有一个就绪过的 `zeta-hub`，`ZetaHubClient` 不重启它。每次意外退出（`shutdown` 关掉的不算）记一条退出记录（`files/diag/hub-exits.json`：原因、退出码或信号、已运行多久、标准错误末尾；诊断页「zeta-hub 子进程」一组与诊断包的 `hub-exits.txt`）。就绪过的子进程意外退出时，记录写入文件、运行日志写完后结束应用进程（`Process.killProcess`），系统因绑定无障碍服务与数字助理重新拉起应用，主机核心不受影响；启动未满 30 秒（`ZetaHubClient.STABLE_UPTIME_MS`）退出记为一次连续启动失败，达到 3 次（`ZetaHubClient.MAX_START_FAILURES`）时停止重启应用并弹出提示，稳定运行满 30 秒后计数归零。就绪前失败不结束应用，下次调用重试。设备测试见 `HubExitTest`（`devicetest/`）。
- 退到后台：界面不在眼前时（`ConversationStore` 前台状态为假，`SessionList.pause`）经 `away {away, watching}` 通知中枢（`hub/away.go`），中枢断开会话列表订阅并关闭无活跃对话的对话连接，设备侧对应 `zeta-helper serve` 随之退出；仍有活跃对话的连接保留至对话结束。`Conversation.watchLive` 维护观看引用计数，无观看且退后台时纯流式文本追加不唤醒界面，关键状态变化、切回前台或 `watching: true` 立即放行。中枢未运行时退后台不为此拉起，`init` 携带启动时的前后台状态。测试见 `hub/away_e2e_test.go` 与 `SessionListAwayTest`。
- 从最近任务划掉之后：HyperOS 会结束应用进程（退出原因为 `SwipeUpClean`），随后因绑定数字助理、无障碍服务和通知使用权约一秒后拉起进程。此类拉起不主动启动 `zeta-hub`（`core/SwipedAway.kt`），不连远程主机并撤掉残留的进行中通知，主机对话照常运行；待用户重新打开界面或有定时任务、通知触发、数字助理、本机手机工具调用时再启动 `zeta-hub`。
