package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.indication
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.disabledOnTonalFill
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.tintFill
import com.dzshzx.zeta.ui.components.tonalFill
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.squircle.squircleSurface
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val PillHeight = 32.dp

private val InteractivePillMinWidth = 48.dp

internal val PillMaxWidth = 240.dp

private val SelectPillMaxWidth = 160.dp

private val PillIconSize = 14.dp

private val TagHeight = 20.dp

/** 横向滚动的可取消单选组。空字符串代表未筛选，选项的标识与显示名可以不同。 */
@Composable
fun FilterPillRow(
    selected: String,
    onSelect: (String) -> Unit,
    modifier: Modifier = Modifier,
    ignoreCase: Boolean = false,
    edgePadding: Dp = 0.dp,
    spacing: Dp = 8.dp,
    content: @Composable FilterPillScope.() -> Unit,
) {
    val scrollTouchBleed = 8.dp
    Row(
        modifier =
            modifier
                .transparentHorizontalScrollTouchBleed(scrollTouchBleed)
                .selectableGroup()
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = edgePadding, vertical = scrollTouchBleed),
        horizontalArrangement = Arrangement.spacedBy(spacing),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        FilterPillScope(selected, ignoreCase, onSelect).content()
    }
}

class FilterPillScope
internal constructor(
    private val selected: String,
    private val ignoreCase: Boolean,
    private val onSelect: (String) -> Unit,
) {
    @Composable
    fun option(value: String, label: String = value) {
        val active = selected.equals(value, ignoreCase = ignoreCase)
        val clearLabel = if (active && value.isNotEmpty()) Strings.commonClear() else null
        val interactionSource = remember { MutableInteractionSource() }
        val action =
            Modifier.semantics {
                    if (clearLabel != null) onClick(label = clearLabel, action = null)
                }
                .selectable(
                    selected = active,
                    interactionSource = interactionSource,
                    indication = null,
                    role = Role.RadioButton,
                ) {
                    onSelect(if (active) "" else value)
                }
        ChoicePill(label, active, Modifier, action, interactionSource)
    }
}

/** 可独立勾选的胶囊。互斥筛选使用 [FilterPillRow]。 */
@Composable
fun SelectPill(
    text: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val interactionSource = remember { MutableInteractionSource() }
    ChoicePill(
        text,
        selected,
        modifier,
        Modifier.toggleable(
            value = selected,
            interactionSource = interactionSource,
            indication = null,
            role = Role.Checkbox,
        ) {
            onClick()
        },
        interactionSource,
    )
}

@Composable
private fun ChoicePill(
    text: String,
    selected: Boolean,
    modifier: Modifier,
    interaction: Modifier,
    interactionSource: MutableInteractionSource,
) {
    val colors = MiuixTheme.colorScheme
    val tint = if (selected) colors.onPrimary else null
    PillFrame(
        modifier = modifier,
        interaction = interaction,
        interactionSource = interactionSource,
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
    val interactionSource = remember { MutableInteractionSource() }
    PillFrame(
        modifier = modifier,
        interaction =
            if (active) {
                Modifier.clickable(
                    interactionSource = interactionSource,
                    indication = null,
                    role = Role.Button,
                    onClick = onClick,
                )
            } else {
                Modifier.disabledButton(active = false)
            },
        interactionSource = if (active) interactionSource else null,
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
    val interactionSource = if (onClick != null) remember { MutableInteractionSource() } else null
    PillFrame(
        modifier = modifier,
        interaction =
            if (onClick != null) {
                Modifier.clickable(
                    interactionSource = interactionSource,
                    indication = null,
                    role = Role.Button,
                    onClickLabel = onClickLabel,
                    onClick = onClick,
                )
            } else {
                Modifier
            },
        interactionSource = interactionSource,
        interactive = onClick != null,
        background = MiuixTheme.colorScheme.tonalFill,
        hasIcon = icon != null,
        hasTrailing = trailing != null,
        minWidth = if (onClick != null) InteractivePillMinWidth else PillHeight,
    ) {
        PillIcon(icon, null)
        PillText(text, null, overflow, Modifier.weight(1f, fill = false))
        trailing?.invoke(this)
    }
}

/** 普通行内标签，可选择等宽字体显示标识。 */
@Composable
fun TextTag(text: String, modifier: Modifier = Modifier, mono: Boolean = false) {
    val style = MiuixTheme.textStyles.footnote2
    TagLabel(text, modifier, style = if (mono) style.copy(fontFamily = MonoFont) else style)
}

/** 带状态色的短标签。无状态时保留标签字重，使用中性底色。 */
@Composable
fun StatusTag(text: String, tone: StatusTone?, modifier: Modifier = Modifier) {
    val colors = MiuixTheme.colorScheme
    TagLabel(
        text,
        modifier,
        fill =
            if (tone == null) colors.tonalFill
            else colors.tintFill(statusColor(tone), if (colors.isDark) 0.18f else 0.11f),
        ink = if (tone == null) colors.onSurfaceVariantSummary else statusTextColor(tone),
        corner = ZetaCorner.Compact,
    )
}

/** 推荐标记嵌在选项标题的行内占位里，高度受行高约束。 */
@Composable
internal fun OptionRecommendBadge(text: String) {
    val colors = MiuixTheme.colorScheme
    TagLabel(
        text,
        Modifier,
        fill = colors.onSurface.copy(alpha = if (colors.isDark) 0.14f else 0.08f),
        inline = true,
    )
}

@Composable
private fun TagLabel(
    text: String,
    modifier: Modifier,
    style: TextStyle = MiuixTheme.textStyles.footnote2.copy(fontWeight = ZetaFontWeight.Label),
    fill: Color = MiuixTheme.colorScheme.tonalFill,
    ink: Color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    corner: Dp = ZetaCorner.Micro,
    inline: Boolean = false,
) {
    Box(
        modifier =
            modifier
                .heightIn(min = if (inline) 19.dp else TagHeight)
                .squircleSurface(fill, corner)
                .padding(horizontal = 6.dp, vertical = if (inline) 0.dp else 2.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = text,
            style = style,
            color = ink,
            maxLines = if (inline) Int.MAX_VALUE else 1,
            overflow = if (inline) TextOverflow.Clip else TextOverflow.Ellipsis,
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
    interactionSource: MutableInteractionSource? = null,
    interactive: Boolean = true,
    minWidth: Dp = InteractivePillMinWidth,
    maxWidth: Dp = PillMaxWidth,
    content: @Composable RowScope.() -> Unit,
) {
    val visualPill: @Composable (Modifier) -> Unit = { pillModifier ->
        Row(
            modifier =
                pillModifier
                    .heightIn(min = PillHeight)
                    .widthIn(min = minWidth, max = maxWidth)
                    .clip(CircleShape)
                    .background(background, CircleShape)
                    .then(
                        if (interactionSource != null) {
                            Modifier.indication(interactionSource, LocalIndication.current)
                        } else {
                            Modifier
                        },
                    )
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
    if (!interactive) {
        visualPill(modifier)
        return
    }
    Box(
        modifier = modifier.transparentTouchHeight(PillHeight).then(interaction),
        contentAlignment = Alignment.Center,
    ) {
        visualPill(Modifier)
    }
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
