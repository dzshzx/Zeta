package com.dzshzx.zeta.ui.components

import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/** 4dp 主基线网格与 2dp 半格间距表。 */
object ZetaSpacing {
    val Xxs = 2.dp
    val Xs = 4.dp
    val XsPlus = 6.dp
    val Sm = 8.dp
    val SmPlus = 10.dp
    val Md = 12.dp
    val MdPlus = 14.dp
    val Lg = 16.dp
    val Xl = 20.dp
    val Xxl = 24.dp
}

/** 描边与分割线五档收敛表（私有构造值类，编译期拒绝任意裸 Dp）。 */
@JvmInline
value class ZetaStroke private constructor(val dp: Dp) {
    companion object {
        /** 卡片、B2 纯实色浮层细描边与内分割线。 */
        val Hairline = ZetaStroke(0.5.dp)

        /** 陶瓷浮层与胶囊的 0.75dp 定向高光描边。 */
        val Rim = ZetaStroke(0.75.dp)

        /** 输入框聚焦环、编辑态与选中描边。 */
        val Focus = ZetaStroke(1.dp)

        /** 按钮高亮边框与状态环。 */
        val Emphasis = ZetaStroke(1.5.dp)

        /** Diff 左侧色条与代码行标亮竖条。 */
        val AccentBar = ZetaStroke(2.dp)
    }
}
