package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.AlignmentLine
import androidx.compose.ui.layout.FirstBaseline
import androidx.compose.ui.layout.HorizontalAlignmentLine
import androidx.compose.ui.layout.IntrinsicMeasurable
import androidx.compose.ui.layout.IntrinsicMeasureScope
import androidx.compose.ui.layout.LastBaseline
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.LayoutIdParentData
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.MeasurePolicy
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.layout.layoutId
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.constrainHeight
import androidx.compose.ui.unit.constrainWidth
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.isSpecified
import kotlin.math.ceil
import kotlin.math.min
import kotlin.math.roundToInt

/** [FirstLineAlignedRow] 行尾内容的纵轴对齐方式。 */
enum class FirstLineTrailingAlignment {
    /** 行尾内容中线对齐 [content] 首行光学中线（适合步骤计数、状态标签、行尾操作按钮）。 */
    FirstLine,

    /** 行尾内容相对整行高度垂直居中（适合卡片跳转箭头等整行级附属控件）。 */
    CenterVertically,
}

private object FirstLineSlotLeading

private object FirstLineSlotSupporting

private object FirstLineSlotTrailing

/** 私有首行光学中线对齐线：专供嵌套 [FirstLineAlignedRow] 透传内层含 `extraShift` 的真实首行中线，避免被 `LastBaseline` 污染。 */
private val FirstLineOpticalCenterLine = HorizontalAlignmentLine(::min)

/**
 * 全仓通用的首行图文光学对齐行：
 * - 以 [TextLineMetricsSnapshot.fontMetricsCenter] 与 [content] 的 [FirstBaseline] 为单一真源计算首行光学中线；
 * - 将主行 [content] 与下方次行 [supporting]（如 hint、摘要、副标题）分离测量，使单行主标题在任意西文/CJK 回退字体下均以 `content.height /
 *   2f` 达到 0px 首行对齐；
 * - 纵轴采用闭式无负坐标公式，确保高 `leading` / 高 `trailing`（如 30dp 操作钮）与 `minHeight` 均不裁切且不越界；
 * - 仅向父布局透传 [content] 的 [FirstBaseline]，防止 `leading` / `trailing` / `supporting` 污染外层嵌套对齐；
 * - 显式实现 [MeasurePolicy] 全部 4 个 intrinsic 方法，安全支持 `Modifier.width(IntrinsicSize.Max)` 等固有尺寸测量；
 * - 不内置 `fillMaxWidth()`，铺满或按内容收缩完全由调用方传入的 [modifier] 与 [fillContent] 决定。
 */
@Composable
fun FirstLineAlignedRow(
    firstLineStyle: TextStyle,
    modifier: Modifier = Modifier,
    leading: (@Composable () -> Unit)? = null,
    trailing: (@Composable () -> Unit)? = null,
    supporting: (@Composable () -> Unit)? = null,
    leadingGap: Dp = ZetaSpacing.Sm,
    trailingGap: Dp = 0.dp,
    supportingGap: Dp = 0.dp,
    verticalPadding: Dp = 0.dp,
    minHeight: Dp = 0.dp,
    fillContent: Boolean = true,
    trailingAlignment: FirstLineTrailingAlignment = FirstLineTrailingAlignment.CenterVertically,
    content: @Composable () -> Unit,
) {
    val metrics = rememberTextLineMetrics(firstLineStyle)
    val measurePolicy =
        remember(
            metrics,
            firstLineStyle,
            leadingGap,
            trailingGap,
            supportingGap,
            verticalPadding,
            minHeight,
            fillContent,
            trailingAlignment,
        ) {
            FirstLineAlignedMeasurePolicy(
                centerOffset = metrics.fontMetricsCenter,
                metrics = metrics,
                firstLineStyle = firstLineStyle,
                leadingGap = leadingGap,
                trailingGap = trailingGap,
                supportingGap = supportingGap,
                verticalPadding = verticalPadding,
                minHeight = minHeight,
                fillContent = fillContent,
                trailingAlignment = trailingAlignment,
            )
        }
    Layout(
        content = {
            if (leading != null) {
                Box(Modifier.layoutId(FirstLineSlotLeading)) { leading() }
            }
            content()
            if (supporting != null) {
                Box(Modifier.layoutId(FirstLineSlotSupporting)) { supporting() }
            }
            if (trailing != null) {
                Box(Modifier.layoutId(FirstLineSlotTrailing)) { trailing() }
            }
        },
        modifier = modifier,
        measurePolicy = measurePolicy,
    )
}

private class FirstLineAlignedMeasurePolicy(
    private val centerOffset: Float,
    private val metrics: TextLineMetricsSnapshot,
    private val firstLineStyle: TextStyle,
    private val leadingGap: Dp,
    private val trailingGap: Dp,
    private val supportingGap: Dp,
    private val verticalPadding: Dp,
    private val minHeight: Dp,
    private val fillContent: Boolean,
    private val trailingAlignment: FirstLineTrailingAlignment,
) : MeasurePolicy {

    override fun MeasureScope.measure(
        measurables: List<Measurable>,
        constraints: Constraints,
    ): MeasureResult {
        val leadGapPx = leadingGap.roundToPx()
        val trailGapPx = trailingGap.roundToPx()
        val suppGapPx = supportingGap.roundToPx()
        val vPadPx = verticalPadding.roundToPx()
        val minHPx = minHeight.roundToPx()

        val leadingM = measurables.firstOrNull { it.slotId === FirstLineSlotLeading }
        val supportingM = measurables.firstOrNull { it.slotId === FirstLineSlotSupporting }
        val trailingM = measurables.firstOrNull { it.slotId === FirstLineSlotTrailing }
        val contentM = measurables.firstOrNull {
            it.slotId !== FirstLineSlotLeading &&
                it.slotId !== FirstLineSlotSupporting &&
                it.slotId !== FirstLineSlotTrailing
        }

        val hasBoundW = constraints.hasBoundedWidth
        val maxW = constraints.maxWidth
        val childMaxH =
            if (constraints.hasBoundedHeight) constraints.maxHeight else Constraints.Infinity

        val leadingP =
            leadingM?.measure(
                Constraints(
                    minWidth = 0,
                    maxWidth = if (hasBoundW) maxW else Constraints.Infinity,
                    minHeight = 0,
                    maxHeight = childMaxH,
                ),
            )
        val leadingW = leadingP?.width ?: 0
        val leadingH = leadingP?.height ?: 0
        val leadGap = if (leadingP != null && (leadingW > 0 || leadingH > 0)) leadGapPx else 0

        val trailingP =
            trailingM?.measure(
                Constraints(
                    minWidth = 0,
                    maxWidth =
                        if (hasBoundW) (maxW - leadingW - leadGap).coerceAtLeast(0)
                        else Constraints.Infinity,
                    minHeight = 0,
                    maxHeight = childMaxH,
                ),
            )
        val trailingW = trailingP?.width ?: 0
        val trailingH = trailingP?.height ?: 0
        val trailGap = if (trailingP != null && (trailingW > 0 || trailingH > 0)) trailGapPx else 0

        val remainingW =
            if (hasBoundW) (maxW - leadingW - leadGap - trailingW - trailGap).coerceAtLeast(0)
            else Constraints.Infinity
        val contentMinW =
            if (fillContent && hasBoundW && constraints.minWidth > 0) remainingW else 0
        val contentP =
            contentM?.measure(
                Constraints(
                    minWidth = contentMinW,
                    maxWidth = remainingW,
                    minHeight = 0,
                    maxHeight = childMaxH,
                ),
            )
        val contentW = contentP?.width ?: 0
        val contentH = contentP?.height ?: 0

        val supportingP =
            supportingM?.measure(
                Constraints(
                    minWidth = contentMinW,
                    maxWidth = remainingW,
                    minHeight = 0,
                    maxHeight = childMaxH,
                ),
            )
        val supportingW = supportingP?.width ?: 0
        val supportingH = supportingP?.height ?: 0
        val suppGap = if (supportingP != null && supportingH > 0 && contentH > 0) suppGapPx else 0

        val centerColW = maxOf(contentW, supportingW)
        val centerColH = contentH + suppGap + supportingH

        val usedW = leadingW + leadGap + centerColW + trailGap + trailingW
        val rowW = constraints.constrainWidth(usedW)

        val nestedCenter = contentP?.get(FirstLineOpticalCenterLine) ?: AlignmentLine.Unspecified
        val fb = contentP?.get(FirstBaseline) ?: AlignmentLine.Unspecified
        val lb = contentP?.get(LastBaseline) ?: AlignmentLine.Unspecified
        val firstLineCenterInContent =
            when {
                // 嵌套 FirstLineAlignedRow 直接继承内层含 extraShift/supporting 的精确首行光学中线，
                // 不受内层 leading/trailing 泄漏的 LastBaseline 干扰。
                nestedCenter != AlignmentLine.Unspecified ->
                    nestedCenter.toFloat().coerceIn(0f, contentH.toFloat())
                // 单行文字或无基线内容：EditorialLineHeightStyle(Alignment.Center) 已将字形居中于行盒，
                // 直接取 contentH / 2f 彻底免疫西文字体 → CJK 回退字体（如 Roboto → NotoSansCJK）的度量偏移。
                fb == AlignmentLine.Unspecified || fb == lb -> contentH / 2f
                // 多行均匀折行 Text：contentH = N * H，lb - fb = (N - 1) * H，
                // 差值 contentH - (lb - fb) 精确等于单行行盒高 H，对西文/CJK 回退字体与 Unspecified 行高均 0px 准确。
                lb != AlignmentLine.Unspecified && lb > fb ->
                    ((contentH - (lb - fb)) / 2f).coerceIn(0f, contentH.toFloat())
                // 其余仅透传了 FirstBaseline 的自定义子容器：按显式行高或基线兜底。
                firstLineStyle.lineHeight.isSpecified -> {
                    (metrics.fallbackLineHeightPx(firstLineStyle, this) / 2f).coerceIn(
                        0f,
                        contentH.toFloat(),
                    )
                }
                else -> (fb + centerOffset).coerceIn(0f, contentH.toFloat())
            }

        val leadingHalf = leadingH / 2f
        val trailingFirstHalf =
            if (trailingAlignment == FirstLineTrailingAlignment.FirstLine) trailingH / 2f else 0f
        val minFirstCenter =
            maxOf(vPadPx + firstLineCenterInContent, leadingHalf, trailingFirstHalf)
        val baseContentY = minFirstCenter - firstLineCenterInContent
        val occupiedBottom =
            maxOf(
                baseContentY + centerColH + vPadPx,
                minFirstCenter + leadingHalf,
                if (trailingAlignment == FirstLineTrailingAlignment.FirstLine)
                    minFirstCenter + trailingFirstHalf
                else 0f,
            )
        val naturalH =
            maxOf(
                minHPx.toFloat(),
                occupiedBottom,
                if (trailingAlignment == FirstLineTrailingAlignment.CenterVertically)
                    trailingH.toFloat()
                else 0f,
            )
        val rowH = constraints.constrainHeight(ceil(naturalH).toInt())
        val extraShift = ((rowH - occupiedBottom) / 2f).coerceAtLeast(0f)
        val firstLineCenterY = minFirstCenter + extraShift
        val contentY = (baseContentY + extraShift).roundToInt()
        val supportingY = contentY + contentH + suppGap
        val leadingY = (firstLineCenterY - leadingHalf).roundToInt()
        val trailingY =
            when (trailingAlignment) {
                FirstLineTrailingAlignment.FirstLine ->
                    (firstLineCenterY - trailingH / 2f).roundToInt()
                FirstLineTrailingAlignment.CenterVertically ->
                    ((rowH - trailingH) / 2f).roundToInt()
            }

        val alignmentLines: Map<AlignmentLine, Int> =
            if (fb != AlignmentLine.Unspecified) {
                mapOf(
                    FirstBaseline to contentY + fb,
                    FirstLineOpticalCenterLine to firstLineCenterY.roundToInt(),
                )
            } else {
                mapOf(FirstLineOpticalCenterLine to firstLineCenterY.roundToInt())
            }

        return layout(rowW, rowH, alignmentLines = alignmentLines) {
            var x = 0
            if (leadingP != null) {
                leadingP.placeRelative(x, leadingY)
                x += leadingW + leadGap
            }
            if (contentP != null) {
                contentP.placeRelative(x, contentY)
            }
            if (supportingP != null) {
                supportingP.placeRelative(x, supportingY)
            }
            x += centerColW + trailGap
            if (trailingP != null) {
                trailingP.placeRelative(x, trailingY)
            }
        }
    }

    override fun IntrinsicMeasureScope.minIntrinsicWidth(
        measurables: List<IntrinsicMeasurable>,
        height: Int,
    ): Int = computeIntrinsicWidth(measurables, height, isMax = false)

    override fun IntrinsicMeasureScope.maxIntrinsicWidth(
        measurables: List<IntrinsicMeasurable>,
        height: Int,
    ): Int = computeIntrinsicWidth(measurables, height, isMax = true)

    override fun IntrinsicMeasureScope.minIntrinsicHeight(
        measurables: List<IntrinsicMeasurable>,
        width: Int,
    ): Int = computeIntrinsicHeight(measurables, width, isMax = false)

    override fun IntrinsicMeasureScope.maxIntrinsicHeight(
        measurables: List<IntrinsicMeasurable>,
        width: Int,
    ): Int = computeIntrinsicHeight(measurables, width, isMax = true)

    private fun IntrinsicMeasureScope.computeIntrinsicWidth(
        measurables: List<IntrinsicMeasurable>,
        height: Int,
        isMax: Boolean,
    ): Int {
        val leadGapPx = leadingGap.roundToPx()
        val trailGapPx = trailingGap.roundToPx()
        val leadingM = measurables.firstOrNull { it.slotId === FirstLineSlotLeading }
        val supportingM = measurables.firstOrNull { it.slotId === FirstLineSlotSupporting }
        val trailingM = measurables.firstOrNull { it.slotId === FirstLineSlotTrailing }
        val contentM = measurables.firstOrNull {
            it.slotId !== FirstLineSlotLeading &&
                it.slotId !== FirstLineSlotSupporting &&
                it.slotId !== FirstLineSlotTrailing
        }
        val leadW =
            if (leadingM == null) 0
            else if (isMax) leadingM.maxIntrinsicWidth(height)
            else leadingM.minIntrinsicWidth(height)
        val trailW =
            if (trailingM == null) 0
            else if (isMax) trailingM.maxIntrinsicWidth(height)
            else trailingM.minIntrinsicWidth(height)
        val contentW =
            if (contentM == null) 0
            else if (isMax) contentM.maxIntrinsicWidth(height)
            else contentM.minIntrinsicWidth(height)
        val supportingW =
            if (supportingM == null) 0
            else if (isMax) supportingM.maxIntrinsicWidth(height)
            else supportingM.minIntrinsicWidth(height)
        val centerColW = maxOf(contentW, supportingW)
        val leadGap = if (leadingM != null && leadW > 0) leadGapPx else 0
        val trailGap = if (trailingM != null && trailW > 0) trailGapPx else 0
        return leadW + leadGap + centerColW + trailGap + trailW
    }

    private fun IntrinsicMeasureScope.computeIntrinsicHeight(
        measurables: List<IntrinsicMeasurable>,
        width: Int,
        isMax: Boolean,
    ): Int {
        val leadGapPx = leadingGap.roundToPx()
        val trailGapPx = trailingGap.roundToPx()
        val suppGapPx = supportingGap.roundToPx()
        val vPadPx = verticalPadding.roundToPx()
        val minHPx = minHeight.roundToPx()

        val leadingM = measurables.firstOrNull { it.slotId === FirstLineSlotLeading }
        val supportingM = measurables.firstOrNull { it.slotId === FirstLineSlotSupporting }
        val trailingM = measurables.firstOrNull { it.slotId === FirstLineSlotTrailing }
        val contentM = measurables.firstOrNull {
            it.slotId !== FirstLineSlotLeading &&
                it.slotId !== FirstLineSlotSupporting &&
                it.slotId !== FirstLineSlotTrailing
        }

        val hasBoundW = width != Constraints.Infinity
        val leadW =
            leadingM?.maxIntrinsicWidth(Constraints.Infinity)?.let {
                if (hasBoundW) it.coerceAtMost(width) else it
            } ?: 0
        val leadGap = if (leadingM != null && leadW > 0) leadGapPx else 0
        val trailAvail =
            if (hasBoundW) (width - leadW - leadGap).coerceAtLeast(0) else Constraints.Infinity
        val trailW =
            trailingM?.maxIntrinsicWidth(Constraints.Infinity)?.let {
                if (hasBoundW) it.coerceAtMost(trailAvail) else it
            } ?: 0
        val trailGap = if (trailingM != null && trailW > 0) trailGapPx else 0
        val contentAvail =
            if (hasBoundW) (width - leadW - leadGap - trailW - trailGap).coerceAtLeast(0)
            else Constraints.Infinity

        val leadingH =
            if (leadingM == null) 0
            else if (isMax) leadingM.maxIntrinsicHeight(leadW)
            else leadingM.minIntrinsicHeight(leadW)
        val trailingH =
            if (trailingM == null) 0
            else if (isMax) trailingM.maxIntrinsicHeight(trailW)
            else trailingM.minIntrinsicHeight(trailW)
        val contentH =
            if (contentM == null) 0
            else if (isMax) contentM.maxIntrinsicHeight(contentAvail)
            else contentM.minIntrinsicHeight(contentAvail)
        val supportingH =
            if (supportingM == null) 0
            else if (isMax) supportingM.maxIntrinsicHeight(contentAvail)
            else supportingM.minIntrinsicHeight(contentAvail)
        val suppGap = if (supportingM != null && supportingH > 0 && contentH > 0) suppGapPx else 0
        val centerColH = contentH + suppGap + supportingH

        val fallbackLineH = metrics.fallbackLineHeightPx(firstLineStyle, this)
        val firstLineCenter = (fallbackLineH / 2f).coerceIn(0f, contentH.toFloat())
        val leadingHalf = leadingH / 2f
        val trailingFirstHalf =
            if (trailingAlignment == FirstLineTrailingAlignment.FirstLine) trailingH / 2f else 0f
        val minFirstCenter = maxOf(vPadPx + firstLineCenter, leadingHalf, trailingFirstHalf)
        val baseContentY = minFirstCenter - firstLineCenter
        val occupiedBottom =
            maxOf(
                baseContentY + centerColH + vPadPx,
                minFirstCenter + leadingHalf,
                if (trailingAlignment == FirstLineTrailingAlignment.FirstLine)
                    minFirstCenter + trailingFirstHalf
                else 0f,
            )
        val naturalH =
            maxOf(
                minHPx.toFloat(),
                occupiedBottom,
                if (trailingAlignment == FirstLineTrailingAlignment.CenterVertically)
                    trailingH.toFloat()
                else 0f,
            )
        return ceil(naturalH).toInt()
    }
}

private val IntrinsicMeasurable.slotId: Any?
    get() = (parentData as? LayoutIdParentData)?.layoutId
