package com.dzshzx.zeta.ui.components

import androidx.compose.ui.text.font.FontListFontFamily
import androidx.compose.ui.text.font.FontWeight
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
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
    fun sansAndMonoExposeExpectedTtcIndicesAndWeights() {
        val sans = ZetaSansFont as FontListFontFamily
        val mono = MonoFont as FontListFontFamily
        val expectedWeights =
            listOf(
                FontWeight.Normal,
                FontWeight.Medium,
                ZetaFontWeight.Emphasis,
                FontWeight.SemiBold,
                FontWeight.Bold,
                FontWeight.ExtraBold,
                FontWeight.Black,
            )

        assertEquals(expectedWeights, sans.fonts.map { it.weight })
        assertEquals(expectedWeights, mono.fonts.map { it.weight })
        assertTrue(sans.fonts.all { (it as ZetaTtcFont).ttcIndex == 0 })
        assertTrue(mono.fonts.all { (it as ZetaTtcFont).ttcIndex == 1 })
    }
}
