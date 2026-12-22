package com.dzshzx.zeta.ui.components

/** 集中透明度阶梯表（收敛零散 alpha 常量）。 */
object ZetaAlpha {
    const val SubtleLight = 0.04f
    const val SubtleDark = 0.06f
    const val WashLight = 0.08f
    const val WashDark = 0.12f
    const val BorderLight = 0.12f
    const val BorderDark = 0.18f
    const val HandleLight = 0.24f
    const val HandleDark = 0.36f
    const val FocusRingLight = 0.30f
    const val FocusRingDark = 0.44f
    const val Disabled = 0.40f
    const val Secondary = 0.68f
    const val ScrimIdleLight = 0.06f
    const val ScrimIdleDark = 0.16f
    const val ScrimPanelLight = 0.30f
    const val ScrimPanelDark = 0.55f
    const val Backing = 0.48f

    fun subtle(dark: Boolean): Float = if (dark) SubtleDark else SubtleLight

    fun wash(dark: Boolean): Float = if (dark) WashDark else WashLight

    fun border(dark: Boolean): Float = if (dark) BorderDark else BorderLight

    fun handle(dark: Boolean): Float = if (dark) HandleDark else HandleLight

    fun focusRing(dark: Boolean): Float = if (dark) FocusRingDark else FocusRingLight

    fun scrimIdle(dark: Boolean): Float = if (dark) ScrimIdleDark else ScrimIdleLight

    fun scrimPanel(dark: Boolean): Float = if (dark) ScrimPanelDark else ScrimPanelLight
}
