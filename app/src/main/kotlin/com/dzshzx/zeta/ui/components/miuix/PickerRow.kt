package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.MonoFont
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val PickerRowShape = SquircleShape(12.dp)

/**
 * 弹层、对话框和输入框上方的列表里「点一项选它」的一行（常用指令、斜杠命令、目录浏览）：可选的行首图标 [icon]，标题 [title]，可选的说明 [subtitle]，可选的行尾
 * [trailing]（行尾放图标按钮时由调用方把按钮多出的一圈让回去）。字号和颜色同 Miuix 标准行：标题 body1、说明 body2 加成句说明的灰。整行按下有超椭圆的高亮，左右各留
 * 8dp，高亮不伸出所在的内容区。[titleColor] 给要醒目的名字（斜杠命令用主题色），[monospace] 给路径。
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
                .clip(PickerRowShape)
                .clickable(onClick = onClick)
                .padding(horizontal = 8.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        icon?.let {
            Icon(
                imageVector = it,
                contentDescription = null,
                modifier = Modifier.size(20.dp),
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

/** 标题是一段普通文字的 [PickerRow]。 */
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
