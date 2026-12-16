package com.dzshzx.zeta.core

import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.referentialEqualityPolicy
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.conv.AgentTreeMessageContent
import com.dzshzx.zeta.core.conv.AgentTreePage
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.BackgroundStatus
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.conv.ComposerPermission
import com.dzshzx.zeta.core.conv.ComposerSpeed
import com.dzshzx.zeta.core.conv.ConvImage
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.ConvSubagent
import com.dzshzx.zeta.core.conv.ConvView
import com.dzshzx.zeta.core.conv.CrewGroup
import com.dzshzx.zeta.core.conv.McpLogin
import com.dzshzx.zeta.core.conv.McpServer
import com.dzshzx.zeta.core.conv.SwarmCrew
import com.dzshzx.zeta.core.conv.SwarmEarlierReply
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.conv.WorkflowPage
import com.dzshzx.zeta.core.conv.WorkflowRun
import com.dzshzx.zeta.core.conv.singleChangeFrom
import com.dzshzx.zeta.core.hub.HubBackgroundInfo
import com.dzshzx.zeta.core.hub.HubBackgroundSendSpec
import com.dzshzx.zeta.core.hub.HubChatState
import com.dzshzx.zeta.core.hub.HubConversationOps
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.PhoneTools
import java.util.Base64
import java.util.UUID
import kotlin.concurrent.thread
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** 撤回放回输入框的一条消息：文字、图片附件、主机上的文件路径。 */
class QueuedMessage(
    val uuid: String,
    val text: String,
    val attachments: List<Attachment>,
    val files: List<String>,
)

/**
 * 一个对话：Go 共用中枢 `zeta-hub` 推来的对话状态镜像。所有状态变迁统一经 [ConversationReducer] 在不可变快照上顺序归约， 再按字段比对发布到独立的细粒度
 * `mutableStateOf` 状态槽，确保后台计算不乱序、流式出字只重组消息列表。状态只在主线程上改。
 */
class Conversation(
    private val store: ConversationStore,
    cwd: String,
    sessionId: String?,
    title: String,
    /** Claude Code 跑在哪台主机上（[Backends]）：手机里的 Debian 或某台远程主机。一个对话从头到尾都在同一台上。 */
    val backend: String = Backends.LOCAL,
    private val fork: Fork? = null,
    /** 新建对话初始选的工具（[Harnesses.ALL] 之一）。 */
    harness: String = Harnesses.DEFAULT,
) {
    /** 分支的来处：从 [source] 的条目 [last] 所在那一轮之后分支。 */
    class Fork(val source: Conversation, val last: String)

    /** 界面用的稳定标识；会话还没建立（没有 sessionId）时也要能区分。 */
    val key: String = sessionId ?: "new-" + UUID.randomUUID()

    private val initialPhase =
        if ((sessionId != null || fork != null) && store.convOps != null) {
            ConversationOpenPhase.OpeningSession
        } else {
            ConversationOpenPhase.Idle
        }

    @Volatile
    private var snapshot: ConversationSnapshot =
        ConversationSnapshot(
            key = key,
            initialCwd = cwd,
            initialSession = sessionId,
            initialTitle = title,
            initialHarness = Harnesses.normalize(harness),
            knownSession = sessionId,
            openPhase = initialPhase,
        )

    private val slots = PublishedSlots(snapshot)

    internal val toolDetailCache = ToolDetailCache()

    /** 核心推来的、合并到现在的样子（只读快照，供后台线程与测试读取）。 */
    val view: ConvView
        get() = snapshot.view

    internal val stateRevision: Long
        get() = snapshot.revision

    internal val lastProjectionSeq: Long
        get() = snapshot.lastProjectionSeq

    internal val isReleased: Boolean
        get() = slots.released

    internal val isConnected: Boolean
        get() = slots.connected

    val cwd: String
        get() = slots.cwd.ifEmpty { snapshot.initialCwd }

    /** 会话号：核心报的；还没打开时是打开用的那个。新对话第一条消息之前没有。 */
    val sessionId: String?
        get() = slots.session ?: snapshot.initialSession

    /** 标题：核心报的（改名后核心推来新的），还没报时是打开时列表里的。 */
    val title: String
        get() =
            slots.title.ifEmpty {
                if (sessionId == snapshot.initialSession) snapshot.initialTitle else ""
            }

    /**
     * 会话正被别处（比如终端里的 Claude Code）占着：不让发送，等用户把它接过来（[handoff]）或那边自己退出。以核心 conv.state 的 blocked 为准：
     * 打开时正被占着、起进程时才发现被占着都由核心置上，接过来以后由核心解开。
     */
    val blockedByExternal: Boolean
        get() = slots.blocked

    /** [blockedByExternal] 时占着会话的那边的样子（核心盯着、推来的）；还没查到时为 null。 */
    val occupant: Occupant?
        get() = slots.occupant

    /** [blockedByExternal] 时中枢算好的「别处运行」卡片；不 blocked 时为 null。 */
    val handoffCard: HandoffCard?
        get() = slots.handoff

    /** 把会话接过来（「别处运行」卡片的「接管」），经 Go 共用中枢 `handover`。 */
    val handoff = SessionHandoff(onHubHandOver = { hubBridge?.handOver(this) })

    /** 本对话当前绑定的中枢 `conv_id`（供按对话取图等 RPC 寻址）；尚未绑定时为 null。 */
    internal val hubConvId: String?
        get() = hubBridge?.convIdOf(this)

    private val hubBridge: HubConversationOps?
        get() = store.convOps

    val items: List<ChatItem>
        get() = withNotices(slots.viewItems)

    /** 毛玻璃冻结需要跟着正文变化，但折叠工作组内的非空白思考追加不影响它。 */
    internal val listItems: List<ChatItem>
        get() = withNotices(slots.listItems)

    /** 列表只订阅行结构。正在出字的回答和中间说明由可见行从 [listItems] 单独取最新正文。 */
    internal val messageRows: List<ChatItem>
        get() = withNotices(slots.messageRows)

    /** 本地通知只追加在末尾，取流式行时不用拼接通知列表。 */
    internal fun liveMessageAt(index: Int): ChatItem? = slots.listItems.getOrNull(index)

    private fun withNotices(base: List<ChatItem>): List<ChatItem> {
        val notices = slots.localNotices
        return if (notices.isEmpty()) base else base + notices
    }

    /** 按工作组与思考步骤 id 取完整实时思考正文（包含被 [listItems] 隔离的流式追加），仅在思考行展开且运行中时订阅。 */
    internal fun liveThinkingText(workId: String, stepId: String, fallback: String): String =
        slots.viewItems.findThinkingText(workId, stepId, fallback)

    /** 有没有条目。只在空和非空之间翻转时变：界面上只看有没有的地方读它，不随流式回答的每次更新重组。 */
    val hasItems by derivedStateOf {
        slots.messageRows.isNotEmpty() || slots.localNotices.isNotEmpty()
    }

    /** 在回答：核心说的，加上刚发出还没答的、这一轮的结束还没处理完的。 */
    val busy: Boolean
        get() = !slots.released && (slots.busyCore || slots.sending || slots.turnRunning)

    /** 协同工作板里正在工作的成员数（无存活进程时为 0）。 */
    val swarmWorkingCount: Int
        get() = if (slots.released || !slots.process) 0 else slots.swarm?.workingCount ?: 0

    /** 还在跑的后台任务数（优先使用中枢去重后的活跃任务数）。 */
    val backgroundTasks: Int
        get() =
            if (slots.released) 0
            else
                dedupActiveTasks(
                    activeTasks = slots.activeTasks,
                    process = slots.process,
                    tasks = slots.tasks,
                    swarm = slots.swarm,
                    agentTree = slots.agentTree,
                )

    /** 中枢算好的「后台与多代理」状态；释放后为空状态。 */
    val background: BackgroundStatus
        get() = if (slots.released) BackgroundStatus() else slots.background

    /** 对话还没有标题（[title] 是占位字或空串）：顶栏标题位改写「工具 · 模型」。 */
    val untitled: Boolean
        get() = slots.untitled || title.isBlank()

    /** 后台任务的清单和读到的输出，给后台任务面板看。 */
    val tasks = BackgroundTasks { if (slots.released) emptyList() else slots.tasks }

    val loadingHistory: Boolean
        get() =
            !hasItems &&
                (slots.loadingHistoryCore ||
                    (slots.openingSession && !slots.everOpened && snapshot.initialSession != null))

    /** 会话记录里还没载入的更早事件数；全载入了（或是新对话）为 null。往上翻时用 [loadEarlier] 一页页接到前面。 */
    val earlier: Int?
        get() = slots.earlier.takeIf { it > 0 }

    /** 还没载入的更早记录条数。 */
    val skippedHistory: Int
        get() = slots.earlier

    val earlierState: EarlierState
        get() = slots.earlierState

    /** Claude 当前的任务清单（核心归并好的，连同没载入的更早历史）；没有清单时为 null。 */
    val todos: TodoList?
        get() = slots.todos

    /** 在等用户回应的请求（工具确认、计划审批、问题、MCP 表单），按到达顺序，界面一次弹第一个（[pending]）。 */
    val prompts: List<UserPrompt>
        get() = if (slots.released) emptyList() else slots.prompts

    /** 界面上现在要弹的那个请求。 */
    val pending: UserPrompt?
        get() = prompts.firstOrNull()

    /** 对话在进行：在回答、等你确认，或者还有后台任务在跑。结束进程会打断它，批量删除、切环境、换账号都要等它。 */
    val active: Boolean
        get() = busy || pending != null || backgroundTasks > 0

    /** 还没开始的新对话：没有会话号、没有内容、没在跑。 */
    val notStarted: Boolean
        get() = sessionId == null && !hasItems && !active

    /** 这个对话用的命令行工具（[Harnesses.ALL] 之一）。 */
    val harness: String
        get() = if (slots.everOpened) slots.harness else slots.initialHarness

    /** 可以切换工具：连上中枢前按尚未开始的空白新对话判定，连上后以中枢 `can_switch_harness` 与本地无条目共同约束。 */
    val canSwitchHarness: Boolean
        get() =
            !slots.released &&
                !hasItems &&
                if (slots.everOpened) slots.canSwitchHarness
                else sessionId == null && !isProcessAlive && !active

    /** 可以改新对话启动项：连上中枢前按尚未开始的空白新对话判定，连上后以中枢 `composer.can_edit_launch` 与本地无条目共同约束。 */
    val canEditLaunch: Boolean
        get() =
            !slots.released &&
                !hasItems &&
                if (slots.everOpened) slots.canEditLaunch
                else sessionId == null && !isProcessAlive && !active

    /** 打开、登记这个对话用的标识：会话号，新对话还没有会话号时用 [key]。 */
    val openKey: String
        get() = sessionId ?: key

    /** 这个对话指定的模型（"default" 是 Claude Code 的默认模型）；null 是不指定。界面显示的是 [shownModelName]。 */
    val model: String?
        get() = slots.model

    /** Claude Code 报的、这个对话实际在用的模型；还不知道时是 null。 */
    val reportedModel: String?
        get() = slots.reportedModel

    /** 中枢算好的模型菜单、可用性与当前模型展示（`composer.model`）。 */
    val composerModel: ComposerModelMenu
        get() = slots.composerModel

    /** 顶栏和胶囊写中枢解析的实际模型名。 */
    val shownModelName: String
        get() = slots.composerModel.chosenName.ifEmpty { Strings.chatModel() }

    val effortModes: List<Pair<String, String>>
        get() = slots.effortModes

    /** 当前模型支持的思考强度档位（中枢 `composer.effort_levels`）；null 表示未推来（按全档），空列表表示不可调。 */
    val effortLevels: List<String>?
        get() = slots.effortLevels

    /** 思考强度菜单里的 Ultracode 开关（中枢 `composer.ultracode`）：null 是不给开关，否则是开着没有。 */
    val ultracode: Boolean?
        get() = slots.ultracode

    /** 思考强度菜单里的速度档（中枢 `composer.speed`），Codex 对话才有。 */
    val speed: ComposerSpeed
        get() = slots.speed

    /** 用户在这个对话里的权限模式；null 是还没选过、也还没报过。 */
    val permissionMode: String?
        get() = slots.mode.user.ifEmpty { null }

    /** 输入栏显示的权限模式：核心算好的（这个对话的，没有时是 Claude Code 设置里的默认）。核心还没推来（新对话还没打开）、 或它读不到默认值时，用这边读到的那台主机的默认。 */
    val shownPermissionMode: String?
        get() =
            slots.mode.shown.ifEmpty { null }
                ?: store.deviceSettings.defaultPermissionMode(backend, harness)

    /**
     * 权限模式按钮上显示的字（中枢按工具和界面语言出好：未选时 Claude 为「默认权限」、Antigravity 为「默认模式」）；中枢未推来模式但本端已有主机默认模式时，从
     * [permissionModes] 查找其标签（找不到为空，由界面按本地标签兜底）。
     */
    val permissionModeLabel: String
        get() {
            if (slots.mode.shown.isNotEmpty()) return slots.modeLabel
            val fallback =
                store.deviceSettings.defaultPermissionMode(backend, harness)
                    ?: return slots.modeLabel
            return slots.modes.firstOrNull { it.first == fallback }?.second.orEmpty()
        }

    /** 这个对话的工具能选的模式（中枢给的，名字已按界面语言出好）；中枢还没推来时是空的。 */
    val permissionModes: List<Pair<String, String>>
        get() = slots.modes

    /** 逐项权限和这个对话里选的（中枢给的）；没有的工具是空的。 */
    val permissions: List<ComposerPermission>
        get() = slots.permissions

    /** Antigravity 对话的本对话全部放行（开着、是否锁定，核心定好）；Claude Code 对话和还没推来时为 null。 */
    val allowAll: AllowAll?
        get() = slots.allowAll

    /** 思考强度；null 表示不指定，沿用 Claude Code 自己的设置。 */
    val effort: String?
        get() = slots.effort

    /** 实际生效的思考强度（中枢 `composer.applied_effort`）；还没有时为 null。 */
    val appliedEffort: String?
        get() = slots.appliedEffort

    /** 上下文占用与用量视图（中枢格式化好的）。 */
    val usage: UsageView
        get() = slots.usage

    /** 排队中的消息。 */
    val queued: List<ConvMessage>
        get() = slots.queued

    /** 用户点了“立即插话”，还没有结果。 */
    val steering: Boolean
        get() = slots.steering

    /** 输入栏提示的斜杠命令和技能：核心给的，还没起过进程时是核心按工作目录记着的上一份。 */
    val commands: List<SlashCommand>
        get() = slots.commands

    /** 有撤回的消息等输入框取走（[takeRecalled]）；界面拿它当重取的键，没有时为 null。 */
    val recalled: Any?
        get() = slots.localRecalled ?: slots.recalledCore

    /** 和主机的连接断了、正在重连。这时那边的进程照样在跑，这边只是等着：不为它持有唤醒锁（[ConversationStore.onActivityChanged]）。 */
    val offline: Boolean
        get() = slots.everOpened && !slots.released && !slots.connected

    /** 进行中的临时状态（比如网络出错正在重试、连接断了），显示在等待指示旁边。 */
    val status: String?
        get() = slots.statusText.ifEmpty { null } ?: offlineText()

    /** 中枢算好的当前轮次占用原因摘要（未在回答、已断线重连或未下发时为 null，避免断线期间陈旧状态条掩盖重连提示）。 */
    val turnActivity: com.dzshzx.zeta.core.conv.TurnActivity?
        get() = if (busy && !offline) slots.turnActivity else null

    private fun offlineText(): String? {
        if (!offline) return null
        val reason = slots.problem
        val host = store.deviceSettings.backendName(backend)
        return reason?.takeIf { it.isNotEmpty() }?.let { Strings.coreConvOfflineWhy(host, it) }
            ?: Strings.coreConvOffline(host)
    }

    /** 最近一次有动静的时刻（核心记的，Unix 毫秒），界面据此显示“已等待多久”。还没有过、或刚发出消息核心还没答（这时核心那份还是上一次的）时为 null。 */
    val lastActivityAt: Long?
        get() = slots.lastActivity.takeIf { it > 0 && !slots.sending }

    /** 正在等 Claude Code 剪会话或还原代码（核心说的，谁发起的都算）：这期间输入栏不收字。 */
    val rewinding: Boolean
        get() = !slots.released && slots.rewinding

    /** 接着的托管进程的标识（核心报的），没接着进程时为 null。 */
    val hostKey: String?
        get() = if (slots.released) null else slots.hostKey

    /** 现在能不能编辑、重新生成、删除一轮或分支（核心说的）。 */
    val canRewind: Boolean
        get() = !slots.released && slots.canRewind

    /** 这个会话的手机工具（各有各的后台屏幕）；真机上始终是 [PhoneTools]，测试可经 [PhoneRegistry] 注入假 [PhoneSession]。 */
    val phoneSession: PhoneSession? = store.phoneRegistry.phoneFor(openKey, backend)

    internal val phoneTools: PhoneTools? = phoneSession as? PhoneTools

    /** 这个对话的手机工具：手机端每个对话都有。 */
    val phone: PhoneTools
        get() = checkNotNull(phoneTools) { "Conversation is not bound to PhoneTools" }

    /** 顶部状态胶囊看到的这个对话（真机对话非空；注入假 [PhoneSession] 的测试为 null）。 */
    internal val overlay: ConversationFocus? = phoneTools?.let {
        store.overlayFactory(store, this, it)
    }

    /** 接着 Claude Code 进程。 */
    val isProcessAlive: Boolean
        get() = !slots.released && slots.process

    /** 当前是否存在可结束的存活进程或外部占用（由中枢 `can_end` 给出）。 */
    val canEnd: Boolean
        get() = !slots.released && slots.canEnd

    /**
     * 正跑着这个对话的后台运行（定时任务、通知触发）：ScheduleRunner 发起后台发送前挂上，跑完摘掉；平常为 null。 挂着时完成和确认提醒由 ScheduleRunner
     * 发（带任务名），TurnAlerts 只看这个标记。手机工具上同步挂一份（[PhoneSession.unattended]）。在主线程上读写。
     */
    var unattended: Unattended? = null
        set(value) {
            field = value
            phoneSession?.unattended = value
        }

    private var subagents by mutableStateOf<Map<String, ConvSubagent>>(emptyMap())

    private var subagentListViews by mutableStateOf<Map<String, ConvSubagent>>(emptyMap())

    private var subagentVersion by mutableIntStateOf(0)

    /** 看着的协同工作板快照（中枢 `swarm` 返回的合并并本地化好的只读快照）。 */
    var swarmBoard by mutableStateOf<SwarmPage?>(null)
        private set

    /** 看着的多代理执行树看板快照（中枢 `agent_tree` 返回的投影并本地化好的只读快照）。 */
    var agentTreeBoard by mutableStateOf<AgentTreePage?>(null)
        private set

    /** 看着的那次工作流的页面（中枢 `workflow`）。 */
    var workflowPage by mutableStateOf<WorkflowPage?>(null)
        private set

    private val main = MainHandler()

    /**
     * 空白新对话还没在中枢里打开过时请求中枢打开，好让中枢推来模型菜单、思考强度档位与权限模式。只有当前对话才开：中枢把 `new`
     * 开出来的对话当成聊天窗格里的那个，已经被换走的空白对话再去开，会把换上来的对话顶掉。
     */
    internal fun ensureOpened() {
        if (this !== store.current) return
        val cur = snapshot
        if (
            cur.everOpened ||
                cur.openPhase != ConversationOpenPhase.Idle ||
                sessionId != null ||
                fork != null
        ) {
            return
        }
        val bridge = hubBridge ?: return
        reduceAndPublish(ConversationEvent.BeginBlankOpen)
        bridge.startNew(this, backend, cwd, harness) {
            reduceAndPublish(ConversationEvent.BlankOpenFailed)
        }
    }

    internal fun onBlankOpened() {
        reduceAndPublish(ConversationEvent.BlankOpenSucceeded)
    }

    internal fun onHubBound() {
        reduceAndPublish(ConversationEvent.HubBound)
    }

    /** 提前起好进程、不发消息（`chat.prepare`）。 */
    fun prepare() {
        if (blockedByExternal) return
        hubBridge?.prepare(this)
    }

    /** 结束背后的进程，留在当前对话页（等价于终端里的 `/exit`）；需要确认时经 [onConfirm] 交回确认文案。返回是否已向中枢发出。 */
    fun endProcess(
        confirmed: Boolean = false,
        onConfirm: (ActionConfirm) -> Unit = {},
    ): Boolean = hubBridge?.end(this, confirmed, onConfirm, ::notice) == true

    /** 结束背后的进程并释放当前对话对象（删除、收尾或切走强制结束时）。 */
    fun shutdown() = release(end = true)

    /** 同 [shutdown]，结束进程的请求发完后在后台线程执行 [after]。在主线程上调用。 */
    fun shutdown(after: () -> Unit) {
        val bridge = hubBridge
        release(end = true)
        thread(name = "zeta-conv-after", isDaemon = true) {
            bridge?.awaitIdle()
            runCatching(after)
        }
    }

    /** 这边不再拿着对话（`close` / `bg.leave`）：闲着收掉、切走、换连法、换环境时。 */
    fun leave() = release(end = false)

    /** 本地断开追踪并清掉电话与子代理引用，不向中枢发 `close` 或 `bg.leave`（由中枢整端收掉时调用）。 */
    internal fun detachLocally() {
        reduceAndPublish(ConversationEvent.DetachLocally(unattended != null))
    }

    private fun release(end: Boolean) {
        val effects = reduceAndPublish(ConversationEvent.ReleaseRequested(unattended != null))
        if (!effects.releaseAccepted) return
        hubBridge?.let { bridge ->
            when {
                this !== store.current -> bridge.leaveBackground(this, force = end)
                end -> bridge.endCurrent()
                else -> bridge.closeCurrent()
            }
        }
    }

    internal fun notice(text: String) {
        reduceAndPublish(
            ConversationEvent.LocalNoticeAdded(
                NoticeItem("local-" + UUID.randomUUID(), text, error = true),
            ),
        )
    }

    /** 用户自己发的消息。[files] 是已经复制进对话所在主机的附件路径；交互式 `/exit` 若需确认经 [onConfirmEnd] 交回确认文案。 */
    fun send(
        text: String,
        attachments: List<Attachment> = emptyList(),
        files: List<String> = emptyList(),
        attachmentCount: Int = attachments.size + files.size,
        onConfirmEnd: (ActionConfirm) -> Unit = {},
    ) {
        if (text.isBlank() && attachments.isEmpty() && files.isEmpty()) return
        reduceAndPublish(ConversationEvent.SendStarted)
        val images = attachments.map { ConvImage(it.mediaType, it.base64, it.original.orEmpty()) }
        val bridge = hubBridge
        if (bridge == null) {
            failLocalSend(Strings.coreConvHostLost(), text, attachments, files)
            return
        }
        bridge.send(
            conversation = this,
            text = text,
            images = images,
            files = files,
            attachmentCount = attachmentCount,
            onFailed = { reason -> failLocalSend(reason, text, attachments, files) },
            onConfirmEnd = onConfirmEnd,
            onDone = { reduceAndPublish(ConversationEvent.SendSucceeded) },
        )
    }

    private fun failLocalSend(
        reason: String,
        text: String,
        attachments: List<Attachment>,
        files: List<String>,
    ) {
        val putBack = QueuedMessage(UUID.randomUUID().toString(), text, attachments, files)
        val notice =
            NoticeItem("local-" + UUID.randomUUID(), Strings.coreConvNotSent(reason), error = true)
        reduceAndPublish(ConversationEvent.SendFailed(notice, putBack))
    }

    /** 取走撤回放回输入框的那条（核心的经 conv.take_recalled 取，图片解出预览）；没有时是 null。 */
    suspend fun takeRecalled(): QueuedMessage? {
        snapshot.localRecalled?.let {
            reduceAndPublish(ConversationEvent.LocalRecalledTaken)
            return it
        }
        if (slots.recalledCore == null) return null
        val bridge = hubBridge ?: return null
        return withContext(Dispatchers.IO) {
            runCatching { bridge.takeRecalled(this@Conversation) }.getOrNull()?.let(::queuedOf)
        }
    }

    private fun queuedOf(message: ConvMessage): QueuedMessage =
        QueuedMessage(
            message.uuid,
            message.text,
            message.images.mapNotNull { image ->
                runCatching { Base64.getDecoder().decode(image.data) }
                    .getOrNull()
                    ?.let {
                        Attachments.restore(
                            UUID.randomUUID().toString(),
                            image.mediaType,
                            it,
                            image.original.ifEmpty { null },
                        )
                    }
            },
            message.files,
        )

    /** 停止：排队的消息一并撤回放回输入框，打断当前这一轮，等着的确认和手机操作一并作废。 */
    fun interrupt() {
        hubBridge?.interrupt(this)
    }

    /** 立即插话，同终端里排队提示上的 send now。 */
    fun steerNow() {
        if (!busy || queued.isEmpty() || steering) return
        hubBridge?.steer(this)
    }

    /** 撤回一条排队消息；[recall] 时放回输入框，否则直接丢掉。 */
    fun cancelQueued(uuid: String, recall: Boolean) {
        hubBridge?.cancelQueued(this, uuid, recall)
    }

    /** 一键压缩：和在输入框里发 /compact 一样，只是聊天里不留这条命令。 */
    fun compact() {
        hubBridge?.compact(this)
    }

    /** 编辑：丢掉 [target] 这条用户消息和之后的内容，从那里用新消息接着跑。 */
    fun rewrite(
        target: UserItem,
        text: String,
        attachments: List<Attachment> = emptyList(),
        files: List<String> = emptyList(),
    ) {
        if (text.isBlank() && attachments.isEmpty() && files.isEmpty()) return
        val images = attachments.map { ConvImage(it.mediaType, it.base64, it.original.orEmpty()) }
        hubBridge?.rewrite(this, target.id, text, images, files)
    }

    /** 删除 [target] 开始的这一轮和之后的内容（只剪不发）。 */
    fun dropFrom(target: UserItem) {
        hubBridge?.drop(this, target.id)
    }

    /** 还原 [target] 之前的代码会动到哪些文件（只看不改），结果交给 [onResult]（主线程）。 */
    fun previewCodeRewind(target: UserItem, onResult: (CodeRewind.Changes?) -> Unit) {
        val bridge = hubBridge
        if (bridge == null) {
            onResult(null)
            return
        }
        bridge.codeChanges(this, target.id, onResult)
    }

    /** 把文件改回 [target] 这条消息之前的样子；[drop] 时还原成了接着删这一轮。 */
    fun restoreCode(target: UserItem, drop: Boolean = false) {
        hubBridge?.restoreCode(this, target.id, drop)
    }

    /** 重新生成：照 [target] 原样重发，丢掉它之后的内容；[withCode] 时先还原代码。 */
    fun regenerate(target: UserItem, withCode: Boolean = false) {
        hubBridge?.regenerate(this, target.id, withCode)
    }

    /** 接着 [other] 当前选中的工具：还没开始的新对话按新的默认工作目录重建时（[ConversationStore.renewBlank]）。 */
    internal fun takeChoicesFrom(other: Conversation) {
        reduceAndPublish(ConversationEvent.InitialHarnessUpdated(other.harness))
    }

    /** 切换尚未开始的新对话所用的工具（[Harnesses.ALL] 之一），经中枢 `composer.harness` 推送新状态。 */
    fun setHarness(value: String) {
        val normalized = Harnesses.normalize(value)
        if (!canSwitchHarness || normalized == harness) return
        hubBridge?.setHarness(this, normalized)
    }

    /** 新对话的启动项 `--agent`（两种工具都有）；没设时为空。 */
    val launchAgent: String
        get() = slots.agent.orEmpty()

    /** 新对话的启动项 `--add-dir`（两种工具都有）。 */
    val launchExtraDirs: List<String>
        get() = slots.extraDirs

    /** Antigravity 新对话的启动项 `--sandbox`。 */
    val agySandbox: Boolean
        get() = slots.sandbox

    val artifacts: List<ArtifactInfo>
        get() = slots.artifacts

    /** 「复制会话链接」放进剪贴板的文字（中枢按对话状态给的）；还没有会话号时为空，菜单里不显示这一项。 */
    val sessionLink: String
        get() = slots.sessionLink

    val swarm: SwarmState?
        get() = slots.swarm

    /** 多代理执行树慢变摘要（`conv.state.agent_tree`）。 */
    val agentTree: ChatAgentTree?
        get() = slots.agentTree

    /** 对话里的各次工作流，新的在前。 */
    val workflows: List<WorkflowRun>
        get() = slots.workflows

    /** 对话里的协同队伍；没派过时为 null。 */
    val crewRecords: Map<String, CrewGroup>
        get() = slots.crewRecords

    val swarmCrew: SwarmCrew?
        get() = slots.swarmCrew

    /** 设新对话的启动项（对话开始前才行）。[sandbox] 只有 Antigravity 有，Claude Code 对话传 null。 */
    fun setLaunchOptions(agent: String, dirs: List<String>, sandbox: Boolean?) {
        hubBridge?.setLaunchOptions(this, agent, dirs, sandbox)
    }

    private val mcpBridge: HubConversationOps
        get() = hubBridge ?: error(Strings.coreConvHostLost())

    fun mcpStatus(): List<McpServer> = mcpBridge.mcpStatus(this)

    fun mcpToggle(name: String, enabled: Boolean): List<McpServer> =
        mcpBridge.mcpToggle(this, name, enabled)

    fun mcpReconnect(name: String): List<McpServer> = mcpBridge.mcpReconnect(this, name)

    fun mcpLogout(name: String): List<McpServer> = mcpBridge.mcpLogout(this, name)

    fun mcpLogin(name: String): McpLogin = mcpBridge.mcpLogin(this, name)

    fun mcpLoginCallback(name: String, callbackUrl: String): List<McpServer> =
        mcpBridge.mcpLoginCallback(this, name, callbackUrl)

    fun readArtifact(name: String): ArtifactContent? = hubBridge?.readArtifact(this, name)

    /** 用户在这个对话里选了模型（[value] 是选择器里的值，null 或 "default" 是默认模型），只管这个对话。 */
    fun chooseModel(value: String?) {
        hubBridge?.setModel(this, value)
    }

    /** 思考强度：只管这个对话，null 回到默认设置。 */
    fun chooseEffort(value: String?) {
        hubBridge?.setEffort(this, value)
    }

    /** 用户在思考强度菜单里开关 Ultracode（每个任务都用 Workflow 编排多个子代理）：只管本次会话进程，进程结束就关。 */
    fun setUltracode(on: Boolean) {
        hubBridge?.setUltracode(this, on)
    }

    /** 用户在思考强度菜单里选 Codex 的速度档：只管这个对话，下一轮起生效。 */
    fun chooseSpeed(value: String) {
        hubBridge?.setSpeed(this, value)
    }

    /** 用户在输入栏选的权限模式：只管这个对话，之后按它跑。 */
    fun choosePermissionMode(value: String) {
        hubBridge?.setMode(this, value)
    }

    /** 用户在输入栏选了逐项权限 [key] 的 [value]：只管这个对话，已经选中的再选一次是取消（中枢算）。 */
    fun togglePermission(key: String, value: String) {
        hubBridge?.togglePermission(this, key, value)
    }

    /** 用户在输入栏开关 Antigravity 对话的本对话全部放行：只管这个对话，不改设置；锁定时核心照样开着。 */
    fun setAllowAll(on: Boolean) {
        hubBridge?.setAllowAll(this, on)
    }

    /** 后台发送发起前由 [ConversationStore.runInBackground] 标记发送中并记录当前归约修订号。 */
    internal fun beginBackgroundSend(): Long {
        reduceAndPublish(ConversationEvent.BackgroundSendStarted)
        return snapshot.revision
    }

    /** 后台发送请求完成后清除发送中标记，必要时补记错误提示；返回忙闲状态是否变化（[notify] 为 true 时立即广播）。 */
    internal fun finishBackgroundSend(
        error: String?,
        recordErrorNotice: Boolean,
        notify: Boolean = true,
    ): Boolean {
        val notice =
            if (error != null && recordErrorNotice) {
                NoticeItem(
                    "local-" + UUID.randomUUID(),
                    Strings.coreConvNotSent(error),
                    error = true,
                )
            } else {
                null
            }
        val effects =
            reduceAndPublish(
                ConversationEvent.BackgroundSendFinished(notice),
                suppressStateBroadcast = !notify,
            )
        return effects.busyChanged
    }

    internal fun recordBackgroundSendError(reason: String) {
        val notice =
            NoticeItem("local-" + UUID.randomUUID(), Strings.coreConvNotSent(reason), error = true)
        reduceAndPublish(ConversationEvent.BackgroundSendRejected(notice))
    }

    /**
     * 不经聊天页开这个新对话并发出第一条（数字助理与测试共用），中枢的聊天窗不换：[model]、[effort] 随打开的请求一起带上（null 时跟随工具自己的设置）， [hint]
     * 追加进系统提示。统一走 [ConversationStore.runInBackground]。
     */
    fun startOutsideChat(
        text: String,
        attachments: List<Attachment>,
        model: String?,
        effort: String?,
        hint: String,
    ) {
        val spec =
            HubBackgroundSendSpec(
                backend = backend,
                cwd = cwd,
                harness = harness,
                model = model.orEmpty(),
                effort = effort.orEmpty(),
                hint = hint,
                text = text,
                images =
                    attachments.map { ConvImage(it.mediaType, it.base64, it.original.orEmpty()) },
            )
        store.runInBackground(BackgroundRunRequest(conversation = this, spec = spec))
    }

    /** 回应一次工具确认、计划审批或提问。 */
    fun reply(
        request: PermissionRequest,
        reply: PermissionReply,
        onDone: ((Boolean) -> Unit)? = null,
    ) {
        hubBridge?.answer(this, request.requestId, reply, onDone) ?: onDone?.invoke(false)
    }

    /** 回应一次跨对话入站扣留确认（放行、始终放行或丢弃）。 */
    fun replyPeerHold(request: PeerHoldRequest, reply: PermissionReply) {
        hubBridge?.answer(this, request.requestId, reply)
    }

    /** 回应一次 MCP 服务器的表单或网址。 */
    fun answerElicitation(
        request: ElicitationRequest,
        action: String,
        values: Map<String, List<String>>? = null,
        onErrors: (Map<String, String>) -> Unit = {},
    ) {
        hubBridge?.elicit(this, request.requestId, action, values, onErrors)
    }

    /** 停掉后台任务 [id]。 */
    fun stopTask(id: String) {
        if (!isProcessAlive) return
        hubBridge?.stopTask(this, id)
    }

    /** 任务详情开着（[watching]）时订阅后台命令输出，关了就停。 */
    fun watchTaskOutput(id: String, watching: Boolean) {
        if (!watching || isProcessAlive) hubBridge?.watchTaskOutput(this, id, watching)
    }

    /** 载入更早的一页，接到列表前面；[rest] 时一次载完剩下的全部。 */
    fun loadEarlier(rest: Boolean = false) {
        if (earlier == null || earlierState == EarlierState.Loading || loadingHistory) return
        val bridge = hubBridge ?: return
        reduceAndPublish(ConversationEvent.EarlierStateUpdated(EarlierState.Loading))
        bridge.loadEarlier(this, rest) { failure ->
            val next =
                when (failure) {
                    null -> EarlierState.Idle
                    else ->
                        EarlierState.Failed(
                            failure.message ?: Strings.coreConvNoEarlier(),
                            retry = (failure as? ServeError)?.code != HISTORY_CHANGED,
                        )
                }
            reduceAndPublish(ConversationEvent.EarlierStateUpdated(next))
        }
    }

    internal fun setEarlierState(state: EarlierState) {
        reduceAndPublish(ConversationEvent.EarlierStateUpdated(state))
    }

    /** 子代理查看页要看的那个子代理此刻的样子；还没推来时为 null。可观察。 */
    fun subagent(toolUseId: String): ConvSubagent? = subagents[toolUseId]

    /** 供子代理详情页列表订阅的过滤快照：折叠思考或已有非空流式正文纯追加期间保持引用稳定。 */
    internal fun subagentListView(toolUseId: String): ConvSubagent? = subagentListViews[toolUseId]

    internal fun subagentLiveVersion(): Int = subagentVersion

    /** 按工作组与步骤 id 取子代理的完整实时思考正文，仅在对应思考行展开且运行中时订阅。 */
    internal fun liveSubagentThinkingText(
        toolUseId: String,
        workId: String,
        stepId: String,
        fallback: String,
    ): String = subagents[toolUseId]?.items?.findThinkingText(workId, stepId, fallback) ?: fallback

    /** 按下标优先、其次按条目 id 取子代理的最新展示正文，供流式回答或中间说明直接订阅。 */
    internal fun liveSubagentItemText(toolUseId: String, index: Int, item: ChatItem): String {
        val items = subagents[toolUseId]?.items ?: return item.itemDisplayText()
        val live =
            items.getOrNull(index)?.takeIf { it.id == item.id && it.javaClass == item.javaClass }
                ?: items.lastOrNull { it.id == item.id && it.javaClass == item.javaClass }
                ?: return item.itemDisplayText()
        return live.itemDisplayText()
    }

    /** 查看页可见（[watching]）时订阅或暂停这个子代理的远端推送；离开页面再调用 [clearSubagent] 清理本地缓存。 */
    fun watchSubagent(toolUseId: String, watching: Boolean) {
        hubBridge?.watchSubagent(this, toolUseId, watching)
    }

    /** 离开子代理查看页或重试重读时清理本地缓存。 */
    fun clearSubagent(toolUseId: String) {
        subagents = subagents - toolUseId
        subagentListViews = subagentListViews - toolUseId
        subagentVersion++
    }

    internal fun coreSubagent(subagent: ConvSubagent) {
        main.post { applySubagent(subagent) }
    }

    internal fun applySubagent(subagent: ConvSubagent) {
        val current = subagents[subagent.toolUseId]
        val prevView = subagentListViews[subagent.toolUseId]
        if (current != null && prevView != null && sameSubagent(current, subagent)) {
            return
        }
        subagents = subagents + (subagent.toolUseId to subagent)
        subagentVersion++
        if (
            prevView == null || classifySubagentChange(prevView, subagent) == SubagentChange.Other
        ) {
            subagentListViews = subagentListViews + (subagent.toolUseId to subagent)
        }
    }

    /** 看板可见（[watching]）时订阅或暂停协同工作板远端推送；离开页面再调用 [clearSwarmBoard] 清理本地缓存。 */
    fun watchSwarm(watching: Boolean, member: String = "") {
        hubBridge?.watchSwarm(this, watching, member)
    }

    /** 离开协同工作板页面时清理本地缓存快照。 */
    fun clearSwarmBoard() {
        swarmBoard = null
    }

    /** 看板可见（[on]）时订阅或暂停多代理执行树远端推送；离开页面再调用 [clearAgentTreeBoard] 清理本地缓存。 */
    fun watchAgentTree(on: Boolean, nodeId: String = "") {
        hubBridge?.watchAgentTree(this, on, nodeId)
    }

    /** 离开多代理执行树页面时清理本地缓存快照。 */
    fun clearAgentTreeBoard() {
        agentTreeBoard = null
    }

    /** 工作流页可见（[on]）时订阅或暂停 [runId] 这一次的进展；离开页面再调用 [clearWorkflowPage] 清理本地缓存。 */
    fun watchWorkflow(runId: String, on: Boolean) {
        hubBridge?.watchWorkflow(this, runId, on)
    }

    /** 离开工作流页时清理本地缓存快照。 */
    fun clearWorkflowPage() {
        workflowPage = null
    }

    /** 按节点筛选刷新多代理执行树看板快照（空串表示全部）。 */
    fun fetchAgentTreeBoard(nodeId: String = "") {
        hubBridge?.fetchAgentTree(this, nodeId)
    }

    /** 按需拉取执行树内单条消息的全文（`agent_tree.message` RPC）。 */
    fun loadAgentTreeMessage(
        nodeId: String,
        messageId: String,
        onDone: (AgentTreeMessageContent?, Throwable?) -> Unit,
    ) {
        val bridge = hubBridge
        if (bridge == null) {
            onDone(null, IllegalStateException(Strings.coreConvHostLost()))
            return
        }
        bridge.loadAgentTreeMessage(
            conversation = this,
            nodeId = nodeId,
            messageId = messageId,
            onResult = onDone,
        )
    }

    /** 不在聊天页上时也要中枢推这个对话的实时内容（条目、忙闲、确认）：开始看时 [watching] 为真，不看了为假，和开始时成对调用。 */
    fun watchLive(watching: Boolean) {
        hubBridge?.watchLive(this, watching)
    }

    /** 按成员筛选刷新看板快照（空串表示全部）。 */
    fun fetchSwarmBoard(member: String = "") {
        hubBridge?.fetchSwarm(this, member)
    }

    /** 拉取更早消息板帖子。 */
    fun loadSwarmEarlier(
        beforeSeq: Int = 0,
        limit: Int = 0,
        member: String = "",
        onDone: (SwarmEarlierReply?, Throwable?) -> Unit = { _, _ -> },
    ) {
        val bridge = hubBridge
        if (bridge == null) {
            onDone(null, IllegalStateException(Strings.coreConvHostLost()))
            return
        }
        bridge.loadSwarmEarlier(
            conversation = this,
            beforeSeq = beforeSeq,
            limit = limit,
            member = member,
            onResult = onDone,
        )
    }

    /** 定位消息板中的 `#序号`（落在省略区间时中枢自动补拉并合并）。 */
    fun locateSwarmSeq(
        seq: Int,
        member: String = "",
        onDone: (SwarmEarlierReply?, Throwable?) -> Unit,
    ) {
        val bridge = hubBridge
        if (bridge == null) {
            onDone(null, IllegalStateException(Strings.coreConvHostLost()))
            return
        }
        bridge.loadSwarmEarlier(
            conversation = this,
            locateSeq = seq,
            member = member,
            onResult = onDone,
        )
    }

    internal fun coreSwarmBoard(page: SwarmPage) {
        main.post { swarmBoard = page }
    }

    /** 直接设置协同工作板快照（供测试和截图使用）。 */
    fun mirrorSwarmBoard(page: SwarmPage?) {
        swarmBoard = page
    }

    internal fun coreAgentTreeBoard(page: AgentTreePage) {
        main.post { agentTreeBoard = page }
    }

    internal fun coreWorkflowPage(page: WorkflowPage) {
        main.post { workflowPage = page }
    }

    internal fun coreTaskOutput(task: String, output: TaskOutput) {
        main.post { tasks.outputRead(task, output) }
    }

    /** 把核心那份 [next] 照到界面上（主线程）。测试和截图也经它摆出对话的样子。 */
    fun mirror(next: ConvView) {
        reduceAndPublish(ConversationEvent.MirrorView(next))
    }

    /**
     * 将 `zeta-hub` 推送的当前对话状态投影到本对话（主线程）。条目的增量和这边的对不上时（不该发生）留着现有条目、之后的增量不套， 返回
     * false，由桥请中枢整份重发；套上整份后恢复。
     */
    internal fun applyHubProjection(
        chat: HubChatState,
        seq: Long = 0L,
        full: Boolean = false,
    ): Boolean =
        reduceAndPublish(ConversationEvent.HubProjection(chat, seq = seq, full = full)).itemsFit

    /**
     * 将 `zeta-hub` 的后台活跃对话快照（`bg.open_and_send`）投射到本对话（主线程）。
     * 若在发出请求之后本对话已收到更新的状态事件（轮次结束、关闭、释放、投影或确认变化），晚到的旧快照不会把忙闲、连接或确认状态覆写回去。
     */
    internal fun applyHubBackgroundInfo(info: HubBackgroundInfo, baseRevision: Long? = null) {
        reduceAndPublish(ConversationEvent.HubBackgroundSnapshot(info, baseRevision))
    }

    internal fun applyHubSession(sessionId: String?, key: String = "", title: String = "") {
        reduceAndPublish(ConversationEvent.HubSessionMetadata(sessionId, key, title))
    }

    internal fun applyHubTurnEnding(text: String) {
        reduceAndPublish(ConversationEvent.HubTurnEnding(text))
    }

    /**
     * 收到 `zeta-hub` 实时 `turnFinished` 事件（主线程）；[preserveNewerState] 或事件序号落后于已应用投影时，
     * 只触发完成提醒而不回退已被更高序号增量更新的忙碌状态。
     */
    internal fun applyHubTurnFinished(
        stopped: Boolean,
        text: String,
        preview: String = "",
        answer: String,
        seq: Long = 0L,
        preserveNewerState: Boolean = false,
    ) {
        reduceAndPublish(
            ConversationEvent.HubTurnFinished(
                stopped = stopped,
                text = text,
                preview = preview,
                answer = answer,
                seq = seq,
                preserveNewerState = preserveNewerState,
            ),
        )
    }

    /** 收到 `zeta-hub` `conv_closed` 事件（主线程）：清零随连接失效的运行态，保留对象本身供离线提示或继续发送。 */
    internal fun applyHubClosed() {
        reduceAndPublish(ConversationEvent.HubClosed)
    }

    internal fun applyHubPendingChanged(prompts: List<UserPrompt>, seq: Long = 0L) {
        reduceAndPublish(ConversationEvent.HubPendingChanged(prompts, seq = seq))
    }

    private fun reduceAndPublish(
        event: ConversationEvent,
        suppressStateBroadcast: Boolean = false,
    ): ConversationEffects {
        val before = snapshot
        val result = ConversationReducer.reduce(before, event)
        snapshot = result.snapshot
        slots.publish(before, result.snapshot)
        applyEffects(result.effects, suppressStateBroadcast)
        return result.effects
    }

    private fun applyEffects(effects: ConversationEffects, suppressStateBroadcast: Boolean) {
        if (effects.clearSubagentsAndSwarm) {
            subagents = emptyMap()
            subagentListViews = emptyMap()
            subagentVersion++
            swarmBoard = null
            agentTreeBoard = null
            workflowPage = null
            toolDetailCache.clear()
        }
        effects.handoffState?.let { (handing, problem) -> handoff.applyHubState(handing, problem) }
        effects.sessionChanged?.let { (from, to) -> store.sessionChanged(this, from, to) }
        effects.titleChanged?.let { (sid, title) ->
            store.sessionListProvider()?.titled(backend, sid, title)
        }
        if (effects.pendingChanged) store.onPendingChanged(this)
        if (effects.detachPhone) phoneSession?.detach()
        if (effects.occupantChanged) handoff.occupantChanged()
        if (effects.backgroundTasksDone) store.onBackgroundTasksDone(this)
        effects.turnEndingText?.let { store.onTurnEnding(this, it) }
        effects.turnFinished?.let { finished ->
            phoneSession?.onTurnEnded()
            if (effects.activityChanged) store.onActivityChanged()
            store.onTurnFinished(
                this,
                stopped = finished.stopped,
                text = finished.text,
                preview = finished.preview,
                answer = finished.answer,
            )
            return
        }
        if (effects.activityChanged) store.onActivityChanged()
        if (effects.stateChanged && !suppressStateBroadcast) store.onConversationStateChanged(this)
    }

    private class PublishedSlots(initial: ConversationSnapshot) {
        var viewItems by
            mutableStateOf<List<ChatItem>>(initial.view.items, referentialEqualityPolicy())
        var listItems by
            mutableStateOf<List<ChatItem>>(initial.view.items, referentialEqualityPolicy())
        var messageRows by
            mutableStateOf<List<ChatItem>>(initial.view.items, referentialEqualityPolicy())
        var localNotices by mutableStateOf(initial.localNotices)
        var localRecalled by mutableStateOf(initial.localRecalled)

        var connected by mutableStateOf(initial.view.connected)
        var problem by mutableStateOf(initial.view.problem)
        var everOpened by mutableStateOf(initial.everOpened)
        var released by mutableStateOf(initial.released)
        var openingSession by
            mutableStateOf(initial.openPhase == ConversationOpenPhase.OpeningSession)
        var sending by mutableStateOf(initial.sending)
        var turnRunning by mutableStateOf(initial.turnRunning)
        var initialHarness by mutableStateOf(initial.initialHarness)
        var earlierState by mutableStateOf(initial.earlierState)

        var cwd by mutableStateOf(initial.view.state.cwd)
        var session by mutableStateOf(initial.view.state.session)
        var title by mutableStateOf(initial.view.state.title)
        var harness by mutableStateOf(initial.view.state.harness)
        var sessionLink by mutableStateOf(initial.view.state.sessionLink)

        var busyCore by mutableStateOf(initial.view.state.busy)
        var process by mutableStateOf(initial.view.state.process)
        var canEnd by mutableStateOf(initial.view.state.canEnd)
        var statusText by mutableStateOf(initial.view.state.statusSaid())
        var lastActivity by mutableLongStateOf(initial.view.state.lastActivity)
        var turnActivity by mutableStateOf(initial.view.state.turnActivity)
        var blocked by mutableStateOf(initial.view.state.blocked)
        var occupant by mutableStateOf(initial.view.state.occupant)
        var handoff by mutableStateOf(initial.view.state.handoff)
        var loadingHistoryCore by mutableStateOf(initial.view.state.loadingHistory)
        var earlier by mutableStateOf(initial.view.state.earlier)
        var rewinding by mutableStateOf(initial.view.state.rewinding)
        var canRewind by mutableStateOf(initial.view.state.canRewind)
        var hostKey by mutableStateOf(initial.view.state.hostKey)

        var todos by mutableStateOf(initial.view.state.todos)
        var tasks by mutableStateOf(initial.view.state.tasks)
        var prompts by mutableStateOf(initial.view.state.prompts)
        var queued by mutableStateOf(initial.view.state.queued)
        var steering by mutableStateOf(initial.view.state.steering)
        var recalledCore by mutableStateOf(initial.view.state.recalled)
        var artifacts by mutableStateOf(initial.view.state.artifacts)
        var swarm by mutableStateOf(initial.view.state.swarm)
        var agentTree by mutableStateOf(initial.view.state.agentTree)
        var workflows by mutableStateOf(initial.view.state.workflows)
        var crewRecords by mutableStateOf(initial.view.state.crewRecords)
        var swarmCrew by mutableStateOf(initial.view.state.swarmCrew)
        var activeTasks by mutableStateOf(initial.view.state.activeTasks)
        var background by mutableStateOf(initial.view.state.background)
        var untitled by mutableStateOf(initial.view.state.untitled)

        var model by mutableStateOf(initial.view.state.model)
        var reportedModel by mutableStateOf(initial.view.state.reportedModel)
        var composerModel by mutableStateOf(initial.view.state.composerModel)
        var effort by mutableStateOf(initial.view.state.effort)
        var appliedEffort by mutableStateOf(initial.view.state.appliedEffort)
        var effortModes by mutableStateOf(initial.view.state.effortModes)
        var effortLevels by mutableStateOf(initial.view.state.effortLevels)
        var ultracode by mutableStateOf(initial.view.state.ultracode)
        var speed by mutableStateOf(initial.view.state.speed)
        var mode by mutableStateOf(initial.view.state.mode)
        var modeLabel by mutableStateOf(initial.view.state.modeLabel)
        var modes by mutableStateOf(initial.view.state.modes)
        var permissions by mutableStateOf(initial.view.state.permissions)
        var allowAll by mutableStateOf(initial.view.state.allowAll)
        var commands by mutableStateOf(initial.view.state.commands)
        var usage by mutableStateOf(initial.view.state.usage)
        var canSwitchHarness by mutableStateOf(initial.view.state.canSwitchHarness)
        var canEditLaunch by mutableStateOf(initial.view.state.canEditLaunch)
        var agent by mutableStateOf(initial.view.state.agent)
        var extraDirs by mutableStateOf(initial.view.state.extraDirs)
        var sandbox by mutableStateOf(initial.view.state.sandbox)

        fun publish(before: ConversationSnapshot, next: ConversationSnapshot) {
            val items = next.view.items
            if (items !== before.view.items) {
                viewItems = items
                if (!isNonBlankThinkingTextUpdateOnly(listItems, items)) {
                    listItems = items
                    if (!items.isStreamingTextOnlySince(messageRows)) messageRows = items
                }
            }
            publishLifecycle(next)
            if (next.view.state !== before.view.state) {
                publishIdentityAndRuntime(next.view.state)
                publishInteractionAndPanels(next.view.state)
                publishComposer(next.view.state)
            }
        }

        private fun publishLifecycle(next: ConversationSnapshot) {
            setIfChanged(localNotices, next.localNotices) { localNotices = it }
            setIfChanged(localRecalled, next.localRecalled) { localRecalled = it }
            setIfChanged(connected, next.view.connected) { connected = it }
            setIfChanged(problem, next.view.problem) { problem = it }
            setIfChanged(everOpened, next.everOpened) { everOpened = it }
            setIfChanged(released, next.released) { released = it }
            val nextOpening = next.openPhase == ConversationOpenPhase.OpeningSession
            setIfChanged(openingSession, nextOpening) { openingSession = it }
            setIfChanged(sending, next.sending) { sending = it }
            setIfChanged(turnRunning, next.turnRunning) { turnRunning = it }
            setIfChanged(initialHarness, next.initialHarness) { initialHarness = it }
            setIfChanged(earlierState, next.earlierState) { earlierState = it }
        }

        private fun publishIdentityAndRuntime(st: ConvState) {
            setIfChanged(cwd, st.cwd) { cwd = it }
            setIfChanged(session, st.session) { session = it }
            setIfChanged(title, st.title) { title = it }
            setIfChanged(harness, st.harness) { harness = it }
            setIfChanged(sessionLink, st.sessionLink) { sessionLink = it }
            setIfChanged(busyCore, st.busy) { busyCore = it }
            setIfChanged(process, st.process) { process = it }
            setIfChanged(canEnd, st.canEnd) { canEnd = it }
            setIfChanged(statusText, st.statusSaid()) { statusText = it }
            setIfChanged(lastActivity, st.lastActivity) { lastActivity = it }
            setIfChanged(turnActivity, st.turnActivity) { turnActivity = it }
            setIfChanged(blocked, st.blocked) { blocked = it }
            setIfChanged(occupant, st.occupant) { occupant = it }
            setIfChanged(handoff, st.handoff) { handoff = it }
            setIfChanged(loadingHistoryCore, st.loadingHistory) { loadingHistoryCore = it }
            setIfChanged(earlier, st.earlier) { earlier = it }
            setIfChanged(rewinding, st.rewinding) { rewinding = it }
            setIfChanged(canRewind, st.canRewind) { canRewind = it }
            setIfChanged(hostKey, st.hostKey) { hostKey = it }
        }

        private fun publishInteractionAndPanels(st: ConvState) {
            setIfChanged(todos, st.todos) { todos = it }
            setIfChanged(tasks, st.tasks) { tasks = it }
            setIfChanged(prompts, st.prompts) { prompts = it }
            setIfChanged(queued, st.queued) { queued = it }
            setIfChanged(steering, st.steering) { steering = it }
            setIfChanged(recalledCore, st.recalled) { recalledCore = it }
            setIfChanged(artifacts, st.artifacts) { artifacts = it }
            setIfChanged(swarm, st.swarm) { swarm = it }
            setIfChanged(agentTree, st.agentTree) { agentTree = it }
            setIfChanged(workflows, st.workflows) { workflows = it }
            setIfChanged(crewRecords, st.crewRecords) { crewRecords = it }
            setIfChanged(swarmCrew, st.swarmCrew) { swarmCrew = it }
            setIfChanged(activeTasks, st.activeTasks) { activeTasks = it }
            setIfChanged(background, st.background) { background = it }
            setIfChanged(untitled, st.untitled) { untitled = it }
        }

        private fun publishComposer(st: ConvState) {
            setIfChanged(model, st.model) { model = it }
            setIfChanged(reportedModel, st.reportedModel) { reportedModel = it }
            setIfChanged(composerModel, st.composerModel) { composerModel = it }
            setIfChanged(effort, st.effort) { effort = it }
            setIfChanged(appliedEffort, st.appliedEffort) { appliedEffort = it }
            setIfChanged(effortModes, st.effortModes) { effortModes = it }
            setIfChanged(effortLevels, st.effortLevels) { effortLevels = it }
            setIfChanged(ultracode, st.ultracode) { ultracode = it }
            setIfChanged(speed, st.speed) { speed = it }
            setIfChanged(mode, st.mode) { mode = it }
            setIfChanged(modeLabel, st.modeLabel) { modeLabel = it }
            setIfChanged(modes, st.modes) { modes = it }
            setIfChanged(permissions, st.permissions) { permissions = it }
            setIfChanged(allowAll, st.allowAll) { allowAll = it }
            setIfChanged(commands, st.commands) { commands = it }
            setIfChanged(usage, st.usage) { usage = it }
            setIfChanged(canSwitchHarness, st.canSwitchHarness) { canSwitchHarness = it }
            setIfChanged(canEditLaunch, st.canEditLaunch) { canEditLaunch = it }
            setIfChanged(agent, st.agent) { agent = it }
            setIfChanged(extraDirs, st.extraDirs) { extraDirs = it }
            setIfChanged(sandbox, st.sandbox) { sandbox = it }
        }

        private inline fun <T> setIfChanged(current: T, next: T, assign: (T) -> Unit) {
            if (current != next) assign(next)
        }
    }

    companion object {
        /** 选择器里 Claude Code 默认模型那一项的值，也是 set_model、--model 认的写法。 */
        const val DEFAULT_MODEL = "default"

        /** conv.earlier 答出错、重试也没用（会话记录在别处改过）时的 code。 */
        private const val HISTORY_CHANGED = "history_changed"
    }
}

/** 往上翻载入更早记录的状态。 */
sealed interface EarlierState {
    data object Idle : EarlierState

    data object Loading : EarlierState

    /** 没读到。[retry] 为 false 时重试也没用（会话记录在别处改过，要重新打开对话）。 */
    data class Failed(val message: String, val retry: Boolean) : EarlierState
}

private fun List<ChatItem>.findWorkItem(workId: String): WorkItem? {
    val last = lastOrNull() as? WorkItem
    if (last != null && last.id == workId) return last
    return lastOrNull { it is WorkItem && it.id == workId } as? WorkItem
}

private fun List<ChatItem>.findThinkingText(
    workId: String,
    stepId: String,
    fallback: String,
): String {
    val work = findWorkItem(workId) ?: return fallback
    val step = work.steps.lastOrNull { it is ThinkingStep && it.id == stepId } as? ThinkingStep
    return step?.text ?: fallback
}

private enum class SubagentChange {
    Unchanged,
    LiveTextOnly,
    Other,
}

private fun sameSubagentMeta(a: ConvSubagent, b: ConvSubagent): Boolean =
    a.toolUseId == b.toolUseId &&
        a.meta == b.meta &&
        a.state == b.state &&
        a.prompt == b.prompt &&
        a.toolUses == b.toolUses &&
        a.failure == b.failure &&
        a.error == b.error &&
        a.file == b.file &&
        a.skipped == b.skipped &&
        a.swarmStatusText == b.swarmStatusText &&
        a.modelName == b.modelName

/** 逆序比对子代理条目，尾部流式追加正文时在首项即快速返回 false。 */
private fun sameSubagent(a: ConvSubagent, b: ConvSubagent): Boolean {
    if (a === b) return true
    if (!sameSubagentMeta(a, b) || a.items.size != b.items.size) return false
    for (i in a.items.lastIndex downTo 0) {
        if (a.items[i] != b.items[i]) return false
    }
    return true
}

/** 单遍逆序归类子代理快照变化：完全一致、仅非空流式正文/折叠思考追加，或结构/元信息变化。 */
private fun classifySubagentChange(previous: ConvSubagent, current: ConvSubagent): SubagentChange {
    if (previous === current) return SubagentChange.Unchanged
    if (!sameSubagentMeta(previous, current) || previous.items.size != current.items.size) {
        return SubagentChange.Other
    }
    var changed = false
    for (i in previous.items.lastIndex downTo 0) {
        val old = previous.items[i]
        val new = current.items[i]
        if (old === new) continue
        if (old is WorkItem && new is WorkItem) {
            when (classifyWorkItemChange(old, new)) {
                SubagentChange.Unchanged -> continue
                SubagentChange.LiveTextOnly -> {
                    changed = true
                    continue
                }
                SubagentChange.Other -> return SubagentChange.Other
            }
        }
        if (old == new) continue
        if (!isSubagentStreamingTextItemUpdate(old, new)) return SubagentChange.Other
        changed = true
    }
    return if (changed) SubagentChange.LiveTextOnly else SubagentChange.Unchanged
}

private fun classifyWorkItemChange(old: WorkItem, new: WorkItem): SubagentChange {
    if (old.id != new.id || old.steps.size != new.steps.size) return SubagentChange.Other
    var changed = false
    for (i in old.steps.lastIndex downTo 0) {
        val a = old.steps[i]
        val b = new.steps[i]
        if (a == b) continue
        if (!isNonBlankThinkingTextAppend(a, b)) return SubagentChange.Other
        changed = true
    }
    return if (changed) SubagentChange.LiveTextOnly else SubagentChange.Unchanged
}

/** 判断子代理快照变化是否仅由非空流式回答/中间说明或折叠思考的纯正文追加引起（零分配并优先快速失败）。 */
internal fun isSubagentLiveTextUpdateOnly(
    previous: ConvSubagent,
    current: ConvSubagent,
): Boolean = classifySubagentChange(previous, current) == SubagentChange.LiveTextOnly

/** 只有 append 能单独替换回答或中间说明。空白占位切成正文时，列表仍须更新等待提示和排版。 */
private fun List<ChatItem>.isStreamingTextOnlySince(rows: List<ChatItem>): Boolean {
    val index = singleChangeFrom(rows)
    if (index < 0) return false
    return isStreamingTextContinuation(rows[index], this[index])
}

private fun isStreamingTextContinuation(old: ChatItem, new: ChatItem): Boolean =
    old.javaClass == new.javaClass &&
        old.id == new.id &&
        !old.streamingText.isNullOrBlank() &&
        !new.streamingText.isNullOrBlank()

/** 正在流式输出的回答或中间说明的正文；别的条目、已经结束的为 null。 */
private val ChatItem.streamingText: String?
    get() =
        when (this) {
            is AnswerItem -> text.takeIf { streaming }
            is ThoughtItem -> text.takeIf { streaming }
            else -> null
        }

private fun ChatItem.itemDisplayText(): String =
    when (this) {
        is AnswerItem -> displayText
        is ThoughtItem -> displayText
        is UserItem -> text
        is NoticeItem -> text
        is WorkItem -> ""
    }

/** 同一位置的连续追加只检查那一项。整份快照和多处更新仍逐项核对。 */
private inline fun <T> onlyChanges(
    previous: List<T>,
    current: List<T>,
    matches: (T, T) -> Boolean,
): Boolean {
    if (previous === current || previous.size != current.size) return false
    val index = current.singleChangeFrom(previous)
    if (index >= 0) {
        val old = previous[index]
        val new = current[index]
        return old !== new && matches(old, new)
    }
    var changed = false
    for (i in previous.lastIndex downTo 0) {
        val old = previous[i]
        val new = current[i]
        if (old == new) continue
        if (!matches(old, new)) return false
        changed = true
    }
    return changed
}

private fun isSubagentStreamingTextItemUpdate(old: ChatItem, new: ChatItem): Boolean =
    isStreamingTextContinuation(old, new) &&
        when (old) {
            is AnswerItem ->
                new is AnswerItem &&
                    old.answerImages == new.answerImages &&
                    old.renderedText == new.renderedText &&
                    old.conversationLinks == new.conversationLinks
            is ThoughtItem ->
                new is ThoughtItem &&
                    old.renderedText == new.renderedText &&
                    old.conversationLinks == new.conversationLinks
            else -> false
        }

/** 判断列表变化是否仅由工作组内已显露 [ThinkingStep] 的纯正文追加引起。 */
internal fun isNonBlankThinkingTextUpdateOnly(
    previous: List<ChatItem>,
    current: List<ChatItem>,
): Boolean =
    onlyChanges(previous, current) { old, new ->
        old is WorkItem &&
            new is WorkItem &&
            classifyWorkItemChange(old, new) == SubagentChange.LiveTextOnly
    }

private fun isNonBlankThinkingTextAppend(a: WorkStep, b: WorkStep): Boolean =
    a is ThinkingStep &&
        b is ThinkingStep &&
        a.id == b.id &&
        a.running &&
        b.running &&
        a.seconds == b.seconds &&
        a.startedAt == b.startedAt &&
        a.text.isNotBlank() &&
        b.text.isNotBlank()
