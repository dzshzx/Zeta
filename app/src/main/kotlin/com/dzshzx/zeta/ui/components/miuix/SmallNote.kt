package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 卡片、对话框、弹层面板里的一句小号说明或报错：footnote1 字号，颜色和 Miuix 标准行的副标题一样（onSurfaceVariantSummary）。 [error]
 * 时用出错的文字色；[mono] 用等宽字体（路径）。直接放在页面底板上的说明用 [FooterHint]。边距由所在位置给 [modifier]。
 */
@Composable
fun SmallNote(
    text: String,
    modifier: Modifier = Modifier,
    error: Boolean = false,
    mono: Boolean = false,
) {
    Text(
        text = text,
        style =
            if (mono) MiuixTheme.textStyles.footnote1.copy(fontFamily = MonoFont)
            else MiuixTheme.textStyles.footnote1,
        color =
            if (error) statusTextColor(StatusTone.Error)
            else MiuixTheme.colorScheme.onSurfaceVariantSummary,
        modifier = modifier,
    )
}
