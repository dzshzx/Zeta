package com.dzshzx.zeta.ui.markdown

import androidx.collection.LruCache

/**
 * 已完成文档的进程级缓存：按（原文，解析时用的行内样式）找文档，最近最少使用的先淘汰，界面线程查、后台线程存都安全。
 *
 * 容量按原文字符数计：总预算 [BUDGET] 字符，每条至少按预算的 1/96 计重（短文档最多存约 96 条）；超过 [MAX_ENTRY] 字符的文档不进缓存，
 * 免得一份巨型回复挤掉整批小文档。
 */
class StaticMarkdownDocumentCache internal constructor() {
    private data class Key(val content: String, val style: MarkdownInlineStyle)

    private val cache =
        object : LruCache<Key, MarkdownDocument>(BUDGET) {
            override fun sizeOf(key: Key, value: MarkdownDocument): Int =
                maxOf(key.content.length, MIN_WEIGHT)
        }

    fun get(content: String, style: MarkdownInlineStyle): MarkdownDocument? =
        cache[Key(content, style)]

    /** 缓存中是否已有 [content] 对应的已解析文档（不限行内样式），供测试等待后台解析落盘。 */
    internal fun hasContent(content: String): Boolean =
        cache.snapshot().keys.any { it.content == content }

    /** 收下流式输出的终态结果；非终态的直接忽略。 */
    fun put(snapshot: StreamingGfmSnapshot) {
        if (!snapshot.isComplete) return
        store(snapshot.originalSource, snapshot.style, snapshot.document)
    }

    internal fun store(content: String, style: MarkdownInlineStyle, document: MarkdownDocument) {
        if (content.length > MAX_ENTRY) return
        cache.put(Key(content, style), document)
    }

    private companion object {
        const val BUDGET = 512 * 1024
        const val MIN_WEIGHT = BUDGET / 96
        const val MAX_ENTRY = 128 * 1024
    }
}

/** 进程里唯一的静态文档缓存。 */
val staticMarkdownDocumentCache: StaticMarkdownDocumentCache = StaticMarkdownDocumentCache()
