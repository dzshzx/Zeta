package com.dzshzx.zeta.core

import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Test

/** 会话记录里的图要缩略图时：取的时候带 max_edge，缓存和原图分开；原图的取法不变。 */
class SessionImageThumbnailTest {
    private val full = SessionImage("/brain/s/transcript.jsonl", "agy-artifact:a.png/1")

    @Test
    fun thumbnailAsksForMaxEdgeAndCachesApart() {
        val thumb = full.copy(maxEdge = 1044)
        assertEquals(1044, ImageStore.sessionImageParams(thumb)["max_edge"]!!.jsonPrimitive.int)
        assertFalse(ImageStore.sessionImageParams(full).containsKey("max_edge"))
        assertNotEquals(full.key, thumb.key)
        // 缓存键跟着取法走：同一张图同一种取法是同一个键，换一张图就不是
        assertEquals(full.key, full.copy().key)
        assertNotEquals(full.key, full.copy(ref = "agy-artifact:b.png/1").key)
        assertNotEquals(full.key, full.copy(file = "/brain/t/transcript.jsonl").key)

        // 按短边 min_edge + 安全上限 max_edge 取缩略图时同时透传两个参数，且四种缓存键互不冲突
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
}
