package com.dzshzx.zeta.ui.components

import androidx.compose.ui.text.font.FontFamily
import org.junit.Assert.assertEquals
import org.junit.Test

class ZetaFontsTest {
    @Test
    fun fiveTierWeightsMatchContract() {
        assertEquals(400, ZetaFontWeight.Regular.weight)
        assertEquals(500, ZetaFontWeight.Medium.weight)
        assertEquals(550, ZetaFontWeight.Emphasis.weight)
        assertEquals(600, ZetaFontWeight.SemiBold.weight)
        assertEquals(700, ZetaFontWeight.Bold.weight)
    }

    @Test
    fun monoUsesSystemMonospace() {
        assertEquals(FontFamily.Monospace, MonoFont)
    }
}
