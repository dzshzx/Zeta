package com.dzshzx.zeta.ui.markdown

import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.drawscope.ContentDrawScope
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.layout.AlignmentLine
import androidx.compose.ui.layout.FirstBaseline
import androidx.compose.ui.layout.IntrinsicMeasurable
import androidx.compose.ui.layout.IntrinsicMeasureScope
import androidx.compose.ui.layout.LastBaseline
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.layout.Placeable
import androidx.compose.ui.node.DrawModifierNode
import androidx.compose.ui.node.LayoutModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.invalidateDraw
import androidx.compose.ui.node.invalidateMeasurement
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.style.ResolvedTextDirection
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.constrainHeight
import kotlin.math.ceil
import kotlin.math.floor
import kotlin.math.min

internal fun Modifier.revealText(tracker: RevealTracker, text: String, atoms: List<IntRange>) =
    this then RevealElement(tracker, text, atoms)

internal fun Modifier.revealAtomic(tracker: RevealTracker) =
    this then RevealElement(tracker, null, emptyList())

private class RevealElement(
    val tracker: RevealTracker,
    val text: String?,
    val atoms: List<IntRange>,
) : ModifierNodeElement<RevealNode>() {
    override fun create() = RevealNode(tracker, text, atoms)

    override fun update(node: RevealNode) = node.update(tracker, text, atoms)

    override fun InspectorInfo.inspectableProperties() {
        name = "reveal"
    }

    override fun equals(other: Any?): Boolean =
        other is RevealElement &&
            other.tracker === tracker &&
            other.text == text &&
            other.atoms == atoms

    override fun hashCode(): Int =
        (tracker.hashCode() * 31 + text.hashCode()) * 31 + atoms.hashCode()
}

private const val LINE_NONE = -1
private const val LINE_ALL = -2
private const val UNREVEALED_BASE_Y = 1_000_000
private const val UNREVEALED_KEY_STRIDE = 1024

private class RevealNode(
    private var tracker: RevealTracker,
    private var text: String?,
    private var atoms: List<IntRange>,
) : Modifier.Node(), LayoutModifierNode, DrawModifierNode, RevealTarget {
    private var contentHeight = 0
    private var measuredHeight = -1
    private var hidden = false

    override fun onAttach() {
        tracker.attach(this)
        push()
    }

    override fun onDetach() {
        tracker.detach(this)
    }

    fun update(tracker: RevealTracker, text: String?, atoms: List<IntRange>) {
        if (tracker !== this.tracker) {
            if (isAttached) {
                this.tracker.detach(this)
                tracker.attach(this)
            }
            this.tracker = tracker
        }
        this.text = text
        this.atoms = atoms
        if (isAttached) push()
    }

    private fun push() {
        val text = text
        if (text == null) tracker.setAtomic() else tracker.setText(text, atoms)
    }

    private fun currentLayout(): TextLayoutResult? {
        val current = text ?: return null
        return tracker.layout?.takeIf { it.layoutInput.text.text == current }
    }

    override val ready: Boolean
        get() = text == null || currentLayout() != null

    override fun onRevealProgress() {
        if (!isAttached) return
        invalidateDraw()
        val line = visibleLine()
        val height = visibleHeight(line)
        // 末行从部分显现到全部显现往往不改变高度，无需再测一次整条消息。
        if (height != measuredHeight || hidden != (line == LINE_NONE)) invalidateMeasurement()
    }

    private fun visibleLine(): Int {
        val units = tracker.unitEnds
        val full = floor(tracker.revealed).toInt()
        if (full >= units.size) return LINE_ALL
        if (text == null) return LINE_NONE
        val layout = currentLayout() ?: return LINE_NONE
        if (full <= 0) return LINE_NONE
        val last = units[full - 1] - 1
        val length = layout.layoutInput.text.length
        if (length == 0) return LINE_NONE
        return layout.getLineForOffset(last.coerceIn(0, length - 1))
    }

    override fun MeasureScope.measure(
        measurable: Measurable,
        constraints: Constraints,
    ): MeasureResult {
        val placeable = measurable.measure(constraints)
        contentHeight = placeable.height
        val line = visibleLine()
        measuredHeight = visibleHeight(line)
        hidden = line == LINE_NONE
        val y =
            if (hidden) {
                // 未显现的块不绘制但仍在选区注册表里；留在 (0, 0) 会令多列未显现单元格在纵向上互相重叠，
                // 打乱选区排序甚至触发比较器违反传递性异常。按原文偏移顺次排到远处，显现时回到 0。
                (UNREVEALED_BASE_Y.toLong() + tracker.key.toLong() * UNREVEALED_KEY_STRIDE)
                    .coerceAtMost(Int.MAX_VALUE.toLong())
                    .toInt()
            } else {
                0
            }
        val alignmentLines = if (hidden) hiddenAlignmentLines(placeable) else emptyMap()
        return layout(
            width = placeable.width,
            height = constraints.constrainHeight(measuredHeight),
            alignmentLines = alignmentLines,
        ) {
            placeable.place(0, y)
        }
    }

    // 未显现块被临时移到远处的 y 只用于选区顺序隔离；显式返回子节点的真实基线，避免 y 被加进
    // FirstBaseline/LastBaseline，撑爆有序列表 Row.alignByBaseline() 造成百万像素白屏闪跳或越界崩溃。
    private fun hiddenAlignmentLines(placeable: Placeable): Map<AlignmentLine, Int> {
        val first = placeable[FirstBaseline]
        val last = placeable[LastBaseline]
        val maxY = placeable.height.coerceAtLeast(0)
        return when {
            first != AlignmentLine.Unspecified && last != AlignmentLine.Unspecified -> {
                val safeFirst = first.coerceIn(0, maxY)
                mapOf(FirstBaseline to safeFirst, LastBaseline to safeFirst)
            }
            first != AlignmentLine.Unspecified -> mapOf(FirstBaseline to first.coerceIn(0, maxY))
            last != AlignmentLine.Unspecified -> mapOf(LastBaseline to last.coerceIn(0, maxY))
            else -> emptyMap()
        }
    }

    private fun visibleHeight(line: Int): Int =
        when (line) {
            LINE_ALL -> contentHeight
            LINE_NONE -> 0
            else -> min(ceil(currentLayout()?.getLineBottom(line) ?: 0f).toInt(), contentHeight)
        }

    override fun IntrinsicMeasureScope.minIntrinsicWidth(
        measurable: IntrinsicMeasurable,
        height: Int,
    ) = measurable.minIntrinsicWidth(height)

    override fun IntrinsicMeasureScope.maxIntrinsicWidth(
        measurable: IntrinsicMeasurable,
        height: Int,
    ) = measurable.maxIntrinsicWidth(height)

    override fun IntrinsicMeasureScope.minIntrinsicHeight(
        measurable: IntrinsicMeasurable,
        width: Int,
    ) = measurable.minIntrinsicHeight(width)

    override fun IntrinsicMeasureScope.maxIntrinsicHeight(
        measurable: IntrinsicMeasurable,
        width: Int,
    ) = measurable.maxIntrinsicHeight(width)

    override fun ContentDrawScope.draw() {
        val units = tracker.unitEnds
        val full = floor(tracker.revealed).toInt()
        when {
            full >= units.size -> drawContent()
            text == null || full <= 0 -> Unit
            else -> currentLayout()?.let { drawPartial(it, units, full) }
        }
    }

    private fun ContentDrawScope.drawPartial(
        layout: TextLayoutResult,
        units: IntArray,
        full: Int,
    ) {
        val length = layout.layoutInput.text.length
        if (length == 0) return
        val shownEnd = min(units[full - 1], length)
        if (shownEnd >= length) {
            drawContent()
            return
        }
        val line = layout.getLineForOffset(shownEnd)
        val lineStart = layout.getLineStart(line)
        val rtl = layout.getParagraphDirection(lineStart) == ResolvedTextDirection.Rtl
        val top = layout.getLineTop(line)
        val bottom = layout.getLineBottom(line)
        val edge =
            when {
                shownEnd > lineStart -> layout.getHorizontalPosition(shownEnd, true)
                rtl -> size.width
                else -> 0f
            }
        // 只用轴对齐硬件矩形裁剪（上方整行 + 当前行已显现段），避开 6 顶点凹多边形 clipPath 每帧触发模板/软件蒙版上传。
        val width = size.width
        val x = edge.coerceIn(0f, width)
        if (top > 0f && width > 0f) {
            clipRect(left = 0f, top = 0f, right = width, bottom = top) {
                this@drawPartial.drawContent()
            }
        }
        if (bottom > top) {
            val left = if (rtl) x else 0f
            val right = if (rtl) width else x
            if (right > left) {
                clipRect(left = left, top = top, right = right, bottom = bottom) {
                    this@drawPartial.drawContent()
                }
            }
        }
    }
}
