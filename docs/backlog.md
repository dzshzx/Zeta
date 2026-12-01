# 待办

待办的工作项：缺陷、新功能与体验、性能、工具。随时做，随补丁版发。文件里只留没做的：开工前在这里领一项，做完在同一次合入里删掉那一条；发现新的工作项，写进对应的小节。

文中的文件与函数位置是登记时的起点，以代码现状为准。每一项的交回标准见 `docs/testing.md`「交回标准」。

## 缺陷

- [ ] **中枢给手机推送后台对话的实时内容。** 中枢给 Android 的状态增量里只有聊天窗那一个对话的条目（`hub/mobile/state.go` 的 `chatState`）；后台对话只在一轮结束时由 `turnFinished` 补一条最终回答（`Conversation.applyHubTurnFinished`），最后一条已经是回答时不再补，同一个后台对话第二轮的回答显示不出来。所以 Android 上要看实时内容的入口（数字助理面板、顶部胶囊的「补充」）只能把聊天窗换成自己的对话。让界面能按对话编号订阅后台对话，状态增量给被订阅的对话各带一份内容和条目增量，Android 按对话编号套到对应的对话上。下一条依赖它。
- [ ] **对别的对话做聊天操作不换走中枢的聊天窗。** Android 上对不在聊天页的对话调发送、`chat.prepare`、`chat.preset` 这类只认聊天窗的方法时，`HubConversationBridge.ensureCurrentOpened` 先把中枢的聊天窗换成那个对话，而 Android 仍把聊天页上的对话当前台：它此后收不到内容更新，它的停止和确认应答落到换上来的对话上。已用测试证实（数字助理发话后，聊天页原对话的停止发到了助手的对话上，原对话停不下来），没有在设备上复现；v0.7.30 的流程相同。调用方有三处：助手入口 `AssistantActivity`、顶部胶囊的「补充」（`ConversationFocus.supplement`）、后台任务页的停止（`stopTask`）。不在聊天页上的对话按对话编号操作、不换聊天窗；助手入口改用 `openBackgroundAndSend`，模型、思考强度、提示和截图随请求带上。要等上一条做完：否则助手面板不再流式出字、看不到思考和工具步骤，接着问的回答显示不出来。
- [ ] **本机这台设备分清用户设的目录和生效的目录。** `hub/hub.go` 的 `PrepareUpdateHost` 收到的是整份设备，本机的默认目录是「设置里的 → Linux 环境给的 → 家目录」推出来的，现在靠「交来的目录和当前生效的一样就当它是推出来的、不存」来猜；用户真把目录设成和默认一样的值时存不进去。调用方有 `hub/hostname.go`、`hub/mobile/devices.go`、Windows 的 `ui/device.go`。本机的设备上把两样分开放，或者本机改名、改目录各走专用入口，整份回写不再带这两项。
- [ ] **空白新对话没开成时，中枢起来后自己再试。** Android 上中枢还没起来时开的空白新对话会留在「没开成」，现在要重新进聊天页、或设备的可用状态变了才重试；中枢就绪时主动再试一次。
- [ ] **Antigravity 子代理异常报错或被终止后不再一直显示运行中。** `helper/agystore/subagent.go` 的 `isSubagentNodeRunning` 只要 `transcript.jsonl` 存在且未写出终态回复（`!snap.finished`）就一律判成运行中；子代理因上游 404 等错误在首轮或中途停止，或者被 `manage_subagents` 终止时，不会写入终态回复，`conversation_summaries.db` 虽已回到 `CASCADE_RUN_STATUS_IDLE`（`not_fully_idle = 0`），界面仍会一直计「已运行」。同时 `helper/agybridge/subagent_tasks.go` 既未按父会话收到的 `The subagent … with id "<uuid>" encountered an error` 系统消息结束任务，也未在 `manage_subagents` 执行 `kill` / `kill_all` 后清理 `activeTasks`。在桥接层消费出错通知与终止结果结束对应任务，并在 `agystore` 回放判定中识别父会话的报错/终止记录。

- [ ] **测试结束后不留下托管的 agy 对话进程。** 2026-12-01 在本机查到两批残留，都是 `zeta-helper agy-bridge` 带着 `agy acp`，父进程已是 init，工作目录已被删：一批 11 组来自 `go test`，工作目录是 `TestModelChoiceNotAwaitedStillPrecedesTheSend`、`TestConversationThroughCore`、`TestEndIdleHostedLeavesBusyOnes`、`TestSessionsDeleteWaitsForTheTurn` 等测试的临时目录（`helper/choices_e2e_test.go`、`conv_e2e_test.go`、`endidle_test.go`、`sessionrules_test.go`），桥用的是 `~/.cache/zeta/bin/zeta-helper-<hash>`，挂了一天多；另一批 2 组是一次在线验收留下的（临时目录 `/tmp/zs-live-*`，桥外面还包着托管脚本的 `bash -c`），挂了 15 小时。收尾只停核心（`helper/serve_test.go` 的 `coreEnv` 杀核心进程，`hub/hubtest.StopCore` 只发 SIGTERM），核心托管的对话进程被留下；`cleanupDirProcesses` 按目录清进程，只管传进去的目录，没覆盖到对话的工作目录。查清托管进程为什么没随核心退出：如果是核心被杀时不收托管进程，就在产品代码里修；如果是测试漏传目录，就在收尾里按进程组或按核心记下的托管进程收掉，并让收尾发现残留时测试失败。
- [ ] **Antigravity 对话进行中也显示 SessionStart hook 注入的内容。** agy 1.5.21 实测：hook 输出的 `injectSteps` 写成记录里的一步，读历史时显示（`helper/agystore/transcript.go` 的 `parseHookStep`）；ACP 的 `session/update` 里没有这一步，对话进行中不显示，要重新打开对话才看得到。这一步在回答的第一段到达之前已写进记录（量过一次），只有新会话的第一轮有（接着会话时 hook 不再跑）。做法：桥（`helper/agybridge`）在新会话第一轮收到第一段内容时读一次记录，读到就发一条 `system`/`hook_context`，没读到的在这一轮结束时再读一次；核心收到后照 `helper/conv/hookcontext.go` 的 `addHookContext` 加提示。

## 新功能与体验

- [ ] **对话菜单里加「复制会话链接」。** 同时开着几个会话、要让其中一个去找另一个时（发消息、查它做过什么），现在只能让它把会话全列一遍再挑。在对话菜单里加一项，把当前会话的指向复制到剪贴板，贴给另一个会话就能直接找到它。两种工具的会话都能读到别的会话，复制出来的内容要让两边都直接用得上，先在真实对象上核实再定：Claude Code 看另一个会话拿到什么写法能直接发消息、查记录（会话号、`ListAgents` 里的名字，还是别的）；Antigravity 的会话拿到会话号就能找到那个会话，agy 1.5.20 自带的 `conversations` 技能按 `conversationId` 取它的标题和运行状态，它的产物和记录在 `brain/<会话号>/` 下，核实时看它还需不需要别的（比如所在的项目）。内容由中枢按对话状态给（`hub/chat`），三端只管放进剪贴板：Android 聊天页「更多」菜单、桌面版顶栏对话菜单和侧栏条目的右键菜单、iOS「更多」菜单。还没有会话号的空白新对话不显示这一项。
- [ ] **协调者自己醒来输出时发消息，被撤掉的确认要有提示。** `helper/agybridge` 在轮外的流进行中收到用户消息会抢占，当时挂着的确认请求随之取消，界面上卡片直接消失。按采样定的抢占不变，补一句「这条确认已因新消息取消」。
- [ ] **成员页的「指派的指令」和状态照协同工作板的来。** 点进成员复用子代理页：「指派的指令」显示的是唤醒通知（`[swarm] new board message #2`），不是消息板上交办的那一帖；成员在等待时状态写「未完成」。指令取交办帖的正文，状态用看板上那一套（工作中、等待、已终止）。两端都有。

## 性能

- [ ] **`invoke_subagent` 完成时不整份扫父会话记录。** `helper/agystore` 取工具输出和取工具结果的图都只读尾部窗口了（`pairToolResultsInTail`），子代理完成时找它的会话号和结果的那条路（`helper/agybridge/stream.go` 调 `FindSubagentByCall`，里面的 `scanTranscriptNode`）还在整份读协调者的记录。
- [ ] **没有成员在干活时拉长协同工作板的慢轮询。** 成员被 `@` 后醒来只能靠轮询落盘发现，所以不能停；`WorkingCount` 为 0 时把间隔拉长。
- [ ] **Antigravity 工具结果的图和产物页的图不整张搬。** 工具完成时桥把落盘的图整张读进内存、转成 base64 随条目带着（单张上限 30 MB），在事件队列上读；产物页那一排图每张也是取整图再由界面缩小。实时条目改成只带位置、由界面按需取（会话记录里读出来的条目已经这样），`sessions.image` 加一个最长边参数给缩略图用。

## 工具

- [ ] **升级测试在界面上核对设备清单和设置。** `tools/phone-tests/upgrade.sh` 对设备清单、设置、置顶只核对文件，界面上只看了草稿和常用指令。补上设置页与设备页各看一眼。
- [ ] **升级测试核对本机自定义名。** 本机自定义名存在中枢的 `zeta.json`（`localName`），`tools/phone-tests/upgrade.sh` 放的测试数据里没有它，升级后也不核对。放进测试数据，在设置一项里核对它还在。
