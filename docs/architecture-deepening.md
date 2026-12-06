# 架构深化路线与定稿方案

本文档记录 Zeta 全仓架构审查沉淀出的深化候选（deepening candidates）、与 `TODO.md` 对照后的讨论优先级，以及逐项推敲后定稿的设计方案。未定稿项按梯队逐次确认范围、接缝（seam）形状、二阶效应与验收策略后写入「已定稿方案」；落地合入后按 `TODO.md` 规范销项。

## 一、架构深化候选与讨论优先级

按「解除多少条 `TODO.md` 阻塞、是否已出现真实代码分叉缺陷、是否会引发后续返工」排为四层梯队：

1. **第一梯队（主链路解锁，强先后顺序）**：`#5 → #6 → #8`
   - `TODO.md` 排队区最纠缠的 4 条状态协议项（失败回传、前后台统一推送通道、单处维护当前对话、`needs_debian` 下发）均卡在这条主链上；上游根因在 `hub/` 的五套分裂对话表（`#5`），先解 `#5` 与 `#6`，`#8` 即可先锁定主链路协议并拆清 Android 对话态镜像。
   - **避免 `core/hub/wire/` 二次返工的协同约定**：`#8` 在第一梯队优先将 `#5`/`#6` 已定型的主链路载荷（状态投影、会话、对话、草稿）固化为 `@Serializable` DTO 并拆除 6 个 `*HubBridge` 接口；尚待第三梯队修改线格式的局部载荷（`#11` 目录选择器、`#7` 主机探测、`#10` Handoff/Swarm/回答图片、`#9` 配置语义）在 `#8` 只先切到 `HubTransport` 通道，待各第三梯队项收口协议时一步完成 DTO 定型。
2. **第二梯队（已出现真实 Codex 分叉缺陷，纯 `helper/` 内可插空推进）**：`#1`、`#2`、`#14`
   - 不碰跨端协议，且均已核实出 Codex 侧真实分叉缺陷；其中 `#2` 需与 `TODO.md` 中 `agybridge` 行为取样项错开。
3. **第三梯队（为 `TODO.md` 排队项铺路的跨端收口）**：`#11 → #7 → #10 → #9`
   - `#11` 体量最小且前置远程目录选择器多处接入；`#7` 前置两步 TOFU 与本机目录保存；`#10` 协同三端图片缓存；`#9` 为中长期大项。
4. **第四梯队（独立去债与端内整理）**：`#12`、`#13`、`#3`、`#4`、`#15`
   - `#13` 依赖 `#7` 之后；`#3`、`#4` 对应 `TODO.md` 延后项；`#15` 放 `#8`、`#10` 之后收口避免改两遍。

### 候选总表

| # | 状态 | 深化候选 | 强度（依赖类别） | 核心涉及路径 | 一句话问题 | `TODO.md` 对应关系 |
|---|---|---|---|---|---|---|
| 1 | **已落地** | 收口三引擎账号槽位、中转与额度缓存为深度 `accounts` 模块 | `Strong`（`local-substitutable`） | `helper/accounts/`（合并删除 `agyacct/`、`codexacct/`）、`helper/harness.go` | `agyacct` 与 `codexacct` 逐行克隆状态机、中转与额度缓存，已在 `codexacct` 出现 4 处真实分叉缺陷且未接 `accountGate` | 已补登记至排队区 |
| 2 | **已落地** | 深化 `bridgekit` 为 `agybridge` 与 `codexbridge` 共用的协议桥接内核 | `Strong`（`ports & adapters`） | `helper/bridgekit/`、`helper/agybridge/`、`helper/codexbridge/` | 双向 JSON-RPC stdio 传输、`turnStream`、入站消息/提示骨架双份维护，`codexbridge` 漏掉进程组强杀与超时 | 直接消化排队「拆分 `agybridge/bridge.go`」并协同「合并重复测试辅助」 |
| 3 | **已落地** | 抽离 `claudestore` 并把多引擎存储、子代理与强类型历史收口到统一 `harness` 接缝 | `Strong`（`local-substitutable`） | `helper/harness.go`、`storage*.go`、`subagent.go`、`history.go`、`coreapi/system.go` | Claude 存储混在 1.2 万行根包、6 处绕缝硬编码三引擎，三家 store 经无类型 `[]map[string]any` 二次转译 | 对应延后「存储页」「`helper/` 迁 `internal/`」及排队 Codex 子代理 |
| 4 | **已落地** | 收窄 `helper/conv` 外部接缝并切断对 `agystore` 与 `hostlink` 的泄漏 | `Strong`（`in-process`） | `helper/conv/deps.go`、`conv.go`、`swarm.go`、`subagent*.go`、`helper/hostlink.go` | `conv.Deps` 膨胀到 26 个扁平回调，`conv` 反向导入 `agystore`，`hostlink.go` 为无价值 1:1 转发并多起 goroutine | 对应延后「解除核心双工具隐性二元假设」 |
| 5 | **已落地** | 收拢 `hub` 五套分裂活跃对话状态表，统一前后台寻址、并发与错误回传 | `Strong`（`in-process`） | `hub/`、`hub/mobile/`、`windows/internal/ui/chatpage/`、`app/.../core/hub/`、`ios/Zeta/Core/` | `chat`/`bg`/`opening`/`forking`/`convs` 五表分裂导致遍历漏项，`inChat` 在异步转写全局报错与同步阻塞间语义撕裂 | 直接消化排队「断线重连发消息丢失与失败回传」，并前置 `#6` / `#8` |
| 6 | **已落地** | 重构 `hub/mobile` 状态投影与增量编码，消除破坏性读接口与 7 处手工字段镜像 | `Strong`（`in-process`） | `hub/chat/conv.go`、`hub/mobile/`、`app/.../core/`、`ios/Zeta/` | `state()` 夹带破坏性消费与草稿切换副作用，大字段增量和退后台节流手工镜像 7 遍 | 直接消化排队「前后台统一推送通道」「下发 `needsDebian`」 |
| 7 | **已落地** | 收口直连密钥认证、主机探测与主连接清理，拆除 `mobile`/`androidbridge` 重复与 `Prepare*` 闭包泄漏 | `Strong`（`ports & adapters`） | `client/sshlink/`、`hub/host/`、`hub/mobile/keys.go`、`hub/androidbridge/auth.go`、`hub/hub.go` | iOS 与 Android 各写一套 `appAuth`、探测分三条路径、4 对 `Prepare*` 清理闭包横穿三层，另背负约 950 行低频 Debian 多候选私钥试探旁路 | 直接消化排队「本机目录拆开保存」，前置「两步 TOFU」并在两步 TOFU 弹窗落地时退掉 Debian 多候选试探 |
| 8 | **已落地** | 将 Android 6 个宽 `*HubBridge` 接口、三处对话镜像与手写 JSON 编解码收口到单一 `HubTransport` 接缝 | `Strong`（`ports & adapters`） | `app/.../core/HubHost.kt`、`ConversationHub.kt`、`Conversation.kt`、`core/hub/` | Kotlin 侧叠加 ~130 个透传方法、7 条执行器、4 个 `AtomicLong` epoch 与 ~2,500 行手写 JSON，迫使单测维护 `FakeCore` | 直接消化排队「单处当前对话状态」、先核实「`blankOpening`」与延后「`core/hub/` 迁 `@Serializable`」 |
| 9 | **已落地** | 按重心三层归位配置语义、本地状态与 `"core"` 透传契约（深化 `helper/claudecfg` 与 `hub/claudecfg`） | `Strong`（`ports & adapters`） | `helper/claudecfg/`、`hub/claudecfg/`、`hub/mobile/`、三端配置页 | MCP 校验、权限写串行与摘要、CLI 文案与 AgySettings 补丁在三端重复漂移，且留有 `hub/mobile/agycfg.go` 浅壳与分散超时常量 | 协同延后「默认思考强度文案」与先核实「配置读取重试」 |
| 10 | **已落地** | 将跨端聊天展示与交互领域逻辑（Swarm、接管文案、回答图片）下沉进 `hub/chat` 与远端核心 | `Strong`（`in-process`） | `helper/sessionproto/`、`hub/chat/`、`helper/` 及三端聊天/任务视图 | Swarm 告警归并与分词、别处运行接管文案、回答图片正则与回退（iOS 已漏）三端重复抄写；对话内查找与 MCP 面板查实后明确不下沉 | 协同排队「图片覆写旧图 / 产物内嵌图 / MCP 图」与报错人话 |
| 11 | **已落地** | 经 `hub/mobile` 暴露已有的 `hub/dirpicker.State`，消除 Android 与 iOS 重复目录选择器状态机 | `Strong`（`ports & adapters`） | `hub/dirpicker/`、`hub/mobile/dirs.go`、`RemoteDirPickerState.kt`、`DirPickerStore.swift` | `hub/dirpicker` 已建成且 Windows 复用，但移动端接缝只给了底层 RPC，导致双端重写 570 行状态机并已漂移 | 前置排队「`--add-dir` 与定时/通知改用远程目录选择器」 |
| 12 | **已落地** | 为 Android `PhoneTools` 引入极窄 3 接缝（后台屏句柄 / 复用 `Shell` 与时钟 / 观察端口），消除测试专用重载与真机耦合 | `Strong`（`ports & adapters`） | `app/.../phone/PhoneTools*.kt`、`AgentDisplaySlot.kt` | 8 个文件直调无障碍/虚拟屏/root 单例与硬编码 `sleep`，迫使生产代码开测试专用重载且单测需起 `FakeCore`；拒绝包装全套 Android SDK | 协同先核实「虚拟屏回退测试屏」与延后「拆出 Gradle 子模块」 |
| 13 | **已落地** | 将 `hub.Devices` 18 方法宽接口按平台能力拆为 3 个内聚端口，瘦身 `hub/host` 与 `hubtest` 假核心 | `Worth exploring`（`ports & adapters`） | `hub/hub.go`、`hub/host/`、`hub/connect.go`、`hub/hubtest/` | 宽接口混装 5 类职责导致 iOS 空实现、`hub/host` 浅转发与 ~940 行 `hubtest` 高层假核心漂移 | 协同排队「录音防漂移」与「合并重复测试辅助」，排在 `#7` 后 |
| 14 | **已落地** | 重整 `helper/claudecfg` 权限接缝、权限模式自描述与 `host.Tracker` 工具分类收口 | `Worth exploring`（`local-substitutable`） | `helper/claudecfg/`、`helper/codexbridge/modes.go`、`helper/host/tracker.go`、`helper/harnessdef/`、三端模式菜单 | `codexSpec` 误挂 `agyPermissionsView` 往 `config.toml` 写非原生权限表，Codex 硬套 Claude 5 档模式致读写分叉，`host.Tracker` 漏 Codex 工具 | 已补登记至排队区（分两步推进） |
| 15 | **已落地** | 将 Android `ChatScreen`/`SessionPane` 互斥流转态收口为密封状态值，并在 `#8`/`#10` 后整理 `chatpage` | `Worth exploring`（`in-process`） | `ChatScreen.kt`、`SessionPane.kt`、`MessageActions.kt`、`windows/.../chatpage/` | 顶层渲染函数平铺 7–9 个布尔态、20 参透传，`ChatScreen`/`SessionPane` 逼近 detekt 2,000 行上限 | 严格排在 `#8` / `#10` 之后执行，避免返工 |

---

## 二、已定稿方案

### #5 收拢 `hub` 五套分裂活跃对话状态表，统一前后台寻址、并发与错误回传

#### 1. 范围与不改边界
- **本次覆盖**：`hub/` 根包活跃对话管理（`hub.go`、`chat.go`、`open.go`、`fork.go`、`background.go`、`events.go`、`away.go`）、`hub/mobile/` 对话路由与错误出口、`windows/internal/ui/chatpage/`（19 处调用）、Android `ConversationHub.branch` / `HubConversationBridge.kt` 并发通道与锁收口、iOS `AppModel.swift`、`Models.swift`、`ComposerModels.swift` 与 `ComposerView.swift`。
- **本次明确不动**：
  - 不改 `helper/` 协议，暂不引入 `client_msg_id` 幂等键（原因见第 4 节实证边界）；
  - 不顺手重写 `hub/mobile/delta.go` 的大字段增量镜像与破坏性 `state()`（留给 `#6`）；
  - 不一次性拆除 Android 6 个宽 `*HubBridge` 接口与约 2,500 行手写 JSON（留给 `#8`）。

#### 2. 现状根因与不改代价
- `Hub` 用 5 套结构管理同一批活跃对话：`h.chat`（前台槽）、`h.bg`（后台表）、`h.opening`（在途打开）、`h.forking`（在途分支）、`h.convs`（另加 `metaMu` 的旁表），`Chat`、`BackgroundSession`、`convMeta` 各自复制了一份元数据。
- 遍历全量活跃对话的逻辑四处漏项（`SetPhoneConfig`、`syncConvAway` 漏在途请求，`WaitChatReady` 只支持前台，`reopen` 与 `reopenBackground` 写两遍）。
- `hub/mobile/routes.go` 中同一条 `inChat` 路由按是否带 `conv_id` 呈现两种完全不同的语义：无 `conv_id` 时走 `runChatRoute` 入队即返回 `{ok: true}` 并把失败塞进全局 `c.problem`（`chat.failed`），导致 Android 已实现的 `Conversation.send` `onFailed` 回填逻辑拿不到错误；带 `conv_id` 时则同步阻塞且不等打开就绪。
- 若绕开 `#5` 直接修 `TODO.md` 中排队区「断线重连失败回传 / 前后台统一推送通道 / 单处维护当前对话」三条，只会在五套表和双通道之上继续叠补丁，无法拆除下游 Android 侧围绕隐式前台与乱序快照堆出的 4 个 `AtomicLong` epoch 与文本去重。

#### 3. 定稿架构形状

1. **`hub/` 单一深度模块 `convTable`（活跃对话注册表）**
   - 以稳定 `convID` 为主键，统一保存所有活跃对话的生命周期状态、元数据（`Backend`、`Session`、`Key`、`Unattended`、`Handoff`、`Problem`、`CwdProblem`）、就绪等待者队列与 `*chat.Conversation`。
   - **视图焦点与保活策略显式解耦**：
     - `foregroundID` 仅表示聊天窗格当前看着哪条对话；
     - `keepAlive`（显式保活标记，定时任务、通知触发等后台托管对话置为真）独立控制离焦后的生命周期。普通对话离焦时按「忙时停放、闲时释放」处理；带 `keepAlive` 的对话即使被切进前台查看，切出后仍保留后台追踪直到结束或显式 `Leave`。
   - **消除 `fork` 抢先占位状态机，保留焦点代次防抢切与防泄漏**：`fork` 改为等待远端 `conv.fork` 成功后再切焦点，失败直接留在原对话向调用方返错——整套 `h.forking` / `forkingConv` / `detachChatForking` 抢先占位代码直接删除；同时为在途 `fork` 记录源 `convID` 与焦点代次，若等待期间用户切至其他对话或源对话断开/释放，则作废本次 `fork`（远端返回后立即执行 `conv.close` 释放孤立分支，绝不抢切当前 `foregroundID`）。
   - **收窄 `Hub` interface**：打开与分支入口统一返回稳定 `convID`；查询、等待与执行统一按 `convID` 寻址（`Conv`、`WaitReady`、`RunOnConv`、`RunOnConvThen`、`Focus`、`Leave`）；删除 `Chat()`、`RunChat`、`RunChatThen`、`WaitChatReady`、`BackgroundSend`/`BackgroundStop`/`BackgroundReplyPrompt`。全量遍历操作（`SetPhoneConfig`、`syncConvAway`、`connInUse`、重连恢复、删设备清理）全部只扫这一张表。

2. **统一 `hub/mobile` 路由与彻底废除全局 `c.problem`（`chat.failed`）**
   - 全部 `inChat` 路由（含 `earlier`）、`convBlocking` 路由（`chat.take_recalled`、`chat.artifact_read`、`chat.mcp_*`）、依赖当前对话的 `blocking` 路由（`codechanges`、`elicit`、`swarm.earlier`）和 `reading` 路由（`swarm`、`taskoutput`、`subagent`），以及 `fork`、`composer.send`、`composer.take_recalled` 统一走同一个按 `conv_id`（空则解析为 `foregroundID`）查找并等待就绪的公共入口，并等待执行结果直接回传错误。
   - **彻底废除全局 `c.problem` / `chat.failed` 并守住 `putBack` 归属**（消除双报与多会话并发下后台错误串台污染前台的问题）：`composer.send` / `composer.take_recalled` 回调中显式校验 `m.conv == conv`——仍在原对话时按原样 `putBack` 并返错，等待期间已切走对话则回写原对话 `DraftBook` 草稿键或忽略，绝不把旧对话文本/附件写入新对话输入框；`fork` 失败直接作为 RPC 错误回传调用方。
   - **收敛冗余 `bg.*` 路由**：删除 `bg.stop`、`bg.reply_prompt`、`bg.send`（`chat.send` 接受可选 `unattended`；收到非空 `unattended` 时须在同一 `convTable` 更新中将该对话置为 `keepAlive = true` 并更新 `unattended` 元数据，等价继承原 `BackgroundSend` 防闲置回收语义），仅保留具备独立语义的 `bg.open_and_send`、`bg.leave`；`bg.watch` 与已无生产调用方的 `bg.list` 在 `#5` 原样暂留（不做新通道重构），留待 `#6` 统一推送后整套删除。

3. **超时与防重边界**
   - Go 中枢用单一共享 `context`（总预算 30s）覆盖「`WaitReady` + 执行」，Android 单次 RPC 通道超时升至 45s（保证不出现管道先于中枢超时）。
   - 在 `Hub` 主循环内把「总预算超时 / 取消」与「启动执行 `do(ctx, conv)`」严格原子互斥——杜绝慢开或断线重连超时后晚发消息。
   - **暂不引入 `client_msg_id` 的实证依据**：经核查，`conv.send` 加内存去重窗口无法覆盖空白新对话首轮丢 `key` 与核心交班/重启，且需处理 `helper/conv` 起进程失败 / `unopened` / `!` 命令退回 `recalled` 时的去重摘除，以及三端输入框 `putBack` 合并新字时的 ID 失效状态机。收益边界与三端输入框改造成本不成比例，留待后续真遇到网络黑洞重发时再按协议加法补充。

4. **三端同步适配**
   - **Windows**：`windows/internal/ui/chatpage/` 的 19 处调用改写为显式持有并传入 `convID`，以 `RunOnConvThen(convID, ...)`（核对 `convID` 一致性）替代旧的 `h.chat == c` 指针比对防异步回调串页。
   - **Android（贴合多 Agent、多会话并发定位）**：`ZetaHubClient.call` 底层已按 `id` 多路复用并发，拆除 `HubConversationBridge` 单一全局 `rpcExecutor` 瓶颈，拆为三类通道：
     1. **单线有序控制通道**：`open`、`new`、`close`（Go 侧瞬时返回 `conv_id`，零阻塞，保护焦点切换顺序；`bg.watch` 留待 `#6` 删除，不在本步迁移）；
     2. **按 `convId` 分桶的有序写通道**：`chat.send`、`rewrite`、`regenerate`、`drop`、`restorecode`、`fork`（跨会话完全并发、同会话严格保序；`fork` 改为阻塞等待远端成功后再切焦点，放进源 `convId` 写桶或独立异步阻塞调用，避免阻塞跨对话 `open`/`new`/`close`）；
     3. **紧急交互直通通道**：`interrupt`、`steer`、`answer`、`elicit`、`chat.end`（绝不被同会话的慢发送卡住）；
     - 同步调整 `ConversationHub.branch` 与 `ConversationHubBridge.fork` 签名，显式传入源对话 `convId` 并推迟 `replaceCurrent(child)` 至远端 `fork` 成功返回新 `conv_id`，避免失败时将 `hub.current` 卡在无 ID 占位对象；将 `idByConv`、`pendingOpenIds`、`nextOpenSeq` 统一收进 `mapLock` 消除并发数据竞争。
   - **iOS（严控无本地 Swift 编译器下的修改面）**：改动收口在 4 个核心/输入文件——`AppModel.swift` 保留现有 `perform` 签名（避免盲改 82 处 SwiftUI 视图调用点），内部对非紧急 `inChat` 命令按 `conv_id` 串行排队、`interrupt`/`answer` 直通，并在出错时回 `@MainActor` 设置 `alert`；同步在 `Models.swift` 移除 `ChatState.failed` 并清理 `AppModel.swift` 对 `next.chat?.failed` 的读取；`ComposerModels.swift` 与 `ComposerView.swift` 同步改造 `composer.send` 为异步 `Task`（发起即递增 `rev`/清空输入栏并做在途防重，失败再回填），合入前过 `SwiftLint --strict`。

#### 4. 二阶效应与测试替换策略
- **测试替换（Replace, don't layer）**：
  - 在 `convTable` 与 `hub/mobile` 新 **interface** 上建立行为测试，重点覆盖：并发打开合并、前后台切焦点的 `keepAlive` 保留与普通对话离焦回收、`WaitReady` 超时与执行启动的原子互斥、`fork` 失败回传且原对话不动、多会话并发下 `interrupt`/`answer` 不被 `send` 阻塞、以及全量遍历不再遗漏在途对话。
  - 删除围绕 `c.problem`、`bg.send`/`bg.stop`/`bg.reply_prompt`、`reopenBackground` 与 `forkingConv` 的旧测试；同步更新 `hub/mobile/testdata/state_*.json` 与 Android `HubStateFixturesTest` 移除 `chat.failed`。
- **与 `TODO.md` 的销项与解锁关系**：
  - 落地合入后直接销掉 `TODO.md` 排队区「断线重连时发的消息被拒后丢掉，聊天操作的失败无法回传给调用方」；
  - 同步扫清排队区「聊天窗格对话与已订阅的后台对话统一走同一条推送通道」（`#6`）、「手机版对『聊天窗格当前是哪个对话』只保留一处状态维护」（`#8`）、「由中枢状态统一下发是否依赖 Debian 的标记」（`#6` / `#8`）以及先核实区「`new` 缺对话 ID 时 `blankOpening` 不复位」的上游阻塞。

---

### #6 重构 `hub/mobile` 状态投影与增量编码，消除破坏性读接口与 7 处手工字段镜像

#### 1. 范围与不改边界
- **本次覆盖**：`hub/chat/conv.go`、`hub/mobile/`（`state.go`、`delta.go`、`mobile.go`、`sessions.go`、`composer.go`、`harnesses.go`，删除 `watchconv.go`）、`windows/internal/ui/chatpage/chat.go` 的 `c.Conv.Take()` 调用（全仓唯一非 `mobile` 的 `Take()` 调用）、Android `HubChatDecoder.kt` / `HubConversationBridge.kt` / `Conversation.kt` / `ConversationHub.kt`、iOS `Models.swift` / `AppModel.swift`、增量合并器及全仓 `CoreState.chat` 访问点（含 `ios/ZetaTests/CoreTests.swift`）。
- **本次明确不动**：
  - 不拆除 Android 6 个宽 `*HubBridge` 接口与约 2,500 行手写 JSON（留给紧随其后的 `#8`）；
  - 100% 守住既有流式性能与省电成果（流式 `ItemsChange.Append`、9 大字段省略、退后台远端 2 秒节流与中枢非关键唤醒抑制）。

#### 2. 现状根因与不改代价
- `hub/chat.Conversation` 仅暴露破坏性 `Take()`/`TakeAll()` 与无语义盲通知 `notify func()`，迫使 `hub/mobile` 每次流式更新都重拼整份 `Chat`，再靠 `delta.go` 的 6 份 9 字段手工镜像 + `reflect.DeepEqual` 算省略，并靠 `mobile.go` 的第 7 份 18 字段 `awaySummary` 轮询猜测退后台是否唤醒。
- 标为只读的 `state()` 实际夹带 4 类写副作用：`Take()` 消费游标、`c.comp().sync()` 切草稿存盘、`c.forgetRemovedHarnesses()` 改 map、以及 `c.side()` 清空瞬态槽位。
- 前后台分走 `chat` 与 `background` 双通道，切入切出强制 `TakeAll()` 重推、`bg.watch` 失败不重试，Android 被迫用 `withFinalAnswer` 文本去重导致连答两轮相同文字漏显示。

#### 3. 定稿架构形状

1. **源头非破坏性游标与全局单调变更序号（`hub/chat.Conversation` + `hub/mobile`）**
   - 将破坏性 `Take()`/`TakeAll()` 替换为基于单调 `itemSeq` 的**非破坏性有界条目变更日志**（保留连续 `Append` 合并；消费者游标落后超出窗口或 `resync` 时自动回退 `Full: true` 完整副本）；Windows `chatpage/chat.go` 改为持本地 `itemSeq` 游标读取。
   - 在 `hub/chat.Conversation` 源头按补丁块维护单调版本号（`coreRev`、`commandsRev`、`usageRev`、`tasksRev`、`todosRev`、`artifactsRev`、`swarmRev`、`promptsRev`、`queuedRev`），并将退后台唤醒源头按真实事件拆为三个正交版本号：`applyState` 与 `applyTurn`（`TurnFinished` / `clearBusy`）共同维护的 `stateUrgentRev`、`applyItems` 产出的 `itemsStructRev`（仅非纯 `Append` 的条目增删与工具步骤状态变化递增，纯流式字追加只推 `itemSeq`）以及连接状态 `connectedRev`。
   - **消除 `Core.seq` 与 `itemSeq` 异步竞态、下沉真实写点变更号**：
     - 各顶层块（`devices`、`sessions`、`modelLists`、`accounts`、iOS 草稿、`side`）与每个对话分块的 `changedAtSeq` 下沉到 `hub.Hub` 与 `hub/mobile` 的真实写点维护（不靠 `Core.loop` 从无语义 `h.post` 闭包事后猜测），并为 `removed_conv_ids` 建立带最小保留序号的有界墓碑日志（`since` 落后于保留下限时自动回退 `Full: true`）；
     - 因 `Conversation.apply` 在 `hostlink` 读 goroutine 异步推进 `itemSeq`，`state.delta` 在 `conv.mu` 锁内把快照/增量切片锚定到同一 `itemSeq` 上界并将每条对话已交付的 `itemSeq` 游标随应答下发、由客户端回传（或将该读取时刻的 `itemSeq` 水位原子绑进返回 `Seq`），杜绝 `state.delta` 重复下发同一条 `ItemsChange.Append` 导致流式文字重复拼接；
     - 彻底删除单消费方可变的 `c.baseline`、`c.resynced` 以及与 `state.delta(since=0)` 重叠的 `state.snapshot`（及旧全量 `state` 路由），Android 与 iOS 统一走带游标的 `state.delta`（首次或 `resync` 传 `0`），避免 iOS 50ms 流式刷新时整份重编全部活跃对话的慢变字段。
   - `hub/chat.Conversation` 的 `Turns` 与 `hub/mobile` 的 `Side` 瞬态事件（`Alerts`、`Failed`、`DraftsForgotten`）纳入同构的单调序号有界缓冲，由消费者按游标切片交付，使状态读取接口真正成为无状态纯只读游标读。
   - 将 `forgetRemovedHarnesses()` 移至删设备回调；将 `c.comp().sync()` 移出读路径，仅在焦点切换、`conv_rekey` 与草稿编辑时触发；`UIDrafts == true` 时不再误触发 iOS `composer.rowDraft` 懒打开 `zeta_drafts.json`。

2. **全端统一 `conversations` 单通道与退后台省电闸门（`hub/mobile`）**
   - 全端协议（`State` 与 `StateDelta`）统一取消 `chat` 与 `background` 双轨，改为 `foreground_conv_id` + 按 `conv_id` 索引的 `conversations`（增量另带 `removed_conv_ids` 保证集合移除自洽闭环）。
   - 用全局 `changedAtSeq` 与统一 `OptionalField` 语义，彻底删除 `delta.go` 的 6 份 9 字段手工镜像、`Chat.MarshalJSON` 遮蔽结构、`reflect.DeepEqual` 以及 `mobile.go` 的 18 字段手工拷贝结构 `awaySummary` / `backgroundAwayDigest`。
   - 彻底删除 `hub/mobile/watchconv.go`、`bg.watch` 与无生产调用方的 `bg.list` 路由、Android `liveWatchers`/`sentLiveWatch`/`scheduleLiveWatchSync` 与 `Conversation.kt` 的 `withFinalAnswer` 文本去重（`EventTurnFinished` 保留 `answer` 给定时任务通知与结果卡，不再向条目列表拼假条目）。
   - 为守住退后台省电底线，在 `away` 状态中携带极简 `watching` 布尔（悬浮胶囊或数字助理面板展开看流式时为真）驱动 `hub.SetBackgroundWatching(bool)`：退后台无人观看时，远端 2 秒节流照旧，中枢保留极薄聚合唤醒判定——仅在任一活跃对话的 `(stateUrgentRev, itemsStructRev, connectedRev)` 或 `Hub`/`Side` 级变更（`opening`/`handoff`/`problem`/`alerts`/`accountsSeq`）递增时放行唤醒，纯流式字追加静默留在有界日志中不唤醒 Android；切回前台或展开胶囊时按游标一次拉齐。
   - `Device` 投影新增 `needs_debian`（直接销掉 `TODO.md` 排队区「由中枢状态统一下发是否依赖 Debian 的标记」）：Android `needsDebian(backend)` 优先读中枢下发字段，仅在首份设备快照到达前保守按 `backend == Backends.LOCAL` 兜底，并删去多余的 `local.drop_conversations` 调用。
   - 拆清 `hub/mobile/composer.go`：拆为双端共用的无状态控制投影与仅在 `!uiDrafts` 时挂载的独立 iOS 草稿状态机，消灭 `if m.core.uiDrafts` 半屏蔽分支。

3. **三端同步承接**
   - **Android**：全量 `#5` `convTable` 活跃对话统一走 `conversations` 投影；`applyOnMain` 遇到本地尚未建句柄的活跃 `conv_id`（如后台自动接回 `openRunning`）时直接按快照懒建登记，消除抢建竞态。
   - **iOS**：`CoreState` 直接解码 `foreground_conv_id` + `conversations`（不留 `var chat` 计算属性），在 `Models.swift` / `AppModel.swift` 补齐 `StateDelta` 解码与 `applyDelta` 增量合并器（维护 `lastSeq`/每对话游标、处理 `full`、省略字段保持与 `removed_conv_ids`），同步更新全仓 `CoreState.chat` 访问点（12 个文件，含 `ios/ZetaTests/CoreTests.swift`），合入前过 `SwiftLint --strict`，编译与装机等维护者发起。
   - **Windows**：仅 `windows/internal/ui/chatpage/chat.go` 切为游标读。

#### 4. 二阶效应与测试替换策略
- **测试替换**：在投影模块与 `hub/chat.Conversation` 新 **interface** 上验证连续读幂等性、游标断层自动回退 `Full`、9 大字段跨源 `changedAtSeq`（含 `modelLists`/`accounts` 刷新不漏推）、`(stateUrgentRev, itemsStructRev, connectedRev)` + `Hub`/`Side` 退后台唤醒抑制与切回拉齐、全量快照与连续增量等价性；删除围绕 `bg.watch`、`bg.list`、`state.snapshot`、`withFinalAnswer`、`forgetShown` 与 `awaySummary` 的旧测试，同步更新 `hub/mobile/testdata/state_*.json` 与 Android `HubStateFixturesTest`。
- **与 `TODO.md` 的销项关系**：落地后直接销掉排队区「聊天窗格对话与已订阅的后台对话统一走同一条推送通道」与「由中枢状态统一下发是否依赖 Debian 的标记」，为 `#8` 清零全部协议前置障碍。

---

### #8 将 Android 6 个宽 `Hub*Bridge`、三处对话镜像与手写 JSON 编解码收口到单一 `HubTransport` 接缝

#### 1. 范围与不改边界
- **本次覆盖**：`app/.../core/hub/`（15 文件、约 7,570 行：6 个宽 `*HubBridge` 接口 ~130 方法、5 套 `Hub*Bridge` 桥接实现、7 条单线程执行器、9 个共 ~2,500 行手写 `JsonObject` 编解码器）、`HubHost.kt`（含跨桥 `flushPendingWrites` 屏障）、`ConversationHub.kt`（约 1,700 行）、`Conversation.kt`（约 1,175 行，含 4 个 `AtomicLong` epoch）、以及依赖 `FakeCore`/`Fake*Bridge` 的 62 个测试文件。
- **本次明确不动**：不改 Go 中枢协议（完全消费 `#5` + `#6` 定型协议）；不动 `phone/`（`#12`）、`ui/chat`/`ui/pane` 渲染层状态收口（`#15`），也不改 `ClaudeConfigCore` 内部的 `config.*` 方法签名与解析语义（留给 `#9`，本项仅将其底层 `callCore` 接线从 `ConfigHubBridge`/`ConversationHub` 切至 `HubTransport`、单测同步从 `FakeCore` 切至 `InMemoryHubTransport`）。

#### 2. 现状根因与不改代价
- 跨进程 **seam** 切在 6 个宽领域 `*HubBridge` **interface**（~130 透传方法）之上，导致 5 个 `Hub*Bridge` 桥接重复实现生命周期样板、7 条单线程执行器被迫靠 `HubHost` 手工 `flushPendingWrites` 拼顺序屏障、三处镜像状态堆出 4 个 `AtomicLong` epoch，且 `core/hub/` 启用了 `kotlin.serialization` 却 0 处使用 `@Serializable`。
- `ConversationHub` 把对话管理、设备与设置缓存、Android 平台能力全揉在一处，成为 `LocalHub.current` 全局依赖黑洞。
- 测试侧被迫维护 758 行 `FakeCore` 与多个 `Fake*Bridge` 重演假协议，62 个单测绕过真实桥接与解码逻辑。

#### 3. 定稿架构形状

1. **单一窄 `HubTransport` 接缝与 `@Serializable` 协议层**
   - 将唯一 **seam** 下沉到 `ZetaHubClient` 边缘，定义极窄的 `HubTransport` **port**（同步/异步 `call`、`requestSnapshot`、订阅 `delta`/`event`/生命周期）；生产 **adapter** 驱动 `libzeta_hub.so`，测试 **adapter** 为内存 `InMemoryHubTransport`。
   - 在 `core/hub/wire/` 用 `kotlinx.serialization`（`@Serializable` + 统一 `OptionalField` 补丁语义）取代手写编解码器与双份漂移的 `LocalEnvSpec`/`SharedFolderSpec`；优先固化 `#5`/`#6` 已定型的主链路 DTO（状态、会话、对话、草稿），尚待第三梯队修改线格式的局部载荷（`#11` 目录选择器、`#7` 探测、`#10` Handoff/Swarm/回答图片、`#9` 配置）先切通道不重复建模，待对应项收口协议时一步完成 DTO 替换；合入前核对 `proguard-rules.pro` 伴生对象规则并跑 `ZETA_R8=1` smoke 检查。

2. **合并桥接与「里面合着算、屏幕分开刷」的省电状态发布**
   - 合并 5 个 `Hub*Bridge` 实现类；将设置修改、会话列表写操作与焦点控制收口到同一条有序控制写队列（配合 `#5` 已拆出的多会话并发通道），彻底删除 `HubHost.kt` 的手工 `flushPendingWrites` 跨桥屏障。
   - 对话层建立单一有序不可变归约器（彻底消灭 `activeChatTarget`、`blankOpening` 与 4 个 `AtomicLong` epoch）；对外发布给界面时，在 `Conversation` 句柄上按字段比对写入独立的细粒度 `mutableStateOf`——**后台合着算保证不乱序、屏幕分开刷保证流式出字只重组消息列表**，靠机制守住流畅度与省电。

3. **彻底拆散 `ConversationHub`（不留浅总门面）**
   - 按第一性原理将 `ConversationHub` 拆为各自内聚的独立深度模块：**对话管理**、**设备与设置缓存**（统一单一写代次与类型化备份导入，消除 3 套防旧机制与无类型 `Map<String, Any?>`）、以及 **Android 平台协调**（Debian、手机工具、超级岛、定时任务）。
   - 不保留 `ConversationHub` 浅透传总门面，只在应用启动处装配，各界面和后台任务按需取用真正依赖的模块（堵住 `LocalHub.current` 跨缝依赖，同步为后续拆分 Gradle 子模块与 `#15` 界面收口理顺依赖方向）。

4. **分 3 步独立可合入推进（覆盖 62 个测试文件）**
   - **第 1 步**：落地 `core/hub/wire/` 主链路 `@Serializable` 协议模块与窄 `HubTransport` **seam**（保留过渡适配层，保证现有 62 个测试全绿）；
   - **第 2 步**：合并 5 个 `Hub*Bridge` 并拆出独立对话模块与设备设置模块，拆掉 4 个 `AtomicLong` epoch 与 `flushPendingWrites` 跨桥屏障；
   - **第 3 步**：拆散 `ConversationHub` 总门面并按需接入 30+ 界面与后台调用点（含 `ClaudeConfigCore` 底层 `callCore` 接线），分批将 62 个测试迁向 `InMemoryHubTransport`，删除 `FakeCore` 与全部 6 个宽 `*HubBridge` interface。

#### 4. 二阶效应与测试替换策略
- **测试替换（Replace, don't layer）**：撤掉 758 行 `FakeCore` 及 `Fake*Bridge` 协议模拟器，让 `core/`、`schedule/`、`ui/` 测试直接穿过真实投影与 `@Serializable` 解码层，在纯 JVM 上确定性验证乱序事件、增量合并、断连恢复与主机删除联动；设置页等单测不再需要挂载假 Debian 与假手机工具。
- **与 `TODO.md` 的销项关系**：落地后直接销掉排队区「手机版对『聊天窗格当前是哪个对话』只保留一处状态维护」、先核实区「`new` 缺对话 ID 时 `blankOpening` 不复位」与延后区「Android 端 `core/hub/` 手写 JSON 解码迁向 `kotlinx-serialization`」，并直接为延后区「拆出 Gradle 内部子模块」与 `#15` 扫清上层依赖。

---

### #1 收口三引擎账号槽位、中转与额度缓存为深度 `accounts` 模块

#### 1. 范围与不改边界
- **本次覆盖**：`helper/accounts/`、`helper/agyacct/`（1,881 行，重构后删除）、`helper/codexacct/`（1,874 行，重构后删除）、`helper/harness.go` 及全仓 5 个非测试调用方（`helper/codexbridge/bridge.go`、`helper/env.go`、`helper/desk.go`、`helper/main.go`、`helper/harness.go`）。
- **本次明确不动**：
  - 不改造 `cmd/claude-switch/claudeswitch` 底层实现：经源码核查，`scripts/check.sh` 禁止 `cmd/claude-switch` 导入 `helper/`、`cmd/claude-switch/go-deps-allowlist.txt` 要求纯标准库零三方依赖，且 `claudeswitch` 采用无副本剪贴式冷切换、两文件字段级拆分、Claude 目录锁、`pending.json` 崩溃现场与 `--settings` 非账号目标，与 `agy`/`codex` 的单文件 0600 副本槽位 + SHA-256 指纹 + `flock` + 环境变量中转在底层机制上不同构，强合属伪抽象；
  - 不改登录交互协议，各引擎专属登录流（`login.go`）保留在对应薄子包内，与 `TODO.md` 排队区 Codex `--device-auth` 登录互不干扰；
  - 不改变老主机任何现有磁盘目录名、文件名与 `state.json` 字段格式（`~/.local/state/zeta-agy-accounts/`、`~/.local/state/zeta-codex-accounts/`、`~/.cache/zeta-quota/{agy,codex}*.json` 100% 兼容，升级零迁移、零丢号）。

#### 2. 现状根因与不改代价
- `agyacct` 与 `codexacct` 逐行克隆了同一套文件槽位状态机、文件锁、中转 CRUD 与双槽额度缓存，已在 `codexacct` 产生 4 处真实分叉缺陷与 1 处安全缺口：
  1. `codexacct/relays.go` 校验错误残留 `locales.Err("errAgyRelayName")`；
  2. `codexacct/relays.go` 的 `loadRelays` 漏填 `HasKey` 与 `KeyEditable: true`；
  3. `codexacct/relays.go` 未过滤保留名 `codex`；
  4. `codexacct/accounts.go` 的 `List` 与换号前缺少活跃进程冲突检测（`Blocker`），运行中换号可能撕裂 `~/.codex/auth.json`；
  5. `agyacct` 与 `codexacct` 均未接入 `e.accountGate`，核心退出或交班时不会等待正在落盘的换号完成。
- `helper/harness.go` 另行维护三份重复的 `AccountHost` / `quotaBackend` / `claudecfg.RelayOps` 包装与 `toConfigCatalog` 转换。

#### 3. 定稿架构形状

1. **账号域统一收归 `helper/accounts/` 子树**
   - 删除 `helper/agyacct` 与 `helper/codexacct` 两个顶层包，全仓仅 5 个非测试文件更新 import，依赖图保持单向无环：
     - `helper/accounts`：三引擎共享类型、统一对外门面、并发闸门 `Gate`、进程冲突 `Blocker` 与 Claude 适配（继续委托零依赖的独立包 `cmd/claude-switch/claudeswitch`）；
     - `helper/accounts/slotstore`：Agy 与 Codex 共用的深度文件槽位内核，集中实现文件槽位状态机、SHA-256 指纹反认与续期同步、`flock` 状态锁、`Gate` 接入、中转 CRUD 与校验、双槽额度缓存与槽位迁移、以及标准的活跃进程扫描与 `Blocker` 阻断；
     - `helper/accounts/agy` 与 `helper/accounts/codex`：两个薄引擎适配子包，仅保留各自真正的引擎差异——活跃凭据路径与有效性校验、中转/切换时的配置文件钩子与环境变量名、活跃进程扫描器、登录流（`login.go`）、上游模型与额度抓取。
2. **收窄 `helper/harness.go` 装配胶水并消除重复模型目录类型**
   - 将在 `helper/accounts`、`helper/claudecfg`、`helper/coreapi` 存在三份同构定义的 `RelayModel`、`ModelCatalog` 统一收归 `helper/sessionproto`（各包直接引用或做类型别名），彻底删掉 `helper/harness.go` 中三份重复的 `toConfigCatalog` 转换，合并重复 `relayOps` 经单一装配工厂对接 `core.Mux` 与 `claudecfg`。
3. **一次性清零 4 处 Codex 缺陷与 `Gate` 缺口**
   - 统一保留名校验、报错文案键名参数化、`HasKey`/`KeyEditable` 填充，并在 `slotstore` 中为 Codex 补齐基于托管目录与占用扫描的活跃进程检测与 `Blocker` 阻断；三家全部接入 `e.accountGate`。

#### 4. 二阶效应与测试替换策略
- **测试替换（Replace, don't layer）**：在 `helper/accounts/slotstore` 与统一账号 **interface** 上基于临时 `HOME` 编写一套共享契约测试，覆盖全部槽位切换、指纹同步、保留名校验、中转密钥读写、双槽额度迁移、`Gate` 并发保护与 `Blocker` 阻断；删除两包中逐行重复的状态机单测，薄子包仅保留各自凭据格式、配置钩子与上游解析的针对性测试。
- **长期杠杆**：后续接入新引擎的账号、中转与额度管理时只需实现极薄的差异适配器，并自动获得完整状态机、锁、`Gate` 与进程冲突保护；同时 `TODO.md` 先核实「切换 Antigravity 账号后核对 `agy` 缓存」可直接落入 `agy` 适配器的切换钩子。

---

### #2 深化 `bridgekit` 为 `agybridge` 与 `codexbridge` 共用的协议桥接内核

#### 1. 范围与不改边界
- **本次覆盖**：`helper/bridgekit/`（778 行）、`helper/agybridge/`（5,114 行，含顺势按职责拆分瘦身后的 `bridge.go`）、`helper/codexbridge/`（3,076 行，含补齐进程组优雅强杀与控制 RPC 超时）。
- **本次明确不动**：
  - 不强行抽象两桥本质不同的**轮次执行与打断模型**（ACP 的 `session/prompt` 同步阻塞到整轮结束并支持并发抢占插话；Codex `app-server` 的 `turn/start` 立即返回并靠异步 `turn/completed` 收尾）；
  - 不搬动两桥各自的协议翻译与专属补全（`agybridge` 的 `subagent_tasks`、`toolmedia`、`swarm`、`compactwindow`；`codexbridge` 的 `item/*`、`loadModels`、`modes`，其中 `modes` 交由 `#14` 归入 `harnessdef`）；
  - 动手时与 `TODO.md` 排队区「Antigravity 对话进行中也实时显示 SessionStart hook 注入的内容」及先核实区 `agybridge` 取样项错开顺序，避免合并冲突。

#### 2. 现状根因与不改代价
- `bridgekit` 仅收了队列、输出器与参数解析，4 块完全同构的核心基础设施仍在 `agybridge` 与 `codexbridge` 中双份维护，并已在 `codexbridge/rpc.go` 造成真实缺陷漂移：缺少 `Setpgid: true` 进程组隔离、优雅停机 `SIGTERM`→等待→`SIGKILL`、`closeOnce`/`closedCh` 与 RPC 超时/迟到应答回收。
- 两包测试区各自堆叠了 14 份手工假子进程脚本，难以确定性覆盖超时与迟到回收；若直接按 `TODO.md` 排队区机械拆分约 1,900 行的 `agybridge/bridge.go`，后续深化 `bridgekit` 时还得二次搬迁。

#### 3. 定稿架构形状

1. **`bridgekit` 深化吸收 4 块 100% 同构内核**
   - **双向 JSON-RPC stdio 传输**：合并 `agybridge/acp.go` 与 `codexbridge/rpc.go`，通过可选开关兼容发包是否携带 `"jsonrpc":"2.0"`；内置 `Setpgid` 进程组强杀、`closeOnce`/`closedCh`、调用超时与 `lateHandlers` 迟到应答清理，并暴露内存管道构造 `NewClient(stdin, stdout)` 供纯进程内测试。
   - **`TurnStream` 块帧合成器 + 复用 `transcript` 差分算法**：合并两份 `stream.go` 的消息分片 ID、块起止、`thinking`/`text` 增量缓冲与工具块合成；`agybridge/diff.go` 直接复用 `helper/transcript/diff.go` 既有的 `SplitDiffLines`、`DiffLines` 与 `GroupDiffLines`（不在 `bridgekit` 再造第二套 Myers 算法，同时在 `agybridge` 保留原有 `len(oldLines)+len(newLines) > 2000` 返回 `nil` 的前置截断阈值，防止落入 `transcript.DiffMaxLines = 100_000` 放大 stdio 载荷），仅共享轻量的 `PatchHunk` 序列化与 `structuredPatch` 包装；同时将 `helper/media.go`（`package main`）的图片扩展名/MIME 表迁入 `helper/sessionproto`，删掉 `codexbridge/diff.go` 重复的 `imageMimeByExt` 改用该共享表。
   - **标准 stream-json 入站协议与运行时骨架**：合并双队列调度（`events`/`configRPC`）、`readStdin`/`handleInboundLine`/`handleControlResponse`（MCP 与 prompt 分流）、入站用户消息解析（`parseInboundUserContent`、旁注 `contextNotes`、排队与按 `uuid` 撤回、`!` 命令）、`controlContextUsage`、待确认提示快照（`pendingPermissionSnapshot`）与退出协调。
2. **两桥退化为清晰协议适配层并完成收尾**
   - `agybridge` 与 `codexbridge` 仅保留各自的后端会话生命周期（`ensureSession` vs `ensureThread`）、轮次执行与打断状态机及事件翻译。
   - 为 `codexbridge` 的关键控制 RPC（`initialize`、`thread/start`、`thread/resume`、`turn/interrupt` 等）统一启用 `bridgekit` 调用超时与进程组优雅强杀。
   - 瘦身后顺势将 `helper/agybridge/bridge.go` 按职责拆分为 2–3 个同包小文件，一步销掉 `TODO.md` 排队区对应拆分条目。

#### 4. 二阶效应与测试替换策略
- **测试替换（Replace, don't layer）**：在 `bridgekit` 内存管道 **interface** 上一次性覆盖 RPC 超时、迟到应答清理、进程组强杀、入站排队撤回、待确认提示快照与 `TurnStream` 帧合成；同步删减两桥重复的假子进程脚本（直接协同 `TODO.md`「合并各处重复的测试辅助代码」中点名的 12 份重复假 `agy` 脚本）。
- **与 `TODO.md` 的销项关系**：落地后直接销掉排队区「按职责拆分 `helper/agybridge/bridge.go`」，并大幅降低未来接入新 stdio JSON-RPC Agent 桥的成本。

---

### #14 重整 `helper/claudecfg` 权限接缝、权限模式自描述与 `host.Tracker` 工具分类收口

#### 1. 范围与不改边界
- **本次覆盖（分两步独立可合入）**：
  - **第 1 步（纯 Go `helper/` 内）**：`helper/claudecfg/`（`harness.go`、`agyperm.go`、`codex.go` 等）、`helper/host/tracker.go`、`helper/harnessdef/`、`helper/conv/` 的共享流生命周期帧解析；
  - **第 2 步（跨端协议与模式菜单）**：`helper/sessionproto/` 与 `helper/harnessdef/info.go`（`PermissionModes` 结构化自描述）、`helper/codexbridge/modes.go`、`helper/claudecfg/codex.go`、`hub/chat/permissions.go`、Android / Windows / iOS 权限模式菜单与风险提示。
- **本次明确不动**：不把不同 Agent 的权限模式强行统一成同一套枚举（吸取 Antigravity 历史教训，各引擎保留各自原生权限模型）；不重做 `hub/claudecfg` 跨端配置状态模块（留给 `#9`）。

#### 2. 现状根因与不改代价
- **Codex 误挂非原生工具权限表**：Codex CLI 的 `~/.codex/config.toml` 只认 `model`/`model_reasoning_effort`/`approval_policy`/`sandbox_mode`/`mcp_servers.*`（规则文件为 `~/.codex/rules/*.rules`），并不存在 Claude/Agy 那套 `[permissions] allow/ask/deny` 表；但 `claudecfg/harness.go` 的 `codexSpec` 不仅填了 `CodexCommonTools`/`CodexOtherTools`/`CodexBuiltinGroup`，还挂载了硬编码读 `Agy*` 常量的 `agyPermissionsView`/`agyWithTool`/`agyWithBulk`，会把 Codex 不认的 `[permissions]` 写进 `~/.codex/config.toml`（违背直接读写真实配置文件的红线）；`codex.go` 报错亦残留 `errAgyConfigUnsupported`；`harnessSpec` 膨胀至 31 个扁平字段。
- **Codex 硬套 Claude 5 档模式导致读写分叉**：`HarnessInfo.PermissionModes` 只传裸字符串列表，三端 UI 全靠硬编码 `switch` Claude 模式名（`"acceptEdits"`/`"bypassPermissions"`/`"dontAsk"`）渲染名称、图标和风险色，迫使 Codex 硬凑 Claude 5 档枚举——结果 `claudecfg/codex.go` 写盘把 `default` 映成 `untrusted`，而 `codexbridge/modes.go` 运行时却发 `on-request`，设置页与运行时互相打架。
- **`host.Tracker` 漏掉 Codex 工具**：`helper/host/tracker.go` 的 `trackedTaskTools` 另写 7 项硬编码，漏掉 `harnessdef/tools.go` 已定义的 Codex `exec_command`/`shell`/`spawn_agent`，且与 `conv` 各写一套 stream-json 生命周期解析。

#### 3. 定稿架构形状

1. **第 1 步：Go `helper/` 内部收口（零协议、零 UI 改动）**
   - 将 `helper/claudecfg` 的 31 字段扁平 `harnessSpec` 按职责拆分为内聚配置适配组（文件路径、Defaults、MCP、Memory/Skills、Permissions）。
   - 权限视图与批量规则引擎彻底参数化（读取各引擎自己的工具表与允许动作表），仅服务原生支持工具权限表的 Claude 与 Antigravity；在 `sessionproto.HarnessCaps` 增加工具权限表能力位（仅 Claude / Agy 开启，三端「工具权限」入口与 `/permissions` 命令按 `Caps` 门控），删除 `codexSpec` 上假性的权限钩子与 `CodexCommonTools`/`CodexOtherTools`/`CodexBuiltinGroup`（不向 `config.toml` 写非原生 `[permissions]` 表），修复 `codex.go` 残留错误码，补齐 Claude/Agy 共用权限契约测试。
   - `helper/host` 导入单向无环的 `helper/harnessdef`，用 `harnessdef.ToolNamed`（按 `ToolKind`/任务标记）替换 `host/tracker.go` 的硬编码 `trackedTaskTools`；抽出纯内存的 stream-json 生命周期帧解析 helper 供 `host.Tracker` 与 `conv` 共同复用，确保实时消费与核心交班 `Adopt` 恢复语义天然同源。
2. **第 2 步：权限模式由 `harnessdef` 自描述 + Codex 回归原生正交模型**
   - 严守 `helper/sessionproto/harness.go`「字段只加不改」的前后兼容契约：保留既有 `PermissionModes []string`（`json:"permission_modes"`）供旧客户端兼容解码，新增结构化自描述字段 `PermissionModeOptions []HarnessOption`（`json:"permission_mode_options,omitempty"`），直接复用 `helper/sessionproto/harness.go` 既有的 `HarnessOption`（`Value`/`Label`/`LabelCode`）与 `HarnessInfo.In(lang)` 翻译机制（按需扩展 `Description`/`DescriptionCode`/`Risk`）；`hub/chat/permissions.go` 优先读取 `PermissionModeOptions` 并删除其静态权限模式表与 `hub/locales` 重复文案，Android（含 `Harnesses.kt`、`ScheduleTools.kt`、`SettingsBackupCore.kt`、`NotifyTriggerScreen` 与模式菜单）、Windows 与 iOS（`Harnesses.swift`、`ClaudeConfigView.swift`、`ConfigSupport.swift`、`ComposerMenus.swift`）照下发清单渲染与判定风险，消除三端硬编码 Claude 模式名。
   - Codex 不再借用 Claude `acceptEdits` 语义：设置页直接读写 `~/.codex/config.toml` 的两个原生正交字段 `approval_policy`（`untrusted` / `on-request` / `never`）与 `sandbox_mode`（`read-only` / `workspace-write` / `danger-full-access`）；对话栏提供与这两个字段一一对应的 Codex 原生快捷档（只读规划 / 按需询问 / 全自动工作区 / 完全放行），`claudecfg` 与 `codexbridge` 共享 `harnessdef` 中的 Codex 原生定义。

#### 4. 二阶效应与测试替换策略
- **测试替换**：第 1 步在 `claudecfg` 权限接口上用 Claude/Agy 共用契约测试验证工具视图、并验证 Codex 拒绝或按 `Caps` 隐藏工具权限表，同时用同一批录制 stream-json 样本验证 `host.Tracker` 与 `conv.Adopt` 状态一致；第 2 步核对 `harnessdef/harnesses.json` 与 `hub/mobile/contract_test.go` 黄金样本及三端模式菜单渲染（iOS 同步更新 `Harnesses.swift`、`ClaudeConfigView.swift`、`ConfigSupport.swift`、`ComposerMenus.swift`，合入前过 `SwiftLint --strict`，编译与装机等维护者发起）。
- **长期杠杆**：后续再接新 Agent 时，其原生权限模型由 `harnessdef` 声明即自动驱动三端界面，不再把新引擎硬塞进 Claude 枚举。

---

### #11 经 `hub/mobile` 暴露已有的 `hub/dirpicker.State`，消除 Android 与 iOS 重复目录选择器状态机

#### 1. 范围与不改边界
- **本次覆盖**：`hub/mobile/dirs.go`、Android（删除 `RemoteDirPickerState.kt`，瘦身 `RemoteDirPickerScreen.kt` 及 `#8` 合并后的 `HubTransport`/目录选择器客户端封装）、iOS（瘦身 `DirPickerStore.swift` 与 `DirPickerModels.swift`）。
- **本次明确不动**：`hub/dirpicker` 现有状态机与 Windows `windows/internal/ui/dirpicker/picker.go` 零改动；`device.checkcwd` 保留供非选择器路径或由 `dirpicker.confirm` 内部复用。

#### 2. 现状根因与不改代价
- Go 侧已经建成 498 行深度纯状态机 `hub/dirpicker.State`（含路径规整、`~` 展开、快捷入口去重、隐藏项过滤、5 种视觉态、并发序号去重与 `ConfirmAction` 三种结果），Windows 直接复用；但 `hub/mobile/dirs.go` 仅暴露了 3 条无状态底层 RPC（`device.listdir`、`device.dirshortcuts`、`device.checkdir`，全仓无其他调用方），迫使 Android（311 行）和 iOS（258 行）各写了一遍状态机并已出现非法路径校验漂移。
- `TODO.md` 排队区「启动项 `--add-dir` 与 Android 定时任务、通知触发器的工作目录改用远程主机目录选择器」即将放大目录选择器入口，不先收口接缝会让后续行为迭代继续三端改三遍。

#### 3. 定稿架构形状
1. **在 `hub/mobile/dirs.go` 暴露会话化 `dirpicker.*` 控制接口**：
   - 以轻量 `picker_id` 托管 `hub/dirpicker.State` 会话（`dirpicker.open`、`dirpicker.go`、`dirpicker.confirm`、`dirpicker.close`）：
     - `dirpicker.open` 纯本地即时返回（带回 `picker_id`、单调 `state_seq`、初始路径、本地 `shortcuts` 与加载中态），不阻塞等待慢速远端 `listdir`；客户端随后异步调 `dirpicker.go` 拉取远端目录并拿回最新快照（单调 `state_seq`、当前路径、上级、视觉态、按「显示隐藏文件夹」开关（`dirpicker.set`）过滤后的 `entries`、`dirty` 与 `dim_list`、错误/不可达原因、`can_confirm`、`confirm_outcome`）；
     - `dirpicker.confirm` 接受可选 `input` 字段以支持 `StatusUnreachable` 下直接确认本地最新输入；
     - 显示/隐藏隐藏目录留在客户端本地过滤 `entries`（不再经 `toggle_hidden` 跨进程重传最多 2,000 条目录列表）。
   - **双端最小防乱序与局部编辑态守卫**：Go 侧按 `picker_id` 与 `listSeq`/`checkSeq` 自动丢弃在途慢 `listdir`/`checkdir` 回包，对已过期或已关闭的会话返回显式 `stale`/`closed` 标记（不作为不可达 RPC error）；因 `dirpicker.go` 走 `blocking` 路由，客户端薄适配器仅保留轻量 `latestAppliedSeq` 单调去重与 `dismissed` 保护，防止快速连点目录时并发回包乱序或作废回包误落 `unreachable`。
   - **地址栏打字留在原生输入框本地**：避免每个按键跨进程 RPC 引起输入法组合态卡顿与光标跳动；客户端保留轻量本地 `dirty`（含 `ProblemInvalid` 编辑后标脏）以及 `dimList`/`canConfirm` 叠加判定，确保在点「前往」前列表变淡且禁用「使用此目录」；仅在点「前往」或不可达态点「使用此目录」时把原文交给 Go 校验与处理。
2. **彻底清理旧 RPC 与双端重复状态机**：
   - 删除仅供旧目录选择器使用的 `device.listdir`、`device.dirshortcuts`、`device.checkdir` 三条底层 RPC；
   - 删除 Android `RemoteDirPickerState.kt`（311 行），将 iOS `DirPickerStore.swift`（258 行）瘦身为极薄的视图绑定适配器（仅涉及 2–3 个 Swift 文件，合入前过 `SwiftLint --strict`，编译与装机等维护者发起）。

#### 4. 测试与 `TODO.md` 衔接
- **测试替换**：直接复用现有 `hub/dirpicker` 与 `hub/mobile/dirs_test.go` 套件覆盖三端全部状态流转，删除针对旧 `RemoteDirPickerState` 的重复单测。
- **衔接**：为排队区「启动项 `--add-dir` 与 Android 定时任务、通知触发器的工作目录改用远程主机目录选择器」提供唯一真相源。

---

### #7 收口直连密钥认证、主机探测与主连接清理，拆除 `mobile`/`androidbridge` 重复与 `Prepare*` 闭包泄漏

#### 1. 范围与不改边界
- **本次覆盖**：`client/sshlink/`（下沉两步 TOFU 底层原语）、`hub/host/`（`devices.go`、`probe.go` 内部串行主连接回收器与本机目录字段拆分）、`hub/hub.go` 与 `hub/hostname.go`（删 4 对 `Prepare*` 闭包）、`hub/mobile/`（`keys.go`、`devices.go`、`mobile.go`、`key_test.go` 合并 `Probed`/`DeviceCheck`、删 `mobile.Config` 的 `HasKey`/`DropKey` 旁路并收口 `Seed` 为统一 `KeyStore` 端口）、`hub/cmd/zeta-ios/main.go`（将 `Seed` 包装为 iOS 内存 `KeyStore` 传入 `mobile.Start`）、`hub/androidbridge/`（`auth.go`、`bridge.go` 向 `mobile.Config` 注入统一 `KeyStore` 接缝并删重复 `DropAll`）、Windows `ui/device.go` 适配本机目录拆分。
- **本次明确不动**：
  - 不打包 `TODO.md` 中两步 TOFU 的三端指纹确认弹窗 UI（留在下一步独立交付，避免架构重构夹带大面积三端 UI 交互变更）；
  - 不在三端通用指纹确认弹窗就位前抢先删掉 Android 现行 Debian 多候选私钥试探代码（避免该入口暂时失去指纹确认，详见第 3 节退场时序）。

#### 2. 现状根因与不改代价
- **双份平行 `appAuth` 与重复 `DropAll`**：`hub/mobile/keys.go`（iOS `appAuth`）与 `hub/androidbridge/auth.go`（Android `appAuth`）各实现了一套几乎相同的 `sshlink.Resolver`；为此 `mobile.Config` 暴露了 `HasKey`/`DropKey` 两个互斥旁路回调与仅服务 iOS 的 `Seed` 字段，且 `androidbridge/bridge.go` 重复调用了 `host/devices.go` 已执行的 `Links.DropAll()` 与 `hostlink.KickAll()`。
- **4 对横穿三层的 `Prepare*` 清理闭包**：`hub/host/devices.go` 的 `PrepareRetain` 只为把 `closeDebianMasters` 移出主循环，结果在 `hub.Devices` 与 `Hub` 衍生了 4 对 `Prepare*` 闭包方法，调用方必须手工接闭包再调，且 `mobile/devices.go` 的 `UpdateHost` 仍在循环内漏调清理闭包。同时 `PrepareUpdateHost` 接收整份设备配置，迫使本机目录靠「与生效值相同就不保存」猜测（`TODO.md` 本机目录保存缺陷）。
- **探测 DTO 重复与高维护成本的 Android 专属旁路**：`mobile.go` 的 `Probed` 与 `devices.go` 的 `DeviceCheck` 重复定义了 10 个相同字段与 `HostKeyChangedError` 拆包；同时，为了「从手机 Debian `~/.ssh/config` 选别名时自动在内存里逐把试未导入私钥并落盘」，仓里横跨 Go 与 Android 四层背负了约 950 行低频专属代码（`client/sshlink/direct.go` 约 230 行、`androidbridge/sshops.go` `handleProbeCandidates`、`DebianDirectMigration.kt` 274 行、`DebianDirectFlow.kt` 262 行及对应桥接编解码），而 Android「SSH 密钥」页本身已内置完整的「从 Debian 导入私钥」与口令输入流程。
- 不先收口 `#7` 直接做两步 TOFU 与本机目录保存，只能在两套 `appAuth`、两套探测和 `PrepareUpdateHost` 闭包上继续打补丁，且会拖住下游 `#13` 下沉 `hub.Devices` 宽接口。

#### 3. 定稿架构形状
1. **统一 `KeyStore` 接缝与单一 `Resolver`**：
   - 在共享直连认证模块中定义极窄 `KeyStore` 接缝（仅提供读取本机密钥、按 ID 读已导入签名器、列举已导入签名器与失效通知），iOS 内存密钥库与 Android 回调密钥库各自作为薄适配器接入；
   - 删除 `hub/mobile/keys.go` 与 `hub/androidbridge/auth.go` 中重复的 `appAuth` 逻辑；在 `mobile.Config` 上删除 `HasKey`/`DropKey` 两个旁路回调，将 `Seed` 替换为统一的 `KeyStore` 注入端口，保留 `Devices` 端口（留待 `#13` 按平台能力拆分）供 `androidbridge` 与测试注入；并删除 `androidbridge/bridge.go` 重复的 `Links.DropAll()`/`hostlink.KickAll()`。
2. **内部串行主连接回收器 + 销掉 `Prepare*` 与 `TODO.md` 本机目录缺陷**：
   - 将 `closeDebianMasters` 收进 `host.Devices` 内部的串行后台回收器（对外只暴露停机/测试等待同步钩子），按 `target` 维护连接代次并让同 `target` 的 `OpenServe`/`ProbeDebian` 与在途 `CloseMasters` 串行互斥（或对显式 `SetConnected(false)`/`RemoveHost` 等待该 `target` 回收完成），防止快速断连再连同 `target` 时旧回收任务误杀新建 `ControlMaster`；从 `hub.Devices` 与 `Hub` 彻底删除 4 对 `Prepare*` 闭包方法，调用方恢复普通同步写方法；
   - 同步把本机设备的「用户设置目录」与「当前生效目录」拆开保存（或为本机改名、改目录提供独立写入口），直接销掉 `TODO.md` 中本机目录与默认值相同时无法保存的缺陷。
3. **合并重复探测结构 + 下沉两步 TOFU 底层原语**：
   - 合并 `mobile.go` 的 `Probed` 与 `devices.go` 的 `DeviceCheck` 为单一探测结果结构与统一 `HostKeyChangedError` 拆包；
   - 在 `client/sshlink` 与 `hub/host/probe.go` 下沉三端通用的两步 TOFU 底层原语：「仅握手取主机公钥与 SHA-256 指纹」与「带预期 `HostKey` 完成认证和远端探测」，供下一步三端指纹确认弹窗直接接入。
4. **明确退场 Android Debian 多候选外部私钥试探旁路（与两步 TOFU 三端弹窗同步收尾）**：
   - 保留 `client/sshlink/config.go` 中与 Windows 共用的 `ParseResolvedConfig` 与 `CollectConfigAliases`（继续供 Android 经 `ssh -G` 读 `~/.ssh/config` 别名、解析目标地址及拦截 `ProxyJump`/`ProxyCommand`）；
   - 当下一步三端通用两步 TOFU 指纹确认弹窗上线时，**同步整套删除** `client/sshlink/direct.go`（`ProbeWithCandidates`）、`hub/androidbridge/sshops.go` 的 `handleProbeCandidates`、`hub/androidbridge/routes.go` 与 `bridge_test.go` 的 `probe_candidates` 路由、Android `DebianDirectMigration.kt`、`DebianDirectFlow.kt`（及对应单测）、`RemoteHostsScreen.kt` / `SshBridge.kt` / `HubHost.kt` 中的多候选试探入口与 `ZetaHubClient`/`ZetaHubProtocol` 编解码（约 950 行），并同步改写仪器测试 `devicetest/.../RemoteDirectTest.kt` 以验收新的显式导入 + 两步 TOFU 流程；
   - 退场后，Android 从 `~/.ssh/config` 选主机或把经 Debian 主机切直连时，经 `ssh -G` 解出目标地址后直接走全端统一的常规直连探测与通用指纹确认弹窗（使用 Zeta 自身密钥与已导入密钥）；若对应私钥尚未导入，引导至已有的「SSH 密钥 → 从 Debian 导入」显式导入一次即可（或改走经 Debian）。

#### 4. 二阶效应与测试策略
- **时序与安全不退化**：延迟至两步 TOFU 通用指纹弹窗合入时一并删掉 `DebianDirectFlow`，保证 Android 从 `~/.ssh/config` 建直连不会出现「无指纹确认」的空窗期；之后全端只剩一条统一的直连探测与指纹确认路径。
- **测试清理与防泄漏**：`host.Devices` 内部回收器提供 `WaitCleanup` / `Close` 等待点，确保测试退出与设备切换不残留异步 `closeDebianMasters` 子进程；统一认证解析与两步 TOFU 握手原语直接在 Go 侧用内存 SSH 测试桩一次覆盖 Android 与 iOS 行为；`probe_candidates` 退场后同步清理 Android `HubTransport` 中对应的探测编解码，并为下游 `#13` 减重 `hub.Devices`。

---

### #10 将跨端聊天展示领域逻辑（别处运行接管、Swarm 看板整理、回答图片拆解）下沉进 `hub/chat` 与远端核心

#### 1. 范围与明确剔除边界
- **本次覆盖**：
  1. 「别处运行」接管卡片与结束对话确认文案（`hub/chat`、`hub/locales` 与三端 `ExternalSessionNotice.kt` / `ChatScreen.kt` `endConfirmSummary` / `handoff.go` / `windows/internal/ui/sessionops.go` / `HandoffCard.swift`）；
  2. Swarm 协同工作板的数据整理、告警归并、顶栏副摘要与正文词法切分（`hub/chat/swarm.go` 与三端看板视图辅助）；
  3. 回答内 Markdown 图片拆解、主机文件版本标注与删图回退（`helper/sessionproto/`、`helper/history.go`、`helper/subagent.go`、`helper/conv/`、`hub/chat/`、`hub/images.go` 与三端聊天/子代理图片加载视图）。
- **源码核实后明确剔除（不下沉）**：
  - **对话内查找（`ChatFind`）**：Windows 查找深度绑定 mygo Markdown 渲染器偏移与 `<mark>`/`<u>` 原文注入，Android 绑定 Compose `TextFinder` 与 `LazyColumn` 根坐标，iOS 目前无查找；且需要逐字实时高亮与滚动，下沉进 Go 既增加跨进程延迟又无法适配各端渲染偏移，留在各端。
  - **会话内 MCP 面板（`McpPanel`）**：真正的业务判断（状态文案、按钮动作、能否退出登录、OAuth 网址）已在 `helper` 完成，客户端仅留百行面板临时界面态（行忙态、行报错、登录弹层开关）；硬迁进 `hub/mobile` 反增 6 条有状态会话 RPC 与关闭清理负担，留在各端。

#### 2. 现状根因与不改代价
- **别处运行接管**：三端各自对协议字面量（`"terminal"`/`"zeta-dev"`/`"idle"`/`"waiting"` 等）拼装标题、说明与按钮状态，Android 与 Windows 各写一遍中英补空格函数，iOS 措辞与空格规则已漂移。
- **Swarm 看板**：`hub/chat/swarm.go` 已做了状态词、角色词、告警文案和 `#序号` 查找，但把最易漂移的名册分组排序、告警严重度归并、顶栏副摘要与正文正则切词留在三端各写一遍。
- **回答内 Markdown 图片**：三端重复维护 Markdown 图片正则、代码块跳过、`maxAnswerImages = 12` 截断、相对路径拼 `cwd` 与按空行分组，iOS 已漏掉主机文件失效后的 `ReadFrom` 工具图回退；且 `TODO.md` 排队区要求给本地图片附带文件修改时间与大小版本，而文件位于远端主机（`helper` 侧）。

#### 3. 定稿架构形状
1. **「别处运行」接管卡片与结束确认文案（下沉 `hub/chat`）**：
   - 将 `windows/internal/ui/chatpage/handoff.go` 既有的纯 Go `Spaced`/`spaceWide` 迁入 `hub/locales`，由 `hub/chat` 结合 `hub/locales`、设备名与 `harnesses` 直接算出接管卡片展示结构（`Title`、`Summary`、`Button`、`Enabled`）并补充 `Place`/`EndSummary` 字段（为桌面端 `windows/internal/ui/sessionops.go` 保留 `hub/chat.OccupantPlace` 与 `hub/locales.Spaced`，为 Android `ChatScreen.kt` `endConfirmSummary` 提供同源数据），三端删除重复 `occupantPlace`、`spaceMixed` 与文案分支（保留 Android 纯本地手机操作步骤用的 `phone/TitleSpacing.kt`）。
2. **Swarm 看板展示推导与正文切词（收齐 `hub/chat/swarm.go`）**：
   - 在 `hub/chat/swarm.go` 补全名册分组排序（活跃「工作中 → 等待 → 其余」+ 折叠已终止）、成员告警严重度归并（出错 / 额度用完）、顶栏副摘要行，以及消息正文词法切分（行内代码 / `@提及` / `#序号`），随 `SwarmBoard` 快照直接下发；
   - 成员/频道筛选选中项、页签切换与发帖草稿等本地交互留在客户端，不产生跨进程 RPC 往返。
3. **回答内 Markdown 图片拆解、文件版本与删图回退（零 I/O 解析与 I/O 采集分层，不兜底老版本）**：
   - **纯文本解析进 `helper/sessionproto`**：将唯一的 Markdown 图片解析与分组逻辑（跳过代码块、限 12 张、提取 `data:image/`/`http(s)`/`file://`/相对路径）放进零 I/O 的 `helper/sessionproto` 纯函数层，供 `helper/transcript`、`helper/history.go`、`helper/subagent.go` 与 `helper/agystore.ReadArtifact` 无环共享，守住 `helper/transcript` 零 `os` 依赖的纯归约边界；
   - **文件版本采集留在 `helper/` I/O 边界（覆盖主对话与子代理通道）**：`~/` 展开、拼 `cwd` 与 `os.Stat` 文件修改时间/大小采集放在 `helper/` I/O 层执行——读历史时在 `history.go` 与 `subagent.go` 直接采集；实时主对话与子代理回答定稿（`Streaming == false`，含 `helper/conv/subagent.go` 推送的 `conv.subagent` 条目）后异步 `Stat` 并回写条目，不阻塞 `conv.loop` 单线程调度，也不在流式逐字输出过程中反复磁盘 `Stat`；
   - **不保留老版本 `helper` 兜底解析器**：Zeta 连接主机时按客户端内嵌版本哈希自动同步 `zeta-helper`，不存在长期跨版本旧核心并存，因此不在 `hub/chat` 重复保留一套兼容兜底解析代码；
   - **统一 `ReadFrom` 失效回退边界**：由 `hub/chat` 统一查找会话主列表与 `Subagent` 列表中的最近 `ReadFrom` 工具图引用并接入 `hub/images.go` / `hub/mobile` 图片加载链路（补齐 iOS 缺失并避免三端及 `SubagentScreen` 各自接回退分支），三端删除各自手写的 Markdown 图片正则与分组代码。

#### 4. 二阶效应与 `TODO.md` 衔接
- **与图片排队组一次对齐**：本项的远端图片拆解与版本标注直接为 `TODO.md` 排队区「聊天里按路径引用的图片被覆写后，仍显示旧图」提供带版本缓存键来源，并可被「正常渲染产物文档中嵌入的图片」经 `helper/sessionproto` 无环复用同一套 Markdown 图片解析器，避免在 `hub/chat` 写一遍后再搬回 `helper` 返工。
- **测试替换**：接管文案、Swarm 分组/告警/副摘要/词法切分、回答图片拆解与文件版本全部在 Go 侧以纯内存 / 临时目录单测一次验证，替代三端分散重复的正则与文案单测。

---

### #9 按重心三层归位配置语义、本地状态与 `"core"` 透传契约

#### 1. 范围与不改边界
- **本次覆盖**：
  1. `helper/claudecfg/`（沉入远端配置域语义：MCP 原始参数解析校验与遮蔽终态、权限写串行化与持久化内容校验及批量摘要文案、CLI 安装更新结果文案、AgySettings 完整草稿提交与 `TrustedWorkspaces` 归一化）；
  2. `hub/claudecfg/` 与 `hub/mobile/`（收口跨设备本地偏好与远端 `defaults` 合并、`ModelSource` 驱动的 Orchestrator 模型/思考强度联动、补全既有 `slowMethods` 超时表并删除浅壳 `hub/mobile/agycfg.go`）；
  3. 三端配置页（Android、Windows、iOS 同步删掉重复解析/校验/diff 与分散超时常量；iOS 保持试验态只写代码过 `SwiftLint --strict`，不作为重构范围阻碍）；
  4. `hub/mobile/contract_test.go` 与 `helper/coreapi/methods_test.go`（补齐 `"core"` 透传的黄金契约样本护栏）。
- **本次明确不动**：
  - 不为记忆、Skills、Subagents、Plugins、Hooks、Sidecars 这 6 组无本地状态的简单增删改查以及图片/诊断/存储类只读调用硬造 `hub/claudecfg` + `hub/mobile` 的 1:1 转发壳；
  - 不把弹窗开关、表单草稿、或 iOS「即改即存」vs Windows/Android「点保存」的原生交互差异收进 Go 做有状态表单会话。

#### 2. 现状根因与不改代价
- 真正重复且已漂移的配置逻辑混在三层之间：
  - 本属远端配置语义的规则（MCP `splitArgs` / `KEY=VALUE` / 名称正则与 `ShadowedBy` 状态合成、工具权限写串行与 `BulkChange` 摘要文案、CLI 安装更新说明、AgySettings 百行稀疏补丁 diff）被迫在三端各写一遍；
  - 既有浅壳 `hub/mobile/agycfg.go`（`claudecfg.agy.*`）仅把 `coreapi.AgySettings` 转一道并补 `TrustedWorkspaces` 空切片，使 Android/iOS 与 Windows 走两条分裂通道；
  - 本属中枢跨设备状态的规则（设备本地 `autoCompact` 与远端 `defaults` 同步、Orchestrator 思考强度回退）与超时常量散落在中枢与三端（`hub/mobile/routes.go` 的 `slowMethods` 已管实际超时却漏了 `config.skills.import`，Android 因本地管道默认 30s 超时被迫按方法传 `SLOW_TIMEOUT_MS`/`UPDATE_TIMEOUT_MS`，iOS 则留着空包装 `ConfigCalls.slow`）；
  - `"core"` 通道缺乏契约测试锁住载荷形状，远端改字段时 Windows 编译报错而移动端运行时静默出错。
- 若按朴素思路彻底封死 `"core"` 并将全部 34 个 `config.*` 包装进 `hub/claudecfg` + `hub/mobile`，反而会把未来新增配置字段的修改路径从 4 层拉长到 7 层，制造上千行纯 1:1 透传浅壳并伤害三端原生交互习惯。

#### 3. 定稿架构形状
1. **远端配置语义直接沉进 `helper/claudecfg`（不经 `hub` 绕一圈）**：
   - **MCP 表单与终态**：新增/编辑接口直接接受原始命令参数串与环境变量文本，由 `helper/claudecfg` 统一解析、校验并经 `helper/locales` 返回本地化字段报错，同时直接输出包含同名遮蔽的展示终态；
   - **权限写串行、持久化校验与批量摘要**：`helper/claudecfg` 使用跨 `Store.In`/`ForHarness` 副本共享的互斥锁串行化权限读写，并基于持久化配置内容哈希/版本做并发校验（不依赖 `zeta-helper core` 交班或重启会归零的内存递增 `rev`），且直接经 `helper/locales` 生成 `BulkChange` 确认摘要文案；客户端保留轻量响应代次（或串行写队列）以丢弃网络乱序晚到的旧响应快照，并保留页面存活作用域下在途写失败仍在父页弹窗报错的守卫，同时删除三端重复的摘要拼接；
   - **CLI 安装/更新文案**：结果说明直接由 `helper/locales` 输出，三端删除重复常量与拼接；
   - **AgySettings 草稿提交与拆除 `agycfg.go` 浅壳**：支持直接提交结构化完整草稿（密码沿用「留空不变 / 显式清空」语义），由 `helper/claudecfg` 结合 `ModelCatalog` 校验落盘并完成 `TrustedWorkspaces` 空切片归一化；删除 `hub/mobile/agycfg.go`（`claudecfg.agy.*`），三端统一走 `"core"` / `coreapi` 的 `config.agy.settings.*`，同时删除 Windows 与 Android 百行手写稀疏补丁 diff。
2. **中枢 `hub/claudecfg` 只做真正的跨设备与模型目录状态**：
   - 收口设备本地偏好（`autoCompact`、`compactPercent`、`autoTitle`）与远端 `defaults` 的合并读写，为 `TODO.md`「读取配置失败后重试」提供唯一收口点；
   - 基于 `ModelSource` 统一下发 Orchestrator 可选模型与对应思考强度档位（同步衔接 `TODO.md` 延后项「默认思考强度页文案不写死 `/effort`」）；
   - 直接复用并补全 `hub/mobile/routes.go` 既有的 `slowMethods` 超时表（补入 `config.skills.import`）；iOS 直接删除空包装 `ConfigCalls.slow` / `slow: true`；Android 删除各业务方法分散的 `TIMEOUT_MS`/`SLOW_TIMEOUT_MS`/`UPDATE_TIMEOUT_MS` 传参，改为在 `"core"` 转发通道保留单一大于 `CLIActionTimeout`（6 分钟）的固定管道护栏超时（如 7 分钟），确保永远由 `hub/mobile` 先超时回传结构化错误。
3. **`"core"` 收窄为带契约护栏的无状态透传通道**：
   - 明确定位为无状态主机只读与简单 CRUD 透明路由（记忆、Skills、Subagents、Plugins、Hooks、Sidecars、AgySettings、图片、诊断、存储、导出）；
   - 用 `helper/coreapi` 与 `hub/mobile` 的黄金契约测试锁住允许方法清单与 JSON 字段形状，消除移动端静默破坏风险。

#### 4. 二阶效应与衔接
- **与 `#14`、`#8` 协同**：在 `#14` 第 1 步拆清 `helper/claudecfg` 31 字段 `harnessSpec` 之后推进本项的远端语义下沉；Android 侧在 `#8` 合并完桥接并迁至 `HubTransport` 后，本项顺势删除重复超时传参、MCP 解析与 AgySettings diff，并一步收口 `core/hub/wire/` 中的配置 DTO。
- **已知体验权衡**：将 MCP 复杂语法校验迁至远端后，高延迟 SSH 下提交格式错误需一次网络往返才弹出提示（名称/命令判空仍留在本地即时响应），换取三端 100% 一致的解析规则与 4 层而非 7 层的长期维护路径。

---

### #12 为 Android `PhoneTools` 引入极窄 3 接缝，消除测试专用重载并收口编排单测

#### 1. 范围与不改边界
- **本次覆盖**：`app/.../phone/PhoneTools*.kt`、`AgentDisplaySlot.kt` 及对应 `app/src/test/.../phone/` 单测。
- **本次明确不动**：
  - 不做包罗万象、1:1 包装全部 Android SDK（`Bitmap`、`AccessibilityNodeInfo`、`Path`、`PowerManager`、`AudioFocusGuard`）的重型 `ScreenRuntime` 大接口（`PhoneTools` 仅 Android 一套生产实现，全套 SDK 包装壳会带来 400–600 行浅层样板）；
  - `BrowserGate` 因提示文案与生命周期独立，继续与 `ControlGate` 分离，不合并；
  - 澎湃系统/无障碍延迟/虚拟屏 `su` 超时等真实 OS 行为继续留在模拟器与真机验收，不幻想用 JVM 假实现替代。

#### 2. 现状根因与不改代价
- `PhoneTools` 8 个文件（约 2,000 行）直调 `ZetaAccessibilityService.instance`、`VirtualScreen.create`、`rootShell`、硬编码 `Thread.sleep(1500)` 与主线程 `Handler`，导致为了写单测被迫在生产代码 `AgentDisplaySlot.wakeIfAsleep` 开了测试专用重载，`PhoneToolsInputTest` 只能测 3 个外抽字符串拼装函数，`PhoneCallInFlightTest` 要靠 Robolectric + `Fixtures.readyHub` + `FakeCore` 起整套对话才能测一个在途计数。
- 不补极窄接缝，后续每次往 JVM 搬编排单测或拆分 `phone/` 内部 Gradle 子模块（`TODO.md` 延后区）都要继续往生产代码里打测试补丁。

#### 3. 定稿架构形状（极窄 3 接缝）
1. **后台屏句柄接口 `AgentDisplay` + 工厂**：仅暴露 `displayId`/`width`/`height`/`alive`/`asleep`/`wake`/`sleep`/`close` 与 `onGone` 回调；`VirtualScreen` 直接实现该接口，**彻底删除 `AgentDisplaySlot.wakeIfAsleep` 的测试专用重载**。
2. **复用 `Shell` 端口、时钟与主线程派发注入**：直接复用同子系统 `phone/tools/DeviceShell.kt` 既有的 `Shell` 函数接口（默认指向 `RootShell`，顺手将 `PhoneTools.root` 与 `AudioFocusGuard` 一并接入，避免在 `phone/` 内造第二套 root 命令抽象），并注入 `sleep`/时钟与主线程投递（默认指向 `Thread.sleep` 与 `MainLooper`），测试中零真实 `su`、零 1.5 秒硬等、免起 `FakeCore`。
3. **屏幕观察极窄端口**：仅抽象「屏幕读取、无障碍节点来源与前台应用查询」的极窄观察端口（不按文件边界盲目包装整套无障碍/手势 API），把 4 条核心编排不变量收进毫秒级 JVM 单测：
   - 用户手动操作后台屏后，下一条盲操作（`tap`/`swipe`/`type_text`/`press_key`）必须跳过、作废旧编号并交回新画面，而 `screen`/`open_app` 不跳过；
   - 同回复内连续动作锁定同一份 `seen` 编号，直至 `onReply` 换新消息号才切到 `latest`；
   - 后台屏意外消失后保持 `onAgentDisplay = true` 并报失屏说明，绝不静默退回主屏误点；
   - `AgentDisplaySlot` 休眠/唤醒/超上限淘汰/销毁竞态，以及测试模式下 `open_app` 失败不回退到测试屏（协同 `TODO.md` 先核实「后台虚拟屏的辅助进程无响应」）。

#### 4. 二阶效应与衔接
- 改动量控制在百来行接缝注入，不引入单实现 SDK 包装税，且直接把 `phone/` 与 `core/` 的测试耦合切断，为 `TODO.md` 延后区拆出内部 Gradle 子模块铺平边界。

---

### #13 将 `hub.Devices` 18 方法宽接口按平台能力拆为 3 个内聚端口，瘦身 `hub/host` 与 `hubtest`

#### 1. 范围与不改边界
- **本次覆盖**：`hub/hub.go`（`Devices` 接口拆分）、`hub/host/`、`hub/connect.go`、`hub/hubtest/`；严格排在 `#7` 之后（`#7` 已先删 4 对 `Prepare*` 闭包并收口探测与 `KeyStore`）。
- **本次明确不动**：不引入碎片化的 1-method 微接口造成调用处类型断言泛滥；不改变 `client/hostlink` / `client/sshlink` 外部连接语义。

#### 2. 现状根因与不改代价
- `hub.Devices`（`hub/hub.go`）混装 18 个方法覆盖 5 类职责（探测、本机 SSH 配置、本机 Debian 环境、会话/对话连接、文件上传与路径检查），迫使 iOS 为本机 Debian 与 `~/.ssh/config` 留空实现，且让 `hub/hubtest/` 膨胀出约 940 行带几十个模拟字段的高层假核心，与真实 `helper` 行为持续漂移。

#### 3. 定稿架构形状
1. **按平台能力拆为 3 个内聚端口**：
   - **连接与探测端口**（必选）：`WatchSessions`、`OpenChat`、`OpenBulk`、`Probe`/`ProbeVia`、`Retain`、`DropAll`、`SetTimeZone`；
   - **文件传输端口**（必选）：`CheckDir`、`CheckPath`、`Upload`、`RemoveUploaded`；
   - **平台扩展端口**（可选注入，无空壳实现）：Windows 注入本机 OpenSSH 配置端口（`ConfigHosts`/`Keys`），Android 注入本机 Debian 环境端口（`ConfigHosts`/`SetLocal*`/`EnsureLocalHelper`，或将 `ConfigHosts` 拆为 Windows 与 Android 各自注入的可选能力、仅 `Keys` 保持 Windows 专属），iOS 两者均不注入。
2. **瘦身 `hub/host` 与 `hubtest`**：
   - 清理 `hub/host` 中无额外逻辑的纯转发方法；
   - `hub/hubtest/` 收敛为基于内存连接桩的轻量测试双打，不再手写维护几十个模拟 `sessions.*` 行为分支；与 `TODO.md`「中枢测试重放录音防漂移」和「合并重复测试辅助」协同，以真链路 `conv_e2e_test` 录制的终态快照校验协议一致性。

#### 4. 二阶效应
- 每次改动 `hub/` 连接或文件能力时，不再牵动全套假核心与三端空实现；平台差异在编译期通过可选端口表达清晰。

---

### #3 抽离 `claudestore` 并把多引擎存储、子代理与强类型历史收口到统一 `harness` 接缝

#### 1. 范围与不改边界
- **本次覆盖**：`helper/harness.go`、`storage*.go`、`subagent.go`、`history.go`、`handoff.go`、`claudeupdate.go`、`oneshots.go`、`coreapi/system.go`，并新抽 `helper/claudestore`（与 `agystore`/`codexstore` 对等）。
- **本次明确不动**：不改变 Claude/Agy/Codex 既有会话记录磁盘格式与导出格式；不在第 1 步混入大规模目录搬迁（`helper/internal/` 封装留到第 2 步）；排在 `#1`、`#2`、`#4` 之后，与 `TODO.md`「补齐 Codex 子代理回放」「存储页按工具提供」「解除双工具二元假设」「`helper/` 迁 `internal/`」协同落地。

#### 2. 现状根因与不改代价
- `agystore` 与 `codexstore` 早已独立成包，但 Claude 磁盘解析、历史时间线、导出、搜索与存储清理仍平铺在 `helper/` 根 `package main`（约 1.2 万行）；6 处根文件绕过 `harness` 接缝硬编码三引擎分支（直接导致 `subagent.go` 漏掉 Codex）；三家 store 先拼无类型 `[]map[string]any` 再由 `history.go` 的 `toHistoryEvent`（近 190 行）反射式二次转译为强类型 `conv.HistoryEvent`。

#### 3. 定稿架构形状（分两步）
1. **第 1 步：补齐 `harness`/`record` 接缝并淘汰 `[]map[string]any`**：
   - 将存储占用统计与清理计划、子代理定位与读取（同步补齐 `TODO.md` Codex 子代理回放）、`SessionStart` 交接识别、CLI 安装/更新（`system.cli_install`/`system.cli_update` 参数化 `harness`）全部收归 `harness`/`record` 接缝，消除 6 处绕缝三引擎硬编码；
   - 让三家 store 直接输出强类型 `conv.HistoryEvent` / `transcript` 结构体，整块删除 `history.go` 的 `toHistoryEvent` 字典转结构体代码与二次序列化。
2. **第 2 步：抽离 `helper/claudestore` 并建立 `helper/internal/` 封装边界**：
   - 将 Claude 专属磁盘读写、时间线解析与清理逻辑迁入独立 `claudestore` 包，与 `agystore`/`codexstore` 共用同一套黑盒历史/子代理/存储契约测试；
   - 按 `TODO.md` 延后项将内部子域逐步收进 `helper/internal/`，根 `package main` 只保留入口与路由装配（严格遵守 `scripts/check.sh` 依赖方向检查，避免循环导入）。

#### 4. 二阶效应与测试替换策略
- **测试替换（Replace, don't layer）**：在 `harness`/`record` 统一黑盒契约测试上用三引擎临时目录样本一次覆盖历史回放、子代理定位与存储清理计划，删除围绕 `[]map[string]any` 二次转译与各包逐项重复的存储/历史样板单测；第 2 步迁入 `helper/internal/` 后用 `scripts/check.sh` 依赖方向检查锁住单向无环边界。

---

### #4 收窄 `helper/conv` 外部接缝，切断对 `agystore` 泄漏并删除 `helper/hostlink.go`

#### 1. 范围与不改边界
- **本次覆盖**：`helper/conv/`（`deps.go`、`conv.go`、`agy_options.go`、`swarm.go`、`subagent*.go`）、`helper/sessionproto/`、`helper/coreapi/`（`conv.go`、`swarm.go`）、`helper/agystore/`、`helper/conversations.go`，并删除 `helper/hostlink.go`。
- **本次明确不动**：不改变 `conv.*` 对外 JSON-RPC 事件线格式；不保留旧 26 字段扁平 `Deps` 兼容转发层；建议紧接 `#14`、排在 `#3` 之前，先切断 `conv → agystore` 反向依赖，再推进 `#3` 强类型历史与 `claudestore`。

#### 2. 现状根因与不改代价
- `conv.Deps` 膨胀至 26 个扁平字段（18 个零散可空回调 + 4 个测试轮询间隔），叠加 `conv.Harness` 9 个字段，调用方与单测被迫维护大量隐式可空约定；
- `conv` 中 5 个非测试文件直接导入 `helper/agystore`，将 `ArtifactInfo`/`SwarmSnapshot`/`IsSwarmTool`/`IsSessionID` 泄漏进通用对话状态机；同时 `helper/coreapi/conv.go`、`helper/coreapi/swarm.go` 与 `helper/conv/swarm.go` 另行复制了整套 `Artifact*`/`Swarm*` 结构体；
- `helper/hostlink.go`（106 行）纯粹把 `host.Attached`/`Line`/`Exit` 1:1 转发为同构 `conv.*` 类型，还为每个托管对话多起一条常驻 `pump` goroutine，而 `conv` 本来就已直接导入 `helper/host`。

#### 3. 定稿架构形状
1. **删除 `helper/hostlink.go` 与逐进程 `pump` goroutine**：`conv` 的托管运行时端口直接消费 `host.Event`（`host.Attached`/`Line`/`Exit`），消除 1:1 结构体复制与每对话一条额外 goroutine；`launchArgs`/`stopOwnHosts` 归位 `helper/harness.go` 与 `helper/conversations.go`。
2. **彻底切断 `conv` 对 `agystore` 的反向导入并消除重复 DTO**：将 `ArtifactInfo`/`ArtifactImageRef`/`ArtifactContent` 与 `Swarm*` 协议视图类型迁入 `helper/sessionproto`（与 `Todo`/`Occupancy` 同层），同步让 `helper/coreapi/conv.go`、`helper/coreapi/swarm.go`、`helper/agystore` 与 `helper/conv` 统一引用/别名（删除重复结构体）；将 `IsSwarmTool`/`IsSessionID` 收归 `harnessdef` 或 `conv.Harness` 能力回调，`conv` 对具体引擎存储实现达到 0 导入。
3. **26 字段 `conv.Deps` 收拢为 3 个内聚端口 + 1 个轮询配置**：
   - `HostRuntime`（起停/附着托管进程、更新元信息、读输出日志）；
   - `SessionStore`（历史、子代理、会话文件定位、改名、取图、已有标题）；
   - `SessionCoord`（外部占用查询、交接、客户端设备与语言、会话号/忙闲回调与 tmux 交接）；
   - `PollConfig`（4 个轮询间隔）；
   - 三个端口采用内聚结构体字段（或带无操作默认实现），既保持单测按需轻量构造 `Deps{...}`、又彻底禁止保留旧扁平字段兼容层；同时在 `conv` 内部将 Swarm 观察器与 Subagent 观察器收口为独立子结构体，不再与主对话裸共享 68 个字段。

#### 4. 二阶效应与测试替换策略
- **测试替换（Replace, don't layer）**：同步迁移 `helper/conv/*_test.go` 到新的 3 端口结构体并删除针对 `hostlink.go` 1:1 转发的测试；通过 Go 编译期依赖约束保证 `helper/conv` 对 `agystore`/`codexstore` 0 导入，消除未来新增引擎时反向污染状态机的隐患。

---

### #15 收口 Android `ChatScreen`/`SessionPane` 与 Windows `chatpage` 中与渲染纠缠的界面流转状态

#### 1. 范围与不改边界
- **严格排在 `#8` 与 `#10` 之后执行**：`#8` 会移除 Android `ConversationHub` 浅门面与旧桥接态，`#5`/`#10` 会从 Windows `chatpage` 剥离隐式前台与 `swarm.go`/`handoff.go` 重复领域逻辑；在此之前搬动界面状态只会改两遍。
- **本次覆盖**：Android `ChatScreen.kt`（约 1,820 行）、`SessionPane.kt`（约 1,850 行）、`MessageActions.kt`（约 420 行），以及 `#5`/`#10` 瘦身后仍超 500 行的 Windows `windows/internal/ui/chatpage/` 流转文件。
- **本次明确不动**：不引入重型 Android `ViewModel` 壳或状态框架，不改变任何既有交互流程与视觉布局。

#### 2. 现状根因与不改代价
- `ChatScreen.kt` 与 `SessionPane.kt` 双双逼近 detekt 2,000 行上限，顶层 Composable 平铺 7–9 个独立弹窗/抽屉布尔态与 20 参透传，既容易出现多个互斥弹窗同时为真的非法组合，又让局部改动牵动整页重组。

#### 3. 定稿架构形状
1. **Android 互斥流转态收口为密封状态值（`sealed interface`）**：把互斥弹窗、重命名/删除/分支确认、抽屉与菜单态合为单一按值表示的状态对象（编译期消灭多弹窗同时打开的非法态），并按职责拆出独立子视图文件，将 `ChatScreen.kt` 与 `SessionPane.kt` 压回 1,000 行以内安全线；
2. **Windows `chatpage` 轻量整理**：等 `#5`/`#10` 剥离完领域逻辑后，只对剩余超 500 行的界面流转文件按「单页一状态结构」做收口，不强行引入额外中间层。

#### 4. 二阶效应与测试替换策略
- **测试替换**：针对密封流转态的状态机迁移写纯 JVM 状态转移单测，覆盖互斥弹窗切换与退出清理；复用现有 Compose Robolectric UI 测试与 `tools/shots` 截图回归核对交互和布局零变化，删除围绕零散布尔态组合的冗余断言。
