package com.dzshzx.zeta.ui.components

import androidx.compose.ui.geometry.Rect
import org.junit.Assert.assertEquals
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
    fun emptyAreaProducesNoTiles() {
        val tiles = mutableListOf<Rect>()
        forEachOffscreenTile(Rect(10f, 10f, 10f, 100f)) { tiles += it }
        forEachOffscreenTile(Rect(10f, 100f, 100f, 10f)) { tiles += it }
        assertTrue(tiles.isEmpty())
    }
}
