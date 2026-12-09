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

/**
 * 一条正在流式输出（或刚结束还在收尾）的回答的状态：解析会话（块复用）、最近交给界面的解析结果、逐字显现进度。 由 [StreamingMarkdownStateCache] 按消息 id
 * 保留，条目被回收再挂上时直接接着用，不重新解析、不重播。
 */
@Stable
class StreamingMarkdownState {
    private var holders by mutableIntStateOf(0)

    /** 最近一次交给界面的解析结果，没有时为 null。只在界面线程写。 */
    var snapshot: StreamingGfmSnapshot? by mutableStateOf(null)
        internal set

    val revealCoordinator: RevealCoordinator = RevealCoordinator()

    /** 显示流式排版的条目占着这份状态（组合期间成对调用）。 */
    fun attachContent() {
        holders += 1
    }

    fun detachContent() {
        check(holders > 0) { "detachContent without attachContent" }
        holders -= 1
    }

    /** 有没有条目占着；快照状态，变化能触发 [StreamingMarkdownStateCache.discardWhenUnused] 重新判断。 */
    internal val inUse: Boolean
        get() = holders > 0

    private data class Target(
        val content: String,
        val streaming: Boolean,
        val style: MarkdownInlineStyle,
    )

    /** 交给消费者的一个目标，[seq] 是交出的先后：同一份状态被两处同时组合、各跑一个消费者时，靠它丢掉比已发布结果旧的。 */
    private class Submission(val target: Target, val seq: Long)

    /** 解析目标：合并通道，来不及处理的旧目标被新目标覆盖。 */
    private val targets = Channel<Submission>(Channel.CONFLATED)
    private val session = StreamingGfmParserSession()
    private val sessionLock = Mutex()
    private var nextSeq = 0L

    /** 最近交出去的目标，和已发布结果对应的目标与序号：同一个目标不重复解析（条目回收后再挂上时）。 */
    private var lastTarget: Target? = null
    private var publishedTarget: Target? = null
    private var publishedSeq = -1L

    /** 新的解析目标：来不及处理的旧目标被覆盖。界面线程调用。 */
    internal fun submit(content: String, isStreaming: Boolean, style: MarkdownInlineStyle) {
        val target = Target(content, isStreaming, style)
        if (target == lastTarget) return
        lastTarget = target
        targets.trySend(Submission(target, nextSeq++))
    }

    /**
     * 常驻的解析消费者：取最新目标，在后台解析，解析完在调用方的线程（界面线程）发布到 [snapshot]。一直运行到协程取消。
     *
     * 发布规则：没有更新的目标时发布；更新的目标只是又追加了字、且这次不是终态时照样发布（持续高速输出时不能一直不显示）； 上游改写了全文，或终态又被重新打开时不发布，接着解析更新的目标。
     * 比已发布结果交得早的目标不发布。
     */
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
            // 正在解析的目标随协程一起丢了：下次挂上时同一个目标要能再交进来
            lastTarget = publishedTarget
        }
    }

    /** 发布第 [seq] 个目标的结果；比已发布的旧时丢掉。界面线程调用。 */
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

/** 一个聊天列表按消息 id 保留的流式状态。 */
@Stable
class StreamingMarkdownStateCache {
    private val map = mutableStateMapOf<String, StreamingMarkdownState>()

    /** Compose 可观察：删掉一项会触发读它的地方重组。 */
    val states: Map<String, StreamingMarkdownState>
        get() = map

    fun getOrCreate(messageId: String): StreamingMarkdownState =
        map[messageId] ?: StreamingMarkdownState().also { map[messageId] = it }

    /** 一直运行到协程取消：id 不在 [streamingMessageIds] 里、又没有条目占着的状态立刻删掉，终态结果交给静态缓存。 */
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
