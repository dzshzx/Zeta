package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WorkStep
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.browser.BrowserStepButton
import com.dzshzx.zeta.ui.components.miuix.FoldBlock
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.LinkText
import com.dzshzx.zeta.ui.components.miuix.rememberWorkInk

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
}

/** 在跑的、失败的、带图的、起了子代理的、还在输出的都单独成行。 */
private fun mergeAct(step: WorkStep): String {
    if (step !is ToolStep || step.id.isEmpty() || step.status != ToolStatus.Success) return ""
    if (step.images.isNotEmpty() || step.subagent || step.look.liveOutput) return ""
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

/** 整组做完后的一行摘要：想了几次、调了几个工具、失败几个，没有的不写。 */
internal fun workSummarySaid(steps: List<WorkStep>): String {
    val tools = steps.count { it is ToolStep }
    val failed = steps.count { it is ToolStep && it.status == ToolStatus.Failed }
    return listOfNotNull(
            (steps.size - tools).takeIf { it > 0 }?.let { CoreStrings.chatSummaryThinking(it) },
            tools.takeIf { it > 0 }?.let { CoreStrings.chatSummaryTools(it) },
            failed.takeIf { it > 0 }?.let { CoreStrings.chatSummaryFailed(it) },
        )
        .joinToString(" · ")
}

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

/** 一步画在哪：数字助理浮窗里的平铺列表、聊天里的时间轴、合并行展开后的一项（图标换成圆点，标题只留文件名）。 */
internal enum class StepPlace {
    Flat,
    Timeline,
    Nested,
}

/** 展开的内容离左缘多远：时间轴上对齐标题文字（图标 15 加间距 10），别处与标题行同宽。 */
internal val StepPlace.bodyStart: Dp
    get() = if (this == StepPlace.Timeline) TimelineInset else 0.dp

internal val TimelineInset = 25.dp
private val TimelineRailX = 7.5.dp
private val TimelineIconGap = 11.dp
private const val MergedPreview = 3

/** 一个工作组里各行的展开状态，按步骤标识记：一步做完并进合并行时，正展开着的不丢。 */
@Stable
internal class WorkFolds(initial: List<String> = emptyList()) {
    private val open =
        mutableStateMapOf<String, Boolean>().apply { initial.forEach { put(it, true) } }

    fun isOpen(key: String): Boolean = open[key] == true

    fun set(key: String, value: Boolean) {
        if (value) open[key] = true else open.remove(key)
    }

    fun rowOpen(row: TimelineRow): Boolean =
        isOpen(mergedKey(row)) || row.steps.any { isOpen(it.id) }

    fun setRow(row: TimelineRow, value: Boolean) {
        set(mergedKey(row), value)
        if (!value) row.steps.forEach { set(it.id, false) }
    }

    /** 「还有 N 处改动」点开时，把合并的改文件行也一并点开。 */
    fun openChanges(steps: List<WorkStep>) {
        for (row in timelineRows(steps)) {
            if (row.merged && row.act == "edit") {
                set(mergedKey(row), true)
                showAll(row)
            }
        }
    }

    fun showsAll(row: TimelineRow): Boolean =
        isOpen(moreKey(row)) || row.steps.drop(MergedPreview).any { isOpen(it.id) }

    fun showAll(row: TimelineRow) = set(moreKey(row), true)

    private fun mergedKey(row: TimelineRow) = "rows:${row.id}"

    private fun moreKey(row: TimelineRow) = "more:${row.id}"

    companion object {
        val Saver =
            listSaver<WorkFolds, String>(
                save = { it.open.keys.toList() },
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
    liveThinkingText: ((ThinkingStep) -> String)?,
) {
    val rows = remember(steps) { timelineRows(steps) }
    Column(Modifier.fillMaxWidth().padding(bottom = 6.dp)) {
        rows.forEachIndexed { index, row ->
            key(row.id.ifEmpty { index }) {
                TimelineNode(above = true, below = index < rows.lastIndex) { header ->
                    if (row.merged) {
                        MergedStepRow(row, folds, onOpenSubagent, header)
                    } else {
                        val step = row.steps.first()
                        WorkStepRow(
                            step = step,
                            expanded = folds.isOpen(step.id),
                            onExpandedChange = { folds.set(step.id, it) },
                            onOpenSubagent = onOpenSubagent,
                            liveThinkingText = liveThinkingText,
                            place = StepPlace.Timeline,
                            headerModifier = header,
                        )
                    }
                }
            }
        }
    }
}

/** 给一行画上下两段竖线，在图标处断开。[content] 拿到的修饰符要加在标题行上，竖线按它的高度找图标的位置。 */
@Composable
internal fun TimelineNode(
    above: Boolean,
    below: Boolean,
    content: @Composable (Modifier) -> Unit,
) {
    var headerHeight by remember { mutableFloatStateOf(0f) }
    val color = rememberWorkInk().border
    Box(
        Modifier.fillMaxWidth().drawBehind {
            val center = headerHeight / 2
            if (center <= 0f) return@drawBehind
            val x = TimelineRailX.toPx()
            val gap = TimelineIconGap.toPx()
            val width = 1.dp.toPx()
            if (above) drawLine(color, Offset(x, 0f), Offset(x, center - gap), width)
            if (below) drawLine(color, Offset(x, center + gap), Offset(x, size.height), width)
        },
    ) {
        content(Modifier.onSizeChanged { headerHeight = it.height.toFloat() })
    }
}

@Composable
private fun MergedStepRow(
    row: TimelineRow,
    folds: WorkFolds,
    onOpenSubagent: ((String) -> Unit)?,
    headerModifier: Modifier,
) {
    val open = folds.rowOpen(row)
    val diffs = row.steps.mapNotNull { (it as? ToolStep)?.diff }
    val elapsed = row.steps.sumOf { it.elapsedMs(0L) ?: 0L }
    FoldBlock(
        open = open,
        bodyStart = StepPlace.Timeline.bodyStart,
        header = {
            FoldHeaderRow(
                icon = (row.steps.first() as ToolStep).look.iconVector(),
                title = row.titleSaid(),
                expanded = open,
                onClick = { folds.setRow(row, !open) },
                modifier = headerModifier,
                level = FoldHeaderLevel.Step,
            ) {
                if (diffs.isNotEmpty()) {
                    ChangeCounts(
                        added = diffs.sumOf { it.added },
                        removed = diffs.sumOf { it.removed },
                        modifier = Modifier.padding(start = 8.dp),
                    )
                }
                if (elapsed >= 1_000L) ElapsedText(formatElapsed(elapsed))
                if (row.act == "browser") BrowserStepButton()
            }
        },
    ) {
        Column {
            // 只剩一项时直接列出来，不为它多点一次
            val all = folds.showsAll(row) || row.steps.size <= MergedPreview + 1
            val shown = if (all) row.steps else row.steps.take(MergedPreview)
            shown.forEach { step ->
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
            if (!all) {
                LinkText(
                    text = Strings.chatMoreSteps(row.steps.size - shown.size),
                    onClick = { folds.showAll(row) },
                )
            }
        }
    }
}
