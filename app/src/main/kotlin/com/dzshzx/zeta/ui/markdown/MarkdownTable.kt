package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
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
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.zetaSquircleBorder
import com.dzshzx.zeta.ui.components.miuix.zetaSquircleClip

private val MinColumn = 72.dp
private val MaxColumn = 260.dp
private val CellPaddingX = 12.dp
private val CellPaddingY = 9.dp
private val TableCorner = ZetaCorner.Nested
private val Hairline = 0.5.dp

/** 单元格里行内公式的最大宽度：最宽的列减去左右内边距。 */
private val CellMathWidth = MaxColumn - CellPaddingX * 2

/** 列与列之间的竖线比横线再淡一些。 */
private const val COLUMN_LINE_ALPHA = 0.65f

/** 测量出的网格：各列、各行的边界（像素）。快照状态，只在绘制时读，没测量时不画。 */
@Stable
private class TableGrid {
    var columns by mutableStateOf(IntArray(0))
    var rows by mutableStateOf(IntArray(0))

    fun update(columns: IntArray, rows: IntArray) {
        if (!columns.contentEquals(this.columns)) this.columns = columns
        if (!rows.contentEquals(this.rows)) this.rows = rows
    }
}

/** 表格：列宽取各列不折行的自然宽度（72dp 到 260dp），总宽不够可用宽度时按比例撑满，超出时整张表横向滚动。 表头铺底色，行间横线、列间竖线，外面一圈细边并裁成圆角。 */
@Composable
internal fun TableView(table: MarkdownTable, scope: MarkdownScope, modifier: Modifier) {
    val style = scope.style
    val grid = remember { TableGrid() }
    val hairline = style.hairline
    val header = style.container
    BoxWithConstraints(modifier.fillMaxWidth()) {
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
                for (row in table.rows) {
                    row.forEachIndexed { column, cell ->
                        Cell(cell, style.table.aligned(alignments, column), scope)
                    }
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

/** 各列宽度：自然宽度限制在上下限之间；总宽小于可用宽度时按比例分掉差额，取整余下的给最后一列。 */
private fun MeasureScope.columnWidths(
    measurables: List<Measurable>,
    columnCount: Int,
    available: Int,
): IntArray {
    val min = MinColumn.roundToPx()
    val max = MaxColumn.roundToPx()
    val widths = IntArray(columnCount) { min }
    measurables.forEachIndexed { index, measurable ->
        val column = index % columnCount
        val natural = measurable.maxIntrinsicWidth(Constraints.Infinity).coerceIn(min, max)
        if (natural > widths[column]) widths[column] = natural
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
