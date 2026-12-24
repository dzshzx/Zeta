package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.gestures.BringIntoViewSpec
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class OverflowFadeTest {
    @Test
    fun normalViewportUsesSingleOffscreenTile() {
        val area = Rect(0f, 0f, 1080f, 2400f)
        val tiles = mutableListOf<Rect>()
        forEachOffscreenTile(area) { tiles += it }
        assertEquals(listOf(area), tiles)
    }

    @Test
    fun oversizedTallContentSplitsIntoBoundedTiles() {
        val area = Rect(0f, 0f, 1080f, 19_000f)
        val tiles = mutableListOf<Rect>()
        forEachOffscreenTile(area) { tiles += it }
        assertEquals(5, tiles.size)
        for (tile in tiles) {
            assertTrue(tile.width <= MaxOffscreenTilePx)
            assertTrue(tile.height <= MaxOffscreenTilePx)
        }
        assertEquals(0f, tiles.first().top, 0f)
        assertEquals(19_000f, tiles.last().bottom, 0f)
        for (i in 1 until tiles.size) {
            assertEquals(tiles[i - 1].bottom, tiles[i].top, 0f)
        }
    }

    @Test
    fun oversizedWideAndOffsetAreaSplitsIntoBoundedGrid() {
        val area = Rect(120f, 300f, 9_500f, 9_000f)
        val tiles = mutableListOf<Rect>()
        forEachOffscreenTile(area) { tiles += it }
        assertEquals(9, tiles.size)
        assertEquals(120f, tiles.first().left, 0f)
        assertEquals(300f, tiles.first().top, 0f)
        assertEquals(9_500f, tiles.last().right, 0f)
        assertEquals(9_000f, tiles.last().bottom, 0f)
        for (tile in tiles) {
            assertTrue(tile.width <= MaxOffscreenTilePx)
            assertTrue(tile.height <= MaxOffscreenTilePx)
        }
    }

    @Test
    fun emptyAreaProducesNoTiles() {
        val tiles = mutableListOf<Rect>()
        forEachOffscreenTile(Rect(10f, 10f, 10f, 100f)) { tiles += it }
        forEachOffscreenTile(Rect(10f, 100f, 100f, 10f)) { tiles += it }
        assertTrue(tiles.isEmpty())
    }

    @Test
    fun tileOverlapsFadeSkipsMiddleTilesOutsideFadeBands() {
        val extent = 12_000f
        assertTrue(tileOverlapsFade(0f, 4096f, extent, startFade = 48f, endFade = 48f))
        assertFalse(tileOverlapsFade(4096f, 8192f, extent, startFade = 48f, endFade = 48f))
        assertTrue(tileOverlapsFade(8192f, 12_000f, extent, startFade = 48f, endFade = 48f))
        assertFalse(tileOverlapsFade(0f, 4096f, extent, startFade = 0f, endFade = 48f))
        assertFalse(tileOverlapsFade(8192f, 12_000f, extent, startFade = 48f, endFade = 0.5f))
    }

    @Test
    fun solidFadeBranchOnlyRunsWhenFadeColorSpecified() {
        assertFalse(shouldUseSolidFadeOverlay(Color.Unspecified))
        assertTrue(shouldUseSolidFadeOverlay(Color.Black))
        assertTrue(shouldUseSolidFadeOverlay(Color(0xFFF7F7F7)))
    }

    @Test
    fun paddedBringIntoViewScrollKeepsInputChromeClearOfFadeZoneAndClampsTinyViewports() {
        // 常规视口 300px，光标行 66px 贴在底边（offset=230, bottom=296）：
        // 须额外向下滚出 bottomClearance=144px，使底部 48dp 外框与留白完整避开 16dp 渐隐带
        assertEquals(
            140f,
            calculatePaddedBringIntoViewScroll(
                offset = 230f,
                size = 66f,
                containerSize = 300f,
                topClearancePx = 48f,
                bottomClearancePx = 144f,
            ),
            0.01f,
        )

        // 已经在安全区内（top >= 48, bottom <= 156）：不触发多余滚动
        assertEquals(
            0f,
            calculatePaddedBringIntoViewScroll(
                offset = 60f,
                size = 66f,
                containerSize = 300f,
                topClearancePx = 48f,
                bottomClearancePx = 144f,
            ),
            0.01f,
        )

        // 贴近顶边（offset=10 < topClearance=48）：向上滚出顶部渐隐带
        assertEquals(
            -38f,
            calculatePaddedBringIntoViewScroll(
                offset = 10f,
                size = 66f,
                containerSize = 300f,
                topClearancePx = 48f,
                bottomClearancePx = 144f,
            ),
            0.01f,
        )

        // 极矮视口 120px 放不下 48+144 留白：按剩余 54px 等比收窄（top=13.5, bottom=40.5），绝不把顶边推出视口
        val tinyScroll =
            calculatePaddedBringIntoViewScroll(
                offset = 54f,
                size = 66f,
                containerSize = 120f,
                topClearancePx = 48f,
                bottomClearancePx = 144f,
            )
        assertEquals(40.5f, tinyScroll, 0.01f)
        assertTrue(54f - tinyScroll >= 0f)

        // 目标高度超过整个视口且已覆盖视口时不抖动
        assertEquals(
            0f,
            calculatePaddedBringIntoViewScroll(
                offset = -20f,
                size = 200f,
                containerSize = 120f,
                topClearancePx = 48f,
                bottomClearancePx = 144f,
            ),
            0.01f,
        )
    }

    @Test
    fun scopedBringIntoViewDelegatesWhenViewportDiffersOrUnmeasured() {
        val fallback =
            object : BringIntoViewSpec {
                override fun calculateScrollDistance(
                    offset: Float,
                    size: Float,
                    containerSize: Float,
                ): Float = 0f
            }
        // 视口尺寸匹配（300px）时应用净空滚动
        assertEquals(
            140f,
            calculateScopedPaddedBringIntoViewScroll(
                fallback = fallback,
                viewportSizePx = 300,
                offset = 230f,
                size = 66f,
                containerSize = 300f,
                topClearancePx = 48f,
                bottomClearancePx = 144f,
            ),
            0.01f,
        )
        // 嵌套横向/多行滚动容器尺寸（80px）与外层视口（300px）不同：透传给父级 fallback
        assertEquals(
            0f,
            calculateScopedPaddedBringIntoViewScroll(
                fallback = fallback,
                viewportSizePx = 300,
                offset = 50f,
                size = 20f,
                containerSize = 80f,
                topClearancePx = 48f,
                bottomClearancePx = 144f,
            ),
            0.01f,
        )
        // 尚未完成测量（viewportSizePx = 0）时安全回退给父级 fallback
        assertEquals(
            0f,
            calculateScopedPaddedBringIntoViewScroll(
                fallback = fallback,
                viewportSizePx = 0,
                offset = 230f,
                size = 66f,
                containerSize = 300f,
                topClearancePx = 48f,
                bottomClearancePx = 144f,
            ),
            0.01f,
        )
    }

    @Test
    fun retainedWhileHolderKeepsDuringExitAndClearsImmediatelyAfter() {
        val holder = RetainedWhileHolder<String>()
        assertNull(holder.update(null, keepWhenNull = false))
        assertEquals("conv-a", holder.update("conv-a", keepWhenNull = true))
        assertEquals("conv-a", holder.update(null, keepWhenNull = true))
        assertNull(holder.update(null, keepWhenNull = false))
        assertNull(holder.value)
        assertEquals("conv-b", holder.update("conv-b", keepWhenNull = false))
    }
}
