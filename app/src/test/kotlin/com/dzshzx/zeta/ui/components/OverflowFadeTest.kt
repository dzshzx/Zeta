package com.dzshzx.zeta.ui.components

import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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
}
