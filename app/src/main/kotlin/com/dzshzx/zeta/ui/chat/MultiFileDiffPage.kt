package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.indication
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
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
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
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
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.pageBlock
import com.dzshzx.zeta.ui.components.miuix.transparentTouchHeight
import com.dzshzx.zeta.ui.components.rememberSetWrapLines
import com.dzshzx.zeta.ui.components.rememberWrapLines
import com.dzshzx.zeta.ui.components.tonalFill
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val FileTabStripHeight = 48.dp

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

/** 工作组或编辑步骤内存在 2 个及以上文件改动时的单一聚合入口条，点击进入 [MultiFileDiffPage]。 */
@Composable
internal fun MultiFileDiffSummaryRow(
    diffs: List<FileDiff>,
    modifier: Modifier = Modifier,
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
                .pageBlock()
                .heightIn(min = 48.dp)
                .clickable(role = Role.Button) {
                    host.openMultiDiff = MultiFileDiffTarget(diffs = diffs, initialIndex = 0)
                }
                .padding(horizontal = 12.dp, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(
            imageVector = MiuixSymbolIcons.Layers,
            contentDescription = null,
            modifier = Modifier.size(16.dp),
            tint = colors.primary,
        )
        Spacer(Modifier.width(8.dp))
        Text(
            text = Strings.chatViewAllDiffs(diffs.size),
            style = MiuixTheme.textStyles.footnote1,
            fontWeight = ZetaFontWeight.ItemTitle,
            color = colors.primary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        ChangeCounts(totalAdded, totalRemoved, Modifier.padding(start = 8.dp))
        Spacer(Modifier.width(4.dp))
        Icon(
            imageVector = MiuixSymbolIcons.ChevronForward,
            contentDescription = null,
            modifier = Modifier.size(14.dp),
            tint = colors.onSurfaceVariantSummary,
        )
    }
}

/**
 * 多文件聚合 Diff 审查页：
 * - 顶部横向文件切换条（`LazyRow`，`contentType = "diff_file_tab"`，显示文件名与 `+A −D`）；
 * - 主体复用 [DiffPageBody]（完整语法着色 + 词级行内 Diff + `wrapLines` 续行缩进 + 固定行号槽 + 可展开 `HunkGap`）；
 * - 底部 [DiffJumpBar] 同时提供 hunk 跳转与上/下一文件切换。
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
    val listState = rememberLazyListState()
    val tabRowState = rememberLazyListState()
    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }

    LaunchedEffect(safeIndex) {
        listState.scrollToItem(0)
        tabRowState.animateScrollToItem(safeIndex)
    }

    MiuixPageScaffold(
        title = pathName(currentDiff.path).ifEmpty { Strings.filePreviewFallbackTitle() },
        subtitle =
            listOfNotNull(
                    "${safeIndex + 1} / ${diffs.size}",
                    kindLabel(currentDiff),
                    "+${currentDiff.added} −${currentDiff.removed}",
                )
                .joinToString(" · "),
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
    ) { scope ->
        val colors = MiuixTheme.colorScheme
        Box(Modifier.fillMaxSize()) {
            DiffPageBody(
                diff = currentDiff,
                page = page,
                wrap = wrap,
                listState = listState,
                scope = scope,
                extraTopPadding = FileTabStripHeight,
                expander = expander,
                rendered = rendered,
            )
            Column(
                modifier =
                    Modifier.align(Alignment.TopStart)
                        .fillMaxWidth()
                        .padding(top = scope.contentPadding.calculateTopPadding())
                        .background(colors.background),
            ) {
                LazyRow(
                    state = tabRowState,
                    modifier = Modifier.fillMaxWidth().height(FileTabStripHeight),
                    contentPadding = PaddingValues(horizontal = 14.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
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
                        val interaction = remember { MutableInteractionSource() }
                        Box(
                            modifier =
                                Modifier.defaultMinSize(minWidth = 48.dp)
                                    .transparentTouchHeight(visualMinHeight = 30.dp)
                                    .semantics { selected = active }
                                    .clickable(
                                        interactionSource = interaction,
                                        indication = null,
                                        role = Role.Tab,
                                    ) {
                                        selectedIndex = index
                                    },
                            contentAlignment = Alignment.Center,
                        ) {
                            Row(
                                modifier =
                                    Modifier.heightIn(min = 30.dp)
                                        .clip(CircleShape)
                                        .background(bg, CircleShape)
                                        .border(0.5.dp, borderColor, CircleShape)
                                        .indication(interaction, LocalIndication.current)
                                        .padding(horizontal = 11.dp, vertical = 5.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Text(
                                    text =
                                        pathName(diff.path).ifEmpty {
                                            Strings.filePreviewFallbackTitle()
                                        },
                                    style = MiuixTheme.textStyles.footnote1,
                                    fontWeight =
                                        if (active) ZetaFontWeight.ItemTitle
                                        else ZetaFontWeight.Body,
                                    color = if (active) colors.primary else colors.onBackground,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                ChangeCounts(diff.added, diff.removed)
                            }
                        }
                    }
                }
                Box(Modifier.fillMaxWidth().height(0.5.dp).background(colors.dividerLine))
            }
            if (activeStarts.size > 1 || diffs.size > 1) {
                DiffJumpBar(
                    starts = activeStarts,
                    listState = listState,
                    onPrevFile = if (safeIndex > 0) ({ selectedIndex = safeIndex - 1 }) else null,
                    onNextFile =
                        if (safeIndex < diffs.lastIndex) ({ selectedIndex = safeIndex + 1 })
                        else null,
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
