# 架构深化路线与定稿方案

本文档记录 Zeta 全仓架构审查沉淀出的深化候选（deepening candidates）、与 `TODO.md` 对照后的讨论优先级，以及逐项推敲后定稿的设计方案。未定稿项按梯队逐次确认范围、接缝（seam）形状、二阶效应与验收策略后写入「已定稿方案」；落地合入后按 `TODO.md` 规范销项。

## 一、架构深化候选与讨论优先级

按「解除多少条 `TODO.md` 阻塞、是否已出现真实代码分叉缺陷、是否会引发后续返工」排为四层梯队：

1. **第一梯队（主链路解锁，强先后顺序）**：`#5 → #6 → #8`
   - `TODO.md` 排队区最纠缠的 4 条状态协议项（失败回传、前后台统一推送通道、单处维护当前对话、`needsDebian` 下发）与延后区手写 JSON 迁移均卡在这条主链上；上游根因在 `hub/` 的五套分裂对话表（`#5`），先解 `#5`，`#6` 与 `#8` 才能一次做稳。
2. **第二梯队（已出现真实 Codex 分叉缺陷，纯 `helper/` 内可插空推进）**：`#1`、`#2`、`#14`
   - 不碰跨端协议，且均已核实出 Codex 侧真实分叉缺陷；其中 `#2` 需与 `TODO.md` 中 `agybridge` 行为取样项错开。
3. **第三梯队（为 `TODO.md` 排队项铺路的跨端收口）**：`#11 → #7 → #10 → #9`
   - `#11` 体量最小且前置远程目录选择器多处接入；`#7` 前置两步 TOFU 与本机目录保存；`#10` 协同三端图片缓存；`#9` 为中长期大项。
4. **第四梯队（独立去债与端内整理）**：`#12`、`#13`、`#3`、`#4`、`#15`
   - `#13` 依赖 `#7` 之后；`#3`、`#4` 对应 `TODO.md` 延后项；`#15` 放 `#8`、`#10` 之后收口避免改两遍。

### 候选总表

| # | 状态 | 深化候选 | 强度（依赖类别） | 核心涉及路径 | 一句话问题 | `TODO.md` 对应关系 |
|---|---|---|---|---|---|---|
| 1 | 待探讨 | 收口三引擎账号槽位、中转与额度缓存为深度 `accounts` 模块 | `Strong`（`local-substitutable`） | `helper/agyacct/`、`helper/codexacct/`、`helper/accounts.go`、`helper/harness.go` | `agyacct` 与 `codexacct` 逐行克隆状态机、中转与额度缓存，已在 `codexacct` 出现 4 处真实分叉缺陷 | 未登记盲区 |
| 2 | 待探讨 | 深化 `bridgekit` 为 `agybridge` 与 `codexbridge` 共用的协议桥接内核 | `Strong`（`ports & adapters`） | `helper/bridgekit/`、`helper/agybridge/`、`helper/codexbridge/` | 双向 JSON-RPC stdio 传输、`turnStream` 与提示调度双份维护，`codexbridge` 漏掉进程组强杀与超时 | 覆盖排队「拆分 `agybridge/bridge.go`」并根治跨桥漂移 |
| 3 | 待探讨 | 抽离 `claudestore` 并把多引擎存储、子代理与强类型历史收口到统一 `harness` 接缝 | `Strong`（`local-substitutable`） | `helper/harness.go`、`storage*.go`、`subagent.go`、`history.go`、`coreapi/system.go` | Claude 存储混在 1.17 万行根包、6 处绕缝硬编码三引擎，三家 store 经无类型 `[]map[string]any` 二次转译 | 对应延后「存储页」「`helper/` 迁 `internal/`」及排队 Codex 子代理 |
| 4 | 待探讨 | 收窄 `helper/conv` 外部接缝并切断对 `agystore` 与 `hostlink` 的泄漏 | `Strong`（`in-process`） | `helper/conv/deps.go`、`conv.go`、`swarm.go`、`subagent*.go`、`helper/hostlink.go` | `conv.Deps` 膨胀到 26 个扁平回调，`conv` 反向导入 `agystore`，`hostlink.go` 为无价值 1:1 转发并多起 goroutine | 对应延后「解除核心双工具隐性二元假设」 |
| 5 | **已定稿** | 收拢 `hub` 五套分裂活跃对话状态表，统一前后台寻址、并发与错误回传 | `Strong`（`in-process`） | `hub/`、`hub/mobile/`、`windows/internal/ui/chatpage/`、`app/.../core/hub/`、`ios/Zeta/Core/` | `chat`/`bg`/`opening`/`forking`/`convs` 五表分裂导致遍历漏项，`inChat` 在异步吞错与同步阻塞间语义撕裂 | 直接消化排队「断线重连发消息丢失与失败回传」，并前置 `#6` / `#8` |
| 6 | 待探讨 | 重构 `hub/mobile` 状态投影与增量编码，消除破坏性读接口与 7 处手工字段镜像 | `Strong`（`in-process`） | `hub/mobile/state.go`、`delta.go`、`watchconv.go`、`mobile.go`、`composer.go` | `state()` 夹带破坏性消费与草稿切换副作用，大字段增量和退后台节流手工镜像 7 遍 | 对应排队「前后台统一推送通道」「下发 `needsDebian`」 |
| 7 | 待探讨 | 收口直连密钥认证、主机探测与主连接清理，拆除 `mobile`/`androidbridge` 重复与 `Prepare*` 闭包泄漏 | `Strong`（`ports & adapters`） | `client/sshlink/`、`hub/host/`、`hub/mobile/keys.go`、`hub/androidbridge/auth.go`、`hub/hub.go` | iOS 与 Android 各写一套 `appAuth`、探测分三条路径、4 对 `Prepare*` 清理闭包横穿三层 | 前置排队「两步 TOFU」与「本机目录拆开保存」 |
| 8 | 待探讨 | 将 Android 6 个宽 `Hub*Bridge`、三处对话镜像与手写 JSON 编解码收口到单一 `HubTransport` 接缝 | `Strong`（`ports & adapters`） | `app/.../core/HubHost.kt`、`ConversationHub.kt`、`Conversation.kt`、`core/hub/` | Kotlin 侧叠加 ~130 个透传方法、7 条执行器、4 个 `AtomicLong` epoch 与 2,500 行手写 JSON，迫使单测维护 `FakeCore` | 承接排队「单处当前对话状态」与延后「`core/hub/` 迁 `@Serializable`」 |
| 9 | 待探讨 | 深化 `hub/claudecfg` 并堵住 `"core"` 原始透传接缝，统一三端配置逻辑 | `Strong`（`ports & adapters`） | `hub/claudecfg/`、`hub/mobile/routes.go`、三端配置页面与 store | 无类型 `"core"` 透传导致 AgySettings diff、MCP 校验、权限单飞与 CLI 文案在三端重复超 1.4 万行且 iOS 已漂移 | 协同延后「默认思考强度文案」与先核实「配置读取重试」 |
| 10 | 待探讨 | 将跨端聊天展示与交互领域逻辑（Swarm、接管文案、回答图片、会话内 MCP）下沉进 `hub/chat` | `Strong`（`in-process`） | `hub/chat/` 及三端聊天/任务视图逻辑 | Swarm 告警归并与分词、别处运行接管文案、回答图片正则与回退（iOS 已漏）、会话内 MCP 面板三端重复抄写 | 协同排队「图片覆写旧图 / 产物内嵌图 / MCP 图」与报错人话 |
| 11 | 待探讨 | 经 `hub/mobile` 暴露已有的 `hub/dirpicker.State`，消除 Android 与 iOS 重复目录选择器状态机 | `Strong`（`ports & adapters`） | `hub/dirpicker/`、`hub/mobile/dirs.go`、`RemoteDirPickerState.kt`、`DirPickerStore.swift` | `hub/dirpicker` 已建成且 Windows 复用，但移动端接缝只给了底层 RPC，导致双端重写 570 行状态机并已漂移 | 前置排队「`--add-dir` 与定时/通知改用远程目录选择器」 |
| 12 | 待探讨 | 为 Android `PhoneTools` 屏幕自动化引入 `ScreenRuntime` 接缝，解耦全局单例并打通接口级测试 | `Strong`（`ports & adapters`） | `app/.../phone/PhoneTools*.kt`、`AgentDisplaySlot.kt` | 8 个文件直调无障碍/root/浏览器单例，单测只能测外抽纯函数碎片，真实盲点重读与切屏编排无法在 JVM 上经接口测试 | 协同先核实「虚拟屏偶发超时」与延后「拆出 Gradle 子模块」 |
| 13 | 待探讨 | 下沉 `hub.Devices` 18 方法宽接口至传输接缝，瘦身 `hub/host` 浅透传与 `hubtest` 假核心 | `Worth exploring`（`ports & adapters`） | `hub/hub.go`、`hub/host/`、`hub/connect.go`、`hub/hubtest/` | 宽接口混装 5 类职责导致 iOS 空实现、`hub/host` 浅转发与 ~940 行 `hubtest` 高层假核心漂移 | 协同排队「录音防漂移」与「合并重复测试辅助」，排在 `#7` 后 |
| 14 | 待探讨 | 重整 `helper/claudecfg` 权限接缝并把模式映射与 `host.Tracker` 工具分类收归 `harnessdef` 单一来源 | `Worth exploring`（`local-substitutable`） | `helper/claudecfg/harness.go`、`codex.go`、`codexbridge/modes.go`、`helper/host/tracker.go`、`helper/harnessdef/` | `codexSpec` 借壳 `agyPermissionsView` 架空 Codex 工具表，Codex 模式映射两处分叉，`host.Tracker` 漏掉 Codex 工具名 | 未登记盲区（协同排队「进程没了后台任务仍运行中」） |
| 15 | 待探讨 | 收口 Android `ChatScreen`/`SessionPane` 与 Windows `chatpage` 中与渲染纠缠的界面流转状态 | `Worth exploring`（`in-process`） | `ChatScreen.kt`、`SessionPane.kt`、`MessageActions.kt`、`windows/.../chatpage/` | 顶层渲染函数平铺 7–9 个布尔态、20 参透传与 11 回调壳，`SessionPane.kt` 逼近 2,000 行上限 | 排在 `#8` / `#10` 之后 |

---

## 二、已定稿方案

### #5 收拢 `hub` 五套分裂活跃对话状态表，统一前后台寻址、并发与错误回传

#### 1. 范围与不改边界
- **本次覆盖**：`hub/` 根包活跃对话管理（`hub.go`、`chat.go`、`open.go`、`fork.go`、`background.go`、`events.go`、`away.go`）、`hub/mobile/` 对话路由与错误出口、`windows/internal/ui/chatpage/`（19 处调用）、Android `HubConversationBridge.kt` 并发通道与锁收口、iOS `AppModel.swift` 与 `ComposerModels.swift` 异步派发。
- **本次明确不动**：
  - 不改 `helper/` 协议，暂不引入 `client_msg_id` 幂等键（原因见第 4 节实证边界）；
  - 不顺手重写 `hub/mobile/delta.go` 的大字段增量镜像与破坏性 `state()`（留给 `#6`）；
  - 不一次性拆除 Android 6 个宽 `Hub*Bridge` 与 2,500 行手写 JSON（留给 `#8`）。

#### 2. 现状根因与不改代价
- `Hub` 用 5 套结构管理同一批活跃对话：`h.chat`（前台槽）、`h.bg`（后台表）、`h.opening`（在途打开）、`h.forking`（在途分支）、`h.convs`（另加 `metaMu` 的旁表），`Chat`、`BackgroundSession`、`convMeta` 各自复制了一份元数据。
- 遍历全量活跃对话的逻辑四处漏项（`SetPhoneConfig`、`syncConvAway` 漏在途请求，`WaitChatReady` 只支持前台，`reopen` 与 `reopenBackground` 写两遍）。
- `hub/mobile/routes.go` 中同一条 `inChat` 路由按是否带 `conv_id` 呈现两种完全不同的语义：无 `conv_id` 时走 `runChatRoute` 入队即返回 `{ok: true}` 并把失败塞进全局 `c.problem`（`chat.failed`），导致 Android 已实现的 `Conversation.send` `onFailed` 回填逻辑拿不到错误；带 `conv_id` 时则同步阻塞且不等打开就绪。
- 若绕开 `#5` 直接修 `TODO.md` 中 L57/L58/L59，只会在五套表和双通道之上继续叠补丁，无法拆除下游 Android 侧围绕隐式前台与乱序快照堆出的 4 个 `AtomicLong` epoch 与文本去重。

#### 3. 定稿架构形状

1. **`hub/` 单一深度模块 `convTable`（活跃对话注册表）**
   - 以稳定 `convID` 为主键，统一保存所有活跃对话的生命周期状态、元数据（`Backend`、`Session`、`Key`、`Unattended`、`Handoff`、`Problem`、`CwdProblem`）、就绪等待者队列与 `*chat.Conversation`。
   - **视图焦点与保活策略显式解耦**：
     - `foregroundID` 仅表示聊天窗格当前看着哪条对话；
     - `keepAlive`（显式保活标记，定时任务、通知触发等后台托管对话置为真）独立控制离焦后的生命周期。普通对话离焦时按「忙时停放、闲时释放」处理；带 `keepAlive` 的对话即使被切进前台查看，切出后仍保留后台追踪直到结束或显式 `Leave`。
   - **消除 `fork` 抢先占位状态机**：`fork` 改为等待远端 `conv.fork` 成功后再切焦点，失败直接留在原对话向调用方返错——整套 `h.forking` / `forkingConv` / `detachChatForking` 抢先占位代码直接删除。
   - **收窄 `Hub` interface**：打开与分支入口统一返回稳定 `convID`；查询、等待与执行统一按 `convID` 寻址（`Conv`、`WaitReady`、`RunOnConv`、`RunOnConvThen`、`Focus`、`Leave`）；删除 `Chat()`、`RunChat`、`RunChatThen`、`WaitChatReady`、`BackgroundSend`/`BackgroundStop`/`BackgroundReplyPrompt`。全量遍历操作（`SetPhoneConfig`、`syncConvAway`、`connInUse`、重连恢复、删设备清理）全部只扫这一张表。

2. **统一 `hub/mobile` 路由与彻底废除全局 `c.problem`（`chat.failed`）**
   - 全部 `inChat` 路由、全部 `convBlocking` 路由（`codechanges`、`elicit`、`chat.take_recalled`、`chat.artifact_read`、`chat.mcp_*`、`chat.earlier`、`swarm.earlier`）、以及 `fork`、`composer.send`、`composer.take_recalled` 统一走同一个按 `conv_id`（空则解析为 `foregroundID`）查找并等待就绪的公共入口，并等待执行结果直接回传错误。
   - **彻底废除全局 `c.problem` / `chat.failed`**（消除双报与多会话并发下后台错误串台污染前台的问题）：`composer.send` 失败仍在 Go 侧 `putBack` 并向调用方返错；`fork` 与 `composer.take_recalled` 失败直接作为 RPC 错误回传调用方。
   - **收敛冗余 `bg.*` 路由**：删除 `bg.stop`、`bg.reply_prompt`、`bg.send`（`chat.send` 接受可选 `unattended`），只保留具备独立语义的 `bg.open_and_send`、`bg.leave`、`bg.list`、`bg.watch`。

3. **超时与防重边界**
   - Go 中枢用单一共享 `context`（总预算 30s）覆盖「`WaitReady` + 执行」，Android 单次 RPC 通道超时升至 45s（保证不出现管道先于中枢超时）。
   - 在 `Hub` 主循环内把「总预算超时 / 取消」与「启动执行 `do(ctx, conv)`」严格原子互斥——杜绝慢开或断线重连超时后晚发消息。
   - **暂不引入 `client_msg_id` 的实证依据**：经核查，`conv.send` 加内存去重窗口无法覆盖空白新对话首轮丢 `key` 与核心交班/重启，且需处理 `helper/conv` 起进程失败 / `unopened` / `!` 命令退回 `recalled` 时的去重摘除，以及三端输入框 `putBack` 合并新字时的 ID 失效状态机。收益边界与三端输入框改造成本不成比例，留待后续真遇到网络黑洞重发时再按协议加法补充。

4. **三端同步适配**
   - **Windows**：`windows/internal/ui/chatpage/` 的 19 处调用改写为显式持有并传入 `convID`，以 `RunOnConvThen(convID, ...)`（核对 `convID` 一致性）替代旧的 `h.chat == c` 指针比对防异步回调串页。
   - **Android（贴合多 Agent、多会话并发定位）**：`ZetaHubClient.call` 底层已按 `id` 多路复用并发，拆除 `HubConversationBridge` 单一全局 `rpcExecutor` 瓶颈，拆为三类通道：
     1. **单线有序控制通道**：`open`、`new`、`close`、`bg.watch`（Go 侧瞬时返回 `conv_id`，零阻塞，同时保护 `sentLiveWatch` 与焦点切换顺序）；
     2. **按 `convId` 分桶的有序写通道**：`chat.send`、`rewrite`、`regenerate`、`drop`、`restorecode`（跨会话完全并发、同会话严格保序）；
     3. **紧急交互直通通道**：`interrupt`、`steer`、`answer`、`elicit`、`chat.end`（绝不被同会话的慢发送卡住）；
     - 同步将 `idByConv`、`pendingOpenIds`、`nextOpenSeq` 统一收进 `mapLock` 消除并发数据竞争。
   - **iOS（严控无本地 Swift 编译器下的修改面）**：改动收口在 `AppModel.swift` 内部——保留现有 `perform` 签名（避免盲改 82 处 SwiftUI 视图调用点），内部对耗时命令自动切 `Task.detached` 执行并在出错时回 `@MainActor` 设置 `alert`；仅对有同步返回值的 `composer.send`（`ComposerModels.swift`）做最小范围异步化改造，并确保通过 `SwiftLint --strict`。

#### 4. 二阶效应与测试替换策略
- **测试替换（Replace, don't layer）**：
  - 在 `convTable` 与 `hub/mobile` 新 **interface** 上建立行为测试，重点覆盖：并发打开合并、前后台切焦点的 `keepAlive` 保留与普通对话离焦回收、`WaitReady` 超时与执行启动的原子互斥、`fork` 失败回传且原对话不动、多会话并发下 `interrupt`/`answer` 不被 `send` 阻塞、以及全量遍历不再遗漏在途对话。
  - 删除围绕 `c.problem`、`bg.send`/`bg.stop`/`bg.reply_prompt`、`reopenBackground` 与 `forkingConv` 的旧测试；同步更新 `hub/mobile/testdata/state_*.json` 与 Android `HubStateFixturesTest` 移除 `chat.failed`。
- **与 `TODO.md` 的销项与解锁关系**：
  - 落地合入后直接销掉 `TODO.md` 排队区「断线重连时发的消息被拒后丢掉，聊天操作的失败无法回传给调用方」；
  - 同步扫清排队区「聊天窗格对话与已订阅的后台对话统一走同一条推送通道」（`#6`）、「手机版对『聊天窗格当前是哪个对话』只保留一处状态维护」（`#8`）、「由中枢状态统一下发是否依赖 Debian 的标记」（`#6` / `#8`）以及先核实区「`new` 缺对话 ID 时 `blankOpening` 不复位」的上游阻塞。
