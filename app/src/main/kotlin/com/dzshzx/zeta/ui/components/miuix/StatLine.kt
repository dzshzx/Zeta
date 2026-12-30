package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextOverflow
import com.dzshzx.zeta.ui.components.ZetaSpacing
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 面板里「名称加数值」的一行（用量弹窗里的各项 token、费用、每一轮、额度窗口）：footnote1 字号，名称用说明文字的灰（onSurfaceVariantSummary）
 * 靠左、太长时省略，数值用默认字色、等宽数字靠右。[valueColor] 只在数值本身要表示状态时换（额度快用完）。
 */
@Composable
fun StatLine(
    label: String,
    value: String,
    modifier: Modifier = Modifier,
    valueColor: Color = MiuixTheme.colorScheme.onBackground,
) {
    val style = MiuixTheme.textStyles.footnote1
    Row(modifier = modifier.fillMaxWidth()) {
        Text(
            text = label,
            style = style,
            color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f).alignByBaseline(),
        )
        Spacer(Modifier.width(ZetaSpacing.Md))
        Text(
            text = value,
            style = style.copy(fontFeatureSettings = "tnum"),
            color = valueColor,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.alignByBaseline(),
        )
    }
}
