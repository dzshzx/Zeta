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

/** 积压小时每秒至少显现这么多个字素。 */
private const val MIN_UNITS_PER_SECOND = 36f

/** 积压大时大约这么多秒追平。 */
private const val CATCH_UP_SECONDS = 0.2f

/** 两帧间隔太久（卡顿、刚切回来）时最多按这么多秒推进，不一下子跳完。 */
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

    /** 逐字显现是否已经没有积压：true 表示全部显现完。 */
    val drained: StateFlow<Boolean> = drainedFlow

    private val trackers = TreeMap<Int, RevealTracker>()

    /** [trackers] 按原文顺序的副本：帧推进按下标遍历，不必每帧新建迭代器。增删块时重建。 */
    private val ordered = ArrayList<RevealTracker>()
    private val started = mutableStateMapOf<Int, Boolean>()
    private val wakeups = Channel<Unit>(Channel.CONFLATED)

    /** 「全部追平」：到达的内容一律立即算作显现完毕。第一次显示、回到前台、条目回收后再挂上时先处于这个状态。 */
    internal var catchingUp: Boolean = true
        private set

    /**
     * 系统动画时长倍率（开发者选项里的「动画程序时长缩放」），帧循环每次醒来用 [currentMotionScale] 读。 为 0 时不逐字显现，到达的内容立即全部显示；
     * 否则显现时长按它缩放。
     */
    internal var durationScale: Float = 1f

    /** 每次进入、离开前台加一：离开前那一轮留下的排版回调不能解除新一轮的追平。 */
    internal var epoch by mutableIntStateOf(0)
        private set

    /** 回到前台那一刻的内容；不在前台时为 null。 */
    private var resumedWith: String? = null

    /** 系统关掉了动画（倍率为 0）：不逐字显现，到达的内容一步显现完。 */
    private val motionOff: Boolean
        get() = durationScale <= 0f

    /** 新到的内容是否立即算作显现完毕：在追平，或系统关掉了动画。 */
    internal val instant: Boolean
        get() = catchingUp || motionOff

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

    /** 列表记号用：这个块是不是已经开始显现。只在绘制或图层阶段调用。 */
    internal fun isStarted(key: Int): Boolean = started[key] == true

    internal fun markStarted(key: Int) {
        if (started[key] != true) started[key] = true
    }

    /** 新文档里不存在的块不再跟踪。 */
    internal fun retain(keys: Set<Int>) {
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

    /** 有新的待显现内容，或某个块刚排好版：标记有积压并叫醒帧循环。 */
    internal fun onBacklog() {
        drainedFlow.value = false
        wakeups.trySend(Unit)
    }

    /** 有块离开或追平了：没有积压时报告显现完毕。 */
    internal fun refreshDrained() {
        for (i in ordered.indices) if (ordered[i].pendingAny) return
        drainedFlow.value = true
    }

    /** 切到「全部追平」：已收到的全部算显现完。 */
    internal fun catchUp() {
        catchingUp = true
        completeAll()
    }

    private fun completeAll() {
        for (i in ordered.indices) ordered[i].complete()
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

    /** 画出来的文档已经排好版：它覆盖了回到前台那一刻的内容时，结束追平，之后新到的字才逐字显现。 覆盖指原文等于当前内容，或以回来时的内容开头、且当前内容以它开头。 */
    internal fun onDocumentShown(source: String, shownEpoch: Int, content: String) {
        val since = resumedWith ?: return
        if (!catchingUp || shownEpoch != epoch) return
        if (source == content || (source.startsWith(since) && content.startsWith(source))) {
            catchingUp = false
        }
    }

    /**
     * 帧循环：有能推进的积压时约每秒 20 帧推进，和全应用的 50 ms 格子同相。没有能推进的积压就停下等待， 包括剩下的块都还没排好版的时候：排好版时
     * [RevealTracker.layout] 会再叫醒它。一直运行到协程取消。
     */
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

    /** 这一帧能推进的积压总量：挂在界面上、排好了版、还没显现完的单位数。 */
    internal fun readyBacklog(): Float {
        var backlog = 0f
        for (i in ordered.indices) backlog += ordered[i].pending
        return backlog
    }

    /** 推进 [seconds] 秒：推进量按原文顺序分给各块，前面的块先显现完，剩下的给下一个块。倍率为 0 时一步显现完。 */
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
    }
}

/** 绘制节点那一侧：进度变了重画，跨入新的一行时重新测量。 */
internal interface RevealTarget {
    /** 排好版了没有：没排好版的块不消耗推进量。 */
    val ready: Boolean

    fun onRevealProgress()
}

/**
 * 一个块的显现进度。单位是字素（`BreakIterator` 的字符实例），一个行内公式整体算一个单位；块级公式整块只有一个单位。 [unitEnds]
 * 是每个单位结束处的字符偏移，[revealed] 是已显现的单位数，小数部分是下一个单位的透明度。
 */
internal class RevealTracker(private val key: Int, private val owner: RevealCoordinator) {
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

    /** 文字的排版结果：画在哪一行、裁到哪里都按它算。没排好版的块不消耗推进量。 */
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

    /** 这一帧能推进的积压：挂在界面上、排好了版。 */
    val pending: Float
        get() = if (target?.ready == true) total - revealed else 0f

    fun attach(target: RevealTarget) {
        this.target = target
    }

    /** 块离开组合：算作全部显现完，重新挂上时只显现之后新增的文字。 */
    fun detach(target: RevealTarget) {
        if (this.target !== target) return
        this.target = null
        revealed = total.toFloat()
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

    private fun progressed() {
        if (!startedMarked && revealed > 0f) {
            startedMarked = true
            owner.markStarted(key)
        }
        target?.onRevealProgress()
    }

    /** 已显现到的字符位置换到新的单位上：正好落在单位边界上从那里继续，落在公式内部就跳到公式结束处。 */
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
    var keep = 0
    while (keep < oldEnds.size && oldEnds[keep] < prefix) keep++
    val from = if (keep == 0) 0 else oldEnds[keep - 1]
    val out = IntArrayBuilder(keep + (new.length - from) + 1)
    for (i in 0 until keep) out.add(oldEnds[i])
    if (from < new.length) {
        val iterator = graphemeBreakIterator.get()!!
        iterator.setText(new)
        var boundary = from
        while (boundary < new.length) {
            val next = iterator.following(boundary)
            if (next == BreakIterator.DONE || next <= boundary) break
            out.add(next)
            boundary = next
        }
    }
    return out.toArray()
}

private fun commonPrefixLength(a: String, b: String): Int {
    val limit = min(a.length, b.length)
    var i = 0
    while (i < limit && a[i] == b[i]) i++
    return i
}

/** 把落在行内公式里的字素边界去掉，每个公式只在结束处留一个边界。 */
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

/** 只增不减的整数表：去掉重复与倒退的值。 */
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
