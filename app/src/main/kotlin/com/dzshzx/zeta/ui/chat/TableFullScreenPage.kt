package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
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
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.tonalFill
import com.dzshzx.zeta.ui.markdown.MarkdownTable
import com.dzshzx.zeta.ui.markdown.markdownTableToCsv
import com.dzshzx.zeta.ui.markdown.markdownTableToMarkdown
import com.dzshzx.zeta.ui.markdown.toTextAlign
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** Markdown 宽表格全屏查看页：固定表头行 + 虚拟化数据行 + 统一轻量横向滚动条（无渐隐）+ 复制 CSV / 复制 Markdown。 */
@Composable
internal fun TableFullScreenPage(table: MarkdownTable, onBack: () -> Unit) {
    val context = LocalContext.current
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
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
        StickyScrollTableFrame(
            contentPadding = scope.contentPadding,
            horizontalScroll = hScroll,
            headerContent = {
                table.header.forEachIndexed { col, cell ->
                    val align = table.alignments.getOrNull(col).toTextAlign()
                    Box(
                        modifier =
                            Modifier.width(colWidths[col])
                                .padding(
                                    horizontal = ZetaSpacing.Md,
                                    vertical = ZetaSpacing.SmPlus,
                                ),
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
            },
        ) { listPadding ->
            ProvideSelectionScrollViewport(
                scrollable = listState,
                contentPadding = listPadding,
                modifier = Modifier.weight(1f).fillMaxWidth(),
            ) {
                TextSelectionContainer(Modifier.fillMaxSize(), scrollsInternally = true) {
                    LazyColumn(
                        state = listState,
                        modifier = Modifier.fillMaxSize().miuixPageScroll(),
                        contentPadding = listPadding,
                    ) {
                        itemsIndexed(
                            table.rows,
                            key = { idx, _ -> idx },
                            contentType = { _, _ -> "md_table_full_row" },
                        ) { rowIndex, row ->
                            val stripe =
                                if (rowIndex % 2 == 1) {
                                    colors.tonalFill.copy(alpha = colors.tonalFill.alpha * 0.45f)
                                } else {
                                    colors.surface
                                }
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
                                                    .padding(
                                                        horizontal = ZetaSpacing.Md,
                                                        vertical = 9.dp,
                                                    ),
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

private fun tableFullScreenColumnWidths(table: MarkdownTable): List<Dp> =
    sampleTableColumnWidthsDp(
        headerLengths = table.header.map { it.text.length },
        rows = table.rows,
        maxSampleRows = 120,
        charWidthDp = 9f,
        paddingDp = 32f,
        minWidthDp = 84f,
        maxWidthDp = 280f,
    ) { row, col ->
        row.getOrNull(col)?.text?.text?.substringBefore('\n')?.length ?: 0
    }
