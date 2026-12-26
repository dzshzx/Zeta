package com.dzshzx.zeta.core

import android.app.Application
import androidx.compose.runtime.mutableStateListOf
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubComposerOps
import com.dzshzx.zeta.phone.AgentDisplay
import com.dzshzx.zeta.phone.CanvasState
import com.dzshzx.zeta.phone.DisconnectReason
import com.dzshzx.zeta.phone.MainDisplayGate
import com.dzshzx.zeta.phone.PhoneBridge
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.phone.RecordDelivery
import com.dzshzx.zeta.phone.ScreenRecording
import com.dzshzx.zeta.phone.ScreenRoom
import com.dzshzx.zeta.phone.VirtualDisplayPool
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject

/** 一个对话的手机工具（SDK 类型的 MCP 服务器 phone，消息走控制通道）。 */
interface PhoneSession {
    /** 对话正被后台运行跑着时挂上（工具调用据此认出后台运行）。 */
    var unattended: Unattended?

    /** 后台屏幕上正开着的应用的名字；没有是 null。 */
    val agentDisplayApp: String?

    /** 应答一条 MCP 消息（在工具线程上调用），[harness] 是发起调用的对话所用的命令行工具。 */
    fun handle(message: JsonObject, harness: String = Harnesses.DEFAULT): JsonObject

    /** 在独立取消作用域 [cancelScope] 内应答一条 MCP 消息；未实现请求级取消的替身默认退回 [handle]。 */
    fun handleScoped(
        message: JsonObject,
        cancelScope: Any = DEFAULT_CANCEL_SCOPE,
        harness: String = Harnesses.DEFAULT,
    ): JsonObject = handle(message, harness)

    /** 取消作用域 [cancelScope] 下编号为 [requestId] 的在途请求；命中返回 true，未实现默认返回 false。 */
    fun cancelRequest(
        requestId: JsonElement,
        reason: String? = null,
        cancelScope: Any = DEFAULT_CANCEL_SCOPE,
    ): Boolean = false

    /** 用户回了消息 [messageId]（或插话）：等着用户的工具调用不再等。 */
    fun onReply(messageId: String)

    /** 用户叫停了：等着的调用不再等。 */
    fun cancelWaiting()

    /** 这一轮结束了。 */
    fun onTurnEnded()

    /**
     * 对话的进程没了：放开暂停、接管这些和进程连着的状态，后台屏幕马上睡下，上面应用的音频焦点随之还回去。屏和应用留给接着的会话，
     * 没有对话拿着时由登记处到点收掉（[PhoneRegistry.prune]）。
     */
    fun detach()

    companion object {
        /** 未显式指定作用域时的默认取消作用域（供 [handle] 与默认 [cancelRequest] 配对）。 */
        val DEFAULT_CANCEL_SCOPE: Any = Any()
    }
}

/** 会话级手机工具的登记与回收入口：真机上是 [PhoneHost]，测试可按需注入假 [PhoneSession]。 */
interface PhoneRegistry {
    /** 主机 [backend] 上会话 [key] 的手机工具：登记过就接着用原来那份，没有就建一份登记上。不提供手机工具的实现返回 null。 */
    fun phoneFor(key: String, backend: String): PhoneSession?

    /** 会话 [key] 登记着的手机工具，只查不建；没有登记时是 null。 */
    fun registered(key: String): PhoneSession? = null

    /** 对话的会话号从 [from] 换成了 [to]：按会话登记的手机工具跟着换键。 */
    fun rekey(phone: PhoneSession, from: String, to: String)

    /** hub 手上的对话变了（换、收、删）：没人用的手机工具收掉，还有后台屏幕的再留一阵。[ids] 是要删的会话，它们的马上收掉。 */
    fun prune(ids: Set<String> = emptySet())

    /** 打开或复用一个按 `(backend, key)` 隔离的外部客户端手机工具会话（带外部胶囊）。需在主线程上调用。 */
    fun openBridged(key: String, backend: String, busy: () -> Boolean): PhoneSession? = null

    /** 查询已登记的外部客户端手机工具会话；不存在时返回 null。需在主线程上调用。 */
    fun bridgeSession(key: String, backend: String): PhoneSession? = null

    /** 通知外部客户端工具调用开始或结束，驱动外部胶囊展示与停留收起。需在主线程上调用。 */
    fun onBridgeCall(
        key: String,
        started: Boolean,
        backend: String,
        callKind: PhoneCallKind = PhoneCallKind.GUI_ENGAGING,
    ) {}

    /** 通知外部客户端已退出：它的标识不会再来，手机工具和后台虚拟屏收掉，还有调用在处理的等最后一个结束。需在主线程上调用。 */
    fun onBridgeClosed(key: String, backend: String) {}
}

/** 建一份手机工具：默认是真的 [PhoneTools]，单元测试换成用假屏、假 root 和可控时钟的。 */
internal fun interface PhoneToolsFactory {
    fun create(
        backend: String,
        beforeCreate: (PhoneTools) -> Unit,
        onScreenGone: () -> Unit,
        isBusy: (PhoneTools) -> Boolean,
        onChanged: () -> Unit,
        recordDelivery: RecordDelivery,
    ): PhoneTools
}

/**
 * 手机工具与后台虚拟屏宿主：按会话保管各对话的 [PhoneTools]、托管经 root 连进来的外部客户端 （[PhoneBridge] 与
 * [bridgeFoci]），并在全应用内统一控制后台屏幕的块数上限（[MAX_SCREENS]）、没人用了最多留多久（[prune]）与息屏休眠。
 */
internal class PhoneHost(
    private val app: Application,
    private val settings: Settings,
    private val conversationsProvider: () -> ConversationStore,
    private val bridgeProvider: () -> HubBridge? = { null },
    private val poolClockMs: () -> Long = System::currentTimeMillis,
    private val poolTtlMs: Long = POOL_TTL_MS,
    private val phoneTools: PhoneToolsFactory =
        PhoneToolsFactory { backend, beforeCreate, onScreenGone, isBusy, onChanged, recordDelivery
            ->
            PhoneTools(
                context = app,
                settings = settings,
                backend = backend,
                beforeCreate = beforeCreate,
                onScreenGone = onScreenGone,
                isBusy = isBusy,
                onChanged = onChanged,
                recordDelivery = recordDelivery,
            )
        },
) : PhoneRegistry {
    private val phones = HashMap<String, PhoneTools>()

    /** 跨会话物理主屏互斥闸门（仅锁主屏，不影响多后台虚拟屏并行）。 */
    internal val mainDisplayGate = MainDisplayGate()

    /**
     * 收掉时还停在后台屏幕上的会话和远程客户端（[phones] 的键和 [BridgeFocus.key]，和 [phones] 同一把锁）。会话会重开，客户端可能还活着：
     * 再来时新建的那份照样停在后台屏幕上（[startWhereLeft]），先让模型知道屏没了，免得它接着点、点到主屏上。
     */
    private val leftOnScreen = HashSet<String>()
    private val main = MainHandler()
    private val recheck = Runnable { prune() }

    /** 空闲 4 分钟 TTL 的休眠虚拟屏回收池（与活跃屏共同计入 [MAX_SCREENS] 上限）。 */
    internal val displayPool =
        VirtualDisplayPool(
            maxScreens = MAX_SCREENS,
            ttlMs = poolTtlMs,
            clockMs = poolClockMs,
            schedule = { delayMs, task -> main.postDelayed(task, delayMs) },
            cancel = { task -> main.removeCallbacks(task) },
        )

    private val bridge by lazy {
        PhoneBridge(
            PhoneBridge.socketName(app.packageName),
            { key, busy -> openLocalBridged(key, busy) },
            { onLocalBridgeClosed() },
            { key, started, callKind ->
                onLocalBridgeCall(key, started, callKind = callKind)
            },
        )
    }

    /**
     * Zeta 之外经 root 连进来用手机工具的客户端（工作站上的 CLI），按客户端标识各一个，带着它那一份手机工具（[BridgeFocus.phone]）。 手机工具不进
     * [phones]：一次调用连一次，调用之间没有连接也要留着（控件编号、后台屏幕上的应用），不跟着对话收掉。它们的后台屏幕和对话的 一起算 [MAX_SCREENS]
     * 的上限、一起被腾（[makeRoom]），最后一个调用结束后闲置满时间就休眠。远程客户端每次启动换一个标识，退出了就收掉（[onBridgeClosed]），
     * 通知丢了也会到点收掉（[prune]）；本机的标识重连时接着用，一直留着。胶囊和对话一起从这里挑。 可观察，只在主线程上增减；工具线程上的 [makeRoom] 只读。
     */
    val bridgeFoci = mutableStateListOf<BridgeFocus>()

    /** 是否有外部客户端正经 [PhoneBridge] 连着（用于保活判定）。 */
    val externalClientConnected: Boolean
        get() = bridge.connected > 0

    /** 启动外部客户端监听。 */
    fun start() {
        bridge.start()
        ScreenRecording.cleanupExpiredAsync(app)
    }

    /** 本机 root 桥接（[PhoneBridge]）客户端 [key] 接入：使用独立命名空间身份，与远程主机彻底隔离。需在主线程上调用。 */
    fun openLocalBridged(key: String, busy: () -> Boolean): PhoneTools =
        openBridgeEntry(
            focusKey = localBridgeKey(key),
            backend = LOCAL_BRIDGE_BACKEND,
            recordDelivery = RecordDelivery.Local,
            busy = busy,
        )

    /** 查询本机 root 桥接客户端 [key] 已登记的手机工具会话。需在主线程上调用。 */
    fun localBridgeSession(key: String): PhoneSession? = focusOf(localBridgeKey(key))?.phone

    /** 通知本机 root 桥接客户端 [key] 的工具调用开始或结束。需在主线程上调用。 */
    fun onLocalBridgeCall(
        key: String,
        started: Boolean,
        callKind: PhoneCallKind = PhoneCallKind.GUI_ENGAGING,
    ) = focusCall(localBridgeKey(key), started, callKind)

    /**
     * 本机 root 桥接的一条连接断开：保活跟着更新（[externalClientConnected]）。手机工具和后台屏幕留着：一次调用连一次，
     * 同一个标识随时会再连上来。需在主线程上调用。
     */
    fun onLocalBridgeClosed() = conversationsProvider().onActivityChanged()

    override fun openBridged(key: String, backend: String, busy: () -> Boolean): PhoneTools =
        openBridgeEntry(
            focusKey = remoteBridgeKey(backend, key),
            backend = backend,
            recordDelivery = uploadTo(backend),
            busy = busy,
        )

    private fun openBridgeEntry(
        focusKey: String,
        backend: String,
        recordDelivery: RecordDelivery,
        busy: () -> Boolean,
    ): PhoneTools {
        val focus =
            focusOf(focusKey)
                ?: BridgeFocus(
                        focusKey,
                        phoneTools
                            .create(
                                backend = backend,
                                beforeCreate = ::makeRoom,
                                onScreenGone = {},
                                isBusy = { busy() },
                                onChanged = ::onPhoneChanged,
                                recordDelivery = recordDelivery,
                            )
                            .also {
                                it.mainDisplayGate = mainDisplayGate
                                it.slot.claimPooled = ::claimPooledDisplay
                                it.onGuiReleased = {
                                    focusOf(focusKey)?.releaseGui()
                                    conversationsProvider().onActivityChanged()
                                }
                                startWhereLeft(focusKey, it)
                            },
                    )
                    .also { bridgeFoci += it }
        onPhoneChanged()
        return focus.phone
    }

    override fun bridgeSession(key: String, backend: String): PhoneSession? =
        focusOf(remoteBridgeKey(backend, key))?.phone

    override fun onBridgeCall(
        key: String,
        started: Boolean,
        backend: String,
        callKind: PhoneCallKind,
    ) = focusCall(remoteBridgeKey(backend, key), started, callKind)

    override fun onBridgeClosed(key: String, backend: String) {
        val focus = focusOf(remoteBridgeKey(backend, key)) ?: return
        focus.closed = true
        dropIfClosed(focus)
    }

    private fun focusOf(focusKey: String): BridgeFocus? = bridgeFoci.firstOrNull {
        it.key == focusKey
    }

    /**
     * 外部客户端的一个工具调用开始（[started]）或结束了：胶囊据此显示、停留、收起。它没有“一轮”，后台屏幕的闲置就从调用结束算，
     * 这期间又有调用就不睡；只碰后台屏幕，不复位手机工具的暂停与接管：同一个客户端可能还有别的调用在处理。
     */
    private fun focusCall(
        focusKey: String,
        started: Boolean,
        callKind: PhoneCallKind = PhoneCallKind.GUI_ENGAGING,
    ) {
        val focus = focusOf(focusKey) ?: return
        if (started) {
            focus.callStarted(callKind = callKind)
            return
        }
        if (focus.callEnded(callKind = callKind)) focus.phone.slot.onTurnEnded()
        dropIfClosed(focus)
    }

    private fun dropIfClosed(focus: BridgeFocus) {
        if (focus.closed && !focus.phone.slot.busy()) drop(focus)
    }

    private fun claimPooledDisplay(): AgentDisplay? = displayPool.claim()

    private fun drop(focus: BridgeFocus) {
        bridgeFoci -= focus
        val phone = focus.phone
        val healthyForPool =
            phone.canvasState.get() !is CanvasState.BackgroundDisconnected &&
                !phone.userControlling &&
                !phone.paused
        val pooled = if (healthyForPool) phone.slot.takeScreenForPool() else null
        phone.destroy()
        if (pooled != null) {
            val activeCount = allPhones().count { it.slot.alive != null }
            displayPool.offer(pooled, activeCount)
        }
        conversationsProvider().onActivityChanged()
    }

    /** 录屏传到主机 [backend] 上：对话在那台主机上跑，读不到手机里的文件。 */
    private fun uploadTo(backend: String): RecordDelivery =
        RecordDelivery.Remote(backend) { target, file, name ->
            bridgeProvider()?.composer?.uploadStagedFile(target, file, name)
                ?: HubComposerOps.StagedUploadResult.Unavailable
        }

    override fun phoneFor(key: String, backend: String): PhoneTools =
        synchronized(phones) {
            phones.getOrPut(key) {
                phoneTools
                    .create(
                        backend = backend,
                        beforeCreate = ::makeRoom,
                        onScreenGone = { prune() },
                        isBusy = ::phoneBusy,
                        onChanged = ::onPhoneChanged,
                        recordDelivery = uploadTo(backend),
                    )
                    .also {
                        it.mainDisplayGate = mainDisplayGate
                        it.slot.claimPooled = ::claimPooledDisplay
                        it.onGuiReleased = { conversationsProvider().onActivityChanged() }
                        startWhereLeft(key, it)
                    }
            }
        }

    private fun startWhereLeft(key: String, phone: PhoneTools) =
        synchronized(phones) {
            if (leftOnScreen.remove(key)) {
                phone.markBackgroundDisconnected(DisconnectReason.RESTORED_LOST)
            }
        }

    private fun rememberWhereLeft(key: String, phone: PhoneTools) =
        synchronized(phones) { if (phone.onAgentDisplay) leftOnScreen += key }

    override fun registered(key: String): PhoneSession? = synchronized(phones) { phones[key] }

    private fun phoneBusy(phone: PhoneTools): Boolean =
        conversationsProvider().liveConversations.any {
            it.phoneSession === phone && (it.busy || it.backgroundTasks > 0)
        }

    /** 对话的会话号变了：登记跟着换。新号下面要是还挂着别的一份（不该有），它已经没人找得到，收掉。 */
    override fun rekey(phone: PhoneSession, from: String, to: String) {
        val target = phone as? PhoneTools ?: return
        val stale =
            synchronized(phones) {
                if (phones[from] !== target) return
                phones.remove(from)
                phones.put(to, target)?.takeIf { it !== target }
            }
        stale?.destroy()
    }

    /**
     * 收掉没有对话拿着的手机工具（和要删的会话 [ids] 的）：没有后台屏幕的马上收；有屏的等手上的调用做完，从最后一次使用算起留
     * [UNHELD_LIMIT_MS]，重开会话还能接着用。在远程主机上正在回答、等确认或有后台任务的对话（[ConversationStore.phoneHolders]），手机上没打开也算拿着，
     * 闲下来放开以后就不算。远程外部客户端的关闭通知会丢，同样按最后一次使用收。在主线程上调用。
     */
    override fun prune(ids: Set<String>) {
        val held = heldPhones()
        val unused =
            synchronized(phones) {
                leftOnScreen -= ids
                val deleted = ids.mapNotNull { phones.remove(it) }
                val left = phones.filterValues {
                    it !in held && (it.slot.alive == null || expired(it, held))
                }
                left.forEach(::rememberWhereLeft)
                phones -= left.keys
                deleted + left.values
            }
        unused.forEach { it.destroy() }
        remoteFoci()
            .filter { expired(it.phone, held) }
            .forEach {
                rememberWhereLeft(it.key, it.phone)
                drop(it)
            }
        scheduleRecheck()
    }

    private fun heldPhones(): Set<PhoneSession?> =
        conversationsProvider().phoneHolders.mapTo(HashSet()) { it.phoneSession }

    private fun remoteFoci(): List<BridgeFocus> = bridgeFoci.filter {
        it.key.startsWith(REMOTE_BRIDGE_PREFIX)
    }

    /** [phone] 没人用多久了；有对话拿着（[held]）、有调用在处理时是 0。 */
    private fun unusedMs(phone: PhoneTools, held: Set<PhoneSession?>): Long =
        if (phone in held || phone.inCall || phone.slot.busy()) 0
        else phone.clock() - phone.slot.lastUse

    private fun expired(phone: PhoneTools, held: Set<PhoneSession?>): Boolean =
        unusedMs(phone, held) >= unheldLimitMs

    /** 还留着后台屏幕或远程客户端时，排一次复查，落在其中最先到点的那个上；同一时刻只排一个。有对话拿着的屏也算：对话不是每条路走掉时都会来 [prune]。 */
    private fun scheduleRecheck() {
        main.removeCallbacks(recheck)
        val held = heldPhones()
        val kept =
            synchronized(phones) { phones.values.filter { it.slot.alive != null } } +
                remoteFoci().map { it.phone }
        val longest = kept.maxOfOrNull { unusedMs(it, held) } ?: return
        main.postDelayed(recheck, unheldLimitMs - longest)
    }

    /** 手机工具报来的变化：调用起止，后台屏幕有了、没了或换了应用。在主线程上调用。 */
    private fun onPhoneChanged() {
        conversationsProvider().onActivityChanged()
        scheduleRecheck()
    }

    /** 全部手机工具。工具线程上也会调用：[bridgeFoci] 要先取快照，边遍历边增减会抛异常。 */
    private fun allPhones(): List<PhoneTools> =
        synchronized(phones) { phones.values.toList() } + bridgeFoci.toList().map { it.phone }

    /** 有手机工具调用正在处理（对话的，或 Zeta 之外的客户端的）：这时结束本应用，那次调用会失败。在主线程上调用。 */
    fun phoneCallRunning(): Boolean = allPhones().any { it.inCall }

    /** 物理息屏时让闲置的后台虚拟屏立即休眠，避免继续向 ImageReader 出帧耗电。在主线程上调用。 */
    fun sleepIdleScreens() {
        allPhones().forEach { it.slot.sleepIfIdle() }
    }

    /**
     * 无障碍悬浮控制断开后，暂停与接管态已无交互入口：作废闸门前挂起的手机工具调用并清零暂停/接管态 （严禁调用 resumeByUser()
     * 放行，避免无人看管误执行高危操作）。在主线程上调用。
     */
    fun releaseOrphanedOverlayPauses() {
        val affected = allPhones().filter { it.paused || it.userControlling || it.gate.held }
        if (affected.isEmpty()) return
        affected.forEach { it.cancelWaiting(PhoneTools.OVERLAY_DETACHED) }
        conversationsProvider().onActivityChanged()
    }

    private fun makeRoom(phone: PhoneTools) {
        val others = allPhones().filter { it !== phone && it.slot.alive != null }
        displayPool.evictOldestIfOverCapacity(others.size, MAX_SCREENS)
        val remainingCap = (MAX_SCREENS - displayPool.size).coerceAtLeast(1)
        ScreenRoom.toFree(
                others,
                remainingCap,
                busy = { it.slot.busy() },
                watching = conversationsProvider().current.phoneSession,
                lastUse = { it.slot.lastUse },
            )
            .forEach { it.slot.releaseAsync(DisconnectReason.EVICTED_CAPACITY) }
    }

    internal companion object {
        /** 本机 root 桥接（[PhoneBridge]）的独立命名空间身份，与任何远程主机 ID 彻底隔离。 */
        const val LOCAL_BRIDGE_BACKEND = "bridge:local"
        private const val REMOTE_BRIDGE_PREFIX = "remote:"

        /** 本机 root 桥接客户端 [key] 对应的焦点键。 */
        fun localBridgeKey(key: String): String = "$LOCAL_BRIDGE_BACKEND/$key"

        /** 远程桥接客户端 `(backend, key)` 对应的焦点键，与本机桥接彻底隔离。 */
        fun remoteBridgeKey(backend: String, key: String): String =
            "$REMOTE_BRIDGE_PREFIX$backend/$key"

        /** 全应用最多同时留几块后台屏幕：每块都连着一个 root 辅助进程和屏上开着的应用，太多了内存吃不消。 */
        const val MAX_SCREENS = 3

        /** 休眠虚拟屏回收池空闲 TTL（4 分钟）。 */
        const val POOL_TTL_MS = VirtualDisplayPool.DEFAULT_TTL_MS

        /** 没人用的后台屏幕最多再留多久。睡下时音频焦点已经还了，留着只占内存；太短，重开会话就接不上原来那块屏。 */
        const val UNHELD_LIMIT_MS = 30 * 60_000L

        private val unheldLimitMs
            get() = TestTimer.AgentDisplayUnheld.ms(UNHELD_LIMIT_MS)
    }
}
