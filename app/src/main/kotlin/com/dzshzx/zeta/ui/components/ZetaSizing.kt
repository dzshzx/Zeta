package com.dzshzx.zeta.ui.components

import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/** 全仓图标视觉尺寸六档收敛表（取代零散 11..28dp 碎片）。 */
object ZetaIconSize {
    val Xs = 12.dp
    val Sm = 14.dp
    val Md = 16.dp
    val Lg = 18.dp
    val Xl = 20.dp
    val Xxl = 24.dp
}

/** 全仓常见按钮与紧凑控件高度/直径收敛表（主推四档：32 / 36 / 44 / 50dp）。 */
object ZetaControlSize {
    val Compact = 28.dp
    val Sm = 32.dp
    val Md = 36.dp
    val Lg = 40.dp
    val Touch = 44.dp
    val Tall = 48.dp
    val SheetButton = 50.dp
}

/** 全端统一底部表单与结果卡拖拽把手尺寸（40×4dp 居中于 24dp 槽位）。 */
object ZetaHandleSize {
    val Width = 40.dp
    val Height = 4.dp
    val SlotHeight = 24.dp
}

/** 状态小圆点尺寸。 */
object ZetaDotSize {
    val Md = 6.dp
}

/** HyperOS 4.0 轻量半透明浮层硬件投影高度阶梯（私有构造值类，编译期拒绝任意裸 Dp）。 */
@JvmInline
value class ZetaElevation private constructor(val dp: Dp) {
    companion object {
        val None = ZetaElevation(0.dp)
        val Capsule = ZetaElevation(4.dp)
        val Panel = ZetaElevation(8.dp)
        val Menu = ZetaElevation(12.dp)
        val Overlay = ZetaElevation(16.dp)
    }
}
