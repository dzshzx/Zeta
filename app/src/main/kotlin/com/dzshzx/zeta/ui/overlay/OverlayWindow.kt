package com.dzshzx.zeta.ui.overlay

import android.accessibilityservice.AccessibilityService
import android.content.Context
import android.content.Intent
import android.graphics.PixelFormat
import android.net.Uri
import android.view.Gravity
import android.view.WindowManager
import android.window.BackEvent
import android.window.OnBackAnimationCallback
import android.window.OnBackInvokedDispatcher
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.platform.ComposeView
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.UriHandler
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.setViewTreeLifecycleOwner
import androidx.savedstate.SavedStateRegistry
import androidx.savedstate.SavedStateRegistryController
import androidx.savedstate.SavedStateRegistryOwner
import androidx.savedstate.setViewTreeSavedStateRegistryOwner
import com.dzshzx.zeta.core.ScreenLock
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.ui.app.ZetaWindowRoot
import com.dzshzx.zeta.ui.components.miuix.LocalLongPressMenuEnabled

/**
 * 挂在 Zeta 无障碍服务上的一个悬浮窗口（TYPE_ACCESSIBILITY_OVERLAY），内容用 Compose 画。
 * 不用另要悬浮窗权限；系统截图（takeScreenshotOfWindow 一类）也能把它区分出来。
 *
 * 放在“主屏”上：平时是 0，调试时是设置里的 phoneDisplay（测试用的虚拟屏），这样测试时不会出现在真屏上。 服务不是
 * LifecycleOwner，这里自己带一份生命周期，Compose 才转得起来。全部在主线程上调用。
 */
internal class OverlayWindow(
    service: AccessibilityService,
    val displayId: Int,
    val params: WindowManager.LayoutParams,
    fillMaxSize: Boolean = true,
    content: @Composable () -> Unit,
) : LifecycleOwner, SavedStateRegistryOwner {
    private val lifecycleRegistry = LifecycleRegistry(this)
    private val savedState = SavedStateRegistryController.create(this)
    override val lifecycle: Lifecycle
        get() = lifecycleRegistry

    override val savedStateRegistry: SavedStateRegistry
        get() = savedState.savedStateRegistry

    val context: Context = OverlayDisplays.context(service, displayId) ?: service

    private val available = displayId == 0 || context !== service
    private val isMainDisplay = displayId == mainDisplay(service)
    private val windowManager = context.getSystemService(WindowManager::class.java)
    @Volatile private var attached = false
    private val uriHandler = OverlayUriHandler(context)
    private val captureHandle =
        object : CaptureOverlayHandle {
            override val title: String
                get() = params.title?.toString().orEmpty()

            override val displayId: Int
                get() = this@OverlayWindow.displayId

            override val isMainDisplay: Boolean
                get() = this@OverlayWindow.isMainDisplay

            override val isAttached: Boolean
                get() = this@OverlayWindow.attached

            override var windowAlpha: Float
                get() = params.alpha
                set(value) {
                    params.alpha = value
                }

            override fun applyWindowAlpha() {
                update()
            }
        }

    val view: ComposeView =
        ComposeView(context).apply {
            setViewTreeLifecycleOwner(this@OverlayWindow)
            setViewTreeSavedStateRegistryOwner(this@OverlayWindow)
            setContent {
                ZetaWindowRoot(ZetaRuntime.get(service.application), fillMaxSize = fillMaxSize) {
                    // 悬浮窗不在 Miuix 的 Scaffold 里：要弹东西用 Window* 版本
                    CompositionLocalProvider(
                        LocalLongPressMenuEnabled provides false,
                        LocalUriHandler provides uriHandler,
                    ) {
                        content()
                    }
                }
            }
        }

    init {
        params.type = WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY
        savedState.performRestore(null)
        lifecycleRegistry.currentState = Lifecycle.State.CREATED
    }

    val isAttached: Boolean
        get() = attached && view.parent != null

    fun show(): Boolean {
        if (isAttached) return true
        if (!available) return false
        OverlayCaptureRegistry.prepareShow(captureHandle)
        var registered = false
        try {
            windowManager.addView(view, params)
            if (view.parent != null) {
                attached = true
                lifecycleRegistry.currentState = Lifecycle.State.RESUMED
                registered = true
                OverlayCaptureRegistry.registerPreparedShow(captureHandle)
            }
        } catch (_: Exception) {
            // addView 失败返回 false，由 finally 撤销 prepareShow 预置的 alpha=0f
        } finally {
            if (!registered) {
                attached = false
                OverlayCaptureRegistry.cancelPreparedShow(captureHandle)
            }
        }
        return isAttached
    }

    fun update() {
        if (attached) runCatching { windowManager.updateViewLayout(view, params) }
    }

    fun hide() {
        if (!attached) return
        attached = false
        OverlayCaptureRegistry.unregister(captureHandle)
        lifecycleRegistry.currentState = Lifecycle.State.CREATED
        runCatching { windowManager.removeViewImmediate(view) }
            .onFailure { DiagLog.warn(DiagTopic.Phone, "移除悬浮窗口 ${params.title} 失败：$it") }
    }

    /** 不再使用：移除窗口、结束生命周期。 */
    fun destroy() {
        hide()
        lifecycleRegistry.currentState = Lifecycle.State.DESTROYED
    }

    companion object {
        fun mainDisplay(service: AccessibilityService): Int =
            ZetaRuntime.get(service.application).settings.phoneDisplay

        fun params(
            width: Int,
            height: Int,
            flags: Int = 0,
            gravity: Int = Gravity.TOP or Gravity.CENTER_HORIZONTAL,
        ) =
            WindowManager.LayoutParams(
                    width,
                    height,
                    WindowManager.LayoutParams.TYPE_ACCESSIBILITY_OVERLAY,
                    WindowManager.LayoutParams.FLAG_HARDWARE_ACCELERATED or
                        WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or
                        WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL or
                        WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN or
                        flags,
                    PixelFormat.TRANSLUCENT,
                )
                .apply { this.gravity = gravity }
    }
}

/**
 * 悬浮窗里打开链接：窗口的 Context 是服务或屏幕的，不是 Activity，Compose 默认的处理器用它 startActivity 时没有
 * FLAG_ACTIVITY_NEW_TASK， 系统直接抛异常。这里自己发 ACTION_VIEW 并带上新任务标记；没有能处理的应用时静默忽略。
 */
internal class OverlayUriHandler(private val context: Context) : UriHandler {
    override fun openUri(uri: String) {
        runCatching {
            context.startActivity(
                Intent(Intent.ACTION_VIEW, Uri.parse(uri)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            )
        }
    }
}

/** 悬浮窗侧按无障碍服务主屏判断锁屏隐藏，避免 `core/` 反向依赖 `ui/overlay/`。 */
internal fun ScreenLock.hides(service: AccessibilityService?): Boolean =
    service != null && hides(OverlayWindow.mainDisplay(service))

internal val LocalOverlayBackDispatcher =
    staticCompositionLocalOf<OnBackInvokedDispatcher?> { null }

private class OverlayBackTracker {
    var inProgress: Boolean = false

    fun reset() {
        inProgress = false
    }

    fun cancelIfActive(onCancel: () -> Unit) {
        if (!inProgress) return
        inProgress = false
        onCancel()
    }
}

private fun clampOverlayBackProgress(value: Float): Float =
    if (value.isFinite()) value.coerceIn(0f, 1f) else 0f

internal fun overlayBackAnimationCallback(
    onProgress: (Float) -> Unit,
    onCancel: () -> Unit,
    onBack: () -> Unit,
): OnBackAnimationCallback =
    object : OnBackAnimationCallback {
        override fun onBackStarted(backEvent: BackEvent) {
            onProgress(clampOverlayBackProgress(backEvent.progress))
        }

        override fun onBackProgressed(backEvent: BackEvent) {
            onProgress(clampOverlayBackProgress(backEvent.progress))
        }

        override fun onBackCancelled() {
            onCancel()
        }

        override fun onBackInvoked() {
            onBack()
        }
    }

/**
 * 悬浮窗里接系统返回：[enabled] 时调 [onBack]，并经 `OnBackAnimationCallback`（minSdk 35）透出预测性返回进度与取消事件。
 * 按悬浮层的优先级登记；窗口可获焦点时才收得到。对齐全仓返回契约：仅在 [enabled] 为真且手势进行中遇窗口失焦或 `ON_PAUSE`/`ON_STOP`/`ON_DESTROY` 时兜底
 * [onCancel]；外部将 [enabled] 置假或组件离树仅清状态与注销，不误发 [onCancel]。
 */
@Composable
internal fun OverlayBackHandler(
    enabled: Boolean = true,
    onProgress: (Float) -> Unit = {},
    onCancel: () -> Unit = {},
    onBack: () -> Unit,
) {
    val view = LocalView.current
    val overrideDispatcher = LocalOverlayBackDispatcher.current
    val latestEnabled by rememberUpdatedState(enabled)
    val progress by rememberUpdatedState(onProgress)
    val cancel by rememberUpdatedState(onCancel)
    val back by rememberUpdatedState(onBack)
    val tracker = remember { OverlayBackTracker() }
    if (enabled) {
        val windowInfo = LocalWindowInfo.current
        LaunchedEffect(windowInfo) {
            snapshotFlow { windowInfo.isWindowFocused }
                .collect { focused ->
                    if (!focused && latestEnabled) {
                        tracker.cancelIfActive(cancel)
                    }
                }
        }
        val lifecycleOwner = LocalLifecycleOwner.current
        DisposableEffect(lifecycleOwner) {
            val observer = LifecycleEventObserver { _, event ->
                if (
                    (event == Lifecycle.Event.ON_PAUSE ||
                        event == Lifecycle.Event.ON_STOP ||
                        event == Lifecycle.Event.ON_DESTROY) && latestEnabled
                ) {
                    tracker.cancelIfActive(cancel)
                }
            }
            lifecycleOwner.lifecycle.addObserver(observer)
            onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
        }
    }
    DisposableEffect(view, overrideDispatcher, enabled) {
        if (!enabled) {
            tracker.reset()
            return@DisposableEffect onDispose {}
        }
        var active = true
        val dispatcher = overrideDispatcher ?: view.findOnBackInvokedDispatcher()
        val callback =
            overlayBackAnimationCallback(
                onProgress = { value ->
                    if (!active || !latestEnabled) return@overlayBackAnimationCallback
                    tracker.inProgress = true
                    progress(value)
                },
                onCancel = {
                    if (!active || !latestEnabled) {
                        tracker.reset()
                        return@overlayBackAnimationCallback
                    }
                    tracker.cancelIfActive(cancel)
                },
                onBack = {
                    tracker.reset()
                    if (!active || !latestEnabled) return@overlayBackAnimationCallback
                    back()
                },
            )
        dispatcher?.registerOnBackInvokedCallback(
            OnBackInvokedDispatcher.PRIORITY_OVERLAY,
            callback,
        )
        onDispose {
            active = false
            tracker.reset()
            dispatcher?.unregisterOnBackInvokedCallback(callback)
        }
    }
}
