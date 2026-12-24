package com.dzshzx.zeta.ui.components

/** 集中透明度阶梯表（收敛零散 alpha 常量）。 */
object ZetaAlpha {
    const val SubtleLight = 0.04f
    const val SubtleDark = 0.06f
    const val Disabled = 0.40f
    const val Backing = 0.48f

    fun subtle(dark: Boolean): Float = if (dark) SubtleDark else SubtleLight
}
