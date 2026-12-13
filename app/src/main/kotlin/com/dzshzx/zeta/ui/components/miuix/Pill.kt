package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.disabledOnTonalFill
import com.dzshzx.zeta.ui.components.tonalFill
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val PillHeight = 32.dp

internal val PillMaxWidth = 240.dp

private val SelectPillMaxWidth = 160.dp

private val PillIconSize = 14.dp

private val TagHeight = 20.dp

@Composable
fun SelectPill(
    text: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    val tint = if (selected) colors.onPrimary else null
    PillFrame(
        modifier = modifier,
        interaction =
            Modifier.selectable(selected = selected, role = Role.Checkbox, onClick = onClick),
        background = if (selected) colors.primary else colors.tonalFill,
        hasIcon = false,
        hasTrailing = false,
        maxWidth = SelectPillMaxWidth,
    ) {
        PillText(text, tint)
    }
}

/**
 * 点了做一件事的胶囊。[loading] 时前面换成转圈、不能点，字用说明灰；[enabled] 为 false 时整块置灰。[primary] 时是主题色实底加反白字（和选中的
 * [SelectPill] 同色），给一处里最主要的动作；置灰或载入时去蓝退回中性淡底 [tonalFill]，禁用字走 [disabledOnTonalFill]。
 */
@Composable
fun ActionPill(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    enabled: Boolean = true,
    loading: Boolean = false,
    primary: Boolean = false,
    primaryColor: Color = MiuixTheme.colorScheme.primary,
) {
    val colors = MiuixTheme.colorScheme
    val active = enabled && !loading
    val tint =
        when {
            primary && active -> colors.onPrimary
            loading -> colors.onSurfaceVariantSummary
            !enabled -> colors.disabledOnTonalFill
            else -> null
        }
    val background = if (primary && active) primaryColor else colors.tonalFill
    PillFrame(
        modifier = modifier,
        interaction =
            Modifier.clickable(
                enabled = active,
                role = Role.Button,
                onClick = onClick,
            ),
        background = background,
        hasIcon = icon != null || loading,
        hasTrailing = false,
    ) {
        if (loading)
            LoadingSpinner(
                size = PillIconSize,
                color = colors.onSurfaceVariantSummary,
            )
        else PillIcon(icon, tint)
        PillText(text, tint)
    }
}

/**
 * 只展示的胶囊：文字可带前置图标，[trailing] 放在文字后面（文件大小、复制记号、移除键）。文字放不下时按 [overflow] 省略，尾部始终露出来。给了 [onClick]
 * 时整块可点（[onClickLabel] 是读屏念的动作）。
 */
@Composable
fun LabelPill(
    text: String,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    overflow: TextOverflow = TextOverflow.Ellipsis,
    onClick: (() -> Unit)? = null,
    onClickLabel: String? = null,
    trailing: (@Composable RowScope.() -> Unit)? = null,
) {
    PillFrame(
        modifier = modifier,
        interaction =
            if (onClick != null) Modifier.clickable(onClickLabel = onClickLabel, onClick = onClick)
            else Modifier,
        background = MiuixTheme.colorScheme.tonalFill,
        hasIcon = icon != null,
        hasTrailing = trailing != null,
    ) {
        PillIcon(icon, null)
        PillText(text, null, overflow, Modifier.weight(1f, fill = false))
        trailing?.invoke(this)
    }
}

@Composable
fun TextTag(text: String, modifier: Modifier = Modifier, mono: Boolean = false) {
    val colors = MiuixTheme.colorScheme
    Box(
        modifier =
            modifier
                .heightIn(min = TagHeight)
                .zetaSquircleSurface(colors.tonalFill, ZetaCorner.Micro)
                .padding(horizontal = 6.dp, vertical = 2.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = text,
            style =
                MiuixTheme.textStyles.footnote2.let {
                    if (mono) it.copy(fontFamily = MonoFont) else it
                },
            color = colors.onSurfaceVariantSummary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun PillFrame(
    modifier: Modifier,
    interaction: Modifier,
    background: Color,
    hasIcon: Boolean,
    hasTrailing: Boolean,
    maxWidth: Dp = PillMaxWidth,
    content: @Composable RowScope.() -> Unit,
) {
    Row(
        modifier =
            modifier
                .heightIn(min = PillHeight)
                .widthIn(min = PillHeight, max = maxWidth)
                .clip(CircleShape)
                .background(background, CircleShape)
                .then(interaction)
                .padding(
                    start = if (hasIcon) 10.dp else 12.dp,
                    end = if (hasTrailing) 8.dp else 12.dp,
                    top = 4.dp,
                    bottom = 4.dp,
                ),
        horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
        content = content,
    )
}

@Composable
private fun PillIcon(icon: ImageVector?, tint: Color?) {
    if (icon == null) return
    Icon(
        imageVector = icon,
        contentDescription = null,
        modifier = Modifier.size(PillIconSize),
        tint = tint ?: MiuixTheme.colorScheme.onSurfaceVariantSummary,
    )
}

@Composable
private fun PillText(
    text: String,
    tint: Color?,
    overflow: TextOverflow = TextOverflow.Ellipsis,
    modifier: Modifier = Modifier,
) {
    Text(
        text = text,
        style = MiuixTheme.textStyles.footnote1,
        color = tint ?: MiuixTheme.colorScheme.onBackground,
        maxLines = 1,
        overflow = overflow,
        modifier = modifier,
    )
}
