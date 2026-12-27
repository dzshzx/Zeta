package com.dzshzx.zeta.ui.overlay

import android.window.BackEvent
import android.window.OnBackAnimationCallback
import android.window.OnBackInvokedCallback
import android.window.OnBackInvokedDispatcher
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.WindowInfo
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.ui.ComposeUiTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class OverlayBackCallbackTest {
    @Test
    fun overlayBackAnimationCallbackForwardsProgressCancelAndInvoke() {
        val seen = mutableListOf<Float>()
        var cancels = 0
        var invokes = 0
        val callback =
            overlayBackAnimationCallback(
                onProgress = { seen += it },
                onCancel = { cancels++ },
                onBack = { invokes++ },
            )
        callback.onBackStarted(BackEvent(0f, 100f, 0.15f, BackEvent.EDGE_LEFT))
        callback.onBackProgressed(BackEvent(0f, 100f, 0.65f, BackEvent.EDGE_LEFT))
        callback.onBackCancelled()
        callback.onBackInvoked()
        assertEquals(listOf(0.15f, 0.65f), seen)
        assertEquals(1, cancels)
        assertEquals(1, invokes)
    }
}

internal class FakeOverlayBackDispatcher(
    private val cancelOnUnregister: Boolean = false,
) : OnBackInvokedDispatcher {
    var activeCallback: OnBackAnimationCallback? = null
        private set

    var registerCount = 0
        private set

    var unregisterCount = 0
        private set

    override fun registerOnBackInvokedCallback(priority: Int, callback: OnBackInvokedCallback) {
        registerCount++
        activeCallback = callback as? OnBackAnimationCallback
    }

    override fun unregisterOnBackInvokedCallback(callback: OnBackInvokedCallback) {
        unregisterCount++
        if (activeCallback === callback) {
            activeCallback = null
            if (cancelOnUnregister) {
                (callback as? OnBackAnimationCallback)?.onBackCancelled()
            }
        }
    }
}

class OverlayBackHandlerTest : ComposeUiTest() {
    private class MutableLifecycleOwner(initial: Lifecycle.State = Lifecycle.State.RESUMED) :
        LifecycleOwner {
        val registry = LifecycleRegistry(this).apply { currentState = initial }

        override val lifecycle: Lifecycle
            get() = registry
    }

    @Test
    fun disablingOrDisposingDuringGestureDoesNotEmitOnCancel() {
        val dispatcher = FakeOverlayBackDispatcher(cancelOnUnregister = true)
        var focused by mutableStateOf(true)
        var enabled by mutableStateOf(true)
        var mounted by mutableStateOf(true)
        val owner = MutableLifecycleOwner(Lifecycle.State.RESUMED)
        val windowInfo =
            object : WindowInfo {
                override val isWindowFocused: Boolean
                    get() = focused
            }
        val seen = mutableListOf<Float>()
        var cancels = 0
        var backs = 0

        compose.setContent {
            CompositionLocalProvider(
                LocalOverlayBackDispatcher provides dispatcher,
                LocalWindowInfo provides windowInfo,
                LocalLifecycleOwner provides owner,
            ) {
                if (mounted) {
                    OverlayBackHandler(
                        enabled = enabled,
                        onProgress = { seen += it },
                        onCancel = { cancels++ },
                        onBack = { backs++ },
                    )
                }
            }
        }
        compose.waitForIdle()
        val firstCallback = dispatcher.activeCallback
        assertNotNull(firstCallback)

        // 手势进行中外部禁用：即使系统注销时同步回调 onBackCancelled 也不得误派发 onCancel
        compose.runOnUiThread {
            firstCallback!!.onBackStarted(BackEvent(0f, 100f, 0.25f, BackEvent.EDGE_LEFT))
            firstCallback.onBackProgressed(BackEvent(0f, 100f, 0.55f, BackEvent.EDGE_LEFT))
        }
        compose.waitForIdle()
        assertEquals(listOf(0.25f, 0.55f), seen)

        compose.runOnUiThread { enabled = false }
        compose.waitForIdle()
        assertNull("禁用后应立即注销回调", dispatcher.activeCallback)
        assertEquals("外部禁用不得误发 onCancel", 0, cancels)

        // 禁用后遇失焦与生命周期事件也不得误发 onCancel
        compose.runOnUiThread {
            focused = false
            owner.registry.handleLifecycleEvent(Lifecycle.Event.ON_PAUSE)
            owner.registry.handleLifecycleEvent(Lifecycle.Event.ON_STOP)
        }
        compose.waitForIdle()
        assertEquals("禁用态失焦与暂停/停止不得触发 onCancel", 0, cancels)

        // 重新启用并进入手势后直接离树：同样仅清状态与注销，不得误发 onCancel
        compose.runOnUiThread {
            focused = true
            owner.registry.currentState = Lifecycle.State.RESUMED
            enabled = true
        }
        compose.waitForIdle()
        val secondCallback = dispatcher.activeCallback
        assertNotNull(secondCallback)
        compose.runOnUiThread {
            secondCallback!!.onBackStarted(BackEvent(0f, 100f, 0.4f, BackEvent.EDGE_LEFT))
        }
        compose.waitForIdle()

        compose.runOnUiThread { mounted = false }
        compose.waitForIdle()
        assertNull("离树后应注销回调", dispatcher.activeCallback)
        assertEquals("组件离树不得误发 onCancel", 0, cancels)
        assertEquals(0, backs)
    }

    @Test
    fun windowBlurAndLifecycleEventsFallbackCancelActiveGestureOnlyOnceWhenEnabled() {
        val dispatcher = FakeOverlayBackDispatcher()
        var focused by mutableStateOf(true)
        val owner = MutableLifecycleOwner(Lifecycle.State.RESUMED)
        val windowInfo =
            object : WindowInfo {
                override val isWindowFocused: Boolean
                    get() = focused
            }
        var cancels = 0
        var backs = 0

        compose.setContent {
            CompositionLocalProvider(
                LocalOverlayBackDispatcher provides dispatcher,
                LocalWindowInfo provides windowInfo,
                LocalLifecycleOwner provides owner,
            ) {
                OverlayBackHandler(
                    enabled = true,
                    onCancel = { cancels++ },
                    onBack = { backs++ },
                )
            }
        }
        compose.waitForIdle()
        val callback = dispatcher.activeCallback!!

        // 非手势进行中遇失焦与生命周期事件不得误发 onCancel
        compose.runOnUiThread {
            focused = false
            owner.registry.handleLifecycleEvent(Lifecycle.Event.ON_PAUSE)
            owner.registry.handleLifecycleEvent(Lifecycle.Event.ON_STOP)
        }
        compose.waitForIdle()
        assertEquals(0, cancels)

        // 恢复获焦与 RESUMED：手势进行中窗口失焦应兜底触发一次 onCancel，后续迟到 onBackCancelled 不重复
        compose.runOnUiThread {
            focused = true
            owner.registry.currentState = Lifecycle.State.RESUMED
        }
        compose.waitForIdle()
        compose.runOnUiThread {
            callback.onBackStarted(BackEvent(0f, 100f, 0.3f, BackEvent.EDGE_LEFT))
        }
        compose.waitForIdle()
        compose.runOnUiThread { focused = false }
        compose.waitForIdle()
        assertEquals("手势进行中失焦应兜底触发一次 onCancel", 1, cancels)
        compose.runOnUiThread { callback.onBackCancelled() }
        compose.waitForIdle()
        assertEquals("迟到 onBackCancelled 不得重复触发 onCancel", 1, cancels)

        // ON_PAUSE 兜底（且随后的 ON_STOP 不重复）
        compose.runOnUiThread {
            focused = true
            callback.onBackStarted(BackEvent(0f, 100f, 0.3f, BackEvent.EDGE_LEFT))
        }
        compose.waitForIdle()
        compose.runOnUiThread { owner.registry.handleLifecycleEvent(Lifecycle.Event.ON_PAUSE) }
        compose.waitForIdle()
        assertEquals("手势进行中 ON_PAUSE 应兜底触发 onCancel", 2, cancels)

        // ON_STOP 兜底（从 STARTED 进入 CREATED）
        compose.runOnUiThread {
            callback.onBackStarted(BackEvent(0f, 100f, 0.3f, BackEvent.EDGE_LEFT))
            owner.registry.handleLifecycleEvent(Lifecycle.Event.ON_STOP)
        }
        compose.waitForIdle()
        assertEquals("手势进行中 ON_STOP 应兜底触发 onCancel", 3, cancels)

        // onBackInvoked 应清空 inProgress，后续失焦不误发 onCancel
        compose.runOnUiThread {
            callback.onBackStarted(BackEvent(0f, 100f, 0.8f, BackEvent.EDGE_LEFT))
            callback.onBackInvoked()
            focused = false
        }
        compose.waitForIdle()
        assertEquals(1, backs)
        assertEquals("onBackInvoked 清空 inProgress 后失焦不得误发 onCancel", 3, cancels)

        // ON_DESTROY 兜底（从 CREATED 进入 DESTROYED）
        compose.runOnUiThread {
            focused = true
            callback.onBackStarted(BackEvent(0f, 100f, 0.4f, BackEvent.EDGE_LEFT))
            owner.registry.handleLifecycleEvent(Lifecycle.Event.ON_DESTROY)
        }
        compose.waitForIdle()
        assertEquals("手势进行中 ON_DESTROY 应兜底触发 onCancel", 4, cancels)
    }
}
