package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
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
import androidx.compose.ui.platform.testTag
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
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.HorizontalDivider
import com.dzshzx.zeta.ui.components.miuix.MiuixPageContentScope
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.rememberSetWrapLines
import com.dzshzx.zeta.ui.components.rememberWrapLines
import com.dzshzx.zeta.ui.components.zetaHorizontalScrollbar
import com.dzshzx.zeta.ui.markdown.SyntaxPalette
import com.dzshzx.zeta.ui.markdown.rememberSyntaxPalette
import java.util.concurrent.ConcurrentHashMap
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.theme.MiuixTheme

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
    val expander = rememberDiffContextExpander(diff.path, cacheKey = diff)
    val rendered = rememberRenderedDiffPage(diff, page, expander)
    val activeStarts = rendered.hunkStarts
    val listState = rememberLazyListState()
    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }
    MiuixPageScaffold(
        title = pathName(diff.path).ifEmpty { Strings.filePreviewFallbackTitle() },
        modifier = Modifier.testTag("diff_single_page"),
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
        bottomBar =
            if (activeStarts.size > 1) {
                { DiffJumpBar(starts = activeStarts, listState = listState) }
            } else {
                null
            },
    ) { scope ->
        Box(Modifier.fillMaxSize()) {
            DiffPageBody(
                diff = diff,
                page = page,
                wrap = wrap,
                listState = listState,
                scope = scope,
                expander = expander,
                rendered = rendered,
            )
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
    expander: DiffContextExpander = rememberDiffContextExpander(diff.path, cacheKey = diff),
    rendered: RenderedDiffPage = rememberRenderedDiffPage(diff, page, expander),
) {
    val direction = LocalLayoutDirection.current
    val palette = rememberDiffPalette()
    val style = rememberDiffTextStyle()
    val density = LocalDensity.current
    val charAdvancePx = rememberDiffCharAdvancePx(style)
    val charWidthSp = remember(charAdvancePx, density) { with(density) { charAdvancePx.toSp() } }
    val numberWidth = remember(diff) { numberWidth(diff) }
    val gutterWidth = rememberDiffGutterWidth(diff.numbered, numberWidth, charAdvancePx)
    val hScroll = rememberScrollState()
    val renderedRows = rendered.rows
    val noWrapLayout = rememberDiffNoWrapLayout(renderedRows, style, wrap)

    val listContentPadding = PaddingValues(vertical = ZetaSpacing.Sm)
    val viewportInsets =
        Modifier.padding(
            start = scope.contentPadding.calculateStartPadding(direction),
            end = scope.contentPadding.calculateEndPadding(direction),
            top = scope.contentPadding.calculateTopPadding() + extraTopPadding,
            bottom = scope.contentPadding.calculateBottomPadding(),
        )

    BoxWithConstraints(
        modifier =
            Modifier.fillMaxSize()
                .then(viewportInsets)
                .then(
                    if (!wrap) {
                        Modifier.zetaHorizontalScrollbar(
                            scrollState = hScroll,
                            bottomInset = ZetaSpacing.Xs,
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
        val nonWrapWidth = if (wrap) Dp.Unspecified else maxOf(codeAreaWidthDp, noWrapLayout.width)

        ProvideSelectionScrollViewport(
            scrollable = listState,
            contentPadding = listContentPadding,
            modifier = Modifier.fillMaxSize(),
        ) {
            TextSelectionContainer(Modifier.fillMaxSize(), scrollsInternally = true) {
                LazyColumn(
                    state = listState,
                    modifier = Modifier.fillMaxSize().miuixPageScroll().testTag("diff_code_list"),
                    contentPadding = listContentPadding,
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
                                        range.expandable &&
                                        row.activeRange != null &&
                                        row.activeRange.expandable &&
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
                                    noWrapSoftWrap =
                                        !wrap &&
                                            noWrapLayout.hasOverflow &&
                                            estimateVisualColumns(row.highlighted.text) >
                                                noWrapLayout.maxColumns,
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

private data class GapStepState(
    val initial: HunkGapRange?,
    val expanded: List<DiffLine>,
    val active: HunkGapRange?,
    val shownGap: Int,
    val showGapBar: Boolean,
)

private fun resolveGapStep(
    rowIndex: Int,
    gap: Int,
    page: DiffPageRows,
    expander: DiffContextExpander,
): GapStepState {
    val initial = page.gapRanges[rowIndex]
    val expanded =
        if (initial != null) expander.expandedByGapId[initial.gapId].orEmpty() else emptyList()
    val active = if (initial != null) expander.currentRange(initial) else null
    val exhausted =
        initial != null && expander.remainingByGapId.containsKey(initial.gapId) && active == null
    val shownGap =
        when {
            active != null -> active.count
            exhausted || expanded.isNotEmpty() -> 0
            else -> gap
        }
    val showGapBar = shownGap > 0 || (expanded.isEmpty() && gap == 0 && !exhausted)
    return GapStepState(initial, expanded, active, shownGap, showGapBar)
}

private class ExpandedGapHighlightCache(
    private val filePath: String,
    private val syntaxPalette: SyntaxPalette,
    private val diffPalette: DiffPalette,
) {
    private data class Entry(
        val lines: List<DiffLine>,
        val highlighted: List<AnnotatedString>,
    )

    private val entries = ConcurrentHashMap<String, Entry>()

    fun getOrHighlight(gapId: String, lines: List<DiffLine>): List<AnnotatedString> {
        val cached = entries[gapId]
        if (cached != null && (cached.lines === lines || cached.lines == lines)) {
            return cached.highlighted
        }
        val computed =
            highlightDiffHunkLines(
                lines = lines,
                filePath = filePath,
                syntaxPalette = syntaxPalette,
                diffPalette = diffPalette,
                maxLineChars = PageLineChars,
            )
        entries[gapId] = Entry(lines = lines, highlighted = computed)
        return computed
    }
}

/** 记忆化构造整页 Diff 行列表与各 hunk 起始下标：按 gapId 缓存展开行高亮，且仅在展开状态变化时重组合成结果。 */
@Composable
internal fun rememberRenderedDiffPage(
    diff: FileDiff,
    page: DiffPageRows,
    expander: DiffContextExpander,
    syntaxPalette: SyntaxPalette = rememberSyntaxPalette(),
    palette: DiffPalette = rememberDiffPalette(),
): RenderedDiffPage {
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
    val expandedCache =
        remember(diff.path, expander, syntaxPalette, palette) {
            ExpandedGapHighlightCache(diff.path, syntaxPalette, palette)
        }
    val rendered by
        remember(page, hunkHighlights, expander, expandedCache) {
            derivedStateOf {
                assembleRenderedDiffPage(
                    page = page,
                    hunkHighlights = hunkHighlights,
                    expander = expander,
                    highlightExpanded = expandedCache::getOrHighlight,
                )
            }
        }
    return rendered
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
                val step = resolveGapStep(rowIndex, row.gap, page, expander)
                cursor += step.expanded.size
                if (step.showGapBar) cursor++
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
): RenderedDiffPage =
    assembleRenderedDiffPage(
        page = page,
        hunkHighlights = hunkHighlights,
        expander = expander,
        highlightExpanded = { _, expanded ->
            highlightDiffHunkLines(
                lines = expanded,
                filePath = diff.path,
                syntaxPalette = syntaxPalette,
                diffPalette = palette,
                maxLineChars = PageLineChars,
            )
        },
    )

private fun assembleRenderedDiffPage(
    page: DiffPageRows,
    hunkHighlights: List<List<AnnotatedString>>,
    expander: DiffContextExpander,
    highlightExpanded: (gapId: String, lines: List<DiffLine>) -> List<AnnotatedString>,
): RenderedDiffPage {
    val out = ArrayList<RenderedDiffRow>(page.rows.size + 16)
    val hunkStarts = ArrayList<Int>(page.starts.size)
    if (page.starts.isNotEmpty()) hunkStarts += 0
    var hunkIndex = 0
    var lineInHunk = 0
    page.rows.forEachIndexed { rowIndex, row ->
        when (row) {
            is DiffPageRow.Gap -> {
                val step = resolveGapStep(rowIndex, row.gap, page, expander)
                if (step.expanded.isNotEmpty()) {
                    val gapId = step.initial!!.gapId
                    val ctxHighlighted = highlightExpanded(gapId, step.expanded)
                    step.expanded.forEachIndexed { idx, ctxLine ->
                        out +=
                            RenderedDiffRow.CodeLine(
                                key = "exp:$gapId:$idx",
                                line = ctxLine,
                                highlighted = ctxHighlighted[idx],
                            )
                    }
                }
                if (step.showGapBar) {
                    out +=
                        RenderedDiffRow.GapBar(
                            key = "gap:$rowIndex",
                            gapCount = step.shownGap,
                            initialRange = step.initial,
                            activeRange = step.active,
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

/** 不折行时右侧代码区的最宽内容宽度（扫描渲染行含已展开上下文，并限制在 Compose 安全宽度上限内）。 */
@Composable
private fun rememberDiffNoWrapLayout(
    rows: List<RenderedDiffRow>,
    style: TextStyle,
    wrap: Boolean,
): NoWrapLayout {
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    return remember(rows, style, density, wrap) {
        if (wrap) {
            NoWrapLayout(Dp.Unspecified, Int.MAX_VALUE, hasOverflow = false)
        } else {
            val charWidthPx =
                measurer
                    .measure("M", style = style, softWrap = false, maxLines = 1)
                    .size
                    .width
                    .coerceAtLeast(1)
            val padPx = with(density) { 24.dp.roundToPx() }
            val maxContentPx = (MAX_NO_WRAP_WIDTH_PX - padPx).coerceAtLeast(0)
            val maxColumns = (maxContentPx / (charWidthPx * 1.1f)).toInt().coerceAtLeast(1)
            var widestText = ""
            var widestCols = -1
            var longestText = ""
            var hasOverflow = false
            for (row in rows) {
                val codeRow = row as? RenderedDiffRow.CodeLine ?: continue
                val text = codeRow.highlighted.text
                val cols = estimateVisualColumns(text)
                if (cols > maxColumns) {
                    hasOverflow = true
                    continue
                }
                if (cols > widestCols) {
                    widestCols = cols
                    widestText = text
                }
                if (text.length > longestText.length) {
                    longestText = text
                }
            }
            val measuredPx =
                if (widestText.isEmpty() && longestText.isEmpty()) 0
                else {
                    setOf(widestText, longestText).maxOf {
                        measurer
                            .measure(it, style = style, softWrap = false, maxLines = 1)
                            .size
                            .width
                    }
                }
            val estimatedPx = (widestCols.coerceAtLeast(0) * charWidthPx * 1.05f).toInt()
            val contentPx = maxOf(estimatedPx, measuredPx)
            val clampedPx =
                if (hasOverflow) MAX_NO_WRAP_WIDTH_PX
                else (contentPx + padPx).coerceAtMost(MAX_NO_WRAP_WIDTH_PX)
            val overflowed = hasOverflow || contentPx > maxContentPx
            NoWrapLayout(with(density) { clampedPx.toDp() }, maxColumns, overflowed)
        }
    }
}

/** 停靠在底部的实底固定三槽位「上一处 | 1 / 3 | 下一处」跳转栏，不随改动处数量伸缩或遮挡代码。 */
@Composable
internal fun DiffJumpBar(
    starts: List<Int>,
    listState: LazyListState,
    modifier: Modifier = Modifier,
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
    Column(modifier = modifier.fillMaxWidth().background(MiuixTheme.colorScheme.surface)) {
        HorizontalDivider()
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .background(MiuixTheme.colorScheme.surface)
                    .testTag("diff_jump_bar")
                    .heightIn(min = ZetaControlSize.Touch)
                    .padding(horizontal = ZetaSpacing.Lg, vertical = ZetaSpacing.Sm),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            ActionPill(
                text = Strings.chatDiffPrevious(),
                onClick = { jump(current - 1) },
                enabled = starts.size > 1 && current > 0,
                modifier = Modifier.testTag("diff_prev_hunk"),
            )
            SmallNote(
                "${if (starts.isEmpty()) 0 else current + 1} / ${starts.size}",
                Modifier.testTag("diff_hunk_pos"),
            )
            ActionPill(
                text = Strings.chatDiffNext(),
                onClick = { jump(current + 1) },
                enabled = starts.size > 1 && current < starts.lastIndex,
                modifier = Modifier.testTag("diff_next_hunk"),
            )
        }
    }
}
