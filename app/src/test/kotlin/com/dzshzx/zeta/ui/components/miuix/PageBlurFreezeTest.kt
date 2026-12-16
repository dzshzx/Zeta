package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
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
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.click
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.ui.ComposeUiTest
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
import org.robolectric.annotation.GraphicsMode

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PageBlurFreezeTest : ComposeUiTest() {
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

        pulse++
        compose.waitForIdle()
        val afterActiveDraw = firstBackdrop.recordCount
        assertTrue("活跃态内容重绘应实时重录", afterActiveDraw > initialCount)

        frozen = true
        compose.waitForIdle()
        val frozenBaseline = firstBackdrop.recordCount
        pulse++
        compose.waitForIdle()
        assertEquals("冻结态内容重绘应跳过离屏重录", frozenBaseline, firstBackdrop.recordCount)

        frozen = false
        compose.waitForIdle()
        val afterUnfreeze = firstBackdrop.recordCount
        assertTrue("解冻后应立即重录一帧", afterUnfreeze > frozenBaseline)

        frozen = true
        compose.waitForIdle()
        val beforeTheme = firstBackdrop.recordCount

        val lightColor = firstBackdrop.recordedBackgroundColor
        darkTheme = true
        compose.waitForIdle()
        assertTrue("深浅色切换应强制重录一帧", firstBackdrop.recordCount > beforeTheme)
        assertNotSame(
            "深浅色切换后 recordedBackgroundColor 应更新",
            lightColor,
            firstBackdrop.recordedBackgroundColor,
        )

        val beforeResize = firstBackdrop.recordCount
        val oldWidthPx = firstBackdrop.recordedSize.width
        boxWidth = 180.dp
        compose.waitForIdle()
        assertTrue("容器尺寸变化应强制重录一帧", firstBackdrop.recordCount > beforeResize)
        assertTrue(
            "尺寸变化后 recordedSize 应更新",
            firstBackdrop.recordedSize.width > oldWidthPx,
        )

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

        compose.mainClock.advanceTimeBy(100)
        compose.waitForIdle()
        assertFalse("动画倍率为 0 时也须等满 150ms 才冻结", frozenObserved)

        compose.mainClock.advanceTimeBy(64)
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertTrue("稳定满 150ms 并完成渲染帧后应进入冻结态", frozenObserved)

        val countAtFreeze = recorded.recordCount
        val drawsAtFreeze = drawCalls
        compose.runOnUiThread {
            pulse++
            Snapshot.sendApplyNotifications()
        }
        compose.waitForIdle()
        assertTrue("冻结态跳点重绘仍应画到主屏", drawCalls > drawsAtFreeze)
        assertEquals("冻结态跳点重绘不应触发离屏重录", countAtFreeze, recorded.recordCount)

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

    @Test
    fun parentBackdropStaysFrozenWhileChildSkipsAndInvalidatesOnChildRerecord() {
        var parentBackdrop: PageLayerBackdrop? = null
        var childBackdrop: PageLayerBackdrop? = null
        var childFrozen by mutableStateOf(true)
        var pulse by mutableIntStateOf(0)

        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val parent = rememberPageBackdrop()
                parentBackdrop = parent
                Box(Modifier.size(160.dp).pageBlurSource(parent, frozen = true)) {
                    PageBlurHost(parent) {
                        val child =
                            rememberPageBackdrop(
                                parent = LocalPageBackdrop.current as? PageLayerBackdrop,
                            )
                        childBackdrop = child
                        Box(
                            Modifier.size(120.dp)
                                .pageBlurSource(child, frozen = childFrozen)
                                .drawBehind {
                                    drawRect(if (pulse % 2 == 0) Color.Red else Color.Blue)
                                },
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        val parent = checkNotNull(parentBackdrop)
        val child = checkNotNull(childBackdrop)
        assertTrue("父背景应完成首帧有效录制", parent.hasRecorded)
        assertTrue("子背景应完成首帧有效录制", child.hasRecorded)
        val parentBaseline = parent.recordCount
        val childBaseline = child.recordCount

        pulse++
        compose.waitForIdle()
        assertEquals("子背景冻结态重绘不应触发重录", childBaseline, child.recordCount)
        assertEquals("子背景未重录时父背景不应被连带失效", parentBaseline, parent.recordCount)

        childFrozen = false
        pulse++
        compose.waitForIdle()
        assertTrue("子背景解冻重绘后应重录", child.recordCount > childBaseline)
        assertTrue("子背景重录应联动失效并促使冻结中的父背景重录", parent.recordCount > parentBaseline)
    }

    @Test
    fun miuixPageFreezesAfter150MsAndUnfreezesOnLayoutOrInteraction() {
        compose.mainClock.autoAdvance = false
        var pageBackdrop: PageLayerBackdrop? = null
        var itemCount by mutableIntStateOf(2)
        var pulse by mutableIntStateOf(0)
        var drawCalls = 0

        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                MiuixPage(title = "二级页测试", modifier = Modifier.testTag("miuix_page_root")) {
                    items(itemCount, key = { it }) { index ->
                        if (index == 0) {
                            pageBackdrop = LocalPageBackdrop.current as? PageLayerBackdrop
                        }
                        Box(
                            Modifier.fillMaxWidth().height(48.dp).drawBehind {
                                if (index == 0) {
                                    drawCalls++
                                    drawRect(if (pulse % 2 == 0) Color.Cyan else Color.Magenta)
                                }
                            },
                        )
                    }
                }
            }
        }

        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        val recorded = checkNotNull(pageBackdrop) { "MiuixPage 应通过 LocalPageBackdrop 提供页面背景" }
        assertTrue("首帧渲染后应已完成有效录制", recorded.hasRecorded)
        assertFalse("刚渲染完未满稳定期不应冻结", recorded.isFrozen)

        compose.mainClock.advanceTimeBy(164)
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertTrue("二级页静止满 150ms 后应自动冻结", recorded.isFrozen)

        val countAtFreeze = recorded.recordCount
        val drawsAtFreeze = drawCalls
        compose.runOnUiThread {
            pulse++
            Snapshot.sendApplyNotifications()
        }
        compose.waitForIdle()
        assertTrue("冻结态页内局部重绘仍应画到主屏", drawCalls > drawsAtFreeze)
        assertEquals("冻结态页内重绘不应触发整页离屏重录", countAtFreeze, recorded.recordCount)

        compose.runOnUiThread {
            itemCount++
            Snapshot.sendApplyNotifications()
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertTrue("列表布局变化首帧应立即重录一帧", recorded.recordCount > countAtFreeze)
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertFalse("列表布局变化后应立即解冻", recorded.isFrozen)

        compose.mainClock.advanceTimeBy(164)
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertTrue("布局变化稳定后应重新冻结", recorded.isFrozen)
        val countBeforeTouch = recorded.recordCount
        compose.onNodeWithTag("miuix_page_root").performTouchInput { click() }
        compose.waitForIdle()
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertFalse("用户点击页面后应立即解冻", recorded.isFrozen)
        assertTrue("触摸解冻后应重录最新画面", recorded.recordCount > countBeforeTouch)
    }

    @Test
    fun staticBlurFrozenUnfreezesOnBlockedAndExtraKeyChange() {
        compose.mainClock.autoAdvance = false
        var backdrop: PageLayerBackdrop? = null
        var blocked by mutableStateOf(true)
        var offsetKey by mutableIntStateOf(0)
        var pulse by mutableIntStateOf(0)

        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val created = rememberPageBackdrop()
                backdrop = created
                val interaction = remember { BlurInteractionTracker() }
                val frozen =
                    rememberStaticBlurFrozen(
                        backdrop = created,
                        interaction = interaction,
                        blocked = { blocked },
                        extraKey = { offsetKey },
                    )
                Box(
                    Modifier.size(120.dp)
                        .trackBlurInteraction(interaction)
                        .pageBlurSource(created, frozen = frozen)
                        .drawBehind {
                            drawRect(if (pulse % 2 == 0) Color.Green else Color.Yellow)
                        },
                )
            }
        }

        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        val recorded = checkNotNull(backdrop)
        compose.mainClock.advanceTimeBy(200)
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertFalse("blocked 为真时持续超过稳定期也绝不冻结", recorded.isFrozen)

        compose.runOnUiThread {
            blocked = false
            Snapshot.sendApplyNotifications()
        }
        compose.mainClock.advanceTimeBy(164)
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertTrue("解除阻断并静置满 150ms 后应冻结", recorded.isFrozen)

        val countAtFreeze = recorded.recordCount
        compose.runOnUiThread {
            pulse++
            Snapshot.sendApplyNotifications()
        }
        compose.waitForIdle()
        assertEquals("静态容器冻结态局部重绘应跳过离屏重录", countAtFreeze, recorded.recordCount)

        compose.runOnUiThread {
            offsetKey = 120
            Snapshot.sendApplyNotifications()
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertFalse("extraKey 变化应立即解冻", recorded.isFrozen)
        assertTrue("解冻后应重录一帧", recorded.recordCount > countAtFreeze)
    }

    @Test
    fun miuixPageBlurExtraKeyStaysFrozenWhenUnusedAndUnfreezesWhenSubscribed() {
        compose.mainClock.autoAdvance = false
        var backdrop: PageLayerBackdrop? = null
        var expanded by mutableStateOf(false)
        var liveToken by mutableIntStateOf(0)

        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                MiuixPage(
                    title = "子代理详情",
                    blurExtraKey = { if (expanded) liveToken else null },
                ) {
                    item(key = "probe") {
                        backdrop = LocalPageBackdrop.current as? PageLayerBackdrop
                        Box(Modifier.fillMaxWidth().height(120.dp))
                    }
                }
            }
        }

        compose.mainClock.advanceTimeBy(164)
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        val recorded = checkNotNull(backdrop)
        assertTrue("稳定后 MiuixPage 应进入冻结态", recorded.isFrozen)
        val countAtFreeze = recorded.recordCount

        compose.runOnUiThread {
            liveToken++
            Snapshot.sendApplyNotifications()
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertTrue("未展开时后台增量不应打断 MiuixPage 冻结", recorded.isFrozen)
        assertEquals(countAtFreeze, recorded.recordCount)

        compose.runOnUiThread {
            expanded = true
            Snapshot.sendApplyNotifications()
        }
        compose.mainClock.advanceTimeBy(164)
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertTrue("展开后无新增量时静置满 150ms 重新冻结", recorded.isFrozen)
        val countAfterExpandSettle = recorded.recordCount

        compose.runOnUiThread {
            liveToken++
            Snapshot.sendApplyNotifications()
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertFalse("展开后实时增量变化应立即解冻", recorded.isFrozen)
        assertTrue("解冻后应重录最新画面", recorded.recordCount > countAfterExpandSettle)
    }

    @Test
    fun siblingRedrawDoesNotRerecordActiveBackdrop() {
        var backdrop: PageLayerBackdrop? = null
        var siblingPulse by mutableIntStateOf(0)
        var siblingDraws = 0

        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val created = rememberPageBackdrop()
                backdrop = created
                Box(Modifier.size(160.dp)) {
                    Box(Modifier.size(120.dp).pageBlurSource(created, frozen = false))
                    Box(
                        Modifier.size(40.dp).drawBehind {
                            siblingDraws++
                            drawRect(if (siblingPulse % 2 == 0) Color.Red else Color.Blue)
                        },
                    )
                }
            }
        }
        compose.waitForIdle()

        val recorded = checkNotNull(backdrop)
        val initialCount = recorded.recordCount
        assertEquals("首帧应录制一次活跃背景", 1, initialCount)

        val drawsBefore = siblingDraws
        repeat(3) {
            siblingPulse++
            compose.waitForIdle()
        }
        assertTrue("同级控件重绘应正常执行", siblingDraws > drawsBefore)
        assertEquals("未冻结时同级控件重绘不应牵连页面背景重复录制", initialCount, recorded.recordCount)
    }

    @Test
    fun frozenBackdropDetachesSnapshotAndRestoresLiveLayerOnUnfreeze() {
        var backdrop: PageLayerBackdrop? = null
        var frozen by mutableStateOf(false)
        var pulse by mutableIntStateOf(0)

        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val created = rememberPageBackdrop()
                backdrop = created
                Box(
                    Modifier.size(120.dp).pageBlurSource(created, frozen = frozen).drawBehind {
                        drawRect(if (pulse % 2 == 0) Color.Green else Color.Yellow)
                    },
                )
            }
        }
        compose.waitForIdle()

        val recorded = checkNotNull(backdrop)
        assertFalse("活跃态不应持有冻结快照", recorded.isDetachedFrozen)
        val countBeforeFreeze = recorded.recordCount

        frozen = true
        compose.waitForIdle()
        assertTrue("进入冻结态后应切换为独立硬件快照以断开子 RenderNode 脏传播", recorded.isDetachedFrozen)
        assertEquals("切换为冻结快照不应计为新的内容录制", countBeforeFreeze, recorded.recordCount)

        pulse++
        compose.waitForIdle()
        assertTrue("冻结态内容重绘后仍保持快照隔离", recorded.isDetachedFrozen)
        assertEquals("冻结态内容重绘不应增加录制次数", countBeforeFreeze, recorded.recordCount)

        frozen = false
        compose.waitForIdle()
        assertFalse("解冻后应清除冻结快照并恢复实时录制", recorded.isDetachedFrozen)
        assertTrue("解冻后应立刻重录实时图层", recorded.recordCount > countBeforeFreeze)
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
