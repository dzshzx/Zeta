package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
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
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.BoundedTextRead
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubFileOps
import com.dzshzx.zeta.core.isTsvFilePath
import com.dzshzx.zeta.core.readFileTextBounded
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.rememberOptionalFileExporter
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.rememberSetWrapLines
import com.dzshzx.zeta.ui.components.rememberWrapLines
import com.dzshzx.zeta.ui.components.tonalFill
import com.dzshzx.zeta.ui.components.zetaHorizontalScrollbar
import java.io.File
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Immutable
data class CsvPreviewTarget(
    val title: String,
    val backend: String,
    val path: String,
    val size: Long = 0L,
    val mime: String = "",
    val localFile: File? = null,
    val fallbackReadText: (() -> BoundedTextRead?)? = null,
) {
    internal val isTsv: Boolean
        get() =
            isTsvFilePath(path.ifBlank { title }) ||
                mime.contains("tab-separated", ignoreCase = true)
}

@Immutable
internal data class DelimitedTable(
    val header: List<String>,
    /** 各行的格子数照原文，可能比表头少。 */
    val rows: List<List<String>>,
    /** 行数到了上限，后面的没有解析。 */
    val rowsTruncated: Boolean = false,
    /** 列太多排不动，只给源码。 */
    val tooWide: Boolean = false,
) {
    val columnCount: Int
        get() = header.size

    val isEmpty: Boolean
        get() = header.isEmpty() && rows.isEmpty()
}

private const val MAX_CSV_PARSE_ROWS = 20_000
private const val MAX_CSV_COLUMNS = 256

/** RFC-4180 兼容 CSV / TSV 解析：支持双引号包裹、转义双引号 `""`、字段内换行与 `\r\n`/`\n`。 */
internal fun parseDelimitedTable(text: String, delimiter: Char): DelimitedTable {
    val clean = text.removePrefix("\uFEFF")
    if (clean.isBlank()) return DelimitedTable(emptyList(), emptyList())
    val allRows = ArrayList<List<String>>()
    val row = ArrayList<String>()
    val cell = StringBuilder()
    var inQuotes = false
    fun endCell() {
        row += cell.toString()
        cell.setLength(0)
    }
    fun endRow() {
        endCell()
        allRows += ArrayList(row)
        row.clear()
    }
    var i = 0
    val n = clean.length
    while (i < n && allRows.size < MAX_CSV_PARSE_ROWS) {
        val c = clean[i]
        if (inQuotes) {
            if (c == '"') {
                if (i + 1 < n && clean[i + 1] == '"') {
                    cell.append('"')
                    i += 2
                } else {
                    inQuotes = false
                    i++
                }
            } else {
                cell.append(c)
                i++
            }
        } else {
            when (c) {
                '"' -> {
                    if (cell.isEmpty()) {
                        inQuotes = true
                        i++
                    } else {
                        cell.append(c)
                        i++
                    }
                }
                delimiter -> {
                    endCell()
                    i++
                }
                '\r' -> {
                    endRow()
                    i += if (i + 1 < n && clean[i + 1] == '\n') 2 else 1
                }
                '\n' -> {
                    endRow()
                    i++
                }
                else -> {
                    cell.append(c)
                    i++
                }
            }
        }
    }
    if (i >= n && allRows.size < MAX_CSV_PARSE_ROWS && (cell.isNotEmpty() || row.isNotEmpty())) {
        endRow()
    }
    while (allRows.isNotEmpty() && allRows.last().all { it.isEmpty() }) {
        allRows.removeAt(allRows.lastIndex)
    }
    if (allRows.isEmpty()) return DelimitedTable(emptyList(), emptyList())
    val colCount = allRows.maxOf { it.size }
    if (colCount > MAX_CSV_COLUMNS) return DelimitedTable(emptyList(), emptyList(), tooWide = true)
    val first = allRows.first()
    return DelimitedTable(
        header = List(colCount) { first.getOrElse(it) { "" } },
        rows = allRows.drop(1),
        rowsTruncated = i < n,
    )
}

internal fun <R> sampleTableColumnWidthsDp(
    headerLengths: List<Int>,
    rows: List<R>,
    maxSampleRows: Int,
    charWidthDp: Float,
    paddingDp: Float,
    minWidthDp: Float,
    maxWidthDp: Float,
    cellLength: (row: R, col: Int) -> Int,
): List<Dp> {
    if (headerLengths.isEmpty()) return emptyList()
    val sampleRows = rows.take(maxSampleRows)
    return List(headerLengths.size) { col ->
        var maxChars = headerLengths[col]
        for (row in sampleRows) {
            val len = cellLength(row, col)
            if (len > maxChars) maxChars = len
        }
        (maxChars * charWidthDp + paddingDp).coerceIn(minWidthDp, maxWidthDp).dp
    }
}

internal fun csvColumnWidthsDp(table: DelimitedTable): List<Dp> =
    sampleTableColumnWidthsDp(
        headerLengths = table.header.map { it.length },
        rows = table.rows,
        maxSampleRows = 200,
        charWidthDp = 8.5f,
        paddingDp = 28f,
        minWidthDp = 76f,
        maxWidthDp = 240f,
    ) { row, col ->
        row.getOrElse(col) { "" }.substringBefore('\n').length
    }

private class CsvContent(
    val rawText: String,
    val rawLines: List<String>,
    val table: DelimitedTable,
    val truncatedNote: String?,
)

@Composable
internal fun CsvPreviewPage(target: CsvPreviewTarget, onBack: () -> Unit) {
    val hub = LocalHubBridge.current
    val exporter = rememberOptionalFileExporter()
    val wrapLines = rememberWrapLines()
    val setWrapLines = rememberSetWrapLines()

    var sourceChosen by
        rememberSaveable(target.backend, target.path, target.localFile) { mutableStateOf(false) }
    val load = rememberPreviewLoad(target) { loadCsvPreview(hub, target) }
    if (load.handedOverAsDownload(target.path, target.title, target.mime, onBack)) return

    val ready = load.ready
    val sourceOnly = ready?.table?.tooWide == true
    val showSource = sourceChosen || sourceOnly
    val tableListState = rememberLazyListState()
    val sourceListState = rememberLazyListState()
    val sourceHScroll = rememberScrollState()
    val scrolled by
        remember(ready, showSource, tableListState, sourceListState) {
            derivedStateOf {
                when {
                    ready == null -> false
                    showSource -> sourceListState.canScrollBackward
                    else -> tableListState.canScrollBackward
                }
            }
        }

    val pageTitle = target.title.ifBlank { Strings.filePreviewFallbackTitle() }
    val exportName =
        FileExport.safeDownloadName(
            target.path.ifBlank { pageTitle },
            fallback = if (target.isTsv) "table.tsv" else "table.csv",
        )
    val exportMime = FileExport.normalizeMimeType(target.mime, exportName)
    val subtitle =
        when {
            ready == null -> ""
            showSource -> Strings.filePreviewModeSource()
            ready.table.isEmpty -> Strings.filePreviewModeTable()
            else -> Strings.filePreviewCsvRowsMeta(ready.table.rows.size, ready.table.columnCount)
        }

    MiuixPageScaffold(
        title = pageTitle,
        subtitle = subtitle,
        onBack = onBack,
        isContentScrolled = scrolled,
        actions = {
            if (ready != null && !sourceOnly) {
                IconActionButton(
                    icon = if (showSource) MiuixSymbolIcons.GridView else ZetaIcons.Code,
                    contentDescription =
                        if (showSource) Strings.filePreviewSwitchToTable()
                        else Strings.filePreviewSwitchToSource(),
                    onClick = { sourceChosen = !sourceChosen },
                )
            }
            FilePreviewMenu {
                if (ready != null) copyAll("csv", ready.rawText)
                copyPath(target.path)
                if (showSource && ready != null) {
                    wrapToggle(wrapLines) { setWrapLines(!wrapLines) }
                }
                if (ready != null && exporter != null) {
                    exportDocument(
                        exporter = exporter,
                        backend = target.backend,
                        path = target.path,
                        fileName = exportName,
                        mime = exportMime,
                        title = pageTitle,
                        text = ready.rawText,
                        localFile = target.localFile,
                    )
                }
            }
        },
    ) { scope ->
        PreviewLoadBody(load, scope.contentPadding) { current ->
            if (showSource) {
                ArtifactPlainTextBody(
                    lines = current.rawLines,
                    truncated = current.truncatedNote,
                    scope = scope,
                    padding = documentPadding(scope.contentPadding),
                    wrapLines = wrapLines,
                    listState = sourceListState,
                    horizontalScrollState = sourceHScroll,
                    languageHint = null,
                )
            } else if (current.table.isEmpty) {
                PageMessage(
                    message = Strings.filePreviewCsvEmpty(),
                    modifier = Modifier.padding(scope.contentPadding),
                )
            } else {
                CsvStickyTableBody(
                    table = current.table,
                    truncatedNote =
                        if (current.table.rowsTruncated)
                            Strings.filePreviewCsvRowsTruncated(current.table.rows.size)
                        else current.truncatedNote,
                    listState = tableListState,
                    contentPadding = scope.contentPadding,
                )
            }
        }
    }
}

/** 固定表头 + 共享横向滚动状态 + 底部轻量横向滚动条的通用表格容器，供 [CsvStickyTableBody] 与 [TableFullScreenPage] 共用。 */
@Composable
internal fun StickyScrollTableFrame(
    contentPadding: PaddingValues,
    horizontalScroll: ScrollState,
    headerContent: @Composable RowScope.() -> Unit,
    bodyContent: @Composable ColumnScope.(listPadding: PaddingValues) -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val direction = LocalLayoutDirection.current
    val topPad = contentPadding.calculateTopPadding()
    val bottomPad = contentPadding.calculateBottomPadding()
    val startPad = contentPadding.calculateStartPadding(direction)
    val endPad = contentPadding.calculateEndPadding(direction)
    val listPadding = PaddingValues(bottom = bottomPad + 16.dp)

    Column(
        modifier =
            Modifier.fillMaxSize()
                .padding(start = startPad, end = endPad, top = topPad)
                .zetaHorizontalScrollbar(horizontalScroll, bottomInset = bottomPad + 4.dp),
    ) {
        // 固定表头行与下方数据行共享同一横向滚动状态，确保列宽严格对齐
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .background(colors.secondaryContainer)
                    .horizontalScroll(horizontalScroll),
            verticalAlignment = Alignment.CenterVertically,
            content = headerContent,
        )
        Box(Modifier.fillMaxWidth().height(0.5.dp).background(colors.dividerLine))
        bodyContent(listPadding)
    }
}

@Composable
internal fun CsvStickyTableBody(
    table: DelimitedTable,
    truncatedNote: String?,
    listState: LazyListState,
    contentPadding: PaddingValues,
) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    val hScroll = rememberScrollState()
    val colWidths = remember(table) { csvColumnWidthsDp(table) }
    val rowNumWidth =
        remember(table.rows.size) {
            (maxOf(table.rows.size.toString().length, 2) * 8 + 20).dp
        }

    StickyScrollTableFrame(
        contentPadding = contentPadding,
        horizontalScroll = hScroll,
        headerContent = {
            Box(
                modifier =
                    Modifier.width(rowNumWidth)
                        .padding(horizontal = ZetaSpacing.Sm, vertical = ZetaSpacing.SmPlus),
                contentAlignment = Alignment.CenterEnd,
            ) {
                Text(
                    text = "#",
                    style = styles.footnote2.mono(),
                    color = colors.onBackgroundVariant,
                    maxLines = 1,
                )
            }
            table.header.forEachIndexed { col, label ->
                Box(
                    modifier =
                        Modifier.width(colWidths[col])
                            .padding(
                                horizontal = ZetaSpacing.SmPlus,
                                vertical = ZetaSpacing.SmPlus,
                            ),
                ) {
                    Text(
                        text = label,
                        style = styles.footnote1,
                        fontWeight = ZetaFontWeight.ItemTitle,
                        color = colors.onSurface,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        },
    ) { listPadding ->
        LazyColumn(
            state = listState,
            modifier = Modifier.weight(1f).fillMaxWidth().miuixPageScroll(),
            contentPadding = listPadding,
        ) {
            itemsIndexed(
                table.rows,
                key = { idx, _ -> idx },
                contentType = { _, _ -> "csv_row" },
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
                        Box(
                            modifier =
                                Modifier.width(rowNumWidth)
                                    .padding(
                                        horizontal = ZetaSpacing.Sm,
                                        vertical = ZetaSpacing.Sm,
                                    ),
                            contentAlignment = Alignment.CenterEnd,
                        ) {
                            Text(
                                text = (rowIndex + 1).toString(),
                                style = styles.footnote2.mono(),
                                color = colors.onBackgroundVariant,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        row.forEachIndexed { col, value ->
                            Box(
                                modifier =
                                    Modifier.width(colWidths[col])
                                        .padding(
                                            horizontal = ZetaSpacing.SmPlus,
                                            vertical = ZetaSpacing.Sm,
                                        ),
                            ) {
                                Text(
                                    text = value,
                                    style = styles.footnote1,
                                    color = colors.onBackground,
                                    maxLines = 4,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }
                    Box(Modifier.fillMaxWidth().height(0.5.dp).background(colors.fill8))
                }
            }
            if (truncatedNote != null) {
                item(key = "truncated", contentType = "csv_truncated") {
                    Text(
                        text = truncatedNote,
                        style = styles.footnote1,
                        color = colors.onSurfaceVariantSummary,
                        modifier =
                            Modifier.padding(
                                horizontal = ZetaSpacing.Lg,
                                vertical = ZetaSpacing.Md,
                            ),
                    )
                }
            }
        }
    }
}

private fun loadCsvPreview(hub: HubBridge?, target: CsvPreviewTarget): PreviewState<CsvContent> {
    target.localFile
        ?.takeIf { it.isFile }
        ?.let { local ->
            val read = readFileTextBounded(local)
            if (read.binary) return PreviewState.Failed(Strings.filePreviewNotText())
            return csvReady(target, read.text, fileNote(read.truncated, read.totalBytes))
        }
    val remote =
        hub?.files
            ?.takeIf { target.path.isNotBlank() }
            ?.read(target.backend, target.path, HubFileOps.DEFAULT_TEXT_READ_BYTES)
    remote?.getOrNull()?.let { text ->
        val size = if (text.size > 0L) text.size else target.size
        if (text.isBinary) return PreviewState.NotText(size)
        return csvReady(target, text.text, fileNote(text.truncated, size))
    }
    val fallback =
        target.fallbackReadText?.let { runCatching(it).getOrNull() }
            ?: return previewLoadFailed(remote?.exceptionOrNull())
    val note =
        if (fallback.truncated) Strings.chatArtifactTruncated(formatBytes(fallback.totalBytes))
        else null
    return csvReady(target, fallback.text, note)
}

private fun fileNote(truncated: Boolean, size: Long): String? =
    if (truncated) Strings.fileReadTruncated(formatBytes(size)) else null

private fun csvReady(
    target: CsvPreviewTarget,
    text: String,
    truncatedNote: String?,
): PreviewState.Ready<CsvContent> =
    PreviewState.Ready(
        CsvContent(
            rawText = text,
            rawLines = text.lines(),
            table = parseDelimitedTable(text, if (target.isTsv) '\t' else ','),
            truncatedNote = truncatedNote,
        ),
    )
