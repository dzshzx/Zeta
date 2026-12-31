package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.SnapshotStateMap
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.ContentDrawScope
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.node.DrawModifierNode
import androidx.compose.ui.node.LayoutAwareModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.invalidateDraw
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WorkStep
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.browser.BrowserStepButton
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.FoldBlock
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.LocalStepRailHost
import com.dzshzx.zeta.ui.components.miuix.NestedBulletGutter
import com.dzshzx.zeta.ui.components.miuix.StepGutter
import com.dzshzx.zeta.ui.components.miuix.StepGutterGap
import com.dzshzx.zeta.ui.components.miuix.StepRailHost
import com.dzshzx.zeta.ui.components.miuix.StepRailWidth
import com.dzshzx.zeta.ui.components.miuix.rememberWorkInk
import com.dzshzx.zeta.ui.components.miuix.stepRailGap
import kotlin.math.abs
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 时间轴上的一行：一步，或相邻的几步同类操作合成的一行（[act] 非空）。合并与标题规则同 `hub/chat/items/timeline.go`，两边都跑
 * `hub/chat/items/testdata/timeline.json` 的用例。
 */
@Immutable
internal class TimelineRow(val act: String, val steps: List<WorkStep>) {
    /** 取第一步的标识，后面再并进新的步骤时不变。 */
    val id: String
        get() = steps.first().id

    val merged: Boolean
        get() = steps.size > 1

    val runningStep: ToolStep?
        get() = steps.lastOrNull { it.running } as? ToolStep

    val running: Boolean
        get() = runningStep != null

    val failedCount: Int
        get() = steps.count { it is ToolStep && it.status == ToolStatus.Failed }

    val highlighted: Boolean
        get() = running || failedCount > 0
}

/** 带图与起了子代理的步骤保持独立，其余同类工具（含运行中、失败与实时输出）相邻时并成一行。 */
private fun mergeAct(step: WorkStep): String {
    if (step !is ToolStep || step.id.isEmpty()) return ""
    if (step.images.isNotEmpty() || step.subagent) return ""
    return step.look.act
}

/** 只合并相邻且同类的步骤，不改先后。 */
internal fun timelineRows(steps: List<WorkStep>): List<TimelineRow> {
    val rows = ArrayList<TimelineRow>(steps.size)
    for (step in steps) {
        val act = mergeAct(step)
        val last = rows.lastOrNull()
        if (last != null && act.isNotEmpty() && last.act == act) {
            rows[rows.lastIndex] = TimelineRow(act, last.steps + step)
        } else {
            rows += TimelineRow(act, listOf(step))
        }
    }
    return rows
}

/** 合并后那一行的标题：读、改文件按不同的文件数，同一个文件时写它的名字；其余按次数。 */
internal fun TimelineRow.titleSaid(): String {
    val count = steps.size
    val paths = steps.map { (it as? ToolStep)?.filePath.orEmpty() }
    val files = paths.filter { it.isNotEmpty() }.toSet().size + paths.count { it.isEmpty() }
    val same = paths.first().takeIf { files == 1 && it.isNotEmpty() }?.let(::pathName)
    return when (act) {
        "read" ->
            if (same != null) CoreStrings.chatGroupReadSame(same, count)
            else CoreStrings.chatGroupRead(files)
        "edit" ->
            if (same != null) CoreStrings.chatGroupEditSame(same, count)
            else CoreStrings.chatGroupEdit(files)
        "search" -> CoreStrings.chatGroupSearch(count)
        "run" -> CoreStrings.chatGroupRun(count)
        "web" -> CoreStrings.chatGroupWeb(count)
        "screen" -> CoreStrings.chatGroupScreen(count)
        "phone" -> CoreStrings.chatGroupPhone(count)
        "browser" -> CoreStrings.chatGroupBrowser(count)
        else -> CoreStrings.chatGroupOther(count)
    }
}

private class TimeInterval(val start: Long, val end: Long) : Comparable<TimeInterval> {
    override fun compareTo(other: TimeInterval): Int {
        val byStart = start.compareTo(other.start)
        return if (byStart != 0) byStart else end.compareTo(other.end)
    }
}

/** 这一行的实际用时（毫秒）：带有效起止时刻的步骤按时间区间并集去重合后求和，缺起止时刻的步骤不算。 */
internal fun TimelineRow.elapsedMs(now: Long): Long {
    if (steps.isEmpty()) return 0L
    if (steps.size == 1) return (steps[0].elapsedMs(now) ?: 0L).coerceAtLeast(0L)
    var intervals: ArrayList<TimeInterval>? = null
    for (step in steps) {
        val ms = step.elapsedMs(now) ?: continue
        if (ms > 0L) {
            val list = intervals ?: ArrayList<TimeInterval>(steps.size).also { intervals = it }
            list.add(TimeInterval(step.startedAt, step.startedAt + ms))
        }
    }
    val list = intervals ?: return 0L
    list.sort()
    var curStart = list[0].start
    var curEnd = list[0].end
    var total = 0L
    for (i in 1 until list.size) {
        val iv = list[i]
        if (iv.start <= curEnd) {
            if (iv.end > curEnd) curEnd = iv.end
        } else {
            total += curEnd - curStart
            curStart = iv.start
            curEnd = iv.end
        }
    }
    return total + (curEnd - curStart)
}

/** 整组做完后的一行摘要：想了几次、调了几个工具、失败几个，没有的不写。 */
internal fun workSummarySaid(steps: List<WorkStep>): String {
    var tools = 0
    var failed = 0
    for (step in steps) {
        if (step is ToolStep) {
            tools++
            if (step.status == ToolStatus.Failed) failed++
        }
    }
    return workSummarySaid(steps.size, tools, failed)
}

internal fun workSummarySaid(total: Int, tools: Int, failed: Int): String =
    listOfNotNull(
            (total - tools).takeIf { it > 0 }?.let { CoreStrings.chatSummaryThinking(it) },
            tools.takeIf { it > 0 }?.let { CoreStrings.chatSummaryTools(it) },
            failed.takeIf { it > 0 }?.let { CoreStrings.chatSummaryFailed(it) },
        )
        .joinToString(" · ")

internal fun pathName(path: String): String = path.trimEnd('/').substringAfterLast('/')

internal fun pathDir(path: String): String {
    val clean = path.trimEnd('/')
    val cut = clean.lastIndexOf('/')
    return if (cut <= 0) clean.take(cut + 1) else clean.substring(0, cut)
}

/** 对比的紧凑预览：总行数超过 [PREVIEW_MAX] 时只留头 [PREVIEW_HEAD] 行和尾 [PREVIEW_TAIL] 行，[omitted] 是中间省掉的行数。 */
@Immutable
internal class DiffPreview(val head: List<DiffHunk>, val tail: List<DiffHunk>, val omitted: Int)

internal const val PREVIEW_MAX = 12
private const val PREVIEW_HEAD = 7
private const val PREVIEW_TAIL = 4

internal fun previewHunks(hunks: List<DiffHunk>): DiffPreview {
    val total = hunks.sumOf { it.lines.size }
    if (total <= PREVIEW_MAX) return DiffPreview(hunks, emptyList(), 0)
    return DiffPreview(
        head = cutHunks(hunks, 0, PREVIEW_HEAD),
        tail = cutHunks(hunks, total - PREVIEW_TAIL, total),
        omitted = total - PREVIEW_HEAD - PREVIEW_TAIL,
    )
}

/** 整份对比按行数算 [from, to) 的那一截，仍按原来的段分开。 */
internal fun cutHunks(hunks: List<DiffHunk>, from: Int, to: Int): List<DiffHunk> {
    val out = ArrayList<DiffHunk>()
    var at = 0
    for (hunk in hunks) {
        val lo = (from - at).coerceAtLeast(0)
        val hi = (to - at).coerceAtMost(hunk.lines.size)
        if (lo < hi) out += DiffHunk(hunk.lines.subList(lo, hi))
        at += hunk.lines.size
    }
    return out
}

/** 一步画在哪：无时间轴缩进的平铺列表、聊天里的时间轴、合并行展开后的一项（图标换成圆点，标题只留文件名）。 */
internal enum class StepPlace {
    Flat,
    Timeline,
    Nested,
}

/** 展开的内容离左缘多远：时间轴上让出图标槽对齐标题文字，合并组子项让出圆点槽对齐标题文字，浮窗里与标题行同宽。 */
internal val StepPlace.bodyStart: Dp
    get() =
        when (this) {
            StepPlace.Timeline -> TimelineInset
            StepPlace.Nested -> NestedBulletGutter
            StepPlace.Flat -> 0.dp
        }

internal val TimelineInset = StepGutter + StepGutterGap

/** 一个工作组里各行的展开状态，按步骤标识记：一步做完并进合并行时，正展开着的不丢。 */
@Stable
internal class WorkFolds(initial: List<String> = emptyList()) {
    private var open by
        mutableStateOf<SnapshotStateMap<String, Boolean>?>(
            if (initial.isEmpty()) null
            else mutableStateMapOf<String, Boolean>().apply { initial.forEach { put(it, true) } },
        )

    fun isOpen(key: String): Boolean = open?.get(key) == true

    fun set(key: String, value: Boolean) {
        if (value) {
            val map = open
            if (map != null) map[key] = true else open = mutableStateMapOf(key to true)
        } else {
            open?.remove(key)
        }
    }

    fun rowOpen(row: TimelineRow): Boolean =
        isOpen(mergedKey(row)) || row.steps.any { isOpen(it.id) }

    fun setRow(row: TimelineRow, value: Boolean) {
        set(mergedKey(row), value)
        if (!value) row.steps.forEach { set(it.id, false) }
    }

    private fun mergedKey(row: TimelineRow) = "rows:${row.id}"

    companion object {
        val Saver =
            listSaver<WorkFolds, String>(
                save = { it.open?.keys?.toList() ?: emptyList() },
                restore = { WorkFolds(it) },
            )
    }
}

@Composable
internal fun rememberWorkFolds(itemId: String): WorkFolds =
    rememberSaveable(itemId, saver = WorkFolds.Saver) { WorkFolds() }

/** 展开的工作组：一条极细竖线串起各步，相邻的同类操作并成一行。 */
@Composable
internal fun WorkTimeline(
    steps: List<WorkStep>,
    folds: WorkFolds,
    onOpenSubagent: ((String) -> Unit)?,
    liveThinking: ((ThinkingStep) -> ThinkingStep)?,
    live: () -> Boolean = { false },
    header: (@Composable () -> Unit)? = null,
) {
    val rows = remember(steps) { timelineRows(steps) }
    Column(Modifier.fillMaxWidth().padding(bottom = ZetaSpacing.XsPlus)) {
        if (header != null) {
            TimelineNode(above = false, below = rows.isNotEmpty()) { header() }
        }
        rows.forEachIndexed { index, row ->
            key(row.id.ifEmpty { index }) {
                TimelineNode(
                    above = index > 0 || header != null,
                    below = index < rows.lastIndex,
                    halo = if (row.merged) row.highlighted else row.steps.first().highlighted(),
                ) {
                    if (row.merged) {
                        MergedStepRow(row, folds, onOpenSubagent)
                    } else {
                        val step = row.steps.first()
                        WorkStepRow(
                            step = step,
                            expanded = folds.isOpen(step.id),
                            onExpandedChange = { folds.set(step.id, it) },
                            onOpenSubagent = onOpenSubagent,
                            liveThinking = liveThinking,
                            place = StepPlace.Timeline,
                            live = live,
                        )
                    }
                }
            }
        }
    }
}

/** 图标要衬一圈淡色的步骤：在跑的和失败的。 */
internal fun WorkStep.highlighted(): Boolean =
    running || (this is ToolStep && status == ToolStatus.Failed)

/**
 * 给一行画上下两段竖线，在图标处断开：通过 [LocalStepRailHost] 收集子项 `StepNodeIcon` 的实测落位坐标，
 * 计算其在宿主局部坐标系中的中线作为断口中心（`FoldBlock` 展开子树已隔离宿主，嵌套子项不会误注册）； 未收到图标落位前退回 [FoldHeaderLevel.Step]
 * 最小高度的一半。
 */
@Composable
internal fun TimelineNode(
    above: Boolean,
    below: Boolean,
    halo: Boolean = false,
    content: @Composable () -> Unit,
) {
    val color = rememberWorkInk().rail
    val density = LocalDensity.current
    val xPx = with(density) { StepGutter.toPx() / 2f }
    val widthPx = with(density) { StepRailWidth.toPx() }
    val gapPx = with(density) { stepRailGap(halo).toPx() }
    val fallbackCenterPx = with(density) { FoldHeaderLevel.Step.minHeight.toPx() / 2f }
    val railState = remember { StepRailState() }
    Box(
        Modifier.fillMaxWidth()
            .then(
                TimelineRailElement(
                    state = railState,
                    color = color,
                    above = above,
                    below = below,
                    xPx = xPx,
                    widthPx = widthPx,
                    gapPx = gapPx,
                    fallbackCenterPx = fallbackCenterPx,
                ),
            ),
    ) {
        CompositionLocalProvider(LocalStepRailHost provides railState) {
            content()
        }
    }
}

private class StepRailState : StepRailHost {
    var node: TimelineRailNode? = null
    private var hostCoords: LayoutCoordinates? = null
    private var iconCoords: LayoutCoordinates? = null
    var measuredCenterY: Float = Float.NaN

    override fun registerIcon(coords: LayoutCoordinates) {
        iconCoords = coords
        recomputeCenter()
    }

    override fun unregisterIcon(coords: LayoutCoordinates) {
        if (iconCoords === coords) {
            iconCoords = null
            if (!measuredCenterY.isNaN()) {
                measuredCenterY = Float.NaN
                node?.invalidateDraw()
            }
        }
    }

    fun onHostPlaced(coords: LayoutCoordinates) {
        hostCoords = coords
        recomputeCenter()
    }

    fun onHostDetached() {
        hostCoords = null
        iconCoords = null
        measuredCenterY = Float.NaN
    }

    private fun recomputeCenter() {
        val host = hostCoords
        val icon = iconCoords
        if (host == null || icon == null || !host.isAttached || !icon.isAttached) return
        val y = host.localPositionOf(icon, Offset(0f, icon.size.height / 2f)).y
        if (measuredCenterY.isNaN() || abs(y - measuredCenterY) > 0.5f) {
            measuredCenterY = y
            node?.invalidateDraw()
        }
    }
}

private class TimelineRailNode(
    var state: StepRailState,
    var color: Color,
    var above: Boolean,
    var below: Boolean,
    var xPx: Float,
    var widthPx: Float,
    var gapPx: Float,
    var fallbackCenterPx: Float,
) : Modifier.Node(), DrawModifierNode, LayoutAwareModifierNode {
    override fun onAttach() {
        state.node = this
    }

    override fun onPlaced(coordinates: LayoutCoordinates) {
        state.onHostPlaced(coordinates)
    }

    override fun onDetach() {
        if (state.node === this) state.node = null
        state.onHostDetached()
    }

    override fun ContentDrawScope.draw() {
        val center = if (!state.measuredCenterY.isNaN()) state.measuredCenterY else fallbackCenterPx
        fun rail(from: Float, to: Float) {
            if (to > from) {
                drawLine(color, Offset(xPx, from), Offset(xPx, to), widthPx, StrokeCap.Round)
            }
        }
        if (above) rail(0f, center - gapPx)
        if (below) rail(center + gapPx, size.height)
        drawContent()
    }
}

private data class TimelineRailElement(
    val state: StepRailState,
    val color: Color,
    val above: Boolean,
    val below: Boolean,
    val xPx: Float,
    val widthPx: Float,
    val gapPx: Float,
    val fallbackCenterPx: Float,
) : ModifierNodeElement<TimelineRailNode>() {
    override fun create(): TimelineRailNode =
        TimelineRailNode(state, color, above, below, xPx, widthPx, gapPx, fallbackCenterPx)

    override fun update(node: TimelineRailNode) {
        val stateChanged = node.state !== state
        val visualChanged =
            stateChanged ||
                node.color != color ||
                node.above != above ||
                node.below != below ||
                node.xPx != xPx ||
                node.widthPx != widthPx ||
                node.gapPx != gapPx ||
                node.fallbackCenterPx != fallbackCenterPx
        if (stateChanged) {
            if (node.state.node === node) node.state.node = null
            node.state = state
            state.node = node
        }
        node.color = color
        node.above = above
        node.below = below
        node.xPx = xPx
        node.widthPx = widthPx
        node.gapPx = gapPx
        node.fallbackCenterPx = fallbackCenterPx
        if (visualChanged) node.invalidateDraw()
    }

    override fun InspectorInfo.inspectableProperties() {
        name = "timelineRail"
    }
}

@Composable
private fun MergedStepRow(
    row: TimelineRow,
    folds: WorkFolds,
    onOpenSubagent: ((String) -> Unit)?,
) {
    val open = folds.rowOpen(row)
    val diffCounts =
        remember(row.steps) {
            var hasAny = false
            var added = 0
            var removed = 0
            for (step in row.steps) {
                val tool = step as? ToolStep ?: continue
                if (tool.diffs.isNotEmpty()) {
                    hasAny = true
                    for (d in tool.diffs) {
                        added += d.added
                        removed += d.removed
                    }
                } else {
                    val d = tool.diff ?: continue
                    hasAny = true
                    added += d.added
                    removed += d.removed
                }
            }
            if (hasAny) added to removed else null
        }
    val elapsed = remember(row.steps) { row.elapsedMs(0L) }
    val running = row.runningStep
    val failed = row.failedCount
    val hint =
        when {
            running != null -> running.titleSaid()
            failed > 0 -> CoreStrings.chatSummaryFailed(failed)
            else -> ""
        }
    val lang = UiLanguage.current
    val title = remember(row, lang) { row.titleSaid() }
    FoldBlock(
        open = open,
        bodyStart = StepPlace.Timeline.bodyStart,
        header = {
            FoldHeaderRow(
                icon = (row.steps.first() as ToolStep).look.iconVector(),
                title = title,
                expanded = open,
                onClick = { folds.setRow(row, !open) },
                level = FoldHeaderLevel.Step,
                active = running != null,
                hint = hint,
                halo = row.highlighted,
                iconTint =
                    if (running == null && failed > 0) MiuixTheme.colorScheme.error
                    else Color.Unspecified,
            ) {
                if (diffCounts != null) {
                    ChangeCounts(
                        added = diffCounts.first,
                        removed = diffCounts.second,
                        modifier = Modifier.padding(start = ZetaSpacing.Sm),
                    )
                }
                if (elapsed >= 1_000L) ElapsedText(formatElapsed(elapsed))
                if (row.act == "browser") BrowserStepButton()
            }
        },
    ) {
        Column {
            row.steps.forEach { step ->
                key(step.id) {
                    WorkStepRow(
                        step = step,
                        expanded = folds.isOpen(step.id),
                        onExpandedChange = { folds.set(step.id, it) },
                        onOpenSubagent = onOpenSubagent,
                        place = StepPlace.Nested,
                    )
                }
            }
        }
    }
}
