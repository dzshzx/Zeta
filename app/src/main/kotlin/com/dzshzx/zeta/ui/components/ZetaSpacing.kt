package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.ui.unit.dp

/** 严格 4dp 基线网格间距表与语义边距槽。 */
object ZetaSpacing {
    val Xxs = 2.dp
    val Xs = 4.dp
    val Sm = 8.dp
    val Md = 12.dp
    val Lg = 16.dp
    val Xl = 20.dp
    val Xxl = 24.dp

    val ScreenGutter = Lg
    val CardRowHorizontal = Lg
    val CardRowVertical = Md
    val CardRowPadding = PaddingValues(horizontal = Lg, vertical = Md)
    val PanelContentPadding = PaddingValues(horizontal = 14.dp, vertical = Md)
    val SectionGap = Md
    val ControlGap = Sm
}

/** 描边与分割线四档收敛表（取代零散 0.5..5dp 像素碎片）。 */
object ZetaStroke {
    /** 卡片、B2 纯实色浮层细描边与内分割线。 */
    val Hairline = 0.5.dp

    /** 输入框聚焦环、编辑态与选中描边。 */
    val Focus = 1.dp

    /** 按钮高亮边框与状态环。 */
    val Emphasis = 1.5.dp

    /** Diff 左侧色条与代码行标亮竖条。 */
    val AccentBar = 2.dp
}
