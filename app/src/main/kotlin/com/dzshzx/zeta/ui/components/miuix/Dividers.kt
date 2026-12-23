package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.Dp
import com.dzshzx.zeta.ui.components.ZetaStroke
import top.yukonga.miuix.kmp.basic.DividerDefaults

/**
 * 全仓统一 0.5dp 发丝横分割线封装（默认 `thickness = ZetaStroke.Hairline`，避免直接调用 Miuix 原生 `HorizontalDivider`
 * 时静默落回 0.75dp；受 `scripts/source-rules.sh` 守门）。
 */
@Composable
fun HorizontalDivider(
    modifier: Modifier = Modifier,
    thickness: Dp = ZetaStroke.Hairline,
    color: Color = DividerDefaults.DividerColor,
) {
    top.yukonga.miuix.kmp.basic.HorizontalDivider(
        modifier = modifier,
        thickness = thickness,
        color = color,
    )
}

/**
 * 全仓统一 0.5dp 发丝竖分割线封装（默认 `thickness = ZetaStroke.Hairline`，避免直接调用 Miuix 原生 `VerticalDivider` 时静默落回
 * 0.75dp；受 `scripts/source-rules.sh` 守门）。
 */
@Composable
fun VerticalDivider(
    modifier: Modifier = Modifier,
    thickness: Dp = ZetaStroke.Hairline,
    color: Color = DividerDefaults.DividerColor,
) {
    top.yukonga.miuix.kmp.basic.VerticalDivider(
        modifier = modifier,
        thickness = thickness,
        color = color,
    )
}
