package com.dzshzx.zeta.ui.overlay

import android.accessibilityservice.AccessibilityService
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
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.geometry.Rect as ComposeRect
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationFocus
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.phone.OverlayBridge
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.phone.VirtualScreen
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

    /** 退场动画放完：焦点没了就移除窗口。 */
    fun onExitSettled()

    fun setInputMode(enabled: Boolean)

    /** 内容的实际高度（像素），窗口按档位放不下时兜底撑大。 */
    fun reportContentHeight(px: Int)

    /** 窗口的配置变了（转屏、屏幕尺寸变了）：重新量状态栏下沿和屏幕高。 */
    fun onScreenChanged()

    fun takeOver()

    /** “全屏”：[stage] 是画面此刻在屏幕上的位置（像素），[frame] 是此刻的那一帧。 */
    fun fullscreen(stage: ComposeRect, frame: VirtualScreen.Frame?)

    fun openInZeta()
}

/**
 * 顶部状态胶囊的窗口：挂在 Zeta 的无障碍服务上（TYPE_ACCESSIBILITY_OVERLAY）， 不用另要悬浮窗权限。服务连上时 [attach]，断开时 [detach]。
 *
 * 窗口用固定宽度、分档高度，动画只在窗口里面放：WRAP_CONTENT 会让每一帧的尺寸变化都触发整个窗口重新布局（卡顿）， 但窗口里透明的部分也会拦截触摸（包括 Claude
 * 注入的点按），所以只在展开前撑大、收起动画放完再缩回。
 */
object OverlayHost {
    private val main = Handler(Looper.getMainLooper())
    private val state = CapsuleState()
    private var service: AccessibilityService? = null
    private var scope: CoroutineScope? = null

    private var capsule: OverlayWindow? = null
    private var windowExpanded = false
    private var contentHeightPx = 0
    private var screenHeightPx = 0

    private var materialize: OverlayWindow? = null
    private var materializeFocus: OverlayFocus? = null
    private val materializeTimeout = Runnable { finishMaterialize() }
    private val applyLater = Runnable { applyWindow() }

    /**
     * 退场动画的回报不一定有：放大动画已经先让胶囊退过场、或者焦点在同一帧里来了又走时，动画状态没有变化，不会再报一次。窗口的寿命因此由这边定，
     * 到时限还挂着就直接收掉。记下来是为了分辨残留：有这条、或有“移除悬浮窗口失败”那条，说明是窗口没收走；两条都没有而胶囊还在，说明焦点一直没有清掉。
     */
    private val retireOverdue = Runnable {
        DiagLog.warn(DiagTopic.Phone, "胶囊的退场动画没有回报，直接移除窗口（materializing=$retiredMidMaterialize）")
        retireCapsule()
    }

    /** 焦点消失那一刻是不是正在放大：到时限时放大动画多半已经放完，那时再读就看不出来了。 */
    private var retiredMidMaterialize = false

    private var watched: Conversation? = null

    fun attach(service: AccessibilityService) {
        detach()
        this.service = service
        val alerts = ZetaRuntime.get(service.application).platform.alerts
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
                launch { snapshotFlow { state.focus?.screen != null }.collect { applyWindow() } }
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
        materialize?.destroy()
        materialize = null
        materializeFocus = null
        removeCapsule()
        state.focus = null
        state.shown = false
        state.materializing = false
        state.yielded = false
        service = null
    }

    private fun onFocus(next: OverlayFocus?) {
        watch((next as? ConversationFocus)?.conversation)
        if (next == null) {
            if (state.shown) retiredMidMaterialize = state.materializing
            state.shown = false
            state.expanded = false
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
        if (state.focus !== next) state.expanded = false
        state.focus = next
        state.shown = true
        if (capsule == null) createCapsule() else applyWindow()
    }

    private fun watch(conversation: Conversation?) {
        if (conversation === watched) return
        watched?.watchLive(false)
        conversation?.watchLive(true)
        watched = conversation
    }

    /**
     * 胶囊窗口的初始参数。水平方向只靠 Gravity.CENTER_HORIZONTAL 居中、x 始终是 0，不按量出来的像素偏移摆：
     * 不避让任何系统栏和挖孔时，系统摆窗口的范围就是整块屏，所以窗口相对屏幕居中（横屏时导航栏、挖孔在一侧也一样），胶囊再在窗口里居中。
     */
    internal fun capsuleParams(): WindowManager.LayoutParams =
        OverlayWindow.params(1, 1, gravity = Gravity.TOP or Gravity.CENTER_HORIZONTAL).apply {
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
                StatusCapsule(state, controls)
            }
        measureScreen(window)
        window.view.setOnTouchListener(outsideListener)
        window.view.addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ -> publishBounds() }
        capsule = window
        windowExpanded = false
        contentHeightPx = 0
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
        capsule?.destroy()
        capsule = null
        windowExpanded = false
        contentHeightPx = 0
        state.expanded = false
        state.inputMode = false
        OverlayBridge.capsuleBounds = null
    }

    /** 窗口外的触摸（FLAG_WATCH_OUTSIDE_TOUCH，只在展开时开着）：收起。输入补充时点输入法也算窗口外，不收。 */
    private val outsideListener = View.OnTouchListener { _, event ->
        if (event.actionMasked != MotionEvent.ACTION_OUTSIDE) return@OnTouchListener false
        if (state.expanded && !state.inputMode) controls.collapse()
        true
    }

    private fun applyWindow() {
        val window = capsule ?: return
        val lp = window.params
        val density = window.context.resources.displayMetrics.density
        fun px(dp: Int) = (dp * density).roundToInt()
        val screen = state.focus?.screen
        val hasAgentDisplay = screen != null
        if (screen != null) {
            val ratio =
                if (screen.height > 0) screen.width / screen.height.toFloat()
                else CapsuleLayout.DEFAULT_RATIO
            val canvas = CapsuleLayout.stageCanvas(ratio, screenHeightPx / density, lp.y / density)
            if (state.stageCanvas != canvas) state.stageCanvas = canvas
        }
        val widthDp = CapsuleLayout.windowWidth(windowExpanded, hasAgentDisplay).roundToInt()
        val heightDp =
            when {
                !windowExpanded -> CollapsedHeightDp
                state.inputMode -> InputHeightDp
                hasAgentDisplay -> CapsuleLayout.stageWindowHeight(state.stageCanvas).roundToInt()
                else -> ControlsHeightDp
            }
        val width = px(widthDp)
        val height = maxOf(px(heightDp), contentHeightPx + px(ContentMarginDp))
        var flags = lp.flags
        flags = flags.with(WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE, !state.inputMode)
        flags =
            flags.with(
                WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE,
                state.yielded || state.materializing || !state.shown,
            )
        flags = flags.with(WindowManager.LayoutParams.FLAG_WATCH_OUTSIDE_TOUCH, windowExpanded)
        if (lp.width != width || lp.height != height || lp.flags != flags) {
            lp.width = width
            lp.height = height
            lp.flags = flags
            window.update()
        }
        publishBounds()
    }

    private fun Int.with(flag: Int, on: Boolean) = if (on) this or flag else this and flag.inv()

    /**
     * 胶囊窗口在屏上的范围（整个窗口：透明的部分也吞触摸）；没显示、在放大动画里时为 null。 不只给 Claude 的手势让路用：TurnAlerts 看它是不是 null
     * 决定胶囊显示着的那个对话发不发通知、上不上超级岛（胶囊显示着就不发）。
     */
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
                val location = IntArray(2).also(view::getLocationOnScreen)
                Rect(location[0], location[1], location[0] + view.width, location[1] + view.height)
            } else {
                null
            }
    }

    private fun haptic(type: Int) {
        capsule?.view?.performHapticFeedback(type)
    }

    private val controls =
        object : CapsuleControls {
            override fun toggle() {
                if (state.expanded) {
                    collapse()
                    return
                }
                if (!state.shown || state.materializing) return
                windowExpanded = true
                applyWindow()
                state.expanded = true
                haptic(HapticFeedbackConstants.CONTEXT_CLICK)
            }

            override fun collapse() {
                state.expanded = false
            }

            override fun onCollapsedSettled() {
                if (state.expanded || !windowExpanded) return
                windowExpanded = false
                applyWindow()
            }

            override fun onExitSettled() {
                main.post(::retireCapsule)
            }

            override fun setInputMode(enabled: Boolean) {
                if (state.inputMode == enabled) return
                state.inputMode = enabled
                applyWindow()
            }

            override fun reportContentHeight(px: Int) {
                if (contentHeightPx == px) return
                contentHeightPx = px
                main.removeCallbacks(applyLater)
                main.post(applyLater)
            }

            override fun onScreenChanged() {
                val window = capsule ?: return
                val y = window.params.y
                val height = screenHeightPx
                measureScreen(window)
                if (window.params.y == y && screenHeightPx == height) return
                if (window.params.y != y) window.update()
                applyWindow()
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

    private fun startMaterialize(stage: ComposeRect, frame: VirtualScreen.Frame?) {
        val service = service ?: return
        val focus = state.focus ?: return
        val screen = focus.screen ?: return
        if (state.materializing) return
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
        screenHeightPx =
            metrics?.bounds?.height()?.takeIf { it > 0 }
                ?: window.context.resources.displayMetrics.heightPixels
        window.params.y = statusBarHeight(window, metrics)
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

    private const val CollapsedHeightDp = 60
    private const val ControlsHeightDp = 124
    private const val InputHeightDp = 260
    private const val ContentMarginDp = 4
    private const val MaterializeTimeoutMs = 3_000L

    /** 比退场动画（160 毫秒）长得多：动画放慢几倍时也等它放完。 */
    private const val RetireTimeoutMs = 1_000L
}
