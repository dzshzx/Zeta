package com.dzshzx.zeta.ui.markdown

import android.content.ComponentCallbacks2
import androidx.collection.LruCache
import java.lang.ref.WeakReference

/**
 * 已完成文档的进程级缓存：按（原文，解析时用的行内样式）找文档，最近最少使用的先淘汰，界面线程查、后台线程存都安全。
 *
 * 容量按原文字符数与块数计重：总预算 [BUDGET]，每条按 `max(原文字符数 + 块数 * 128, MIN_WEIGHT)` 计重（短文档硬顶 512 条）； 超过
 * [MAX_ENTRY] 字符的文档不进缓存，免得一份巨型回复挤掉整批小文档。另保留分层的有界流式交接槽（[completeHandoffs] 与
 * [incompleteHandoffs]），owner 用弱引用去重， 避免强引用已回收的 [StreamingMarkdownState]。
 */
class StaticMarkdownDocumentCache internal constructor() {
    private data class Key(val content: String, val style: MarkdownInlineStyle)

    private class HandoffEntry(owner: Any, val snapshot: StreamingGfmSnapshot) {
        val ownerRef = WeakReference(owner)
    }

    private val cache =
        object : LruCache<Key, MarkdownDocument>(BUDGET) {
            override fun sizeOf(key: Key, value: MarkdownDocument): Int =
                maxOf(key.content.length + value.blocks.size * BLOCK_WEIGHT, MIN_WEIGHT)
        }

    // 超 MAX_ENTRY 的终态交接与未完成流式交接分槽保存，防止高频未完成快照把超大终态回答挤出交接区。
    private val completeHandoffs = ArrayDeque<HandoffEntry>(MAX_COMPLETE_HANDOFFS)
    private val incompleteHandoffs = ArrayDeque<HandoffEntry>(MAX_INCOMPLETE_HANDOFFS)
    private val handoffLock = Any()

    fun get(content: String, style: MarkdownInlineStyle): MarkdownDocument? =
        cache[Key(content, style)] ?: findIn(completeHandoffs, content, style)?.document

    internal fun hasContent(content: String): Boolean =
        cache.snapshot().keys.any { it.content == content } ||
            synchronized(handoffLock) {
                completeHandoffs.any { it.snapshot.originalSource == content }
            }

    fun put(snapshot: StreamingGfmSnapshot) {
        if (!snapshot.isComplete) return
        store(snapshot.originalSource, snapshot.style, snapshot.document)
    }

    internal fun recordHandoff(owner: Any, snapshot: StreamingGfmSnapshot) {
        if (snapshot.isComplete) {
            store(snapshot.originalSource, snapshot.style, snapshot.document)
            synchronized(handoffLock) {
                removeByOwner(incompleteHandoffs, owner)
                if (snapshot.originalSource.length > MAX_ENTRY) {
                    upsert(completeHandoffs, MAX_COMPLETE_HANDOFFS, owner, snapshot)
                } else {
                    removeByOwner(completeHandoffs, owner)
                }
            }
            return
        }
        synchronized(handoffLock) {
            upsert(incompleteHandoffs, MAX_INCOMPLETE_HANDOFFS, owner, snapshot)
        }
    }

    internal fun removeIncompleteHandoff(owner: Any) {
        synchronized(handoffLock) { removeByOwner(incompleteHandoffs, owner) }
    }

    internal fun peekHandoff(content: String, style: MarkdownInlineStyle): StreamingGfmSnapshot? =
        synchronized(handoffLock) {
            findInLocked(completeHandoffs, content, style)
                ?: findInLocked(incompleteHandoffs, content, style)
        }

    internal fun store(content: String, style: MarkdownInlineStyle, document: MarkdownDocument) {
        if (content.length > MAX_ENTRY) return
        cache.put(Key(content, style), document)
    }

    fun onTrimMemory(level: Int) {
        if (
            level >= ComponentCallbacks2.TRIM_MEMORY_BACKGROUND ||
                level == ComponentCallbacks2.TRIM_MEMORY_UI_HIDDEN
        ) {
            trimForLowMemory()
        }
    }

    internal fun trimForLowMemory() {
        cache.trimToSize(BUDGET / 4)
    }

    internal fun cachedSizeForTest(): Int = cache.size()

    internal fun cachedEntryCountForTest(): Int = cache.snapshot().size

    private fun findIn(
        deque: ArrayDeque<HandoffEntry>,
        content: String,
        style: MarkdownInlineStyle,
    ): StreamingGfmSnapshot? = synchronized(handoffLock) { findInLocked(deque, content, style) }

    private fun findInLocked(
        deque: ArrayDeque<HandoffEntry>,
        content: String,
        style: MarkdownInlineStyle,
    ): StreamingGfmSnapshot? {
        for (i in deque.lastIndex downTo 0) {
            val snap = deque[i].snapshot
            if (snap.originalSource == content && snap.style == style) return snap
        }
        return null
    }

    private fun removeByOwner(deque: ArrayDeque<HandoffEntry>, owner: Any) {
        val it = deque.iterator()
        while (it.hasNext()) {
            val current = it.next().ownerRef.get()
            if (current == null || current === owner) it.remove()
        }
    }

    private fun upsert(
        deque: ArrayDeque<HandoffEntry>,
        limit: Int,
        owner: Any,
        snapshot: StreamingGfmSnapshot,
    ) {
        removeByOwner(deque, owner)
        while (deque.size >= limit) deque.removeFirst()
        deque.addLast(HandoffEntry(owner, snapshot))
    }

    private companion object {
        const val BUDGET = 1024 * 1024
        const val MIN_WEIGHT = 2048
        const val BLOCK_WEIGHT = 128
        const val MAX_ENTRY = 128 * 1024
        const val MAX_COMPLETE_HANDOFFS = 2
        const val MAX_INCOMPLETE_HANDOFFS = 4
    }
}

val staticMarkdownDocumentCache: StaticMarkdownDocumentCache = StaticMarkdownDocumentCache()
