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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.accentCyan
import com.dzshzx.zeta.ui.components.isDark
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.preference.SwitchPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 对话框与半屏弹层内容里的选项行和小标题。
// 单选行常驻圆形单选框、多选行常驻圆角方形复选框，选中态配极轻主题色底，行间可配极细分割线，确保一眼分清每个选项及单/多选类型。

/** 对话框选项行的种类：单选（圆形单选框）、复选（圆角方形复选框）、开关。 */
enum class DialogOptionKind {
    Radio,
    Checkbox,
    Switch,
}

private val DialogOptionVerticalPadding = 12.dp
private val IndicatorSize = 20.dp
private val IndicatorGap = 12.dp
private val CheckboxCorner = 6.dp
private val DividerIndent = DialogContentPadding + IndicatorSize + IndicatorGap

/**
 * 对话框与弹层里的一个选项：[kind] 决定是单选、复选还是开关，[checked] 是当前选中态。单选点击始终回调 `true`， 复选和开关回调切换后的值。[showDivider] 为
 * true 时在行顶画一道对齐文字左缘的极细分割线。
 */
@Composable
fun DialogOptionRow(
    title: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    kind: DialogOptionKind = DialogOptionKind.Radio,
    summary: String? = null,
    enabled: Boolean = true,
    showDivider: Boolean = false,
) {
    if (kind == DialogOptionKind.Switch) {
        val margin =
            PaddingValues(horizontal = DialogContentPadding, vertical = DialogOptionVerticalPadding)
        SwitchPreference(
            checked = checked,
            onCheckedChange = onCheckedChange,
            title = title,
            modifier = modifier,
            summary = summary,
            insideMargin = margin,
            enabled = enabled,
        )
        return
    }
    val colors = MiuixTheme.colorScheme
    val selectedBg =
        if (checked) colors.primary.copy(alpha = if (colors.isDark) 0.18f else 0.08f)
        else Color.Transparent
    val interactionModifier =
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
    Column(modifier.fillMaxWidth()) {
        if (showDivider) {
            HorizontalDivider(
                modifier = Modifier.padding(start = DividerIndent, end = DialogContentPadding),
                thickness = 0.5.dp,
                color = colors.dividerLine,
            )
        }
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .background(selectedBg)
                    .then(interactionModifier)
                    .padding(
                        horizontal = DialogContentPadding,
                        vertical = DialogOptionVerticalPadding,
                    ),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (kind == DialogOptionKind.Radio) {
                RadioIndicator(checked = checked, enabled = enabled)
            } else {
                CheckboxIndicator(checked = checked, enabled = enabled)
            }
            Spacer(Modifier.width(IndicatorGap))
            OptionRowLabels(title = title, summary = summary, checked = checked, enabled = enabled)
        }
    }
}

@Composable
private fun OptionRowLabels(title: String, summary: String?, checked: Boolean, enabled: Boolean) {
    val colors = MiuixTheme.colorScheme
    val titleColor = if (enabled) colors.onBackground else colors.disabledOnSurface
    val summaryColor = if (enabled) colors.onSurfaceVariantSummary else colors.disabledOnSurface
    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Text(
            text = title,
            style = MiuixTheme.textStyles.body1,
            fontWeight = if (checked) FontWeight.Medium else FontWeight.Normal,
            color = titleColor,
        )
        if (!summary.isNullOrBlank()) {
            Text(
                text = summary,
                style = MiuixTheme.textStyles.footnote1,
                color = summaryColor,
            )
        }
    }
}

@Composable
private fun RadioIndicator(checked: Boolean, enabled: Boolean) {
    val colors = MiuixTheme.colorScheme
    val active = if (enabled) colors.primary else colors.disabledOnSurface
    val border =
        if (enabled) colors.onSurfaceVariantSummary.copy(alpha = 0.55f)
        else colors.disabledOnSurface
    Box(
        modifier =
            Modifier.size(IndicatorSize)
                .clip(CircleShape)
                .then(
                    if (checked) Modifier.background(active, CircleShape)
                    else Modifier.border(1.6.dp, border, CircleShape),
                ),
        contentAlignment = Alignment.Center,
    ) {
        if (checked) {
            Box(Modifier.size(7.dp).clip(CircleShape).background(colors.onPrimary, CircleShape))
        }
    }
}

@Composable
private fun CheckboxIndicator(checked: Boolean, enabled: Boolean) {
    val colors = MiuixTheme.colorScheme
    val shape = RoundedCornerShape(CheckboxCorner)
    val active = if (enabled) colors.primary else colors.disabledOnSurface
    val border =
        if (enabled) colors.onSurfaceVariantSummary.copy(alpha = 0.55f)
        else colors.disabledOnSurface
    Box(
        modifier =
            Modifier.size(IndicatorSize)
                .clip(shape)
                .then(
                    if (checked) Modifier.background(active, shape)
                    else Modifier.border(1.6.dp, border, shape),
                ),
        contentAlignment = Alignment.Center,
    ) {
        if (checked) {
            Icon(
                imageVector = MiuixSymbolIcons.Ok,
                contentDescription = null,
                modifier = Modifier.size(13.dp),
                tint = colors.onPrimary,
            )
        }
    }
}

/** 对话框与表单弹层里一组选项或字段的题干小标题：清晰深色半粗体，右侧可附「单选 / 多选」小标签，下面可接说明或报错。 */
@Composable
fun DialogSectionTitle(
    title: String,
    modifier: Modifier = Modifier,
    summary: String? = null,
    error: Boolean = false,
    badge: String? = null,
    badgeSecondary: Boolean = false,
) {
    val colors = MiuixTheme.colorScheme
    Column(modifier.fillMaxWidth().padding(top = 6.dp, bottom = 2.dp)) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.Top,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = title,
                style = MiuixTheme.textStyles.body2,
                fontWeight = FontWeight.SemiBold,
                color = colors.onBackground,
                modifier = Modifier.weight(1f),
            )
            if (badge != null) {
                SectionBadge(text = badge, secondary = badgeSecondary)
            }
        }
        if (summary != null) SmallNote(summary, Modifier.padding(top = 2.dp), error = error)
    }
}

@Composable
private fun SectionBadge(text: String, secondary: Boolean) {
    val colors = MiuixTheme.colorScheme
    val tone = if (secondary) colors.accentCyan else colors.primary
    val bgAlpha = if (colors.isDark) 0.22f else 0.10f
    Box(
        modifier =
            Modifier.clip(CircleShape)
                .background(tone.copy(alpha = bgAlpha))
                .padding(horizontal = 8.dp, vertical = 2.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = text,
            style = MiuixTheme.textStyles.footnote2,
            fontWeight = FontWeight.SemiBold,
            color = tone,
        )
    }
}
