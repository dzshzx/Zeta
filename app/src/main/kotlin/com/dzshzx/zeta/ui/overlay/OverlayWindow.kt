package com.dzshzx.zeta.ui.overlay

import android.accessibilityservice.AccessibilityService
import android.content.Context
import android.content.Intent
import android.graphics.PixelFormat
import android.net.Uri
import android.view.Gravity
import android.view.WindowManager
import android.window.OnBackInvokedCallback
import android.window.OnBackInvokedDispatcher
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.platform.ComposeView
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.UriHandler
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.setViewTreeLifecycleOwner
import androidx.savedstate.SavedStateRegistry
import androidx.savedstate.SavedStateRegistryController
import androidx.savedstate.SavedStateRegistryOwner
import androidx.savedstate.setViewTreeSavedStateRegistryOwner
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.miuix.LocalLongPressMenuEnabled
import com.dzshzx.zeta.ui.components.miuix.LocalMiuixBlurEnabled
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled

/**
 * 挂在 Zeta 无障碍服务上的一个悬浮窗口（TYPE_ACCESSIBILITY_OVERLAY），内容用 Compose 画。
 * 不用另要悬浮窗权限；系统截图（takeScreenshotOfWindow 一类）也能把它区分出来。
 *
 * 放在“主屏”上：平时是 0，调试时是设置里的 phoneDisplay（测试用的虚拟屏），这样测试时不会出现在真屏上。 服务不是
 * LifecycleOwner，这里自己带一份生命周期，Compose 才转得起来。全部在主线程上调用。
 */
internal class OverlayWindow(
    service: AccessibilityService,
    displayId: Int,
    /** 初始的窗口参数；type 会被改成 TYPE_ACCESSIBILITY_OVERLAY。 */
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

    /** 窗口所在屏幕的 Context（宽高、密度、圆角都按这块屏算）；同一块屏上的悬浮窗口共用一个，见 [OverlayDisplays]。 */
    val context: Context = OverlayDisplays.context(service, displayId) ?: service

    // 找不到指定的屏（调试用的虚拟屏没了）就不显示，免得退到真屏上
    private val available = displayId == 0 || context !== service
    private val windowManager = context.getSystemService(WindowManager::class.java)
    private var attached = false
    private val uriHandler = OverlayUriHandler(context)

    val view: ComposeView =
        ComposeView(context).apply {
            setViewTreeLifecycleOwner(this@OverlayWindow)
            setViewTreeSavedStateRegistryOwner(this@OverlayWindow)
            setContent {
                val deviceSettings = ZetaRuntime.get(service.application).deviceSettings
                ZetaTheme(darkTheme = deviceSettings.darkTheme, fillMaxSize = fillMaxSize) {
                    // 部分 ROM 给悬浮层分配软件 Canvas，Miuix 的连续圆角和毛玻璃用 RuntimeShader，它只看系统版本，所以悬浮层里都关掉：
                    // 圆角退回普通圆角，弹出的东西用不透明底色。
                    // 悬浮窗不在 Miuix 的 Scaffold 里：要弹东西用 Window* 版本
                    CompositionLocalProvider(
                        LocalSquircleEnabled provides false,
                        LocalMiuixBlurEnabled provides false,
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

    /** 窗口当前已实际挂在 WindowManager 上。 */
    val isAttached: Boolean
        get() = attached && view.parent != null

    fun show(): Boolean {
        if (isAttached) return true
        if (!available) return false
        runCatching { windowManager.addView(view, params) }
            .onSuccess {
                attached = true
                lifecycleRegistry.currentState = Lifecycle.State.RESUMED
            }
        return isAttached
    }

    /** 改了 [params] 之后调用。 */
    fun update() {
        if (attached) runCatching { windowManager.updateViewLayout(view, params) }
    }

    fun hide() {
        if (!attached) return
        attached = false
        lifecycleRegistry.currentState = Lifecycle.State.CREATED
        runCatching { windowManager.removeViewImmediate(view) }
    }

    /** 不再使用：移除窗口、结束生命周期。 */
    fun destroy() {
        hide()
        lifecycleRegistry.currentState = Lifecycle.State.DESTROYED
    }

    companion object {
        /** 悬浮层所在的“主屏”。 */
        fun mainDisplay(service: AccessibilityService): Int =
            ZetaRuntime.get(service.application).settings.phoneDisplay

        /** 常用的窗口参数：不抢焦点、不挡窗口外的触摸、透明。 */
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

/** 悬浮窗里接系统返回：[enabled] 时调 [onBack]。targetSdk 37 走 OnBackInvokedCallback，按悬浮层的优先级登记；窗口可获焦点时才收得到。 */
@Composable
internal fun OverlayBackHandler(enabled: Boolean = true, onBack: () -> Unit) {
    val view = LocalView.current
    val back by rememberUpdatedState(onBack)
    DisposableEffect(view, enabled) {
        if (!enabled) return@DisposableEffect onDispose {}
        val dispatcher = view.findOnBackInvokedDispatcher()
        val callback = OnBackInvokedCallback { back() }
        dispatcher?.registerOnBackInvokedCallback(
            OnBackInvokedDispatcher.PRIORITY_OVERLAY,
            callback,
        )
        onDispose { dispatcher?.unregisterOnBackInvokedCallback(callback) }
    }
}
