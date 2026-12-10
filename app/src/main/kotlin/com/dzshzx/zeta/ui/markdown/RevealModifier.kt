package com.dzshzx.zeta.ui.markdown

import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.ContentDrawScope
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.layout.IntrinsicMeasurable
import androidx.compose.ui.layout.IntrinsicMeasureScope
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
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

/**
 * 逐字显现一段排好版的文字：按整字素步进单次裁剪绘制，不分配离屏透明图层；测量出的高度是最后一个已显现字素所在行的底边。按字符区间裁剪，不重新排版。文字的排版结果由文字组件的
 * onTextLayout 交给 [tracker]。要接在文字自己的修饰链前面，行内代码底块等画在它里面的东西一起被裁剪。
 */
internal fun Modifier.revealText(tracker: RevealTracker, text: String, atoms: List<IntRange>) =
    this then RevealElement(tracker, text, atoms)

/** 整块一步显现（块级公式）：未达整单位时高度为 0，达到后单次绘制。 */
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

private class RevealNode(
    private var tracker: RevealTracker,
    private var text: String?,
    private var atoms: List<IntRange>,
) : Modifier.Node(), LayoutModifierNode, DrawModifierNode, RevealTarget {
    private var measuredLine = LINE_NONE
    private val clip = Path()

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

    override val ready: Boolean
        get() = text == null || tracker.layout != null

    override fun onRevealProgress() {
        if (!isAttached) return
        invalidateDraw()
        if (visibleLine() != measuredLine) invalidateMeasurement()
    }

    /** 最后一个已显现字素所在的行；全部显现完为 [LINE_ALL]，一个都没有为 [LINE_NONE]。 */
    private fun visibleLine(): Int {
        val units = tracker.unitEnds
        val full = floor(tracker.revealed).toInt()
        if (full >= units.size) return LINE_ALL
        if (text == null) return LINE_NONE
        val layout = tracker.layout ?: return LINE_NONE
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
        val line = visibleLine()
        measuredLine = line
        val height =
            when (line) {
                LINE_ALL -> placeable.height
                LINE_NONE -> 0
                else -> {
                    val bottom = tracker.layout?.getLineBottom(line) ?: 0f
                    min(ceil(bottom).toInt(), placeable.height)
                }
            }
        return layout(placeable.width, constraints.constrainHeight(height)) {
            placeable.place(0, 0)
        }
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
            else -> tracker.layout?.let { drawPartial(it, units, full) }
        }
    }

    /** 按整字素单次裁剪绘制：当前行以上整行画，当前行画到已显现的最后一个字素为止。 */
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
        // 当前行已显现部分的边缘；正好落在行首时取行首那一侧，完整保留上方各行
        val edge =
            when {
                shownEnd > lineStart -> layout.getHorizontalPosition(shownEnd, true)
                rtl -> layout.getLineRight(line)
                else -> 0f
            }
        clipShown(top, bottom, edge, rtl)
        if (!clip.isEmpty) clipPath(clip) { this@drawPartial.drawContent() }
    }

    /**
     * 已显现区域的轮廓：当前行以上整片，加上当前行里 [edge] 左边（从左往右）或右边（从右往左）的部分。 用一个多边形描出来，不必每帧新建矩形； 当前行一个都没显现时 [edge]
     * 落在行首那一侧，多边形在这一行退化成零面积。
     */
    private fun ContentDrawScope.clipShown(top: Float, bottom: Float, edge: Float, rtl: Boolean) {
        val width = size.width
        val x = edge.coerceIn(0f, width)
        clip.rewind()
        if (top <= 0f && x == (if (rtl) width else 0f)) return
        val nearY = if (rtl) bottom else top
        val farY = if (rtl) top else bottom
        clip.moveTo(0f, 0f)
        clip.lineTo(width, 0f)
        clip.lineTo(width, nearY)
        clip.lineTo(x, nearY)
        clip.lineTo(x, farY)
        clip.lineTo(0f, farY)
        clip.close()
    }
}
