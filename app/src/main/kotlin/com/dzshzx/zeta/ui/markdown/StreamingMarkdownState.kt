package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.filterNotNull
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

    // 滚出屏幕时解析可能刚取走一项就被取消。保留最新目标，重新挂载时只补尚未发布的那一项。
    private val targets = MutableStateFlow<Submission?>(null)
    private val session = StreamingGfmParserSession()
    private val sessionLock = Mutex()
    private var publishedSeq = -1L

    internal fun submit(content: String, isStreaming: Boolean, style: MarkdownInlineStyle) {
        val target = Target(content, isStreaming, style)
        // 解析忙时 StateFlow 只保留最新目标。解析完成后直接追到最新正文，不依赖显现动画的下一帧。
        val previous = targets.value
        if (target != previous?.target)
            targets.value = Submission(target, (previous?.seq ?: -1L) + 1)
    }

    internal suspend fun runParser() {
        targets.filterNotNull().collect { submission ->
            sessionLock.withLock {
                if (submission.seq <= publishedSeq) return@withLock
                val target = submission.target
                val result =
                    withContext(Dispatchers.Default) {
                        session.parse(target.content, !target.streaming, target.style)
                    }
                if (shouldPublish(target, (targets.value ?: submission).target)) {
                    snapshot = result
                    publishedSeq = submission.seq
                }
            }
        }
    }

    private fun shouldPublish(target: Target, newer: Target): Boolean =
        newer == target || target.streaming && newer.content.startsWith(target.content)
}

@Stable
class StreamingMarkdownStateCache {
    private val backing = LinkedHashMap<String, StreamingMarkdownState>()
    private var revision by mutableIntStateOf(0)

    val states: Map<String, StreamingMarkdownState>
        get() {
            revision
            return backing
        }

    fun getOrCreate(messageId: String): StreamingMarkdownState =
        backing[messageId] ?: StreamingMarkdownState().also { backing[messageId] = it }

    suspend fun discardWhenUnused(streamingMessageIds: Set<String>) {
        snapshotFlow {
            revision
            backing.entries
                .filter { it.key !in streamingMessageIds && !it.value.inUse }
                .map { it.key }
        }
            .collect { unused ->
                var removedAny = false
                for (id in unused) {
                    val state = backing.remove(id) ?: continue
                    removedAny = true
                    staticMarkdownDocumentCache.removeIncompleteHandoff(state)
                    state.snapshot?.let(staticMarkdownDocumentCache::put)
                }
                if (removedAny) revision++
            }
    }
}
