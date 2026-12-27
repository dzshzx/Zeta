package com.dzshzx.zeta.ui.overlay

import android.accessibilityservice.AccessibilityService
import android.content.ComponentCallbacks
import android.content.res.Configuration
import android.os.Handler
import android.os.Looper
import android.view.Gravity
import android.view.WindowInsets
import android.view.WindowManager
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.PlatformCoordinator
import com.dzshzx.zeta.core.ScreenLock
import com.dzshzx.zeta.core.TurnAlerts
import com.dzshzx.zeta.core.TurnResult
import com.dzshzx.zeta.core.ZetaRuntime
import kotlin.math.roundToInt
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.layout.BottomSheetDefaults

@Stable
private class ResultCardState {
    var card by mutableStateOf<TurnResult?>(null)
    var shown by mutableStateOf(false)

    var maxHeight by mutableStateOf(Dp.Unspecified)
    var bottomInset by mutableStateOf(0.dp)
}

/**
 * 一轮结束后屏幕底部的结果卡片（[ResultCard]）的窗口：和顶部胶囊一样挂在 Zeta 的无障碍服务上（TYPE_ACCESSIBILITY_OVERLAY）， 服务连上时
 * [attach]，断开时 [detach]。弹哪一轮、什么时候收起由 TurnAlerts 定（`platform.alerts.resultCard`，见 ResultCardPolicy），
 * 这里只管窗口：贴着屏幕底边，宽同屏（宽屏时收窄居中），高随卡片（WRAP_CONTENT），窗口以外的触摸照常落到下面的应用上。 窗口保留
 * `FLAG_NOT_FOCUSABLE`，绝不抢夺外部应用或悬浮胶囊补充输入的焦点与返回键。
 */
object ResultCardHost {
    private val main = Handler(Looper.getMainLooper())
    private val state = ResultCardState()
    private var service: AccessibilityService? = null
    private var platform: PlatformCoordinator? = null
    private var alerts: TurnAlerts? = null
    private var scope: CoroutineScope? = null
    private var window: OverlayWindow? = null

    fun attach(service: AccessibilityService) {
        detach()
        this.service = service
        val currentPlatform = ZetaRuntime.get(service.application).platform
        this.platform = currentPlatform
        val alerts = currentPlatform.alerts
        this.alerts = alerts
        scope =
            MainScope().apply {
                launch {
                    combine(
                            ScreenLock.locked,
                            currentPlatform.overlayState
                                .map { it.systemPromptOnMain }
                                .distinctUntilChanged(),
                        ) { _, systemPrompt ->
                            systemPrompt
                        }
                        .collectLatest { systemPrompt ->
                            val locked = ScreenLock.hides(service)
                            if (systemPrompt) {
                                hide(immediate = true)
                                return@collectLatest
                            }
                            snapshotFlow {
                                alerts.resultCard?.let { card ->
                                    card to alerts.keepsResultCard(card, locked)
                                }
                            }
                                .collect { entry ->
                                    when {
                                        entry == null -> hide(immediate = locked)
                                        !entry.second -> alerts.dismissResultCard(entry.first)
                                        else -> show(entry.first)
                                    }
                                }
                        }
                }
            }
    }

    fun detach() {
        scope?.cancel()
        scope = null
        removeWindow()
        alerts?.let { current -> current.resultCard?.let(current::dismissResultCard) }
        alerts = null
        platform = null
        state.card = null
        state.shown = false
        service = null
    }

    private fun show(card: TurnResult) {
        state.card = card
        state.shown = true
        val current = window
        if (current == null) {
            createWindow()
        } else {
            setWindowTouchable(current, touchable = true)
        }
    }

    private fun hide(immediate: Boolean = false) {
        state.shown = false
        val current = window
        if (current == null || immediate) {
            removeWindow()
            state.card = null
        } else {
            setWindowTouchable(current, touchable = false)
        }
    }

    private fun setWindowTouchable(window: OverlayWindow, touchable: Boolean) {
        val nextFlags = resultCardTouchableFlags(window.params.flags, touchable)
        if (window.params.flags != nextFlags) {
            window.params.flags = nextFlags
            window.update()
        }
    }

    internal fun resultCardTouchableFlags(flags: Int, touchable: Boolean): Int =
        if (touchable) {
            flags and WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE.inv()
        } else {
            flags or WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE
        }

    internal fun windowParams(): WindowManager.LayoutParams =
        OverlayWindow.params(
                width = WindowManager.LayoutParams.MATCH_PARENT,
                height = WindowManager.LayoutParams.WRAP_CONTENT,
                gravity = Gravity.BOTTOM or Gravity.CENTER_HORIZONTAL,
            )
            .apply {
                flags = OverlayWindowPolicy.resultCardFlags(flags)
                windowAnimations = 0
                fitInsetsTypes = 0
                layoutInDisplayCutoutMode =
                    WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS
                title = WINDOW_TITLE
            }

    private fun createWindow() {
        val service = service ?: return
        val params = windowParams()
        val window =
            OverlayWindow(
                service,
                OverlayWindow.mainDisplay(service),
                params,
                fillMaxSize = false,
            ) {
                Content()
            }
        measure(window)
        this.window = window
        if (!window.show()) {
            removeWindow()
            state.card?.let { card -> alerts?.dismissResultCard(card) }
            state.card = null
            state.shown = false
        } else {
            platform?.setResultCardVisible(true)
        }
    }

    private fun removeWindow() {
        window?.destroy()
        window = null
        platform?.setResultCardVisible(false)
    }

    private fun measure(window: OverlayWindow) {
        val context = window.context
        val density = context.resources.displayMetrics.density
        val metrics = runCatching {
            context.getSystemService(WindowManager::class.java).currentWindowMetrics
        }
            .getOrNull()
        val width =
            metrics?.bounds?.width()?.takeIf { it > 0 }
                ?: context.resources.displayMetrics.widthPixels
        val height =
            metrics?.bounds?.height()?.takeIf { it > 0 }
                ?: context.resources.displayMetrics.heightPixels
        val navigation = runCatching {
            metrics!!
                .windowInsets
                .getInsetsIgnoringVisibility(WindowInsets.Type.navigationBars())
                .bottom
        }
            .getOrDefault(0)
        val layout = calculateResultCardMetrics(width, height, navigation, density)
        window.params.width = layout.windowWidth
        state.maxHeight = layout.maxHeight
        state.bottomInset = layout.bottomInset
    }

    internal fun onScreenChanged() {
        val window = window ?: return
        val prevWidth = window.params.width
        measure(window)
        if (window.params.width != prevWidth) window.update()
    }

    private fun onExitSettled() {
        main.post {
            if (state.shown || window == null) return@post
            removeWindow()
            state.card = null
        }
    }

    @Composable
    private fun Content() {
        val configuration = LocalConfiguration.current
        val context = LocalContext.current
        DisposableEffect(context) {
            val callbacks =
                object : ComponentCallbacks {
                    override fun onConfigurationChanged(newConfig: Configuration) {
                        onScreenChanged()
                    }

                    override fun onLowMemory() = Unit
                }
            context.registerComponentCallbacks(callbacks)
            onDispose { context.unregisterComponentCallbacks(callbacks) }
        }
        LaunchedEffect(
            configuration.orientation,
            configuration.screenWidthDp,
            configuration.screenHeightDp,
            configuration.densityDpi,
        ) {
            onScreenChanged()
        }
        val card = state.card ?: return
        key(card) {
            ResultCard(
                title = card.title,
                text = card.text,
                failed = card.failed,
                visible = state.shown,
                onDismiss = {
                    alerts?.dismissResultCard(card)
                    if (state.card === card && alerts?.resultCard !== card) hide()
                },
                onOpen = card::openInZeta,
                hasVirtualScreen = card.hasVirtualScreen,
                onOpenScreen = card::openScreen,
                maxHeight = state.maxHeight,
                bottomInset = state.bottomInset,
                onExitSettled = ::onExitSettled,
            )
        }
    }

    internal fun calculateResultCardMetrics(
        screenWidthPx: Int,
        screenHeightPx: Int,
        navigationBottomPx: Int,
        density: Float,
    ): ResultCardWindowMetrics {
        val safeDensity = if (density > 0f) density else 1f
        val widest =
            ((BottomSheetDefaults.maxWidth.value + 2 * WINDOW_SIDE_DP) * safeDensity).roundToInt()
        val windowWidth =
            if (screenWidthPx > widest) widest else WindowManager.LayoutParams.MATCH_PARENT
        return ResultCardWindowMetrics(
            windowWidth = windowWidth,
            maxHeight = (screenHeightPx * MAX_HEIGHT_FRACTION / safeDensity).dp,
            bottomInset = (navigationBottomPx.coerceAtLeast(0) / safeDensity).dp,
        )
    }

    private const val MAX_HEIGHT_FRACTION = 0.5f

    private const val WINDOW_SIDE_DP = 12f

    const val WINDOW_TITLE = OverlayCaptureRegistry.TITLE_RESULT_CARD
}

internal data class ResultCardWindowMetrics(
    val windowWidth: Int,
    val maxHeight: Dp,
    val bottomInset: Dp,
)
