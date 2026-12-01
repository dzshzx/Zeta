# 待办

待办的工作项：缺陷、新功能与体验、性能、工具。随时做，随补丁版发。文件里只留没做的：开工前在这里领一项，做完在同一次合入里删掉那一条；发现新的工作项，写进对应的小节。

文中的文件与函数位置是登记时的起点，以代码现状为准。每一项的交回标准见 `docs/testing.md`「交回标准」。

## 缺陷

- [ ] **本机这台设备分清用户设的目录和生效的目录。** `hub/hub.go` 的 `PrepareUpdateHost` 收到的是整份设备，本机的默认目录是「设置里的 → Linux 环境给的 → 家目录」推出来的，现在靠「交来的目录和当前生效的一样就当它是推出来的、不存」来猜；用户真把目录设成和默认一样的值时存不进去。调用方有 `hub/hostname.go`、`hub/mobile/devices.go`、Windows 的 `ui/device.go`。本机的设备上把两样分开放，或者本机改名、改目录各走专用入口，整份回写不再带这两项。
- [ ] **测试结束后不留下托管的 agy 对话进程。** 2026-12-01 在本机查到两批残留，都是 `zeta-helper agy-bridge` 带着 `agy acp`，父进程已是 init，工作目录已被删：一批 11 组来自 `go test`，工作目录是 `TestModelChoiceNotAwaitedStillPrecedesTheSend`、`TestConversationThroughCore`、`TestEndIdleHostedLeavesBusyOnes`、`TestSessionsDeleteWaitsForTheTurn` 等测试的临时目录（`helper/choices_e2e_test.go`、`conv_e2e_test.go`、`endidle_test.go`、`sessionrules_test.go`），桥用的是 `~/.cache/zeta/bin/zeta-helper-<hash>`，挂了一天多；另一批 2 组是一次在线验收留下的（临时目录 `/tmp/zs-live-*`，桥外面还包着托管脚本的 `bash -c`），挂了 15 小时。收尾只停核心（`helper/serve_test.go` 的 `coreEnv` 杀核心进程，`hub/hubtest.StopCore` 只发 SIGTERM），核心托管的对话进程被留下；`cleanupDirProcesses` 按目录清进程，只管传进去的目录，没覆盖到对话的工作目录。查清托管进程为什么没随核心退出：如果是核心被杀时不收托管进程，就在产品代码里修；如果是测试漏传目录，就在收尾里按进程组或按核心记下的托管进程收掉，并让收尾发现残留时测试失败。
- [ ] **Antigravity 对话进行中也显示 SessionStart hook 注入的内容。** agy 1.5.21 实测：hook 输出的 `injectSteps` 写成记录里的一步，读历史时显示（`helper/agystore/transcript.go` 的 `parseHookStep`）；ACP 的 `session/update` 里没有这一步，对话进行中不显示，要重新打开对话才看得到。这一步在回答的第一段到达之前已写进记录（量过一次），只有新会话的第一轮有（接着会话时 hook 不再跑）。做法：桥（`helper/agybridge`）在新会话第一轮收到第一段内容时读一次记录，读到就发一条 `system`/`hook_context`，没读到的在这一轮结束时再读一次；核心收到后照 `helper/conv/hookcontext.go` 的 `addHookContext` 加提示。
- [ ] **Antigravity 的协同工具输出和子代理回填，只在「工具完成」的通知到达时读一次记录。** 桥在通知到达时从会话记录回填两样：`swarm`、`post_message`、`read_board`、`swarm_wait` 的输出（`helper/agybridge/swarm.go` 的 `fillSwarmToolFromTranscript`）和 `invoke_subagent` 起的子代理（`stream.go` 的 `fillSubagentFromTranscript`）。agy 1.5.21 实测通知和这一步的记录行落盘没有固定的先后（用 `read_file` 连读三张图：一次记录行已在，两次通知先到，前后只差几毫秒），通知先到时这两样读不到，这一步的输出是空的、子代理配不上。读图的那一路晚到也补（`toolmedia.go`：记着没配上的调用，定时复查、一轮结束前再查，结果再发一遍）。先在真实 agy 上各取一份通知先到的样本确认，再照同一个做法补上。
- [ ] **MCP 工具结果里的图在聊天里看不到。** agy 1.5.21 实测：经 MCP 调的工具（如截图）返回图片时，图存在会话目录的 `.system_generated/steps/<步骤号>/media_<序号>.png`，同目录有 `output.txt`；会话记录那一步没有 `media` 字段，ACP 的完成通知里也没有图片块，所以对话进行中和读历史时这一步都只有文字。读历史时按步骤号能直接对上（`helper/agystore/transcript.go` 的 `applyGeneric`）；对话进行中要先知道这次调用是记录里的第几步。位置的写法、取图（`sessions.image`）照 `agy-media:` 那一种加。
- [ ] **超过一万字的 hook 附加上下文在对话进行中和读历史时显示得不一样。** Claude Code 2.1.333 把这样的一段在记录里存成 `<persisted-output>` 预览（约 2 KB 加一个文件路径），对话进行中从 `hook_response` 拿到的是全文：两边显示不同、指纹也不同，重开对话接着会话时会把全文再显示一遍。先定显示什么（比如对话进行中也截短、读历史的一方按存下的文件算指纹）。见 `helper/conv/hookcontext.go`。
- [ ] **`/clear` 之后记下的会话号和记录文件对不上。** Claude Code 2.1.333 上见到一次：`conversation_reset` 的 `new_conversation_id` 和随后 `init` 的 `session_id` 不一样，记录文件用的是 `init` 的那个；`helper/conv/events.go` 在 `conversation_reset` 时就 `setSession`，中间有一小段记着一个没有记录的会话号。先多跑几次确认，再看要不要等下一次 `init` 才换。
- [ ] **协同工作板成员报错停下或被终止后可能仍算在工作。** `helper/agystore/swarm.go` 的 `memberStatusOf` 只看成员自己的记录，和子代理原来的判定是同一种写法：停下的事实在父会话记录和摘要库里，成员自己的记录里没有。读代码得出，没有复现。照 `helper/agystore/subagent_ends.go` 的做法读父会话记录里的报错通知、终止结果和摘要库的 `killed`。两处判定合成 `helper/agystore` 里的一处，子代理和成员都调它。
- [ ] **同一步里有两个终止调用、前一个没成时，后一个的成功会记到前一个头上。** `helper/agystore/subagent_ends.go` 把 `manage_subagents` 的终止结果按先后和调用配对（取 `kills[0]`）：先终止 A（没成）再终止 B（成了）时，A 被记成已终止，B 仍显示在跑。读代码得出，没有复现。先在真实 agy 上取一份同一步里并行终止的记录，看结果行带不带调用编号，再改成按编号配对。
- [ ] **子代理报错停下后被协调者叫起来接着跑，后台任务里不再有它。** 桥（`helper/agybridge/subagent_tasks.go` 的 `applyPolledProgress`）轮询到报错就把任务以 failed 结束，之后不再跟踪它；协调者随后用 `send_message` 让它接着跑时（agy 1.5.20 实测同一个子代理先后报错三次，每次之后记录里都又有新步骤），`helper/agystore` 的 `subagentStop` 看到报错之后有新步骤，判它又在跑。两边结论不同：后台任务条和对话的后台任务数里没有它，没人拿着对话、协调者这一轮又已结束时，闲满 `releaseAfter` 会连进程一起收掉。正常答完后又被叫起来的子代理同样不再跟踪。读代码得出，没有复现。做法待定：先实测 ACP 里 `send_message` 带不带收件的会话号，带的话按它把任务重新登记，并给报错的判定留出子代理写下新步骤的时间。
- [ ] **没被订阅的后台对话，连着两轮的回答一字不差时第二轮不显示。** `Conversation.kt` 的 `withFinalAnswer` 在最后一条已是文字相同、出完字的回答时不补：推来的就是这一段，或 `turnFinished` 事件重复。它分不出「同一段」和「新的一轮答了同样的话」（比如连着两轮都只答「好的」）。推演得出，没有复现。要按轮次认而不是按文字：`turnFinished` 带上这一轮的标识，或并进下一条一起做。
- [ ] **聊天窗格里的对话和订阅着的后台对话走同一条推送。** 现在中枢有两条：聊天窗格的对话走 `state` 的 `chat`，订阅着的后台对话走 `background`（`hub/mobile/watchconv.go`），对话换进换出聊天窗格时两边各自从整份重交；Android 这边还要自己判断一段回答是不是中枢推过的（上一条的 `withFinalAnswer` 就出在这里）。改成界面显示着的每个对话都是一份订阅、聊天窗格只是其中一个，条目只从一处交，Android 不再比对文字。iOS 和桌面版只订阅聊天窗格里的那一个，行为不变。现在 `bg.watch` 这一次调用失败后（`HubConversationBridge` 的 `scheduleLiveWatchSync`）要等订阅的对话变了或中枢重起才重交，这期间面板上没有回答；合成一条后一并解决。
- [ ] **裁切填满格子的产物缩略图，长条形的图会发虚。** `sessions.image` 的 `max_edge` 限的是最长边，Android 和桌面版产物页的格子却是裁切填满的，要够的是短的那一边。Android 取卡片高的 1.5 倍（`ui/chat/ArtifactsScreen.kt`，密度 3 的屏上是 1044 像素）：只有一张图时卡片铺满整行，一张 1220×2656 的竖屏截图缩成 480×1044，再放大约 2.4 倍才填满；几张图并排时宽高比超过 1.5 的横图按高填满也不够（3840×1760 缩成 1044×478，差约 1.45 倍）。桌面版的格子（`chatview.TileEdge` 1024，格子最大约 320×200）在 200% 以上缩放时竖图同样不够。iOS 的取法是同一个思路，没有核对布局。按尺寸推算得出，没有在设备上看。做法：缩略图改成限短边（短边不小于格子的长边就不会放大），或格子画上以后按实际比例再要一张够大的。
- [ ] **`new` 回成功但没带对话编号时，空白新对话的「正在开」标记不复位。** `Conversation` 的 `blankOpening` 在这种应答下一直是真（Android 和中枢对设备清单的看法不一致时才会这样），要等第一份设备快照换上新的空白对话才清掉。读代码得出。
- [ ] **读配置失败后不自动再试。** 聊天页的 `refreshClaudeDefaults` 在本机 Debian 上读失败后，要等可用状态、设备或引擎变了才重读（第一份设备快照只给不靠 Debian 的直连设备补读一次）；设置里几页（如 `HostSettingsScreen`）读失败后要重新进页面才重读。读代码得出，没有在设备上核实。
- [ ] **进程起来后第一条是 `!` 命令时，hook 附加上下文的提示位置两边不一样。** 对话进行中排在那条命令后面，读历史时（`helper/history.go` 的 `!` 命令那一支不接 hook 提示）排在之后第一条普通消息后面。在那一支里直接接上会把命令和它的输出隔开。
- [ ] **插件和工作区里配的 MCP 服务器也按服务器清单切分工具名。** Antigravity 直接调的 MCP 工具名是 `mcp_<服务器>_<工具>`，服务器名照原样拼进去。`helper/agystore` 的 `NormalizeMCPToolName` 只按用户级配置 `~/.gemini/config/mcp_config.json` 的服务器名（加上 `phone`）切（`mcpnames.go`）；插件（`~/.gemini/config/plugins/*/mcp_config.json`，按停用名单跳过）和工作区（`.agents/plugins/*/mcp_config.json`）里配的服务器对不上，服务器名或工具名带下划线时名字原样留着，展示时整段作标题（`helper/transcript/present.go` 的 `presentMcpOrGenericTool`），服务器名以 `phone_` 开头的这类服务器也会被当成手机工具。清单的读法和停用名单在 `helper/claudecfg/agymcp.go` 的 `scanAgyMcp`；它引用 `agystore`，`agystore` 不能反过来引用它，要把读清单挪到两边都能用的包里。
- [ ] **同一次 `call_mcp_tool` 调用，实时收到的和重读历史得到的工具名可能不一样。** 读历史时 `helper/agystore` 的 `NormalizeToolName` 看参数里的 `ServerName`、`ToolName`，规范成 `mcp__<服务器>__<工具>`；实时那条路（`helper/agybridge/stream.go` 的 `inferToolName`）在更新带了名字时只调 `NormalizeMCPToolName`，不看参数。要是实时更新的名字就是 `call_mcp_tool`，步骤和确认请求上的名字重开对话后会变，按 `mcp__<服务器>__<工具>` 写的拒绝规则也对不上实时那次确认。先在真实的 ACP 更新上看带不带名字、带的是什么，再定改法。
- [ ] **经 `call_mcp_tool` 调的手机工具，`Arguments` 不是 JSON 对象时不带 `phone_args`。** `helper/transcript/present.go` 的 `presentPhoneTool` 只认 `Arguments` 是对象的情况；读历史时 `DecodeToolArgs` 会把序列化成字符串的那层解开，实时的 `rawInput` 没有这一步。是字符串时图标和详情按外层参数算（`shell` 的详情为空，`open_app` 带 `uri` 时图标不是链接）。先在真实的实时调用上看 `Arguments` 的类型；是字符串的话在 `agybridge` 交出参数前解开。
- [ ] **换对话后的第一份状态里，会话行的草稿标记按上一个对话算。** `hub/mobile/state.go` 的 `state` 先用 `rowDraft` 建会话行，之后才在 `fillComposer` 里调输入栏的 `sync` 更新正打开的对话的草稿键。从有草稿的会话切到另一个有草稿的会话，第一份状态里前一个不标草稿、正开着的那个反而标着，下一次有变化的状态才对。建会话行之前先 `sync` 一次，配一份带会话列表的状态级测试。
- [ ] **文字表里没有的种类码，出字时用核心给的原文。** `locales.Msg` 的 `In` 对文字表里没有的键返回键名本身；中枢的 `said`、`promptsSaid` 用它覆盖核心给的源语言文字（`items.Step` 的 `TitleSaid`、`ResultSaid`，`Item.Said`，`prompt.Prompt` 的 `TitleIn`、`NoticeIn`、`AgentLabelIn`）。中枢比核心旧时（多个客户端共用的远程主机上核心被较新的客户端换成新版），新加的种类码在界面上显示成种类码原文。在 `locales.Msg` 上给一个「没有这个键时用原文」的出字入口，这几处一起换。
- [ ] **家目录是根目录时，核心拼出的 Antigravity 数据目录是相对路径。** `helper/env.go` 的 `newEnvAt` 先把家目录末尾的 `/` 去掉，家目录是 `/` 时成了空串，`agystore.Dir` 用 `filepath.Join` 拼出 `.gemini/antigravity-cli`，读写落到核心的当前工作目录下。`helper/claudecfg` 里同样的情况已经归一成绝对路径（`agy.go` 的 `agyAbs`）；这里照样处理，或让 `agystore` 的几个路径函数自己保证是绝对路径、两处都不用再包一层。
- [ ] **换 Antigravity 账号后，核对 agy 用的账号信息是新号的。** Zeta 换号只替换令牌文件 `antigravity-oauth-token`（`helper/agyacct/accounts.go` 的 `activateAccountLocked`），不经过 agy 自己的换号流程。agy 1.5.21 启动时复用磁盘上缓存的账号信息，它修掉的「换号后留着上一个号的凭据范围和账号缓存」只管 agy 自己换号的那条路。本机看到的缓存 `~/.gemini/antigravity-cli/cache/onboarding.json` 只有两个布尔值，不按账号分；凭据范围存在哪没有找到。读更新日志和代码得出，没有实测。先换一次号核对三样：`session/new` 报的套餐名（`SaveCurrentPlan` 按令牌指纹存的就是它）是不是新号的，MCP 和插件的登录态有没有沿用上一个号，换到没走过引导的新号时会不会跳过引导。有对不上的，换号时把对应的缓存一起清掉。
- [ ] **Skills 页认得带版本子目录的 Antigravity 技能。** agy 1.5.21 对 `<包>/<版本>/SKILL.md` 这种目录只加载一个版本：有 `stable` 用 `stable`，没有取 SemVer 最高的。`helper/claudecfg/agy.go` 的 `readSkillDir` 只看一层：这样的包在用户级目录里显示成没有 `SKILL.md` 的技能，在工作区、插件等其余目录里只有包名、没有说明。读代码得出，手头没有这种结构的技能。照 agy 的规则挑出那一个版本，读它的 `SKILL.md`。

## 新功能与体验

- [ ] **回答里的 `conversation://` 会话链接，点了打开那个会话。** agy 1.5.21 的终端版把这种链接（Markdown 链接和 `<conversation://…>` 自动链接）显示成纯文字加 8 位短会话号，`agy acp` 发来的仍是原样的链接；核心和三端都没有处理这个协议头的代码。先在真实的 ACP 回答里取一份，看链接的写法和现在三端点了是什么表现。做法：核心把它认成会话引用交给客户端，客户端点了打开对应的会话；这台主机上找不到的会话照终端版显示成短会话号的纯文字。

## 性能


## 工具

- [ ] **升级测试在界面上核对设备清单和设置。** `tools/phone-tests/upgrade.sh` 对设备清单、设置、置顶只核对文件，界面上只看了草稿和常用指令。补上设置页与设备页各看一眼。
- [ ] **升级测试核对本机自定义名。** 本机自定义名存在中枢的 `zeta.json`（`localName`），`tools/phone-tests/upgrade.sh` 放的测试数据里没有它，升级后也不核对。放进测试数据，在设置一项里核对它还在。
- [ ] **`agy-boost.sh` 在模拟器上过不了。** 停在「未弹出权限确认弹层」，2026-12-01 的 master 上一样：截图里输入栏的全部放行开着，假 agy 收到的是自动批准，那一轮正常结束。查清全部放行是谁留在模拟器上的；脚本开跑前把它关掉、收尾改回。
- [ ] **`handoff-external` 的远程那一遍没有真的在远程主机上打开会话。** 那一遍把设备自己当远程主机（回环 sshd），本机和「远程」是同一个 Linux 用户、同一份会话文件；按会话号打开时应用到各台主机上查这个会话（`ConversationHub.openConversation` 的 `sessionList.lookup`），本机那台总是先答，对话开在本机上。中枢运行日志里 `open start` 那一行的 `backend` 是 `local`，不是 `r-handoff`。所以这一遍实际验的是「冷启动后按会话号打开本机上被终端占着的会话」，经 SSH 的那条交接路没走到。要让它真走远程，得让这个会话只在远程那边查得到（比如回环连到另一个 Linux 用户），或者测试里核对对话所在的主机。
