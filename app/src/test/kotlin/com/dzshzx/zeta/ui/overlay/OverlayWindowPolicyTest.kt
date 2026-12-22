package com.dzshzx.zeta.ui.overlay

import android.view.WindowManager
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 悬浮窗焦点、SideMini 手势排除区与横屏挖孔避让不变量单测（纯 JVM）。 */
class OverlayWindowPolicyTest {
    @Test
    fun resultCardFlagsEnforceNotFocusableAndStripAltFocusableIm() {
        val stripped =
            WindowManager.LayoutParams.FLAG_HARDWARE_ACCELERATED or
                WindowManager.LayoutParams.FLAG_ALT_FOCUSABLE_IM or
                WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN
        assertFalse(OverlayWindowPolicy.isResultCardNonFocusable(stripped))

        val enforced = OverlayWindowPolicy.resultCardFlags(stripped)
        assertTrue(OverlayWindowPolicy.isResultCardNonFocusable(enforced))
        assertTrue((enforced and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE) != 0)
        assertTrue((enforced and WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL) != 0)
        assertEquals(0, enforced and WindowManager.LayoutParams.FLAG_ALT_FOCUSABLE_IM)
    }

    @Test
    fun landscapeEdgePeekAvoidsDisplayCutoutOnLeftAndRight() {
        val screenW = 2656
        val width = 104
        val centerOffset = (screenW - width) / 2

        val portraitLeft = OverlayWindowPolicy.edgePeekWindowX(screenW, width, leftEdge = true)
        assertEquals(0, centerOffset + portraitLeft)
        val portraitRight = OverlayWindowPolicy.edgePeekWindowX(screenW, width, leftEdge = false)
        assertEquals(screenW, centerOffset + portraitRight + width)

        val leftWithCutout =
            OverlayWindowPolicy.edgePeekWindowX(
                screenWidth = screenW,
                width = width,
                leftEdge = true,
                cutoutLeft = 128,
                cutoutRight = 0,
            )
        assertEquals("横屏左挖孔时左耳标应避开 cutoutLeft", 128, centerOffset + leftWithCutout)

        val rightUnblocked =
            OverlayWindowPolicy.edgePeekWindowX(
                screenWidth = screenW,
                width = width,
                leftEdge = false,
                cutoutLeft = 128,
                cutoutRight = 0,
            )
        assertEquals("无挖孔的一侧仍直贴物理屏边", screenW, centerOffset + rightUnblocked + width)

        val rightWithCutout =
            OverlayWindowPolicy.edgePeekWindowX(
                screenWidth = screenW,
                width = width,
                leftEdge = false,
                cutoutLeft = 0,
                cutoutRight = 136,
            )
        assertEquals(
            "横屏右挖孔时右耳标应避开 cutoutRight",
            screenW - 136,
            centerOffset + rightWithCutout + width,
        )
    }

    @Test
    fun gestureExclusionCoversSteadySideMiniAndEdgePeekAndClearsOtherwise() {
        val maxHeight = 650
        val sideMini =
            OverlayWindowPolicy.gestureExclusionBounds(
                shown = true,
                expanded = false,
                dragging = false,
                materializing = false,
                yielded = false,
                form = OverlayGestureForm.SideMini,
                edgePeekRect = null,
                windowWidthPx = 234,
                windowHeightPx = 377,
                topBleedPx = 26,
                bottomBleedPx = 33,
                maxHeightPx = maxHeight,
            )
        assertNotNull("稳态 SideMini 必须提供系统手势排除区", sideMini)
        assertEquals(ExclusionBounds(0, 26, 234, 344), sideMini)
        assertTrue(sideMini!!.height <= maxHeight)

        val tallSideMini =
            OverlayWindowPolicy.gestureExclusionBounds(
                shown = true,
                expanded = false,
                dragging = false,
                materializing = false,
                yielded = false,
                form = OverlayGestureForm.SideMini,
                edgePeekRect = null,
                windowWidthPx = 234,
                windowHeightPx = 1200,
                topBleedPx = 26,
                bottomBleedPx = 33,
                maxHeightPx = maxHeight,
            )
        assertNotNull(tallSideMini)
        assertEquals("SideMini 排除区高度不得超过 200dp 上限", maxHeight, tallSideMini!!.height)

        // 展开、拖曳、避让、普通态必须清空排除区
        assertNull(
            OverlayWindowPolicy.gestureExclusionBounds(
                shown = true,
                expanded = true,
                dragging = false,
                materializing = false,
                yielded = false,
                form = OverlayGestureForm.SideMini,
                edgePeekRect = null,
                windowWidthPx = 234,
                windowHeightPx = 377,
                topBleedPx = 26,
                bottomBleedPx = 33,
                maxHeightPx = maxHeight,
            ),
        )
        assertNull(
            OverlayWindowPolicy.gestureExclusionBounds(
                shown = true,
                expanded = false,
                dragging = true,
                materializing = false,
                yielded = false,
                form = OverlayGestureForm.SideMini,
                edgePeekRect = null,
                windowWidthPx = 234,
                windowHeightPx = 377,
                topBleedPx = 26,
                bottomBleedPx = 33,
                maxHeightPx = maxHeight,
            ),
        )
        assertNull(
            OverlayWindowPolicy.gestureExclusionBounds(
                shown = true,
                expanded = false,
                dragging = false,
                materializing = false,
                yielded = true,
                form = OverlayGestureForm.SideMini,
                edgePeekRect = null,
                windowWidthPx = 234,
                windowHeightPx = 377,
                topBleedPx = 26,
                bottomBleedPx = 33,
                maxHeightPx = maxHeight,
            ),
        )
        assertNull(
            OverlayWindowPolicy.gestureExclusionBounds(
                shown = true,
                expanded = false,
                dragging = false,
                materializing = false,
                yielded = false,
                form = OverlayGestureForm.Normal,
                edgePeekRect = ExclusionBounds(0, 0, 60, 180),
                windowWidthPx = 800,
                windowHeightPx = 240,
                topBleedPx = 26,
                bottomBleedPx = 33,
                maxHeightPx = maxHeight,
            ),
        )
    }
}
