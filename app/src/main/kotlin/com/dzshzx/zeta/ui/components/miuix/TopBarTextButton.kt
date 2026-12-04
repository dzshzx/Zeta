package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import top.yukonga.miuix.kmp.basic.ButtonDefaults
import top.yukonga.miuix.kmp.basic.TextButton
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 顶栏右边的文字按钮（保存、取消、清除已结束）：无底主题色文字，按下时有 Miuix 的按压反馈；不能点时字变灰。 [busy] 为真时保持原宽度，正中显示转圈并禁点，按钮不因换字而跳动。 */
@Composable
fun TopBarTextButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    busy: Boolean = false,
) {
    val colors = MiuixTheme.colorScheme
    Box(modifier = modifier, contentAlignment = Alignment.Center) {
        TextButton(
            text = text,
            onClick = onClick,
            modifier = Modifier.alpha(if (busy) 0f else 1f),
            enabled = enabled && !busy,
            cornerRadius = ButtonDefaults.MinHeight / 2,
            minWidth = 0.dp,
            insideMargin = PaddingValues(horizontal = 16.dp, vertical = 8.dp),
            textStyle = MiuixTheme.textStyles.button,
            colors =
                ButtonDefaults.textButtonColors(
                    color = Color.Transparent,
                    disabledColor = Color.Transparent,
                    textColor = colors.primary,
                ),
        )
        if (busy) LoadingSpinner(color = colors.primary)
    }
}
