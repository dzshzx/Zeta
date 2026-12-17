package com.dzshzx.zeta.core

import android.app.Application
import androidx.compose.runtime.mutableStateListOf
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubComposerOps
import com.dzshzx.zeta.phone.PhoneBridge
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.phone.RecordDelivery
import com.dzshzx.zeta.phone.ScreenRoom
import kotlinx.serialization.json.JsonObject

/** 一个对话的手机工具（SDK 类型的 MCP 服务器 phone，消息走控制通道）。 */
interface PhoneSession {
    /** 对话正被后台运行跑着时挂上（工具调用据此认出后台运行）。 */
    var unattended: Unattended?

    /** 后台屏幕上正开着的应用的名字；没有是 null。 */
    val agentDisplayApp: String?

    /** 应答一条 MCP 消息（在工具线程上调用），[harness] 是发起调用的对话所用的命令行工具。 */
    fun handle(message: JsonObject, harness: String = Harnesses.DEFAULT): JsonObject

    /** 用户回了消息 [messageId]（或插话）：等着用户的工具调用不再等。 */
    fun onReply(messageId: String)

    /** 用户叫停了：等着的调用不再等。 */
    fun cancelWaiting()

    /** 这一轮结束了。 */
    fun onTurnEnded()

    /** 对话的进程没了：放开暂停、接管这些和进程连着的状态。 */
    fun detach()
}

/** 会话级手机工具的登记与回收入口：真机上是 [PhoneHost]，测试可按需注入假 [PhoneSession]。 */
interface PhoneRegistry {
    /** 主机 [backend] 上会话 [key] 的手机工具：登记过就接着用原来那份；没有时是 null。 */
    fun phoneFor(key: String, backend: String): PhoneSession?

    /** 对话的会话号从 [from] 换成了 [to]：按会话登记的手机工具跟着换键。 */
    fun rekey(phone: PhoneSession, from: String, to: String)

    /** hub 手上的对话变了（换、收、删）：没人用的手机工具收掉。[ids] 是要删的会话，它们的一并收掉。 */
    fun prune(ids: Set<String> = emptySet())

    /** 要靠手机 Debian 的对话都收掉了（换环境）：只留 [kept] 里的手机工具，别的一并收掉。 */
    fun dropExcept(kept: Set<PhoneSession>)

    /** 打开或复用一个按 `(backend, key)` 隔离的外部客户端手机工具会话（带外部胶囊）。需在主线程上调用。 */
    fun openBridged(key: String, backend: String, busy: () -> Boolean): PhoneSession? = null

    /** 查询已登记的外部客户端手机工具会话；不存在时返回 null。需在主线程上调用。 */
    fun bridgeSession(key: String, backend: String): PhoneSession? = null

    /** 通知外部客户端工具调用开始或结束，驱动外部胶囊展示与停留收起。需在主线程上调用。 */
    fun onBridgeCall(key: String, started: Boolean, backend: String) {}

    /** 通知外部客户端已断开，允许其后台虚拟屏闲置休眠。需在主线程上调用。 */
    fun onBridgeClosed(key: String, backend: String) {}
}

/**
 * 手机工具与后台虚拟屏宿主：按会话保管各对话的 [PhoneTools]、托管经 root 连进来的外部客户端 （[PhoneBridge] 与
 * [bridgeFoci]），并在全应用内统一控制后台屏幕上限（[MAX_SCREENS]）与息屏休眠。
 */
internal class PhoneHost(
    private val app: Application,
    private val settings: Settings,
    private val conversationsProvider: () -> ConversationStore,
    private val bridgeProvider: () -> HubBridge? = { null },
) : PhoneRegistry {
    private val phones = HashMap<String, PhoneTools>()

    private val bridge by lazy {
        PhoneBridge(
            PhoneBridge.socketName(app.packageName),
            { key, busy -> openLocalBridged(key, busy) },
            { key -> onLocalBridgeClosed(key) },
            { key, started -> onLocalBridgeCall(key, started) },
        )
    }

    /**
     * Zeta 之外经 root 连进来用手机工具的客户端（工作站上的 Claude Code），按客户端标识各一个，带着它那一份手机工具（[BridgeFocus.phone]）。
     * 手机工具不进 [phones]：一次调用连一次，调用之间没有连接也要留着（控件编号、后台屏幕上的应用），不跟着对话收掉。它们的后台屏幕和对话的 一起算 [MAX_SCREENS]
     * 的上限、一起被腾（[makeRoom]），连接断开后照样闲置休眠（[onBridgeClosed]）。胶囊和对话一起从这里挑。 可观察，只在主线程上加；工具线程上的 [makeRoom]
     * 只读。
     */
    val bridgeFoci = mutableStateListOf<BridgeFocus>()

    /** 是否有外部客户端正经 [PhoneBridge] 连着（用于保活判定）。 */
    val externalClientConnected: Boolean
        get() = bridge.connected > 0

    /** 启动外部客户端监听。 */
    fun start() = bridge.start()

    /** 本机 root 桥接（[PhoneBridge]）客户端 [key] 接入：使用独立命名空间身份，与远程主机彻底隔离。需在主线程上调用。 */
    fun openLocalBridged(key: String, busy: () -> Boolean): PhoneTools =
        openBridgeEntry(
            focusKey = localBridgeKey(key),
            backend = LOCAL_BRIDGE_BACKEND,
            recordDelivery = RecordDelivery.Local,
            busy = busy,
        )

    /** 查询本机 root 桥接客户端 [key] 已登记的手机工具会话。需在主线程上调用。 */
    fun localBridgeSession(key: String): PhoneSession? =
        bridgeFoci.firstOrNull { it.key == localBridgeKey(key) }?.phone

    /** 通知本机 root 桥接客户端 [key] 的工具调用开始或结束。需在主线程上调用。 */
    fun onLocalBridgeCall(key: String, started: Boolean) {
        val focus = bridgeFoci.firstOrNull { it.key == localBridgeKey(key) } ?: return
        if (started) focus.callStarted() else focus.callEnded()
    }

    /** 通知本机 root 桥接客户端 [key] 断开连接。需在主线程上调用。 */
    fun onLocalBridgeClosed(key: String) {
        bridgeFoci.firstOrNull { it.key == localBridgeKey(key) }?.phone?.slot?.onTurnEnded()
        conversationsProvider().onActivityChanged()
    }

    override fun openBridged(key: String, backend: String, busy: () -> Boolean): PhoneTools =
        openBridgeEntry(
            focusKey = remoteBridgeKey(backend, key),
            backend = backend,
            recordDelivery = recordDeliveryFor(backend),
            busy = busy,
        )

    private fun openBridgeEntry(
        focusKey: String,
        backend: String,
        recordDelivery: RecordDelivery,
        busy: () -> Boolean,
    ): PhoneTools {
        val focus =
            bridgeFoci.firstOrNull { it.key == focusKey }
                ?: BridgeFocus(
                        focusKey,
                        PhoneTools(
                            context = app,
                            settings = settings,
                            backend = backend,
                            beforeCreate = ::makeRoom,
                            isBusy = { busy() },
                            onChanged = { conversationsProvider().onActivityChanged() },
                            recordDelivery = recordDelivery,
                        ),
                    )
                    .also { bridgeFoci += it }
        conversationsProvider().onActivityChanged()
        return focus.phone
    }

    override fun bridgeSession(key: String, backend: String): PhoneSession? =
        bridgeFoci.firstOrNull { it.key == remoteBridgeKey(backend, key) }?.phone

    /** 外部客户端 [key] 的一个工具调用开始（[started]）或结束了：胶囊据此显示、停留、收起。在主线程上调用。 */
    override fun onBridgeCall(key: String, started: Boolean, backend: String) {
        val focus = bridgeFoci.firstOrNull { it.key == remoteBridgeKey(backend, key) } ?: return
        if (started) focus.callStarted() else focus.callEnded()
    }

    /**
     * 外部客户端 [key] 断开了一条连接：和对话的一轮结束一样，后台屏幕闲置满时间就休眠（这期间又有调用就不睡）。
     * 只碰后台屏幕，不复位手机工具的暂停与接管：同一个客户端可能还有别的连接在调用。在主线程上调用。
     */
    override fun onBridgeClosed(key: String, backend: String) {
        bridgeFoci
            .firstOrNull { it.key == remoteBridgeKey(backend, key) }
            ?.phone
            ?.slot
            ?.onTurnEnded()
        conversationsProvider().onActivityChanged()
    }

    private fun recordDeliveryFor(backend: String): RecordDelivery =
        if (backend.isBlank() || backend == LOCAL_BRIDGE_BACKEND || backend == Backends.LOCAL) {
            RecordDelivery.Local
        } else {
            RecordDelivery.Remote(backend) { target, file, name ->
                bridgeProvider()?.composer?.uploadStagedFile(target, file, name)
                    ?: HubComposerOps.StagedUploadResult.Unavailable
            }
        }

    override fun phoneFor(key: String, backend: String): PhoneTools =
        synchronized(phones) {
            phones.getOrPut(key) {
                PhoneTools(
                    context = app,
                    settings = settings,
                    backend = backend,
                    beforeCreate = ::makeRoom,
                    onScreenGone = { prune() },
                    isBusy = ::phoneBusy,
                    onChanged = { conversationsProvider().onActivityChanged() },
                    recordDelivery = recordDeliveryFor(backend),
                )
            }
        }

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

    /** 丢掉没有后台屏幕、也没有对话在用的那些（和要删的会话 [ids] 的），免得登记越积越多。在主线程上调用。 */
    override fun prune(ids: Set<String>) {
        val inUse = conversationsProvider().liveConversations.mapTo(HashSet()) { it.phoneSession }
        val unused =
            synchronized(phones) {
                ids.mapNotNull { phones.remove(it) } +
                    phones.values
                        .filter { it !in inUse && it.slot.alive == null }
                        .also { phones.values.removeAll(it.toSet()) }
            }
        unused.forEach { it.destroy() }
    }

    override fun dropExcept(kept: Set<PhoneSession>) {
        synchronized(phones) {
                phones.values.filter { it !in kept }.also { phones.values.removeAll(it.toSet()) }
            }
            .forEach { it.destroy() }
    }

    private fun allPhones(): List<PhoneTools> =
        synchronized(phones) { phones.values.toList() } + bridgeFoci.map { it.phone }

    /** 有手机工具调用正在处理（对话的，或 Zeta 之外的客户端的）：这时结束本应用，那次调用会失败。在主线程上调用。 */
    fun phoneCallRunning(): Boolean = allPhones().any { it.inCall }

    /** 物理息屏时让闲置的后台虚拟屏立即休眠，避免继续向 ImageReader 出帧耗电。在主线程上调用。 */
    fun sleepIdleScreens() {
        allPhones().forEach { it.slot.sleepIfIdle() }
    }

    private fun makeRoom(phone: PhoneTools) {
        val others = allPhones().filter { it !== phone && it.slot.alive != null }
        ScreenRoom.toFree(
                others,
                MAX_SCREENS,
                busy = { it.slot.busy() },
                watching = conversationsProvider().current.phoneSession,
                lastUse = { it.slot.lastUse },
            )
            .forEach { it.slot.releaseAsync() }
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
    }
}
