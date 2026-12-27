package com.dzshzx.zeta.ui.overlay

import android.accessibilityservice.AccessibilityService
import android.graphics.Point
import android.graphics.Rect
import android.hardware.display.DisplayManager
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.view.Choreographer
import android.view.Gravity
import android.view.HapticFeedbackConstants
import android.view.MotionEvent
import android.view.View
import android.view.WindowInsets
import android.view.WindowManager
import android.view.WindowMetrics
import androidx.compose.animation.core.FloatSpringSpec
import androidx.compose.foundation.layout.Box as LayoutBox
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.BiasAlignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Rect as ComposeRect
import androidx.compose.ui.unit.dp
import androidx.compose.ui.util.lerp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationFocus
import com.dzshzx.zeta.core.PlatformCoordinator
import com.dzshzx.zeta.core.ScreenLock
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.phone.Box
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.platformMotionScale
import com.dzshzx.zeta.ui.components.scaledPlatformDelayMs
import com.dzshzx.zeta.ui.components.scaledPlatformSafetyTimeoutMs
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch

@Stable
internal class CapsuleState {
    var focus by mutableStateOf<OverlayFocus?>(null)

    /** 要不要显示（焦点没了时为 false，放退场动画）。 */
    var shown by mutableStateOf(false)
    var expanded by mutableStateOf(false)

    /** 窗口当前是否维持在展开尺寸（收起动画尚未落定前保持 true，防止提前裁切展开面板）。 */
    var windowExpanded by mutableStateOf(false)

    var inputMode by mutableStateOf(false)

    var yielded by mutableStateOf(false)

    /** 放在哪，见 [CapsuleSpot]。胶囊在窗口里的对齐和它一致，窗口变大变小时胶囊不跳。 */
    var spot by mutableStateOf(CapsuleSpot.Home)

    /** 正在拖动折叠态胶囊。 */
    val dragging: Boolean
        get() = dragMorph != null

    /** 拖动中实时 Smoothstep 流变进度（0 顶中胶囊 ↔ 1 侧边挂件），非拖动时为 null。 */
    var dragMorph by mutableStateOf<Float?>(null)

    /** 拖动中已越过贴边光刃耳标阈值，用于视觉预览反馈。 */
    var dragPeek by mutableStateOf(false)

    /** 拖动靠近的物理侧边（0 左 / 1 右）。 */
    var dragEdgeSide by mutableStateOf(1f)

    /** 顶中胶囊真实测量的宽/高（dp，不含外留白），供流变与松手居中落点使用。 */
    var homePillWidthDp by mutableStateOf(0f)
    var homePillHeightDp by mutableStateOf(0f)

    /** 用户本次已手动拖动或移动过胶囊时，不再触发 1.6s 自动归边。 */
    var autoDockBlocked by mutableStateOf(false)

    /** 侧边磁吸挂件（SideMini），未展开。 */
    val isSideMini: Boolean
        get() = spot.isSideMini && !expanded

    /** 贴物理屏边半隐光刃耳标（EdgePeek），未展开。 */
    val isEdgePeek: Boolean
        get() = spot.isEdgePeek && !expanded

    /** 停靠或贴边收起、没展开：超级岛与完成通知照常放行。 */
    val compact: Boolean
        get() = spot.docked && !expanded

    /** “全屏”放大动画进行中：胶囊先退场，画面由全屏窗口接着画。 */
    var materializing by mutableStateOf(false)

    /** 展开画面里画布的尺寸：按屏幕剩下的高度和后台屏幕的比例算（横屏时收小），见 [CapsuleLayout]。 */
    var stageCanvas by
        mutableStateOf(CapsuleLayout.stageCanvas(CapsuleLayout.DEFAULT_RATIO, Float.MAX_VALUE, 0f))

    /** 稳态侧边磁吸挂件（SideMini）向物理屏边延伸的透明手势排除边距（dp），视觉卡片位置不变。 */
    var sideMiniBleedLeftDp by mutableStateOf(0f)
    var sideMiniBleedRightDp by mutableStateOf(0f)
}

/** 胶囊界面调回窗口这边的动作。 */
internal interface CapsuleControls {
    fun toggle()

    fun collapse()

    /** 收起动画放完：这时才把窗口缩回去。 */
    fun onCollapsedSettled()

    /** 流变动画放完：停靠态立即收紧窗口，消除透明死区。 */
    fun onMorphSettled()

    /** 退场动画放完：焦点没了就移除窗口。 */
    fun onExitSettled()

    fun setInputMode(enabled: Boolean)

    /** 内容的实际大小（像素，含四周留的空）：高度在窗口按档位放不下时兜底撑大，宽度拖动时用。 */
    fun reportContentSize(width: Int, height: Int)

    /** 顶中胶囊标称宽高（dp，不含外留白）：拖动落点与流变按真实尺寸计算。 */
    fun reportHomePillSize(widthDp: Float, heightDp: Float)

    /** 贴边光刃耳标在窗口视图内的精确矩形（像素），用于系统手势排除热区。 */
    fun reportEdgePeekRect(left: Int, top: Int, right: Int, bottom: Int)

    /** 侧边磁吸挂件在窗口视图内的精确矩形（像素），用于结合外侧透明延伸生成完整贴边手势排除热区。 */
    fun reportSideMiniRect(left: Int, top: Int, right: Int, bottom: Int) = Unit

    /** 按住标题拖动：[dx]、[dy] 是从按下算起在屏幕上走了多少像素。 */
    fun onDragStart()

    fun onDrag(dx: Float, dy: Float)

    /** 松手，[velocityX]/[velocityY] 是这时屏幕像素每秒的速度。 */
    fun onDragEnd(velocityX: Float, velocityY: Float = 0f)

    /** 拖曳被中断（转屏、手势重置等）：放弃本次拖曳并恢复紧凑态，不持久化位置。 */
    fun onDragCancel() = Unit

    /** 外部重置拖曳时递增，促使 [rememberCapsuleDrag] 立即复位本地手势态。 */
    val dragResetGeneration: Int
        get() = 0

    /** 直接放到 [spot]（读屏的动作用）。 */
    fun moveTo(spot: CapsuleSpot)

    /** 展开控制面板内「贴边收起」：收起为贴物理屏边的半隐光刃耳标。 */
    fun edgePeek()

    /** 侧边展开控制面板内「恢复顶部胶囊」：收起并滑回屏幕顶部正中。 */
    fun restoreHome() = moveTo(CapsuleSpot.Home)

    /** 窗口的配置变了（转屏、屏幕尺寸变了）：重新量状态栏下沿和屏幕高。 */
    fun onScreenChanged()

    fun takeOver()

    /** “全屏”：[stage] 是画面此刻在屏幕上的位置（像素），[frame] 是此刻的那一帧。 */
    fun fullscreen(stage: ComposeRect, frame: VirtualScreen.Frame?)

    /** 展开面板快捷动作一键交回主屏：先收起大面板再把后台屏应用移回主屏。 */
    fun handoffToMain() = Unit

    fun openInZeta()
}

/**
 * 顶部状态胶囊的窗口：挂在 Zeta 的无障碍服务上（TYPE_ACCESSIBILITY_OVERLAY），不用另要悬浮窗权限。
 * 稳态始终保持紧凑窗口尺寸（绝不常驻全屏透明窗，避免触发系统遮挡保护）； 拖动期间在紧凑拖动窗内实时做 Smoothstep 流变，松手落位后立即收敛窗口尺寸消除触摸死区。
 */
object OverlayHost {
    private val main = Handler(Looper.getMainLooper())
    private val state = CapsuleState()
    private var service: AccessibilityService? = null
    private var scope: CoroutineScope? = null

    private var capsule: OverlayWindow? = null
    private var contentHeightPx = 0
    private var contentWidthPx = 0
    private var screenWidthPx = 0
    private var screenHeightPx = 0
    private var cornerRadiusPx = 0
    private var safe = Edges()
    private var cutout = Edges()
    private var gestures = Edges()
    private var edgePeekExclusion: Rect? = null
    private var sideMiniExclusion: Rect? = null
    private var dragResetGeneration by mutableIntStateOf(0)
    private var zetaForeground = false
    private var foregroundRetreatedFromHome = false
    private var restoreSpotOnRetire: CapsuleSpot? = null
    private val dismissTargets = DismissTargetOverlay()
    private var dragTargetGeometry: DragTargetGeometry? = null
    private var activeDragTargetZone = DragTargetZone.NONE

    /** 拖动开始时的胶囊中心、原始形态及单次拖动期恒定缓存，减少 onDrag 热路径重算与分配。 */
    private class Drag(
        val startCenterX: Int,
        val startCenterY: Int,
        val startSpot: CapsuleSpot,
        val pillWidthPx: Int,
        val pillHeightPx: Int,
        val startWidthPx: Int,
        val startHeightPx: Int,
        val expanded: Boolean,
        val density: Float,
        val homeCenterX: Float,
        val homeCenterY: Float,
        val topOffsetPx: Int,
        val morphStartPx: Float,
        val morphEndPx: Float,
        val peekThresholdPx: Int,
        val dockedPeekThresholdPx: Int,
        val peekElasticPx: Int,
    ) {
        var centerX = startCenterX
        var centerY = startCenterY
        var peekSide: Float? = null
        var targetPullX = 0
        var targetPullY = 0
        var curWidthPx = startWidthPx
        var curHeightPx = startHeightPx
        val clampedCenter = Point()
        val windowPos = Point()
    }

    private class DragAnchor(
        val centerX: Int,
        val centerY: Int,
        val widthPx: Int,
        val heightPx: Int,
        val expanded: Boolean,
    )

    /** 基于 [FloatSpringSpec] + [Choreographer] 的纯 `lp.x/y` 物理弹簧，按系统 `MotionDurationScale` 缩放时长。 */
    private class WindowSpring(
        private val window: OverlayWindow,
        private val fromX: Int,
        private val fromY: Int,
        private val toX: Int,
        private val toY: Int,
        private val vx: Float,
        private val vy: Float,
        private val spec: FloatSpringSpec,
        private val maxDurationMs: Long,
        private val durationScale: Float = platformMotionScale(),
        private val onUpdate: () -> Unit,
        private val onEnd: () -> Unit,
    ) {
        private val choreographer = Choreographer.getInstance()
        private val startMs = SystemClock.uptimeMillis()
        private val durationNanos =
            maxOf(
                    spec.getDurationNanos(fromX.toFloat(), toX.toFloat(), vx),
                    spec.getDurationNanos(fromY.toFloat(), toY.toFloat(), vy),
                )
                .coerceAtMost(maxDurationMs * 1_000_000L)
        private var cancelled = false
        private var finished = false

        private val snapRunnable = Runnable {
            if (cancelled || finished) return@Runnable
            val lp = window.params
            if (lp.x != toX || lp.y != toY) {
                lp.x = toX
                lp.y = toY
                window.update()
                onUpdate()
            }
            finished = true
            onEnd()
        }

        private val frameCallback =
            object : Choreographer.FrameCallback {
                override fun doFrame(frameTimeNanos: Long) {
                    if (cancelled || finished) return
                    val wallElapsedMs = (SystemClock.uptimeMillis() - startMs).coerceAtLeast(0L)
                    val elapsedNanos = windowSpringElapsedNanos(wallElapsedMs, durationScale)
                    val done = elapsedNanos >= durationNanos
                    val nextX =
                        if (done) toX
                        else
                            spec
                                .getValueFromNanos(elapsedNanos, fromX.toFloat(), toX.toFloat(), vx)
                                .roundToInt()
                    val nextY =
                        if (done) toY
                        else
                            spec
                                .getValueFromNanos(elapsedNanos, fromY.toFloat(), toY.toFloat(), vy)
                                .roundToInt()
                    val lp = window.params
                    if (lp.x != nextX || lp.y != nextY) {
                        lp.x = nextX
                        lp.y = nextY
                        window.update()
                        onUpdate()
                    }
                    if (done) {
                        finished = true
                        onEnd()
                    } else {
                        choreographer.postFrameCallback(this)
                    }
                }
            }

        fun start() {
            if (durationScale <= 0f || durationNanos <= 0L) {
                main.post(snapRunnable)
                return
            }
            choreographer.postFrameCallback(frameCallback)
        }

        fun cancel() {
            if (cancelled) return
            cancelled = true
            main.removeCallbacks(snapRunnable)
            choreographer.removeFrameCallback(frameCallback)
        }
    }

    internal fun windowSpringElapsedNanos(wallElapsedMs: Long, durationScale: Float): Long {
        if (!durationScale.isFinite() || durationScale <= 0f) return Long.MAX_VALUE
        return ((wallElapsedMs.coerceAtLeast(0L) * 1_000_000.0) / durationScale).toLong()
    }

    private var drag: Drag? = null
    private var settle: WindowSpring? = null

    private enum class WindowForm {
        Normal,
        SideMini,
        EdgePeek,
    }

    /** 窗口当前的紧凑形态；展开、拖动或流变前先切回 [WindowForm.Normal]，落位完成后立刻收紧。 */
    private data class PendingCollapseSpot(val spot: CapsuleSpot, val persist: Boolean)

    private var windowForm = WindowForm.Normal
    private var pendingShrink = false
    private var morphSettled = true
    private var pendingRevealOnCollapse = false
    private var pendingSpotOnCollapse: PendingCollapseSpot? = null
    private var appliedExclusion: List<Rect>? = null
    private val shrinkFallback = Runnable { shrinkIfReady(force = true) }

    private val autoDock = Runnable {
        if (!shouldAutoDock()) return@Runnable
        land(CapsuleSpot.docked(1f, CapsuleLayout.AUTO_DOCK_Y), persist = false)
    }

    private var materialize: OverlayWindow? = null
    private var materializeFocus: OverlayFocus? = null
    private val materializeTimeout = Runnable { finishMaterialize() }
    private val finishMaterializeTask = Runnable { finishMaterialize() }
    private val applyLater = Runnable { applyWindow() }
    private val retireCapsuleTask = Runnable { retireCapsule() }

    /** 退场动画的回报不一定有：放大动画已经先让胶囊退过场、或者焦点在同一帧里来了又走时，动画状态没有变化，不会再报一次。窗口的寿命因此由这边定， 到时限还挂着就直接收掉。 */
    private val retireOverdue = Runnable {
        DiagLog.warn(DiagTopic.Phone, "胶囊的退场动画没有回报，直接移除窗口（materializing=$retiredMidMaterialize）")
        retireCapsule()
    }

    private var retiredMidMaterialize = false
    private var watched: Conversation? = null
    private var platform: PlatformCoordinator? = null

    fun attach(service: AccessibilityService) {
        detach()
        this.service = service
        val runtime = ZetaRuntime.get(service.application)
        val currentPlatform = runtime.platform
        this.platform = currentPlatform
        val alerts = currentPlatform.alerts
        state.spot = CapsuleSpot.decode(runtime.settings.capsuleSpot)
        state.autoDockBlocked = false
        zetaForeground = runtime.conversations.foreground
        clearForegroundRetreat()
        scope =
            MainScope().apply {
                launch {
                    combine(
                            snapshotFlow { alerts.overlayFocus },
                            ScreenLock.locked,
                            currentPlatform.overlayState
                                .map { it.systemPromptOnMain }
                                .distinctUntilChanged(),
                        ) { focus, _, systemPrompt ->
                            val lockedOut =
                                systemPrompt || ScreenLock.hides(OverlayWindow.mainDisplay(service))
                            focus.takeUnless { lockedOut } to lockedOut
                        }
                        .collect { (focus, lockedOut) -> onFocus(focus, lockedOut) }
                }
                launch {
                    snapshotFlow { runtime.conversations.foreground }.collect(::onForegroundChanged)
                }
                launch {
                    snapshotFlow { state.focus?.screen != null }
                        .collect {
                            applyWindow()
                            syncAutoDock()
                        }
                }
                launch {
                    var lastHeld = false
                    snapshotFlow { state.focus?.phase }
                        .collect { phase ->
                            val held = phase?.held == true
                            if (!held) {
                                pendingRevealOnCollapse = false
                            } else if (!lastHeld && state.shown && state.spot.isEdgePeek) {
                                if (state.expanded || state.windowExpanded || drag != null) {
                                    pendingRevealOnCollapse = true
                                } else {
                                    land(
                                        CapsuleSpot.docked(state.spot.x, state.spot.y),
                                        persist = false,
                                    )
                                }
                            }
                            lastHeld = held
                        }
                }
                launch {
                    currentPlatform.overlayState
                        .map { it.imeTopPx }
                        .distinctUntilChanged()
                        .collect { if (drag == null) onImeTopChanged() }
                }
                launch {
                    // SideMini 与 EdgePeek 都视为已停靠收起，放行超级岛与完成通知
                    snapshotFlow { state.shown && state.compact }
                        .collect { docked -> currentPlatform.updateCapsuleDocked(docked) }
                }
                launch {
                    currentPlatform.overlayState
                        .map { it.gestureYielded }
                        .distinctUntilChanged()
                        .collect { yielded ->
                            state.yielded = yielded
                            applyWindow()
                        }
                }
            }
    }

    fun detach() {
        scope?.cancel()
        scope = null
        watch(null)
        main.removeCallbacks(materializeTimeout)
        main.removeCallbacks(finishMaterializeTask)
        main.removeCallbacks(applyLater)
        main.removeCallbacks(retireCapsuleTask)
        main.removeCallbacks(autoDock)
        main.removeCallbacks(shrinkFallback)
        materialize?.destroy()
        materialize = null
        materializeFocus = null
        removeCapsule()
        state.focus = null
        state.shown = false
        state.materializing = false
        state.yielded = false
        state.autoDockBlocked = false
        platform = null
        zetaForeground = false
        clearForegroundRetreat()
        service = null
    }

    internal fun onFocusForTest(next: OverlayFocus?) = onFocus(next)

    internal fun onForegroundChangedForTest(foreground: Boolean) = onForegroundChanged(foreground)

    private fun onForegroundChanged(foreground: Boolean) {
        zetaForeground = foreground
        if (foreground) {
            // 展开态下刚离开又切回 Zeta 前台：撤回待收起自动回位，恢复退避标记
            if (pendingSpotOnCollapse?.let { !it.persist && it.spot == CapsuleSpot.Home } == true) {
                pendingSpotOnCollapse = null
                foregroundRetreatedFromHome = true
            }
            if (
                state.shown &&
                    !state.expanded &&
                    !state.materializing &&
                    drag == null &&
                    state.spot == CapsuleSpot.Home
            ) {
                foregroundRetreatedFromHome = true
                main.removeCallbacks(autoDock)
                land(CapsuleSpot.docked(1f, CapsuleLayout.AUTO_DOCK_Y), persist = false)
            }
        } else if (foregroundRetreatedFromHome) {
            clearForegroundRetreat()
            if (state.shown && !state.materializing && drag == null && state.spot.isSideMini) {
                if (state.expanded || state.windowExpanded) {
                    if (pendingSpotOnCollapse == null) {
                        pendingSpotOnCollapse =
                            PendingCollapseSpot(CapsuleSpot.Home, persist = false)
                    }
                } else {
                    // 从前台临时退避回位 Home 后禁止 1.6s autoDock 乒乓拉回 SideMini；再次回 Zeta 前台仍由上方正常退避
                    state.autoDockBlocked = true
                    land(CapsuleSpot.Home, persist = false)
                }
            }
        }
    }

    private fun onFocus(next: OverlayFocus?, lockedOutOverride: Boolean = false) {
        watch((next as? ConversationFocus)?.conversation)
        if (next == null) {
            if (state.shown) retiredMidMaterialize = state.materializing
            if (
                foregroundRetreatedFromHome ||
                    pendingSpotOnCollapse?.let { !it.persist && it.spot == CapsuleSpot.Home } ==
                        true
            ) {
                restoreSpotOnRetire = CapsuleSpot.Home
                foregroundRetreatedFromHome = false
            }
            pendingRevealOnCollapse = false
            pendingSpotOnCollapse = null
            clearTransientMotion(cancelAutoDock = true)
            state.shown = false
            state.expanded = false
            state.inputMode = false
            state.autoDockBlocked = false
            val lockedOut =
                lockedOutOverride ||
                    ScreenLock.hides(service) ||
                    platform?.overlayState?.value?.systemPromptOnMain == true
            if (lockedOut) cancelMaterialize()
            if (capsule?.isAttached != true || lockedOut) {
                retireCapsule()
            } else {
                applyWindow()
                main.removeCallbacks(retireOverdue)
                main.postDelayed(retireOverdue, scaledPlatformSafetyTimeoutMs(RetireTimeoutMs))
            }
            return
        }
        main.removeCallbacks(retireOverdue)
        // 若退场动画未结束前有新焦点到来，先还原临时退避前的 Home 位置（若仍在 Zeta 前台将由下方重新退避）
        restoreSpotOnRetire?.let { saved ->
            if (state.spot.isSideMini) state.spot = saved
            restoreSpotOnRetire = null
        }
        val wasShown = state.shown
        val switched = state.focus !== next
        if (switched) {
            pendingRevealOnCollapse = false
            if (
                pendingSpotOnCollapse?.let { !it.persist && it.spot == CapsuleSpot.Home } == true &&
                    state.spot.isSideMini
            ) {
                state.spot = CapsuleSpot.Home
            }
            pendingSpotOnCollapse = null
            clearTransientMotion()
            state.expanded = false
            state.inputMode = false
            state.autoDockBlocked = false
            state.homePillWidthDp = 0f
            state.homePillHeightDp = 0f
        }
        state.focus = next
        state.shown = true
        // 新任务启动或切换焦点时，将上次残留的 EdgePeek 自动降级为可见的 SideMini，防止新任务被忽视
        if ((!wasShown || switched) && state.spot.isEdgePeek) {
            val demoted = CapsuleSpot.docked(state.spot.x, state.spot.y)
            state.spot = demoted
            service?.let { ZetaRuntime.get(it.application).settings.capsuleSpot = demoted.saved() }
        }
        // 主应用在前台且胶囊仍需显示（有活跃后台屏/其他会话/外部桥接）时，顶中 Home 零延迟退避到右侧 SideMini，绝不遮挡顶栏标题
        val shouldRetreatNow =
            zetaForeground &&
                !state.expanded &&
                !state.materializing &&
                drag == null &&
                state.spot == CapsuleSpot.Home
        if (shouldRetreatNow && capsule == null) {
            foregroundRetreatedFromHome = true
            state.spot = CapsuleSpot.docked(1f, CapsuleLayout.AUTO_DOCK_Y)
        }
        if (capsule == null) {
            createCapsule()
        } else if (shouldRetreatNow) {
            foregroundRetreatedFromHome = true
            main.removeCallbacks(autoDock)
            land(CapsuleSpot.docked(1f, CapsuleLayout.AUTO_DOCK_Y), persist = false)
        } else {
            applyWindow()
        }
        syncAutoDock()
    }

    private fun watch(conversation: Conversation?) {
        if (conversation === watched) return
        watched?.watchLive(false)
        conversation?.watchLive(true)
        watched = conversation
    }

    /**
     * 胶囊窗口的初始参数。没挪过时水平方向只靠 Gravity.CENTER_HORIZONTAL 居中、x 始终是 0，不按量出来的像素偏移摆。
     * 拖动或贴边时允许窗口贴近/轻微伸出系统栏边缘，不让系统强制推回。
     */
    internal fun capsuleParams(): WindowManager.LayoutParams =
        OverlayWindow.params(
                1,
                1,
                flags = WindowManager.LayoutParams.FLAG_LAYOUT_NO_LIMITS,
                gravity = Gravity.TOP or Gravity.CENTER_HORIZONTAL,
            )
            .apply {
                windowAnimations = 0
                softInputMode = WindowManager.LayoutParams.SOFT_INPUT_ADJUST_NOTHING
                fitInsetsTypes = 0
                layoutInDisplayCutoutMode =
                    WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS
                title = OverlayCaptureRegistry.TITLE_CAPSULE
            }

    private fun createCapsule() {
        val service = service ?: return
        val params = capsuleParams()
        val window =
            OverlayWindow(service, OverlayWindow.mainDisplay(service), params) {
                val dragging by remember(state) { derivedStateOf { state.dragging } }
                val edgePeek = state.isEdgePeek && !dragging && !state.windowExpanded
                // 折叠态拖拽切为顶部对齐以匹配 cardTopOffsetPx；展开态按整体窗口平移，保留原竖向对齐避免起拖跳变
                val fall =
                    if (dragging && !state.windowExpanded) Alignment.Top
                    else BiasAlignment.Vertical(state.spot.y * 2 - 1)
                val pad =
                    if (edgePeek) Modifier
                    else
                        Modifier.padding(
                            start = state.sideMiniBleedLeftDp.dp,
                            end = state.sideMiniBleedRightDp.dp,
                            top = CapsuleLayout.WINDOW_SHADOW_BLEED_TOP_DP.dp,
                            bottom = CapsuleLayout.WINDOW_SHADOW_BLEED_BOTTOM_DP.dp,
                        )
                LayoutBox(Modifier.fillMaxSize().then(pad).wrapContentHeight(fall)) {
                    StatusCapsule(state, controls)
                }
            }
        measureScreen(window)
        (service as? ZetaAccessibilityService)?.trackKeyboard()
        window.view.setOnTouchListener(outsideListener)
        window.view.addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
            publishBounds()
            updateGestureExclusion()
        }
        capsule = window
        state.windowExpanded = false
        pendingShrink = false
        contentHeightPx = 0
        contentWidthPx = 0
        edgePeekExclusion = null
        sideMiniExclusion = null
        appliedExclusion = null
        applyWindow()
        if (!window.show()) {
            removeCapsule()
            state.shown = false
            state.focus = null
            watch(null)
        }
    }

    /** 焦点没了、也不用再等退场动画：移除窗口。期间又有了焦点就不动。 */
    private fun retireCapsule() {
        if (state.shown) return
        removeCapsule()
        state.focus = null
    }

    private fun removeCapsule() {
        main.removeCallbacks(retireOverdue)
        pendingRevealOnCollapse = false
        pendingSpotOnCollapse = null
        clearTransientMotion(cancelAutoDock = true)
        edgePeekExclusion = null
        sideMiniExclusion = null
        appliedExclusion = null
        capsule?.destroy()
        capsule = null
        state.windowExpanded = false
        windowForm = WindowForm.Normal
        contentHeightPx = 0
        contentWidthPx = 0
        state.expanded = false
        state.inputMode = false
        state.homePillWidthDp = 0f
        state.homePillHeightDp = 0f
        state.sideMiniBleedLeftDp = 0f
        state.sideMiniBleedRightDp = 0f
        restoreSpotOnRetire?.let {
            state.spot = it
            restoreSpotOnRetire = null
        }
        platform?.clearCapsuleWindow()
    }

    /** 窗口外的触摸（FLAG_WATCH_OUTSIDE_TOUCH，只在展开时开着）：收起。输入补充时点输入法也算窗口外，不收。 */
    private val outsideListener = View.OnTouchListener { _, event ->
        if (event.actionMasked != MotionEvent.ACTION_OUTSIDE) return@OnTouchListener false
        if (state.expanded && !state.inputMode) controls.collapse()
        true
    }

    /** 胶囊能放的范围。补充输入刚打开、键盘还没弹出来时，先当键盘占了下面四成多，免得弹出来再挪一次。 */
    private fun area(density: Float, docked: Boolean = false): Box {
        val typing = if (state.inputMode) (screenHeightPx * KEYBOARD_GUESS).roundToInt() else null
        return CapsulePlacement.area(
            width = screenWidthPx,
            height = screenHeightPx,
            safe = safe,
            gestures = gestures,
            sideMargin = sidePadPx(density),
            imeTop = platform?.overlayState?.value?.imeTopPx ?: typing,
            cornerRadiusPx = cornerRadiusPx,
            docked = docked,
        )
    }

    /** 宽 [width]、高 [height] 的窗口在 [spot] 处的位置，按 [WindowManager.LayoutParams] 的 x（相对居中）、y。 */
    private fun place(spot: CapsuleSpot, width: Int, height: Int, density: Float): Point {
        val area = area(density, docked = spot.docked && !state.windowExpanded)
        val y = CapsulePlacement.start(area.top, area.bottom, height, spot.y)
        val x =
            when {
                !state.windowExpanded && spot.isEdgePeek ->
                    edgePeekWindowX(
                        screenWidth = screenWidthPx,
                        width = width,
                        leftEdge = spot.isLeftEdge,
                        cutoutLeft = cutout.left,
                        cutoutRight = cutout.right,
                    )
                !state.windowExpanded && spot.isSideMini -> {
                    val baseWidth =
                        (CapsuleLayout.dockedWindowWidth(state.focus?.screen != null) * density)
                            .roundToInt()
                    if (!pendingShrink && windowForm == WindowForm.SideMini && width > baseWidth) {
                        OverlayWindowPolicy.sideMiniWindowPlacement(
                                screenWidth = screenWidthPx,
                                baseWidth = baseWidth,
                                areaLeft = area.left,
                                areaRight = area.right,
                                leftEdge = spot.isLeftEdge,
                                cutoutLeft = cutout.left,
                                cutoutRight = cutout.right,
                            )
                            .windowXPx
                    } else {
                        CapsulePlacement.start(area.left, area.right, width, spot.x) -
                            centered(width)
                    }
                }
                spot.x == CapsuleSpot.Home.x -> 0
                else ->
                    CapsulePlacement.start(area.left, area.right, width, spot.x) - centered(width)
            }
        return Point(x, y)
    }

    /** 140ms 纯 `lp.y` 弹簧避让键盘：零 Compose 重组，仅沿纵轴平滑推离或回位。 */
    private fun onImeTopChanged() {
        val window = capsule ?: return
        if (!state.shown || state.materializing) return
        val lp = window.params
        val density = window.context.resources.displayMetrics.density
        val to = place(state.spot, lp.width, lp.height, density)
        if (lp.y == to.y && lp.x == to.x) return
        finishSettle()
        startSettleSpring(
            window = window,
            fromX = lp.x,
            fromY = lp.y,
            toX = to.x,
            toY = to.y,
            vx = 0f,
            vy = 0f,
            spec = ImeSpringSpec,
            maxDurationMs = ImeSpringMaxMs,
        ) {
            publishBounds()
        }
    }

    private fun startSettleSpring(
        window: OverlayWindow,
        fromX: Int,
        fromY: Int,
        toX: Int,
        toY: Int,
        vx: Float,
        vy: Float,
        spec: FloatSpringSpec,
        maxDurationMs: Long,
        onFinish: () -> Unit,
    ) {
        lateinit var spring: WindowSpring
        spring =
            WindowSpring(
                window = window,
                fromX = fromX,
                fromY = fromY,
                toX = toX,
                toY = toY,
                vx = vx,
                vy = vy,
                spec = spec,
                maxDurationMs = maxDurationMs,
                onUpdate = { publishBounds() },
                onEnd = {
                    if (settle !== spring) return@WindowSpring
                    settle = null
                    onFinish()
                },
            )
        settle = spring
        spring.start()
    }

    internal fun edgePeekWindowX(
        screenWidth: Int,
        width: Int,
        leftEdge: Boolean,
        cutoutLeft: Int = 0,
        cutoutRight: Int = 0,
    ): Int =
        OverlayWindowPolicy.edgePeekWindowX(
            screenWidth = screenWidth,
            width = width,
            leftEdge = leftEdge,
            cutoutLeft = cutoutLeft,
            cutoutRight = cutoutRight,
        )

    private fun centered(width: Int) = (screenWidthPx - width) / 2

    private fun shouldAutoDock(): Boolean =
        state.shown &&
            !state.expanded &&
            !state.materializing &&
            !state.autoDockBlocked &&
            drag == null &&
            settle == null &&
            state.focus?.screen != null &&
            state.spot == CapsuleSpot.Home

    private fun syncAutoDock() {
        main.removeCallbacks(autoDock)
        if (shouldAutoDock()) {
            main.postDelayed(autoDock, CapsuleLayout.AUTO_DOCK_DELAY_MS)
        }
    }

    private fun dismissDragTargets() {
        dismissTargets.dismiss()
        dragTargetGeometry = null
        activeDragTargetZone = DragTargetZone.NONE
    }

    private fun clearTransientMotion(
        cancelAutoDock: Boolean = false,
        clearDrag: Boolean = true,
        clearPendingShrink: Boolean = true,
        bumpDragReset: Boolean = true,
    ) {
        finishSettle()
        if (clearDrag) {
            if (bumpDragReset && (drag != null || state.dragMorph != null)) dragResetGeneration++
            drag = null
            state.dragMorph = null
            state.dragPeek = false
            dismissDragTargets()
        }
        if (clearPendingShrink) {
            pendingShrink = false
            morphSettled = true
            main.removeCallbacks(shrinkFallback)
        }
        if (cancelAutoDock) {
            main.removeCallbacks(autoDock)
        }
    }

    private fun currentWindowForm(): WindowForm =
        when {
            state.isEdgePeek -> WindowForm.EdgePeek
            state.isSideMini -> WindowForm.SideMini
            else -> WindowForm.Normal
        }

    private fun effectiveWindowForm(): WindowForm =
        when {
            // 退场期间冻结最后一次窗口形态，防止取消 settle/清 pendingShrink 后误缩窗
            !state.shown -> windowForm
            state.windowExpanded || drag != null || pendingShrink -> WindowForm.Normal
            else -> currentWindowForm()
        }

    private fun shrinkIfReady(force: Boolean = false) {
        if (!pendingShrink) return
        if (!force && (drag != null || settle != null || state.windowExpanded)) return
        pendingShrink = false
        main.removeCallbacks(shrinkFallback)
        applyWindow()
    }

    private fun applyWindow(reposition: ((width: Int, height: Int) -> Point)? = null) {
        val window = capsule ?: return
        val lp = window.params
        val density = window.context.resources.displayMetrics.density
        fun px(dp: Float) = (dp * density).roundToInt()
        val screen = state.focus?.screen
        val hasAgentDisplay = screen != null
        if (screen != null) {
            val ratio =
                if (screen.height > 0) screen.width / screen.height.toFloat()
                else CapsuleLayout.DEFAULT_RATIO
            val canvas =
                CapsuleLayout.stageCanvas(ratio, screenHeightPx / density, safe.top / density)
            if (state.stageCanvas != canvas) state.stageCanvas = canvas
        }
        val windowBleedV = windowBleedVPx(density)
        val compactForm = effectiveWindowForm()
        windowForm = compactForm
        val widthDp =
            when {
                compactForm == WindowForm.EdgePeek -> CapsuleLayout.edgePeekWindowWidth()
                compactForm == WindowForm.SideMini ->
                    CapsuleLayout.dockedWindowWidth(hasAgentDisplay)
                state.dragging && !state.windowExpanded ->
                    maxOf(
                        CapsuleLayout.windowWidth(false, hasAgentDisplay),
                        CapsuleLayout.dockedWindowWidth(hasAgentDisplay),
                    )
                else -> CapsuleLayout.windowWidth(state.windowExpanded, hasAgentDisplay)
            }
        val heightDp =
            when {
                compactForm == WindowForm.EdgePeek -> CapsuleLayout.edgePeekWindowHeight()
                compactForm == WindowForm.SideMini ->
                    CapsuleLayout.dockedWindowHeight(hasAgentDisplay)
                (state.dragging || (pendingShrink && state.spot.isSideMini)) &&
                    !state.windowExpanded ->
                    maxOf(
                        CollapsedHeightDp,
                        CapsuleLayout.dockedWindowHeight(hasAgentDisplay),
                    )
                !state.windowExpanded -> CollapsedHeightDp
                state.inputMode -> InputHeightDp
                hasAgentDisplay -> CapsuleLayout.stageWindowHeight(state.stageCanvas)
                else -> ControlsHeightDp
            }
        val sideMiniPlacement =
            if (compactForm == WindowForm.SideMini) {
                val dockedArea = area(density, docked = true)
                OverlayWindowPolicy.sideMiniWindowPlacement(
                    screenWidth = screenWidthPx,
                    baseWidth = px(CapsuleLayout.dockedWindowWidth(hasAgentDisplay)),
                    areaLeft = dockedArea.left,
                    areaRight = dockedArea.right,
                    leftEdge = state.spot.isLeftEdge,
                    cutoutLeft = cutout.left,
                    cutoutRight = cutout.right,
                )
            } else {
                null
            }
        val nextBleedLeftDp = (sideMiniPlacement?.bleedLeftPx ?: 0) / density
        val nextBleedRightDp = (sideMiniPlacement?.bleedRightPx ?: 0) / density
        if (state.sideMiniBleedLeftDp != nextBleedLeftDp) {
            state.sideMiniBleedLeftDp = nextBleedLeftDp
        }
        if (state.sideMiniBleedRightDp != nextBleedRightDp) {
            state.sideMiniBleedRightDp = nextBleedRightDp
        }
        val width = sideMiniPlacement?.windowWidthPx ?: px(widthDp)
        val height =
            if (compactForm == WindowForm.EdgePeek) px(heightDp)
            else maxOf(px(heightDp), contentHeightPx + windowBleedV)
        var flags = lp.flags
        flags = flags.with(WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE, !state.inputMode)
        flags =
            flags.with(
                WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE,
                state.yielded || state.materializing || !state.shown,
            )
        flags =
            flags.with(WindowManager.LayoutParams.FLAG_WATCH_OUTSIDE_TOUCH, state.windowExpanded)
        // 拖着、正滑向停靠处时位置归它们管；拖曳期间若虚拟屏变化则实时同步尺寸与锚点
        val activeDrag = drag
        val at =
            when {
                reposition != null -> reposition(width, height)
                activeDrag != null -> {
                    updateDragSize(activeDrag, state.dragMorph ?: 0f)
                    dragWindowPosition(
                        activeDrag,
                        activeDrag.peekSide,
                        width,
                        activeDrag.windowPos,
                    )
                }
                settle != null -> Point(lp.x, lp.y)
                else -> place(state.spot, width, height, density)
            }
        if (
            lp.width != width ||
                lp.height != height ||
                lp.flags != flags ||
                lp.x != at.x ||
                lp.y != at.y
        ) {
            lp.x = at.x
            lp.y = at.y
            lp.width = width
            lp.height = height
            lp.flags = flags
            window.update()
        }
        publishBounds()
        updateGestureExclusion()
    }

    private fun Int.with(flag: Int, on: Boolean) = if (on) this or flag else this and flag.inv()

    /** 胶囊窗口在屏上的范围（整个窗口：透明的部分也吞触摸）；没显示、在放大动画里时为 null。可见态边沿由 PlatformCoordinator 触发焦点同步。 */
    private fun publishBounds() {
        val currentPlatform = platform ?: return
        val window = capsule
        val view = window?.view
        val prev = currentPlatform.overlayState.value.capsuleBounds
        val next =
            if (
                window != null &&
                    view != null &&
                    view.isAttachedToWindow &&
                    view.width > 0 &&
                    state.shown &&
                    !state.materializing
            ) {
                val lp = window.params
                val left = centered(lp.width) + lp.x
                val right = left + lp.width
                val bottom = lp.y + lp.height
                if (
                    prev != null &&
                        prev.left == left &&
                        prev.top == lp.y &&
                        prev.right == right &&
                        prev.bottom == bottom
                ) {
                    prev
                } else {
                    Rect(left, lp.y, right, bottom)
                }
            } else {
                null
            }
        currentPlatform.updateCapsuleBounds(next)
    }

    private fun updateGestureExclusion() {
        val window = capsule ?: return
        val view = window.view
        val density = window.context.resources.displayMetrics.density
        val maxHeightPx = (CapsulePlacement.MAX_SIDE_EXCLUSION_DP * density).roundToInt()
        val form =
            when {
                state.isEdgePeek && windowForm == WindowForm.EdgePeek -> OverlayGestureForm.EdgePeek
                state.isSideMini && windowForm == WindowForm.SideMini -> OverlayGestureForm.SideMini
                else -> OverlayGestureForm.Normal
            }
        val windowWidth = view.width.takeIf { it > 0 } ?: window.params.width
        val windowHeight = view.height.takeIf { it > 0 } ?: window.params.height
        val bounds =
            OverlayWindowPolicy.gestureExclusionBounds(
                shown = state.shown,
                expanded = state.windowExpanded,
                dragging = state.dragging,
                materializing = state.materializing,
                yielded = state.yielded,
                form = form,
                edgePeekRect =
                    edgePeekExclusion?.let {
                        ExclusionBounds(it.left, it.top, it.right, it.bottom)
                    },
                sideMiniRect =
                    sideMiniExclusion?.let {
                        ExclusionBounds(it.left, it.top, it.right, it.bottom)
                    },
                windowWidthPx = windowWidth,
                windowHeightPx = windowHeight,
                topBleedPx = (CapsuleLayout.WINDOW_SHADOW_BLEED_TOP_DP * density).roundToInt(),
                bottomBleedPx =
                    (CapsuleLayout.WINDOW_SHADOW_BLEED_BOTTOM_DP * density).roundToInt(),
                maxHeightPx = maxHeightPx,
            )
        val nextRect = bounds?.let { Rect(it.left, it.top, it.right, it.bottom) }
        val prev = appliedExclusion
        val unchanged =
            prev != null &&
                if (nextRect == null) prev.isEmpty() else prev.size == 1 && prev[0] == nextRect
        if (unchanged) return
        val rects = if (nextRect != null) listOf(nextRect) else emptyList()
        try {
            view.systemGestureExclusionRects = rects
            appliedExclusion = rects
        } catch (_: RuntimeException) {
            // 部分测试替身或异常窗口状态不支持手势排除区设置
        }
    }

    private fun haptic(type: Int) {
        capsule?.view?.performHapticFeedback(type)
    }

    private fun nominalPillWidthPx(density: Float, hasScreen: Boolean): Int {
        val dp =
            state.homePillWidthDp.takeIf { it > 0f }
                ?: CapsuleLayout.capsuleWidth(
                    expanded = false,
                    hasScreen = hasScreen,
                    contentWidth = CapsuleLayout.COLLAPSED_MAX_WIDTH_DP,
                )
        return (dp * density).roundToInt()
    }

    private fun nominalPillHeightPx(density: Float): Int {
        val dp = state.homePillHeightDp.takeIf { it > 0f } ?: CapsuleLayout.COLLAPSED_MIN_HEIGHT_DP
        return (dp * density).roundToInt()
    }

    internal val controls: CapsuleControls =
        object : CapsuleControls {
            override fun toggle() {
                if (state.expanded) {
                    collapse()
                    return
                }
                if (!state.shown || state.materializing) return
                // U6=A：轻点贴边光刃耳标先弹为 SideMini，再次点按才展开控制面板
                if (state.isEdgePeek) {
                    pendingSpotOnCollapse = null
                    clearTransientMotion(cancelAutoDock = true)
                    state.autoDockBlocked = true
                    land(
                        CapsuleSpot.docked(state.spot.x, state.spot.y),
                        persist = true,
                        immediateDockShrink = true,
                    )
                    haptic(HapticFeedbackConstants.CONTEXT_CLICK)
                    return
                }
                pendingSpotOnCollapse = null
                clearTransientMotion(cancelAutoDock = true)
                state.windowExpanded = true
                state.expanded = true
                applyWindow()
                haptic(HapticFeedbackConstants.CONTEXT_CLICK)
            }

            override fun collapse() {
                if (drag != null) return
                state.expanded = false
                syncAutoDock()
            }

            override fun onCollapsedSettled() {
                if (state.expanded || !state.windowExpanded) return
                state.windowExpanded = false
                val targetSpot = pendingSpotOnCollapse
                pendingSpotOnCollapse = null
                when {
                    targetSpot != null -> {
                        pendingRevealOnCollapse = false
                        if (!targetSpot.persist && targetSpot.spot == CapsuleSpot.Home) {
                            state.autoDockBlocked = true
                        }
                        land(targetSpot.spot, persist = targetSpot.persist)
                    }
                    revealIfPending() -> Unit
                    else -> {
                        if (drag == null) pendingRevealOnCollapse = false
                        applyWindow()
                    }
                }
                syncAutoDock()
            }

            override fun onMorphSettled() {
                morphSettled = true
                if (pendingShrink) {
                    shrinkIfReady()
                } else if (
                    !state.expanded && !state.windowExpanded && drag == null && !state.spot.docked
                ) {
                    applyWindow()
                }
            }

            override fun onExitSettled() {
                main.removeCallbacks(retireCapsuleTask)
                main.post(retireCapsuleTask)
            }

            override fun setInputMode(enabled: Boolean) {
                if (enabled && (!state.expanded || !state.shown || state.materializing)) return
                if (state.inputMode == enabled) return
                state.inputMode = enabled
                applyWindow()
            }

            override fun reportContentSize(width: Int, height: Int) {
                val heightChanged = contentHeightPx != height
                contentWidthPx = width
                contentHeightPx = height
                if (!heightChanged) return
                if (drag != null || settle != null || pendingShrink) return
                main.removeCallbacks(applyLater)
                main.post(applyLater)
            }

            override fun reportHomePillSize(widthDp: Float, heightDp: Float) {
                if (widthDp > 0f && state.homePillWidthDp != widthDp)
                    state.homePillWidthDp = widthDp
                if (heightDp > 0f && state.homePillHeightDp != heightDp) {
                    state.homePillHeightDp = heightDp
                }
            }

            override fun reportEdgePeekRect(left: Int, top: Int, right: Int, bottom: Int) {
                if (sameRect(edgePeekExclusion, left, top, right, bottom)) return
                edgePeekExclusion = Rect(left, top, right, bottom)
                updateGestureExclusion()
            }

            override fun reportSideMiniRect(left: Int, top: Int, right: Int, bottom: Int) {
                if (sameRect(sideMiniExclusion, left, top, right, bottom)) return
                sideMiniExclusion = Rect(left, top, right, bottom)
                updateGestureExclusion()
            }

            override fun onScreenChanged() {
                val window = capsule ?: return
                clearTransientMotion()
                measureScreen(window)
                if (!revealIfPending()) applyWindow()
                syncAutoDock()
            }

            override fun onDragStart() {
                val window = capsule ?: return
                val lp = window.params
                if (!state.shown || state.materializing || state.inputMode) return
                if (state.windowExpanded && !state.expanded) return
                val density = window.context.resources.displayMetrics.density
                val hasScreen = state.focus?.screen != null
                clearTransientMotion(cancelAutoDock = true, clearDrag = false)
                clearForegroundRetreat()
                pendingSpotOnCollapse = null
                state.autoDockBlocked = true

                val winLeft = centered(lp.width) + lp.x
                val isExpanded = state.expanded
                val sidePad = sidePadPx(density)
                val padV = padVPx(density)
                val windowBleedV = windowBleedVPx(density)
                val topOffsetPx = cardTopOffsetPx(density)
                val dockedW = dockedWidthPx(density, hasScreen)
                val dockedH = dockedHeightPx(density, hasScreen)
                val bleedLeftPx = (state.sideMiniBleedLeftDp * density).roundToInt()
                val bleedRightPx = (state.sideMiniBleedRightDp * density).roundToInt()
                val curW =
                    when {
                        isExpanded -> lp.width.coerceAtLeast(1)
                        state.isEdgePeek ->
                            (CapsuleLayout.EDGE_PEEK_WIDTH_DP * density).roundToInt()
                        state.isSideMini -> dockedW
                        contentWidthPx > 0 -> (contentWidthPx - sidePad * 2).coerceAtLeast(1)
                        else -> nominalPillWidthPx(density, hasScreen)
                    }
                val curH =
                    when {
                        isExpanded -> lp.height.coerceAtLeast(1)
                        state.isEdgePeek ->
                            (CapsuleLayout.EDGE_PEEK_HEIGHT_DP * density).roundToInt()
                        state.isSideMini -> dockedH
                        contentHeightPx > 0 -> (contentHeightPx - padV).coerceAtLeast(1)
                        else -> nominalPillHeightPx(density)
                    }
                val startCenterX =
                    when {
                        isExpanded -> winLeft + lp.width / 2
                        state.isEdgePeek ->
                            if (state.spot.isLeftEdge) winLeft + curW / 2
                            else winLeft + lp.width - curW / 2
                        else -> {
                            val innerW = (lp.width - bleedLeftPx - bleedRightPx).coerceAtLeast(curW)
                            val innerRoom = (innerW - curW - sidePad * 2).coerceAtLeast(0)
                            winLeft +
                                bleedLeftPx +
                                sidePad +
                                (innerRoom * state.spot.x).roundToInt() +
                                curW / 2
                        }
                    }
                val startCenterY =
                    when {
                        isExpanded -> lp.y + lp.height / 2
                        state.isEdgePeek ->
                            lp.y +
                                (CapsuleLayout.EDGE_PEEK_VERTICAL_BLEED_DP * density).roundToInt() +
                                curH / 2
                        else -> {
                            // 计入起拖前 BiasAlignment.Vertical(spot.y * 2 - 1) 产生的竖向余量，切到 Top 对齐时零跳变
                            val measuredContentH =
                                if (state.isSideMini) {
                                    contentHeightPx.takeIf { it > 0 } ?: (curH + padV)
                                } else {
                                    contentHeightPx
                                }
                            val verticalSlack =
                                if (measuredContentH > 0) {
                                    ((lp.height - windowBleedV - measuredContentH).coerceAtLeast(
                                            0,
                                        ) * state.spot.y)
                                        .roundToInt()
                                } else {
                                    0
                                }
                            lp.y + topOffsetPx + verticalSlack + curH / 2
                        }
                    }
                val initialMorph = if (!isExpanded && state.spot.docked) 1f else 0f
                val area = area(density)
                val pillHeightPx = nominalPillHeightPx(density)
                val d =
                    Drag(
                        startCenterX = startCenterX,
                        startCenterY = startCenterY,
                        startSpot = state.spot,
                        pillWidthPx = nominalPillWidthPx(density, hasScreen),
                        pillHeightPx = pillHeightPx,
                        startWidthPx = lp.width.coerceAtLeast(1),
                        startHeightPx = lp.height.coerceAtLeast(1),
                        expanded = isExpanded,
                        density = density,
                        homeCenterX = area.left + (area.right - area.left) / 2f,
                        homeCenterY = area.top + topOffsetPx + pillHeightPx / 2f,
                        topOffsetPx = topOffsetPx,
                        morphStartPx = CapsuleLayout.MORPH_START_DP * density,
                        morphEndPx = CapsuleLayout.MORPH_END_DP * density,
                        peekThresholdPx = (PeekPushDp * density).roundToInt(),
                        dockedPeekThresholdPx = (DockedPeekPushDp * density).roundToInt(),
                        peekElasticPx = (PeekElasticDp * density).roundToInt(),
                    )
                updateDragSize(d, initialMorph)
                drag = d
                state.dragMorph = initialMorph
                state.dragPeek = false
                state.dragEdgeSide = if (startCenterX < screenWidthPx / 2) 0f else 1f
                applyWindow { w, _ ->
                    dragWindowPosition(d, peekSide = null, winWidth = w, out = d.windowPos)
                }
                if (!isExpanded) {
                    val geom =
                        DragTargetZones.geometry(
                            screenWidthPx = screenWidthPx,
                            screenHeightPx = screenHeightPx,
                            safeBottomPx = safe.bottom,
                            density = density,
                        )
                    dragTargetGeometry = geom
                    activeDragTargetZone = DragTargetZone.NONE
                    service?.let { svc ->
                        dismissTargets.show(
                            service = svc,
                            geometry = geom,
                            safeBottomPx = safe.bottom,
                            density = density,
                            currentPhase = state.focus?.phase ?: OverlayPhase.RUNNING,
                        )
                    }
                }
                haptic(HapticFeedbackConstants.GESTURE_START)
            }

            override fun onDrag(dx: Float, dy: Float) {
                val d = drag ?: return
                val window = capsule ?: return
                d.centerX = d.startCenterX + dx.roundToInt()
                d.centerY = d.startCenterY + dy.roundToInt()
                val morph =
                    if (d.expanded) 0f
                    else
                        CapsulePlacement.morphProgress(
                            distance =
                                CapsulePlacement.distance(
                                    d.centerX.toFloat(),
                                    d.centerY.toFloat(),
                                    d.homeCenterX,
                                    d.homeCenterY,
                                ),
                            start = d.morphStartPx,
                            end = d.morphEndPx,
                        )
                state.dragMorph = morph
                updateDragSize(d, morph)
                val targetEval =
                    if (!d.expanded) {
                        dragTargetGeometry?.let { geom ->
                            DragTargetZones.evaluate(
                                capsuleCenterX = d.centerX.toFloat(),
                                capsuleCenterY = d.centerY.toFloat(),
                                previousZone = activeDragTargetZone,
                                geom = geom,
                            )
                        }
                    } else {
                        null
                    }
                if (targetEval != null) {
                    val prevZone = activeDragTargetZone
                    activeDragTargetZone = targetEval.activeZone
                    d.targetPullX = targetEval.pullX.roundToInt()
                    d.targetPullY = targetEval.pullY.roundToInt()
                    dismissTargets.update(
                        zone = targetEval.activeZone,
                        currentPhase = state.focus?.phase ?: OverlayPhase.RUNNING,
                    )
                    if (
                        targetEval.activeZone != prevZone &&
                            targetEval.activeZone != DragTargetZone.NONE
                    ) {
                        haptic(HapticFeedbackConstants.CLOCK_TICK)
                    }
                } else {
                    d.targetPullX = 0
                    d.targetPullY = 0
                }
                val area = area(d.density)
                val peekSide =
                    if (
                        d.expanded ||
                            state.focus?.phase?.held == true ||
                            activeDragTargetZone != DragTargetZone.NONE
                    ) {
                        null
                    } else {
                        CapsulePlacement.peekPreviewSide(
                            area = area,
                            left = d.centerX - d.curWidthPx / 2,
                            width = d.curWidthPx,
                            velocity = 0f,
                            peekThreshold = d.peekThresholdPx,
                            alreadyDocked = d.startSpot.isSideMini,
                            dockedPeekThreshold = d.dockedPeekThresholdPx,
                        )
                    }
                if (peekSide != d.peekSide) {
                    d.peekSide = peekSide
                    if (peekSide != null) haptic(HapticFeedbackConstants.CLOCK_TICK)
                }
                state.dragPeek = peekSide != null
                state.dragEdgeSide = peekSide ?: (if (d.centerX < d.homeCenterX) 0f else 1f)
                recenterDragWindow(d, window, peekSide)
            }

            override fun onDragEnd(velocityX: Float, velocityY: Float) {
                val d = drag ?: return
                drag = null
                val hitZone = activeDragTargetZone
                dismissDragTargets()
                capsule ?: return
                val morph = state.dragMorph ?: 0f
                updateDragSize(d, morph)
                val area = area(d.density)
                val curW = d.curWidthPx
                val curH = d.curHeightPx
                val dropOutcome =
                    if (!d.expanded) {
                        DragTargetZones.resolveDropAction(
                            hitZone = hitZone,
                            phase = state.focus?.phase ?: OverlayPhase.RUNNING,
                            edgeSide = state.dragEdgeSide,
                            defaultPeekY = DefaultPeekY,
                        )
                    } else {
                        null
                    }
                if (dropOutcome != null) {
                    val focus = state.focus
                    when (dropOutcome.pauseAction) {
                        DragPauseAction.PAUSE -> focus?.pause()
                        DragPauseAction.RESUME -> focus?.resume()
                        DragPauseAction.RESUME_AUTO -> focus?.resumeAuto()
                        DragPauseAction.NONE -> Unit
                    }
                    haptic(HapticFeedbackConstants.CONFIRM)
                    clampDragCenter(d.centerX, d.centerY, area, curW, curH, 0, d.clampedCenter)
                    val alreadyMorphed = dropOutcome.landingSpot.isSideMini && morph >= 0.99f
                    state.dragPeek = false
                    state.dragMorph = null
                    land(
                        dropOutcome.landingSpot,
                        persist = dropOutcome.persistSpot,
                        immediateDockShrink = alreadyMorphed,
                        anchor =
                            DragAnchor(
                                centerX = d.clampedCenter.x + d.targetPullX,
                                centerY = d.clampedCenter.y + d.targetPullY,
                                widthPx = curW,
                                heightPx = curH,
                                expanded = d.expanded,
                            ),
                    )
                    return
                }
                val restW = if (d.expanded) d.startWidthPx else d.pillWidthPx
                val rawTarget =
                    CapsulePlacement.release(
                        area = area,
                        left = d.centerX - curW / 2,
                        top =
                            (d.centerY - curH / 2).clamp(
                                area.top,
                                area.bottom - curH,
                            ),
                        width = curW,
                        height = curH,
                        restWidth = restW,
                        velocity = velocityX,
                        snap = (SnapDp * d.density).roundToInt(),
                        canDock = !d.expanded,
                        peekThreshold = d.peekThresholdPx,
                        alreadyDocked = d.startSpot.isSideMini,
                        dockedPeekThreshold = d.dockedPeekThresholdPx,
                        velocityY = velocityY,
                        topFlickVelocity = TopFlickVelocityDp * d.density,
                    )
                // 暂停/接管态松手若落在 EdgePeek，直接回落为 SideMini，避免隐藏恢复入口
                val target =
                    if (rawTarget.isEdgePeek && state.focus?.phase?.held == true) {
                        CapsuleSpot.docked(rawTarget.x, rawTarget.y)
                    } else {
                        rawTarget
                    }
                val edgeGive = if (d.peekSide != null) d.peekElasticPx else 0
                clampDragCenter(d.centerX, d.centerY, area, curW, curH, edgeGive, d.clampedCenter)
                val alreadyMorphed = target.isSideMini && morph >= 0.99f
                state.dragPeek = false
                state.dragMorph = null
                land(
                    target,
                    persist = true,
                    immediateDockShrink = alreadyMorphed,
                    anchor =
                        DragAnchor(
                            centerX = d.clampedCenter.x,
                            centerY = d.clampedCenter.y,
                            widthPx = curW,
                            heightPx = curH,
                            expanded = d.expanded,
                        ),
                    velocityX = velocityX,
                    velocityY = velocityY,
                )
            }

            override fun onDragCancel() {
                if (drag == null && state.dragMorph == null) return
                val morph = state.dragMorph
                val waitMorphShrink =
                    !state.windowExpanded &&
                        state.isSideMini &&
                        platformMotionScale() > 0f &&
                        morph != null &&
                        abs(morph - 1f) > 0.01f
                clearTransientMotion(bumpDragReset = false)
                if (waitMorphShrink) {
                    pendingShrink = true
                    morphSettled = false
                    applyWindow()
                    main.postDelayed(
                        shrinkFallback,
                        scaledPlatformDelayMs(DragCancelShrinkFallbackMs),
                    )
                } else {
                    applyWindow()
                }
                syncAutoDock()
            }

            override val dragResetGeneration: Int
                get() = this@OverlayHost.dragResetGeneration

            override fun moveTo(spot: CapsuleSpot) {
                if (drag != null || !state.shown || state.materializing) return
                clearForegroundRetreat()
                state.autoDockBlocked = true
                pendingSpotOnCollapse = null
                clearTransientMotion(cancelAutoDock = true)
                land(spot, persist = true)
            }

            override fun edgePeek() {
                clearForegroundRetreat()
                val side = state.spot.edgeSide
                val y = state.spot.y.takeIf { it > 0f } ?: DefaultPeekY
                collapseOrLand(CapsuleSpot.edgePeek(side, y))
            }

            override fun restoreHome() {
                clearForegroundRetreat()
                collapseOrLand(CapsuleSpot.Home)
            }

            override fun takeOver() {
                val focus = state.focus ?: return
                if (focus.userControlling) return
                haptic(HapticFeedbackConstants.CONFIRM)
                focus.takeOver()
            }

            override fun fullscreen(stage: ComposeRect, frame: VirtualScreen.Frame?) {
                startMaterialize(stage, frame)
            }

            override fun handoffToMain() {
                val focus = state.focus ?: return
                pendingSpotOnCollapse = null
                main.removeCallbacks(autoDock)
                state.inputMode = false
                state.expanded = false
                focus.handoffToMain()
            }

            override fun openInZeta() {
                val focus = state.focus ?: return
                state.expanded = false
                focus.openInZeta()
            }
        }

    private fun clearForegroundRetreat() {
        foregroundRetreatedFromHome = false
        restoreSpotOnRetire = null
    }

    private fun sameRect(rect: Rect?, left: Int, top: Int, right: Int, bottom: Int): Boolean =
        rect != null &&
            rect.left == left &&
            rect.top == top &&
            rect.right == right &&
            rect.bottom == bottom

    private fun collapseOrLand(target: CapsuleSpot) {
        if (!state.shown || state.materializing) return
        state.autoDockBlocked = true
        pendingRevealOnCollapse = false
        clearTransientMotion(cancelAutoDock = true)
        if (state.expanded || state.windowExpanded) {
            pendingSpotOnCollapse = PendingCollapseSpot(target, persist = true)
            state.inputMode = false
            state.expanded = false
            applyWindow()
        } else {
            pendingSpotOnCollapse = null
            land(target, persist = true)
        }
    }

    private fun revealIfPending(): Boolean {
        if (
            !pendingRevealOnCollapse ||
                drag != null ||
                state.expanded ||
                state.windowExpanded ||
                !state.shown ||
                !state.spot.isEdgePeek ||
                state.focus?.phase?.held != true
        ) {
            return false
        }
        pendingRevealOnCollapse = false
        land(CapsuleSpot.docked(state.spot.x, state.spot.y), persist = false)
        return true
    }

    private fun updateDragSize(d: Drag, morph: Float) {
        if (d.expanded) {
            d.curWidthPx = d.startWidthPx
            d.curHeightPx = d.startHeightPx
            return
        }
        val t = morph.coerceIn(0f, 1f)
        val hasScreen = state.focus?.screen != null
        d.curWidthPx = lerp(d.pillWidthPx, dockedWidthPx(d.density, hasScreen), t)
        d.curHeightPx = lerp(d.pillHeightPx, dockedHeightPx(d.density, hasScreen), t)
    }

    private fun sidePadPx(density: Float): Int =
        (CapsuleLayout.SIDE_MARGIN_DP * density).roundToInt()

    private fun padVPx(density: Float): Int =
        (CapsuleLayout.CARD_TOUCH_PAD_TOTAL_V_DP * density).roundToInt()

    private fun windowBleedVPx(density: Float): Int =
        (CapsuleLayout.WINDOW_SHADOW_BLEED_V_DP * density).roundToInt()

    private fun cardTopOffsetPx(density: Float): Int =
        (CapsuleLayout.CARD_TOP_OFFSET_DP * density).roundToInt()

    private fun dockedWidthPx(density: Float, hasScreen: Boolean): Int =
        (CapsuleLayout.dockedWidth(hasScreen) * density).roundToInt()

    private fun dockedHeightPx(density: Float, hasScreen: Boolean): Int =
        (CapsuleLayout.dockedHeight(hasScreen) * density).roundToInt()

    private fun clampDragCenter(
        centerX: Int,
        centerY: Int,
        area: Box,
        curW: Int,
        curH: Int,
        edgeGive: Int,
        out: Point,
    ) {
        out.x = centerX.clamp(area.left + curW / 2 - edgeGive, area.right - curW / 2 + edgeGive)
        out.y = centerY.clamp(area.top + curH / 2, area.bottom - curH / 2)
    }

    private fun dragWindowPosition(
        d: Drag,
        peekSide: Float?,
        winWidth: Int,
        out: Point,
    ): Point {
        val edgeGive = if (peekSide != null) d.peekElasticPx else 0
        clampDragCenter(
            d.centerX,
            d.centerY,
            area(d.density),
            d.curWidthPx,
            d.curHeightPx,
            edgeGive,
            d.clampedCenter,
        )
        val topOffset = if (d.expanded) 0 else d.topOffsetPx
        out.x = d.clampedCenter.x + d.targetPullX - winWidth / 2 - centered(winWidth)
        out.y = d.clampedCenter.y + d.targetPullY - topOffset - d.curHeightPx / 2
        return out
    }

    private fun recenterDragWindow(d: Drag, window: OverlayWindow, peekSide: Float?) {
        val lp = window.params
        val next = dragWindowPosition(d, peekSide, lp.width, d.windowPos)
        if (lp.x != next.x || lp.y != next.y) {
            lp.x = next.x
            lp.y = next.y
            window.update()
            publishBounds()
        }
    }

    private fun Int.clamp(from: Int, to: Int) = coerceIn(from, maxOf(from, to))

    /** 停下正在滑的弹簧动画，位置交还给 [applyWindow]。 */
    private fun finishSettle() {
        val running = settle ?: return
        settle = null
        running.cancel()
    }

    /** 放到 [spot]：经带初速度的物理弹簧滑向目标位；落位完成后立刻收敛窗口尺寸消除透明触摸死区。 */
    private fun land(
        spot: CapsuleSpot,
        persist: Boolean,
        immediateDockShrink: Boolean = false,
        anchor: DragAnchor? = null,
        velocityX: Float = 0f,
        velocityY: Float = 0f,
    ) {
        finishSettle()
        val window = capsule ?: return
        val lp = window.params
        val density = window.context.resources.displayMetrics.density
        val windowBleedV = windowBleedVPx(density)
        val hasScreen = state.focus?.screen != null
        val old = state.spot
        val oldBleedLeftPx = (state.sideMiniBleedLeftDp * density).roundToInt()
        val oldBleedRightPx = (state.sideMiniBleedRightDp * density).roundToInt()
        val oldInnerWidth = (lp.width - oldBleedLeftPx - oldBleedRightPx).coerceAtLeast(0)
        val oldVisualX =
            centered(lp.width) +
                lp.x +
                oldBleedLeftPx +
                ((oldInnerWidth - contentWidthPx).coerceAtLeast(0) * old.x).roundToInt()
        val oldVisualY =
            lp.y +
                ((lp.height - windowBleedV - contentHeightPx).coerceAtLeast(0) * old.y).roundToInt()
        val changed = spot.docked != old.docked || spot.edgePeek != old.edgePeek
        if (!spot.isEdgePeek) pendingRevealOnCollapse = false
        state.spot = spot
        if (persist) {
            service?.let { ZetaRuntime.get(it.application).settings.capsuleSpot = spot.saved() }
        }
        main.removeCallbacks(shrinkFallback)
        pendingShrink = !state.windowExpanded && spot.isSideMini && !immediateDockShrink
        morphSettled = !pendingShrink || !changed
        val keepVisualAnchor = !spot.isEdgePeek && (anchor != null || !old.isEdgePeek)
        val fallbackPos = Point(lp.x, lp.y)
        applyWindow { width, height ->
            landReposition(
                width = width,
                height = height,
                spot = spot,
                density = density,
                hasScreen = hasScreen,
                immediateDockShrink = immediateDockShrink,
                anchor = anchor,
                keepVisualAnchor = keepVisualAnchor,
                fallbackPos = fallbackPos,
                oldVisualX = oldVisualX,
                oldVisualY = oldVisualY,
            )
        }
        val from = Point(lp.x, lp.y)
        val to = place(spot, lp.width, lp.height, density)
        if (changed) haptic(HapticFeedbackConstants.GESTURE_END)
        syncAutoDock()
        if (from == to) {
            if (pendingShrink) {
                main.postDelayed(shrinkFallback, scaledPlatformDelayMs(ShrinkFallbackMs))
            }
            return
        }
        startSettleSpring(
            window = window,
            fromX = from.x,
            fromY = from.y,
            toX = to.x,
            toY = to.y,
            vx = velocityX,
            vy = velocityY,
            spec = LandSpringSpec,
            maxDurationMs = LandSpringMaxMs,
        ) {
            if (pendingShrink) {
                if (morphSettled || platformMotionScale() <= 0f) {
                    shrinkIfReady(force = true)
                } else {
                    main.postDelayed(shrinkFallback, scaledPlatformDelayMs(ShrinkFallbackMs))
                }
            } else {
                applyWindow()
            }
        }
    }

    private fun landReposition(
        width: Int,
        height: Int,
        spot: CapsuleSpot,
        density: Float,
        hasScreen: Boolean,
        immediateDockShrink: Boolean,
        anchor: DragAnchor?,
        keepVisualAnchor: Boolean,
        fallbackPos: Point,
        oldVisualX: Int,
        oldVisualY: Int,
    ): Point {
        if (!keepVisualAnchor) return fallbackPos
        val newBleedLeftPx = (state.sideMiniBleedLeftDp * density).roundToInt()
        val newBleedRightPx = (state.sideMiniBleedRightDp * density).roundToInt()
        val newInnerWidth = (width - newBleedLeftPx - newBleedRightPx).coerceAtLeast(0)
        if (anchor == null) {
            val windowBleedV = windowBleedVPx(density)
            return Point(
                oldVisualX -
                    newBleedLeftPx -
                    ((newInnerWidth - contentWidthPx).coerceAtLeast(0) * spot.x).roundToInt() -
                    centered(width),
                oldVisualY -
                    ((height - windowBleedV - contentHeightPx).coerceAtLeast(0) * spot.y)
                        .roundToInt(),
            )
        }
        if (anchor.expanded) {
            return Point(
                anchor.centerX - width / 2 - centered(width),
                anchor.centerY - height / 2,
            )
        }
        val sidePad = sidePadPx(density)
        val padV = padVPx(density)
        val windowBleedV = windowBleedVPx(density)
        val dockImmediate = spot.isSideMini && immediateDockShrink
        val targetContentW =
            (if (dockImmediate) dockedWidthPx(density, hasScreen) else anchor.widthPx) + sidePad * 2
        val targetContentH =
            (if (dockImmediate) dockedHeightPx(density, hasScreen) else anchor.heightPx) + padV
        val innerRoomX = (newInnerWidth - targetContentW).coerceAtLeast(0)
        val innerRoomY = (height - windowBleedV - targetContentH).coerceAtLeast(0)
        return Point(
            anchor.centerX -
                targetContentW / 2 -
                newBleedLeftPx -
                (innerRoomX * spot.x).roundToInt() -
                centered(width),
            anchor.centerY -
                (targetContentH - padV) / 2 -
                cardTopOffsetPx(density) -
                (innerRoomY * spot.y).roundToInt(),
        )
    }

    private fun CapsuleSpot.saved() = if (this == CapsuleSpot.Home) "" else encode()

    private fun startMaterialize(stage: ComposeRect, frame: VirtualScreen.Frame?) {
        val service = service ?: return
        val focus = state.focus ?: return
        val screen = focus.screen ?: return
        if (state.materializing) return
        clearTransientMotion(cancelAutoDock = true)
        state.materializing = true
        state.expanded = false
        materializeFocus = focus
        applyWindow()
        val displayId = OverlayWindow.mainDisplay(service)
        val display = service.getSystemService(DisplayManager::class.java)?.getDisplay(displayId)
        val corner = OverlayDisplays.cornerRadius(service, displayId)
        // 有的机型 MATCH_PARENT 不含系统栏，按真实尺寸给
        val size =
            Point().also { point ->
                @Suppress("DEPRECATION") display?.getRealSize(point)
            }
        val params =
            OverlayWindow.params(
                    width = WindowManager.LayoutParams.MATCH_PARENT,
                    height = if (size.y > 0) size.y else WindowManager.LayoutParams.MATCH_PARENT,
                    flags =
                        WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE or
                            WindowManager.LayoutParams.FLAG_LAYOUT_NO_LIMITS,
                    gravity = Gravity.TOP or Gravity.START,
                )
                .apply {
                    windowAnimations = 0
                    fitInsetsTypes = 0
                    layoutInDisplayCutoutMode =
                        WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS
                    title = OverlayCaptureRegistry.TITLE_MATERIALIZE
                }
        val window =
            OverlayWindow(service, displayId, params) {
                MaterializeOverlay(
                    screen = screen,
                    initial = frame,
                    from = stage,
                    endCornerPx = corner,
                    onFull = ::handOff,
                    onDone = {
                        main.removeCallbacks(finishMaterializeTask)
                        main.post(finishMaterializeTask)
                    },
                )
            }
        materialize = window
        if (!window.show()) {
            finishMaterialize()
            return
        }
        main.postDelayed(
            materializeTimeout,
            scaledPlatformSafetyTimeoutMs(MaterializeTimeoutMs, minMs = 500L),
        )
    }

    private fun handOff() {
        val focus = materializeFocus ?: return
        materializeFocus = null
        focus.handoffToMain()
    }

    private fun cancelMaterialize() {
        main.removeCallbacks(materializeTimeout)
        main.removeCallbacks(finishMaterializeTask)
        materializeFocus = null
        materialize?.destroy()
        materialize = null
        state.materializing = false
    }

    private fun finishMaterialize() {
        main.removeCallbacks(materializeTimeout)
        if (!state.materializing) return
        handOff()
        materialize?.destroy()
        materialize = null
        state.materializing = false
        applyWindow()
    }

    private fun measureScreen(window: OverlayWindow) {
        val metrics = runCatching {
            window.context.getSystemService(WindowManager::class.java).currentWindowMetrics
        }
            .getOrNull()
        val display = window.context.resources.displayMetrics
        screenWidthPx = metrics?.bounds?.width()?.takeIf { it > 0 } ?: display.widthPixels
        screenHeightPx = metrics?.bounds?.height()?.takeIf { it > 0 } ?: display.heightPixels
        val insets = metrics?.windowInsets
        val bars =
            insets?.getInsetsIgnoringVisibility(
                WindowInsets.Type.navigationBars() or WindowInsets.Type.displayCutout(),
            )
        val displayCutout = insets?.getInsetsIgnoringVisibility(WindowInsets.Type.displayCutout())
        val back = insets?.getInsetsIgnoringVisibility(WindowInsets.Type.systemGestures())
        safe =
            Edges(
                left = bars?.left ?: 0,
                top = statusBarHeight(window, metrics),
                right = bars?.right ?: 0,
                bottom = bars?.bottom ?: 0,
            )
        cutout =
            Edges(
                left = displayCutout?.left ?: 0,
                top = displayCutout?.top ?: 0,
                right = displayCutout?.right ?: 0,
                bottom = displayCutout?.bottom ?: 0,
            )
        gestures = Edges(left = back?.left ?: 0, right = back?.right ?: 0)
        cornerRadiusPx =
            service?.let { svc ->
                OverlayDisplays.cornerRadius(svc, OverlayWindow.mainDisplay(svc)).roundToInt()
            } ?: 0
    }

    private fun statusBarHeight(window: OverlayWindow, metrics: WindowMetrics?): Int {
        val types = WindowInsets.Type.statusBars() or WindowInsets.Type.displayCutout()
        val top = runCatching {
            metrics?.windowInsets?.getInsetsIgnoringVisibility(types)?.top
        }
            .getOrNull()
        return top?.takeIf { it > 0 }
            ?: window.view.rootWindowInsets?.getInsetsIgnoringVisibility(types)?.top
            ?: (28 * window.context.resources.displayMetrics.density).roundToInt()
    }

    private val LandSpringSpec = ZetaMotion.WindowLandSpring
    private val ImeSpringSpec = ZetaMotion.WindowImeSpring

    private const val CollapsedHeightDp = 76f

    /** 键盘弹出来之前，先按它的上沿在屏高的这个位置算。 */
    private const val KEYBOARD_GUESS = 0.56f

    /** 离顶部正中这么近松手就归位。 */
    private const val SnapDp = 24f

    /** 顶部区域向上高速甩动贴边停靠的纵向速度阈值（dp/s）。 */
    private const val TopFlickVelocityDp = 420f

    /** 拖动或甩出屏幕外缘超过该阈值收为贴边半隐光刃耳标；已在 SideMini 时阈值更小便于轻推收起。 */
    private const val PeekPushDp = 36f
    private const val DockedPeekPushDp = 20f
    private const val PeekElasticDp = 10f
    private const val DefaultPeekY = 0.25f

    private const val LandSpringMaxMs = 520L
    private const val ImeSpringMaxMs = 140L
    private const val ShrinkFallbackMs = 240L
    private const val DragCancelShrinkFallbackMs = 400L
    private const val ControlsHeightDp = 124f
    private const val InputHeightDp = 260f
    private const val MaterializeTimeoutMs = 3_000L

    /** 明显长于退场动画（`ZetaMotion.EffectsFast`），动画放慢几倍时也等它放完。 */
    private const val RetireTimeoutMs = 1_000L
}
