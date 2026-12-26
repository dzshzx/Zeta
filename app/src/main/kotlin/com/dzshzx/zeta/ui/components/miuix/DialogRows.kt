package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.wrapContentSize
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.InlineTextContent
import androidx.compose.foundation.text.appendInlineContent
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.PlaceholderVerticalAlign
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.components.FirstLineAlignedRow
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.pxPlaceholder
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.components.tintFill
import top.yukonga.miuix.kmp.basic.Checkbox
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

enum class DialogOptionKind {
    Radio,
    Checkbox,
    Switch,
}

val LocalOptionRowPadding = staticCompositionLocalOf { DialogContentPadding }

private val DialogOptionVerticalPadding = 14.dp
private val IndicatorSize = ZetaIconSize.Xl
private val IndicatorGap = ZetaSpacing.Md
private const val MiuixCheckboxScale = 20f / 26f

@Composable
internal fun DialogOptionExtras(
    bottomPadding: Dp = ZetaSpacing.Md,
    topPadding: Dp = ZetaSpacing.Sm,
    bringIntoViewWhen: Boolean = true,
    content: @Composable () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val rowPadding = LocalOptionRowPadding.current
    val bringIntoView = remember { BringIntoViewRequester() }
    LaunchedEffect(bringIntoViewWhen) {
        if (!bringIntoViewWhen) return@LaunchedEffect
        withFrameNanos {}
        bringIntoView.bringIntoView()
    }
    Box(
        Modifier.fillMaxWidth()
            .bringIntoViewRequester(bringIntoView)
            .background(colors.tintFill(colors.primary, if (colors.isDark) 0.14f else 0.06f))
            .padding(
                start = rowPadding,
                end = rowPadding,
                top = topPadding,
                bottom = bottomPadding,
            ),
    ) {
        content()
    }
}

/** 对话框与弹层选项行：单选用 Miuix 勾选对勾风格，复选用原生圆形 `Checkbox`，开关用 `SwitchPreference`。 */
@Composable
fun DialogOptionRow(
    title: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    kind: DialogOptionKind = DialogOptionKind.Radio,
    summary: String? = null,
    badge: String? = null,
    annotatedTitle: AnnotatedString? = null,
    annotatedSummary: AnnotatedString? = null,
    enabled: Boolean = true,
    showDivider: Boolean = false,
) {
    val hPad = LocalOptionRowPadding.current
    val isSwitch = kind == DialogOptionKind.Switch
    Column(modifier.fillMaxWidth()) {
        if (showDivider) {
            PanelRowDivider(if (isSwitch) hPad else hPad + IndicatorSize + IndicatorGap, hPad)
        }
        if (isSwitch) {
            SwitchPreference(
                checked = checked,
                onCheckedChange = onCheckedChange,
                title = title,
                summary = summary,
                insideMargin =
                    PaddingValues(horizontal = hPad, vertical = DialogOptionVerticalPadding),
                enabled = enabled,
            )
            return
        }
        val colors = MiuixTheme.colorScheme
        val hasDetail = !summary.isNullOrBlank() || !annotatedSummary.isNullOrEmpty()
        val baseTitle = ZetaType.Body
        val titleStyle =
            baseTitle.copy(
                fontWeight =
                    if (checked || hasDetail) ZetaFontWeight.ItemTitle else ZetaFontWeight.Body,
            )
        val titleColor =
            when {
                !enabled -> colors.disabledOnSurface
                checked && kind == DialogOptionKind.Radio -> colors.primary
                else -> colors.onBackground
            }
        val interaction =
            if (kind == DialogOptionKind.Radio)
                Modifier.selectable(checked, enabled, Role.RadioButton) { onCheckedChange(true) }
            else
                Modifier.toggleable(
                    value = checked,
                    enabled = enabled,
                    role = Role.Checkbox,
                    onValueChange = onCheckedChange,
                )
        FirstLineAlignedRow(
            firstLineStyle = baseTitle,
            leadingGap = IndicatorGap,
            supportingGap = ZetaSpacing.Xs,
            supporting =
                if (hasDetail) {
                    {
                        RichOptionText(
                            summary.orEmpty(),
                            annotatedSummary,
                            MiuixTheme.textStyles.footnote1.copy(
                                lineHeight = MiuixTheme.textStyles.body2.lineHeight,
                                lineHeightStyle = EditorialLineHeightStyle,
                            ),
                            if (enabled) colors.onSurfaceVariantSummary
                            else colors.disabledOnSurface,
                        )
                    }
                } else {
                    null
                },
            modifier =
                Modifier.fillMaxWidth()
                    .then(interaction)
                    .padding(horizontal = hPad, vertical = DialogOptionVerticalPadding),
            leading = {
                Box(Modifier.size(IndicatorSize), contentAlignment = Alignment.Center) {
                    if (kind == DialogOptionKind.Radio) {
                        if (checked) {
                            Icon(
                                MiuixSymbolIcons.Ok,
                                null,
                                Modifier.size(ZetaIconSize.Lg),
                                if (enabled) colors.primary else colors.disabledOnSurface,
                            )
                        }
                    } else {
                        Checkbox(
                            state = ToggleableState(checked),
                            onClick = null,
                            enabled = enabled,
                            modifier =
                                Modifier.wrapContentSize(unbounded = true)
                                    .clearAndSetSemantics {}
                                    .graphicsLayer {
                                        scaleX = MiuixCheckboxScale
                                        scaleY = MiuixCheckboxScale
                                    },
                        )
                    }
                }
            },
        ) {
            RichOptionText(
                plain = title,
                annotated = annotatedTitle,
                style = titleStyle,
                color = titleColor,
                inlineBadge = badge,
            )
        }
    }
}

private const val RECOMMEND_BADGE_ID = "recommend_badge"

@Composable
internal fun PanelRowDivider(startIndent: Dp, endIndent: Dp) {
    val colors = MiuixTheme.colorScheme
    HorizontalDivider(
        modifier = Modifier.padding(start = startIndent, end = endIndent),
        color = colors.onSurface.copy(alpha = if (colors.isDark) 0.14f else 0.09f),
    )
}

@Composable
private fun RichOptionText(
    plain: String,
    annotated: AnnotatedString?,
    style: TextStyle,
    color: Color,
    modifier: Modifier = Modifier,
    inlineBadge: String? = null,
) {
    val badge = inlineBadge?.takeIf { it.isNotEmpty() }
    val backdrop = if (annotated != null) rememberInlineCodeBackdrop(annotated) else null
    if (badge == null) {
        if (annotated != null) {
            Text(
                annotated,
                modifier = modifier.inlineCodeBackdrop(backdrop),
                color = color,
                style = style,
                onTextLayout = { backdrop?.onTextLayout(it) },
            )
        } else {
            Text(plain, modifier = modifier, color = color, style = style)
        }
        return
    }
    val baseText = annotated ?: remember(plain) { AnnotatedString(plain) }
    val textWithBadge =
        remember(baseText, badge) {
            buildAnnotatedString {
                append(baseText)
                append(' ')
                appendInlineContent(RECOMMEND_BADGE_ID, badge)
            }
        }
    val badgeStyle = MiuixTheme.textStyles.footnote2.copy(fontWeight = ZetaFontWeight.Label)
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    val inlineContent =
        remember(badge, badgeStyle, density, measurer) {
            val measured = measurer.measure(badge, style = badgeStyle, maxLines = 1).size
            val placeholder =
                with(density) {
                    pxPlaceholder(
                        widthPx = measured.width + 12.dp.toPx() + 2f,
                        heightPx = maxOf(19.dp.toPx(), measured.height.toFloat()),
                        align = PlaceholderVerticalAlign.TextCenter,
                    )
                }
            mapOf(
                RECOMMEND_BADGE_ID to
                    InlineTextContent(placeholder) {
                        Box(Modifier.clearAndSetSemantics {}) { OptionRecommendBadge(badge) }
                    },
            )
        }
    Text(
        text = textWithBadge,
        modifier = modifier.inlineCodeBackdrop(backdrop),
        color = color,
        style = style,
        inlineContent = inlineContent,
        onTextLayout = { backdrop?.onTextLayout(it) },
    )
}

@Composable
fun DialogSectionTitle(
    title: String,
    modifier: Modifier = Modifier,
    annotatedTitle: AnnotatedString? = null,
    summary: String? = null,
    error: Boolean = false,
    badge: String? = null,
) {
    val titleStyle =
        MiuixTheme.textStyles.body1.copy(
            lineHeight = ZetaType.Body.lineHeight,
            lineHeightStyle = EditorialLineHeightStyle,
            fontWeight = ZetaFontWeight.DialogTitle,
        )
    Column(
        modifier.fillMaxWidth().padding(top = ZetaSpacing.Xs, bottom = ZetaSpacing.Xxs),
        verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Xs),
    ) {
        RichOptionText(
            title,
            annotatedTitle,
            titleStyle,
            MiuixTheme.colorScheme.onBackground,
            modifier = Modifier.semantics { heading() },
        )
        if (badge != null && summary != null) {
            val footnote1Style =
                MiuixTheme.textStyles.footnote1.copy(lineHeightStyle = EditorialLineHeightStyle)
            FirstLineAlignedRow(
                firstLineStyle = footnote1Style,
                leading = { TextTag(badge) },
                leadingGap = ZetaSpacing.Sm,
                fillContent = false,
            ) {
                SmallNote(summary, error = error)
            }
        } else if (badge != null) {
            TextTag(badge)
        } else if (summary != null) {
            SmallNote(summary, error = error)
        }
    }
}
