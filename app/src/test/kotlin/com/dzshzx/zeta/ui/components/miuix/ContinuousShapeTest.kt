package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ContinuousShapeTest {
    private val density = Density(2f)

    @Test
    fun clearGlassShapeUsesHardwareCircularCorners() {
        val shape = clearGlassShape(ZetaCorner.Sheet)
        assertEquals(0f, shape.smoothing, 1e-4f)
        assertFalse(shape.requiresContinuousMask(Size(600f, 800f), density))
        assertEquals(0f, CapsuleGlassShape.smoothing, 1e-4f)
        assertTrue(
            shape.createOutline(Size(600f, 800f), LayoutDirection.Ltr, density) is Outline.Rounded,
        )
    }

    @Test
    fun squircleShapeProducesHardwareRoundedOutlineAndClampsOversizedRadii() {
        val shape = SquircleShape(ZetaCorner.Sheet)
        val outline = shape.createOutline(Size(600f, 800f), LayoutDirection.Ltr, density)
        assertTrue("应输出硬件解析 Outline.Rounded 以避免软件路径掩码纹理上传", outline is Outline.Rounded)
        val rr = (outline as Outline.Rounded).roundRect
        assertEquals(64f, rr.topLeftCornerRadius.x, 1e-3f)
        assertEquals(64f, rr.bottomRightCornerRadius.y, 1e-3f)

        val zero = SquircleShape(0.dp)
        assertTrue(
            zero.createOutline(Size(600f, 800f), LayoutDirection.Ltr, density) is Outline.Rectangle,
        )

        val clamped =
            SquircleShape(60.dp).createOutline(Size(100f, 80f), LayoutDirection.Ltr, density)
                as Outline.Rounded
        assertEquals(40f, clamped.roundRect.topLeftCornerRadius.x, 1e-3f)
        assertEquals(40f, clamped.roundRect.bottomRightCornerRadius.y, 1e-3f)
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
        val ltr =
            shape.createOutline(Size(200f, 120f), LayoutDirection.Ltr, density) as Outline.Rounded
        val rtl =
            shape.createOutline(Size(200f, 120f), LayoutDirection.Rtl, density) as Outline.Rounded
        assertEquals(40f, ltr.roundRect.bottomLeftCornerRadius.x, 1e-3f)
        assertEquals(8f, ltr.roundRect.bottomRightCornerRadius.x, 1e-3f)
        assertEquals(8f, rtl.roundRect.bottomLeftCornerRadius.x, 1e-3f)
        assertEquals(40f, rtl.roundRect.bottomRightCornerRadius.x, 1e-3f)

        val abs = AbsoluteSquircleShape(0.dp, ZetaCorner.Panel, ZetaCorner.Panel, 0.dp)
        val absLtr =
            abs.createOutline(Size(200f, 400f), LayoutDirection.Ltr, density) as Outline.Rounded
        val absRtl =
            abs.createOutline(Size(200f, 400f), LayoutDirection.Rtl, density) as Outline.Rounded
        assertEquals(0f, absLtr.roundRect.topLeftCornerRadius.x, 1e-3f)
        assertEquals(48f, absLtr.roundRect.topRightCornerRadius.x, 1e-3f)
        assertEquals(0f, absRtl.roundRect.topLeftCornerRadius.x, 1e-3f)
        assertEquals(48f, absRtl.roundRect.topRightCornerRadius.x, 1e-3f)
    }

    @Test
    fun segmentedTabCornerRadiusMatchesPanelConcentricGeometry() {
        assertEquals(8.dp, segmentedTabCornerRadius(onGlassPanel = false, panelCorner = 20.dp))
        assertEquals(15.dp, segmentedTabCornerRadius(onGlassPanel = true, panelCorner = 20.dp))
        assertEquals(11.dp, segmentedTabCornerRadius(onGlassPanel = true, panelCorner = 16.dp))
        assertEquals(8.dp, segmentedTabCornerRadius(onGlassPanel = true, panelCorner = 12.dp))
    }
}
