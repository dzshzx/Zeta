package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.animateScrollBy
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WorkStep
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.miuix.HorizontalDivider
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.pageBlock
import com.dzshzx.zeta.ui.components.rememberSetWrapLines
import com.dzshzx.zeta.ui.components.rememberWrapLines
import com.dzshzx.zeta.ui.components.tonalFill
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val FileTabStripHeight = 46.dp

@Immutable
internal data class MultiFileDiffTarget(
    val diffs: List<FileDiff>,
    val initialIndex: Int = 0,
)

/** 从工作组步骤中收集全部可审查的文件 Diff（单步多 Diff 优先展开，保持原有顺序）。 */
internal fun collectWorkItemDiffs(steps: List<WorkStep>): List<FileDiff> {
    val out = ArrayList<FileDiff>()
    for (step in steps) {
        val tool = step as? ToolStep ?: continue
        if (tool.diffs.isNotEmpty()) {
            out += tool.diffs
        } else if (tool.diff != null) {
            out += tool.diff
        }
    }
    return out
}

/**
 * 工作组或编辑步骤内存在 2 个及以上文件改动时的单一聚合入口条，点击进入 [MultiFileDiffPage]。 当紧邻下方就是同一个编辑步骤时，可传 `showCounts = false`
 * 避免重复显示相同的增删总数。
 */
@Composable
internal fun MultiFileDiffSummaryRow(
    diffs: List<FileDiff>,
    modifier: Modifier = Modifier,
    showCounts: Boolean = true,
) {
    if (diffs.size < 2) return
    val host = LocalFilePreviewHost.current ?: return
    val colors = MiuixTheme.colorScheme
    val totalAdded = remember(diffs) { diffs.sumOf { it.added } }
    val totalRemoved = remember(diffs) { diffs.sumOf { it.removed } }
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .testTag("diff_multi_summary")
                .pageBlock()
                .clickable(role = Role.Button) {
                    host.openMultiDiff = MultiFileDiffTarget(diffs = diffs, initialIndex = 0)
                }
                .padding(horizontal = ZetaSpacing.Md, vertical = ZetaSpacing.Sm),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(
            imageVector = MiuixSymbolIcons.Layers,
            contentDescription = null,
            modifier = Modifier.size(ZetaIconSize.Md),
            tint = colors.primary,
        )
        Spacer(Modifier.width(ZetaSpacing.Sm))
        Text(
            text = Strings.chatViewAllDiffs(diffs.size),
            style = MiuixTheme.textStyles.footnote1,
            fontWeight = ZetaFontWeight.ItemTitle,
            color = colors.primary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        if (showCounts) {
            ChangeCounts(totalAdded, totalRemoved, Modifier.padding(start = ZetaSpacing.Sm))
        }
        Spacer(Modifier.width(ZetaSpacing.Xs))
        Icon(
            imageVector = MiuixSymbolIcons.ChevronForward,
            contentDescription = null,
            modifier = Modifier.size(ZetaIconSize.Sm),
            tint = colors.onSurfaceVariantSummary,
        )
    }
}

/** 将目标标签项平滑滚动到横向列表视口中央，避免被贴到左右边界裁切。 */
private suspend fun LazyListState.animateCenterItem(index: Int) {
    var item = layoutInfo.visibleItemsInfo.firstOrNull { it.index == index }
    if (item == null) {
        animateScrollToItem(index)
        item = layoutInfo.visibleItemsInfo.firstOrNull { it.index == index } ?: return
    }
    val viewportCenter = (layoutInfo.viewportStartOffset + layoutInfo.viewportEndOffset) / 2
    val itemCenter = item.offset + item.size / 2
    val delta = (itemCenter - viewportCenter).toFloat()
    if (delta != 0f) {
        animateScrollBy(delta)
    }
}

/**
 * 多文件聚合 Diff 审查页：
 * - 顶部保留批次级汇总标题与总增删数，不与下方高亮标签复读；
 * - 顶部横向文件切换条负责文件级切换（`LazyRow` 留有左右安全边距，切换时自动滚至视口中央）；
 * - 每个文件独立保留自己的 `LazyListState` 滚动位置与改动处进度；
 * - 底部停靠固定三槽位实底 [DiffJumpBar]，高度与按钮横向位置不随文件改动处数量跳变。
 */
@Composable
internal fun MultiFileDiffPage(
    target: MultiFileDiffTarget,
    onBack: () -> Unit,
) {
    val diffs = target.diffs
    if (diffs.isEmpty()) {
        LaunchedEffect(Unit) { onBack() }
        return
    }
    val wrap = rememberWrapLines()
    val setWrap = rememberSetWrapLines()
    val diffKeys = remember(diffs) { diffs.map { it.path } }
    val totalAdded = remember(diffs) { diffs.sumOf { it.added } }
    val totalRemoved = remember(diffs) { diffs.sumOf { it.removed } }
    var selectedIndex by
        rememberSaveable(diffKeys, target.initialIndex) {
            mutableIntStateOf(target.initialIndex.coerceIn(0, diffs.lastIndex))
        }
    val safeIndex = selectedIndex.coerceIn(0, diffs.lastIndex)
    val currentDiff = diffs[safeIndex]
    val page = remember(currentDiff) { diffPageRows(currentDiff) }
    val expander =
        rememberDiffContextExpander(
            diffPath = currentDiff.path,
            cacheKey = "$safeIndex:${currentDiff.path}",
        )
    val rendered = rememberRenderedDiffPage(currentDiff, page, expander)
    val activeStarts = rendered.hunkStarts
    val listStates = remember(diffKeys) { List(diffs.size) { LazyListState() } }
    val listState = listStates[safeIndex]
    val tabRowState = rememberLazyListState()
    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }

    LaunchedEffect(safeIndex) { tabRowState.animateCenterItem(safeIndex) }

    MiuixPageScaffold(
        title = Strings.chatViewAllDiffs(diffs.size),
        modifier = Modifier.testTag("diff_multi_page"),
        subtitle = "${safeIndex + 1} / ${diffs.size} · +$totalAdded −$totalRemoved",
        onBack = onBack,
        isContentScrolled = scrolled,
        actions = {
            FilePreviewMenu {
                copyPath(currentDiff.path)
                val copyable = diffCopyText(currentDiff)
                if (copyable.isNotEmpty()) copyAll("diff", copyable)
                wrapToggle(wrap) { setWrap(!wrap) }
            }
        },
        bottomBar = { DiffJumpBar(starts = activeStarts, listState = listState) },
    ) { scope ->
        val colors = MiuixTheme.colorScheme
        val density = LocalDensity.current
        var tabStripHeight by remember { mutableStateOf(FileTabStripHeight) }
        Box(Modifier.fillMaxSize()) {
            DiffPageBody(
                diff = currentDiff,
                page = page,
                wrap = wrap,
                listState = listState,
                scope = scope,
                extraTopPadding = tabStripHeight,
                expander = expander,
                rendered = rendered,
            )
            Column(
                modifier =
                    Modifier.align(Alignment.TopStart)
                        .fillMaxWidth()
                        .padding(top = scope.contentPadding.calculateTopPadding())
                        .background(colors.background)
                        .onSizeChanged { size ->
                            val measured = with(density) { size.height.toDp() }
                            if (measured > 0.dp) tabStripHeight = measured
                        },
            ) {
                LazyRow(
                    state = tabRowState,
                    modifier =
                        Modifier.fillMaxWidth()
                            .padding(horizontal = ZetaSpacing.Md)
                            .testTag("diff_file_tabs")
                            .heightIn(min = FileTabStripHeight)
                            .padding(vertical = ZetaSpacing.Xs),
                    contentPadding = PaddingValues(horizontal = ZetaSpacing.Xs),
                    horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    itemsIndexed(
                        diffs,
                        key = { idx, d -> "${d.path}:$idx" },
                        contentType = { _, _ -> "diff_file_tab" },
                    ) { index, diff ->
                        val active = index == safeIndex
                        val bg =
                            if (active) colors.primary.copy(alpha = 0.14f) else colors.tonalFill
                        val borderColor = if (active) colors.primary else colors.dividerLine
                        Row(
                            modifier =
                                Modifier.heightIn(min = 30.dp)
                                    .testTag("diff_file_tab_$index")
                                    .clip(CircleShape)
                                    .background(bg, CircleShape)
                                    .border(ZetaStroke.Hairline.dp, borderColor, CircleShape)
                                    .semantics { selected = active }
                                    .clickable(role = Role.Tab) { selectedIndex = index }
                                    .padding(
                                        horizontal = ZetaSpacing.Md,
                                        vertical = ZetaSpacing.Xs,
                                    ),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Xs),
                        ) {
                            Text(
                                text =
                                    pathName(diff.path).ifEmpty {
                                        Strings.filePreviewFallbackTitle()
                                    },
                                style = MiuixTheme.textStyles.footnote1,
                                fontWeight =
                                    if (active) ZetaFontWeight.ItemTitle else ZetaFontWeight.Body,
                                color = if (active) colors.primary else colors.onBackground,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            ChangeCounts(diff.added, diff.removed)
                        }
                    }
                }
                HorizontalDivider()
            }
        }
    }
}
