package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.InlineTextContent
import androidx.compose.foundation.text.appendInlineContent
import androidx.compose.runtime.Composable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.Placeholder
import androidx.compose.ui.text.PlaceholderVerticalAlign
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.components.rememberLineHeight
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.preference.SwitchPreference
import top.yukonga.miuix.kmp.squircle.squircleSurface
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 对话框与半屏弹层内容里的选项行和小标题。
// 单选行常驻圆形单选框、多选行常驻圆角方形复选框，圆圈对齐首行文字中轴；选中态配极轻主题色底，行间配清晰细分割线。

/** 对话框选项行的种类：单选（圆形单选框）、复选（圆角方形复选框）、开关。 */
enum class DialogOptionKind {
    Radio,
    Checkbox,
    Switch,
}

/**
 * 选项行的水平内边距：在全宽 [PageDialog] 中为 [DialogContentPadding]（24dp），在 [GlassSectionCard] 中由卡片提供标准 16dp。
 */
val LocalOptionRowPadding = staticCompositionLocalOf { DialogContentPadding }

private val DialogOptionVerticalPadding = 14.dp
private val IndicatorSize = 20.dp
private val IndicatorGap = 12.dp
private val CheckboxCorner = 6.dp

/** 选项行选中态的淡主题色底，供 [DialogOptionRow] 与其下方附属区（[DialogOptionExtras]）统一复用。 */
@Composable
internal fun dialogOptionSelectedColor(): Color {
    val colors = MiuixTheme.colorScheme
    return colors.primary.copy(alpha = if (colors.isDark) 0.18f else 0.08f)
}

/** 选项行选中后紧接的附属区容器（如「其他」输入框、选项预览与备注），统一复用选中底色与 [LocalOptionRowPadding]。 */
@Composable
internal fun DialogOptionExtras(
    bottomPadding: Dp = 10.dp,
    content: @Composable () -> Unit,
) {
    val rowPadding = LocalOptionRowPadding.current
    Box(
        Modifier.fillMaxWidth()
            .background(dialogOptionSelectedColor())
            .padding(start = rowPadding, end = rowPadding, bottom = bottomPadding),
    ) {
        content()
    }
}

/**
 * 对话框与弹层里的一个选项：[kind] 决定是单选、复选还是开关，[checked] 是当前选中态。单选点击始终回调 `true`， 复选和开关回调切换后的值。[showDivider] 为
 * true 时在行顶画一道对齐文字左缘的细分割线；[badge] 为主标题旁的克制小标（如「推荐」）；[annotatedTitle]/[annotatedSummary]
 * 可携带行内代码注解以统一渲染圆角灰底块。
 */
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
    val horizontalPadding = LocalOptionRowPadding.current
    val isSwitch = kind == DialogOptionKind.Switch
    Column(modifier.fillMaxWidth()) {
        if (showDivider) {
            OptionRowDivider(
                startIndent =
                    if (isSwitch) horizontalPadding
                    else horizontalPadding + IndicatorSize + IndicatorGap,
                endIndent = horizontalPadding,
            )
        }
        if (isSwitch) {
            SwitchPreference(
                checked = checked,
                onCheckedChange = onCheckedChange,
                title = title,
                summary = summary,
                insideMargin =
                    PaddingValues(
                        horizontal = horizontalPadding,
                        vertical = DialogOptionVerticalPadding,
                    ),
                enabled = enabled,
            )
        } else {
            OptionChoiceRow(
                title = title,
                checked = checked,
                onCheckedChange = onCheckedChange,
                kind = kind,
                summary = summary,
                badge = badge,
                annotatedTitle = annotatedTitle,
                annotatedSummary = annotatedSummary,
                enabled = enabled,
                horizontalPadding = horizontalPadding,
            )
        }
    }
}

@Composable
private fun OptionRowDivider(startIndent: Dp, endIndent: Dp) {
    val colors = MiuixTheme.colorScheme
    HorizontalDivider(
        modifier = Modifier.padding(start = startIndent, end = endIndent),
        thickness = 0.7.dp,
        color = colors.onSurface.copy(alpha = if (colors.isDark) 0.14f else 0.09f),
    )
}

@Composable
private fun OptionChoiceRow(
    title: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    kind: DialogOptionKind,
    summary: String?,
    badge: String?,
    annotatedTitle: AnnotatedString?,
    annotatedSummary: AnnotatedString?,
    enabled: Boolean,
    horizontalPadding: Dp,
) {
    val selectedBg = if (checked) dialogOptionSelectedColor() else Color.Transparent
    val hasDetail = !summary.isNullOrBlank() || !annotatedSummary.isNullOrEmpty()
    val baseTitleStyle = MiuixTheme.textStyles.body2.copy(fontSize = 15.sp, lineHeight = 22.sp)
    val titleStyle =
        baseTitleStyle.copy(
            fontWeight = if (checked || hasDetail) FontWeight.Medium else FontWeight.Normal,
        )
    val interactionModifier =
        optionInteraction(
            kind = kind,
            checked = checked,
            enabled = enabled,
            onCheckedChange = onCheckedChange,
        )
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .background(selectedBg)
                .then(interactionModifier)
                .padding(horizontal = horizontalPadding, vertical = DialogOptionVerticalPadding),
        verticalAlignment = Alignment.Top,
    ) {
        Box(
            Modifier.height(rememberLineHeight(baseTitleStyle)),
            contentAlignment = Alignment.Center,
        ) {
            OptionIndicator(
                radio = kind == DialogOptionKind.Radio,
                checked = checked,
                enabled = enabled,
            )
        }
        Spacer(Modifier.width(IndicatorGap))
        OptionRowLabels(
            title = title,
            summary = summary,
            badge = badge,
            annotatedTitle = annotatedTitle,
            annotatedSummary = annotatedSummary,
            titleStyle = titleStyle,
            hasDetail = hasDetail,
            enabled = enabled,
        )
    }
}

private fun optionInteraction(
    kind: DialogOptionKind,
    checked: Boolean,
    enabled: Boolean,
    onCheckedChange: (Boolean) -> Unit,
): Modifier =
    if (kind == DialogOptionKind.Radio) {
        Modifier.selectable(
            selected = checked,
            enabled = enabled,
            role = Role.RadioButton,
            onClick = { onCheckedChange(true) },
        )
    } else {
        Modifier.toggleable(
            value = checked,
            enabled = enabled,
            role = Role.Checkbox,
            onValueChange = onCheckedChange,
        )
    }

@Composable
private fun OptionRowLabels(
    title: String,
    summary: String?,
    badge: String?,
    annotatedTitle: AnnotatedString?,
    annotatedSummary: AnnotatedString?,
    titleStyle: TextStyle,
    hasDetail: Boolean,
    enabled: Boolean,
) {
    val colors = MiuixTheme.colorScheme
    val titleColor = if (enabled) colors.onBackground else colors.disabledOnSurface
    val summaryColor = if (enabled) colors.onSurfaceVariantSummary else colors.disabledOnSurface
    val summaryStyle = MiuixTheme.textStyles.footnote1.copy(lineHeight = 20.sp)

    Column(verticalArrangement = Arrangement.spacedBy(5.dp)) {
        if (badge != null) {
            OptionTitleWithBadge(
                title = title,
                annotatedTitle = annotatedTitle,
                badge = badge,
                style = titleStyle,
                color = titleColor,
            )
        } else {
            RichOptionText(
                plain = title,
                annotated = annotatedTitle,
                style = titleStyle,
                color = titleColor,
            )
        }
        if (hasDetail) {
            RichOptionText(
                plain = summary.orEmpty(),
                annotated = annotatedSummary,
                style = summaryStyle,
                color = summaryColor,
            )
        }
    }
}

@Composable
private fun OptionTitleWithBadge(
    title: String,
    annotatedTitle: AnnotatedString?,
    badge: String,
    style: TextStyle,
    color: Color,
) {
    val badgeId = "optionBadge"
    // 按字符数估算紧凑小签占位宽（每个中文约 13sp + 左右内边距 14sp），紧贴标题末尾，不另占一行顶偏左侧圆圈
    val badgeWidthSp = (badge.length * 13 + 18).sp
    val combined = buildAnnotatedString {
        if (annotatedTitle != null) append(annotatedTitle) else append(title)
        append(" ")
        appendInlineContent(badgeId, "[$badge]")
    }
    val inlineContent =
        mapOf(
            badgeId to
                InlineTextContent(
                    Placeholder(
                        width = badgeWidthSp,
                        height = 20.sp,
                        placeholderVerticalAlign = PlaceholderVerticalAlign.TextCenter,
                    ),
                ) {
                    OptionRecommendBadge(badge)
                },
        )
    val backdrop = rememberInlineCodeBackdrop(combined)
    Text(
        text = combined,
        style = style,
        color = color,
        inlineContent = inlineContent,
        onTextLayout = { backdrop?.onTextLayout(it) },
        modifier = Modifier.inlineCodeBackdrop(backdrop),
    )
}

/** 推荐选项小标：中性柔和微标签，标明推荐项但不抢底栏主按钮的饱和主题蓝。 */
@Composable
private fun OptionRecommendBadge(text: String) {
    val colors = MiuixTheme.colorScheme
    val bg = colors.onSurface.copy(alpha = if (colors.isDark) 0.14f else 0.08f)
    Box(
        modifier =
            Modifier.heightIn(min = 19.dp)
                .squircleSurface(bg, ZetaCorner.XS)
                .padding(horizontal = 6.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = text,
            style = MiuixTheme.textStyles.footnote2,
            fontWeight = FontWeight.Medium,
            color = colors.onSurfaceVariantSummary,
        )
    }
}

@Composable
private fun RichOptionText(
    plain: String,
    annotated: AnnotatedString?,
    style: TextStyle,
    color: Color,
) {
    if (annotated != null) {
        val backdrop = rememberInlineCodeBackdrop(annotated)
        Text(
            text = annotated,
            style = style,
            color = color,
            onTextLayout = { backdrop?.onTextLayout(it) },
            modifier = Modifier.inlineCodeBackdrop(backdrop),
        )
    } else {
        Text(text = plain, style = style, color = color)
    }
}

private val CheckboxShape = RoundedCornerShape(CheckboxCorner)

@Composable
private fun OptionIndicator(
    radio: Boolean,
    checked: Boolean,
    enabled: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    val shape = if (radio) CircleShape else CheckboxShape
    val active = if (enabled) colors.primary else colors.disabledOnSurface
    val border =
        if (enabled) colors.onSurfaceVariantSummary.copy(alpha = 0.55f)
        else colors.disabledOnSurface
    Box(
        modifier =
            modifier
                .size(IndicatorSize)
                .clip(shape)
                .then(
                    if (checked) Modifier.background(active, shape)
                    else Modifier.border(1.6.dp, border, shape),
                ),
        contentAlignment = Alignment.Center,
    ) {
        if (!checked) return
        if (radio) {
            Box(Modifier.size(7.dp).clip(CircleShape).background(colors.onPrimary, CircleShape))
        } else {
            Icon(
                imageVector = MiuixSymbolIcons.Ok,
                contentDescription = null,
                modifier = Modifier.size(13.dp),
                tint = colors.onPrimary,
            )
        }
    }
}

/**
 * 对话框与表单弹层里一组选项或字段的题干标题：全宽排布（不被右侧徽标挤窄），字号与字重高于下方选项，确立清晰父子层级；[badge]
 * 仅在需要补充规则（如「可多选」）时以中性小标签放在下方，不抢主按钮配色。
 */
@Composable
fun DialogSectionTitle(
    title: String,
    modifier: Modifier = Modifier,
    annotatedTitle: AnnotatedString? = null,
    summary: String? = null,
    error: Boolean = false,
    badge: String? = null,
) {
    val colors = MiuixTheme.colorScheme
    val titleStyle =
        MiuixTheme.textStyles.body1.copy(
            fontSize = 16.5.sp,
            lineHeight = 23.sp,
            fontWeight = FontWeight.SemiBold,
        )
    Column(
        modifier.fillMaxWidth().padding(top = 4.dp, bottom = 2.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        RichOptionText(
            plain = title,
            annotated = annotatedTitle,
            style = titleStyle,
            color = colors.onBackground,
        )
        if (badge != null || summary != null) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (badge != null) TextTag(badge)
                if (summary != null) SmallNote(summary, error = error)
            }
        }
    }
}
