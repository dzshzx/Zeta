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
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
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
import com.dzshzx.zeta.core.errorReason
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubFileOps
import com.dzshzx.zeta.core.isTsvFilePath
import com.dzshzx.zeta.core.readFileTextBounded
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.rememberOptionalFileExporter
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.tonalFill
import java.io.File
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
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

internal fun csvColumnWidthsDp(table: DelimitedTable): List<Dp> {
    if (table.columnCount == 0) return emptyList()
    val sampleRows = table.rows.take(200)
    return List(table.columnCount) { col ->
        var maxChars = table.header[col].length
        for (r in sampleRows) {
            val len = r.getOrElse(col) { "" }.substringBefore('\n').length
            if (len > maxChars) maxChars = len
        }
        (maxChars * 8.5f + 28f).coerceIn(76f, 240f).dp
    }
}

private sealed interface CsvLoadState {
    data object Loading : CsvLoadState

    data class Failed(val reason: String) : CsvLoadState

    /** 主机上的文件内容不是文字。 */
    data class Binary(val size: Long) : CsvLoadState

    class Ready(
        val rawText: String,
        val rawLines: List<String>,
        val table: DelimitedTable,
        val truncatedNote: String?,
    ) : CsvLoadState
}

@Composable
internal fun CsvPreviewPage(target: CsvPreviewTarget, onBack: () -> Unit) {
    val hub = LocalHubBridge.current
    val exporter = rememberOptionalFileExporter()
    val wrapLines = LocalWrapLines.current
    val setWrapLines = LocalSetWrapLines.current

    var retryKey by remember(target.backend, target.path, target.localFile) { mutableIntStateOf(0) }
    var sourceChosen by
        rememberSaveable(target.backend, target.path, target.localFile) { mutableStateOf(false) }
    val state by
        produceState<CsvLoadState>(
            CsvLoadState.Loading,
            target.backend,
            target.path,
            target.localFile,
            retryKey,
        ) {
            value = CsvLoadState.Loading
            value = withContext(Dispatchers.IO) { loadCsvPreview(hub, target) }
        }

    val preview = LocalFilePreviewHost.current
    val binary = state as? CsvLoadState.Binary
    if (binary != null && preview != null) {
        LaunchedEffect(target, binary) {
            onBack()
            preview.promptDownload(
                path = target.path,
                name = target.title,
                size = binary.size,
                mime = target.mime,
                tooLargeForPreview = false,
            )
        }
        return
    }

    val ready = state as? CsvLoadState.Ready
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
        when (val current = state) {
            CsvLoadState.Loading ->
                LoadingPlaceholder(Modifier.padding(scope.contentPadding), fill = true)
            is CsvLoadState.Failed ->
                FilePreviewFailure(
                    message = current.reason,
                    modifier = Modifier.padding(scope.contentPadding),
                    onRetry = { retryKey += 1 },
                )
            is CsvLoadState.Binary ->
                PageMessage(
                    message = Strings.filePreviewNotText(),
                    modifier = Modifier.padding(scope.contentPadding),
                )
            is CsvLoadState.Ready -> {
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
    val direction = LocalLayoutDirection.current
    val hScroll = rememberScrollState()
    val colWidths = remember(table) { csvColumnWidthsDp(table) }
    val rowNumWidth =
        remember(table.rows.size) {
            (maxOf(table.rows.size.toString().length, 2) * 8 + 20).dp
        }
    val topPad = contentPadding.calculateTopPadding()
    val bottomPad = contentPadding.calculateBottomPadding()
    val startPad = contentPadding.calculateStartPadding(direction)
    val endPad = contentPadding.calculateEndPadding(direction)

    Column(
        modifier = Modifier.fillMaxSize().padding(start = startPad, end = endPad, top = topPad),
    ) {
        // 固定表头行（与下方列表共用横向滚动状态，保证列宽严格对齐）
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .background(colors.secondaryContainer)
                    .horizontalScroll(hScroll),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                modifier = Modifier.width(rowNumWidth).padding(horizontal = 8.dp, vertical = 10.dp),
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
                            .padding(horizontal = 10.dp, vertical = 10.dp),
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
        }
        Box(Modifier.fillMaxWidth().height(0.5.dp).background(colors.dividerLine))

        LazyColumn(
            state = listState,
            modifier = Modifier.weight(1f).fillMaxWidth().miuixPageScroll(),
            contentPadding = PaddingValues(bottom = bottomPad + 16.dp),
        ) {
            itemsIndexed(table.rows, key = { idx, _ -> idx }) { rowIndex, row ->
                val stripe =
                    if (rowIndex % 2 == 1) colors.tonalFill.copy(alpha = 0.4f) else colors.surface
                Column(Modifier.fillMaxWidth().background(stripe)) {
                    Row(
                        modifier = Modifier.fillMaxWidth().horizontalScroll(hScroll),
                        verticalAlignment = Alignment.Top,
                    ) {
                        Box(
                            modifier =
                                Modifier.width(rowNumWidth)
                                    .padding(horizontal = 8.dp, vertical = 8.dp),
                            contentAlignment = Alignment.CenterEnd,
                        ) {
                            Text(
                                text = (rowIndex + 1).toString(),
                                style = styles.footnote2.mono(),
                                color = colors.onBackgroundVariant,
                                maxLines = 1,
                            )
                        }
                        row.forEachIndexed { col, value ->
                            Box(
                                modifier =
                                    Modifier.width(colWidths[col])
                                        .padding(horizontal = 10.dp, vertical = 8.dp),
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
                item(key = "truncated") {
                    Text(
                        text = truncatedNote,
                        style = styles.footnote1,
                        color = colors.onSurfaceVariantSummary,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
                    )
                }
            }
        }
    }
}

private fun loadCsvPreview(hub: HubBridge?, target: CsvPreviewTarget): CsvLoadState {
    target.localFile
        ?.takeIf { it.isFile }
        ?.let { local ->
            return runCatching { readFileTextBounded(local) }
                .fold(
                    onSuccess = {
                        if (it.binary) CsvLoadState.Failed(Strings.filePreviewNotText())
                        else csvReady(target, it.text, fileNote(it.truncated, it.totalBytes))
                    },
                    onFailure = {
                        CsvLoadState.Failed(Strings.filePreviewLoadFailed(errorReason(it)))
                    },
                )
        }
    val files = hub?.files
    val remote =
        if (files != null && target.path.isNotBlank()) {
            files.read(target.backend, target.path, HubFileOps.DEFAULT_TEXT_READ_BYTES)
        } else {
            null
        }
    if (remote != null && remote.isSuccess) {
        val text = remote.getOrThrow()
        val size = if (text.size > 0L) text.size else target.size
        if (text.isBinary) return CsvLoadState.Binary(size)
        return csvReady(target, text.text, fileNote(text.truncated, size))
    }
    val fallback = target.fallbackReadText?.let { runCatching(it).getOrNull() }
    if (fallback != null) {
        val note =
            if (fallback.truncated) Strings.chatArtifactTruncated(formatBytes(fallback.totalBytes))
            else null
        return csvReady(target, fallback.text, note)
    }
    val reason =
        remote?.exceptionOrNull()?.message?.takeIf { it.isNotBlank() } ?: Strings.sshNoResponse()
    return CsvLoadState.Failed(Strings.filePreviewLoadFailed(reason))
}

private fun fileNote(truncated: Boolean, size: Long): String? =
    if (truncated) Strings.fileReadTruncated(formatBytes(size)) else null

private fun csvReady(
    target: CsvPreviewTarget,
    text: String,
    truncatedNote: String?,
): CsvLoadState.Ready =
    CsvLoadState.Ready(
        rawText = text,
        rawLines = text.lines(),
        table = parseDelimitedTable(text, if (target.isTsv) '\t' else ','),
        truncatedNote = truncatedNote,
    )
