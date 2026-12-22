package com.dzshzx.zeta.ui.layout

import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.buttonBarRows
import com.dzshzx.zeta.ui.components.permanentSidePaneWidth
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AdaptiveWindowLayoutClassTest {
    @Test
    fun classifiesThreeDimensionalWindowBreakpoints() {
        val phonePortrait = resolveZetaWindowLayout(1125, 2451, Density(3f))
        assertEquals(WidthClass.Compact, phonePortrait.widthClass)
        assertEquals(HeightClass.Medium, phonePortrait.heightClass)
        assertFalse(phonePortrait.isWide)
        assertFalse(phonePortrait.isLandscapeCompact)
        assertFalse(phonePortrait.supportsPermanentSidePane)

        // 手机横屏：宽 >= 840dp 但高 < 480dp，严禁启用常驻双栏，必须进入紧凑横屏模式
        val phoneLandscape = resolveZetaWindowLayout(2550, 1125, Density(3f))
        assertEquals(WidthClass.Expanded, phoneLandscape.widthClass)
        assertEquals(HeightClass.Compact, phoneLandscape.heightClass)
        assertTrue(phoneLandscape.isLandscapeCompact)
        assertFalse(phoneLandscape.supportsPermanentSidePane)

        // 平板 / 展开折叠屏：宽 >= 840dp 且高 >= 480dp，启用常驻可折双栏
        val tablet = resolveZetaWindowLayout(2700, 1800, Density(3f))
        assertEquals(WidthClass.Expanded, tablet.widthClass)
        assertEquals(HeightClass.Medium, tablet.heightClass)
        assertTrue(tablet.isWide)
        assertFalse(tablet.isLandscapeCompact)
        assertTrue(tablet.supportsPermanentSidePane)
    }

    @Test
    fun classifiesFoldPosturesAndSnapsBookPosturePaneWidthToHinge() {
        val flat =
            classifyFoldPosture(
                isVerticalHinge = true,
                isSeparating = false,
                isHalfOpened = false,
                boundsPx = IntRect(1000, 0, 1020, 1800),
            )
        assertEquals(FoldPosture.Flat, flat)

        val book =
            classifyFoldPosture(
                isVerticalHinge = true,
                isSeparating = true,
                isHalfOpened = true,
                boundsPx = IntRect(1050, 0, 1080, 1800),
            )
        assertTrue(book is FoldPosture.BookPosture)
        val layout = resolveZetaWindowLayout(2700, 1800, Density(3f), posture = book)
        assertEquals(350.dp, permanentSidePaneWidth(layout, Density(3f)))

        val clampedLayout =
            resolveZetaWindowLayout(
                2700,
                1800,
                Density(3f),
                posture = FoldPosture.BookPosture(IntRect(1800, 0, 1820, 1800)),
            )
        assertEquals(420.dp, permanentSidePaneWidth(clampedLayout, Density(3f)))

        val tabletop =
            classifyFoldPosture(
                isVerticalHinge = false,
                isSeparating = false,
                isHalfOpened = true,
                boundsPx = IntRect(0, 900, 2200, 920),
            )
        assertTrue(tabletop is FoldPosture.TabletopPosture)
    }

    @Test
    fun buttonBarRowsWrapsPredictablyUnderLargeFontScalesWhilePreservingOrder() {
        assertEquals(listOf(listOf("A", "B", "C")), buttonBarRows(listOf("A", "B", "C"), 1.0f))
        assertEquals(
            listOf(listOf("A", "B"), listOf("C")),
            buttonBarRows(listOf("A", "B", "C"), 1.5f),
        )
        assertEquals(
            listOf(listOf("A", "B"), listOf("C", "D")),
            buttonBarRows(listOf("A", "B", "C", "D"), 1.5f),
        )
        assertEquals(
            listOf(listOf("取消"), listOf("允许")),
            buttonBarRows(listOf("取消", "允许"), 2.0f),
        )
    }
}
