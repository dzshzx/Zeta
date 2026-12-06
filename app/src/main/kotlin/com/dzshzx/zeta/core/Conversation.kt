package com.dzshzx.zeta.core

import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.referentialEqualityPolicy
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.conv.ConvImage
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.ConvSubagent
import com.dzshzx.zeta.core.conv.ConvView
import com.dzshzx.zeta.core.conv.McpLogin
import com.dzshzx.zeta.core.conv.McpServer
import com.dzshzx.zeta.core.conv.SwarmEarlierReply
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.hub.ConversationHubBridge
import com.dzshzx.zeta.core.hub.HubBackgroundInfo
import com.dzshzx.zeta.core.hub.HubBackgroundSendSpec
import com.dzshzx.zeta.core.hub.HubChatState
import com.dzshzx.zeta.core.hub.HubConversationBridge
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.PhoneTools
import java.util.Base64
import java.util.UUID
import java.util.concurrent.atomic.AtomicLong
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
 * 一个对话：Go 共用中枢 `zeta-hub` 推来的对话状态镜像。中枢推来的状态和条目（[ConvView]）切到主线程后写进可观察状态， 界面照着显示；用户的操作经
 * [ConversationHubBridge] 转发给 `zeta-hub`。状态只在主线程上改。
 */
class Conversation(
    private val hub: ConversationHub,
    cwd: String,
    sessionId: String?,
    title: String,
    /** Claude Code 跑在哪台主机上（[Backends]）：手机里的 Debian 或某台远程主机。一个对话从头到尾都在同一台上。 */
    val backend: String = Backends.LOCAL,
    /** 从别的对话分支出来的新对话：核心那边由 conv.fork 打开。 */
    private val fork: Fork? = null,
    /** 新建对话初始选的工具（[Harnesses.ALL] 之一）。 */
    harness: String = Harnesses.DEFAULT,
) {
    /** 分支的来处：从 [source] 的条目 [last] 所在那一轮之后分支。 */
    class Fork(val source: Conversation, val last: String)

    /** 界面用的稳定标识；会话还没建立（没有 sessionId）时也要能区分。 */
    val key: String = sessionId ?: "new-" + UUID.randomUUID()

    private val initialCwd = cwd
    private val initialSession = sessionId
    private var initialHarness by mutableStateOf(Harnesses.normalize(harness))

    /** 核心推来的、合并到现在的样子（[mirror] 换掉它）。 */
    @Volatile
    var view: ConvView = ConvView()
        private set

    /** 高频流式条目与低频元数据分开存为独立快照状态：流式拼接字符时只失效读 [items] 的地方，不打脏顶栏、输入栏和侧栏。 */
    private var viewItems by
        mutableStateOf<List<ChatItem>>(emptyList(), referentialEqualityPolicy())
    private var state by mutableStateOf(ConvState(), referentialEqualityPolicy())
    private var connectedState by mutableStateOf(false)
    private var problemState by mutableStateOf<String?>(null)

    /** 打开过一次（之后断线才算离线）。 */
    private var everOpened by mutableStateOf(false)

    /** 放开了核心里的对话（[leave]、[shutdown]），再要用时重新打开。 */
    private var released by mutableStateOf(false)

    /** 后台运行收尾判定读取的释放状态与连接状态。 */
    internal val isReleased: Boolean
        get() = released

    internal val isConnected: Boolean
        get() = connectedState

    /** 用于识别晚到的 [applyHubBackgroundInfo]，避免已被后续事件越过的旧快照把忙闲/连接/确认覆写回去。 */
    private val releaseEpoch = AtomicLong(0L)
    private val closedEpoch = AtomicLong(0L)
    private val busySettledEpoch = AtomicLong(0L)
    private val promptsEpoch = AtomicLong(0L)
    private var activeBackgroundEpoch: HubBackgroundEpoch? = null

    /** 后台打开并发送前采下的状态代次。 */
    internal data class HubBackgroundEpoch(
        val releaseEpoch: Long,
        val closedEpoch: Long,
        val busySettledEpoch: Long,
        val promptsEpoch: Long,
    )

    internal fun captureBackgroundEpoch(): HubBackgroundEpoch =
        HubBackgroundEpoch(
            releaseEpoch = releaseEpoch.get(),
            closedEpoch = closedEpoch.get(),
            busySettledEpoch = busySettledEpoch.get(),
            promptsEpoch = promptsEpoch.get(),
        )

    /** 正在打开：接着已有会话的建好就打开，打开前算作在载入历史。 */
    private var opening by
        mutableStateOf((sessionId != null || fork != null) && hub.conversationBridge != null)

    /** 空白新对话已向中枢发出 `new`，避免重复打开；没开成时复位，下一次 [ensureOpened] 重试。 */
    private var blankOpening = false

    /** 上次通知 hub 时的会话号，换了要告诉它（[ConversationHub.sessionChanged]）。 */
    private var knownSession: String? = sessionId

    val cwd: String
        get() = state.cwd.ifEmpty { initialCwd }

    /** 会话号：核心报的；还没打开时是打开用的那个。新对话第一条消息之前没有。 */
    val sessionId: String?
        get() = state.session ?: initialSession

    /** 打开时列表里的标题：核心报标题之前显示它。 */
    private val initialTitle = title

    /** 标题：核心报的（改名后核心推来新的），还没报时是打开时列表里的。 */
    val title: String
        get() = state.title.ifEmpty { initialTitle }

    /**
     * 会话正被别处（比如终端里的 Claude Code）占着：不让发送，等用户把它接过来（[handoff]）或那边自己退出。以核心 conv.state 的 blocked 为准：
     * 打开时正被占着、起进程时才发现被占着都由核心置上，接过来以后由核心解开。
     */
    val blockedByExternal: Boolean
        get() = state.blocked

    /** [blockedByExternal] 时占着会话的那边的样子（核心盯着、推来的），「别处运行」卡片照它说话；还没查到时为 null。 */
    val occupant: Occupant?
        get() = state.occupant

    /** 把会话接过来（「别处运行」卡片的「接管」），经 Go 共用中枢 `handover`。 */
    val handoff = SessionHandoff(onHubHandOver = { hubBridge?.handOver(this) })

    private val hubBridge: ConversationHubBridge?
        get() = hub.conversationBridge

    /** 请求没成的提示（核心没收到，所以不在核心的条目里），接在条目后面。 */
    private var localNotices by mutableStateOf<List<NoticeItem>>(emptyList())

    val items: List<ChatItem>
        get() = if (localNotices.isEmpty()) viewItems else viewItems + localNotices

    /** 有没有条目。只在空和非空之间翻转时变：界面上只看有没有的地方读它，不随流式回答的每次更新重组。 */
    val hasItems by derivedStateOf { items.isNotEmpty() }

    /** 发出了消息、核心还没答：这期间也算在回答。 */
    private var sending by mutableStateOf(false)

    /** 核心推过 conv.turn started、还没推 finished：这一轮的结束先交给提醒（[ConversationHub.onTurnEnding]）再算闲下来。 */
    private var turnRunning by mutableStateOf(false)

    /** 在回答：核心说的，加上刚发出还没答的、这一轮的结束还没处理完的。 */
    val busy: Boolean
        get() = !released && (state.busy || sending || turnRunning)

    /** 协同工作板里正在工作的成员数。 */
    val swarmWorkingCount: Int
        get() = if (released) 0 else state.swarm?.workingCount ?: 0

    /** 还在跑的后台任务数（后台命令、后台子代理、监视器、协同工作板工作中成员）。 */
    val backgroundTasks: Int
        get() = if (released) 0 else state.tasks.count { it.running } + swarmWorkingCount

    /** 后台任务的清单和读到的输出，给后台任务面板看。 */
    val tasks = BackgroundTasks { if (released) emptyList() else state.tasks }

    val loadingHistory: Boolean
        get() = state.loadingHistory || (opening && !everOpened && initialSession != null)

    /** 会话记录里还没载入的更早事件数；全载入了（或是新对话）为 null。往上翻时用 [loadEarlier] 一页页接到前面。 */
    val earlier: Int?
        get() = state.earlier.takeIf { it > 0 }

    /** 还没载入的更早记录条数。 */
    val skippedHistory: Int
        get() = state.earlier

    var earlierState by mutableStateOf<EarlierState>(EarlierState.Idle)
        private set

    /** Claude 当前的任务清单（核心归并好的，连同没载入的更早历史）；没有清单时为 null。 */
    val todos: TodoList?
        get() = state.todos

    /** 在等用户回应的请求（工具确认、计划审批、问题、MCP 表单），按到达顺序，界面一次弹第一个（[pending]）。 */
    val prompts: List<UserPrompt>
        get() = if (released) emptyList() else state.prompts

    /** 界面上现在要弹的那个请求。 */
    val pending: UserPrompt?
        get() = prompts.firstOrNull()

    /** 对话在进行：在回答、等你确认，或者还有后台任务在跑。结束进程会打断它，批量删除、切环境、换账号都要等它。 */
    val active: Boolean
        get() = busy || pending != null || backgroundTasks > 0

    /** 还没开始的新对话：没有会话号、没有内容、没在跑。 */
    val notStarted: Boolean
        get() = sessionId == null && items.isEmpty() && !active

    /** 这个对话用的命令行工具（[Harnesses.ALL] 之一）。 */
    val harness: String
        get() = if (everOpened) state.harness else initialHarness

    /** 尚未开始的新对话（无会话号、无消息条目、无运行中进程）可以切换工具。 */
    val canSwitchHarness: Boolean
        get() = sessionId == null && items.isEmpty() && !isProcessAlive && !active

    /** 打开、登记这个对话用的标识：会话号，新对话还没有会话号时用 [key]。 */
    val openKey: String
        get() = sessionId ?: key

    /** 这个对话指定的模型（"default" 是 Claude Code 的默认模型）；null 是不指定。界面显示的是 [shownModelName]。 */
    val model: String?
        get() = state.model

    /** 模型由 Claude Code 照会话记录定：接着已有的会话，用户也没在这个对话里指定过（核心说的）。 */
    val modelFromSession: Boolean
        get() = state.modelFromSession

    /** Claude Code 报的、这个对话实际在用的模型；还不知道时是 null。 */
    val reportedModel: String?
        get() = state.reportedModel

    /** 中枢算好的模型菜单、可用性与当前模型展示（`composer.model`）。 */
    val composerModel: ComposerModelMenu
        get() = state.composerModel

    /** 顶栏和胶囊写的具体模型名（优先已选模型，其次在用模型，都没有时写「默认」）。 */
    val shownModelName: String
        get() =
            state.composerModel.chosenName
                .ifEmpty { state.composerModel.inUse }
                .ifEmpty {
                    Strings.coreModelDefault()
                }

    /** 当前模型支持的思考强度档位（中枢 `composer.effort_levels`）；null 表示未推来（按全档），空列表表示不可调。 */
    val effortLevels: List<String>?
        get() = state.effortLevels

    /** 用量弹窗显示的模型名（中枢 `composer.usage.model` 格式化好的名字，没有时是原始模型 ID）。 */
    val usageModelLabel: String?
        get() = state.usageModelLabel ?: state.usage.model

    /** 用户在这个对话里的权限模式；null 是还没选过、也还没报过。 */
    val permissionMode: String?
        get() = state.mode.user.ifEmpty { null }

    /** 输入栏显示的权限模式：核心算好的（这个对话的，没有时是 Claude Code 设置里的默认）。核心还没推来（新对话还没打开）、 或它读不到默认值时，用这边读到的那台主机的默认。 */
    val shownPermissionMode: String?
        get() = state.mode.shown.ifEmpty { null } ?: hub.defaultPermissionMode(backend, harness)

    /**
     * 权限模式按钮上显示的字（中枢按工具和界面语言出好：未选时 Claude 为「默认权限」、Antigravity 为「默认模式」）；中枢未推来模式但本端已有主机默认模式时，从
     * [permissionModes] 查找其标签（找不到为空，由界面按本地标签兜底）。
     */
    val permissionModeLabel: String
        get() {
            if (state.mode.shown.isNotEmpty()) return state.modeLabel
            val fallback = hub.defaultPermissionMode(backend, harness) ?: return state.modeLabel
            return state.modes.firstOrNull { it.first == fallback }?.second.orEmpty()
        }

    /** 这个对话的工具能选的模式（中枢给的，名字已按界面语言出好）；中枢还没推来时是空的。 */
    val permissionModes: List<Pair<String, String>>
        get() = state.modes

    /** Antigravity 对话的本对话全部放行（开着、是否锁定，核心定好）；Claude Code 对话和还没推来时为 null。 */
    val allowAll: AllowAll?
        get() = state.allowAll

    /** 思考强度；null 表示不指定，沿用 Claude Code 自己的设置。 */
    val effort: String?
        get() = state.effort

    /** 上下文占用与用量统计（核心算好的）。 */
    val usage: ChatUsage
        get() = state.usage

    /** 排队中的消息。 */
    val queued: List<ConvMessage>
        get() = state.queued

    /** 用户点了“立即插话”，还没有结果。 */
    val steering: Boolean
        get() = state.steering

    /** 输入栏提示的斜杠命令和技能：核心给的，还没起过进程时是核心按工作目录记着的上一份。 */
    val commands: List<SlashCommand>
        get() = state.commands

    /** 请求没成、要放回输入框的消息（核心没收到它）。 */
    private var localRecalled by mutableStateOf<QueuedMessage?>(null)

    /** 有撤回的消息等输入框取走（[takeRecalled]）；界面拿它当重取的键，没有时为 null。 */
    val recalled: Any?
        get() = localRecalled ?: state.recalled

    /** 和主机的连接断了、正在重连。这时那边的进程照样在跑，这边只是等着：不为它持有唤醒锁（[ConversationHub.onActivityChanged]）。 */
    val offline: Boolean
        get() = everOpened && !released && !connectedState

    /** 进行中的临时状态（比如网络出错正在重试、连接断了），显示在等待指示旁边。 */
    val status: String?
        get() = state.statusSaid().ifEmpty { null } ?: offlineText()

    private fun offlineText(): String? {
        if (!offline) return null
        val reason = problemState
        val host = hub.backendName(backend)
        return reason?.takeIf { it.isNotEmpty() }?.let { Strings.coreConvOfflineWhy(host, it) }
            ?: Strings.coreConvOffline(host)
    }

    /** 最近一次有动静的时刻（核心记的，Unix 毫秒），界面据此显示“已等待多久”。还没有过、或刚发出消息核心还没答（这时核心那份还是上一次的）时为 null。 */
    val lastActivityAt: Long?
        get() = view.state.lastActivity.takeIf { it > 0 && !sending }

    /** 正在等 Claude Code 剪会话或还原代码（核心说的，谁发起的都算）：这期间输入栏不收字。 */
    val rewinding: Boolean
        get() = !released && state.rewinding

    /** 接着的托管进程的标识（核心报的），没接着进程时为 null。 */
    val hostKey: String?
        get() = if (released) null else state.hostKey

    /** 现在能不能编辑、重新生成、删除一轮或分支（核心说的）。 */
    val canRewind: Boolean
        get() = !released && state.canRewind

    /** 这个会话的手机工具（各有各的后台屏幕）；真机上始终是 [PhoneTools]，测试可经 [PhoneRegistry] 注入假 [PhoneSession]。 */
    val phoneSession: PhoneSession? = hub.phoneRegistry.phoneFor(openKey, backend)

    /** 若 [phoneSession] 为 [PhoneTools] 则缓存其类型化引用，供悬浮胶囊与界面直接访问。 */
    internal val phoneTools: PhoneTools? = phoneSession as? PhoneTools

    /** 这个对话的手机工具：手机端每个对话都有。 */
    val phone: PhoneTools
        get() = checkNotNull(phoneTools) { "Conversation is not bound to PhoneTools" }

    /** 顶部状态胶囊看到的这个对话（真机对话非空；注入假 [PhoneSession] 的测试为 null）。 */
    internal val overlay: ConversationFocus? = phoneTools?.let { ConversationFocus(hub, this, it) }

    /** 接着 Claude Code 进程。 */
    val isProcessAlive: Boolean
        get() = !released && state.process

    /**
     * 正跑着这个对话的后台运行（定时任务、通知触发）：ScheduleRunner 发起后台发送前挂上，跑完摘掉；平常为 null。 挂着时完成和确认提醒由 ScheduleRunner
     * 发（带任务名），TurnAlerts 只看这个标记。手机工具上同步挂一份（[PhoneSession.unattended]）。在主线程上读写。
     */
    var unattended: Unattended? = null
        set(value) {
            field = value
            phoneSession?.unattended = value
        }

    /** 看着的子代理（发起它的 Agent 调用 → 核心推来的样子）。 */
    private var subagents by mutableStateOf<Map<String, ConvSubagent>>(emptyMap())

    /** 看着的协同工作板快照（中枢 `swarm` 返回的合并并本地化好的只读快照）。 */
    var swarmBoard by mutableStateOf<SwarmPage?>(null)
        private set

    private val main = MainHandler()

    // ---- 打开、放开

    /**
     * 空白新对话还没在中枢里打开过时请求中枢打开，好让中枢推来模型菜单、思考强度档位与权限模式。只有当前对话才开：中枢把 `new`
     * 开出来的对话当成聊天窗格里的那个，已经被换走的空白对话再去开，会把换上来的对话顶掉。
     */
    internal fun ensureOpened() {
        if (this !== hub.current) return
        if (everOpened || blankOpening || released || sessionId != null || fork != null) return
        val bridge = hubBridge ?: return
        blankOpening = true
        bridge.startNew(this, backend, cwd, harness) { blankOpening = false }
    }

    /** 提前起好进程、不发消息（`chat.prepare`）。 */
    fun prepare() {
        if (blockedByExternal) return
        hubBridge?.prepare(this)
    }

    /** 结束背后的进程，等价于终端里的 `/exit`；对话内容保留，下次发送时接上。 */
    fun shutdown() = release(end = true)

    /** 同 [shutdown]，结束进程的请求发完后在后台线程执行 [after]。在主线程上调用。 */
    fun shutdown(after: () -> Unit) {
        val bridge = hubBridge
        release(end = true)
        thread(name = "zeta-conv-after", isDaemon = true) {
            (bridge as? HubConversationBridge)?.flush()
            runCatching(after)
        }
    }

    /** 这边不再拿着对话（`close` / `bg.leave`）：闲着收掉、切走、换连法、换环境时。 */
    fun leave() = release(end = false)

    /** 本地断开追踪并清掉电话与子代理引用，不向中枢发 `close` 或 `bg.leave`（由中枢整端收掉时调用）。 */
    internal fun detachLocally() {
        if (!markReleased() && !released) {
            released = true
            sending = false
            turnRunning = false
            activeBackgroundEpoch = null
            releaseEpoch.incrementAndGet()
            busySettledEpoch.incrementAndGet()
            hub.onConversationStateChanged(this)
            hub.onActivityChanged()
        }
    }

    private fun markReleased(): Boolean {
        if (
            released || (!everOpened && !opening && !blankOpening && !sending && unattended == null)
        )
            return false
        released = true
        sending = false
        turnRunning = false
        activeBackgroundEpoch = null
        releaseEpoch.incrementAndGet()
        busySettledEpoch.incrementAndGet()
        subagents = emptyMap()
        swarmBoard = null
        phoneSession?.detach()
        hub.onConversationStateChanged(this)
        hub.onActivityChanged()
        return true
    }

    private fun release(end: Boolean) {
        if (!markReleased()) return
        hubBridge?.let { bridge ->
            when {
                this !== hub.current -> bridge.leaveBackground(this, force = end)
                end -> bridge.endCurrent()
                else -> bridge.closeCurrent()
            }
        }
    }

    /** 在列表末尾说一句（请求没成、核心收不到的事）。 */
    private fun notice(text: String) {
        localNotices = localNotices + NoticeItem("local-" + UUID.randomUUID(), text, error = true)
    }

    // ---- 发消息

    /** 用户自己发的消息。[files] 是已经复制进对话所在主机的附件路径。 */
    fun send(
        text: String,
        attachments: List<Attachment> = emptyList(),
        files: List<String> = emptyList(),
    ) {
        if (text.isBlank() && attachments.isEmpty() && files.isEmpty()) return
        localNotices = emptyList()
        sending = true
        hub.onActivityChanged()
        val images = attachments.map { ConvImage(it.mediaType, it.base64, it.original.orEmpty()) }
        val bridge = hubBridge
        if (bridge == null) {
            sending = false
            putBack(QueuedMessage(UUID.randomUUID().toString(), text, attachments, files))
            notice(Strings.coreConvNotSent(Strings.coreConvHostLost()))
            hub.onActivityChanged()
            return
        }
        bridge.send(
            conversation = this,
            text = text,
            images = images,
            files = files,
            onFailed = { reason ->
                sending = false
                putBack(QueuedMessage(UUID.randomUUID().toString(), text, attachments, files))
                notice(Strings.coreConvNotSent(reason))
                hub.onActivityChanged()
            },
            onDone = {
                sending = false
                hub.onActivityChanged()
            },
        )
    }

    /** 放回输入框（连续几条时按顺序拼起来）。 */
    private fun putBack(message: QueuedMessage) {
        val before = localRecalled
        localRecalled =
            if (before == null) message
            else
                QueuedMessage(
                    before.uuid,
                    listOf(before.text, message.text).filter { it.isNotBlank() }.joinToString("\n"),
                    before.attachments + message.attachments,
                    before.files + message.files,
                )
    }

    /** 取走撤回放回输入框的那条（核心的经 conv.take_recalled 取，图片解出预览）；没有时是 null。 */
    suspend fun takeRecalled(): QueuedMessage? {
        localRecalled?.let {
            localRecalled = null
            return it
        }
        if (state.recalled == null) return null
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

    // ---- 编辑、重新生成、删除、还原代码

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

    // ---- 模型、思考强度、权限模式

    /** 接着 [other] 当前选中的工具：还没开始的新对话按新的默认工作目录重建时（[ConversationHub.renewBlank]）。 */
    internal fun takeChoicesFrom(other: Conversation) {
        initialHarness = other.harness
    }

    /** 切换尚未开始的新对话所用的工具（[Harnesses.ALL] 之一），经中枢 `composer.harness` 推送新状态。 */
    fun setHarness(value: String) {
        val normalized = Harnesses.normalize(value)
        if (!canSwitchHarness || normalized == harness) return
        hubBridge?.setHarness(this, normalized)
    }

    /** 新对话的启动项 `--agent`（两种工具都有）；没设时为空。 */
    val launchAgent: String
        get() = state.agent.orEmpty()

    /** 新对话的启动项 `--add-dir`（两种工具都有）。 */
    val launchExtraDirs: List<String>
        get() = state.extraDirs

    /** Antigravity 新对话的启动项 `--sandbox`。 */
    val agySandbox: Boolean
        get() = state.sandbox

    val artifacts: List<ArtifactInfo>
        get() = state.artifacts

    /** 「复制会话链接」放进剪贴板的文字（中枢按对话状态给的）；还没有会话号时为空，菜单里不显示这一项。 */
    val sessionLink: String
        get() = state.sessionLink

    val swarm: SwarmState?
        get() = state.swarm

    /** 设新对话的启动项（对话开始前才行）。[sandbox] 只有 Antigravity 有，Claude Code 对话传 null。 */
    fun setLaunchOptions(agent: String, dirs: List<String>, sandbox: Boolean?) {
        hubBridge?.setLaunchOptions(this, agent, dirs, sandbox)
    }

    /** 管 MCP 用的中枢桥；对话已经不在中枢上时报「连不上主机」。 */
    private val mcpBridge: ConversationHubBridge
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

    /** 用户在输入栏选的权限模式：只管这个对话，之后按它跑。 */
    fun choosePermissionMode(value: String) {
        hubBridge?.setMode(this, value)
    }

    /** 用户在输入栏开关 Antigravity 对话的本对话全部放行：只管这个对话，不改设置；锁定时核心照样开着。 */
    fun setAllowAll(on: Boolean) {
        hubBridge?.setAllowAll(this, on)
    }

    /** 后台发送发起前由 [ConversationHub.runInBackground] 标记发送中并记录状态代次。 */
    internal fun beginBackgroundSend() {
        localNotices = emptyList()
        activeBackgroundEpoch = captureBackgroundEpoch()
        sending = true
    }

    /** 后台发送请求完成后清除发送中标记，必要时补记错误提示；返回忙闲状态是否变化（[notify] 为 true 时立即广播）。 */
    internal fun finishBackgroundSend(
        error: String?,
        recordErrorNotice: Boolean,
        notify: Boolean = true,
    ): Boolean {
        val wasBusy = busy
        sending = false
        activeBackgroundEpoch = null
        if (error != null && recordErrorNotice) notice(Strings.coreConvNotSent(error))
        val changed = wasBusy != busy
        if (notify && changed) hub.onConversationStateChanged(this)
        return changed
    }

    /** 后台发送未能发起（如中枢未挂载）时记录错误提示。 */
    internal fun recordBackgroundSendError(reason: String) {
        localNotices = emptyList()
        sending = false
        activeBackgroundEpoch = null
        notice(Strings.coreConvNotSent(reason))
    }

    /**
     * 不经聊天页开这个新对话并发出第一条（数字助理与测试共用），中枢的聊天窗不换：[model]、[effort] 随打开的请求一起带上（null 时跟随工具自己的设置）， [hint]
     * 追加进系统提示。统一走 [ConversationHub.runInBackground]。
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
        hub.runInBackground(BackgroundRunRequest(conversation = this, spec = spec))
    }

    // ---- 回应确认、提问、MCP 表单

    /** 回应一次工具确认、计划审批或提问。 */
    fun reply(request: PermissionRequest, reply: PermissionReply) {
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

    // ---- 后台任务、更早的历史、子代理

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
        earlierState = EarlierState.Loading
        bridge.loadEarlier(this, rest) { failure ->
            earlierState =
                when (failure) {
                    null -> EarlierState.Idle
                    else ->
                        EarlierState.Failed(
                            failure.message ?: Strings.coreConvNoEarlier(),
                            retry = (failure as? ServeError)?.code != HISTORY_CHANGED,
                        )
                }
        }
    }

    /** 子代理查看页要看的那个子代理此刻的样子；还没推来时为 null。可观察。 */
    fun subagent(toolUseId: String): ConvSubagent? = subagents[toolUseId]

    /** 查看页开着（[watching]）时订阅这个子代理的记录，关了就停。 */
    fun watchSubagent(toolUseId: String, watching: Boolean) {
        if (!watching) subagents = subagents - toolUseId
        hubBridge?.watchSubagent(this, toolUseId, watching)
    }

    /** 看着的子代理有了变化。 */
    internal fun coreSubagent(subagent: ConvSubagent) {
        main.post { subagents = subagents + (subagent.toolUseId to subagent) }
    }

    /** 看板开着（[watching]）时订阅协同工作板推送，关了就停。 */
    fun watchSwarm(watching: Boolean, member: String = "") {
        if (!watching) swarmBoard = null
        hubBridge?.watchSwarm(this, watching, member)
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

    /** 看着的协同工作板快照有了变化。 */
    internal fun coreSwarmBoard(page: SwarmPage) {
        main.post { swarmBoard = page }
    }

    /** 直接设置协同工作板快照（供测试和截图使用）。 */
    fun mirrorSwarmBoard(page: SwarmPage?) {
        swarmBoard = page
    }

    /** 看着的后台任务输出有了变化。 */
    internal fun coreTaskOutput(task: String, output: TaskOutput) {
        main.post { tasks.outputRead(task, output) }
    }

    /** 把核心那份 [next] 照到界面上（主线程）。测试和截图也经它摆出对话的样子。 */
    fun mirror(next: ConvView) {
        val before = view
        if (next === before) return
        val wasBusy = busy
        val wasRewinding = rewinding
        val wasConnected = connectedState
        updateView(next)
        if (next.connected && !before.connected && !next.state.busy) turnRunning = false
        followSession()
        followTitle(before.state, next.state)
        if (next.connected) everOpened = true
        noticeChanges(before.state, next.state, before.connected != next.connected)
        if (wasBusy != busy || wasRewinding != rewinding || wasConnected != connectedState) {
            hub.onConversationStateChanged(this)
        }
    }

    private fun updateView(next: ConvView) {
        val before = view
        view = next
        if (next.items !== before.items) viewItems = next.items
        if (next.state !== before.state) {
            // lastActivity 每秒随流式输出变化且只在轮询协程里读，剥离后避免低频元数据每秒触发整页重组
            val nextUiState =
                if (next.state.lastActivity != 0L) next.state.copy(lastActivity = 0L)
                else next.state
            if (nextUiState != state) state = nextUiState
        }
        if (next.connected != connectedState) connectedState = next.connected
        if (next.problem != problemState) problemState = next.problem
    }

    private fun followSession() {
        val now = sessionId
        val was = knownSession
        if (now == was) return
        knownSession = now
        hub.sessionChanged(this, was ?: key, now ?: key)
    }

    private fun followTitle(before: ConvState, next: ConvState) {
        if (next.title == before.title || next.title.isEmpty()) return
        sessionId?.let { hub.sessionList.titled(it, next.title) }
    }

    private fun noticeChanges(before: ConvState, next: ConvState, linkChanged: Boolean) {
        if (before.prompts.firstOrNull()?.requestId != next.prompts.firstOrNull()?.requestId)
            hub.onPendingChanged(this)
        if (before.process && !next.process) phoneSession?.detach()
        if (before.occupant != next.occupant) handoff.occupantChanged()
        val runningBefore = before.tasks.count { it.running } + (before.swarm?.workingCount ?: 0)
        val runningNow = next.tasks.count { it.running } + (next.swarm?.workingCount ?: 0)
        if (runningBefore > 0 && runningNow == 0 && !busy) hub.onBackgroundTasksDone(this)
        if (
            linkChanged ||
                before.busy != next.busy ||
                before.rewinding != next.rewinding ||
                before.process != next.process ||
                runningBefore != runningNow
        )
            hub.onActivityChanged()
    }

    /**
     * 将 `zeta-hub` 推送的当前对话状态投影到本对话（主线程）。条目的增量和这边的对不上时（不该发生）留着现有条目、之后的增量不套， 返回
     * false，由桥请中枢整份重发；套上整份后恢复。
     */
    internal fun applyHubProjection(chat: HubChatState): Boolean {
        val wasBusy = busy
        val wasConnected = connectedState
        val mergedState = chat.mergeState(view.state)
        opening = chat.opening
        released = false
        if (!chat.opening && (chat.connected || chat.convId.isNotEmpty())) everOpened = true
        if (mergedState.busy || chat.failed != null || (chat.connected && !chat.opening)) {
            sending = false
        }
        busySettledEpoch.incrementAndGet()
        promptsEpoch.incrementAndGet()
        handoff.applyHubState(chat.handing, chat.handoffProblem)
        chat.failed?.let(::notice)
        val merged = chat.mergeItems(view.items, stale = hubItemsStale)
        hubItemsStale = !merged.fits
        val beforeView = view
        val nextView = chat.toConvView(merged.items, mergedState)
        mirror(nextView)
        if (nextView === beforeView && (wasBusy != busy || wasConnected != connectedState)) {
            hub.onConversationStateChanged(this)
            hub.onActivityChanged()
        } else if (wasBusy != busy && beforeView.state.busy == nextView.state.busy) {
            hub.onConversationStateChanged(this)
            hub.onActivityChanged()
        }
        return merged.fits
    }

    /** 条目和中枢那份对不上了，在等整份（[applyHubProjection]）。只在主线程上碰。 */
    private var hubItemsStale = false

    /**
     * 将 `zeta-hub` 的后台活跃对话快照（`bg.open_and_send` / `bg.list`）投射到本对话（主线程）。
     * 若在发出请求之后本对话已收到更新的状态事件（轮次结束、关闭、释放、投影或确认变化），晚到的旧快照不会把忙闲、连接或确认状态覆写回去。
     */
    internal fun applyHubBackgroundInfo(
        info: HubBackgroundInfo,
        snapshot: HubBackgroundEpoch? = null,
    ) {
        val base = snapshot ?: activeBackgroundEpoch
        val releasedSince = base != null && releaseEpoch.get() != base.releaseEpoch
        if (releasedSince || released) {
            val wasBusy = busy
            sending = false
            if (wasBusy != busy) {
                hub.onConversationStateChanged(this)
                hub.onActivityChanged()
            }
            return
        }
        val closedSince = base != null && closedEpoch.get() != base.closedEpoch
        val busySettledSince = base != null && busySettledEpoch.get() != base.busySettledEpoch
        val promptsChangedSince = base != null && promptsEpoch.get() != base.promptsEpoch
        val wasBusy = busy
        opening = false
        everOpened = true
        sending = false
        val keepBusy = busySettledSince || closedSince
        val keepPrompts = promptsChangedSince || closedSince
        val nextState = backgroundStateFor(info, keepBusy, keepPrompts)
        val nextConnected = if (closedSince) connectedState else true
        val beforeView = view
        val nextView = view.copy(state = nextState, connected = nextConnected)
        mirror(nextView)
        if (
            wasBusy != busy && (nextView === beforeView || beforeView.state.busy == nextState.busy)
        ) {
            hub.onConversationStateChanged(this)
            hub.onActivityChanged()
        }
    }

    private fun backgroundStateFor(
        info: HubBackgroundInfo,
        keepBusy: Boolean,
        keepPrompts: Boolean,
    ): ConvState {
        val cur = view.state
        return cur.copy(
            key = if (keepBusy) cur.key.ifEmpty { info.key } else info.key.ifEmpty { cur.key },
            session =
                if (keepBusy) cur.session ?: info.sessionId else info.sessionId ?: cur.session,
            title =
                if (keepBusy) cur.title.ifEmpty { info.title }
                else info.title.ifEmpty { cur.title },
            cwd = if (keepBusy) cur.cwd.ifEmpty { info.cwd } else info.cwd.ifEmpty { cur.cwd },
            harness = if (keepBusy) cur.harness else info.harness,
            busy = if (keepBusy) cur.busy else info.busy,
            prompts = if (keepPrompts) cur.prompts else info.prompts,
        )
    }

    /**
     * 收到 `zeta-hub` 的 `conv_rekey` / 事件元数据（主线程）：同步未订阅后台对话的新会话号、key 与标题并触发
     * [ConversationHub.sessionChanged]。
     */
    internal fun applyHubSession(sessionId: String?, key: String = "", title: String = "") {
        val cur = view.state
        val nextSession = sessionId?.takeIf { it.isNotEmpty() } ?: cur.session
        val nextKey = key.ifEmpty { cur.key }
        val nextTitle = title.ifEmpty { cur.title }
        if (nextSession == cur.session && nextKey == cur.key && nextTitle == cur.title) return
        val nextState = cur.copy(session = nextSession, key = nextKey, title = nextTitle)
        updateView(view.copy(state = nextState))
        followSession()
        followTitle(cur, nextState)
    }

    /** 收到 `zeta-hub` 实时 `turnEnding` 事件（清 `busy` 前，主线程）。 */
    internal fun applyHubTurnEnding(text: String) {
        turnRunning = true
        hub.onTurnEnding(this, text)
    }

    /**
     * 收到 `zeta-hub` 实时 `turnFinished` 事件（主线程）；[preserveNewerState] 为真时只触发完成提醒而不回退已被更高序号增量更新的忙碌状态。
     */
    internal fun applyHubTurnFinished(
        stopped: Boolean,
        text: String,
        answer: String,
        preserveNewerState: Boolean = false,
    ) {
        busySettledEpoch.incrementAndGet()
        if (!preserveNewerState && this !== hub.current && answer.isNotEmpty()) {
            updateView(view.copy(items = withFinalAnswer(view.items, answer)))
        }
        turnRunning = false
        if (!preserveNewerState) {
            sending = false
            if (view.state.busy) {
                updateView(view.copy(state = view.state.copy(busy = false)))
            }
        }
        phoneSession?.onTurnEnded()
        hub.onActivityChanged()
        hub.onTurnFinished(this, stopped = stopped, text = text, answer = answer)
    }

    /** 收到 `zeta-hub` `conv_closed` 事件（主线程）：清零随连接失效的运行态，保留对象本身供离线提示或继续发送。 */
    internal fun applyHubClosed() {
        val wasActive = active || opening || connectedState
        val hadPrompts = view.state.prompts.isNotEmpty()
        opening = false
        sending = false
        turnRunning = false
        activeBackgroundEpoch = null
        closedEpoch.incrementAndGet()
        busySettledEpoch.incrementAndGet()
        promptsEpoch.incrementAndGet()
        val st = view.state
        val cleared =
            st.copy(
                process = false,
                busy = false,
                prompts = emptyList(),
                tasks = st.tasks.filterNot { it.running },
                swarm = null,
                hostKey = null,
                rewinding = false,
                canRewind = false,
            )
        if (cleared != st || connectedState) {
            updateView(view.copy(state = cleared, connected = false))
        }
        if (hadPrompts) hub.onPendingChanged(this)
        hub.onConversationStateChanged(this)
        if (wasActive) hub.onActivityChanged()
    }

    /** 收到 `zeta-hub` 实时 `pendingChanged` 事件（主线程）。 */
    internal fun applyHubPendingChanged(prompts: List<UserPrompt>) {
        promptsEpoch.incrementAndGet()
        if (view.state.prompts == prompts) return
        val nextState = view.state.copy(prompts = prompts)
        mirror(view.copy(state = nextState, connected = true))
    }

    companion object {
        /** 选择器里 Claude Code 默认模型那一项的值，也是 set_model、--model 认的写法。 */
        const val DEFAULT_MODEL = "default"

        /** conv.earlier 答出错、重试也没用（会话记录在别处改过）时的 code。 */
        private const val HISTORY_CHANGED = "history_changed"
    }
}

/** 一轮答完时由 turnFinished 补上的回答（[withFinalAnswer]）的编号前缀。 */
private const val SYNTHETIC_ANSWER = "hub-answer-"

/**
 * 中枢没推条目的对话一轮答完时把最终回答 [answer] 接到 [items] 末尾。最后一条是推来的、还在出字的那段（[AnswerItem.streaming]，
 * 离开聊天窗格时这一轮还没答完）时：这一轮答完了它不会再出字，[answer] 接着它往下写的就把它换成完整的，不是的收住它、[answer] 另接在后面。 最后一条是已经出完字的回答、文字和
 * [answer] 一样时不动（推来的就是这一段，或事件重复）；别的情况都是新的一轮，接在后面。 认「还在出字」而不比对文字开头：上一轮出完字的回答不会因为这一轮的回答恰好以它开头就被换掉。
 */
internal fun withFinalAnswer(items: List<ChatItem>, answer: String): List<ChatItem> {
    val last = items.lastOrNull() as? AnswerItem
    val added = AnswerItem(SYNTHETIC_ANSWER + UUID.randomUUID(), answer, streaming = false)
    return when {
        last == null -> items + added
        last.streaming && answer.startsWith(last.text) ->
            items.dropLast(1) + last.copy(text = answer, streaming = false)
        last.streaming -> items.dropLast(1) + last.copy(streaming = false) + added
        last.text == answer -> items
        else -> items + added
    }
}

/** 往上翻载入更早记录的状态。 */
sealed interface EarlierState {
    data object Idle : EarlierState

    data object Loading : EarlierState

    /** 没读到。[retry] 为 false 时重试也没用（会话记录在别处改过，要重新打开对话）。 */
    data class Failed(val message: String, val retry: Boolean) : EarlierState
}
