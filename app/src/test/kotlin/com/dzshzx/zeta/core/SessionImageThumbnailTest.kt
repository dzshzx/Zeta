package com.dzshzx.zeta.core

import com.dzshzx.zeta.ui.chat.thumbnailRefFor
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertSame
import org.junit.Test

class SessionImageThumbnailTest {
    private val full = SessionImage("/brain/s/transcript.jsonl", "agy-artifact:a.png/1")

    @Test
    fun thumbnailAsksForMaxEdgeAndCachesApart() {
        val thumb = full.copy(maxEdge = 1044)
        assertEquals(1044, ImageStore.sessionImageParams(thumb)["max_edge"]!!.jsonPrimitive.int)
        assertFalse(ImageStore.sessionImageParams(full).containsKey("max_edge"))
        assertNotEquals(full.key, thumb.key)
        assertEquals(full.key, full.copy().key)
        assertNotEquals(full.key, full.copy(ref = "agy-artifact:b.png/1").key)
        assertNotEquals(full.key, full.copy(file = "/brain/t/transcript.jsonl").key)

        val minOnly = full.copy(minEdge = 754)
        val both = full.copy(minEdge = 754, maxEdge = 2262)
        val bothParams = ImageStore.sessionImageParams(both)
        assertEquals(754, bothParams["min_edge"]!!.jsonPrimitive.int)
        assertEquals(2262, bothParams["max_edge"]!!.jsonPrimitive.int)
        assertFalse(ImageStore.sessionImageParams(full).containsKey("min_edge"))
        assertEquals(4, setOf(full.key, thumb.key, minOnly.key, both.key).size)
    }

    @Test
    fun decodeMaxEdgeHonorsMinEdgeWithOrWithoutMaxEdge() {
        assertEquals(2048, ImageStore.decodeMaxEdge(full))
        assertEquals(2048, ImageStore.decodeMaxEdge(full.copy(maxEdge = 1044)))
        assertEquals(2048, ImageStore.decodeMaxEdge(full.copy(minEdge = 754, maxEdge = 1500)))
        assertEquals(2262, ImageStore.decodeMaxEdge(full.copy(minEdge = 754, maxEdge = 2262)))
        assertEquals(4096, ImageStore.decodeMaxEdge(full.copy(minEdge = 754, maxEdge = 0)))
        assertEquals(4096, ImageStore.decodeMaxEdge(full.copy(minEdge = 1800, maxEdge = 6000)))
    }

    @Test
    fun fileImageThumbnailCachesApartAndKeepsFullResolutionDistinct() {
        val file = FileImage("/home/zeta/.cache/zeta/files/1/a.png", version = "v1")
        val thumb = thumbnailRefFor(file, sizePx = 228) as FileImage
        assertEquals(228, thumb.minEdge)
        assertEquals(684, thumb.maxEdge)
        assertNotEquals(file.key, thumb.key)
        assertSame(thumb, thumbnailRefFor(thumb, sizePx = 228))
        assertSame(full, thumbnailRefFor(full, sizePx = 228))
        assertEquals(2262, ImageStore.decodeMaxEdge(file.copy(minEdge = 754, maxEdge = 2262)))
    }
}
