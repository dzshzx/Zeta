package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.layout
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val PickerRowBleed = 8.dp

/**
 * 弹层、对话框和输入框上方的列表里「点一项选它」的一行（常用指令、斜杠命令、目录浏览）：可选的行首图标 [icon]，标题 [title]，可选的说明 [subtitle]，可选的行尾
 * [trailing]（行尾放图标按钮时由调用方把按钮多出的一圈让回去）。字号和颜色同 Miuix 标准行：标题 body1、说明 body2 加成句说明的灰。行里内容的左右缘就是
 * 所在内容区的左右缘，和同一弹层里的输入框、按钮对齐；按下时超椭圆的高亮往两边各伸出 8dp，所以所在容器两边要留出比 8dp 大的内边距（对话框、输入栏面板都有）。 LazyColumn
 * 会按自己的边界裁剪，要放进可滚动的列表时用 [PickerList]。[titleColor] 给要醒目的名字（斜杠命令用主题色），[monospace] 给路径。
 */
@Composable
fun PickerRow(
    title: AnnotatedString,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    subtitle: String? = null,
    titleColor: Color = MiuixTheme.colorScheme.onBackground,
    titleMaxLines: Int = 1,
    monospace: Boolean = false,
    trailing: (@Composable () -> Unit)? = null,
) {
    val colors = MiuixTheme.colorScheme
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .bleed(PickerRowBleed)
                .clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = rememberSquircleIndication(ZetaCorner.Nested),
                    role = Role.Button,
                    onClick = onClick,
                )
                .padding(horizontal = PickerRowBleed, vertical = ZetaSpacing.SmPlus),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.SmPlus),
    ) {
        icon?.let {
            Icon(
                imageVector = it,
                contentDescription = null,
                modifier = Modifier.size(ZetaIconSize.Xl),
                tint = colors.primary,
            )
        }
        Column(Modifier.weight(1f)) {
            val titleStyle = MiuixTheme.textStyles.body1
            Text(
                text = title,
                style = if (monospace) titleStyle.copy(fontFamily = MonoFont) else titleStyle,
                color = titleColor,
                maxLines = titleMaxLines,
                overflow = TextOverflow.Ellipsis,
            )
            subtitle?.let {
                Text(
                    text = it,
                    style = MiuixTheme.textStyles.body2,
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        trailing?.invoke()
    }
}

@Composable
fun PickerRow(
    title: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    subtitle: String? = null,
    titleColor: Color = MiuixTheme.colorScheme.onBackground,
    titleMaxLines: Int = 1,
    monospace: Boolean = false,
    trailing: (@Composable () -> Unit)? = null,
) {
    PickerRow(
        title = AnnotatedString(title),
        onClick = onClick,
        modifier = modifier,
        icon = icon,
        subtitle = subtitle,
        titleColor = titleColor,
        titleMaxLines = titleMaxLines,
        monospace = monospace,
        trailing = trailing,
    )
}

@Composable
fun PickerList(
    modifier: Modifier = Modifier,
    state: LazyListState = rememberLazyListState(),
    content: LazyListScope.() -> Unit,
) {
    LazyColumn(
        modifier = modifier.bleed(PickerRowBleed),
        state = state,
        contentPadding = PaddingValues(horizontal = PickerRowBleed),
        content = content,
    )
}

private fun Modifier.bleed(amount: Dp): Modifier = layout { measurable, constraints ->
    val extra = amount.roundToPx() * 2
    val placeable =
        measurable.measure(
            constraints.copy(
                minWidth = constraints.minWidth + extra,
                maxWidth =
                    if (constraints.hasBoundedWidth) constraints.maxWidth + extra
                    else constraints.maxWidth,
            ),
        )
    val width = (placeable.width - extra).coerceIn(constraints.minWidth, constraints.maxWidth)
    layout(width, placeable.height) { placeable.place(-extra / 2, 0) }
}
