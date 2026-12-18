package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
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
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.MiuixPageContentScope
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.OnGlassPanel
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.glassFloatSurface
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import kotlinx.coroutines.launch

/** 整页里一行最多画多少字，压缩过的代码一行能有几十万字。 */
private const val PageLineChars = 4_000

/** 整页对比里的一项：一行改动，或两处改动之间的分隔（[gap] 是隔了多少没改的行，0 表示不知道）。 */
@Immutable
internal sealed interface DiffPageRow {
    @Immutable data class Line(val line: DiffLine) : DiffPageRow

    @Immutable data class Gap(val gap: Int) : DiffPageRow
}

/** 摊平成一行一项，[starts] 是各处改动第一行的下标。 */
@Immutable internal class DiffPageRows(val rows: List<DiffPageRow>, val starts: List<Int>)

internal fun diffPageRows(diff: FileDiff): DiffPageRows {
    val rows = ArrayList<DiffPageRow>(diff.lineCount + diff.hunks.size)
    val starts = ArrayList<Int>(diff.hunks.size)
    var lastLine: Int? = null
    for (hunk in diff.hunks) {
        if (starts.isNotEmpty()) {
            val first = hunk.lines.firstNotNullOfOrNull { it.newLine }
            val before = lastLine
            val gap =
                if (diff.numbered && first != null && before != null) first - before - 1 else 0
            rows += DiffPageRow.Gap(gap.coerceAtLeast(0))
        }
        starts += rows.size
        hunk.lines.mapTo(rows) { DiffPageRow.Line(it) }
        lastLine = hunk.lines.lastOrNull { it.newLine != null }?.newLine ?: lastLine
    }
    return DiffPageRows(rows, starts)
}

/** 一处文件改动的整页对比：一路滚到底，不再有卡片里套滚动；改了不止一处时底部可以跳到上一处、下一处。 */
@Composable
internal fun DiffPreviewPage(diff: FileDiff, onBack: () -> Unit) {
    val wrap = LocalWrapLines.current
    val setWrap = LocalSetWrapLines.current
    val page = remember(diff) { diffPageRows(diff) }
    val listState = rememberLazyListState()
    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }
    MiuixPageScaffold(
        title = pathName(diff.path).ifEmpty { Strings.filePreviewFallbackTitle() },
        subtitle =
            listOfNotNull(
                    kindLabel(diff),
                    "+${diff.added} −${diff.removed}",
                    Strings.chatDiffPlaces(page.starts.size).takeIf { page.starts.size > 1 },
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
            DiffPageBody(diff, page, wrap, listState, scope)
            if (page.starts.size > 1) {
                DiffJumpBar(
                    starts = page.starts,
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
private fun DiffPageBody(
    diff: FileDiff,
    page: DiffPageRows,
    wrap: Boolean,
    listState: LazyListState,
    scope: MiuixPageContentScope,
) {
    val direction = LocalLayoutDirection.current
    val padding =
        PaddingValues(
            top = scope.contentPadding.calculateTopPadding(),
            bottom = scope.contentPadding.calculateBottomPadding() + 80.dp,
        )
    val side =
        Modifier.padding(
            start = scope.contentPadding.calculateStartPadding(direction),
            end = scope.contentPadding.calculateEndPadding(direction),
        )
    ProvideSelectionScrollViewport(
        scrollable = listState,
        contentPadding = padding,
        modifier = Modifier.fillMaxSize().then(side),
    ) {
        TextSelectionContainer(Modifier.fillMaxSize(), scrollsInternally = true) {
            if (wrap) {
                DiffLines(diff, page, true, listState, padding, Modifier.fillMaxSize())
            } else {
                val contentWidth = widestLine(diff)
                BoxWithConstraints(Modifier.fillMaxSize()) {
                    val width = maxOf(maxWidth, contentWidth)
                    Box(Modifier.fillMaxSize().horizontalScroll(rememberScrollState())) {
                        DiffLines(diff, page, false, listState, padding, Modifier.width(width))
                    }
                }
            }
        }
    }
}

@Composable
private fun DiffLines(
    diff: FileDiff,
    page: DiffPageRows,
    wrap: Boolean,
    listState: LazyListState,
    padding: PaddingValues,
    modifier: Modifier,
) {
    val palette = rememberDiffPalette()
    val style = rememberDiffTextStyle()
    val numberWidth = remember(diff) { numberWidth(diff) }
    LazyColumn(
        state = listState,
        modifier = modifier.miuixPageScroll(),
        contentPadding = padding,
    ) {
        itemsIndexed(
            page.rows,
            key = { index, _ -> index },
            contentType = { _, row -> row is DiffPageRow.Gap },
        ) { _, row ->
            when (row) {
                is DiffPageRow.Gap ->
                    HunkGap(palette, if (row.gap > 0) Strings.chatUnchangedLines(row.gap) else "⋯")
                is DiffPageRow.Line ->
                    DiffLineRow(
                        row.line,
                        diff.numbered,
                        numberWidth,
                        palette,
                        style,
                        wrap = wrap,
                        maxChars = PageLineChars,
                    )
            }
        }
        if (diff.truncated) item(key = "truncated") { TruncatedNote() }
    }
}

/** 不折行时整份内容要多宽：只量看起来最长的一行，加上行号栏。 */
@Composable
private fun widestLine(diff: FileDiff): Dp {
    val measurer = rememberTextMeasurer()
    val style = rememberDiffTextStyle()
    val density = LocalDensity.current
    return remember(diff, style, density) {
        val lines = diff.hunks.flatMap { it.lines }
        val widest = lines.maxByOrNull { estimateVisualColumns(it.text.take(PageLineChars)) }
        val gutter = "0".repeat(numberWidth(diff) + 2)
        val text = gutter + displayLine(widest?.text.orEmpty(), PageLineChars)
        val px = measurer.measure(text, style = style, softWrap = false, maxLines = 1).size.width
        with(density) { px.toDp() } + 32.dp
    }
}

/** 浮在底部的「上一处 1 / 3 下一处」。 */
@Composable
private fun DiffJumpBar(starts: List<Int>, listState: LazyListState, modifier: Modifier) {
    val scope = rememberCoroutineScope()
    val current by
        remember(starts, listState) {
            derivedStateOf {
                if (!listState.canScrollForward) starts.lastIndex
                else starts.indexOfLast { it <= listState.firstVisibleItemIndex }.coerceAtLeast(0)
            }
        }
    fun jump(to: Int) {
        val row = starts.getOrNull(to) ?: return
        scope.launch { listState.animateScrollToItem(row) }
    }
    Row(
        modifier = modifier.glassFloatSurface().height(44.dp).padding(horizontal = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        OnGlassPanel {
            ActionPill(
                text = Strings.chatDiffPrevious(),
                onClick = { jump(current - 1) },
                enabled = current > 0,
            )
            SmallNote("${current + 1} / ${starts.size}", Modifier.padding(horizontal = 12.dp))
            ActionPill(
                text = Strings.chatDiffNext(),
                onClick = { jump(current + 1) },
                enabled = current < starts.lastIndex,
            )
        }
    }
}
