package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.remember
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.components.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.accentPurple
import com.dzshzx.zeta.ui.components.fill16
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.monoTextStyle
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.success
import top.yukonga.miuix.kmp.theme.Colors
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.theme.TextStyles

enum class MarkdownTone {
    Answer,
    Thinking,
}

/** 提示块一种的配色：[accent] 画底、边和图标，[title] 写标题字。 */
@Immutable internal data class AlertColors(val accent: Color, val title: Color)

/** 一种语气在当前主题下的整套 Markdown 样式。文字样式里已经带好颜色。间距里以 sp 计的随系统字体缩放，以 dp 计的不随。 */
@Immutable
data class MarkdownStyle
internal constructor(
    val tone: MarkdownTone,
    val inline: MarkdownInlineStyle,
    val secondaryColor: Color,
    internal val textColor: Color,
    internal val body: TextStyle,
    internal val headings: List<TextStyle>,
    internal val code: TextStyle,
    internal val table: TextStyle,
    internal val tableHeader: TextStyle,
    internal val orderedMarker: TextStyle,
    internal val codeLabel: TextStyle,
    internal val alertTitle: TextStyle,
    internal val hairline: Color,
    internal val divider: Color,
    internal val container: Color,
    internal val quoteBar: Color,
    internal val checked: Color,
    internal val alerts: Map<MarkdownAlertKind, AlertColors>,
    internal val mathSize: TextUnit,
    internal val quoteMathSize: TextUnit,
    internal val gapScale: Float,
    internal val metrics: ListMetrics,
) {
    internal fun heading(level: Int): TextStyle =
        headings[(level - 1).coerceIn(0, headings.lastIndex)]
}

@Immutable
internal data class ListMetrics(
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
    val linkBase = LocalFileLinkBase.current
    return remember(
        tone,
        dark,
        colors.primary,
        colors.onBackground,
        colors.error,
        colors.onSurfaceVariantSummary,
        colors.onSurfaceSecondary,
        text.body1,
        text.body2,
        linkBase,
    ) {
        buildMarkdownStyle(tone, colors, text, linkBase)
    }
}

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
                body
                    .heading(20.sp, 28.sp, emphasis, (-0.2).sp)
                    .copy(fontWeight = ZetaFontWeight.Strong),
                body.heading(18.sp, 26.sp, emphasis, (-0.1).sp),
                body.heading(17.sp, 24.sp, emphasis),
                body.heading(16.sp, 24.sp, emphasis),
                body.heading(16.sp, 24.sp, emphasis),
                body.heading(16.sp, 24.sp, emphasis),
            ),
        table = body.copy(fontSize = 14.sp, lineHeight = 21.sp),
        mathSize = 17.sp,
        quoteMathSize = 16.sp,
        gapScale = 1f,
        metrics = AnswerList,
    )
}

private fun thinkingTokens(colors: Colors, text: TextStyles): ToneTokens {
    val emphasis = colors.onSurfaceSecondary
    val body =
        text.body2.copy(
            fontSize = 14.sp,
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
        mathSize = 14.sp,
        quoteMathSize = 14.sp,
        gapScale = THINKING_GAP_SCALE,
        metrics = ThinkingList,
    )
}

private fun buildMarkdownStyle(
    tone: MarkdownTone,
    colors: Colors,
    text: TextStyles,
    linkBase: FileLinkBase,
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
                cwd = linkBase.cwd,
                home = linkBase.home,
                syntax = syntaxPalette(colors),
            ),
        secondaryColor = secondary,
        textColor = tokens.textColor,
        body = tokens.body,
        headings = tokens.headings,
        code = codeTextStyle(tone, tokens.textColor),
        table = tokens.table,
        tableHeader =
            tokens.table.copy(fontWeight = ZetaFontWeight.MarkdownHeading, color = tokens.emphasis),
        orderedMarker =
            tokens.body.copy(fontWeight = ZetaFontWeight.MarkdownLink, color = secondary),
        codeLabel =
            text.footnote2.copy(
                fontSize = 12.sp,
                fontWeight = ZetaFontWeight.Label,
                color = secondary,
            ),
        alertTitle = text.body2.copy(fontSize = 14.sp, fontWeight = ZetaFontWeight.MarkdownHeading),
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
        fontWeight = ZetaFontWeight.MarkdownHeading,
        letterSpacing = letterSpacing,
        color = color,
    )

internal fun codeTextStyle(tone: MarkdownTone, color: Color): TextStyle =
    monoTextStyle(
        fontSize = if (tone == MarkdownTone.Answer) 13.sp else 12.sp,
        lineHeight = if (tone == MarkdownTone.Answer) 20.sp else 18.sp,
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
