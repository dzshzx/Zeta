# 待办

没做的工作项都在这里，随时做，随补丁版发。开工前领一项，做完在同一次合入里删掉那一条。完工标准见 `docs/testing.md`「完工标准」。文中的文件与函数位置是登记时的起点，以代码现状为准。

- **接下来做**：排好了先后，从上往下领。放哪些、怎么排由维护者定，不超过 10 条。
- **先取证**：还没复现，或要先在真实 CLI、真机上取到样本才能定改法的。取完证就改写条目，挪到「排队」或删掉。
- **排队**：确认要做、做法清楚、还没排上的。新发现的工作项写进这一节或「先取证」。
- **延后**：等某个条件成立才做，条目里写明条件。

一项的材料太长（采样数据、截图、长排查）时放进 GitHub issue，条目里写一句话加 issue 编号，修完的提交说明里写 `Closes #编号`。GitHub issue 不当清单用；外面的人提的 issue，确认要做后在这里登记一条。

## 接下来做

- [ ] **Windows 桌面版流式回答和等待时压低重绘帧率（#5）。** 实机量到流式回答时 120 FPS，等思考、等工具和等确认时 20–37 FPS，主线程长时间高占用；采样数据、根因与各处位置在 issue #5，数据是 0.7.32（mygo v0.10.0）上量的。先在当前版本的实机上重量一次作基线，再做 #5 修复清单的前五项：流式显字不再逐词满帧（`chatview` 的 `markdown.Stream` 配 `Reveal`）；主聊天列表和协同工作板的跟底动画（`FollowAnimation`）改成直接贴底；等确认时停掉转圈、侧栏的运行记号和 `pulsingText`；持续的动画合到一个低频节拍，`pulsingText` 改局部重画；补一份运行时数帧数的回归测试。mygo 里的两处（局部重画仍做整窗构建、窗口被完全遮挡时不停帧）不在这一条里。
- [ ] **Windows 桌面版的日志回调、失焦降频与实机复测（#5）。** #5 修复清单的后三项：`windows/cmd/zeta/main.go` 的 `runLog.OnChange` 只在诊断页开着时才触发重画（现在开着 `MYGO_FRAME_STATS` 会自己循环出帧）；定下失焦、被遮挡时怎么降频（比如停掉 `hostLoadChip` 的轮询）；上一条做完后在 Windows 实机上用 `MYGO_FRAME_STATS` 和 DXGI ETW 复测流式、等工具、等确认、空闲四档。这一条做完关 #5。
- [ ] **开着按忙闲自动接回时，放开一个还在跑的后台对话，接不接回取决于推送先后。** `hub/background.go` 的 `BackgroundLeave` 删掉后台记录并关掉对话；还在跑的会话之后靠 `openRunningFromActivity` 接回，可只有核心再推一次忙闲才会接：那次「在回答」的忙闲晚于放开到达时，中枢立刻换个编号接回后台，早于放开到达时后台空着，等下一次推送。聊天窗格切走一个还在跑的对话时（`hub/open.go` 的 `parkChat`）是原样留在后台、编号不变，两条路径不一致。Android 测试 `HubConversationBridgeTest.backgroundAnswerAndInterruptWithoutConvIdOpenLazily` 开着时 150 遍失败 7 遍，现在那条用例关掉了 `trackRunning`。做法：开着 `trackRunning` 时，`BackgroundLeave` 对还活跃的对话照 `parkChat` 留着对象和编号，不关；改完让那条用例恢复开着 `trackRunning`，断言后台留着原来的编号。
- [ ] **测试结束后不留下托管的 agy 对话进程。** 2026-12-01 在本机查到两批残留，都是 `zeta-helper agy-bridge` 带着 `agy acp`，父进程已是 init，工作目录已被删：一批 11 组来自 `go test`，工作目录是 `TestModelChoiceNotAwaitedStillPrecedesTheSend`、`TestConversationThroughCore`、`TestEndIdleHostedLeavesBusyOnes`、`TestSessionsDeleteWaitsForTheTurn` 等测试的临时目录（`helper/choices_e2e_test.go`、`conv_e2e_test.go`、`endidle_test.go`、`sessionrules_test.go`），桥用的是 `~/.cache/zeta/bin/zeta-helper-<hash>`，挂了一天多；另一批 2 组是一次在线验收留下的（临时目录 `/tmp/zs-live-*`，桥外面还包着托管脚本的 `bash -c`），挂了 15 小时。收尾只停核心（`helper/serve_test.go` 的 `coreEnv` 杀核心进程，`hub/hubtest.StopCore` 只发 SIGTERM），核心托管的对话进程被留下；`cleanupDirProcesses` 按目录清进程，只管传进去的目录，没覆盖到对话的工作目录。查清托管进程为什么没随核心退出：如果是核心被杀时不收托管进程，就在产品代码里修；如果是测试漏传目录，就在收尾里按进程组或按核心记下的托管进程收掉，并让收尾发现残留时测试失败。2026-12-02 跑过多次合入前检查后再查，没有新的残留：先找出什么情况下会留下。
- [ ] **`handoff-external` 的远程那一遍没有真的在远程主机上打开会话。** 那一遍把设备自己当远程主机（回环 sshd），本机和「远程」是同一个 Linux 用户、同一份会话文件；按会话号打开时应用到各台主机上查这个会话（`ConversationHub.openConversation` 的 `sessionList.lookup`），本机那台总是先答，对话开在本机上。中枢运行日志里 `open start` 那一行的 `backend` 是 `local`，不是 `r-handoff`。所以这一遍实际验的是「冷启动后按会话号打开本机上被终端占着的会话」，经 SSH 的那条交接路没走到。要让它真走远程，得让这个会话只在远程那边查得到（比如回环连到另一个 Linux 用户），或者测试里核对对话所在的主机。
- [ ] **`agy-boost.sh` 在模拟器上过不了。** 停在「未弹出权限确认弹层」，2026-12-01 的 master 上一样：截图里输入栏的全部放行开着，假 agy 收到的是自动批准，那一轮正常结束。查清全部放行是谁留在模拟器上的；脚本开跑前把它关掉、收尾改回。
- [ ] **换对话后的第一份状态里，会话行的草稿标记按上一个对话算。** `hub/mobile/state.go` 的 `state` 先用 `rowDraft` 建会话行，之后才在 `fillComposer` 里调输入栏的 `sync` 更新正打开的对话的草稿键。从有草稿的会话切到另一个有草稿的会话，第一份状态里前一个不标草稿、正开着的那个反而标着，下一次有变化的状态才对。建会话行之前先 `sync` 一次，配一份带会话列表的状态级测试。
- [ ] **家目录是根目录时，核心拼出的 Antigravity 数据目录是相对路径。** `helper/env.go` 的 `newEnvAt` 先把家目录末尾的 `/` 去掉，家目录是 `/` 时成了空串，`agystore.Dir` 用 `filepath.Join` 拼出 `.gemini/antigravity-cli`，读写落到核心的当前工作目录下。`helper/claudecfg` 里同样的情况已经归一成绝对路径（`agy.go` 的 `agyAbs`）；这里照样处理，或让 `agystore` 的几个路径函数自己保证是绝对路径、两处都不用再包一层。
- [ ] **设置里几页刚打开时，权限提示那一行晚到会把列表往下挤。** 通知触发、定时任务、设置首页等用 `rememberPermissionSnapshot`（`ui/settings/PermissionHealth.kt`）在后台线程读权限，读到后才在列表顶上插进「尚未授予通知使用权」这类一行，列表跟着跳；页面刚打开时点下去的那一下可能落到这一行上。测试 `AgyScheduleNotifyTest` 为此先等这一行出来再点。做法：快照没到时先占住同高的位置，或插入时不挤动已显示的行。
- [ ] **手机版的桥在发前台打开前，核对对话还是当前的那个。** 「聊天窗格里是哪个对话」记了三份：应用的 `ConversationHub.current`、桥的 `activeChatTarget`（`core/hub/HubConversationBridge.kt`）、中枢的 `h.chat`；`open`、`new` 不带「我是哪个对话」，中枢把最后到的那个当成聊天窗格里的。已经换走的对话再发一次前台打开，中枢就把换上来的顶掉、应用还停在原来那个上（冷启动按会话号打开时一直在载入就是这么来的，那个入口已在 `Conversation.ensureOpened` 拦住）。桥里还有几处只认 `activeChatTarget`、不核对它还是不是当前对话：`isForeground` 是「`activeChatTarget` 或 `hub.current`」，它过时时对那个对话选模型、改权限模式（经 `chatTarget` 的那些方法）会走 `openCurrent` 发前台打开；`openChat` 核对完 token 就把 `activeChatTarget` 改成自己；`closeCurrentTarget` 按它关。做法：这几处在发前台打开、按它关之前，先核对对话还是当前的那个。

## 先取证

### 在真实 agy 上取样

下面几条要的样本可以在同一次取样里取完。

- [ ] **同一次 `call_mcp_tool` 调用，实时收到的和重读历史得到的工具名可能不一样。** 读历史时 `helper/agystore` 的 `NormalizeToolName` 看参数里的 `ServerName`、`ToolName`，规范成 `mcp__<服务器>__<工具>`；实时那条路（`helper/agybridge/stream.go` 的 `inferToolName`）在更新带了名字时只调 `NormalizeMCPToolName`，不看参数。要是实时更新的名字就是 `call_mcp_tool`，步骤和确认请求上的名字重开对话后会变，按 `mcp__<服务器>__<工具>` 写的拒绝规则也对不上实时那次确认。先在真实的 ACP 更新上看带不带名字、带的是什么，再定改法。
- [ ] **经 `call_mcp_tool` 调的手机工具，`Arguments` 不是 JSON 对象时不带 `phone_args`。** `helper/transcript/present.go` 的 `presentPhoneTool` 只认 `Arguments` 是对象的情况；读历史时 `DecodeToolArgs` 会把序列化成字符串的那层解开，实时的 `rawInput` 没有这一步。是字符串时图标和详情按外层参数算（`shell` 的详情为空，`open_app` 带 `uri` 时图标不是链接）。先在真实的实时调用上看 `Arguments` 的类型；是字符串的话在 `agybridge` 交出参数前解开。
- [ ] **Antigravity 的协同工具输出只在「工具完成」的通知到达时读一次记录。** 桥在通知到达时从会话记录回填 `swarm`、`post_message`、`read_board`、`swarm_wait` 的输出（`helper/agybridge/swarm.go` 的 `fillSwarmToolFromTranscript`）。agy 1.5.21 实测通知和这一步的记录行落盘没有固定的先后（用 `read_file` 连读三张图：一次记录行已在，两次通知先到，前后只差几毫秒），通知先到时读不到，这一步的输出是空的。`invoke_subagent` 起的子代理和读图那一路都已晚到也补（`subagent_tasks.go` 的 `deferSubagentCall`、`toolmedia.go`）。先在真实 agy 上取一份通知先到的样本确认，再照同一个做法补上。
- [ ] **子代理报错停下后被协调者叫起来接着跑，后台任务里不再有它。** 桥（`helper/agybridge/subagent_tasks.go` 的 `applyPolledProgress`）轮询到报错就把任务以 failed 结束，之后不再跟踪它；协调者随后用 `send_message` 让它接着跑时（agy 1.5.20 实测同一个子代理先后报错三次，每次之后记录里都又有新步骤），`helper/agystore` 的 `subagentStop` 看到报错之后有新步骤，判它又在跑。两边结论不同：后台任务条和对话的后台任务数里没有它，没人拿着对话、协调者这一轮又已结束时，闲满 `releaseAfter` 会连进程一起收掉。正常答完后又被叫起来的子代理同样不再跟踪。读代码得出，没有复现。做法待定：先实测 ACP 里 `send_message` 带不带收件的会话号，带的话按它把任务重新登记，并给报错的判定留出子代理写下新步骤的时间。
- [ ] **同一步里有两个终止调用、前一个没成时，后一个的成功会记到前一个头上。** `helper/agystore/subagent_ends.go` 把 `manage_subagents` 的终止结果按先后和调用配对（取 `kills[0]`）：先终止 A（没成）再终止 B（成了）时，A 被记成已终止，B 仍显示在跑。读代码得出，没有复现。先在真实 agy 上取一份同一步里并行终止的记录，看结果行带不带调用编号，再改成按编号配对。
- [ ] **回答里的 `conversation://` 会话链接，点了打开那个会话。** agy 1.5.21 的终端版把这种链接（Markdown 链接和 `<conversation://…>` 自动链接）显示成纯文字加 8 位短会话号，`agy acp` 发来的仍是原样的链接；核心和三端都没有处理这个协议头的代码。先在真实的 ACP 回答里取一份，看链接的写法和现在三端点了是什么表现。做法：核心把它认成会话引用交给客户端，客户端点了打开对应的会话；这台主机上找不到的会话照终端版显示成短会话号的纯文字。

### 在真实 Claude Code 上取样

- [ ] **`!` 命令被取消、后面没有模型回答的那一轮时，中枢可能一直当对话在忙。** `helper/conv` 的 `finishShell` 只清 busy、不推 `conv.turn` 的 finished；正常完成时后面紧跟的那一轮会补上 finished，取消时没有。中枢按 started/finished 判断忙闲（`hub/chat`），会话被别处接走那条路已在 `endTurnState` 统一补推。推断得出，没核实取消时 Claude Code 实际发什么。做法：先实测取消一条 `!` 命令时的输出，再让 `finishShell` 也走 `endTurnState` 的补推。
- [ ] **`/clear` 之后记下的会话号和记录文件对不上。** Claude Code 2.1.333 上见到一次：`conversation_reset` 的 `new_conversation_id` 和随后 `init` 的 `session_id` 不一样，记录文件用的是 `init` 的那个；`helper/conv/events.go` 在 `conversation_reset` 时就 `setSession`，中间有一小段记着一个没有记录的会话号。先多跑几次确认，再看要不要等下一次 `init` 才换。

### 在设备上看

- [ ] **桌面版深色预览图里，大块圆角底色上有一条 1 像素的竖向暗缝。** 在 1280 宽的聊天预览里落在 x=907（代码块、确认卡、子代理页的卡片、后台输出页），浅色里也有、只是差一个色阶看不出；同一页把深色提前设好、换场景重画都还在，Zeta 这边没有画在那个位置的东西，是 mygo 测试画布（`ui.Tester`）绘制填充时的接缝。做法：先在 Windows 实机窗口的深色里看有没有；有就给 mygo 报，没有就只是测试画布的问题。这是 mygo v0.10.0 上看到的，v0.11.1 上没有重看：先重出预览图看还在不在。
- [ ] **裁切填满格子的产物缩略图，长条形的图会发虚。** `sessions.image` 的 `max_edge` 限的是最长边，Android 和桌面版产物页的格子却是裁切填满的，要够的是短的那一边。Android 取卡片高的 1.5 倍（`ui/chat/ArtifactsScreen.kt`，密度 3 的屏上是 1044 像素）：只有一张图时卡片铺满整行，一张 1220×2656 的竖屏截图缩成 480×1044，再放大约 2.4 倍才填满；几张图并排时宽高比超过 1.5 的横图按高填满也不够（3840×1760 缩成 1044×478，差约 1.45 倍）。桌面版的格子（`chatview.TileEdge` 1024，格子最大约 320×200）在 200% 以上缩放时竖图同样不够。iOS 的取法是同一个思路，没有核对布局。按尺寸推算得出，没有在设备上看。做法：缩略图改成限短边（短边不小于格子的长边就不会放大），或格子画上以后按实际比例再要一张够大的。
- [ ] **`vd text` 在手机后台屏上丢开头的字。** 手机上一次 `vd text /tmp/zeta-rd-cwd` 输入框里只得到 `mp/zeta-rd-cwd`，再输一段又丢前三个字符；逐个字符输入（每个间隔 0.25 秒）不丢。模拟器上没遇到。原因没查（推断与 `input -d <屏> text` 注入时焦点或输入法连接有关）。先在手机上量丢几个、跟不跟屏号或输入框类型有关，再决定在 `tools/vdisplay` 里分段输入还是等焦点就绪。

### 其他

- [ ] **换 Antigravity 账号后，核对 agy 用的账号信息是新号的。** Zeta 换号只替换令牌文件 `antigravity-oauth-token`（`helper/agyacct/accounts.go` 的 `activateAccountLocked`），不经过 agy 自己的换号流程。agy 1.5.21 启动时复用磁盘上缓存的账号信息，它修掉的「换号后留着上一个号的凭据范围和账号缓存」只管 agy 自己换号的那条路。本机看到的缓存 `~/.gemini/antigravity-cli/cache/onboarding.json` 只有两个布尔值，不按账号分；凭据范围存在哪没有找到。读更新日志和代码得出，没有实测。等维护者同意后换一次号，核对三样：`session/new` 报的套餐名（`SaveCurrentPlan` 按令牌指纹存的就是它）是不是新号的，MCP 和插件的登录态有没有沿用上一个号，换到没走过引导的新号时会不会跳过引导。有对不上的，换号时把对应的缓存一起清掉。
- [ ] **成套验收的 `local-chat` 偶发失败：后台屏的辅助进程 10 秒内没回应。** 2026-12-02 跑 `--all` 时（同一台机器上另有 R8 构建和全量检查在跑），第 2 轮手机工具 `open_app` 报「后台屏幕没能建起来（辅助进程没有回应）」：`phone/VirtualScreen.kt` 只等辅助进程报屏号 10 秒，没等到就改在主屏上打开，而 `phone-run` 把 Zeta 的主屏指到了测试屏，设置盖住 Zeta，第 3 轮「输入框里等不到 fake-turn-3」。紧接着单独重跑通过，那次的日志没留下。现在等不到时报错里带起 su 的耗时，logcat（`ZetaBackground`）另记辅助进程是否还活着：再出现时据此分清是起得慢还是卡住，再定放宽等法还是修辅助进程；测试里不该让手机工具的回退落到测试屏上。没在真机上见过。

## 排队

下面头三条都经 `sessions.image` 取图，按先后接着做，不并行。

- [ ] **聊天里按路径引用的图被覆写后，还显示旧图。** 手机真机实测（2348344f）：Antigravity 先生成红色 `square.png`、回答里用 Markdown 按绝对路径引用，再让它把同一文件覆写成蓝色，新一轮回答里引用的图仍是红的，冷启动后才变蓝。原因：`FileImage` 的缓存键只有路径（`app/.../core/ChatModels.kt` 的 `f:<路径>`，`ImageStore` 的内存缓存按它存）。产物页不受影响：图片产物的位置 `agy-artifact:<文件名>/<版本>` 带着修改时刻和大小（`docs/core.md` 的 `sessions.image`）。做法：核心下发回答里引用的本地图时带上文件版本（修改时刻与大小），三端缓存键带版本；桌面版、iOS 的图片缓存一并核对。只在同一个会话里覆写同一路径的图时出现，重开对话即恢复。
- [ ] **产物文档里嵌的图画出来。** 产物页打开的 Markdown 文档（`ArtifactsScreen.kt` 用 `StaticMarkdown`）里，按主机绝对路径嵌的图（`![说明](/home/…/brain/<会话>/square.png)`）只显示替代文字。Antigravity 的执行记录（walkthrough.md）常这样嵌截图。做法：文档里指向本会话产物目录的图片按图片产物取（`agy-artifact:` 位置，带版本），别处的本地路径照聊天里的本地图取，要改核心和三端。
- [ ] **MCP 工具结果里的图在聊天里看不到。** agy 1.5.21 实测：经 MCP 调的工具（如截图）返回图片时，图存在会话目录的 `.system_generated/steps/<步骤号>/media_<序号>.png`，同目录有 `output.txt`；会话记录那一步没有 `media` 字段，ACP 的完成通知里也没有图片块，所以对话进行中和读历史时这一步都只有文字。读历史时按步骤号能直接对上（`helper/agystore/transcript.go` 的 `applyGeneric`）；对话进行中要先知道这次调用是记录里的第几步。位置的写法、取图（`sessions.image`）照 `agy-media:` 那一种加。
- [ ] **Antigravity 对话进行中也显示 SessionStart hook 注入的内容。** agy 1.5.21 实测：hook 输出的 `injectSteps` 写成记录里的一步，读历史时显示（`helper/agystore/transcript.go` 的 `parseHookStep`）；ACP 的 `session/update` 里没有这一步，对话进行中不显示，要重新打开对话才看得到。这一步在回答的第一段到达之前已写进记录（量过一次），只有新会话的第一轮有（接着会话时 hook 不再跑）。做法：桥（`helper/agybridge`）在新会话第一轮收到第一段内容时读一次记录，读到就发一条 `system`/`hook_context`，没读到的在这一轮结束时再读一次；核心收到后照 `helper/conv/hookcontext.go` 的 `addHookContext` 加提示。
- [ ] **模型 ID 不原样显示。** 手机真机实测（2348344f）：重开 Antigravity 对话时副标题先显示 `gemini-4-neon-high`，过一会儿才换成「Gemini 4 Neon」；swarm 看板成员名册每行的模型一直是 `gemini-4-neon-high`（`SwarmBoardHelpers.kt` 直接拼 `member.model`）。做法：核心下发成员和对话的模型时带上显示名（同模型菜单的名字），三端照它显示，查不到时才用 ID。
- [ ] **聊天窗格里的对话和订阅着的后台对话走同一条推送。** 现在中枢有两条：聊天窗格的对话走 `state` 的 `chat`，订阅着的后台对话走 `background`（`hub/mobile/watchconv.go`），对话换进换出聊天窗格时两边各自从整份重交；Android 这边还要自己判断一段回答是不是中枢推过的。这样判断会漏：没被订阅的后台对话一轮答完时，`Conversation.kt` 的 `withFinalAnswer` 在最后一条已是文字相同、出完字的回答时不补（推来的就是这一段，或 `turnFinished` 事件重复），分不出「同一段」和「新的一轮答了同样的话」，连着两轮的回答一字不差时（比如都只答「好的」）第二轮不显示（推演得出，没有复现）。改成界面显示着的每个对话都是一份订阅、聊天窗格只是其中一个，条目只从一处交，Android 不再比对文字；只修漏显示这一处时，让 `turnFinished` 带上这一轮的标识，按轮次认而不是按文字。iOS 和桌面版只订阅聊天窗格里的那一个，行为不变。现在 `bg.watch` 这一次调用失败后（`HubConversationBridge` 的 `scheduleLiveWatchSync`）要等订阅的对话变了或中枢重起才重交，这期间面板上没有回答；合成一条后一并解决。
- [ ] **手机版「聊天窗格里是哪个对话」只留一处记。** 应用的 `ConversationHub.current`、桥的 `activeChatTarget`（`core/hub/HubConversationBridge.kt`）、中枢的 `h.chat` 各记一份，`open`、`new` 不带「我是哪个对话」，中枢把最后到的那个当成聊天窗格里的，三份只靠请求的先后保持一致。做法：让前台打开带上应用这边的对话标识、中枢在应答里带回来，或者只留一方记。要改协议，和上一条「走同一条推送」一起出设计。
- [ ] **展开的长工具组往下滚时，浮着的「收起」按钮盖住步骤行右端的状态和箭头。** `windows/internal/ui/chatview/work.go` 的 `workGroup` 让收起按钮 `Sticky` 跟着视野走（v0.7.32 已有），它浮在哪一行上就盖住那一行右边的「已完成 >」，箭头点不到。做法要先定：展开的步骤右侧让出按钮那一列，或按钮只在摘要行滚出视野后才浮起、并让开所在那一行的右端。
- [ ] **发版时核对 APK 与 MSI 里的 zeta-helper 是同一份。** 主机自己下载的 `zeta-helper-linux-<架构>.gz` 取自 APK 里带的那份（`tools/release` 的 `writeHelpers`），桌面版 Zeta.exe 里嵌的那份在 `release.yml` 的 desktop 任务里另编；客户端按自己带的那份的哈希核对下载结果，两份不是逐字节相同时桌面版每次都下载失败、改由客户端传，只在运行日志里留一行。现在靠两边按仓根 `go.mod` 用同一个 Go 版本和编译参数保持一致。做法：desktop 任务把编出的两份 zeta-helper 的 sha256 交给 `package`，对不上就失败；或者 desktop 任务直接用 build 任务编好的那份。改工作流只有跑一次发版才验得到。
- [ ] **工具步骤的推送瘦身。** 改文件的一步在推送里带两份内容：参数 `input` 里一份，核心合成的对比 `diff` 里一份（Write 的整份文件逐行编码，约原文的 1.8 倍）；有 structuredPatch 的步骤另带留给旧客户端的 `patch`，和 `diff` 的 hunks 重复一份（只在核心到中枢这一段，中枢不转给手机）；连续的工具步骤同在一个工作组条目里，组里任一步变了整组重推（`helper/transcript/reducer.go` 的 `appendStep`、`helper/conv/state.go` 按条目修订号比），组越长越接近平方增长。做法：推送用的 `input` 只留短的部分并标出有没有详情，`tool.detail` 改成按对话与步骤号（或请求号）取，不再把整份参数传回去；Android（`ui/chat/ToolLooks.kt`）与 iOS（`PromptCard.swift`）的详情按步骤号缓存在会话这一层；推送粒度细到单步。另外 `Step.derive` 只用 `Look` 却让 `PresentToolMap` 连 `Detail` 一起算（`helper/transcript/present.go`），工具结果到达时参数没变也整份重算一遍。
- [ ] **插件和工作区里配的 MCP 服务器也按服务器清单切分工具名。** Antigravity 直接调的 MCP 工具名是 `mcp_<服务器>_<工具>`，服务器名照原样拼进去。`helper/agystore` 的 `NormalizeMCPToolName` 只按用户级配置 `~/.gemini/config/mcp_config.json` 的服务器名（加上 `phone`）切（`mcpnames.go`）；插件（`~/.gemini/config/plugins/*/mcp_config.json`，按停用名单跳过）和工作区（`.agents/plugins/*/mcp_config.json`）里配的服务器对不上，服务器名或工具名带下划线时名字原样留着，展示时整段作标题（`helper/transcript/present.go` 的 `presentMcpOrGenericTool`），服务器名以 `phone_` 开头的这类服务器也会被当成手机工具。清单的读法和停用名单在 `helper/claudecfg/agymcp.go` 的 `scanAgyMcp`；它引用 `agystore`，`agystore` 不能反过来引用它，要把读清单挪到两边都能用的包里。
- [ ] **超过一万字的 hook 附加上下文在对话进行中和读历史时显示得不一样。** Claude Code 2.1.333 把这样的一段在记录里存成 `<persisted-output>` 预览（约 2 KB 加一个文件路径），对话进行中从 `hook_response` 拿到的是全文：两边显示不同、指纹也不同，重开对话接着会话时会把全文再显示一遍。先定显示什么（比如对话进行中也截短、读历史的一方按存下的文件算指纹）。见 `helper/conv/hookcontext.go`。
- [ ] **协同工作板成员报错停下或被终止后可能仍算在工作。** `helper/agystore/swarm.go` 的 `memberStatusOf` 只看成员自己的记录，和子代理原来的判定是同一种写法：停下的事实在父会话记录和摘要库里，成员自己的记录里没有。读代码得出，没有复现。照 `helper/agystore/subagent_ends.go` 的做法读父会话记录里的报错通知、终止结果和摘要库的 `killed`。两处判定合成 `helper/agystore` 里的一处，子代理和成员都调它。
- [ ] **升级测试补上本机自定义名，并在界面上核对设备清单和设置。** `tools/phone-tests/upgrade.sh` 对设备清单、设置、置顶只核对文件，界面上只看了草稿和常用指令；本机自定义名存在中枢的 `zeta.json`（`localName`），放的测试数据里没有它，升级后也不核对。把它放进测试数据，补上设置页与设备页各看一眼，在设置一项里核对本机自定义名还在。
- [ ] **会话记录的方法从 `harness` 上拆成一份打开的记录。** `helper/harness.go` 的 `harness` 上平铺着十几个接会话记录路径的方法（`summarize`、`rename`、`deleteRecord`、`sessionID`、`readTimeline`、`exportBlocks`、`search`、`title`、`metaStamp`、`image`、`subagentUsages`、`subagentEvents`），调用方都写成 `recordHarness(path).方法(path)`，agy 的实现每个方法开头再拆一遍路径（`agystore.ParseTranscriptPath`）。做法：`recordHarness` 换成按路径打开一份记录（比如 `openRecord(path) record`），认领时把路径拆一次（agy 记下目录和会话号），之后的方法不再带路径，`harness` 上只留认领。要改约 15 处调用方和两个实现，和别的改 `helper/harness.go` 的工作项错开做。
- [ ] **本机这台设备分清用户设的目录和生效的目录。** `hub/hub.go` 的 `PrepareUpdateHost` 收到的是整份设备，本机的默认目录是「设置里的 → Linux 环境给的 → 家目录」推出来的，现在靠「交来的目录和当前生效的一样就当它是推出来的、不存」来猜；用户真把目录设成和默认一样的值时存不进去。调用方有 `hub/hostname.go`、`hub/mobile/devices.go`、Windows 的 `ui/device.go`。本机的设备上把两样分开放，或者本机改名、改目录各走专用入口，整份回写不再带这两项。
- [ ] **进不去工作目录的原因存成了说好的字，换界面语言后不跟着变。** `hub/host/chat.go` 的 `CheckDir`、`DirProblem` 按查的那一刻的语言返回整句（`HostDirMissing` 等），聊天窗格上方「Claude Code 未能启动：…」那条会一直挂着，之后在设置里换语言，这半句还是旧语言。做法：`CheckDir` 返回种类和参数（或 `hub/locales` 的 `Err` 那样的出错），显示时再出字；桌面版和 iOS 都经中枢用它。
- [ ] **`new` 回成功但没带对话编号时，空白新对话的「正在开」标记不复位。** `Conversation` 的 `blankOpening` 在这种应答下一直是真（Android 和中枢对设备清单的看法不一致时才会这样），要等第一份设备快照换上新的空白对话才清掉。读代码得出。
- [ ] **读配置失败后不自动再试。** 聊天页的 `refreshClaudeDefaults` 在本机 Debian 上读失败后，要等可用状态、设备或引擎变了才重读（第一份设备快照只给不靠 Debian 的直连设备补读一次）；设置里几页（如 `HostSettingsScreen`）读失败后要重新进页面才重读。读代码得出，没有在设备上核实。
- [ ] **进程起来后第一条是 `!` 命令时，hook 附加上下文的提示位置两边不一样。** 对话进行中排在那条命令后面，读历史时（`helper/history.go` 的 `!` 命令那一支不接 hook 提示）排在之后第一条普通消息后面。在那一支里直接接上会把命令和它的输出隔开。
- [ ] **Android 的 Miuix 从 0.9.5-rc01 升到 0.9.5-rc03（#6）。** rc03 删掉了 `miuix-icons` 和 `miuix-glass-icons`，Zeta 用到的 53 个图标要换成新的可变字重符号库；毛玻璃也要照新版顶栏同步参数并改成单遍录制，`McpSheet` 要显式打开渐进模糊。改法、核对过的事实、验收步骤和已定的取舍都在 #6。

## 延后

- [ ] **存储页的会话与可清理项也由各工具的实现给出。** 存储页自己按两种工具各写一份：`helper/storage.go` 列会话占用时遍历 `~/.claude/projects` 的各项目和 agy 的 `brain`、`conversations`（约 394–430、516–560 行），`helper/storage_plans.go` 的清理计划里也写死了 agy 的 `log`、`brain` 与残留文件的目录（97、254、278–311 行）。加一种工具要另改这两处。做法：`harness` 加列存储页会话和清理计划的方法（或复用 `records`），存储页遍历 `harnessdef.All`。等加第三种工具时做。
- [ ] **思考强度页的说明不写死 `/effort`。** 默认思考强度页（手机版 `ClaudeDefaultsPreferences.kt` 的 `settingsDefaultsEffortFooter`、`settingsDefaultsEffortFooterPending`，桌面版 `claudecfg/device.go` 的 `claudecfgEffortFooter`，iOS `EffortView.swift`）说「与终端中 /effort 保存的默认值为同一份配置」，`/effort` 是 Claude Code 的斜杠命令。这页现在只对思考强度固定分档的工具（`caps.effort` 为 `fixed`）显示，所以不会说错；再有一种这样的工具时会。做法：工具描述加保存默认思考强度的命令（可为空），说明照它拼，没有时去掉那半句。等再有一种思考强度固定分档的工具时做。
- [ ] **Skills 页认得带版本子目录的 Antigravity 技能。** agy 1.5.21 对 `<包>/<版本>/SKILL.md` 这种目录只加载一个版本：有 `stable` 用 `stable`，没有取 SemVer 最高的。`helper/claudecfg/agy.go` 的 `readSkillDir` 只看一层：这样的包在用户级目录里显示成没有 `SKILL.md` 的技能，在工作区、插件等其余目录里只有包名、没有说明。读代码得出，手头没有这种结构的技能。照 agy 的规则挑出那一个版本，读它的 `SKILL.md`。等手头有这种结构的技能时做。
- [ ] **删掉 iOS 密钥存放的一次性迁移。** `ios/Zeta/Core/KeyStore.swift` 的 `legacyImported`、`clearLegacyImported` 和 `AppModel.swift` 启动时调它们的那一段，把旧版只存一把的导入私钥搬进新的存法。iOS CI 通过、安装包在设备上启动过一次之后删掉。
