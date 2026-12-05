package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.remember
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.LineHeightStyle
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.accentPurple
import com.dzshzx.zeta.ui.components.fill16
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.success
import top.yukonga.miuix.kmp.theme.Colors
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.theme.TextStyles

/** 两种语气：回答正文；思考、计划这类次要文字（字更小、颜色更淡、留白更紧）。 */
enum class MarkdownTone {
    Answer,
    Thinking,
}

/** 全应用正文统一的行高样式：行内文字在行高里竖直居中，首末行不裁。 */
val EditorialLineHeightStyle: LineHeightStyle =
    LineHeightStyle(alignment = LineHeightStyle.Alignment.Center, trim = LineHeightStyle.Trim.None)

/** 提示块一种的配色：[accent] 画底、边和图标，[title] 写标题字。 */
@Immutable internal class AlertColors(val accent: Color, val title: Color)

/** 一种语气在当前主题下的整套 Markdown 样式。文字样式里已经带好颜色。间距里以 sp 计的随系统字体缩放，以 dp 计的不随。 */
@Immutable
class MarkdownStyle
internal constructor(
    val tone: MarkdownTone,
    val inline: MarkdownInlineStyle,
    /** 次要色：代码块标题、复制与折行按钮、列表序号与圆点、未勾选框、公式原文退回显示。 */
    val secondaryColor: Color,
    internal val textColor: Color,
    internal val body: TextStyle,
    /** 1 到 6 级标题。 */
    internal val headings: List<TextStyle>,
    internal val code: TextStyle,
    internal val table: TextStyle,
    internal val tableHeader: TextStyle,
    internal val orderedMarker: TextStyle,
    internal val codeLabel: TextStyle,
    internal val alertTitle: TextStyle,
    /** 细描边：表格外框与横线、代码块标题下的分隔线。 */
    internal val hairline: Color,
    internal val divider: Color,
    /** 引用底色、代码块标题栏底色、表头底色。 */
    internal val container: Color,
    internal val quoteBar: Color,
    internal val checked: Color,
    internal val alerts: Map<MarkdownAlertKind, AlertColors>,
    /** 块级公式字号：普通位置、引用里。 */
    internal val mathSize: TextUnit,
    internal val quoteMathSize: TextUnit,
    /** 块间距（第一档表）整体乘的系数：思考语气更紧。 */
    internal val gapScale: Float,
    internal val metrics: ListMetrics,
) {
    internal fun heading(level: Int): TextStyle =
        headings[(level - 1).coerceIn(0, headings.lastIndex)]
}

/** 列表的尺寸：随语气变化的那几样。 */
@Immutable
internal class ListMetrics(
    val looseItemGap: Float,
    val blockItemGap: Float,
    val tightItemGap: Float,
    val compactBoxGap: Float,
    val compactTextGap: Float,
    val dotDiameter: Float,
    val squareSide: Float,
)

private val AnswerList =
    ListMetrics(
        looseItemGap = 11f,
        blockItemGap = 10f,
        tightItemGap = 6f,
        compactBoxGap = 8f,
        compactTextGap = 5f,
        dotDiameter = 5f,
        squareSide = 4f,
    )

private val ThinkingList =
    ListMetrics(
        looseItemGap = 8f,
        blockItemGap = 7f,
        tightItemGap = 4f,
        compactBoxGap = 6f,
        compactTextGap = 3.5f,
        dotDiameter = 4f,
        squareSide = 3.5f,
    )

/** 按当前 Miuix 主题和语气给出整套样式。Miuix 换主题时就地改同一个配色对象的字段，所以按会变的那几个值记忆。 */
@Composable
fun rememberMarkdownStyle(tone: MarkdownTone): MarkdownStyle {
    val colors = MiuixTheme.colorScheme
    val text = MiuixTheme.textStyles
    val dark = colors.isDark
    return remember(tone, dark, colors.primary, colors.onBackground, text.body1, text.body2) {
        buildMarkdownStyle(tone, colors, text)
    }
}

/** 一种语气自己的那部分：文字色、重点色、各级文字样式、公式字号与间距尺寸。 */
private class ToneTokens(
    val textColor: Color,
    val emphasis: Color,
    val code: Color,
    val body: TextStyle,
    val headings: List<TextStyle>,
    val table: TextStyle,
    val mathSize: TextUnit,
    val quoteMathSize: TextUnit,
    val gapScale: Float,
    val metrics: ListMetrics,
)

private fun answerTokens(colors: Colors, text: TextStyles): ToneTokens {
    val emphasis = colors.onBackground.copy(alpha = 1f)
    val body =
        text.body1.copy(
            fontSize = 16.sp,
            lineHeight = 25.sp,
            letterSpacing = 0.1.sp,
            color = colors.onBackground,
            lineHeightStyle = EditorialLineHeightStyle,
        )
    return ToneTokens(
        textColor = colors.onBackground,
        emphasis = emphasis,
        code = colors.onBackground,
        body = body,
        headings =
            listOf(
                body.heading(20.sp, 28.sp, emphasis, (-0.2).sp),
                body.heading(18.sp, 26.sp, emphasis, (-0.1).sp),
                body.heading(16.5.sp, 24.sp, emphasis),
                body.heading(16.sp, 24.sp, emphasis),
                body.heading(16.sp, 24.sp, emphasis),
                body.heading(16.sp, 24.sp, emphasis),
            ),
        table = body.copy(fontSize = 14.sp, lineHeight = 21.sp),
        mathSize = 17.sp,
        quoteMathSize = 16.25.sp,
        gapScale = 1f,
        metrics = AnswerList,
    )
}

private fun thinkingTokens(colors: Colors, text: TextStyles): ToneTokens {
    val emphasis = colors.onSurfaceSecondary
    val body =
        text.body2.copy(
            fontSize = 13.5.sp,
            lineHeight = 21.sp,
            letterSpacing = 0.sp,
            color = colors.onSurfaceVariantSummary,
            lineHeightStyle = EditorialLineHeightStyle,
        )
    return ToneTokens(
        textColor = colors.onSurfaceVariantSummary,
        emphasis = emphasis,
        code = colors.onSurfaceSecondary,
        body = body,
        headings = List(6) { body.heading(14.sp, 21.sp, emphasis) },
        table = body.copy(fontSize = 13.sp, lineHeight = 19.sp),
        mathSize = 14.25.sp,
        quoteMathSize = 14.25.sp,
        gapScale = THINKING_GAP_SCALE,
        metrics = ThinkingList,
    )
}

private fun buildMarkdownStyle(
    tone: MarkdownTone,
    colors: Colors,
    text: TextStyles,
): MarkdownStyle {
    val tokens =
        if (tone == MarkdownTone.Answer) answerTokens(colors, text)
        else thinkingTokens(colors, text)
    val secondary = colors.onSurfaceVariantSummary
    return MarkdownStyle(
        tone = tone,
        inline =
            MarkdownInlineStyle(
                linkColor = colors.primary,
                emphasisColor = tokens.emphasis,
                codeColor = tokens.code,
            ),
        secondaryColor = secondary,
        textColor = tokens.textColor,
        body = tokens.body,
        headings = tokens.headings,
        code = codeTextStyle(tone, tokens.textColor),
        table = tokens.table,
        tableHeader = tokens.table.copy(fontWeight = FontWeight.Bold, color = tokens.emphasis),
        orderedMarker = tokens.body.copy(fontWeight = FontWeight.Medium, color = secondary),
        codeLabel =
            text.footnote2.copy(
                fontSize = 11.5.sp,
                fontWeight = FontWeight.Medium,
                color = secondary,
            ),
        alertTitle = text.body2.copy(fontSize = 13.5.sp, fontWeight = FontWeight.Bold),
        hairline = colors.fill8,
        divider = colors.dividerLine,
        container = colors.secondaryContainer,
        quoteBar = colors.fill16,
        checked = colors.primary,
        alerts = alertColors(colors),
        mathSize = tokens.mathSize,
        quoteMathSize = tokens.quoteMathSize,
        gapScale = tokens.gapScale,
        metrics = tokens.metrics,
    )
}

private const val THINKING_GAP_SCALE = 0.75f

private fun TextStyle.heading(
    size: TextUnit,
    lineHeight: TextUnit,
    color: Color,
    letterSpacing: TextUnit = this.letterSpacing,
): TextStyle =
    copy(
        fontSize = size,
        lineHeight = lineHeight,
        fontWeight = FontWeight.Bold,
        letterSpacing = letterSpacing,
        color = color,
    )

/** 代码样式：新起的等宽样式，不继承正文的字距、字重。代码块正文和公式原文退回显示都用它。 */
internal fun codeTextStyle(tone: MarkdownTone, color: Color): TextStyle =
    TextStyle(
        fontFamily = MonoFont,
        fontSize = if (tone == MarkdownTone.Answer) 13.sp else 12.sp,
        lineHeight = if (tone == MarkdownTone.Answer) 20.sp else 18.sp,
        lineHeightStyle = EditorialLineHeightStyle,
        color = color,
    )

private fun alertColors(colors: Colors): Map<MarkdownAlertKind, AlertColors> {
    val warning = statusColor(StatusTone.Warning, colors)
    return mapOf(
        MarkdownAlertKind.Note to AlertColors(colors.primary, colors.primary),
        MarkdownAlertKind.Tip to
            AlertColors(colors.success, statusTextColor(StatusTone.Success, colors)),
        MarkdownAlertKind.Important to AlertColors(colors.accentPurple, colors.accentPurple),
        MarkdownAlertKind.Warning to
            AlertColors(warning, statusTextColor(StatusTone.Warning, colors)),
        MarkdownAlertKind.Caution to AlertColors(colors.error, colors.error),
    )
}
