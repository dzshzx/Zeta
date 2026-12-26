package com.dzshzx.zeta.phone

import android.content.Context
import android.graphics.Path
import android.graphics.Rect
import android.view.Display
import android.view.accessibility.AccessibilityNodeInfo
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.PhoneSession
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.Unattended
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.core.diag.DiagEvents
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.tools.CallContext
import com.dzshzx.zeta.phone.tools.PrivilegedShell
import com.dzshzx.zeta.phone.tools.Shell
import com.dzshzx.zeta.phone.tools.toolFailure
import com.dzshzx.zeta.ui.overlay.OverlayCaptureRegistry
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.ConcurrentLinkedQueue
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import java.util.concurrent.locks.Condition
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.thread
import kotlin.concurrent.withLock
import kotlin.math.max
import kotlin.math.roundToInt
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject

/**
 * 交给 CLI 的“手机”工具：读屏、点按、输入、开应用、在 Android 侧以 root 执行命令。
 *
 * 它是一个 MCP 服务器，但不开端口：CLI 把 MCP 消息夹在本来就有的控制通道里发过来 （`--mcp-config` 里声明 `{"type":"sdk"}`），[handle]
 * 处理完再原路送回去。
 *
 * 坐标一律用“截图坐标”：屏幕按比例缩到长边不超过 [MAX_EDGE] 之后的像素。 这样模型看到的截图、控件列表里的位置、它填的点击位置是同一套数，不用换算。
 *
 * 每个会话一份（由 PhoneHost 按会话登记）：应用默认开在这个会话自己的后台屏幕（[VirtualScreen]）上，不占用主屏，
 * 几个对话同时操作手机也互不干扰。工具作用在“当前屏幕”上：最近一次打开应用的那块。 后台屏幕的建、睡、醒、释放在
 * [AgentDisplaySlot]：对话的进程结束时屏留着、睡下，重新打开会话、接着发送时还是那块屏和上面的应用。 屏幕这一套工具的定义和说法在
 * [ScreenToolDefs]，不碰屏幕的工具组在 `phone/tools`。
 *
 * 三种同步各管一样：
 * - 屏幕锁 [lock]：屏幕动作、用户在后台屏幕上的手势、后台屏幕的建睡醒放互斥（[AgentDisplaySlot] 用同一把）。 wait 等着时用 [lockChanged].await
 *   让出它，用户的手势才插得进来。
 * - 闸门 [ControlGate]：暂停、接管时工具线程在它前面等。它用自己的锁，等着的时候不持屏幕锁，用户的手势照样能拿。
 * - 主线程投递：界面要看的状态（mutableStateOf：胶囊、边缘光、后台屏幕和暂停接管的状态）只在主线程上改， 工具线程经 [onMainAsync] 或 `main.post`
 *   投递过去。
 */
class PhoneTools
internal constructor(
    internal val context: Context,
    internal val settings: Settings,
    /** 用这份手机工具的对话在哪台主机上；随每次调用交给工具组。 */
    internal val backend: String,
    /** 要新建后台屏幕之前调用（工具线程上，持着本对象的屏幕锁）：全应用的后台屏幕有上限，满了由登记处先腾出一块。 */
    beforeCreate: (PhoneTools) -> Unit = {},
    /** 后台屏幕没了（在主线程上调用）：登记处据此丢掉没有屏、也没有对话在用的那些。 */
    onScreenGone: () -> Unit = {},
    /** 用这份手机工具的对话是否正在进行（后台任务在跑也算）：后台屏幕不休眠、不被腾掉。任何线程上都可能调用。 */
    isBusy: (PhoneTools) -> Boolean = { false },
    /** 后台屏幕有了、没了或换了应用（在主线程上调用）。 */
    private val onChanged: () -> Unit = {},
    /** 静态设备画像（恒定只读单行，供 `initialize` 拼进 `instructions`）。 */
    private val deviceProfile: () -> PhoneDeviceProfile? = {
        runCatching { PhoneDeviceProfile.read(context) }.getOrNull()
    },
    internal val shell: Shell = PrivilegedShell,
    internal val clock: () -> Long = System::currentTimeMillis,
    internal val sleep: (Long) -> Unit = DEFAULT_SLEEP,
    internal val main: MainThread = MainThread.android(),
    internal val observer: ScreenObserver = AndroidScreenObserver(context),
    internal val mainInput: DisplayInputInjector = PrivilegedDaemonClient.forContext(context),
    internal val privileged: PrivilegedRpc = mainInput as? PrivilegedRpc ?: NoopPrivilegedRpc,
    internal val hideOverlaysForCapture:
        (Int, () -> CaptureDisplayOutcome) -> CaptureDisplayOutcome =
        { displayId, block ->
            OverlayCaptureRegistry.withOverlaysHiddenForCapture(displayId, block)
        },
    createDisplay: () -> AgentDisplay = { defaultAgentDisplay(context) },
    audioProvider: () -> AudioFocusGuard = { AudioFocusGuard.of(context) },
    recordDelivery: RecordDelivery = RecordDelivery.Local,
    internal val slowAppMemory: SlowA11yAppMemory = SlowA11yAppMemory(),
) : PhoneSession {
    constructor(
        context: Context,
        settings: Settings,
        backend: String,
        beforeCreate: (PhoneTools) -> Unit = {},
        onScreenGone: () -> Unit = {},
        isBusy: (PhoneTools) -> Boolean = { false },
        onChanged: () -> Unit = {},
    ) : this(
        context = context,
        settings = settings,
        backend = backend,
        beforeCreate = beforeCreate,
        onScreenGone = onScreenGone,
        isBusy = isBusy,
        onChanged = onChanged,
        shell = PrivilegedShell,
    )

    /** 这个对话正在跑的无人值守后台运行（定时任务、通知触发），随 Conversation.unattended 一起挂上、摘掉。随每次调用交给工具组（[CallContext]）。 */
    @Volatile override var unattended: Unattended? = null

    /** 调完 `release_gui` 后回调（在主线程上调用），供外部桥接立即取消 30s 停留并刷新焦点岛状态。 */
    @Volatile internal var onGuiReleased: () -> Unit = {}

    /** 仅锁物理主屏的跨会话互斥闸门（不锁后台虚拟屏，严守 `PhoneTools.lock -> MainDisplayGate.lock` 锁序）。 */
    @Volatile internal var mainDisplayGate: MainDisplayGate? = null

    internal class Screen(val width: Int, val height: Int) {
        /** 仅给 `capture()` JPEG 压缩降采样使用；坐标契约已切为 U4 双坐标空间（`screen` 物理像素 / `normalized` 0..999）。 */
        val scale: Float = minOf(1f, MAX_EDGE / max(width, height).toFloat())

        val modelWidth: Int
            get() = (width * scale).roundToInt()

        val modelHeight: Int
            get() = (height * scale).roundToInt()
    }

    internal class Seen(
        val node: AccessibilityNodeInfo?,
        val centerX: Int,
        val centerY: Int,
        val label: String? = node?.let(::extractNodeLabel),
        val password: Boolean = node?.isPassword == true,
        /** 看到它时的样子，动手前用来核对还是不是它（见 [target]）。 */
        val identity: ControlIdentity? = null,
    ) {
        constructor(
            node: AccessibilityNodeInfo,
            bounds: Rect,
        ) : this(node, bounds.centerX(), bounds.centerY())
    }

    /** 按文字或 id 没找到控件：不算动作失败到底，把当前画面一并交回去，省得代理再看一次屏。 */
    internal class Missing(message: String) : Exception(message)

    /** 收到 MCP `notifications/cancelled` 或调用线程被中断时的受控中止异常。 */
    internal class RequestCancelledException(message: String) : RuntimeException(message)

    private data class RequestCancelKey(val scope: Any, val id: JsonElement)

    private class RequestCancelHandle(val thread: Thread, @Volatile var startReleaseSeq: Long) {
        val cancelled = AtomicBoolean(false)
        @Volatile var reason: String? = null
    }

    /**
     * 按编号操作用的控件列表：代理这条回复看到的那一份。 动作之后交回去的新列表，代理要到下一条回复才看得到，先放在 [latest]。同一条回复里一起发出的几个动作都照这一份编号，
     * 不然前一个动作改了界面、编号挪了位，后一个就点错（按 C 之后再点“1”，点到的是“2”）。
     */
    @Volatile private var seen: List<Seen> = emptyList()
    @Volatile internal var latest: List<Seen> = emptyList()
    @Volatile private var latestEpoch: Long = 0L
    @Volatile private var replyId: String? = null

    internal data class StickyVision(val displayId: Int, val packageName: String?)

    internal data class ImageBounds(
        val imgWidth: Int,
        val imgHeight: Int,
        val screenWidth: Int,
        val screenHeight: Int,
    )

    @Volatile internal var lastVisionGrid: ByteArray? = null
    @Volatile internal var lastImageBounds: ImageBounds? = null
    @Volatile internal var stickyVision: StickyVision? = null
    internal val lastVisionModeActive: Boolean
        get() = stickyVision != null

    /** 画布显式状态机：取代隐式布尔，确保虚拟屏断连后立刻进入毒化墓碑态、永不静默回落主屏。 */
    internal val canvasState = AtomicReference<CanvasState>(CanvasState.Unbound)
    private val displayGeneration = AtomicLong(0L)
    internal val observationEpoch = AtomicLong(0L)

    /** 上一次交回去的控件列表的原文，动手之后拿来比界面变没变。 */
    @Volatile internal var lastLines: List<String> = emptyList()

    /** 屏幕锁：屏幕动作、用户的手势、后台屏幕的建睡醒放互斥（见类的说明）。 */
    internal val lock = ReentrantLock()
    internal val lockChanged: Condition = lock.newCondition()

    /** 每次 `release_gui` 递增，防止被抢占释放的前序阻塞调用事后回写 `actingOnMain`/`stickyVision`。 */
    internal val releaseSeq = AtomicLong(0L)

    /** `release_gui` 等待拿取 [lock] 的有界上限；超时即转无锁抢占释放。单测可调小加速验证。 */
    internal var releaseLockWaitMs: Long = RELEASE_LOCK_WAIT_MS

    private val activeRequests = ConcurrentHashMap<RequestCancelKey, RequestCancelHandle>()
    private val currentRequestHandle = ThreadLocal<RequestCancelHandle?>()
    private val permDeniedOps = ConcurrentHashMap.newKeySet<String>()

    /** 单类特权 RPC 在本会话遇到 `ERR PERM` 后记录于此，后续同类调用直接回退原路径避免重复触发安全异常。 */
    internal fun isRpcPermDenied(op: String): Boolean = op in permDeniedOps

    internal fun markRpcPermDenied(op: String) {
        permDeniedOps.add(op)
    }

    internal fun expectedReleaseSeqForCurrentCall(): Long =
        currentRequestHandle.get()?.startReleaseSeq ?: releaseSeq.get()

    internal fun refreshCurrentStartReleaseSeq(): Long {
        val seq = releaseSeq.get()
        currentRequestHandle.get()?.startReleaseSeq = seq
        return seq
    }

    internal fun isPreemptedOrCancelled(
        expectedReleaseSeq: Long = expectedReleaseSeqForCurrentCall(),
    ): Boolean = isCurrentRequestCancelled() || releaseSeq.get() != expectedReleaseSeq

    internal fun isCurrentRequestCancelled(): Boolean =
        currentRequestHandle.get()?.cancelled?.get() == true || Thread.currentThread().isInterrupted

    internal fun checkNotCancelled() {
        val handle = currentRequestHandle.get()
        if (handle != null && handle.cancelled.get()) {
            throw RequestCancelledException(handle.reason ?: "请求已取消")
        }
        if (Thread.currentThread().isInterrupted) {
            throw RequestCancelledException(PhoneBridge.currentCancelReason() ?: "请求已中断")
        }
    }

    private fun cancelSettleDisplays(): Int {
        val curDisplay = display
        if (curDisplay >= 0) UiSettleTracker.cancel(curDisplay)
        // 仅当会话当前未处于独立后台虚拟屏时才取消主屏静默等待，避免跨会话打断其他会话的主屏静默期
        if (curDisplay != mainDisplay && canvasState.get() !is CanvasState.Background) {
            UiSettleTracker.cancel(mainDisplay)
        }
        return curDisplay
    }

    /** 响应 MCP `notifications/cancelled`（或外部超时取消）：按连接作用域无锁唤醒静默/条件等待并中断在途工作线程。 */
    override fun cancelRequest(
        requestId: JsonElement,
        reason: String?,
        cancelScope: Any,
    ): Boolean {
        val handle = activeRequests[RequestCancelKey(cancelScope, requestId)] ?: return false
        handle.reason = reason?.takeIf { it.isNotBlank() } ?: "请求已取消"
        handle.cancelled.set(true)
        cancelSettleDisplays()
        if (lock.tryLock()) {
            try {
                lockChanged.signalAll()
            } finally {
                lock.unlock()
            }
        }
        handle.thread.interrupt()
        return true
    }

    /** 暂停、接管的闸门。 */
    internal val gate = ControlGate()

    /** 这个对话的后台屏幕。 */
    internal val slot =
        AgentDisplaySlot(
            context,
            lock,
            gate,
            beforeCreate = { beforeCreate(this) },
            onScreenGone = onScreenGone,
            muteApps = ::muteTasksOn,
            busy = { isBusy(this) },
            onChanged = onChanged,
            onDisconnected = ::onDisplayDisconnected,
            main = main,
            clock = clock,
            sleep = sleep,
            createDisplay = createDisplay,
            audioProvider = audioProvider,
        )

    /** 主屏的编号。平时是 0；调试时可以经设置指到别的屏上，免得测试打扰正在用手机的人。 */
    internal val mainDisplay: Int
        get() = settings.phoneDisplay

    /** 这个对话的后台屏幕（界面用，只在主线程上改）。 */
    val agentDisplay: VirtualScreen?
        get() = slot.agentDisplay

    /** 后台屏幕在界面层是否仍存活（Compose 响应式读取，供 TurnAlerts 前台自动退避判断）。 */
    internal val agentDisplayAlive: Boolean
        get() = slot.displayOnUi?.alive == true

    /** 后台屏幕是否休眠（Compose 响应式状态，随 `sleep()`/`wake()` 实时更新）。 */
    val agentDisplayAsleep: Boolean
        get() = slot.agentDisplayAsleep

    /** 后台屏幕上最近打开的应用名（界面用）。 */
    override val agentDisplayApp: String?
        get() = slot.agentDisplayApp

    /** 工具线程看到的后台屏幕。 */
    internal val screenRef: AgentDisplay?
        get() = slot.current

    /** screen_record 的录屏，同一时间最多一段。 */
    internal val recorder = ScreenRecorder(context, recordDelivery, shell)

    /** 当前操作的是后台屏幕（含断连墓碑态，直到模型显式换屏，绝不静默回落主屏）。 */
    internal var onAgentDisplay: Boolean
        get() = canvasState.get().isBackground
        set(value) {
            if (value) {
                val live = screenRef?.takeIf { it.alive }
                if (live != null) {
                    val cur = canvasState.get()
                    if (cur !is CanvasState.Background || cur.displayId != live.displayId) {
                        transitionCanvas(
                            CanvasState.Background(live.displayId, nextDisplayGeneration()),
                            invalidateObservations = true,
                        )
                    }
                } else {
                    val cur = canvasState.get()
                    if (cur !is CanvasState.BackgroundDisconnected) {
                        markBackgroundDisconnected(DisconnectReason.RESTORED_LOST)
                    }
                }
            } else {
                transitionCanvas(CanvasState.Main(explicit = true), invalidateObservations = true)
            }
        }

    internal val display: Int
        get() =
            when (val state = canvasState.get()) {
                is CanvasState.Background ->
                    screenRef?.takeIf { it.alive && it.displayId == state.displayId }?.displayId
                        ?: Display.INVALID_DISPLAY
                is CanvasState.BackgroundDisconnected -> Display.INVALID_DISPLAY
                CanvasState.Unbound,
                is CanvasState.Main -> mainDisplay
            }

    internal fun nextDisplayGeneration(): Long = displayGeneration.incrementAndGet()

    /** 向主线程投递 `actingOnMain` 更新，并在入队前与主线程执行前双重校验 `releaseSeq` 与取消标志，防止过时调用覆写 `releaseGui`。 */
    internal fun postActingOnMain(
        onMain: Boolean,
        expectedReleaseSeq: Long = expectedReleaseSeqForCurrentCall(),
    ) {
        val cancelFlag = currentRequestHandle.get()?.cancelled
        if (releaseSeq.get() != expectedReleaseSeq || isCurrentRequestCancelled()) return
        main.post {
            if (releaseSeq.get() == expectedReleaseSeq && cancelFlag?.get() != true) {
                actingOnMain = onMain
            }
        }
    }

    internal fun transitionCanvas(
        next: CanvasState,
        invalidateObservations: Boolean,
        expectedReleaseSeq: Long = expectedReleaseSeqForCurrentCall(),
        force: Boolean = false,
    ) {
        if (!force && isPreemptedOrCancelled(expectedReleaseSeq)) return
        val prev = canvasState.getAndSet(next)
        if (invalidateObservations && prev != next) forget()
        if (force) return
        when (next) {
            is CanvasState.Background ->
                postActingOnMain(onMain = false, expectedReleaseSeq = expectedReleaseSeq)
            is CanvasState.Main ->
                if (next.explicit)
                    postActingOnMain(onMain = true, expectedReleaseSeq = expectedReleaseSeq)
            else -> Unit
        }
    }

    /** 将显式切主屏状态降回默认非显式主屏，避免未调 `release_gui` 结束的轮次永久劫持后续后台 `open_app`。 */
    internal fun clearExplicitMain() {
        while (true) {
            val cur = canvasState.get()
            if (cur != CanvasState.Main(explicit = true)) return
            if (canvasState.compareAndSet(cur, CanvasState.Main(explicit = false))) return
        }
    }

    internal fun markBackgroundDisconnected(
        reason: DisconnectReason,
        lostDisplayId: Int = Display.INVALID_DISPLAY,
    ) {
        val prev = canvasState.get()
        val id =
            if (lostDisplayId >= 0) lostDisplayId
            else
                when (prev) {
                    is CanvasState.Background -> prev.displayId
                    is CanvasState.BackgroundDisconnected -> prev.lostDisplayId
                    else -> Display.INVALID_DISPLAY
                }
        val gen =
            when (prev) {
                is CanvasState.Background -> prev.generation
                is CanvasState.BackgroundDisconnected -> prev.lostGeneration
                else -> displayGeneration.get()
            }
        canvasState.set(CanvasState.BackgroundDisconnected(id, gen, reason))
        forget()
        if (id >= 0) UiSettleTracker.cancel(id)
    }

    internal fun onDisplayDisconnected(screen: AgentDisplay, reason: DisconnectReason) {
        UiSettleTracker.cancel(screen.displayId)
        while (true) {
            val cur = canvasState.get()
            if (cur !is CanvasState.Background || cur.displayId != screen.displayId) return
            val poisoned = CanvasState.BackgroundDisconnected(cur.displayId, cur.generation, reason)
            if (canvasState.compareAndSet(cur, poisoned)) {
                forget()
                return
            }
        }
    }

    /** 当前屏幕是后台屏幕但它已经没了：返回结构化 `DISPLAY_UNAVAILABLE` 失败应答。 */
    internal fun lostAgentDisplayUnavailable(prefixNotes: List<String> = emptyList()): JsonObject? {
        val state = canvasState.get()
        return when (state) {
            is CanvasState.BackgroundDisconnected -> {
                val msg = (prefixNotes + CanvasRouter.disconnectedMessage()).joinToString("\n")
                CanvasRouter.displayUnavailableFailure(state.reason, state.lostDisplayId, msg)
            }
            is CanvasState.Background -> {
                val live = screenRef?.takeIf { it.alive && it.displayId == state.displayId }
                if (live != null) null
                else {
                    markBackgroundDisconnected(DisconnectReason.HELPER_EXITED, state.displayId)
                    val msg = (prefixNotes + CanvasRouter.disconnectedMessage()).joinToString("\n")
                    CanvasRouter.displayUnavailableFailure(
                        DisconnectReason.HELPER_EXITED,
                        state.displayId,
                        msg,
                    )
                }
            }
            CanvasState.Unbound,
            is CanvasState.Main -> null
        }
    }

    /** 当前屏幕是后台屏幕但它已经没了：返回给模型的说明。 */
    internal fun lostAgentDisplay(): String? =
        if (onAgentDisplay && screenRef?.alive != true) CanvasRouter.disconnectedMessage() else null

    /** 要操作当前屏幕之前：后台屏幕没了返回结构化 `DISPLAY_UNAVAILABLE`；在休眠就先唤醒（等到新画面出来）。 */
    internal fun readyFailure(): JsonObject? {
        lostAgentDisplayUnavailable()?.let {
            return it
        }
        val state = canvasState.get() as? CanvasState.Background ?: return null
        val screen =
            screenRef?.takeIf { it.alive && it.displayId == state.displayId }
                ?: return lostAgentDisplayUnavailable()
                    ?: CanvasRouter.displayUnavailableFailure(
                        DisconnectReason.HELPER_EXITED,
                        state.displayId,
                    )
        val problem = slot.wakeIfAsleep(screen, ::lostAgentDisplay)
        if (problem != null) {
            return lostAgentDisplayUnavailable() ?: toolFailure(problem)
        }
        return lostAgentDisplayUnavailable()
    }

    /** 钉住本次交互动作的目标画布句柄；若后台屏已失联直接抛出 [DisplayUnavailableException]，绝不回落主屏。 */
    internal fun pinTargetForAction(): PinnedTarget =
        when (val state = canvasState.get()) {
            is CanvasState.BackgroundDisconnected ->
                throw DisplayUnavailableException(
                    state.reason,
                    state.lostDisplayId,
                    CanvasRouter.disconnectedMessage(),
                )
            is CanvasState.Background -> {
                val screen =
                    screenRef?.takeIf { it.alive && it.displayId == state.displayId }
                        ?: run {
                            markBackgroundDisconnected(
                                DisconnectReason.HELPER_EXITED,
                                state.displayId,
                            )
                            throw DisplayUnavailableException(
                                DisconnectReason.HELPER_EXITED,
                                state.displayId,
                                CanvasRouter.disconnectedMessage(),
                            )
                        }
                PinnedTarget(
                    displayId = screen.displayId,
                    screen = screen,
                    generation = state.generation,
                    observationEpoch = observationEpoch.get(),
                )
            }
            CanvasState.Unbound,
            is CanvasState.Main ->
                PinnedTarget(
                    displayId = mainDisplay,
                    screen = null,
                    generation = 0L,
                    observationEpoch = observationEpoch.get(),
                )
        }

    /** 二次活体校验：在真正下发无障碍手势或 `input -d` 前复核目标画布仍存活且未切屏，消除 TOCTOU 回落窗口。 */
    internal fun ensureTargetAlive(target: PinnedTarget) {
        if (!target.isAgentDisplay) return
        val cur = canvasState.get()
        val sameLive =
            target.stillAlive() &&
                screenRef === target.screen &&
                cur is CanvasState.Background &&
                cur.displayId == target.displayId &&
                cur.generation == target.generation
        if (sameLive) return
        val reason =
            (cur as? CanvasState.BackgroundDisconnected)?.reason ?: DisconnectReason.HELPER_EXITED
        if (cur is CanvasState.Background) {
            markBackgroundDisconnected(reason, target.displayId)
        }
        throw DisplayUnavailableException(
            reason = reason,
            lostDisplayId = target.displayId,
            message = CanvasRouter.disconnectedMessage(),
        )
    }

    /** 下发任何手势/按键/输入命令前实时获取并复核目标 displayId；后台屏失联即抛 [DisplayUnavailableException]。 */
    internal fun requireLiveDisplayId(): Int {
        val target = pinTargetForAction()
        ensureTargetAlive(target)
        return target.displayId
    }

    /** 一次正在进行的手机工具调用，用人话说是在做什么（“点按「搜索」”）。[toolUseId] 对上聊天里正在跑的那一步时胶囊用它。 */
    data class CallInfo(val toolUseId: String?, val tool: String, val text: String)

    /**
     * 这一轮看过屏或动过手（screen、tap、open_app 这些，不含 shell、find_apps、release_gui）。控胶囊显示；`releaseGui()` 与
     * `resetOverlay()` 都会清零。
     */
    var engagedThisTurn by mutableStateOf(false)
        private set

    /** 这一轮是否曾使用过手机 GUI（供回合收尾结果卡与离线完成判定）；`releaseGui()` 保留，仅在 `resetOverlay()` 时清零。 */
    var usedPhoneInTurn by mutableStateOf(false)
        private set

    /** 最近一次看屏或动手的时间；几个对话都在用手机时，胶囊显示最近的那个。 */
    var engagedAt by mutableLongStateOf(0L)
        private set

    /** 这一轮最近一次手机操作是在主屏上（主屏操作期间抑制主屏悬浮胶囊）。 */
    var actingOnMain by mutableStateOf(false)
        internal set

    /** 最近一次手机工具调用（这一轮内）。 */
    var currentCall by mutableStateOf<CallInfo?>(null)
        private set

    /** 用户点了暂停：之后的手机工具调用先等着。 */
    val paused: Boolean
        get() = gate.paused

    /** 用户在胶囊的展开画面上接管了后台屏幕：代理的手机工具调用先等着，直到交还。 */
    val userControlling: Boolean
        get() = gate.userControlling

    private val touchFlow = MutableSharedFlow<TouchMark>(extraBufferCapacity = 16)

    /** 代理和用户的每次点按、长按、滑动，坐标按所在屏幕归一化。 */
    val touches: SharedFlow<TouchMark> = touchFlow

    /** 用户在后台屏幕上动过手：下一次看屏 / 动手时旧的控件编号作废，并告诉代理。 */
    internal val touchedByUser = AtomicBoolean(false)

    /** 正在处理的工具调用数（在闸门前等用户放行的也算）。 */
    private val callsInFlight = AtomicInteger(0)

    /** 有工具调用正在处理：这时结束本应用，这次调用会失败。任何线程上都可能读。 */
    val inCall: Boolean
        get() = callsInFlight.get() > 0

    /** 用户做了代理不知道的事（比如把应用移到了主屏），下一次看屏 / 动手时附在结果前面。 */
    internal val userNotes = ConcurrentLinkedQueue<String>()

    /** 在主线程上执行：已经在主线程就当场做，否则投递过去、不等它做完（和等结果的 core 的 onMain 不同）。 */
    private fun onMainAsync(block: () -> Unit) = main.runOrPost(block)

    /** 胶囊上的“暂停”：代理下一次手机操作起先等着。 */
    fun pauseByUser() = gate.set(pause = true, control = false)

    /** 胶囊上的接管：用户在展开画面上自己操作后台屏幕，代理的手机操作先等着。没有后台屏幕时不接管。 */
    fun takeOverByUser() {
        if (slot.displayOnUi == null) return
        gate.set(pause = false, control = true)
    }

    /** 继续 / 交还给代理。 */
    fun resumeByUser() = gate.set(pause = false, control = false)

    /** 停止这一轮（或别的原因 [reason]）：闸门前等着的调用作废，暂停和接管都解除。等着用户交还浏览器的调用也一并作废。 */
    override fun cancelWaiting() = cancelWaiting(STOPPED)

    /** 等着的调用不再等，交给模型的原因是 [reason]。 */
    fun cancelWaiting(reason: String) {
        clearStickyFastVision()
        clearExplicitMain()
        gate.set(pause = false, control = false, cancel = reason)
        com.dzshzx.zeta.phone.browser.AgentBrowser.cancelWaiting()
    }

    /** 用户在展开画面上点按（坐标按画面归一化），作用在后台屏幕上；没在接管就先接管。在主线程上调用。 */
    fun userTap(x: Float, y: Float, longPress: Boolean) {
        val screen = slot.displayOnUi ?: return
        if (!userControlling) takeOverByUser()
        val nx = x.coerceIn(0f, 1f)
        val ny = y.coerceIn(0f, 1f)
        touchFlow.tryEmit(
            TouchMark(onAgentDisplay = true, x = nx, y = ny, longPress = longPress, byUser = true),
        )
        touchedByUser.set(true)
        val px = (nx * (screen.width - 1)).roundToInt()
        val py = (ny * (screen.height - 1)).roundToInt()
        val duration = if (longPress) USER_LONG_PRESS_MS else USER_TAP_MS
        userGestures.execute {
            dispatchByUser(
                screen,
                Path().apply { moveTo(px.toFloat(), py.toFloat()) },
                duration,
                if (longPress) "input -d ${screen.displayId} swipe $px $py $px $py $duration"
                else "input -d ${screen.displayId} tap $px $py",
            ) {
                screen.injectTap(px, py, duration)
            }
        }
    }

    /** 用户在展开画面上滑动。在主线程上调用。 */
    fun userSwipe(startX: Float, startY: Float, endX: Float, endY: Float, durationMs: Int) {
        val screen = slot.displayOnUi ?: return
        if (!userControlling) takeOverByUser()
        val sx = startX.coerceIn(0f, 1f)
        val sy = startY.coerceIn(0f, 1f)
        val ex = endX.coerceIn(0f, 1f)
        val ey = endY.coerceIn(0f, 1f)
        touchFlow.tryEmit(
            TouchMark(
                onAgentDisplay = true,
                x = sx,
                y = sy,
                endX = ex,
                endY = ey,
                swipe = true,
                byUser = true,
            ),
        )
        touchedByUser.set(true)
        val x1 = (sx * (screen.width - 1)).roundToInt()
        val y1 = (sy * (screen.height - 1)).roundToInt()
        val x2 = (ex * (screen.width - 1)).roundToInt()
        val y2 = (ey * (screen.height - 1)).roundToInt()
        val duration = durationMs.coerceIn(100, 2000).toLong()
        userGestures.execute {
            dispatchByUser(
                screen,
                Path().apply {
                    moveTo(x1.toFloat(), y1.toFloat())
                    lineTo(x2.toFloat(), y2.toFloat())
                },
                duration,
                "input -d ${screen.displayId} swipe $x1 $y1 $x2 $y2 $duration",
            ) {
                screen.injectSwipe(x1, y1, x2, y2, duration)
            }
        }
    }

    /**
     * 用户的手势（[userGestures] 的线程上，按先后一个个做）：优先走常驻注入通道，仅 `UNAVAILABLE` 时回落无障碍与 `input`（遇 `UNCERTAIN`
     * 不重发防双点）。
     */
    private fun dispatchByUser(
        screen: AgentDisplay,
        path: Path,
        durationMs: Long,
        fallback: String,
        inject: () -> InjectOutcome,
    ) {
        lock.withLock {
            if (screenRef !== screen || !screen.alive) return
            if (screen.asleep.value && !screen.wake()) return
            when (inject()) {
                InjectOutcome.INJECTED,
                InjectOutcome.UNCERTAIN -> return
                InjectOutcome.UNAVAILABLE -> Unit
            }
            if (
                ZetaAccessibilityService.instance?.gesture(screen.displayId, path, durationMs) ==
                    true
            )
                return
            root(fallback)
        }
    }

    /** 胶囊上的“全屏”：把后台屏幕上的应用移到主屏。若用户正暂停或接管，作废闸门前挂起的调用以免撤掉胶囊后无处继续。 */
    fun handoffToMainByUser() {
        if (userControlling || paused) {
            cancelWaiting("用户已将后台屏幕上的应用移到主屏，操作先停下，请确认后再继续")
        }
        moveToMainByUser()
    }

    /** 一轮结束、进程结束或销毁：清掉这一轮的悬浮层状态，等着的调用作废。 */
    private fun resetOverlay() = onMainAsync {
        engagedThisTurn = false
        usedPhoneInTurn = false
        actingOnMain = false
        currentCall = null
        gate.set(pause = false, control = false, cancel = STOPPED)
    }

    /**
     * 主动释放手机 GUI 占用（`release_gui`）：不进 `ENGAGING`、不走 `act()`、不拿 `MainDisplayGate`。
     * 用户正接管后台屏（[ControlGate.userControlling]）时仅释放代理侧状态并保留后台屏；否则优先在 [releaseLockWaitMs] 内拿取 [lock]
     * 正常释放，超时则转无锁抢占释放（递增 [releaseSeq]、[observationEpoch] 与槽位释放纪元，不阻塞于 `VirtualScreen.commandLock`），
     * 保证外部客户端 `defer release_gui` 在 5s 内可靠收尾。
     */
    internal fun releaseGui(closeBackground: Boolean = false): JsonObject {
        checkNotCancelled()
        if (gate.userControlling) {
            advanceReleaseSeq(bumpObservationEpoch = false)
            clearExplicitMain()
            onMainAsync {
                engagedThisTurn = false
                actingOnMain = false
                currentCall = null
                onGuiReleased()
                onChanged()
            }
            return com.dzshzx.zeta.phone.tools.toolText(
                "用户正在接管后台屏幕，已释放代理侧状态并保留后台屏幕供用户继续操作。",
            )
        }
        val alreadyHeld = lock.isHeldByCurrentThread
        var targetDisplay = Display.INVALID_DISPLAY
        val acquiredLock =
            if (alreadyHeld) {
                false
            } else if (lock.tryLock()) {
                true
            } else {
                // 严守 #4 锁序：在等待获取 PhoneTools.lock 之前先取消 UiSettleTracker 等待，让在途 act() 立即唤醒
                targetDisplay = cancelSettleDisplays()
                try {
                    lock.tryLock(releaseLockWaitMs, TimeUnit.MILLISECONDS)
                } catch (e: InterruptedException) {
                    Thread.currentThread().interrupt()
                    throw RequestCancelledException(
                        currentRequestHandle.get()?.reason
                            ?: PhoneBridge.currentCancelReason()
                            ?: "请求已中断",
                    )
                }
            }
        val locked = alreadyHeld || acquiredLock
        val summary =
            try {
                if (gate.userControlling) {
                    advanceReleaseSeq(bumpObservationEpoch = false)
                    clearExplicitMain()
                    "用户正在接管后台屏幕，已释放代理侧状态并保留后台屏幕供用户继续操作。"
                } else {
                    advanceReleaseSeq(bumpObservationEpoch = !locked)
                    if (locked) {
                        val currentDisplay = display
                        if (currentDisplay >= 0 && currentDisplay != targetDisplay) {
                            UiSettleTracker.cancel(currentDisplay)
                        }
                    } else {
                        // 前序阻塞线程未能在时限内释放锁：推进槽位释放纪元，阻止并发 createDisplay() 注册孤儿后台屏
                        slot.markPreemptedRelease()
                    }
                    val action = if (locked) "已释放" else "已抢占释放"
                    val screen = screenRef?.takeIf { it.alive }
                    when {
                        screen == null -> {
                            clearExplicitMain()
                            "${action}屏幕控制并收起悬浮胶囊。"
                        }
                        closeBackground -> {
                            slot.release(DisconnectReason.USER_CLOSED)
                            transitionCanvas(
                                CanvasState.Main(explicit = false),
                                invalidateObservations = true,
                                force = true,
                            )
                            "${action}屏幕控制、关闭后台虚拟屏并归还音频焦点。"
                        }
                        locked -> {
                            screen.sleep()
                            clearExplicitMain()
                            "${action}屏幕控制，后台虚拟屏已休眠并归还音频焦点（应用保留，下次调用时可唤醒）。"
                        }
                        else -> {
                            val sleptNow = screen.sleepIfUncontendedOrAsync()
                            clearExplicitMain()
                            if (sleptNow) {
                                "${action}屏幕控制，后台虚拟屏已休眠并归还音频焦点（应用保留，下次调用时可唤醒）。"
                            } else {
                                "${action}屏幕控制，已安排后台虚拟屏异步休眠并归还音频焦点（应用保留，下次调用时可唤醒）。"
                            }
                        }
                    }
                }
            } finally {
                if (acquiredLock) lock.unlock()
            }
        onMainAsync {
            engagedThisTurn = false
            actingOnMain = false
            currentCall = null
            onGuiReleased()
            onChanged()
        }
        return com.dzshzx.zeta.phone.tools.toolText(summary)
    }

    /** 原子推进 `releaseSeq`（可选同时推进 `observationEpoch`）并清空 `stickyVision`，与观察结果写回在同一对象锁上串行。 */
    @Synchronized
    internal fun advanceReleaseSeq(bumpObservationEpoch: Boolean = false): Long {
        val next = releaseSeq.incrementAndGet()
        if (bumpObservationEpoch) observationEpoch.incrementAndGet()
        stickyVision = null
        return next
    }

    @Synchronized
    internal fun recordLastLines(
        lines: List<String>,
        epoch: Long,
        expectedReleaseSeq: Long = expectedReleaseSeqForCurrentCall(),
    ) {
        if (
            epoch != observationEpoch.get() ||
                releaseSeq.get() != expectedReleaseSeq ||
                isCurrentRequestCancelled()
        )
            return
        lastLines = lines
    }

    @Synchronized
    internal fun recordImageBounds(
        bounds: ImageBounds,
        epoch: Long,
        expectedReleaseSeq: Long = expectedReleaseSeqForCurrentCall(),
    ) {
        if (
            epoch != observationEpoch.get() ||
                releaseSeq.get() != expectedReleaseSeq ||
                isCurrentRequestCancelled()
        )
            return
        lastImageBounds = bounds
    }

    @Synchronized
    internal fun recordFastVisionObservation(
        grid: ByteArray?,
        bounds: ImageBounds,
        sticky: StickyVision,
        epoch: Long,
        expectedReleaseSeq: Long = expectedReleaseSeqForCurrentCall(),
    ) {
        if (
            epoch != observationEpoch.get() ||
                releaseSeq.get() != expectedReleaseSeq ||
                isCurrentRequestCancelled()
        )
            return
        if (grid != null) lastVisionGrid = grid
        lastImageBounds = bounds
        stickyVision = sticky
    }

    /** 滚后复用的最新无障碍窗口根节点（单次消费，并在 `act()` 的 `finally` 中兜底清空）。 */
    @Volatile internal var pendingScrollRoots: Pair<Int, List<AccessibilityNodeInfo>>? = null

    private val clipboardPrewarmed = AtomicBoolean(false)

    /** 在首次需要非 ASCII 剪贴板粘贴输入时异步预热 `uid=2000` 伴生守护，避免纯读屏/点按任务提前拉起伴生进程。 */
    internal fun prewarmClipboardForNonAsciiInput() {
        if (clipboardPrewarmed.compareAndSet(false, true)) {
            (privileged as? PrivilegedDaemonClient)?.prewarmClipboardAsync()
        }
    }

    /** 这次调用看屏或动手了（工具线程上）。 */
    internal fun engage() {
        val now = clock()
        main.post {
            engagedThisTurn = true
            usedPhoneInTurn = true
            engagedAt = now
        }
    }

    /** 代理开始了一条新回复（消息 id 变了）：上一批工具结果它已经看到了，仅在观察世代未失效时切入新控件列表。 */
    @Synchronized
    override fun onReply(messageId: String) {
        if (messageId == replyId) return
        replyId = messageId
        seen = if (latestEpoch == observationEpoch.get()) latest else emptyList()
    }

    /** 仅当观察世代未过期时写入 [latest]，避免断连/切屏并发回写的过期控件列表污染下一条回复。 */
    @Synchronized
    internal fun recordLatestObservation(found: List<Seen>, epoch: Long): Boolean {
        if (epoch != observationEpoch.get()) return false
        latest = found
        latestEpoch = epoch
        return true
    }

    /** 切入纯视觉模式时作废旧树编号，保留 [lastVisionGrid] 与 [lastImageBounds] 以维持画面无变化检测和坐标映射。 */
    @Synchronized
    internal fun invalidateTreeObservations() {
        observationEpoch.incrementAndGet()
        seen = emptyList()
        latest = emptyList()
        lastLines = emptyList()
    }

    @Synchronized
    internal fun forget() {
        observationEpoch.incrementAndGet()
        seen = emptyList()
        latest = emptyList()
        lastLines = emptyList()
        lastVisionGrid = null
        lastImageBounds = null
        clearStickyFastVision()
    }

    /** 将 [space] 下的坐标 `(x, y)` 安全换算为物理屏幕像素，拦截未截过图或超出当前截图尺寸的 `image_px` 越界点。 */
    internal fun resolvePoint(
        x: Int,
        y: Int,
        space: CoordinateSpace,
        screen: Screen,
    ): Checked<Pair<Int, Int>> {
        space.validatePoint(x, y)?.let {
            return Checked.bad(it)
        }
        return when (space) {
            CoordinateSpace.IMAGE_PX -> {
                val bounds =
                    lastImageBounds?.takeIf {
                        it.screenWidth == screen.width && it.screenHeight == screen.height
                    }
                        ?: return Checked.bad(
                            "尚未在当前屏幕方向截过图，使用 image_px 坐标前请先调用 screen(observe_mode=\"fast_vision\")，或改用 node/match/id 或 coordinate_space=\"normalized\"",
                        )
                val imgW = bounds.imgWidth
                val imgH = bounds.imgHeight
                if (x >= imgW || y >= imgH) {
                    return Checked.bad(
                        "image_px 坐标 ($x,$y) 超出当前截图尺寸 ${imgW}×${imgH}（允许 0..${imgW - 1} × 0..${imgH - 1}），请勿混用物理分辨率或错误缩放尺寸",
                    )
                }
                Checked.ok(
                    space.toPhysical(x, screen.width, imgW) to
                        space.toPhysical(y, screen.height, imgH),
                )
            }
            CoordinateSpace.NORMALIZED,
            CoordinateSpace.SCREEN ->
                Checked.ok(space.toPhysical(x, screen.width) to space.toPhysical(y, screen.height))
        }
    }

    /** 编号对应的控件。没收到过回复的通知（比如子代理里的调用）就退回最新的一份。 */
    internal fun listed(index: Int): Seen? = seen.ifEmpty { latest }.getOrNull(index)

    /** 胶囊上的一句，给还没轮到执行的调用（几个一起发出、排着队的时候）。 */
    fun describeCall(tool: String, input: JsonObject?): String =
        callText(tool, input ?: JsonObject(emptyMap()))

    /** 胶囊才知道的现场：控件编号按这次调用要用的那批对上控件，说得出点的是哪个。 */
    private fun scene() =
        CallScene(onAgentDisplay, agentDisplayApp) { index ->
            listed(index)?.let { SceneControl(it.label, it.password) }
        }

    /** 调用开始（工具线程上，持着 [lock]，控件编号还是这次调用要用的那批）：告诉胶囊在做什么、在哪块屏上。 */
    internal fun reportCall(toolUseId: String?, name: String, a: JsonObject) {
        val call = CallInfo(toolUseId, name, callText(name, a))
        val onMainScreen =
            when (name) {
                "tap",
                "long_press",
                "swipe",
                "scroll",
                "type_text" -> !onAgentDisplay
                "press_key" -> !onAgentDisplay || a.str("key")?.lowercase() in GLOBAL_KEYS
                "open_app",
                "screen",
                "show_to_user" -> targetsMainDisplay(canvasState.get(), name, a)
                "run_steps" -> {
                    val steps = a["steps"] as? JsonArray
                    val onlyRelease =
                        steps != null &&
                            steps.size == 1 &&
                            (steps.firstOrNull() as? JsonObject)?.let(::resolveStepOp) ==
                                "release_gui"
                    if (onlyRelease) null else targetsMainDisplay(canvasState.get(), name, a)
                }
                else -> null
            }
        val expectedSeq = expectedReleaseSeqForCurrentCall()
        val cancelFlag = currentRequestHandle.get()?.cancelled
        if (isPreemptedOrCancelled(expectedSeq)) return
        main.post {
            if (releaseSeq.get() == expectedSeq && cancelFlag?.get() != true) {
                currentCall = call
                if (onMainScreen != null) actingOnMain = onMainScreen
            }
        }
    }

    /** 胶囊上的一句：“点按「搜索」”“在后台操作计算器”“看屏幕”。 */
    private fun callText(name: String, a: JsonObject): String =
        PhoneToolCatalog.title(name, a, scene()) ?: name

    internal fun nodeLabel(node: AccessibilityNodeInfo): String? = extractNodeLabel(node)

    /** 代理的一次触摸（[Screen] 的像素），归一化后交给悬浮层画光效。 */
    internal fun mark(
        screen: Screen,
        x: Int,
        y: Int,
        endX: Int = x,
        endY: Int = y,
        swipe: Boolean = false,
        longPress: Boolean = false,
        durationMs: Long = 0L,
        isScrollAction: Boolean = false,
    ) {
        val w = screen.width.toFloat().coerceAtLeast(1f)
        val h = screen.height.toFloat().coerceAtLeast(1f)
        touchFlow.tryEmit(
            TouchMark(
                onAgentDisplay = onAgentDisplay,
                x = (x / w).coerceIn(0f, 1f),
                y = (y / h).coerceIn(0f, 1f),
                endX = (endX / w).coerceIn(0f, 1f),
                endY = (endY / h).coerceIn(0f, 1f),
                swipe = swipe,
                longPress = longPress,
                durationMs = durationMs,
                isScrollAction = isScrollAction,
            ),
        )
    }

    /** 把用户留下的说明放在结果最前面。 */
    internal fun withNotes(result: JsonObject, notes: List<String>): JsonObject {
        if (notes.isEmpty()) return result
        val content = result["content"] as? JsonArray ?: return result
        val head = notes.joinToString("\n")
        val first = content.firstOrNull() as? JsonObject
        val merged =
            if (first?.str("type") == "text") {
                listOf(
                    JsonObject(
                        first +
                            ("text" to JsonPrimitive(head + "\n" + first.str("text").orEmpty())),
                    ),
                ) + content.drop(1)
            } else {
                listOf(
                    buildJsonObject {
                        put("type", "text")
                        put("text", head)
                    },
                ) + content
            }
        return JsonObject(result + ("content" to JsonArray(merged)))
    }

    /** 是否已在首次 tools/call 触发过无障碍守卫检查（initialize 改由主机本地缓存应答后需在此补检）。 */
    @Volatile private var accessibilityChecked = false

    /** 处理一条 MCP 消息，返回要送回去的应答（通知类消息没有应答，返回空对象）。 */
    override fun handle(message: JsonObject, harness: String): JsonObject =
        handleScoped(message, PhoneSession.DEFAULT_CANCEL_SCOPE, harness)

    override fun handleScoped(
        message: JsonObject,
        cancelScope: Any,
        harness: String,
    ): JsonObject {
        val id = message["id"] ?: return JsonObject(emptyMap())
        slot.lastUse = clock()
        val result: JsonObject? =
            when (message.str("method")) {
                "initialize" ->
                    buildJsonObject {
                        accessibilityChecked = true
                        AccessibilityGuard.checkSoon("对话开始用手机工具")
                        put(
                            "protocolVersion",
                            message.obj("params")?.str("protocolVersion") ?: "2025-06-18",
                        )
                        putJsonObject("capabilities") { putJsonObject("tools") {} }
                        putJsonObject("serverInfo") {
                            put("name", SERVER)
                            put("version", "1")
                        }
                        put("instructions", PhoneToolCatalog.instructionsFor(deviceProfile()))
                    }
                "tools/list" ->
                    buildJsonObject { put("tools", JsonArray(PhoneToolCatalog.definitions)) }
                "tools/call" -> {
                    val params = message.obj("params")
                    val name = params?.str("name").orEmpty()
                    val arguments = params?.obj("arguments") ?: JsonObject(emptyMap())
                    if (!accessibilityChecked && name in ENGAGING) {
                        accessibilityChecked = true
                        AccessibilityGuard.checkSoon("对话调用手机工具")
                    }
                    // 从 _meta 或参数里取调用标识与可选轮次标识（兼容 agy/通用 MCP），胶囊对步骤且同轮多调用冻结 seen 快照
                    val toolUseId = extractToolUseId(params)
                    extractReplyId(params)?.let(::onReply)
                    val cancelKey = RequestCancelKey(cancelScope, id)
                    val cancelHandle = RequestCancelHandle(Thread.currentThread(), releaseSeq.get())
                    activeRequests[cancelKey] = cancelHandle
                    currentRequestHandle.set(cancelHandle)
                    if (name in ENGAGING && !isCurrentRequestCancelled()) engage()
                    if (callsInFlight.incrementAndGet() == 1) main.post { onChanged() }
                    try {
                        runCatching {
                            checkNotCancelled()
                            (if (name == "release_gui") null else gate.await())?.let {
                                toolFailure(it)
                            } ?: call(name, arguments, toolUseId, harness)
                        }
                            .getOrElse { err ->
                                when (err) {
                                    is DisplayUnavailableException ->
                                        CanvasRouter.displayUnavailableFailure(
                                            err.reason,
                                            err.lostDisplayId,
                                            err.message,
                                        )
                                    is RequestCancelledException,
                                    is InterruptedException -> {
                                        val why =
                                            cancelHandle.reason
                                                ?: PhoneBridge.currentCancelReason()
                                                ?: err.message
                                                ?: "客户端取消"
                                        toolFailure("手机工具调用已取消：$why")
                                    }
                                    else -> toolFailure(err.message ?: err.javaClass.simpleName)
                                }
                            }
                            .also { DiagEvents.phoneTool(name, it) }
                    } finally {
                        currentRequestHandle.remove()
                        activeRequests.remove(cancelKey, cancelHandle)
                        Thread.interrupted()
                        slot.lastUse = clock()
                        if (callsInFlight.decrementAndGet() == 0) main.post { onChanged() }
                    }
                }
                "ping" -> JsonObject(emptyMap())
                else -> null
            }
        return buildJsonObject {
            put("jsonrpc", "2.0")
            put("id", id)
            if (result != null) put("result", result)
            else
                putJsonObject("error") {
                    put("code", -32601)
                    put("message", "Method not found")
                }
        }
    }

    /** 界面上的“移到主屏”（聊天页的按钮、胶囊上的“全屏”）。代理下次看屏或动手时告诉它。 */
    fun moveToMainByUser() {
        thread(name = "zeta-phone-ui", isDaemon = true) {
            lock.withLock {
                val startSeq = releaseSeq.get()
                val screen = screenRef?.takeIf { it.alive } ?: return@thread
                val label = agentDisplayApp
                if (moveTopToMain(screen) == null && releaseSeq.get() == startSeq) {
                    transitionCanvas(
                        CanvasState.Main(explicit = true),
                        invalidateObservations = true,
                        expectedReleaseSeq = startSeq,
                    )
                    userNotes.add("用户把后台屏幕上的" + (label ?: "应用") + "移到了主屏，之后的操作在主屏上")
                }
            }
        }
    }

    /** 界面上的“关闭”。 */
    fun closeAgentDisplayByUser() = slot.releaseAsync()

    internal fun clearStickyFastVision() {
        stickyVision = null
    }

    /** 一轮结束：清掉这一轮的悬浮层状态与显式切主屏标记；过一阵还没再用就让后台屏幕休眠。 */
    override fun onTurnEnded() {
        clearStickyFastVision()
        clearExplicitMain()
        resetOverlay()
        slot.onTurnEnded()
    }

    /** 对话的进程结束了：后台屏幕和上面的应用留着，只让它睡下，用 --resume 接着的会话还在原来那块屏上；一直没人接着，由登记处到点收掉。 控件编号跟着上一个进程作废。 */
    override fun detach() {
        clearExplicitMain()
        slot.detach { forget() }
        resetOverlay()
    }

    /** 彻底释放（会话删了、换了环境、或已经没人用）：静默停下录屏并清理暂存文件，收掉后台屏幕，之后也不再建。 */
    fun destroy() {
        recorder.stopQuietly()
        slot.destroy {
            transitionCanvas(CanvasState.Unbound, invalidateObservations = true)
            forget()
        }
        resetOverlay()
    }

    /** 在 Android 侧（全局挂载命名空间）以 root 执行。 */
    internal fun root(command: String, timeoutMs: Long = 15_000) = shell.run(command, timeoutMs)

    internal fun rootError(command: String): String? {
        val result = root(command)
        return if (result.exitCode == 0) null
        else
            "执行失败：" +
                result.stderr
                    .ifBlank { result.stdout }
                    .trim()
                    .take(300)
                    .ifBlank { "退出码 ${result.exitCode}" }
    }

    companion object {
        const val SERVER = "zeta-phone-use"

        internal val DEFAULT_SLEEP: (Long) -> Unit = { Thread.sleep(it) }

        internal fun clip(value: String): String = value.replace('\n', ' ').clipChars(80, "…")

        private const val MAX_EDGE = 1568
        private const val STOPPED = "用户停止了这一轮，这次手机操作没有执行"

        /** 暂停、接管时用户补充了一句：等着的调用作废，CLI 才会在这个间隙把那句话交给代理。 */
        const val SUPPLEMENTED = "用户暂停时补充了新的要求，这次手机操作没有执行：先看用户的补充，再看清屏幕继续"

        /** 无障碍浮层断开，暂停/接管已失去交互入口：作废挂起调用，避免卡死或无人看管误放行。 */
        const val OVERLAY_DETACHED = "无障碍悬浮控制已断开，暂停或接管中的手机操作已取消且未执行。请先告知用户当前进度，不要自动重试危险操作"
        private const val USER_TAP_MS = 55L
        private const val USER_LONG_PRESS_MS = 650L
        private const val RELEASE_LOCK_WAIT_MS = 1_500L

        /** 看屏、动手的工具：用过就算这一轮在用手机（胶囊据此显示）。 */
        internal val ENGAGING =
            setOf(
                "screen",
                "tap",
                "long_press",
                "swipe",
                "scroll",
                "type_text",
                "press_key",
                "wait",
                "open_app",
                "show_to_user",
                "run_steps",
            )

        /** 判定工具名是否属于交互式 GUI 工具（用于防止纯文本/数据查询工具抢占或覆写 GUI 浮窗控制权）。 */
        internal fun isGuiEngagingTool(name: String?): Boolean = name != null && name in ENGAGING

        /** 总是作用在主屏上的按键。 */
        internal val GLOBAL_KEYS = setOf("wake", "notifications", "quick_settings")

        /** 可按单会话独立降级的特权 RPC 操作名（与 [PrivilegedDaemon] 协议保持一致）。 */
        internal const val OP_START_ACTIVITY = "start_activity"
        internal const val OP_LIST_TASKS = "list_tasks"
        internal const val OP_MOVE_TASK = "move_task"
        internal const val OP_RESOLVE_ACTIVITY = "resolve_activity"
        internal const val OP_STATUSBAR = "statusbar"
        internal const val OP_DISPLAY_SIZE = "display_size"
        internal const val OP_CAPTURE_DISPLAY = "capture_display"
        internal const val OP_TEXT_ASCII = "text_ascii"
        internal const val OP_MULTI_TAP = "multi_tap"

        /** 用户在展开画面上的手势按先后一个个做（全应用同一时间只有一个胶囊）。 */
        private val userGestures by lazy {
            Executors.newSingleThreadExecutor { runnable ->
                Thread(runnable, "zeta-phone-user").apply { isDaemon = true }
            }
        }
    }
}

/** 从无障碍节点提取简短标签（密码框返回 null）。 */
internal fun extractNodeLabel(node: AccessibilityNodeInfo): String? {
    if (node.isPassword) return null
    val raw =
        node.text?.toString()?.takeIf { it.isNotBlank() }
            ?: node.contentDescription?.toString()?.takeIf { it.isNotBlank() }
            ?: return null
    return raw.clipLine(12)
}

/** 从 MCP `tools/call` 参数中提取工具调用标识（兼容 agy/通用 MCP 字段）；缺失时返回 null，由胶囊按工具名兜底匹配。 */
internal fun extractToolUseId(params: JsonObject?): String? {
    val meta = params?.obj("_meta")
    val candidates =
        listOf(
            meta?.str("antigravity/toolCallId"),
            meta?.str("antigravity/toolUseId"),
            meta?.str("agy/toolCallId"),
            meta?.str("agy/toolUseId"),
            meta?.str("toolCallId"),
            meta?.str("toolUseId"),
            params?.str("toolCallId"),
            params?.str("toolUseId"),
        )
    return candidates.firstOrNull { !it.isNullOrBlank() }
}

/** 从 MCP `tools/call` 参数中提取可选轮次/消息标识，供外部桥接冻结同轮 `seen` 控件快照。 */
internal fun extractReplyId(params: JsonObject?): String? {
    val meta = params?.obj("_meta")
    val candidates =
        listOf(
            meta?.str("antigravity/replyId"),
            meta?.str("agy/replyId"),
            meta?.str("replyId"),
            meta?.str("messageId"),
            params?.str("replyId"),
        )
    return candidates.firstOrNull { !it.isNullOrBlank() }
}
