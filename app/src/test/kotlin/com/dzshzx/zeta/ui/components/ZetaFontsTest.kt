package com.dzshzx.zeta.ui.components

import androidx.compose.ui.text.font.FontListFontFamily
import androidx.compose.ui.text.font.FontWeight
import org.junit.Assert.assertEquals
import org.junit.Test

class ZetaFontsTest {
    @Test
    fun semanticWeightRolesMatchContract() {
        assertEquals(400, ZetaFontWeight.Body.weight)
        assertEquals(500, ZetaFontWeight.Action.weight)
        assertEquals(500, ZetaFontWeight.Label.weight)
        assertEquals(500, ZetaFontWeight.ItemTitle.weight)
        assertEquals(600, ZetaFontWeight.Selected.weight)
        assertEquals(600, ZetaFontWeight.PageTitle.weight)
        assertEquals(600, ZetaFontWeight.DialogTitle.weight)
        assertEquals(600, ZetaFontWeight.SectionTitle.weight)
        assertEquals(600, ZetaFontWeight.Metric.weight)
        assertEquals(600, ZetaFontWeight.MarkdownHeading.weight)
        assertEquals(500, ZetaFontWeight.MarkdownLink.weight)
        assertEquals(700, ZetaFontWeight.Strong.weight)
    }

    @Test
    fun monoBundlesJetBrainsMonoRegularAndBold() {
        val mono = MonoFont as FontListFontFamily
        assertEquals(listOf(FontWeight.Normal, FontWeight.Bold), mono.fonts.map { it.weight })
    }
}
