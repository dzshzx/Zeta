package com.dzshzx.zeta.ui.markdown

import androidx.collection.LruCache
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.isSpecified
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.DisableTextSelection
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.miuix.ContentFoldToggle
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.rememberContentFoldState
import com.dzshzx.zeta.ui.components.miuix.rememberCopiedFeedback
import com.dzshzx.zeta.ui.components.miuix.rememberSquircleShape
import com.dzshzx.zeta.ui.components.zetaHorizontalScrollbar
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.squircle.squircleBorder
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val MinColumn = 72.dp
private val MaxColumn = 260.dp
private val CellPaddingX = 12.dp
private val CellPaddingY = 9.dp
private val TableCorner = ZetaCorner.Nested
private val Hairline = ZetaStroke.Hairline.dp

private val CellMathWidth = MaxColumn - CellPaddingX * 2

private const val COLUMN_LINE_ALPHA = 0.65f
private const val TABLE_COLLAPSE_MIN_ROWS = 12
private const val TABLE_COLLAPSE_MIN_CELLS = 80
private const val TABLE_PREVIEW_ROWS = 8
private const val TABLE_WIDTH_SAMPLE_THRESHOLD_ROWS = 40
private const val TABLE_WIDTH_SAMPLE_ROWS = 24
private const val TABLE_ACTION_MIN_COLS = 4
private const val TABLE_ACTION_MIN_ROWS = 4
private const val TABLE_WIDTH_CACHE_MAX_ENTRIES = 128

internal data class TableColumnWidthsKey(
    val tableStart: Int,
    val contentHash: Int,
    val columnCount: Int,
    val displayedRowCount: Int,
    val availableWidthPx: Int,
    val densityBits: Int,
    val fontScaleBits: Int,
    val cellFontSizeKey: Long,
    val cellLineHeightKey: Long,
    val cellFontFamily: Any?,
    val headerFontSizeKey: Long,
    val headerLineHeightKey: Long,
    val headerFontFamily: Any?,
    val headerFontWeight: Int,
)

private val tableColumnWidthsCache =
    LruCache<TableColumnWidthsKey, IntArray>(TABLE_WIDTH_CACHE_MAX_ENTRIES)

private fun TextUnit.metricsKey(): Long =
    (if (isSpecified) value.toRawBits().toLong() else -1L) * 4L +
        when {
            isSp -> 1L
            isEm -> 2L
            else -> 0L
        }

internal fun tableColumnWidthsCacheKey(
    table: MarkdownTable,
    contentHash: Int,
    displayedRowCount: Int,
    availableWidthPx: Int,
    density: Float,
    fontScale: Float,
    cellStyle: TextStyle,
    headerStyle: TextStyle,
): TableColumnWidthsKey =
    TableColumnWidthsKey(
        tableStart = table.start,
        contentHash = contentHash,
        columnCount = table.header.size,
        displayedRowCount = displayedRowCount,
        availableWidthPx = availableWidthPx,
        densityBits = density.toRawBits(),
        fontScaleBits = fontScale.toRawBits(),
        cellFontSizeKey = cellStyle.fontSize.metricsKey(),
        cellLineHeightKey = cellStyle.lineHeight.metricsKey(),
        cellFontFamily = cellStyle.fontFamily,
        headerFontSizeKey = headerStyle.fontSize.metricsKey(),
        headerLineHeightKey = headerStyle.lineHeight.metricsKey(),
        headerFontFamily = headerStyle.fontFamily,
        headerFontWeight = headerStyle.fontWeight?.weight ?: 0,
    )

private fun tableContentHash(
    header: List<MarkdownTableCell>,
    rows: List<List<MarkdownTableCell>>,
): Int {
    var h = 17
    for (cell in header) h = 31 * h + cell.text.text.hashCode()
    for (row in rows) {
        h = 31 * h + row.size
        for (cell in row) h = 31 * h + cell.text.text.hashCode()
    }
    return h
}

/** 将 Markdown 表格导出为 RFC-4180 规范的 CSV 文本。 */
fun markdownTableToCsv(table: MarkdownTable): String {
    fun escapeCell(raw: String): String {
        val clean = raw.replace('\u00A0', ' ').replace("\u200B", "")
        val needsQuote = clean.any { it == ',' || it == '"' || it == '\n' || it == '\r' }
        return if (!needsQuote) clean else "\"${clean.replace("\"", "\"\"")}\""
    }
    return buildString {
        if (table.header.isNotEmpty()) {
            table.header.forEachIndexed { idx, cell ->
                if (idx > 0) append(',')
                append(escapeCell(cell.text.text))
            }
        }
        for (row in table.rows) {
            if (isNotEmpty()) append('\n')
            row.forEachIndexed { idx, cell ->
                if (idx > 0) append(',')
                append(escapeCell(cell.text.text))
            }
        }
    }
}

/** 将 Markdown 表格还原为标准 GFM 管道符 Markdown 文本（保留列对齐）。 */
fun markdownTableToMarkdown(table: MarkdownTable): String {
    if (table.header.isEmpty()) return ""
    fun escapeCell(raw: String): String =
        raw.replace('\u00A0', ' ')
            .replace("\u200B", "")
            .replace("|", "\\|")
            .replace('\n', ' ')
            .trim()
    return buildString {
        append("| ")
        table.header.forEachIndexed { idx, cell ->
            if (idx > 0) append(" | ")
            append(escapeCell(cell.text.text))
        }
        append(" |\n| ")
        table.header.indices.forEach { idx ->
            if (idx > 0) append(" | ")
            append(
                when (table.alignments.getOrNull(idx)) {
                    MarkdownColumnAlign.Center -> ":---:"
                    MarkdownColumnAlign.End -> "---:"
                    else -> "---"
                },
            )
        }
        append(" |")
        for (row in table.rows) {
            append("\n| ")
            table.header.indices.forEach { idx ->
                if (idx > 0) append(" | ")
                append(escapeCell(row.getOrNull(idx)?.text?.text.orEmpty()))
            }
            append(" |")
        }
    }
}

@Stable
private class TableGrid {
    var columns by mutableStateOf(IntArray(0))
    var rows by mutableStateOf(IntArray(0))

    fun update(columns: IntArray, rows: IntArray) {
        if (!columns.contentEquals(this.columns)) this.columns = columns
        if (!rows.contentEquals(this.rows)) this.rows = rows
    }
}

@Composable
internal fun TableView(table: MarkdownTable, scope: MarkdownScope, modifier: Modifier) {
    val style = scope.style
    val grid = remember { TableGrid() }
    val hairline = style.hairline
    val header = style.container
    val collapsible =
        scope.reveal == null &&
            table.rows.size > TABLE_PREVIEW_ROWS &&
            (table.rows.size > TABLE_COLLAPSE_MIN_ROWS ||
                table.header.size * (table.rows.size + 1) > TABLE_COLLAPSE_MIN_CELLS)
    val contentSig =
        if (collapsible) {
            table.header.firstOrNull()?.text?.text.hashCode() * 31 +
                table.rows.firstOrNull()?.firstOrNull()?.text?.text.hashCode()
        } else {
            0
        }
    val findActive = activeTextFinder() != null
    // 仅检查隐藏行是否命中查找，避免命中表头或前 8 行时误展开；未开启查找时不构造包装表
    val foundInHidden =
        if (collapsible && findActive) {
            val hiddenGroup =
                remember(table) {
                    listOf(
                        listOf(
                            MarkdownTable(
                                table.start,
                                table.alignments,
                                emptyList(),
                                table.rows.subList(TABLE_PREVIEW_ROWS, table.rows.size),
                            ),
                        ),
                    )
                }
            currentFindLocation(hiddenGroup) != null
        } else {
            false
        }
    val fold =
        rememberContentFoldState(
            table.start,
            table.rows.size,
            table.header.size,
            contentSig,
            collapsible = collapsible,
            forcedOpen = foundInHidden,
        )
    val displayedRows =
        remember(table, fold.open) {
            if (fold.open) table.rows else table.rows.subList(0, TABLE_PREVIEW_ROWS)
        }
    val displayedContentHash =
        remember(table, displayedRows) { tableContentHash(table.header, displayedRows) }
    val columnCount = table.header.size
    val alignments = table.alignments
    val headerStyles =
        remember(style.tableHeader, alignments, columnCount) {
            Array(columnCount) { column -> style.tableHeader.aligned(alignments, column) }
        }
    val cellStyles =
        remember(style.table, alignments, columnCount) {
            Array(columnCount) { column -> style.table.aligned(alignments, column) }
        }
    val scroll = rememberScrollState()
    val overflowing by
        remember(scroll) { derivedStateOf { scroll.maxValue in 1 until Int.MAX_VALUE } }
    val showActionStrip =
        scope.reveal == null &&
            (overflowing ||
                table.header.size >= TABLE_ACTION_MIN_COLS ||
                table.rows.size >= TABLE_ACTION_MIN_ROWS)
    val openFullScreen = LocalOpenTableFullScreen.current
    Column(modifier.fillMaxWidth()) {
        BoxWithConstraints(Modifier.fillMaxWidth()) {
            val available = constraints.maxWidth
            Box(
                Modifier.fillMaxWidth()
                    .zetaHorizontalScrollbar(scroll)
                    .horizontalScrollOnOverflow(scroll)
                    .padding(bottom = if (overflowing) 8.dp else 0.dp),
            ) {
                TableLayout(
                    table = table,
                    displayedRowCount = displayedRows.size,
                    contentHash = displayedContentHash,
                    cellStyle = style.table,
                    headerStyle = style.tableHeader,
                    available = available,
                    grid = grid,
                    modifier =
                        Modifier.squircleBorder(Hairline, hairline, TableCorner.dp)
                            .clip(rememberSquircleShape(TableCorner))
                            .drawBehind { drawGrid(grid, header, hairline) },
                ) {
                    table.header.forEachIndexed { column, cell ->
                        Cell(cell, headerStyles[column], scope)
                    }
                    for (row in displayedRows) {
                        row.forEachIndexed { column, cell ->
                            val cellStyle =
                                if (column < cellStyles.size) cellStyles[column]
                                else style.table.aligned(alignments, column)
                            Cell(cell, cellStyle, scope)
                        }
                    }
                }
            }
        }
        if (showActionStrip) {
            TableActionStrip(
                table = table,
                onOpenFullScreen = openFullScreen?.let { open -> { open(table) } },
            )
        }
        ContentFoldToggle(
            fold,
            contentPadding = PaddingValues(top = ZetaSpacing.XsPlus, bottom = ZetaSpacing.Xxs),
        )
    }
}

/** 宽表格或大表格下方的非侵入轻量操作条（全屏 / 复制 CSV / 复制 Markdown），置入 [DisableTextSelection] 不干扰选字。 */
@Composable
private fun TableActionStrip(
    table: MarkdownTable,
    onOpenFullScreen: (() -> Unit)?,
) {
    val context = LocalContext.current
    val (csvCopied, markCsvCopied) = rememberCopiedFeedback(table to "csv")
    val (mdCopied, markMdCopied) = rememberCopiedFeedback(table to "md")
    DisableTextSelection {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Md, Alignment.End),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (onOpenFullScreen != null) {
                CompactInlineAction(
                    icon = MiuixSymbolIcons.GridView,
                    label = Strings.markdownFullscreen(),
                    active = false,
                    onClick = onOpenFullScreen,
                )
            }
            CompactInlineAction(
                icon = if (csvCopied) MiuixSymbolIcons.Ok else MiuixSymbolIcons.Copy,
                label = if (csvCopied) Strings.commonCopied() else Strings.markdownCopyCsv(),
                active = csvCopied,
                onClick = {
                    copyText(context, "csv", markdownTableToCsv(table))
                    markCsvCopied()
                },
            )
            CompactInlineAction(
                icon = if (mdCopied) MiuixSymbolIcons.Ok else MiuixSymbolIcons.Copy,
                label = if (mdCopied) Strings.commonCopied() else Strings.markdownCopyMarkdown(),
                active = mdCopied,
                onClick = {
                    copyText(context, "markdown", markdownTableToMarkdown(table))
                    markMdCopied()
                },
            )
        }
    }
}

@Composable
internal fun CompactInlineAction(
    icon: ImageVector,
    label: String,
    active: Boolean,
    onClick: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val tint = if (active) colors.primary else colors.onSurfaceVariantSummary
    Row(
        modifier =
            Modifier.heightIn(min = 28.dp)
                .clickable(role = Role.Button, onClick = onClick)
                .padding(horizontal = ZetaSpacing.Xs, vertical = ZetaSpacing.Xxs),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(
            imageVector = icon,
            contentDescription = null,
            modifier = Modifier.size(13.dp),
            tint = tint,
        )
        Spacer(Modifier.width(ZetaSpacing.Xs))
        Text(
            text = label,
            style = ZetaType.Caption,
            color = tint,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

internal fun MarkdownColumnAlign?.toTextAlign(): TextAlign =
    when (this) {
        MarkdownColumnAlign.Center -> TextAlign.Center
        MarkdownColumnAlign.End -> TextAlign.End
        else -> TextAlign.Start
    }

private fun TextStyle.aligned(alignments: List<MarkdownColumnAlign>, column: Int): TextStyle =
    copy(textAlign = alignments.getOrNull(column).toTextAlign())

@Composable
private fun Cell(cell: MarkdownTableCell, style: TextStyle, scope: MarkdownScope) {
    Box(Modifier.padding(horizontal = CellPaddingX, vertical = CellPaddingY)) {
        MarkdownTextView(
            block = cell,
            style = style,
            scope = scope,
            modifier = Modifier.fillMaxWidth(),
            mathMaxWidth = CellMathWidth,
        )
    }
}

@Composable
private fun TableLayout(
    table: MarkdownTable,
    displayedRowCount: Int,
    contentHash: Int,
    cellStyle: TextStyle,
    headerStyle: TextStyle,
    available: Int,
    grid: TableGrid,
    modifier: Modifier,
    content: @Composable () -> Unit,
) {
    val columnCount = table.header.size
    Layout(content, modifier) { measurables, _ ->
        val cacheKey =
            tableColumnWidthsCacheKey(
                table = table,
                contentHash = contentHash,
                displayedRowCount = displayedRowCount,
                availableWidthPx = available,
                density = density,
                fontScale = fontScale,
                cellStyle = cellStyle,
                headerStyle = headerStyle,
            )
        measureTable(measurables, columnCount, available, cacheKey, grid)
    }
}

private fun MeasureScope.measureTable(
    measurables: List<Measurable>,
    columnCount: Int,
    available: Int,
    cacheKey: TableColumnWidthsKey,
    grid: TableGrid,
): MeasureResult {
    if (columnCount == 0 || measurables.isEmpty()) return layout(0, 0) {}
    val widths =
        tableColumnWidthsCache[cacheKey]?.takeIf { it.size == columnCount }
            ?: columnWidths(measurables, columnCount, available).also {
                tableColumnWidthsCache.put(cacheKey, it)
            }
    val placeables = measurables.mapIndexed { index, measurable ->
        measurable.measure(Constraints.fixedWidth(widths[index % columnCount]))
    }
    val rowCount = (placeables.size + columnCount - 1) / columnCount
    val rowEdges = IntArray(rowCount + 1)
    for (row in 0 until rowCount) {
        var height = 0
        for (column in 0 until columnCount) {
            placeables.getOrNull(row * columnCount + column)?.let {
                height = maxOf(height, it.height)
            }
        }
        rowEdges[row + 1] = rowEdges[row] + height
    }
    val columnEdges = IntArray(columnCount + 1)
    for (column in 0 until columnCount) columnEdges[column + 1] =
        columnEdges[column] + widths[column]
    grid.update(columnEdges, rowEdges)
    return layout(columnEdges[columnCount], rowEdges[rowCount]) {
        placeables.forEachIndexed { index, placeable ->
            placeable.place(columnEdges[index % columnCount], rowEdges[index / columnCount])
        }
    }
}

private fun MeasureScope.columnWidths(
    measurables: List<Measurable>,
    columnCount: Int,
    available: Int,
): IntArray {
    val min = MinColumn.roundToPx()
    val max = MaxColumn.roundToPx()
    val widths = IntArray(columnCount) { min }
    val totalRows = (measurables.size + columnCount - 1) / columnCount
    // 超大展开表均匀采样表头 + 前/中/后共 24 行估算列宽，单列达上限后跳过后续测量
    if (totalRows > TABLE_WIDTH_SAMPLE_THRESHOLD_ROWS + 1) {
        val dataRows = totalRows - 1
        val denom = (TABLE_WIDTH_SAMPLE_ROWS - 1).coerceAtLeast(1)
        for (sample in 0..TABLE_WIDTH_SAMPLE_ROWS) {
            val row =
                if (sample == 0) 0
                else 1 + (((sample - 1).toLong() * (dataRows - 1)) / denom).toInt()
            val rowStart = row * columnCount
            val rowEnd = minOf(rowStart + columnCount, measurables.size)
            for (index in rowStart until rowEnd) {
                val column = index - rowStart
                if (widths[column] >= max) continue
                val natural =
                    measurables[index].maxIntrinsicWidth(Constraints.Infinity).coerceIn(min, max)
                if (natural > widths[column]) widths[column] = natural
            }
        }
    } else {
        for (index in measurables.indices) {
            val column = index % columnCount
            if (widths[column] >= max) continue
            val natural =
                measurables[index].maxIntrinsicWidth(Constraints.Infinity).coerceIn(min, max)
            if (natural > widths[column]) widths[column] = natural
        }
    }
    val total = widths.sum()
    if (available == Constraints.Infinity || total >= available) return widths
    val extra = available - total
    var given = 0
    for (column in 0 until columnCount - 1) {
        val share = (extra.toLong() * widths[column] / total).toInt()
        widths[column] += share
        given += share
    }
    widths[columnCount - 1] += extra - given
    return widths
}

private fun DrawScope.drawGrid(grid: TableGrid, header: Color, hairline: Color) {
    val columns = grid.columns
    val rows = grid.rows
    if (columns.size < 2 || rows.size < 2) return
    val line = Hairline.toPx()
    drawRect(header, size = Size(size.width, rows[1].toFloat()))
    for (i in 1 until rows.size - 1) {
        drawRect(hairline, Offset(0f, rows[i] - line / 2f), Size(size.width, line))
    }
    val vertical = hairline.copy(alpha = hairline.alpha * COLUMN_LINE_ALPHA)
    for (i in 1 until columns.size - 1) {
        drawRect(vertical, Offset(columns[i] - line / 2f, 0f), Size(line, size.height))
    }
}
