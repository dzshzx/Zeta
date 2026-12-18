package com.dzshzx.zeta.ui.overlay

import android.accessibilityservice.AccessibilityService
import android.animation.Animator
import android.animation.AnimatorListenerAdapter
import android.animation.ValueAnimator
import android.graphics.Point
import android.graphics.Rect
import android.hardware.display.DisplayManager
import android.os.Handler
import android.os.Looper
import android.view.Gravity
import android.view.HapticFeedbackConstants
import android.view.MotionEvent
import android.view.View
import android.view.WindowInsets
import android.view.WindowManager
import android.view.WindowMetrics
import android.view.animation.PathInterpolator
import androidx.compose.foundation.layout.Box as LayoutBox
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.BiasAlignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Rect as ComposeRect
import androidx.compose.ui.unit.dp
import androidx.compose.ui.util.lerp
import androidx.core.animation.doOnEnd
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationFocus
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.phone.Box
import com.dzshzx.zeta.phone.OverlayBridge
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import kotlin.math.roundToInt
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.launch

@Stable
internal class CapsuleState {
    var focus by mutableStateOf<OverlayFocus?>(null)

    /** 要不要显示（焦点没了时为 false，放退场动画）。 */
    var shown by mutableStateOf(false)
    var expanded by mutableStateOf(false)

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

    /** 按住标题拖动：[dx]、[dy] 是从按下算起在屏幕上走了多少像素。 */
    fun onDragStart()

    fun onDrag(dx: Float, dy: Float)

    /** 松手，[velocityX] 是这时横向的速度（像素每秒）。 */
    fun onDragEnd(velocityX: Float)

    /** 直接放到 [spot]（读屏的动作用）。 */
    fun moveTo(spot: CapsuleSpot)

    /** 展开控制面板内「贴边收起」：收起为贴物理屏边的半隐光刃耳标。 */
    fun edgePeek()

    /** 窗口的配置变了（转屏、屏幕尺寸变了）：重新量状态栏下沿和屏幕高。 */
    fun onScreenChanged()

    fun takeOver()

    /** “全屏”：[stage] 是画面此刻在屏幕上的位置（像素），[frame] 是此刻的那一帧。 */
    fun fullscreen(stage: ComposeRect, frame: VirtualScreen.Frame?)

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
    private var windowExpanded by mutableStateOf(false)
    private var contentHeightPx = 0
    private var contentWidthPx = 0
    private var screenWidthPx = 0
    private var screenHeightPx = 0
    private var safe = Edges()
    private var gestures = Edges()
    private var edgePeekExclusion: Rect? = null

    /** 拖动开始时的胶囊中心、原始形态及标称顶中胶囊尺寸。 */
    private class Drag(
        val startCenterX: Int,
        val startCenterY: Int,
        val startSpot: CapsuleSpot,
        val pillWidthPx: Int,
        val pillHeightPx: Int,
        val startWidthPx: Int,
        val startHeightPx: Int,
        val expanded: Boolean,
    ) {
        var centerX = startCenterX
        var centerY = startCenterY
        var morph = 0f
        var peekSide: Float? = null
    }

    private class DragAnchor(
        val centerX: Int,
        val centerY: Int,
        val widthPx: Int,
        val heightPx: Int,
        val expanded: Boolean,
    )

    private var drag: Drag? = null
    private var settle: ValueAnimator? = null

    private enum class WindowForm {
        Normal,
        SideMini,
        EdgePeek,
    }

    /** 窗口当前的紧凑形态；展开、拖动或流变前先切回 [WindowForm.Normal]，落位完成后立刻收紧。 */
    private var windowForm = WindowForm.Normal
    private var pendingShrink = false
    private var appliedExclusion: List<Rect>? = null
    private val shrinkFallback = Runnable { shrinkIfReady(force = true) }

    private val autoDock = Runnable {
        if (!shouldAutoDock()) return@Runnable
        land(CapsuleSpot.docked(1f, CapsuleLayout.AUTO_DOCK_Y), persist = false)
    }

    private var materialize: OverlayWindow? = null
    private var materializeFocus: OverlayFocus? = null
    private val materializeTimeout = Runnable { finishMaterialize() }
    private val applyLater = Runnable { applyWindow() }

    /** 退场动画的回报不一定有：放大动画已经先让胶囊退过场、或者焦点在同一帧里来了又走时，动画状态没有变化，不会再报一次。窗口的寿命因此由这边定， 到时限还挂着就直接收掉。 */
    private val retireOverdue = Runnable {
        DiagLog.warn(DiagTopic.Phone, "胶囊的退场动画没有回报，直接移除窗口（materializing=$retiredMidMaterialize）")
        retireCapsule()
    }

    private var retiredMidMaterialize = false
    private var watched: Conversation? = null

    fun attach(service: AccessibilityService) {
        detach()
        this.service = service
        val runtime = ZetaRuntime.get(service.application)
        val alerts = runtime.platform.alerts
        state.spot = CapsuleSpot.decode(runtime.settings.capsuleSpot)
        state.autoDockBlocked = false
        scope =
            MainScope().apply {
                launch {
                    combine(snapshotFlow { alerts.overlayFocus }, ScreenLock.locked) { focus, _ ->
                            focus.takeUnless {
                                ScreenLock.hides(OverlayWindow.mainDisplay(service))
                            }
                        }
                        .collect(::onFocus)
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
                            if (
                                held &&
                                    !lastHeld &&
                                    state.shown &&
                                    state.spot.isEdgePeek &&
                                    !state.expanded &&
                                    drag == null
                            ) {
                                land(
                                    CapsuleSpot.docked(state.spot.x, state.spot.y),
                                    persist = false,
                                )
                            }
                            lastHeld = held
                        }
                }
                launch { OverlayBridge.imeTop.collect { if (drag == null) applyWindow() } }
                launch {
                    // SideMini 与 EdgePeek 都视为已停靠收起，放行超级岛与完成通知
                    snapshotFlow { state.shown && state.compact }
                        .collect { docked ->
                            OverlayBridge.capsuleDocked = docked
                            alerts.activityChanged()
                        }
                }
                launch {
                    OverlayBridge.yielded.collect { yielded ->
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
        main.removeCallbacks(applyLater)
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
        service = null
    }

    internal fun onFocusForTest(next: OverlayFocus?) = onFocus(next)

    private fun onFocus(next: OverlayFocus?) {
        watch((next as? ConversationFocus)?.conversation)
        if (next == null) {
            if (state.shown) retiredMidMaterialize = state.materializing
            finishSettle()
            drag = null
            state.dragMorph = null
            state.dragPeek = false
            pendingShrink = false
            main.removeCallbacks(shrinkFallback)
            state.shown = false
            state.expanded = false
            state.autoDockBlocked = false
            main.removeCallbacks(autoDock)
            val lockedOut = ScreenLock.hides(service)
            if (lockedOut) cancelMaterialize()
            if (capsule?.isAttached != true || lockedOut) {
                retireCapsule()
            } else {
                applyWindow()
                main.removeCallbacks(retireOverdue)
                main.postDelayed(retireOverdue, RetireTimeoutMs)
            }
            return
        }
        main.removeCallbacks(retireOverdue)
        val switched = state.focus !== next
        if (switched) {
            finishSettle()
            drag = null
            state.dragMorph = null
            state.dragPeek = false
            pendingShrink = false
            main.removeCallbacks(shrinkFallback)
            state.expanded = false
            state.autoDockBlocked = false
            state.homePillWidthDp = 0f
            state.homePillHeightDp = 0f
        }
        state.focus = next
        state.shown = true
        if (switched && next.phase.held && state.spot.isEdgePeek) {
            state.spot = CapsuleSpot.docked(state.spot.x, state.spot.y)
        }
        if (switched) {
            windowForm = currentWindowForm()
        }
        if (capsule == null) createCapsule() else applyWindow()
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
                title = "ZetaCapsule"
            }

    private fun createCapsule() {
        val service = service ?: return
        val params = capsuleParams()
        val window =
            OverlayWindow(service, OverlayWindow.mainDisplay(service), params) {
                val edgePeek = state.isEdgePeek && !state.dragging && !windowExpanded
                // 折叠态拖拽切为顶部对齐以匹配 cardTopOffsetPx；展开态按整体窗口平移，保留原竖向对齐避免起拖跳变
                val fall =
                    if (state.dragging && !state.expanded) Alignment.Top
                    else BiasAlignment.Vertical(state.spot.y * 2 - 1)
                val pad =
                    if (edgePeek) Modifier
                    else
                        Modifier.padding(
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
        windowExpanded = false
        windowForm = currentWindowForm()
        pendingShrink = false
        contentHeightPx = 0
        contentWidthPx = 0
        edgePeekExclusion = null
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
        main.removeCallbacks(shrinkFallback)
        main.removeCallbacks(autoDock)
        pendingShrink = false
        drag = null
        state.dragMorph = null
        state.dragPeek = false
        finishSettle()
        edgePeekExclusion = null
        appliedExclusion = null
        capsule?.destroy()
        capsule = null
        windowExpanded = false
        windowForm = WindowForm.Normal
        contentHeightPx = 0
        contentWidthPx = 0
        state.expanded = false
        state.inputMode = false
        state.homePillWidthDp = 0f
        state.homePillHeightDp = 0f
        OverlayBridge.capsuleBounds = null
    }

    /** 窗口外的触摸（FLAG_WATCH_OUTSIDE_TOUCH，只在展开时开着）：收起。输入补充时点输入法也算窗口外，不收。 */
    private val outsideListener = View.OnTouchListener { _, event ->
        if (event.actionMasked != MotionEvent.ACTION_OUTSIDE) return@OnTouchListener false
        if (state.expanded && !state.inputMode) controls.collapse()
        true
    }

    /** 胶囊能放的范围。补充输入刚打开、键盘还没弹出来时，先当键盘占了下面四成多，免得弹出来再挪一次。 */
    private fun area(density: Float): Box {
        val typing = if (state.inputMode) (screenHeightPx * KEYBOARD_GUESS).roundToInt() else null
        return CapsulePlacement.area(
            width = screenWidthPx,
            height = screenHeightPx,
            safe = safe,
            gestures = gestures,
            sideMargin = (CapsuleLayout.SIDE_MARGIN_DP * density).roundToInt(),
            imeTop = OverlayBridge.imeTop.value ?: typing,
        )
    }

    /** 宽 [width]、高 [height] 的窗口在 [spot] 处的位置，按 [WindowManager.LayoutParams] 的 x（相对居中）、y。 */
    private fun place(spot: CapsuleSpot, width: Int, height: Int, density: Float): Point {
        val area = area(density)
        val y = CapsulePlacement.start(area.top, area.bottom, height, spot.y)
        val x =
            when {
                !windowExpanded && spot.isEdgePeek ->
                    edgePeekWindowX(screenWidthPx, width, spot.x < 0.5f)
                spot.x == CapsuleSpot.Home.x -> 0
                else ->
                    CapsulePlacement.start(area.left, area.right, width, spot.x) - centered(width)
            }
        return Point(x, y)
    }

    internal fun edgePeekWindowX(screenWidth: Int, width: Int, leftEdge: Boolean): Int {
        val centerOffset = (screenWidth - width) / 2
        return if (leftEdge) -centerOffset else screenWidth - width - centerOffset
    }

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

    private fun currentWindowForm(): WindowForm =
        when {
            state.isEdgePeek -> WindowForm.EdgePeek
            state.isSideMini -> WindowForm.SideMini
            else -> WindowForm.Normal
        }

    private fun shrinkIfReady(force: Boolean = false) {
        if (!pendingShrink) return
        if (!force && (drag != null || settle != null || windowExpanded)) return
        pendingShrink = false
        main.removeCallbacks(shrinkFallback)
        windowForm = currentWindowForm()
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
        val windowBleedV =
            px(
                CapsuleLayout.WINDOW_SHADOW_BLEED_TOP_DP +
                    CapsuleLayout.WINDOW_SHADOW_BLEED_BOTTOM_DP,
            )
        val compactForm = if (!windowExpanded) windowForm else WindowForm.Normal
        val widthDp =
            when {
                compactForm == WindowForm.EdgePeek -> CapsuleLayout.edgePeekWindowWidth()
                compactForm == WindowForm.SideMini ->
                    CapsuleLayout.dockedWindowWidth(hasAgentDisplay)
                state.dragging && !windowExpanded ->
                    maxOf(
                        CapsuleLayout.windowWidth(false, hasAgentDisplay),
                        CapsuleLayout.dockedWindowWidth(hasAgentDisplay),
                    )
                else -> CapsuleLayout.windowWidth(windowExpanded, hasAgentDisplay)
            }
        val heightDp =
            when {
                compactForm == WindowForm.EdgePeek -> CapsuleLayout.edgePeekWindowHeight()
                compactForm == WindowForm.SideMini ->
                    CapsuleLayout.dockedWindowHeight(hasAgentDisplay)
                state.dragging && !windowExpanded ->
                    maxOf(
                        CollapsedHeightDp,
                        CapsuleLayout.dockedWindowHeight(hasAgentDisplay),
                    )
                !windowExpanded -> CollapsedHeightDp
                state.inputMode -> InputHeightDp
                hasAgentDisplay -> CapsuleLayout.stageWindowHeight(state.stageCanvas)
                else -> ControlsHeightDp
            }
        val width = px(widthDp)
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
        flags = flags.with(WindowManager.LayoutParams.FLAG_WATCH_OUTSIDE_TOUCH, windowExpanded)
        // 拖着、正滑向停靠处时位置归它们管
        val at =
            when {
                reposition != null -> reposition(width, height)
                drag != null || settle != null -> Point(lp.x, lp.y)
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

    /** 胶囊窗口在屏上的范围（整个窗口：透明的部分也吞触摸）；没显示、在放大动画里时为 null。 */
    private fun publishBounds() {
        val view = capsule?.view
        OverlayBridge.capsuleBounds =
            if (
                view != null &&
                    view.isAttachedToWindow &&
                    view.width > 0 &&
                    state.shown &&
                    !state.materializing
            ) {
                val lp = capsule!!.params
                val left = centered(lp.width) + lp.x
                Rect(left, lp.y, left + lp.width, lp.y + lp.height)
            } else {
                null
            }
    }

    private fun updateGestureExclusion() {
        val view = capsule?.view ?: return
        val rects =
            if (state.shown && state.isEdgePeek && !state.dragging && !state.materializing) {
                edgePeekExclusion?.takeIf { !it.isEmpty }?.let(::listOf).orEmpty()
            } else {
                emptyList()
            }
        if (appliedExclusion == rects) return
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
        val dp = state.homePillHeightDp.takeIf { it > 0f } ?: CollapsedMinHeightDp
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
                main.removeCallbacks(shrinkFallback)
                main.removeCallbacks(autoDock)
                pendingShrink = false
                finishSettle()
                drag = null
                state.dragMorph = null
                state.dragPeek = false
                windowExpanded = true
                windowForm = WindowForm.Normal
                state.expanded = true
                applyWindow()
                haptic(HapticFeedbackConstants.CONTEXT_CLICK)
            }

            override fun collapse() {
                state.expanded = false
                syncAutoDock()
            }

            override fun onCollapsedSettled() {
                if (state.expanded || !windowExpanded) return
                windowExpanded = false
                windowForm = currentWindowForm()
                applyWindow()
                syncAutoDock()
            }

            override fun onMorphSettled() {
                shrinkIfReady()
            }

            override fun onExitSettled() {
                main.post(::retireCapsule)
            }

            override fun setInputMode(enabled: Boolean) {
                if (state.inputMode == enabled) return
                state.inputMode = enabled
                applyWindow()
            }

            override fun reportContentSize(width: Int, height: Int) {
                contentWidthPx = width
                if (contentHeightPx == height) return
                contentHeightPx = height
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
                val rect = Rect(left, top, right, bottom)
                if (edgePeekExclusion == rect) return
                edgePeekExclusion = rect
                updateGestureExclusion()
            }

            override fun onScreenChanged() {
                val window = capsule ?: return
                finishSettle()
                drag = null
                state.dragMorph = null
                state.dragPeek = false
                pendingShrink = false
                main.removeCallbacks(shrinkFallback)
                windowForm = currentWindowForm()
                measureScreen(window)
                applyWindow()
                syncAutoDock()
            }

            override fun onDragStart() {
                val window = capsule ?: return
                val lp = window.params
                if (!state.shown || state.materializing || state.inputMode) return
                val density = window.context.resources.displayMetrics.density
                val hasScreen = state.focus?.screen != null
                finishSettle()
                main.removeCallbacks(shrinkFallback)
                main.removeCallbacks(autoDock)
                pendingShrink = false
                state.autoDockBlocked = true

                val winLeft = centered(lp.width) + lp.x
                val isExpanded = state.expanded
                val sidePad = (CapsuleLayout.SIDE_MARGIN_DP * density).roundToInt()
                val padV = (CapsuleLayout.CARD_TOUCH_PAD_V_DP * 2 * density).roundToInt()
                val windowBleedV =
                    ((CapsuleLayout.WINDOW_SHADOW_BLEED_TOP_DP +
                            CapsuleLayout.WINDOW_SHADOW_BLEED_BOTTOM_DP) * density)
                        .roundToInt()
                val curW =
                    when {
                        isExpanded -> lp.width.coerceAtLeast(1)
                        state.isEdgePeek ->
                            (CapsuleLayout.EDGE_PEEK_WIDTH_DP * density).roundToInt()
                        state.isSideMini ->
                            (CapsuleLayout.dockedWidth(hasScreen) * density).roundToInt()
                        contentWidthPx > 0 -> (contentWidthPx - sidePad * 2).coerceAtLeast(1)
                        else -> nominalPillWidthPx(density, hasScreen)
                    }
                val curH =
                    when {
                        isExpanded -> lp.height.coerceAtLeast(1)
                        state.isEdgePeek ->
                            (CapsuleLayout.EDGE_PEEK_HEIGHT_DP * density).roundToInt()
                        state.isSideMini ->
                            (CapsuleLayout.dockedHeight(hasScreen) * density).roundToInt()
                        contentHeightPx > 0 -> (contentHeightPx - padV).coerceAtLeast(1)
                        else -> nominalPillHeightPx(density)
                    }
                val startCenterX =
                    when {
                        isExpanded -> winLeft + lp.width / 2
                        state.isEdgePeek ->
                            if (state.spot.x < 0.5f) winLeft + curW / 2
                            else winLeft + lp.width - curW / 2
                        else -> {
                            val innerRoom = (lp.width - curW - sidePad * 2).coerceAtLeast(0)
                            winLeft + sidePad + (innerRoom * state.spot.x).roundToInt() + curW / 2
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
                            lp.y + cardTopOffsetPx(density) + verticalSlack + curH / 2
                        }
                    }
                val initialMorph =
                    when {
                        isExpanded -> 0f
                        state.spot.docked -> 1f
                        else -> 0f
                    }
                val d =
                    Drag(
                        startCenterX = startCenterX,
                        startCenterY = startCenterY,
                        startSpot = state.spot,
                        pillWidthPx = nominalPillWidthPx(density, hasScreen),
                        pillHeightPx = nominalPillHeightPx(density),
                        startWidthPx = lp.width.coerceAtLeast(1),
                        startHeightPx = lp.height.coerceAtLeast(1),
                        expanded = isExpanded,
                    )
                d.morph = initialMorph
                drag = d
                state.dragMorph = initialMorph
                state.dragPeek = false
                state.dragEdgeSide = if (startCenterX < screenWidthPx / 2) 0f else 1f
                windowForm = WindowForm.Normal
                val area = area(density)
                val size = dragSize(d, density, hasScreen, initialMorph)
                applyWindow { w, _ ->
                    dragWindowPosition(
                        d,
                        density,
                        area,
                        size.x,
                        size.y,
                        peekSide = null,
                        winWidth = w,
                    )
                }
                haptic(HapticFeedbackConstants.GESTURE_START)
            }

            override fun onDrag(dx: Float, dy: Float) {
                val d = drag ?: return
                val window = capsule ?: return
                val density = window.context.resources.displayMetrics.density
                val hasScreen = state.focus?.screen != null
                val area = area(density)
                d.centerX = d.startCenterX + dx.roundToInt()
                d.centerY = d.startCenterY + dy.roundToInt()
                val homeCenterX = area.left + (area.right - area.left) / 2f
                val homeCenterY = area.top + cardTopOffsetPx(density) + d.pillHeightPx / 2f
                val morph =
                    if (d.expanded) 0f
                    else
                        CapsulePlacement.morphProgress(
                            distance =
                                CapsulePlacement.distance(
                                    d.centerX.toFloat(),
                                    d.centerY.toFloat(),
                                    homeCenterX,
                                    homeCenterY,
                                ),
                            start = CapsuleLayout.MORPH_START_DP * density,
                            end = CapsuleLayout.MORPH_END_DP * density,
                        )
                d.morph = morph
                state.dragMorph = morph
                val size = dragSize(d, density, hasScreen, morph)
                val peekSide =
                    if (d.expanded) null
                    else
                        CapsulePlacement.peekPreviewSide(
                            area = area,
                            left = d.centerX - size.x / 2,
                            width = size.x,
                            velocity = 0f,
                            peekThreshold = (PeekPushDp * density).roundToInt(),
                            alreadyDocked = d.startSpot.isSideMini,
                            dockedPeekThreshold = (DockedPeekPushDp * density).roundToInt(),
                        )
                if (peekSide != d.peekSide) {
                    d.peekSide = peekSide
                    if (peekSide != null) haptic(HapticFeedbackConstants.CLOCK_TICK)
                }
                state.dragPeek = peekSide != null
                state.dragEdgeSide = peekSide ?: (if (d.centerX < homeCenterX) 0f else 1f)
                recenterDragWindow(d, window, density, area, size.x, size.y, peekSide)
            }

            override fun onDragEnd(velocityX: Float) {
                val d = drag ?: return
                drag = null
                val window = capsule ?: return
                val density = window.context.resources.displayMetrics.density
                val hasScreen = state.focus?.screen != null
                val area = area(density)
                val size = dragSize(d, density, hasScreen, d.morph)
                val curW = size.x
                val curH = size.y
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
                        snap = (SnapDp * density).roundToInt(),
                        canDock = !d.expanded,
                        peekThreshold = (PeekPushDp * density).roundToInt(),
                        alreadyDocked = d.startSpot.isSideMini,
                        dockedPeekThreshold = (DockedPeekPushDp * density).roundToInt(),
                    )
                // 暂停/接管态松手若落在 EdgePeek，直接回落为 SideMini，避免隐藏恢复入口
                val target =
                    if (rawTarget.isEdgePeek && state.focus?.phase?.held == true) {
                        CapsuleSpot.docked(rawTarget.x, rawTarget.y)
                    } else {
                        rawTarget
                    }
                val edgeGive = if (d.peekSide != null) (PeekElasticDp * density).roundToInt() else 0
                val anchorCenterX =
                    d.centerX.clamp(
                        area.left + curW / 2 - edgeGive,
                        area.right - curW / 2 + edgeGive,
                    )
                val anchorCenterY = d.centerY.clamp(area.top + curH / 2, area.bottom - curH / 2)
                val alreadyMorphed = target.isSideMini && d.morph >= 0.99f
                state.dragPeek = false
                state.dragMorph = null
                land(
                    target,
                    persist = true,
                    immediateDockShrink = alreadyMorphed,
                    anchor =
                        DragAnchor(
                            centerX = anchorCenterX,
                            centerY = anchorCenterY,
                            widthPx = curW,
                            heightPx = curH,
                            expanded = d.expanded,
                        ),
                )
            }

            override fun moveTo(spot: CapsuleSpot) {
                if (drag != null || !state.shown || state.materializing) return
                state.autoDockBlocked = true
                main.removeCallbacks(autoDock)
                finishSettle()
                land(spot, persist = true)
            }

            override fun edgePeek() {
                if (!state.shown || state.materializing) return
                state.autoDockBlocked = true
                main.removeCallbacks(autoDock)
                finishSettle()
                val side = if (state.spot.x < 0.5f) 0f else 1f
                val y = state.spot.y.takeIf { it > 0f } ?: DefaultPeekY
                windowExpanded = false
                state.expanded = false
                land(CapsuleSpot.edgePeek(side, y), persist = true)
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

            override fun openInZeta() {
                val focus = state.focus ?: return
                state.expanded = false
                focus.openInZeta()
            }
        }

    private fun dragSize(
        d: Drag,
        density: Float,
        hasScreen: Boolean,
        morph: Float,
    ): Point {
        if (d.expanded) return Point(d.startWidthPx, d.startHeightPx)
        val t = morph.coerceIn(0f, 1f)
        return Point(
            lerp(
                d.pillWidthPx,
                (CapsuleLayout.dockedWidth(hasScreen) * density).roundToInt(),
                t,
            ),
            lerp(
                d.pillHeightPx,
                (CapsuleLayout.dockedHeight(hasScreen) * density).roundToInt(),
                t,
            ),
        )
    }

    private fun cardTopOffsetPx(density: Float): Int =
        ((CapsuleLayout.WINDOW_SHADOW_BLEED_TOP_DP + CapsuleLayout.CARD_TOUCH_PAD_V_DP) * density)
            .roundToInt()

    private fun dragWindowPosition(
        d: Drag,
        density: Float,
        area: Box,
        curW: Int,
        curH: Int,
        peekSide: Float?,
        winWidth: Int,
    ): Point {
        val edgeGive = if (peekSide != null) (PeekElasticDp * density).roundToInt() else 0
        val minCenterX = area.left + curW / 2 - edgeGive
        val maxCenterX = area.right - curW / 2 + edgeGive
        val minCenterY = area.top + curH / 2
        val maxCenterY = area.bottom - curH / 2
        val clampedX = d.centerX.clamp(minCenterX, maxCenterX)
        val clampedY = d.centerY.clamp(minCenterY, maxCenterY)
        val topOffset = if (d.expanded) 0 else cardTopOffsetPx(density)
        return Point(
            clampedX - winWidth / 2 - centered(winWidth),
            clampedY - topOffset - curH / 2,
        )
    }

    private fun recenterDragWindow(
        d: Drag,
        window: OverlayWindow,
        density: Float,
        area: Box,
        curW: Int,
        curH: Int,
        peekSide: Float?,
    ) {
        val lp = window.params
        val next = dragWindowPosition(d, density, area, curW, curH, peekSide, lp.width)
        if (lp.x != next.x || lp.y != next.y) {
            lp.x = next.x
            lp.y = next.y
            window.update()
            publishBounds()
        }
    }

    private fun Int.clamp(from: Int, to: Int) = coerceIn(from, maxOf(from, to))

    /** 停下正在滑的动画，位置交还给 [applyWindow]。 */
    private fun finishSettle() {
        val running = settle ?: return
        settle = null
        running.removeAllListeners()
        running.removeAllUpdateListeners()
        running.cancel()
    }

    /** 放到 [spot]：平滑滑向目标位；落位完成后立刻收敛窗口尺寸消除透明触摸死区。 */
    private fun land(
        spot: CapsuleSpot,
        persist: Boolean,
        immediateDockShrink: Boolean = false,
        anchor: DragAnchor? = null,
    ) {
        finishSettle()
        val window = capsule ?: return
        val lp = window.params
        val density = window.context.resources.displayMetrics.density
        val hasScreen = state.focus?.screen != null
        val old = state.spot
        val oldVisualX =
            centered(lp.width) +
                lp.x +
                ((lp.width - contentWidthPx).coerceAtLeast(0) * old.x).roundToInt()
        val oldVisualY =
            lp.y + ((lp.height - contentHeightPx).coerceAtLeast(0) * old.y).roundToInt()
        val changed = spot.docked != old.docked || spot.edgePeek != old.edgePeek
        state.spot = spot
        if (persist) {
            service?.let { ZetaRuntime.get(it.application).settings.capsuleSpot = spot.saved() }
        }
        main.removeCallbacks(shrinkFallback)
        if (spot.isEdgePeek && !windowExpanded) {
            pendingShrink = false
            windowForm = WindowForm.EdgePeek
        } else if (spot.isSideMini && immediateDockShrink && !windowExpanded) {
            pendingShrink = false
            windowForm = WindowForm.SideMini
        } else {
            windowForm = WindowForm.Normal
            pendingShrink = spot.isSideMini && !windowExpanded
        }
        val keepVisualAnchor = !spot.isEdgePeek && (anchor != null || !old.isEdgePeek)
        applyWindow(
            reposition =
                if (keepVisualAnchor) {
                    { width, height ->
                        if (anchor != null) {
                            if (anchor.expanded) {
                                Point(
                                    anchor.centerX - width / 2 - centered(width),
                                    anchor.centerY - height / 2,
                                )
                            } else {
                                val sidePad = (CapsuleLayout.SIDE_MARGIN_DP * density).roundToInt()
                                val padV =
                                    (CapsuleLayout.CARD_TOUCH_PAD_V_DP * 2 * density).roundToInt()
                                val windowBleedV =
                                    ((CapsuleLayout.WINDOW_SHADOW_BLEED_TOP_DP +
                                            CapsuleLayout.WINDOW_SHADOW_BLEED_BOTTOM_DP) * density)
                                        .roundToInt()
                                val targetContentW =
                                    if (spot.isSideMini && immediateDockShrink) {
                                        (CapsuleLayout.dockedWidth(hasScreen) * density)
                                            .roundToInt() + sidePad * 2
                                    } else {
                                        anchor.widthPx + sidePad * 2
                                    }
                                val targetContentH =
                                    if (spot.isSideMini && immediateDockShrink) {
                                        (CapsuleLayout.dockedHeight(hasScreen) * density)
                                            .roundToInt() + padV
                                    } else {
                                        anchor.heightPx + padV
                                    }
                                val innerRoomX = (width - targetContentW).coerceAtLeast(0)
                                val innerRoomY =
                                    (height - windowBleedV - targetContentH).coerceAtLeast(0)
                                Point(
                                    anchor.centerX -
                                        targetContentW / 2 -
                                        (innerRoomX * spot.x).roundToInt() -
                                        centered(width),
                                    anchor.centerY -
                                        (targetContentH - padV) / 2 -
                                        cardTopOffsetPx(density) -
                                        (innerRoomY * spot.y).roundToInt(),
                                )
                            }
                        } else {
                            Point(
                                oldVisualX -
                                    ((width - contentWidthPx).coerceAtLeast(0) * spot.x)
                                        .roundToInt() -
                                    centered(width),
                                oldVisualY -
                                    ((height - contentHeightPx).coerceAtLeast(0) * spot.y)
                                        .roundToInt(),
                            )
                        }
                    }
                } else {
                    { _, _ -> Point(lp.x, lp.y) }
                },
        )
        val from = Point(lp.x, lp.y)
        val to = place(spot, lp.width, lp.height, density)
        if (changed) haptic(HapticFeedbackConstants.GESTURE_END)
        syncAutoDock()
        if (from == to) {
            if (pendingShrink) main.postDelayed(shrinkFallback, ShrinkFallbackMs)
            return
        }
        settle =
            ValueAnimator.ofFloat(0f, 1f).apply {
                duration = SettleMs
                interpolator = PathInterpolator(0.2f, 0f, 0f, 1f)
                var cancelled = false
                addListener(
                    object : AnimatorListenerAdapter() {
                        override fun onAnimationCancel(animation: Animator) {
                            cancelled = true
                        }
                    },
                )
                addUpdateListener {
                    if (cancelled || settle !== this) return@addUpdateListener
                    val t = it.animatedValue as Float
                    lp.x = from.x + ((to.x - from.x) * t).roundToInt()
                    lp.y = from.y + ((to.y - from.y) * t).roundToInt()
                    window.update()
                }
                doOnEnd {
                    if (cancelled || settle !== this) return@doOnEnd
                    settle = null
                    if (pendingShrink) shrinkIfReady(force = true) else applyWindow()
                }
                start()
            }
    }

    private fun CapsuleSpot.saved() = if (this == CapsuleSpot.Home) "" else encode()

    private fun startMaterialize(stage: ComposeRect, frame: VirtualScreen.Frame?) {
        val service = service ?: return
        val focus = state.focus ?: return
        val screen = focus.screen ?: return
        if (state.materializing) return
        state.materializing = true
        state.expanded = false
        main.removeCallbacks(autoDock)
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
                }
        val window =
            OverlayWindow(service, displayId, params) {
                MaterializeOverlay(
                    screen = screen,
                    initial = frame,
                    from = stage,
                    endCornerPx = corner,
                    onFull = ::handOff,
                    onDone = { main.post(::finishMaterialize) },
                )
            }
        materialize = window
        if (!window.show()) {
            finishMaterialize()
            return
        }
        main.postDelayed(materializeTimeout, MaterializeTimeoutMs)
    }

    private fun handOff() {
        val focus = materializeFocus ?: return
        materializeFocus = null
        focus.handoffToMain()
    }

    private fun cancelMaterialize() {
        main.removeCallbacks(materializeTimeout)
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
        val back = insets?.getInsetsIgnoringVisibility(WindowInsets.Type.systemGestures())
        safe =
            Edges(
                left = bars?.left ?: 0,
                top = statusBarHeight(window, metrics),
                right = bars?.right ?: 0,
                bottom = bars?.bottom ?: 0,
            )
        gestures = Edges(left = back?.left ?: 0, right = back?.right ?: 0)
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

    private const val CollapsedHeightDp = 76f
    private const val CollapsedMinHeightDp = 36f

    /** 键盘弹出来之前，先按它的上沿在屏高的这个位置算。 */
    private const val KEYBOARD_GUESS = 0.56f

    /** 离顶部正中这么近松手就归位。 */
    private const val SnapDp = 24f

    /** 拖动或甩出屏幕外缘超过该阈值收为贴边半隐光刃耳标；已在 SideMini 时阈值更小便于轻推收起。 */
    private const val PeekPushDp = 36f
    private const val DockedPeekPushDp = 20f
    private const val PeekElasticDp = 10f
    private const val DefaultPeekY = 0.25f

    private const val SettleMs = 200L
    private const val ShrinkFallbackMs = 240L
    private const val ControlsHeightDp = 124f
    private const val InputHeightDp = 260f
    private const val MaterializeTimeoutMs = 3_000L

    /** 比退场动画（160 毫秒）长得多：动画放慢几倍时也等它放完。 */
    private const val RetireTimeoutMs = 1_000L
}
