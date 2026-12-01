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
        assertEquals("s:/brain/s/transcript.jsonl:agy-artifact:a.png/1", full.key)
    }
}
