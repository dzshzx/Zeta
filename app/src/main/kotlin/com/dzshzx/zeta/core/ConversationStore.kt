package com.dzshzx.zeta.core

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubConversationOps
import com.dzshzx.zeta.core.hub.SessionRef
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.PhoneTools
import java.util.IdentityHashMap
import kotlin.concurrent.thread

/** 空实现 [PhoneRegistry]，供不挂载 Android 手机工具宿主的纯逻辑与设置单元测试复用。 */
internal object NoOpPhoneRegistry : PhoneRegistry {
    override fun phoneFor(key: String, backend: String): PhoneSession? = null

    override fun rekey(phone: PhoneSession, from: String, to: String) = Unit

    override fun prune(ids: Set<String>) = Unit

    override fun dropExcept(kept: Set<PhoneSession>) = Unit
}

/** 空实现 [TurnEvents]，供纯逻辑与协议单元测试复用。 */
internal object NoOpTurnEvents : TurnEvents {
    override fun watchChanged() = Unit

    override fun activityChanged() = Unit

    override fun pendingChanged(conversation: Conversation) = Unit

    override fun turnEnding(conversation: Conversation, text: String) = Unit

    override fun turnFinished(
        conversation: Conversation,
        stopped: Boolean,
        text: String,
        preview: String,
        answer: String,
    ) = Unit

    override fun sessionChanged(from: String, to: String) = Unit
}

/**
 * 独立对话管理深度模块：维护唯一前台对话 [current]、后台停放列表 [parked]、界面前后台状态 [foreground]、
 * 外部导入状态（[pendingIntake]/[incoming]）以及统一的后台运行观察者与生命周期编排。
 */
class ConversationStore
internal constructor(
    internal val deviceSettings: DeviceSettingsStore,
    private val bridgeProvider: () -> HubBridge? = { null },
    internal val sessionListProvider: () -> SessionList? = { null },
    private val draftsProvider: () -> ComposerDrafts? = { null },
    private val phoneRegistryProvider: () -> PhoneRegistry = { NoOpPhoneRegistry },
    private val turnEventsProvider: () -> TurnEvents = { NoOpTurnEvents },
    private val isEnvironmentWorking: () -> Boolean = { false },
    internal val overlayFactory:
        (ConversationStore, Conversation, PhoneTools) -> ConversationFocus? =
        { _, _, _ ->
            null
        },
    private val onForegroundChanged: (Boolean) -> Unit = {},
    private val onDropDebianExtra: () -> Unit = {},
) {
    internal val convOps: HubConversationOps?
        get() = bridgeProvider()?.conversations

    internal val phoneRegistry: PhoneRegistry
        get() = phoneRegistryProvider()

    private val turnEvents: TurnEvents
        get() = turnEventsProvider()

    private val main = MainHandler()

    /** 从外面送进来（分享、打开、截屏）、还等用户选放进哪个对话的东西。 */
    var pendingIntake by mutableStateOf<Intake?>(null)

    /** 已经定了放进当前对话、等它的输入栏取走的东西。 */
    var incoming by mutableStateOf<Intake?>(null)

    private var currentState by mutableStateOf(blank())

    /** 界面上的唯一当前前台对话（可观察）。换了就通知焦点提醒更新。 */
    var current: Conversation
        get() = currentState
        private set(value) {
            currentState = value
            turnEvents.watchChanged()
        }

    private var shown by mutableStateOf(false)

    /** 界面是否正在显示（可观察）。切到后台时普通闲置前台对话不主动释放，由中枢按 away 关闭空闲远端连接。 */
    var foreground: Boolean
        get() = shown
        set(value) {
            shown = value
            onForegroundChanged(value)
            turnEvents.watchChanged()
        }

    /** 切走的对话（parked）：不在前台显示、仍保持追踪的对话，按切走先后排列。 */
    private val parked = mutableStateListOf<Conversation>()

    /** 冷启动时 Debian 尚未就绪、待就绪后打开的会话号。 */
    private var openWhenReady: String? = null

    /** 正在被后台运行（定时任务、通知触发、数字助理等）观察的对话及其监听集合。 */
    private val backgroundObservers =
        IdentityHashMap<Conversation, MutableList<BackgroundRunObserver>>()

    /** 每个对话当前排期的延迟回收任务，重复触发时先取消旧任务避免堆积。 */
    private val retireTasks = IdentityHashMap<Conversation, Runnable>()

    /** Zeta 手上的全部对话：当前对话在前，随后是切到后台仍在跑的对话（可观察）。 */
    val liveConversations: List<Conversation>
        get() = listOf(current) + parkedConversations

    /** 切到后台仍在跑的对话，不含当前对话，按切走先后排列（可观察）。 */
    val parkedConversations: List<Conversation>
        get() = parked.filter { it !== current }

    /** 用户正看着这个对话（应用在前台且显示的正是它）。 */
    fun isWatching(conversation: Conversation): Boolean = foreground && conversation === current

    /** 远程主机 [id] 上有对话正在进行（回答、等确认或后台任务）。 */
    fun hostWorking(id: String): Boolean = liveConversations.any { it.backend == id && it.active }

    /** 依赖 Debian 的主机上有对话正在进行。 */
    val conversationsWorking: Boolean
        get() = liveConversations.any { it.active && deviceSettings.needsDebian(it.backend) }

    internal fun blank(
        backend: String = deviceSettings.backend,
        cwd: String = deviceSettings.defaultCwd(backend),
    ): Conversation =
        Conversation(
            store = this,
            cwd = cwd,
            sessionId = null,
            title = "",
            backend = backend,
            harness = deviceSettings.defaultHarness(backend),
        )

    /** 当前对话还没开始时，按当前默认工作目录重建它并保留所选工具。在主线程调用。 */
    fun renewBlank() {
        val old = current
        if (!old.notStarted) return
        replaceCurrent(blank().also { if (it.backend == old.backend) it.takeChoicesFrom(old) })
    }

    /** 换上一个新对话，开在侧栏正看着的主机上。在主线程调用。 */
    fun startNew(cwd: String? = null) {
        val next = if (cwd == null) blank() else blank(cwd = cwd)
        replaceCurrent(next)
        next.ensureOpened()
    }

    /** 结束当前对话背后的进程（含外部占用），留在当前对话页；需要确认时经 [onConfirm] 交回确认文案。在主线程调用。 */
    fun endCurrent(
        confirmed: Boolean = false,
        onConfirm: (ActionConfirm) -> Unit = {},
    ) {
        val target = current
        if (target.endProcess(confirmed, onConfirm)) return
        val sessionId = target.sessionId ?: return
        sessionListProvider()
            ?.endRefs(
                listOf(SessionRef(target.backend, sessionId)),
                confirmed = confirmed,
                onConfirm = onConfirm,
            )
    }

    /** 换环境时收掉所有依赖 Debian 主机上的对话。在主线程调用。 */
    fun dropConversations() {
        deviceSettings.backends.filter(deviceSettings::needsDebian).forEach { id ->
            Harnesses.ALL.forEach { h -> deviceSettings.resetModels(id, h, reread = false) }
        }
        val dropped = liveConversations.filter { deviceSettings.needsDebian(it.backend) }
        dropped.forEach { it.detachLocally() }
        parked.removeAll(dropped)
        if (current in dropped) current = blank()
        phoneRegistry.dropExcept(
            liveConversations.mapNotNullTo(HashSet()) { it.phoneSession },
        )
        convOps?.dropDebianConversations(deviceSettings::needsDebian)
        if (deviceSettings.needsDebian(deviceSettings.backend)) sessionListProvider()?.clear()
        onDropDebianExtra()
    }

    /** 远程主机 [id] 断开或改连法时本地放开其全部对话。在主线程调用。 */
    internal fun releaseHost(id: String) {
        val there = liveConversations.filter { it.backend == id }
        there.forEach { it.detachLocally() }
        convOps?.detachBackend(id)
        parked.removeAll(there.toSet())
        phoneRegistry.prune()
    }

    /** 远程主机恢复连接时，若当前对话就在那台且已有会话号，则重建并重新打开。在主线程调用。 */
    internal fun reconnectHost(id: String) {
        if (deviceSettings.backend == id) deviceSettings.refreshClaudeDefaults(id)
        val shown = current
        val session = shown.sessionId ?: return
        if (shown.backend == id) {
            val next =
                Conversation(
                    store = this,
                    cwd = shown.cwd,
                    sessionId = session,
                    title = shown.title,
                    backend = id,
                    harness = shown.harness,
                )
            replaceCurrent(next)
            convOps?.openSession(
                conversation = next,
                backend = id,
                sessionId = session,
                file = null,
                cwd = next.cwd,
                title = next.title,
                harness = next.harness,
            )
        }
    }

    /** 清理已删除主机名下的全部对话。在主线程调用。 */
    internal fun removeHostsNotIn(ids: Set<String>) {
        val gone = liveConversations.filter { it.backend !in ids }
        if (gone.isEmpty()) return
        for (conversation in gone) parked.remove(conversation)
        gone.forEach { it.shutdown() }
        if (current.backend !in ids) current = blank()
        phoneRegistry.prune()
    }

    /** 换账号前关掉指定主机（及可选工具）上闲着的对话进程；有对话进行中时返回 false。 */
    fun closeIdleConversations(backend: String, harness: String? = null): Boolean {
        if (!canChangeLogin(backend, harness)) return false
        val matches = onHost(backend, harness)
        if (matches(current)) current.shutdown()
        val there = parked.filter(matches)
        there.forEach { it.shutdown() }
        parked.removeAll(there)
        phoneRegistry.prune()
        return true
    }

    /** 指定主机（及可选工具）当前无活跃对话（本机同时要求未在装/维护环境），允许修改登录态。 */
    fun canChangeLogin(backend: String, harness: String? = null): Boolean {
        val matches = onHost(backend, harness)
        return liveConversations.none { it.active && matches(it) } &&
            (backend != Backends.LOCAL || !isEnvironmentWorking())
    }

    private fun onHost(backend: String, harness: String?): (Conversation) -> Boolean {
        val target = harness?.let(Harnesses::normalize)
        return {
            it.backend == backend && (target == null || Harnesses.normalize(it.harness) == target)
        }
    }

    fun open(summary: SessionSummary) {
        if (current.sessionId == summary.id) return
        val next = parkedFor(summary.id) ?: conversationOf(summary)
        replaceCurrent(next)
        deviceSettings.followBackend(current.backend)
        convOps?.openSession(
            conversation = next,
            backend = summary.backend,
            sessionId = summary.id,
            file = summary.file.ifBlank { null },
            cwd = next.cwd,
            title = next.title,
            harness = summary.harness,
        )
    }

    /**
     * 通过 `conversation://` 链接打开指定主机上的已有会话：先查本地列表缓存，未命中再调 `sessions.lookup` 向主机核实； 绝不直接凭空调用
     * `conv.open` 避免建立空对话。目标找到时打开会话并回调 [onOpened]，找不到时在主线程回调 [onMissing]。
     */
    fun openConversationLink(
        backend: String,
        sessionId: String,
        onOpened: () -> Unit = {},
        onMissing: () -> Unit = {},
    ) {
        if (backend.isBlank() || sessionId.isBlank()) {
            onMissing()
            return
        }
        if (current.backend == backend && current.sessionId == sessionId) {
            onOpened()
            return
        }
        val sessionList = sessionListProvider()
        if (sessionList == null) {
            onMissing()
            return
        }
        sessionList.sessions
            .firstOrNull { it.backend == backend && it.id == sessionId }
            ?.let {
                open(it)
                onOpened()
                return
            }
        if (!deviceSettings.usable(backend)) {
            onMissing()
            return
        }
        thread(name = "zeta-conv-link", isDaemon = true) {
            val found =
                sessionList.find(listOf(sessionId), backend)?.firstOrNull {
                    it.id == sessionId && it.file.isNotBlank()
                }
            main.post {
                if (found != null) {
                    open(found)
                    onOpened()
                } else {
                    onMissing()
                }
            }
        }
    }

    private fun conversationOf(summary: SessionSummary) =
        Conversation(
            store = this,
            cwd = summary.cwd.ifBlank { deviceSettings.defaultCwd(summary.backend) },
            sessionId = summary.id,
            title = summary.title.ifBlank { summary.shownPreview.clipChars(40) },
            backend = summary.backend,
            harness = summary.harness,
        )

    fun branch(turnItemId: String) {
        val source = current
        if (source.sessionId == null || !source.canRewind) return
        val child =
            Conversation(
                store = this,
                cwd = source.cwd,
                sessionId = null,
                title = "",
                backend = source.backend,
                fork = Conversation.Fork(source, turnItemId),
                harness = source.harness,
            )
        val bridge = convOps
        if (bridge == null) {
            replaceCurrent(child)
            return
        }
        bridge.fork(
            source = source,
            child = child,
            last = turnItemId,
            // 分叉应答后、轮到这里之前用户已经切走：child 已在中枢绑定，却不是当前对话也不在后台列表里，没人会收它，这里放掉
            onForked = {
                if (current === source) replaceCurrent(child) else bridge.leaveBackground(child)
            },
            onFailed = { detail -> source.notice(detail) },
        )
    }

    fun openConversation(key: String) {
        val running = findConversation(key)
        if (running === current) return
        if (running != null) {
            replaceCurrent(running)
            deviceSettings.followBackend(running.backend)
            running.sessionId?.let { sid ->
                convOps?.openSession(
                    conversation = running,
                    backend = running.backend,
                    sessionId = sid,
                    file = null,
                    cwd = running.cwd,
                    title = running.title,
                    harness = running.harness,
                )
            }
            return
        }
        val sessions = sessionListProvider() ?: return
        val listed = sessions.sessions.filter { it.id == key }.maxByOrNull { it.updated }
        when {
            listed != null -> open(listed)
            !sessions.lookup(key, ::open) -> openWhenReady = key
        }
    }

    /** 本机环境就绪后补打开挂起的会话请求。 */
    internal fun consumePendingOpenOnReady() {
        openWhenReady?.let {
            openWhenReady = null
            openConversation(it)
        }
    }

    fun findConversation(key: String): Conversation? =
        if (current.sessionId == key || current.key == key) current else parkedFor(key)

    private fun parkedFor(key: String): Conversation? = parked.firstOrNull { it.openKey == key }

    fun park(conversation: Conversation) {
        if (conversation !in parked) parked += conversation
    }

    internal fun unpark(conversation: Conversation) {
        if (conversation !== current) parked.remove(conversation)
    }

    /** 统一的后台对话运行入口（定时任务、通知触发、数字助理共用）。在主线程调用。 */
    fun runInBackground(
        request: BackgroundRunRequest,
        observer: BackgroundRunObserver? = null,
    ): BackgroundRunHandle? {
        val conversation = request.conversation
        val bridge = convOps
        if (bridge == null) {
            val reason = deviceSettings.unavailableReason(request.spec.backend)
            if (request.recordErrorNotice) conversation.recordBackgroundSendError(reason)
            onActivityChanged()
            observer?.onSendDone(null, reason)
            return null
        }
        val adopt = conversation !== current && conversation !in parked
        if (request.unattended != null) conversation.unattended = request.unattended
        if (request.watchLive) conversation.watchLive(true)
        if (adopt) park(conversation)
        val handle =
            observer?.let { addBackgroundObserver(conversation, it) } ?: BackgroundRunHandle {}
        conversation.beginBackgroundSend()
        onActivityChanged()
        bridge.openBackgroundAndSend(conversation, request.spec) { convId, error ->
            val busyChanged =
                conversation.finishBackgroundSend(error, request.recordErrorNotice, notify = false)
            if (error != null) cleanupFailedBackgroundRun(request, adopt)
            if (observer != null && isBackgroundObserverActive(conversation, observer)) {
                observer.onSendDone(convId, error)
            }
            if (busyChanged) onConversationStateChanged(conversation)
            onActivityChanged()
        }
        return handle
    }

    private fun cleanupFailedBackgroundRun(request: BackgroundRunRequest, adopt: Boolean) {
        val conversation = request.conversation
        if (!adopt || conversation === current || conversation.active) return
        parked.remove(conversation)
        if (request.watchLive) conversation.watchLive(false)
        if (request.unattended != null && conversation.unattended === request.unattended) {
            conversation.unattended = null
        }
        phoneRegistry.prune()
    }

    private fun addBackgroundObserver(
        conversation: Conversation,
        observer: BackgroundRunObserver,
    ): BackgroundRunHandle {
        val list = backgroundObservers.getOrPut(conversation) { ArrayList() }
        list.add(observer)
        return BackgroundRunHandle {
            val currentList = backgroundObservers[conversation] ?: return@BackgroundRunHandle
            currentList.remove(observer)
            if (currentList.isEmpty()) backgroundObservers.remove(conversation)
        }
    }

    private fun isBackgroundObserverActive(
        conversation: Conversation,
        observer: BackgroundRunObserver,
    ): Boolean = backgroundObservers[conversation]?.any { it === observer } == true

    private fun notifyBackgroundObservers(
        conversation: Conversation,
        deliver: (BackgroundRunObserver) -> Unit,
    ) {
        val snapshot = backgroundObservers[conversation]?.toList() ?: return
        for (observer in snapshot) {
            if (isBackgroundObserverActive(conversation, observer)) deliver(observer)
        }
    }

    fun closeSessions(refs: Set<SessionRef>) {
        fun matches(c: Conversation) = SessionRef(c.backend, c.openKey) in refs
        if (matches(current)) replaceCurrent(blank(), end = true)
        parked.filter(::matches).forEach(::closeParked)
        val kept = liveConversations.mapTo(hashSetOf()) { it.openKey }
        phoneRegistry.prune(refs.mapTo(hashSetOf()) { it.id } - kept)
    }

    private fun closeParked(conversation: Conversation) {
        parked.remove(conversation)
        conversation.shutdown()
    }

    private fun replaceCurrent(next: Conversation, end: Boolean = false) {
        val leaving = current
        if (end || !leaving.active) {
            parked.remove(leaving)
            if (end) leaving.shutdown() else leaving.leave()
        } else {
            park(leaving)
        }
        parked.remove(next)
        current = next
        phoneRegistry.prune()
    }

    // ---- 对话事件汇聚与转发 ----

    fun sessionChanged(conversation: Conversation, from: String, to: String) {
        conversation.phoneSession?.let { phoneRegistry.rekey(it, from, to) }
        draftsProvider()?.rekey(conversation, from, to)
        turnEvents.sessionChanged(from, to)
        notifyBackgroundObservers(conversation) { it.onSessionChanged(from, to) }
    }

    fun onTurnEnding(conversation: Conversation, text: String) =
        turnEvents.turnEnding(conversation, text)

    fun onTurnFinished(
        conversation: Conversation,
        stopped: Boolean = false,
        text: String = Strings.coreTurnDone(),
        preview: String = "",
        answer: String = "",
    ) {
        retireWhenIdle(conversation)
        turnEvents.turnFinished(conversation, stopped, text, preview, answer)
        notifyBackgroundObservers(conversation) { it.onTurnFinished(stopped, text, answer) }
        if (conversation.backend !in deviceSettings.listedBackends) return
        if (conversation.sessionId == null) sessionListProvider()?.refresh()
    }

    fun onBackgroundTasksDone(conversation: Conversation) = retireWhenIdle(conversation)

    /** 详情页订阅、watchLive 或悬浮胶囊/结果卡片解除占用后，若后台对话已空闲则重新排期延迟回收。 */
    internal fun onWatchOrOverlayReleased(conversation: Conversation) {
        if (conversation !== current && conversation in parked && !conversation.active) {
            retireWhenIdle(conversation)
        }
    }

    private fun shouldRetire(conversation: Conversation): Boolean {
        if (conversation === current || isWatching(conversation) || conversation.active) {
            return false
        }
        if (convOps?.isConversationWatched(conversation) == true) return false
        if (turnEvents.isRetainedByOverlay(conversation)) return false
        return true
    }

    private fun retireWhenIdle(conversation: Conversation) {
        retireTasks.remove(conversation)?.let { main.removeCallbacks(it) }
        if (conversation === current) return
        val task = Runnable {
            retireTasks.remove(conversation)
            if (shouldRetire(conversation)) {
                parked.remove(conversation)
                conversation.leave()
                phoneRegistry.prune()
            }
        }
        retireTasks[conversation] = task
        main.postDelayed(task, RETIRE_DELAY_MS)
    }

    fun onPendingChanged(conversation: Conversation) {
        retireWhenIdle(conversation)
        turnEvents.pendingChanged(conversation)
        notifyBackgroundObservers(conversation) { it.onPendingChanged() }
    }

    internal fun onConversationStateChanged(conversation: Conversation) {
        notifyBackgroundObservers(conversation) { it.onStateChanged() }
    }

    fun onActivityChanged() = turnEvents.activityChanged()

    fun interruptAll() {
        liveConversations.filter { it.busy }.forEach { it.interrupt() }
    }

    companion object {
        /** 没人看着又闲着的对话等多久再放开（延迟释放）。 */
        const val RETIRE_DELAY_MS = 5_000L
    }
}
