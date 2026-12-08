package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

@RunWith(RobolectricTestRunner::class)
class ContinuousShapeTest {
    private val density = Density(2f)

    @Test
    fun clearGlassShapeEnablesContinuousSmoothing() {
        val shape = clearGlassShape(ZetaCorner.Sheet)
        assertEquals(1f, shape.smoothing, 1e-4f)
        assertTrue(shape.requiresContinuousMask(Size(600f, 800f), density))
    }

    @Test
    fun continuousRoundedShapeProducesGenericContinuousOutline() {
        val shape = ContinuousRoundedShape(ZetaCorner.Sheet)
        val outline = shape.createOutline(Size(600f, 800f), LayoutDirection.Ltr, density)
        assertTrue("应输出连续曲率 Generic Path 而非固定圆弧 Rounded", outline is Outline.Generic)
        val zero = ContinuousRoundedShape(0.dp)
        assertTrue(
            zero.createOutline(Size(600f, 800f), LayoutDirection.Ltr, density) is Outline.Rectangle,
        )
    }

    @Test
    fun squircleShapeHandlesAsymmetricCornersAndRtl() {
        val shape =
            SquircleShape(
                topStart = ZetaCorner.Surface,
                topEnd = ZetaCorner.Surface,
                bottomEnd = ZetaCorner.Micro,
                bottomStart = ZetaCorner.Surface,
            )
        val ltr = shape.createOutline(Size(200f, 120f), LayoutDirection.Ltr, density)
        val rtl = shape.createOutline(Size(200f, 120f), LayoutDirection.Rtl, density)
        assertTrue(ltr is Outline.Generic)
        assertTrue(rtl is Outline.Generic)
        val abs = AbsoluteSquircleShape(0.dp, ZetaCorner.Panel, ZetaCorner.Panel, 0.dp)
        assertTrue(
            abs.createOutline(Size(200f, 400f), LayoutDirection.Ltr, density) is Outline.Generic,
        )
    }
}
