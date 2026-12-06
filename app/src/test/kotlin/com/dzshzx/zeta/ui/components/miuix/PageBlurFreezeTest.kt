package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.ChatBlurFreezeSignal
import com.dzshzx.zeta.ui.chat.ChatLayoutSnapshot
import com.dzshzx.zeta.ui.chat.observeChatBlurFrozen
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * [PageLayerBackdrop] 与 [pageBlurSource] 静止冻结的确定性契约测试：
 * - 首帧未完成有效录制时即使 frozen=true 也必须先录完一帧，绝不出现空白图层；
 * - 冻结态下内容重绘（如跳点/呼吸触发重画）跳过离屏重录，同时保持 backdropCoordinates 有效；
 * - 解冻、深浅色切换、容器尺寸变化、宿主恢复前台与图形资源重建均会自动重录有效帧。
 */
class PageBlurFreezeTest : ShotTest() {
    @Test
    fun frozenBeforeFirstFrameStillRecordsInitialValidFrame() {
        var backdrop: PageLayerBackdrop? = null
        var pulse by mutableIntStateOf(0)
        var drawCalls = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val created = rememberPageBackdrop()
                backdrop = created
                Box(
                    Modifier.size(120.dp).pageBlurSource(created, frozen = true).drawBehind {
                        drawCalls++
                        drawRect(if (pulse % 2 == 0) Color.Red else Color.Blue)
                    },
                )
            }
        }
        compose.waitForIdle()

        val recorded = checkNotNull(backdrop) { "开启毛玻璃时应创建 PageLayerBackdrop" }
        assertTrue("首帧未录完前即使 frozen=true 也应完成有效录制", recorded.hasRecorded)
        assertEquals("首次渲染应录制 1 次离屏图层", 1, recorded.recordCount)
        assertNotNull("冻结态下 backdropCoordinates 必须保持可用", recorded.backdropCoordinates)

        val drawsBefore = drawCalls
        pulse++
        compose.waitForIdle()
        pulse++
        compose.waitForIdle()

        assertTrue("冻结态下内容动画仍应正常绘制到主屏", drawCalls > drawsBefore)
        assertEquals("冻结态下内容重绘不应再次重录离屏图层", 1, recorded.recordCount)
        assertNotNull("冻结态重绘后 backdropCoordinates 依然保持可用", recorded.backdropCoordinates)
    }

    @Test
    fun unfreezeThemeResizeResumeAndResetTriggerRerecord() {
        val lifecycleOwner = FakeLifecycleOwner()
        var backdrop: PageLayerBackdrop? = null
        var frozen by mutableStateOf(false)
        var darkTheme by mutableStateOf(false)
        var boxWidth by mutableStateOf(120.dp)
        var resetGeneration by mutableIntStateOf(0)
        var pulse by mutableIntStateOf(0)

        compose.setContent {
            CompositionLocalProvider(LocalLifecycleOwner provides lifecycleOwner) {
                ZetaTheme(darkTheme = darkTheme, windowBackdrop = true) {
                    val created = key(resetGeneration) { rememberPageBackdrop() }
                    backdrop = created
                    Box(
                        Modifier.size(width = boxWidth, height = 120.dp)
                            .pageBlurSource(created, frozen = frozen)
                            .drawBehind {
                                drawRect(if (pulse % 2 == 0) Color.Green else Color.Yellow)
                            },
                    )
                }
            }
        }
        compose.waitForIdle()

        val firstBackdrop = checkNotNull(backdrop)
        val initialCount = firstBackdrop.recordCount
        assertTrue("活跃态首次渲染应录完有效帧", initialCount >= 1)

        // 活跃态重绘：每次都会重录离屏图层
        pulse++
        compose.waitForIdle()
        val afterActiveDraw = firstBackdrop.recordCount
        assertTrue("活跃态内容重绘应实时重录", afterActiveDraw > initialCount)

        // 进入冻结态：再次重绘不再重录
        frozen = true
        compose.waitForIdle()
        val frozenBaseline = firstBackdrop.recordCount
        pulse++
        compose.waitForIdle()
        assertEquals("冻结态内容重绘应跳过离屏重录", frozenBaseline, firstBackdrop.recordCount)

        // 1. 解冻立刻重录
        frozen = false
        compose.waitForIdle()
        val afterUnfreeze = firstBackdrop.recordCount
        assertTrue("解冻后应立即重录一帧", afterUnfreeze > frozenBaseline)

        // 重新冻结
        frozen = true
        compose.waitForIdle()
        val beforeTheme = firstBackdrop.recordCount

        // 2. 深浅色切换在冻结态下也自动重录并更新底色
        val lightColor = firstBackdrop.recordedBackgroundColor
        darkTheme = true
        compose.waitForIdle()
        assertTrue("深浅色切换应强制重录一帧", firstBackdrop.recordCount > beforeTheme)
        assertNotSame(
            "深浅色切换后 recordedBackgroundColor 应更新",
            lightColor,
            firstBackdrop.recordedBackgroundColor,
        )

        // 3. 容器尺寸变化自动重录并更新 recordedSize
        val beforeResize = firstBackdrop.recordCount
        val oldWidthPx = firstBackdrop.recordedSize.width
        boxWidth = 180.dp
        compose.waitForIdle()
        assertTrue("容器尺寸变化应强制重录一帧", firstBackdrop.recordCount > beforeResize)
        assertTrue(
            "尺寸变化后 recordedSize 应更新",
            firstBackdrop.recordedSize.width > oldWidthPx,
        )

        // 4. 退后台再恢复前台（ON_STOP -> ON_RESUME）自动失效并重录
        val beforeResume = firstBackdrop.recordCount
        compose.runOnUiThread {
            lifecycleOwner.registry.handleLifecycleEvent(Lifecycle.Event.ON_PAUSE)
            lifecycleOwner.registry.handleLifecycleEvent(Lifecycle.Event.ON_STOP)
            lifecycleOwner.registry.handleLifecycleEvent(Lifecycle.Event.ON_START)
            lifecycleOwner.registry.handleLifecycleEvent(Lifecycle.Event.ON_RESUME)
        }
        compose.waitForIdle()
        assertTrue("恢复前台后应自动重录至少一帧有效画面", firstBackdrop.recordCount > beforeResume)
        assertNotNull("恢复后坐标依然有效", firstBackdrop.backdropCoordinates)

        // 5. 模拟图形资源重置换出新 PageLayerBackdrop 实例：新实例自动录完首帧并接管坐标
        resetGeneration++
        compose.waitForIdle()
        val secondBackdrop = checkNotNull(backdrop)
        assertNotSame("图形资源重置应产出新的 PageLayerBackdrop", firstBackdrop, secondBackdrop)
        assertTrue("新 PageLayerBackdrop 即使处于 frozen=true 也应先录完首帧", secondBackdrop.hasRecorded)
        assertEquals(1, secondBackdrop.recordCount)
        assertNotNull("新 PageLayerBackdrop 应接管已附着坐标", secondBackdrop.backdropCoordinates)
    }

    @Test
    fun composeClockSettlesAfter150MsEvenAtZeroMotionScale() {
        compose.mainClock.autoAdvance = false
        var backdrop: PageLayerBackdrop? = null
        var frozenObserved = false
        var pulse by mutableIntStateOf(0)
        var messageCount by mutableIntStateOf(1)
        var drawCalls = 0

        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val created = rememberPageBackdrop()
                backdrop = created
                var frozen by remember { mutableStateOf(false) }
                LaunchedEffect(Unit) {
                    val signals = snapshotFlow {
                        val items = List(messageCount) { idx -> UserItem("u$idx", "消息 $idx") }
                        ChatBlurFreezeSignal(
                            isScrolling = false,
                            overlayOpen = false,
                            loadingHistory = false,
                            revealingMarkdown = false,
                            indicatorInGlassBand = false,
                            layout =
                                ChatLayoutSnapshot(
                                    totalItemsCount = items.size,
                                    viewportStartOffset = 0,
                                    viewportEndOffset = 400,
                                    viewportWidth = 300,
                                    viewportHeight = 400,
                                    beforeContentPadding = 0,
                                    afterContentPadding = 0,
                                    visibleItems = emptyList(),
                                ),
                            items = items,
                            shown = items,
                            busy = true,
                            showEmpty = false,
                            earlier = null,
                            earlierState = EarlierState.Idle,
                            status = null,
                            surfaceColor = Color.White,
                            isDark = false,
                            containerSize = IntSize(300, 400),
                            bottomBarHeightPx = 0,
                            findQuery = "",
                            findIndex = -1,
                            editingUserId = null,
                            resumeToken = 0,
                        )
                    }
                    observeChatBlurFrozen(signals).collect {
                        frozen = it
                        frozenObserved = it
                    }
                }
                Box(
                    Modifier.size(120.dp).pageBlurSource(created, frozen = frozen).drawBehind {
                        drawCalls++
                        drawRect(if (pulse % 2 == 0) Color.Cyan else Color.Magenta)
                    },
                )
            }
        }

        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        val recorded = checkNotNull(backdrop)
        assertTrue("首帧渲染后应已完成有效录制", recorded.hasRecorded)
        assertFalse("刚渲染完未满稳定期不应冻结", frozenObserved)

        // 即使 ShotTest 默认 motionScale=0，未满 150ms（推进 100ms + 1 帧）仍未进入冻结态
        compose.mainClock.advanceTimeBy(100)
        compose.waitForIdle()
        assertFalse("动画倍率为 0 时也须等满 150ms 才冻结", frozenObserved)

        // 越过 150ms 并跑完渲染帧后进入冻结态
        compose.mainClock.advanceTimeBy(64)
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertTrue("稳定满 150ms 并完成渲染帧后应进入冻结态", frozenObserved)

        // 冻结后局部重绘照常画到主屏，但不再重录离屏图层
        val countAtFreeze = recorded.recordCount
        val drawsAtFreeze = drawCalls
        compose.runOnUiThread {
            pulse++
            Snapshot.sendApplyNotifications()
        }
        compose.waitForIdle()
        assertTrue("冻结态跳点重绘仍应画到主屏", drawCalls > drawsAtFreeze)
        assertEquals("冻结态跳点重绘不应触发离屏重录", countAtFreeze, recorded.recordCount)

        // 新消息到达立刻解冻并重录（未推进 150ms 稳定期）
        compose.runOnUiThread {
            messageCount++
            Snapshot.sendApplyNotifications()
        }
        compose.waitForIdle()
        assertFalse("新消息到达应立即解冻", frozenObserved)
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertTrue("解冻后应立即重录一帧最新内容", recorded.recordCount > countAtFreeze)
    }

    private class FakeLifecycleOwner : LifecycleOwner {
        val registry =
            LifecycleRegistry(this).apply {
                handleLifecycleEvent(Lifecycle.Event.ON_CREATE)
                handleLifecycleEvent(Lifecycle.Event.ON_START)
                handleLifecycleEvent(Lifecycle.Event.ON_RESUME)
            }

        override val lifecycle: Lifecycle
            get() = registry
    }
}
