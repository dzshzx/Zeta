package com.dzshzx.zeta.ui.markdown

import android.content.ComponentCallbacks2
import androidx.compose.ui.text.AnnotatedString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class DocumentCacheTest {
    private fun doc(blockCount: Int = 1): MarkdownDocument =
        MarkdownDocument(
            List(blockCount) { idx ->
                MarkdownParagraph(idx, AnnotatedString("b$idx"), emptyList())
            },
        )

    @Test
    fun storesFourHundredShortDocsWithoutEviction() {
        val cache = StaticMarkdownDocumentCache()
        val count = 400
        repeat(count) { i -> cache.store("doc-$i", TestInlineStyle, doc()) }
        assertEquals(count, cache.cachedEntryCountForTest())
        assertEquals(count * 2048, cache.cachedSizeForTest())
        assertNotNull(cache.get("doc-0", TestInlineStyle))
        assertNotNull(cache.get("doc-${count - 1}", TestInlineStyle))
    }

    @Test
    fun capsShortDocsAtFiveHundredTwelveEntries() {
        val cache = StaticMarkdownDocumentCache()
        repeat(600) { i -> cache.store("s-$i", TestInlineStyle, doc()) }
        assertEquals(512, cache.cachedEntryCountForTest())
        assertEquals(1024 * 1024, cache.cachedSizeForTest())
        assertNull("最早的短文档应被淘汰", cache.get("s-0", TestInlineStyle))
        assertNotNull("最新的短文档应保留", cache.get("s-599", TestInlineStyle))
    }

    @Test
    fun sizeOfWeightsBlockCount() {
        val cache = StaticMarkdownDocumentCache()
        // 正文仅 10 字符，但 32 个块 -> 10 + 32 * 128 = 4106 > MIN_WEIGHT(2048)
        cache.store("short-text", TestInlineStyle, doc(blockCount = 32))
        assertEquals(10 + 32 * 128, cache.cachedSizeForTest())
    }

    @Test
    fun onTrimMemoryTrimsToQuarterBudgetOnUiHiddenAndBackground() {
        val cache = StaticMarkdownDocumentCache()
        repeat(512) { i -> cache.store("m-$i", TestInlineStyle, doc()) }
        assertEquals(512, cache.cachedEntryCountForTest())

        // 低级别运行中告警不应裁剪缓存
        @Suppress("DEPRECATION") cache.onTrimMemory(ComponentCallbacks2.TRIM_MEMORY_RUNNING_LOW)
        assertEquals(512, cache.cachedEntryCountForTest())

        // 进入后台（UI_HIDDEN）时裁剪至 BUDGET / 4（256KB -> 128 条短文档）
        cache.onTrimMemory(ComponentCallbacks2.TRIM_MEMORY_UI_HIDDEN)
        assertTrue(cache.cachedSizeForTest() <= 1024 * 1024 / 4)
        assertEquals(128, cache.cachedEntryCountForTest())
        assertNull(cache.get("m-0", TestInlineStyle))
        assertNotNull(cache.get("m-511", TestInlineStyle))

        // 重新填满后，BACKGROUND 也触发裁剪
        repeat(512) { i -> cache.store("b-$i", TestInlineStyle, doc()) }
        assertEquals(512, cache.cachedEntryCountForTest())
        cache.onTrimMemory(ComponentCallbacks2.TRIM_MEMORY_BACKGROUND)
        assertEquals(128, cache.cachedEntryCountForTest())

        // trimForLowMemory() 直接入口验证
        repeat(512) { i -> cache.store("t-$i", TestInlineStyle, doc()) }
        cache.trimForLowMemory()
        assertEquals(128, cache.cachedEntryCountForTest())
    }
}
