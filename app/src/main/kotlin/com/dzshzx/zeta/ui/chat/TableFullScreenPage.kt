package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.tonalFill
import com.dzshzx.zeta.ui.components.zetaHorizontalScrollbar
import com.dzshzx.zeta.ui.markdown.MarkdownColumnAlign
import com.dzshzx.zeta.ui.markdown.MarkdownTable
import com.dzshzx.zeta.ui.markdown.markdownTableToCsv
import com.dzshzx.zeta.ui.markdown.markdownTableToMarkdown
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** Markdown 宽表格全屏查看页：固定表头行 + 虚拟化数据行 + 统一轻量横向滚动条（无渐隐）+ 复制 CSV / 复制 Markdown。 */
@Composable
internal fun TableFullScreenPage(table: MarkdownTable, onBack: () -> Unit) {
    val context = LocalContext.current
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    val direction = LocalLayoutDirection.current
    val listState = rememberLazyListState()
    val hScroll = rememberScrollState()
    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }
    val colWidths = remember(table) { tableFullScreenColumnWidths(table) }

    MiuixPageScaffold(
        title = Strings.filePreviewModeTable(),
        subtitle = Strings.filePreviewCsvRowsMeta(table.rows.size, table.header.size),
        onBack = onBack,
        isContentScrolled = scrolled,
        actions = {
            FilePreviewMenu {
                action(Strings.markdownCopyCsv(), MiuixSymbolIcons.Copy) {
                    copyText(context, "csv", markdownTableToCsv(table))
                }
                action(Strings.markdownCopyMarkdown(), MiuixSymbolIcons.Copy) {
                    copyText(context, "markdown", markdownTableToMarkdown(table))
                }
            }
        },
    ) { scope ->
        val topPad = scope.contentPadding.calculateTopPadding()
        val bottomPad = scope.contentPadding.calculateBottomPadding()
        val startPad = scope.contentPadding.calculateStartPadding(direction)
        val endPad = scope.contentPadding.calculateEndPadding(direction)

        Column(
            modifier =
                Modifier.fillMaxSize()
                    .padding(start = startPad, end = endPad, top = topPad)
                    .zetaHorizontalScrollbar(hScroll, bottomInset = bottomPad + 4.dp),
        ) {
            // 固定表头行与下方数据行共享同一横向滚动状态，确保列宽严格对齐
            Row(
                modifier =
                    Modifier.fillMaxWidth()
                        .background(colors.secondaryContainer)
                        .horizontalScroll(hScroll),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                table.header.forEachIndexed { col, cell ->
                    val align = table.alignments.getOrNull(col).toTextAlign()
                    Box(
                        modifier =
                            Modifier.width(colWidths[col])
                                .padding(horizontal = 12.dp, vertical = 10.dp),
                    ) {
                        Text(
                            text = cell.text,
                            style =
                                styles.footnote1.copy(
                                    fontWeight = ZetaFontWeight.ItemTitle,
                                    textAlign = align,
                                ),
                            color = colors.onSurface,
                            maxLines = 3,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
            }
            Box(Modifier.fillMaxWidth().height(0.5.dp).background(colors.dividerLine))

            ProvideSelectionScrollViewport(
                scrollable = listState,
                contentPadding = PaddingValues(bottom = bottomPad + 16.dp),
                modifier = Modifier.weight(1f).fillMaxWidth(),
            ) {
                TextSelectionContainer(Modifier.fillMaxSize(), scrollsInternally = true) {
                    LazyColumn(
                        state = listState,
                        modifier = Modifier.fillMaxSize().miuixPageScroll(),
                        contentPadding = PaddingValues(bottom = bottomPad + 16.dp),
                    ) {
                        itemsIndexed(
                            table.rows,
                            key = { idx, _ -> idx },
                            contentType = { _, _ -> "md_table_full_row" },
                        ) { rowIndex, row ->
                            val stripe =
                                if (rowIndex % 2 == 1) colors.tonalFill.copy(alpha = 0.4f)
                                else colors.surface
                            Column(Modifier.fillMaxWidth().background(stripe)) {
                                Row(
                                    modifier = Modifier.fillMaxWidth().horizontalScroll(hScroll),
                                    verticalAlignment = Alignment.Top,
                                ) {
                                    table.header.indices.forEach { col ->
                                        val cell = row.getOrNull(col)
                                        val align = table.alignments.getOrNull(col).toTextAlign()
                                        Box(
                                            modifier =
                                                Modifier.width(colWidths[col])
                                                    .padding(horizontal = 12.dp, vertical = 9.dp),
                                        ) {
                                            SelectableText(
                                                text = cell?.text ?: AnnotatedString(""),
                                                style = styles.footnote1.copy(textAlign = align),
                                                color = colors.onBackground,
                                                modifier = Modifier.fillMaxWidth(),
                                            )
                                        }
                                    }
                                }
                                Box(Modifier.fillMaxWidth().height(0.5.dp).background(colors.fill8))
                            }
                        }
                    }
                }
            }
        }
    }
}

private fun MarkdownColumnAlign?.toTextAlign(): TextAlign =
    when (this) {
        MarkdownColumnAlign.Center -> TextAlign.Center
        MarkdownColumnAlign.End -> TextAlign.End
        else -> TextAlign.Start
    }

private fun tableFullScreenColumnWidths(table: MarkdownTable): List<Dp> {
    if (table.header.isEmpty()) return emptyList()
    val sampleRows = table.rows.take(120)
    return List(table.header.size) { col ->
        var maxChars = table.header[col].text.length
        for (row in sampleRows) {
            val len = row.getOrNull(col)?.text?.text?.substringBefore('\n')?.length ?: 0
            if (len > maxChars) maxChars = len
        }
        (maxChars * 9f + 32f).coerceIn(84f, 280f).dp
    }
}
