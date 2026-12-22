package com.dzshzx.zeta.ui.chat

import android.graphics.Bitmap
import android.graphics.PixelFormat
import android.media.ImageReader
import android.os.HandlerThread
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.SideEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.dp
import androidx.core.graphics.Insets
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.CrewSamples
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.FrameRate
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.newFakeScreen
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class BackgroundPerfAndImeTest : ComposeUiTest() {
    @Test
    fun keepQuotaCurrentAndWatchedQuotasStopPollingWhenStopped() {
        compose.mainClock.autoAdvance = false
        val transport = InMemoryHubTransport()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val bridge = checkNotNull(runtime.host.hubBridge)
        bridge.accounts.setForeground(true)
        val quota = runtime.accounts.quota(Fixtures.workstation.id)
        quota.watch()
        bridge.flush()
        transport.clearCalls()

        val owner =
            object : LifecycleOwner {
                val registry =
                    LifecycleRegistry.createUnsafe(this).apply {
                        currentState = Lifecycle.State.RESUMED
                    }
                override val lifecycle: Lifecycle
                    get() = registry
            }

        compose.setContent {
            CompositionLocalProvider(LocalLifecycleOwner provides owner) {
                ProvideAppModules(runtime) {
                    KeepQuotaCurrent(quota)
                    KeepWatchedQuotasCurrent()
                }
            }
        }
        compose.waitForIdle()

        compose.mainClock.advanceTimeBy(61_000L)
        compose.waitForIdle()
        bridge.flush()
        assertTrue("前台 60s 应触发额度重读", transport.calls("accounts").isNotEmpty())

        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        compose.waitForIdle()
        bridge.flush()
        transport.clearCalls()

        compose.mainClock.advanceTimeBy(180_000L)
        compose.waitForIdle()
        bridge.flush()
        assertEquals("退到后台后 60s 轮询应完全停止", 0, transport.calls("accounts").size)

        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.RESUMED }
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(61_000L)
        compose.waitForIdle()
        bridge.flush()
        assertTrue("回到前台后应恢复 60s 轮询", transport.calls("accounts").isNotEmpty())
    }

    @Test
    fun liveScreenReadsFramesInDrawPhaseWithoutRecomposing() {
        val worker = HandlerThread("live-screen-draw-phase").apply { start() }
        val reader = ImageReader.newInstance(32, 32, PixelFormat.RGBA_8888, 2)
        val screen = newFakeScreen(reader, worker)
        val framesField =
            VirtualScreen::class.java.getDeclaredField("_frames").apply {
                isAccessible = true
            }
        @Suppress("UNCHECKED_CAST")
        val framesFlow = framesField.get(screen) as MutableStateFlow<VirtualScreen.Frame?>
        val bitmaps = List(4) { Bitmap.createBitmap(16, 16, Bitmap.Config.ARGB_8888) }
        var compositions = 0
        try {
            compose.setContent {
                Box(Modifier.fillMaxSize()) {
                    LiveScreen(
                        screen = screen,
                        rate = FrameRate.Live,
                        modifier = Modifier.fillMaxSize(),
                    )
                    SideEffect { compositions++ }
                }
            }
            compose.waitForIdle()
            val afterInitial = compositions

            bitmaps.forEachIndexed { index, bitmap ->
                framesFlow.value = VirtualScreen.Frame(bitmap, 16, 16, index + 1L)
                compose.waitForIdle()
            }
            assertEquals("后台虚拟屏新帧应仅在 Canvas 绘制阶段读取，不引发重组", afterInitial, compositions)
        } finally {
            bitmaps.forEach { it.recycle() }
            screen.close()
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun miuixPageScaffoldDefersImeReadToLayoutPhase() {
        var contentCompositions = 0
        var bottomBarCompositions = 0
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                MiuixPageScaffold(
                    title = "测试页",
                    bottomBar = {
                        SideEffect { bottomBarCompositions++ }
                        Box(Modifier.height(48.dp))
                    },
                ) {
                    SideEffect { contentCompositions++ }
                    Box(Modifier.fillMaxSize())
                }
            }
        }
        compose.waitForIdle()
        val initialContent = contentCompositions
        val initialBottom = bottomBarCompositions

        for (imeBottom in listOf(120, 260, 420, 180, 0)) {
            dispatchWindowInsets(ime = Insets.of(0, 0, 0, imeBottom))
        }

        assertEquals("IME 升降期间 MiuixPageScaffold 内容不应重组", initialContent, contentCompositions)
        assertEquals("IME 升降期间 MiuixPageScaffold 底栏不应重组", initialBottom, bottomBarCompositions)
    }

    @Test
    fun pageBottomSheetDefersImeReadToLayoutPhase() {
        var sheetContentCompositions = 0
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                PageBottomSheet(show = true, onDismissRequest = {}, title = "面板") {
                    SideEffect { sheetContentCompositions++ }
                    Box(Modifier.height(120.dp))
                }
            }
        }
        compose.waitForIdle()
        val initial = sheetContentCompositions

        for (imeBottom in listOf(100, 240, 380, 0)) {
            dispatchWindowInsets(ime = Insets.of(0, 0, 0, imeBottom))
        }

        assertEquals("IME 升降期间 PageBottomSheet 内容不应重组", initial, sheetContentCompositions)
    }

    @Test
    fun crewDockDefersImeReadToLayoutPhase() {
        var dockContainerCompositions = 0
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box {
                    SideEffect { dockContainerCompositions++ }
                    CrewDock(
                        content = CrewDockContent(runs = listOf(CrewSamples.run), crew = null),
                        expanded = true,
                        onToggle = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        val initial = dockContainerCompositions

        for (imeBottom in listOf(120, 280, 440, 0)) {
            dispatchWindowInsets(ime = Insets.of(0, 0, 0, imeBottom))
        }

        assertEquals("IME 升降期间 CrewDock 不应触发父级重组", initial, dockContainerCompositions)
    }

    @Test
    fun chatBottomAwareLayoutDefersImeReadAndUpdatesSynchronously() {
        var contentCompositions = 0
        var bottomBarCompositions = 0
        var baseBarHeightPx = 0
        val observedHeights = mutableListOf<Int>()
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                baseBarHeightPx = with(LocalDensity.current) { 48.dp.roundToPx() }
                ChatBottomAwareLayout(
                    modifier = Modifier.fillMaxSize(),
                    topPadding = 0.dp,
                    initialBottomBarHeightPx = { 0 },
                    bottomBar = {
                        SideEffect { bottomBarCompositions++ }
                        Box(Modifier.windowInsetsPadding(WindowInsets.ime).height(48.dp))
                    },
                ) { bottomBarHeightPx ->
                    SideEffect { contentCompositions++ }
                    Box(
                        Modifier.fillMaxSize().layout { measurable, constraints ->
                            observedHeights += bottomBarHeightPx()
                            val placeable = measurable.measure(constraints)
                            layout(placeable.width, placeable.height) {
                                placeable.placeRelative(0, 0)
                            }
                        },
                    )
                }
            }
        }
        compose.waitForIdle()
        val initialContent = contentCompositions
        val initialBottom = bottomBarCompositions
        assertEquals(
            "首帧测量应立即拿到真实底栏高度而非落后一帧的 0",
            baseBarHeightPx,
            observedHeights.first(),
        )
        assertTrue(
            "首帧阶段所有测量均应拿到真实底栏高度：$observedHeights",
            observedHeights.all { it == baseBarHeightPx },
        )

        for (imeBottom in listOf(120, 260, 420, 180, 0)) {
            val beforeCount = observedHeights.size
            dispatchWindowInsets(ime = Insets.of(0, 0, 0, imeBottom))
            assertEquals(
                "IME=$imeBottom 仅应触发 1 次内容布局更新，无自触发二次重排",
                beforeCount + 1,
                observedHeights.size,
            )
            assertEquals(
                "IME=$imeBottom 时内容测量阶段应同步读到最新底栏高度",
                baseBarHeightPx + imeBottom,
                observedHeights.last(),
            )
        }

        assertEquals("IME 升降期间 ChatBottomAwareLayout 内容不应重组", initialContent, contentCompositions)
        assertEquals("IME 升降期间 ChatBottomAwareLayout 底栏不应重组", initialBottom, bottomBarCompositions)
    }
}
