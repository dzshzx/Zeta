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

    private class HandoffEntry(val owner: Any, val snapshot: StreamingGfmSnapshot)

    private val cache =
        object : LruCache<Key, MarkdownDocument>(BUDGET) {
            override fun sizeOf(key: Key, value: MarkdownDocument): Int =
                maxOf(key.content.length, MIN_WEIGHT)
        }

    // 保留最近几条流式会话的交接快照：超 MAX_ENTRY 的终态回答与刚展开的思考正文切到 StaticMarkdown 时直接复用，不挤占 LRU 预算。
    private val handoffs = ArrayDeque<HandoffEntry>(MAX_HANDOFFS)

    fun get(content: String, style: MarkdownInlineStyle): MarkdownDocument? =
        cache[Key(content, style)]

    internal fun hasContent(content: String): Boolean =
        cache.snapshot().keys.any { it.content == content }

    fun put(snapshot: StreamingGfmSnapshot) {
        if (!snapshot.isComplete) return
        store(snapshot.originalSource, snapshot.style, snapshot.document)
    }

    internal fun recordHandoff(owner: Any, snapshot: StreamingGfmSnapshot) {
        if (snapshot.isComplete) {
            store(snapshot.originalSource, snapshot.style, snapshot.document)
        }
        synchronized(handoffs) {
            val idx = handoffs.indexOfFirst { it.owner === owner }
            if (idx >= 0) handoffs.removeAt(idx)
            else if (handoffs.size >= MAX_HANDOFFS) handoffs.removeFirst()
            handoffs.addLast(HandoffEntry(owner, snapshot))
        }
    }

    internal fun peekHandoff(content: String, style: MarkdownInlineStyle): StreamingGfmSnapshot? =
        synchronized(handoffs) {
            for (i in handoffs.lastIndex downTo 0) {
                val snap = handoffs[i].snapshot
                if (snap.originalSource == content && snap.style == style) return@synchronized snap
            }
            null
        }

    internal fun store(content: String, style: MarkdownInlineStyle, document: MarkdownDocument) {
        if (content.length > MAX_ENTRY) return
        cache.put(Key(content, style), document)
    }

    private companion object {
        const val BUDGET = 512 * 1024
        const val MIN_WEIGHT = BUDGET / 96
        const val MAX_ENTRY = 128 * 1024
        const val MAX_HANDOFFS = 4
    }
}

val staticMarkdownDocumentCache: StaticMarkdownDocumentCache = StaticMarkdownDocumentCache()
