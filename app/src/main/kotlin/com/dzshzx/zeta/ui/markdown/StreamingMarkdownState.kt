package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

@Stable
class StreamingMarkdownState {
    private var holders by mutableIntStateOf(0)

    /** 最近一次交给界面的解析结果，没有时为 null。只在界面线程写。 */
    var snapshot: StreamingGfmSnapshot? by mutableStateOf(null)
        internal set

    val revealCoordinator: RevealCoordinator = RevealCoordinator()

    fun attachContent() {
        holders += 1
    }

    fun detachContent() {
        check(holders > 0) { "detachContent without attachContent" }
        holders -= 1
    }

    internal val inUse: Boolean
        get() = holders > 0

    private data class Target(
        val content: String,
        val streaming: Boolean,
        val style: MarkdownInlineStyle,
    )

    private class Submission(val target: Target, val seq: Long)

    private val targets = Channel<Submission>(Channel.CONFLATED)
    private val session = StreamingGfmParserSession()
    private val sessionLock = Mutex()
    private var nextSeq = 0L

    private var lastTarget: Target? = null
    private var publishedTarget: Target? = null
    private var publishedSeq = -1L

    internal fun submit(content: String, isStreaming: Boolean, style: MarkdownInlineStyle) {
        val target = Target(content, isStreaming, style)
        if (target == lastTarget) return
        lastTarget = target
        targets.trySend(Submission(target, nextSeq++))
    }

    internal suspend fun runParser() {
        try {
            var next: Submission? = null
            while (true) {
                val submission = next ?: targets.receive()
                val target = submission.target
                val result = sessionLock.withLock {
                    withContext(Dispatchers.Default) {
                        session.parse(target.content, !target.streaming, target.style)
                    }
                }
                val newer = targets.tryReceive().getOrNull()
                if (shouldPublish(target, newer?.target)) publish(submission.seq, target, result)
                next = newer
            }
        } finally {
            lastTarget = publishedTarget
        }
    }

    private fun publish(seq: Long, target: Target, result: StreamingGfmSnapshot) {
        if (seq <= publishedSeq) return
        snapshot = result
        publishedTarget = target
        publishedSeq = seq
    }

    private fun shouldPublish(target: Target, newer: Target?): Boolean =
        when {
            newer == null || newer == target -> true
            target.streaming && newer.content.startsWith(target.content) -> true
            else -> false
        }
}

@Stable
class StreamingMarkdownStateCache {
    private val map = mutableStateMapOf<String, StreamingMarkdownState>()

    val states: Map<String, StreamingMarkdownState>
        get() = map

    fun getOrCreate(messageId: String): StreamingMarkdownState =
        map[messageId] ?: StreamingMarkdownState().also { map[messageId] = it }

    suspend fun discardWhenUnused(streamingMessageIds: Set<String>) {
        snapshotFlow {
            map.entries.filter { it.key !in streamingMessageIds && !it.value.inUse }.map { it.key }
        }
            .collect { unused ->
                for (id in unused) {
                    val state = map.remove(id) ?: continue
                    state.snapshot?.let(staticMarkdownDocumentCache::put)
                }
            }
    }
}
