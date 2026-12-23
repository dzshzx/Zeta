package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.text.TextLayoutResult
import com.dzshzx.zeta.ui.components.currentMotionScale
import com.dzshzx.zeta.ui.components.nextIndicatorDelayMs
import java.text.BreakIterator
import java.util.Locale
import java.util.TreeMap
import kotlin.math.floor
import kotlin.math.max
import kotlin.math.min
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow

private const val MIN_UNITS_PER_SECOND = 72f

private const val CATCH_UP_SECONDS = 0.1f

private const val MAX_FRAME_SECONDS = 0.1f

private const val NANOS_PER_SECOND = 1_000_000_000f
private const val NANOS_PER_MILLI = 1_000_000L

/**
 * 一条流式回答的逐字显现进度。随 [StreamingMarkdownState] 一起保留，条目回收后再挂上接着用。新建时处于「全部追平」。
 *
 * 每个参与显现的块（文字块、块级公式）按它在原文里的起始位置各有一份进度（[RevealTracker]）。帧推进只改这些进度、 让对应的绘制节点重画，不写会引起重组的状态；
 * 唯一的快照状态是「已开始显现的块」，只在图层阶段读（列表记号的透明度）。全部在界面线程上读写。
 */
@Stable
class RevealCoordinator internal constructor() {
    private val drainedFlow = MutableStateFlow(true)

    val drained: StateFlow<Boolean> = drainedFlow

    private val trackers = TreeMap<Int, RevealTracker>()

    private val ordered = ArrayList<RevealTracker>()
    private val started = mutableStateMapOf<Int, Boolean>()
    private val wakeups = Channel<Unit>(Channel.CONFLATED)

    internal var catchingUp: Boolean = true
        private set

    internal val awaitingResumeShow: Boolean
        get() = catchingUp && resumedWith != null

    internal var durationScale: Float = 1f

    internal var epoch by mutableIntStateOf(0)
        private set

    /** 当前唯一正在逐字显现的叶子块起始偏移（未显现或已全部追平时为 [Int.MIN_VALUE]），供视图层仅给活跃显现块挂 `graphicsLayer`。 */
    internal var activeRevealKey by mutableIntStateOf(Int.MIN_VALUE)
        private set

    private var resumedWith: String? = null

    private val motionOff: Boolean
        get() = durationScale <= 0f

    internal val instant: Boolean
        get() = catchingUp || motionOff

    /** 判断 `[blockStart, nextBlockStart)` 覆盖的顶层块是否正处于逐字显现期；已显现完毕的块立返 false，及时释放 RenderNode。 */
    internal fun isBlockActivelyRevealing(
        blockStart: Int,
        nextBlockStart: Int? = null,
    ): Boolean {
        val active = activeRevealKey
        if (active == Int.MIN_VALUE) return false
        if (active == blockStart) return true
        return active >= blockStart && (nextBlockStart == null || active < nextBlockStart)
    }

    internal fun refreshActiveRevealKey(): Boolean {
        var found = Int.MIN_VALUE
        for (i in ordered.indices) {
            val tracker = ordered[i]
            if (tracker.pendingAny) {
                found = tracker.key
                break
            }
        }
        if (activeRevealKey != found) activeRevealKey = found
        return found != Int.MIN_VALUE
    }

    internal fun tracker(key: Int): RevealTracker =
        trackers[key]
            ?: RevealTracker(key, this).also {
                trackers[key] = it
                rebuildOrder()
            }

    private fun rebuildOrder() {
        ordered.clear()
        ordered.addAll(trackers.values)
    }

    internal fun isStarted(key: Int): Boolean = started[key] == true

    internal fun markStarted(key: Int) {
        if (started[key] != true) started[key] = true
    }

    internal fun retain(document: MarkdownDocument) {
        // 持续给同一段追加时没有任何节点离开，避免每个分片都遍历文档并构造键集合。
        if (ordered.none { !it.attached }) return
        val keys = leafKeys(document)
        val iterator = trackers.entries.iterator()
        var removed = false
        while (iterator.hasNext()) {
            val (key, tracker) = iterator.next()
            if (key !in keys && !tracker.attached) {
                iterator.remove()
                started.remove(key)
                removed = true
            }
        }
        if (removed) rebuildOrder()
    }

    internal fun onBacklog() {
        drainedFlow.value = false
        refreshActiveRevealKey()
        wakeups.trySend(Unit)
    }

    internal fun refreshDrained() {
        if (!refreshActiveRevealKey()) drainedFlow.value = true
    }

    internal fun catchUp() {
        catchingUp = true
        completeAll()
    }

    private fun completeAll() {
        for (i in ordered.indices) ordered[i].complete()
        activeRevealKey = Int.MIN_VALUE
        drainedFlow.value = true
    }

    internal fun onResume(content: String) {
        catchUp()
        epoch++
        resumedWith = content
    }

    internal fun onPause() {
        catchUp()
        epoch++
        resumedWith = null
    }

    internal fun onDocumentShown(source: String, shownEpoch: Int, content: String) {
        val since = resumedWith ?: return
        if (!catchingUp || shownEpoch != epoch) return
        if (source == content || (source.startsWith(since) && content.startsWith(source))) {
            catchingUp = false
        }
    }

    internal suspend fun run() {
        while (true) {
            syncDurationScale()
            wakeups.receive()
            syncDurationScale()
            if (motionOff) {
                completeAll()
                continue
            }
            var last = withFrameNanos { it }
            while (readyBacklog() > 0f) {
                delay(nextIndicatorDelayMs(last / NANOS_PER_MILLI))
                syncDurationScale()
                last = withFrameNanos { now ->
                    step((now - last) / NANOS_PER_SECOND)
                    now
                }
            }
            refreshDrained()
        }
    }

    private suspend fun syncDurationScale() {
        durationScale = currentMotionScale()
    }

    internal fun readyBacklog(): Float {
        var backlog = 0f
        for (i in ordered.indices) backlog += ordered[i].pending
        return backlog
    }

    internal fun step(seconds: Float) {
        if (motionOff) {
            completeAll()
            return
        }
        val backlog = readyBacklog()
        if (backlog <= 0f) return
        val rate = max(MIN_UNITS_PER_SECOND, backlog / CATCH_UP_SECONDS) / durationScale
        var budget = rate * min(seconds, MAX_FRAME_SECONDS)
        for (i in ordered.indices) {
            if (budget <= 0f) break
            budget -= ordered[i].advance(budget)
        }
        refreshActiveRevealKey()
    }
}

internal interface RevealTarget {
    val ready: Boolean

    fun onRevealProgress()
}

internal class RevealTracker(val key: Int, private val owner: RevealCoordinator) {
    private var text = ""
    private var atoms: List<IntRange> = emptyList()
    private var atomic = false
    private var graphemeEnds = IntArray(0)

    var unitEnds: IntArray = IntArray(0)
        private set

    var revealed: Float = 0f
        private set

    private var target: RevealTarget? = null
    private var startedMarked = false

    var layout: TextLayoutResult? = null
        set(value) {
            field = value
            if (pendingAny) owner.onBacklog()
        }

    val total: Int
        get() = unitEnds.size

    val attached: Boolean
        get() = target != null

    /** 还没显现的单位数（不论能不能推进），离开界面的块不算。 */
    val pendingAny: Boolean
        get() = attached && revealed < total

    val pending: Float
        get() = if (target?.ready == true) total - revealed else 0f

    fun attach(target: RevealTarget) {
        this.target = target
        syncStarted()
    }

    fun detach(target: RevealTarget) {
        if (this.target !== target) return
        this.target = null
        revealed = total.toFloat()
        syncStarted()
        owner.refreshDrained()
    }

    fun setText(newText: String, newAtoms: List<IntRange>) {
        if (!atomic && newText == text && newAtoms == atoms) return
        val oldUnits = unitEnds
        val sameAtoms = !atomic && newAtoms == atoms
        graphemeEnds = graphemeEnds(text, graphemeEnds, newText)
        text = newText
        atoms = newAtoms
        atomic = false
        unitEnds = mergeAtoms(graphemeEnds, newAtoms)
        revealed = if (sameAtoms) min(revealed, total.toFloat()) else carryOver(oldUnits, newAtoms)
        settle()
    }

    fun setAtomic() {
        if (atomic) return
        atomic = true
        text = ""
        atoms = emptyList()
        graphemeEnds = IntArray(0)
        unitEnds = AtomicUnits
        revealed = min(revealed, 1f)
        settle()
    }

    fun complete() {
        if (revealed >= total) return
        revealed = total.toFloat()
        progressed()
    }

    /** 推进至多 [budget] 个单位，返回实际用掉的。 */
    fun advance(budget: Float): Float {
        val room = pending
        if (room <= 0f) return 0f
        val used = min(room, budget)
        revealed = min(revealed + used, total.toFloat())
        progressed()
        return used
    }

    private fun settle() {
        if (owner.instant || !attached) revealed = total.toFloat()
        progressed()
        if (revealed < total) owner.onBacklog()
    }

    private fun syncStarted() {
        if (!startedMarked && revealed >= 1f) {
            startedMarked = true
            owner.markStarted(key)
        }
    }

    private fun progressed() {
        syncStarted()
        target?.onRevealProgress()
    }

    private fun carryOver(oldUnits: IntArray, newAtoms: List<IntRange>): Float {
        val full = floor(revealed).toInt().coerceIn(0, oldUnits.size)
        val position = if (full == 0) 0 else oldUnits[full - 1]
        var count = 0
        while (count < unitEnds.size && unitEnds[count] <= position) count++
        if (count < unitEnds.size && newAtoms.any { position > it.first && position <= it.last }) {
            count++
        }
        return count.toFloat()
    }

    private companion object {
        val AtomicUnits = intArrayOf(1)
    }
}

private val graphemeBreakIterator = ThreadLocal.withInitial {
    BreakIterator.getCharacterInstance(Locale.ROOT)
}

/**
 * 第 i 个字素结束处的偏移。结束处在新旧文字公共前缀以内（不含前缀末尾）的字素原样保留：字素边界由它之前的字符和紧跟其后的一个字符决定，
 * 这些都在公共前缀里，边界不变。从前缀末尾所在的字素起重算， 组合字符、ZWJ、旗帜、CRLF 可能把它延长。
 */
internal fun graphemeEnds(old: String, oldEnds: IntArray, new: String): IntArray {
    val prefix = commonPrefixLength(old, new)
    val position = oldEnds.binarySearch(prefix)
    val keep = if (position >= 0) position else position.inv()
    val from = if (keep == 0) 0 else oldEnds[keep - 1]
    // 每个新增 UTF-16 单元至多产生一个边界。常见的中英文追加只分配一次，旧边界整段拷入。
    val out = IntArray(keep + (new.length - from))
    oldEnds.copyInto(out, endIndex = keep)
    var size = keep
    if (from < new.length) {
        val iterator = graphemeBreakIterator.get()!!
        iterator.setText(new)
        var boundary = iterator.following(from)
        while (boundary != BreakIterator.DONE) {
            out[size++] = boundary
            boundary = iterator.next()
        }
    }
    return if (size == out.size) out else out.copyOf(size)
}

private fun commonPrefixLength(a: String, b: String): Int {
    if (b.startsWith(a)) return a.length
    val limit = min(a.length, b.length)
    var i = 0
    while (i < limit && a[i] == b[i]) i++
    return i
}

internal fun mergeAtoms(ends: IntArray, atoms: List<IntRange>): IntArray {
    if (atoms.isEmpty()) return ends
    val out = IntArrayBuilder(ends.size + atoms.size)
    var next = 0
    for (end in ends) {
        while (next < atoms.size && atoms[next].last + 1 < end) out.add(atoms[next++].last + 1)
        val atom = atoms.getOrNull(next)
        when {
            atom == null || end <= atom.first -> out.add(end)
            end <= atom.last -> Unit
            else -> {
                out.add(end)
                next++
            }
        }
    }
    while (next < atoms.size) out.add(atoms[next++].last + 1)
    return out.toArray()
}

private class IntArrayBuilder(capacity: Int) {
    private var data = IntArray(max(capacity, 4))
    private var size = 0

    fun add(value: Int) {
        if (size > 0 && data[size - 1] >= value) return
        if (size == data.size) data = data.copyOf(size * 2)
        data[size++] = value
    }

    fun toArray(): IntArray = data.copyOf(size)
}
