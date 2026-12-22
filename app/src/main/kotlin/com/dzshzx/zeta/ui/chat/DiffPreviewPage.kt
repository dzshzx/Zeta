package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.InPanelSurface
import com.dzshzx.zeta.ui.components.miuix.MiuixPageContentScope
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.miuix.solidFloatSurface
import com.dzshzx.zeta.ui.components.rememberSetWrapLines
import com.dzshzx.zeta.ui.components.rememberWrapLines
import com.dzshzx.zeta.ui.components.zetaHorizontalScrollbar
import com.dzshzx.zeta.ui.markdown.SyntaxPalette
import com.dzshzx.zeta.ui.markdown.rememberSyntaxPalette
import kotlinx.coroutines.launch

/** 整页里一行最多画多少字，压缩过的代码一行能有几十万字。 */
private const val PageLineChars = 4_000

/** 整页对比里的一项：一行改动，或两处改动之间的分隔（[gap] 是隔了多少没改的行，0 表示不知道）。 */
@Immutable
internal sealed interface DiffPageRow {
    @Immutable data class Line(val line: DiffLine) : DiffPageRow

    @Immutable data class Gap(val gap: Int) : DiffPageRow
}

/** 摊平成一行一项，[starts] 是各处改动第一行的下标，[gapRanges] 记录各分隔条在 [rows] 中的可展开行号范围。 */
@Immutable
internal class DiffPageRows(
    val rows: List<DiffPageRow>,
    val starts: List<Int>,
    val gapRanges: Map<Int, HunkGapRange> = emptyMap(),
)

internal fun diffPageRows(diff: FileDiff): DiffPageRows {
    val rows = ArrayList<DiffPageRow>(diff.lineCount + diff.hunks.size)
    val starts = ArrayList<Int>(diff.hunks.size)
    val gapRanges = HashMap<Int, HunkGapRange>()
    diff.hunks.forEachIndexed { index, hunk ->
        if (index > 0) {
            val prev = diff.hunks[index - 1]
            val gapIndex = rows.size
            val gapCount = hunkGapLines(prev, hunk, diff.numbered)
            rows += DiffPageRow.Gap(gapCount)
            hunkGapRange(prev, hunk, diff.numbered, gapId = "page:$index")?.let {
                gapRanges[gapIndex] = it
            }
        }
        starts += rows.size
        hunk.lines.mapTo(rows) { DiffPageRow.Line(it) }
    }
    return DiffPageRows(rows, starts, gapRanges)
}

@Immutable
internal sealed interface RenderedDiffRow {
    val key: String

    @Immutable
    data class CodeLine(
        override val key: String,
        val line: DiffLine,
        val highlighted: AnnotatedString,
    ) : RenderedDiffRow

    @Immutable
    data class GapBar(
        override val key: String,
        val gapCount: Int,
        val initialRange: HunkGapRange?,
        val activeRange: HunkGapRange?,
    ) : RenderedDiffRow
}

@Immutable
internal data class RenderedDiffPage(
    val rows: List<RenderedDiffRow>,
    val hunkStarts: List<Int>,
)

/** 一处文件改动的整页对比：一路滚到底，不再有卡片里套滚动；改了不止一处时底部可以跳到上一处、下一处。 */
@Composable
internal fun DiffPreviewPage(diff: FileDiff, onBack: () -> Unit) {
    val wrap = rememberWrapLines()
    val setWrap = rememberSetWrapLines()
    val page = remember(diff) { diffPageRows(diff) }
    val expander = rememberDiffContextExpander(diff.path)
    val activeStarts = computeRenderedDiffStarts(page, expander)
    val listState = rememberLazyListState()
    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }
    MiuixPageScaffold(
        title = pathName(diff.path).ifEmpty { Strings.filePreviewFallbackTitle() },
        subtitle =
            listOfNotNull(
                    kindLabel(diff),
                    "+${diff.added} −${diff.removed}",
                    Strings.chatDiffPlaces(activeStarts.size).takeIf { activeStarts.size > 1 },
                )
                .joinToString(" · "),
        onBack = onBack,
        isContentScrolled = scrolled,
        actions = {
            FilePreviewMenu {
                copyPath(diff.path)
                wrapToggle(wrap) { setWrap(!wrap) }
            }
        },
    ) { scope ->
        Box(Modifier.fillMaxSize()) {
            DiffPageBody(diff, page, wrap, listState, scope, expander = expander)
            if (activeStarts.size > 1) {
                DiffJumpBar(
                    starts = activeStarts,
                    listState = listState,
                    modifier =
                        Modifier.align(Alignment.BottomCenter)
                            .padding(
                                bottom = scope.contentPadding.calculateBottomPadding() + 16.dp,
                            ),
                )
            }
        }
    }
}

@Composable
internal fun DiffPageBody(
    diff: FileDiff,
    page: DiffPageRows,
    wrap: Boolean,
    listState: LazyListState,
    scope: MiuixPageContentScope,
    extraTopPadding: Dp = 0.dp,
    bottomBarClearance: Dp = 80.dp,
    expander: DiffContextExpander = rememberDiffContextExpander(diff.path),
) {
    val direction = LocalLayoutDirection.current
    val palette = rememberDiffPalette()
    val syntaxPalette = rememberSyntaxPalette()
    val style = rememberDiffTextStyle()
    val density = LocalDensity.current
    val charAdvancePx = rememberDiffCharAdvancePx(style)
    val charWidthSp = remember(charAdvancePx, density) { with(density) { charAdvancePx.toSp() } }
    val numberWidth = remember(diff) { numberWidth(diff) }
    val gutterWidth = rememberDiffGutterWidth(diff.numbered, numberWidth, charAdvancePx)
    val hScroll = rememberScrollState()
    val widestCode = if (wrap) Dp.Unspecified else widestCodeWidth(diff, style)

    // 预高亮各 hunk（含语法着色 + 词级行内 Diff）
    val hunkHighlights =
        remember(diff, syntaxPalette, palette) {
            diff.hunks.map { hunk ->
                highlightDiffHunkLines(
                    lines = hunk.lines,
                    filePath = diff.path,
                    syntaxPalette = syntaxPalette,
                    diffPalette = palette,
                    maxLineChars = PageLineChars,
                )
            }
        }

    // 合成当前展示行（含点击展开后的上下文行，同步高亮）
    val renderedRows =
        buildRenderedDiffPage(
                diff = diff,
                page = page,
                hunkHighlights = hunkHighlights,
                expander = expander,
                syntaxPalette = syntaxPalette,
                palette = palette,
            )
            .rows

    val padding =
        PaddingValues(
            top = scope.contentPadding.calculateTopPadding() + extraTopPadding,
            bottom = scope.contentPadding.calculateBottomPadding() + bottomBarClearance,
        )
    val side =
        Modifier.padding(
            start = scope.contentPadding.calculateStartPadding(direction),
            end = scope.contentPadding.calculateEndPadding(direction),
        )

    BoxWithConstraints(
        modifier =
            Modifier.fillMaxSize()
                .then(side)
                .then(
                    if (!wrap) {
                        Modifier.zetaHorizontalScrollbar(
                            scrollState = hScroll,
                            bottomInset = scope.contentPadding.calculateBottomPadding() + 4.dp,
                            startInset = gutterWidth,
                        )
                    } else {
                        Modifier
                    },
                ),
    ) {
        val codeAreaWidthDp = (maxWidth - gutterWidth - 10.dp).coerceAtLeast(40.dp)
        val availableCols =
            with(density) { (codeAreaWidthDp.toPx() / charAdvancePx).toInt().coerceAtLeast(1) }
        val nonWrapWidth = if (wrap) Dp.Unspecified else maxOf(codeAreaWidthDp, widestCode)

        ProvideSelectionScrollViewport(
            scrollable = listState,
            contentPadding = padding,
            modifier = Modifier.fillMaxSize(),
        ) {
            TextSelectionContainer(Modifier.fillMaxSize(), scrollsInternally = true) {
                LazyColumn(
                    state = listState,
                    modifier = Modifier.fillMaxSize().miuixPageScroll(),
                    contentPadding = padding,
                ) {
                    itemsIndexed(
                        renderedRows,
                        key = { _, row -> row.key },
                        contentType = { _, row ->
                            when (row) {
                                is RenderedDiffRow.GapBar -> "diff_gap"
                                is RenderedDiffRow.CodeLine -> "diff_line"
                            }
                        },
                    ) { _, row ->
                        when (row) {
                            is RenderedDiffRow.GapBar -> {
                                val range = row.initialRange
                                val loading =
                                    range != null && expander.loadingGapIds[range.gapId] == true
                                val canExpand =
                                    range != null &&
                                        row.activeRange != null &&
                                        expander.canLoad &&
                                        !loading
                                HunkGap(
                                    palette = palette,
                                    text =
                                        if (loading) Strings.commonReading()
                                        else hunkGapText(row.gapCount),
                                    gapCount = row.gapCount,
                                    onExpand =
                                        if (canExpand) ({ expander.expand(range) }) else null,
                                )
                            }
                            is RenderedDiffRow.CodeLine ->
                                DiffLineRow(
                                    line = row.line,
                                    numbered = diff.numbered,
                                    numberWidth = numberWidth,
                                    palette = palette,
                                    style = style,
                                    wrap = wrap,
                                    maxChars = PageLineChars,
                                    highlightedText = row.highlighted,
                                    charWidthSp = charWidthSp,
                                    availableCols = availableCols,
                                    gutterWidth = gutterWidth,
                                    sharedHorizontalScroll = if (wrap) null else hScroll,
                                    noWrapCodeWidth = nonWrapWidth,
                                )
                        }
                    }
                    if (diff.truncated) {
                        item(key = "truncated", contentType = "diff_truncated") {
                            TruncatedNote()
                        }
                    }
                }
            }
        }
    }
}

/** 计算当前上下文展开状态下，每个 hunk 首行在渲染 `LazyColumn` 中的精确下标（与 [buildRenderedDiffPage] 严格同构）。 */
internal fun computeRenderedDiffStarts(
    page: DiffPageRows,
    expander: DiffContextExpander,
): List<Int> {
    if (page.starts.isEmpty()) return emptyList()
    val starts = ArrayList<Int>(page.starts.size)
    starts += 0
    var cursor = 0
    page.rows.forEachIndexed { rowIndex, row ->
        when (row) {
            is DiffPageRow.Gap -> {
                val initial = page.gapRanges[rowIndex]
                val expanded =
                    if (initial != null) expander.expandedByGapId[initial.gapId].orEmpty()
                    else emptyList()
                cursor += expanded.size
                val active = if (initial != null) expander.currentRange(initial) else null
                val shownGap = active?.count ?: if (expanded.isNotEmpty()) 0 else row.gap
                if (shownGap > 0 || (expanded.isEmpty() && row.gap == 0)) {
                    cursor++
                }
                starts += cursor
            }
            is DiffPageRow.Line -> cursor++
        }
    }
    return starts
}

internal fun buildRenderedDiffPage(
    diff: FileDiff,
    page: DiffPageRows,
    hunkHighlights: List<List<AnnotatedString>>,
    expander: DiffContextExpander,
    syntaxPalette: SyntaxPalette,
    palette: DiffPalette,
): RenderedDiffPage {
    val out = ArrayList<RenderedDiffRow>(page.rows.size + 16)
    val hunkStarts = ArrayList<Int>(page.starts.size)
    if (page.starts.isNotEmpty()) hunkStarts += 0
    var hunkIndex = 0
    var lineInHunk = 0
    page.rows.forEachIndexed { rowIndex, row ->
        when (row) {
            is DiffPageRow.Gap -> {
                val initial = page.gapRanges[rowIndex]
                val expanded =
                    if (initial != null) expander.expandedByGapId[initial.gapId].orEmpty()
                    else emptyList()
                if (expanded.isNotEmpty()) {
                    val ctxHighlighted =
                        highlightDiffHunkLines(
                            lines = expanded,
                            filePath = diff.path,
                            syntaxPalette = syntaxPalette,
                            diffPalette = palette,
                            maxLineChars = PageLineChars,
                        )
                    expanded.forEachIndexed { idx, ctxLine ->
                        out +=
                            RenderedDiffRow.CodeLine(
                                key = "exp:${initial!!.gapId}:$idx",
                                line = ctxLine,
                                highlighted = ctxHighlighted[idx],
                            )
                    }
                }
                val active = if (initial != null) expander.currentRange(initial) else null
                val shownGap = active?.count ?: if (expanded.isNotEmpty()) 0 else row.gap
                if (shownGap > 0 || (expanded.isEmpty() && row.gap == 0)) {
                    out +=
                        RenderedDiffRow.GapBar(
                            key = "gap:$rowIndex",
                            gapCount = shownGap,
                            initialRange = initial,
                            activeRange = active,
                        )
                }
                hunkStarts += out.size
                hunkIndex++
                lineInHunk = 0
            }
            is DiffPageRow.Line -> {
                val annotated =
                    hunkHighlights.getOrNull(hunkIndex)?.getOrNull(lineInHunk)
                        ?: AnnotatedString(displayLine(row.line.text, PageLineChars))
                out +=
                    RenderedDiffRow.CodeLine(
                        key = "line:$rowIndex",
                        line = row.line,
                        highlighted = annotated,
                    )
                lineInHunk++
            }
        }
    }
    return RenderedDiffPage(out, hunkStarts)
}

/** 不折行时右侧代码区的最宽内容宽度（行号槽固定在左侧，不再算入横滚区宽度）。 */
@Composable
private fun widestCodeWidth(diff: FileDiff, style: TextStyle): Dp {
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    return remember(diff, style, density) {
        var widest: DiffLine? = null
        var widestCols = -1
        for (hunk in diff.hunks) {
            for (line in hunk.lines) {
                val cols = estimateVisualColumns(line.text, PageLineChars)
                if (cols > widestCols) {
                    widestCols = cols
                    widest = line
                }
            }
        }
        val text = displayLine(widest?.text.orEmpty(), PageLineChars)
        val px = measurer.measure(text, style = style, softWrap = false, maxLines = 1).size.width
        with(density) { px.toDp() } + 24.dp
    }
}

/** 浮在底部的「上一处 1 / 3 下一处」，可选附带多文件审查时的「上一文件 / 下一文件」。 */
@Composable
internal fun DiffJumpBar(
    starts: List<Int>,
    listState: LazyListState,
    modifier: Modifier,
    onPrevFile: (() -> Unit)? = null,
    onNextFile: (() -> Unit)? = null,
) {
    val scope = rememberCoroutineScope()
    val current by
        remember(starts, listState) {
            derivedStateOf {
                if (starts.isEmpty()) 0
                else if (!listState.canScrollForward) starts.lastIndex
                else starts.indexOfLast { it <= listState.firstVisibleItemIndex }.coerceAtLeast(0)
            }
        }
    fun jump(to: Int) {
        val row = starts.getOrNull(to) ?: return
        scope.launch { listState.animateScrollToItem(row) }
    }
    Row(
        modifier = modifier.solidFloatSurface().height(44.dp).padding(horizontal = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        InPanelSurface {
            if (onPrevFile != null) {
                ActionPill(
                    text = Strings.chatDiffPrevFile(),
                    onClick = onPrevFile,
                )
            }
            if (starts.size > 1) {
                ActionPill(
                    text = Strings.chatDiffPrevious(),
                    onClick = { jump(current - 1) },
                    enabled = current > 0,
                )
                SmallNote("${current + 1} / ${starts.size}", Modifier.padding(horizontal = 10.dp))
                ActionPill(
                    text = Strings.chatDiffNext(),
                    onClick = { jump(current + 1) },
                    enabled = current < starts.lastIndex,
                )
            }
            if (onNextFile != null) {
                ActionPill(
                    text = Strings.chatDiffNextFile(),
                    onClick = onNextFile,
                )
            }
        }
    }
}
