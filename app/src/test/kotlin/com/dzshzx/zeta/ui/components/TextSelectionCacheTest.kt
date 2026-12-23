package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test

class TextSelectionCacheTest : ComposeUiTest() {
    @Test
    fun longPressBlockerTracksConcurrentPointersIndependently() {
        val blocker = SelectionLongPressBlocker()
        blocker.block(10L)
        blocker.block(20L)
        assertTrue("首指不应被第二指写入覆盖", blocker.consumeIfBlocked(10L))
        assertFalse("消费后同一指针不得二次命中", blocker.consumeIfBlocked(10L))
        assertTrue("第二指仍保持阻断态", blocker.consumeIfBlocked(20L))
        blocker.block(30L)
        blocker.clear(30L)
        assertFalse("clear 后不得再命中", blocker.consumeIfBlocked(30L))
    }

    @Test
    fun registryCachesBlockOrderAndInvalidatesOnRegisterUnregisterAndLayoutChanges() {
        lateinit var registry: SelectableBlockRegistry
        lateinit var containerCoords: LayoutCoordinates
        var blockCount by mutableIntStateOf(24)
        var firstBlockPrefix by mutableStateOf("block01")
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                TextSelectionContainer(
                    Modifier.fillMaxSize().onGloballyPositioned { containerCoords = it },
                ) {
                    registry = checkNotNull(LocalSelectableBlockRegistry.current)
                    Column(Modifier.fillMaxWidth().padding(16.dp)) {
                        for (i in 1..blockCount) {
                            val label =
                                if (i == 1) "$firstBlockPrefix sample line"
                                else "block%02d sample line".format(i)
                            SelectableText(label, TextStyle.Default)
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        val firstBounds = compose.onNodeWithText("$firstBlockPrefix sample line").getBoundsInRoot()
        val lastBounds = compose.onNodeWithText("block24 sample line").getBoundsInRoot()
        val anchorLocal =
            with(compose.density) {
                Offset(
                    (firstBounds.left + 12.dp).toPx(),
                    ((firstBounds.top + firstBounds.bottom) / 2).toPx(),
                )
            }
        val anchorWindow = containerCoords.localToWindow(anchorLocal)
        val endLocal =
            with(compose.density) {
                Offset(
                    (lastBounds.left + 40.dp).toPx(),
                    ((lastBounds.top + lastBounds.bottom) / 2).toPx(),
                )
            }
        val endWindow = containerCoords.localToWindow(endLocal)

        val beforeResolve = registry.sortCount
        val anchor = registry.resolveAnchor(containerCoords, anchorWindow)
        assertNotNull("长按锚点应命中首块单词", anchor)
        assertEquals("resolveAnchor 应排序一次并刷新缓存", beforeResolve + 1, registry.sortCount)

        // cacheAligned = true：连续 20 次移动只复用缓存，不再重排
        var lastRange = anchor!!.globalFallbackRange
        for (step in 1..20) {
            val f = step / 20f
            val pos =
                Offset(
                    anchorWindow.x + (endWindow.x - anchorWindow.x) * f,
                    anchorWindow.y + (endWindow.y - anchorWindow.y) * f,
                )
            val range = registry.globalRangeFor(containerCoords, anchor, pos)
            assertNotNull(range)
            lastRange = range!!
        }
        assertTrue("拖选区间应随移动向后扩展", lastRange.length > anchor.globalFallbackRange.length)
        assertEquals("缓存命中期间 20 次移动应只排 1 次", beforeResolve + 1, registry.sortCount)

        // invalidate() 后下一次移动重排一次，之后继续命中缓存
        registry.invalidate()
        registry.globalRangeFor(containerCoords, anchor, endWindow)
        assertEquals("invalidate() 后下一次 globalRangeFor 应重排", beforeResolve + 2, registry.sortCount)
        registry.globalRangeFor(containerCoords, anchor, anchorWindow)
        assertEquals("重排后再次移动应命中缓存", beforeResolve + 2, registry.sortCount)

        // register 新增块后缓存失效
        compose.runOnUiThread { blockCount = 26 }
        compose.waitForIdle()
        registry.globalRangeFor(containerCoords, anchor, endWindow)
        assertEquals("register 新增块后应重排", beforeResolve + 3, registry.sortCount)

        // unregister 移除块后缓存失效
        compose.runOnUiThread { blockCount = 24 }
        compose.waitForIdle()
        registry.globalRangeFor(containerCoords, anchor, endWindow)
        assertEquals("unregister 移除块后应重排", beforeResolve + 4, registry.sortCount)

        // onTextLayout / onPlaced 变化后缓存失效
        compose.runOnUiThread { firstBlockPrefix = "updated01" }
        compose.waitForIdle()
        registry.globalRangeFor(containerCoords, anchor, endWindow)
        assertEquals("文本布局变化触发 invalidate 后应重排", beforeResolve + 5, registry.sortCount)

        // cacheAligned = false（对应 scrollsInternally = true）每次移动都现算重排
        registry.cacheAligned = false
        val beforeUncached = registry.sortCount
        repeat(4) { step ->
            val pos =
                Offset(
                    anchorWindow.x + (endWindow.x - anchorWindow.x) * ((step + 1) / 4f),
                    anchorWindow.y + (endWindow.y - anchorWindow.y) * ((step + 1) / 4f),
                )
            registry.globalRangeFor(containerCoords, anchor, pos)
        }
        assertEquals("cacheAligned = false 时每次移动都应现算重排", beforeUncached + 4, registry.sortCount)
    }
}
