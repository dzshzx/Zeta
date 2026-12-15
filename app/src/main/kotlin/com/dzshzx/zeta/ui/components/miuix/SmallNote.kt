package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.noticeIcon
import com.dzshzx.zeta.ui.components.rememberLineHeight
import com.dzshzx.zeta.ui.components.rememberSelectableTextBlock
import com.dzshzx.zeta.ui.components.selectableTextBlock
import com.dzshzx.zeta.ui.components.statusColor
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 卡片、对话框、弹层面板里的一句小号说明或报错：footnote1 字号，颜色和 Miuix 标准行的副标题一样（onSurfaceVariantSummary）。[error]
 * 时行首多一个出错图标（和 NoticeRow 同一个圆圈感叹号），字仍用说明色：状态色只放在图标上，整句红字读着刺眼。图标对着第一行的中线，
 * 折行时后面几行和第一行的字对齐（悬挂缩进）。[mono] 用等宽字体（路径）。直接放在页面底板上的说明用 [FooterHint]。边距由所在位置给 [modifier]。设置
 * [maxLines] 时超出行数的文字在末尾省略。
 */
@Composable
fun SmallNote(
    text: String,
    modifier: Modifier = Modifier,
    error: Boolean = false,
    mono: Boolean = false,
    maxLines: Int = Int.MAX_VALUE,
) {
    val style =
        if (mono) MiuixTheme.textStyles.footnote1.mono() else MiuixTheme.textStyles.footnote1
    val color = MiuixTheme.colorScheme.onSurfaceVariantSummary
    val overflow = if (maxLines < Int.MAX_VALUE) TextOverflow.Ellipsis else TextOverflow.Clip
    val selectable = rememberSelectableTextBlock()
    if (!error) {
        Text(
            text = text,
            style = style,
            color = color,
            modifier = modifier.selectableTextBlock(selectable),
            maxLines = maxLines,
            overflow = overflow,
            onTextLayout = { selectable?.onTextLayout(it) },
        )
        return
    }
    Row(modifier) {
        Box(Modifier.height(rememberLineHeight(style)), contentAlignment = Alignment.Center) {
            Icon(
                imageVector = noticeIcon(StatusTone.Error),
                contentDescription = null,
                modifier = Modifier.size(ErrorIconSize),
                tint = statusColor(StatusTone.Error),
            )
        }
        Spacer(Modifier.width(4.dp))
        Text(
            text = text,
            style = style,
            color = color,
            modifier = Modifier.selectableTextBlock(selectable),
            maxLines = maxLines,
            overflow = overflow,
            onTextLayout = { selectable?.onTextLayout(it) },
        )
    }
}

private val ErrorIconSize = 14.dp
