package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.ui.graphics.Path
import androidx.compose.ui.unit.dp
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test
import top.yukonga.miuix.kmp.squircle.addSquircleRect

class ContinuousShapeTest {
    @Test
    fun nativeSquirclePathProducesNonEmptyOutline() {
        val path = Path().apply { addSquircleRect(width = 600f, height = 800f, cornerRadius = 64f) }
        assertFalse("原生 Miuix addSquircleRect 应生成非空超椭圆路径", path.isEmpty)
        assertEquals(0.5.dp, SolidSurface.StrokeWidth.dp)
    }

    @Test
    fun segmentedTabCornerRadiusMatchesPanelConcentricGeometry() {
        assertEquals(8.dp, segmentedTabCornerRadius(inPanel = false, panelCorner = 20.dp))
        assertEquals(15.dp, segmentedTabCornerRadius(inPanel = true, panelCorner = 20.dp))
        assertEquals(11.dp, segmentedTabCornerRadius(inPanel = true, panelCorner = 16.dp))
        assertEquals(8.dp, segmentedTabCornerRadius(inPanel = true, panelCorner = 12.dp))
    }
}
