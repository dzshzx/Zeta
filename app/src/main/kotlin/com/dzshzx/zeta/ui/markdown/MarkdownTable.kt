package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.miuix.FoldToggleRow
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.zetaSquircleBorder
import com.dzshzx.zeta.ui.components.miuix.zetaSquircleClip

private val MinColumn = 72.dp
private val MaxColumn = 260.dp
private val CellPaddingX = 12.dp
private val CellPaddingY = 9.dp
private val TableCorner = ZetaCorner.Nested
private val Hairline = 0.5.dp

private val CellMathWidth = MaxColumn - CellPaddingX * 2

private const val COLUMN_LINE_ALPHA = 0.65f
private const val TABLE_COLLAPSE_MIN_ROWS = 12
private const val TABLE_COLLAPSE_MIN_CELLS = 80
private const val TABLE_PREVIEW_ROWS = 8
private const val TABLE_WIDTH_SAMPLE_THRESHOLD_ROWS = 40
private const val TABLE_WIDTH_SAMPLE_ROWS = 24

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
    var expanded by
        rememberSaveable(table.start, table.rows.size, table.header.size, contentSig) {
            mutableStateOf(false)
        }
    val finder = LocalTextFinder.current
    val findActive = finder != null && LocalFindItem.current != null && finder.query.isNotEmpty()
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
    val open = !collapsible || expanded || foundInHidden
    val displayedRows =
        remember(table, open) {
            if (open) table.rows else table.rows.subList(0, TABLE_PREVIEW_ROWS)
        }
    Column(modifier.fillMaxWidth()) {
        BoxWithConstraints(Modifier.fillMaxWidth()) {
            val available = constraints.maxWidth
            Box(Modifier.fillMaxWidth().horizontalScrollOnOverflow(rememberScrollState())) {
                TableLayout(
                    table = table,
                    available = available,
                    grid = grid,
                    modifier =
                        Modifier.zetaSquircleBorder(Hairline, hairline, TableCorner)
                            .zetaSquircleClip(TableCorner)
                            .drawBehind { drawGrid(grid, header, hairline) },
                ) {
                    val alignments = table.alignments
                    table.header.forEachIndexed { column, cell ->
                        Cell(cell, style.tableHeader.aligned(alignments, column), scope)
                    }
                    for (row in displayedRows) {
                        row.forEachIndexed { column, cell ->
                            Cell(cell, style.table.aligned(alignments, column), scope)
                        }
                    }
                }
            }
        }
        if (collapsible && !foundInHidden) {
            DisableSelection {
                FoldToggleRow(
                    text = if (expanded) Strings.chatCollapse() else Strings.chatExpand(),
                    expanded = expanded,
                    contentPadding = PaddingValues(top = 6.dp, bottom = 2.dp),
                ) {
                    expanded = !expanded
                }
            }
        }
    }
}

private fun TextStyle.aligned(alignments: List<MarkdownColumnAlign>, column: Int): TextStyle {
    val align =
        when (alignments.getOrNull(column)) {
            MarkdownColumnAlign.Center -> TextAlign.Center
            MarkdownColumnAlign.End -> TextAlign.End
            else -> TextAlign.Start
        }
    return copy(textAlign = align)
}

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
    available: Int,
    grid: TableGrid,
    modifier: Modifier,
    content: @Composable () -> Unit,
) {
    val columnCount = table.header.size
    Layout(content, modifier) { measurables, _ ->
        measureTable(measurables, columnCount, available, grid)
    }
}

private fun MeasureScope.measureTable(
    measurables: List<Measurable>,
    columnCount: Int,
    available: Int,
    grid: TableGrid,
): MeasureResult {
    if (columnCount == 0 || measurables.isEmpty()) return layout(0, 0) {}
    val widths = columnWidths(measurables, columnCount, available)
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
