package com.dzshzx.zeta.ui.overlay

import android.view.WindowManager
import com.dzshzx.zeta.phone.OverlayPhase
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class DragTargetZonesTest {
    @Test
    fun geometryCentersDualRingsAboveNavigationBar() {
        val density = 3f
        val geom =
            DragTargetZones.geometry(
                screenWidthPx = 1080,
                screenHeightPx = 2400,
                safeBottomPx = 72,
                density = density,
            )
        assertEquals(540f, (geom.pauseCenterX + geom.hideCenterX) / 2f, 0.01f)
        val centerDistanceDp = (geom.hideCenterX - geom.pauseCenterX) / density
        assertEquals(
            DragTargetZones.RING_DIAMETER_DP + DragTargetZones.RING_SPACING_DP,
            centerDistanceDp,
            0.01f,
        )
        assertEquals(geom.pauseCenterY, geom.hideCenterY, 0.01f)
        assertEquals(
            2400f -
                72f -
                (DragTargetZones.BOTTOM_OFFSET_DP +
                    DragTargetZones.LABEL_AREA_HEIGHT_DP +
                    DragTargetZones.RING_DIAMETER_DP / 2f) * density,
            geom.pauseCenterY,
            0.01f,
        )
        assertTrue(geom.exitRadiusPx > geom.enterRadiusPx)
    }

    @Test
    fun evaluateAppliesEnterExitHysteresisAndSoftMagneticPull() {
        val density = 2f
        val geom = DragTargetZones.geometry(1000, 2000, 0, density)

        // 距离左环 80dp（大于 72dp 捕获半径）：初始 NONE 不捕获
        val outside =
            DragTargetZones.evaluate(
                capsuleCenterX = geom.pauseCenterX,
                capsuleCenterY = geom.pauseCenterY - 80f * density,
                previousZone = DragTargetZone.NONE,
                geom = geom,
            )
        assertEquals(DragTargetZone.NONE, outside.activeZone)
        assertEquals(0f, outside.pullX, 0.001f)
        assertEquals(0f, outside.pullY, 0.001f)

        // 进入 60dp 内（<= 72dp）：捕获 PAUSE_TOGGLE 并施加 0.35f 软磁吸偏移
        val entered =
            DragTargetZones.evaluate(
                capsuleCenterX = geom.pauseCenterX - 20f * density,
                capsuleCenterY = geom.pauseCenterY - 40f * density,
                previousZone = DragTargetZone.NONE,
                geom = geom,
            )
        assertEquals(DragTargetZone.PAUSE_TOGGLE, entered.activeZone)
        assertEquals(20f * density * DragTargetZones.MAGNETIC_PULL_FACTOR, entered.pullX, 0.01f)
        assertEquals(40f * density * DragTargetZones.MAGNETIC_PULL_FACTOR, entered.pullY, 0.01f)

        // 回拉至 80dp（处于 72dp..88dp 迟滞带内）：保持捕获不抖动
        val heldInHysteresis =
            DragTargetZones.evaluate(
                capsuleCenterX = geom.pauseCenterX,
                capsuleCenterY = geom.pauseCenterY - 80f * density,
                previousZone = DragTargetZone.PAUSE_TOGGLE,
                geom = geom,
            )
        assertEquals(DragTargetZone.PAUSE_TOGGLE, heldInHysteresis.activeZone)

        // 拉出超过 88dp 退出半径：解除捕获
        val exited =
            DragTargetZones.evaluate(
                capsuleCenterX = geom.pauseCenterX,
                capsuleCenterY = geom.pauseCenterY - 92f * density,
                previousZone = DragTargetZone.PAUSE_TOGGLE,
                geom = geom,
            )
        assertEquals(DragTargetZone.NONE, exited.activeZone)

        // 已捕获左环时横向直移至右环捕获区且更近：直接切换为 HIDE_EDGE
        val switched =
            DragTargetZones.evaluate(
                capsuleCenterX = geom.hideCenterX + 10f * density,
                capsuleCenterY = geom.hideCenterY,
                previousZone = DragTargetZone.PAUSE_TOGGLE,
                geom = geom,
            )
        assertEquals(DragTargetZone.HIDE_EDGE, switched.activeZone)
    }

    @Test
    fun resolveDropActionProtectsPausedAndControllingTasksFromHiding() {
        assertNull(
            DragTargetZones.resolveDropAction(
                hitZone = DragTargetZone.NONE,
                phase = OverlayPhase.RUNNING,
                edgeSide = 1f,
                defaultPeekY = 0.25f,
            ),
        )

        // 运行态拖入左环 -> 暂停并落在可见 SideMini（不隐藏）
        val pauseOutcome =
            DragTargetZones.resolveDropAction(
                hitZone = DragTargetZone.PAUSE_TOGGLE,
                phase = OverlayPhase.RUNNING,
                edgeSide = 1f,
                defaultPeekY = 0.25f,
            )!!
        assertEquals(DragPauseAction.PAUSE, pauseOutcome.pauseAction)
        assertTrue(pauseOutcome.landingSpot.isSideMini)
        assertTrue(pauseOutcome.protectedHeldTask)

        // 暂停态拖入左环 -> 继续运行
        val resumeOutcome =
            DragTargetZones.resolveDropAction(
                hitZone = DragTargetZone.PAUSE_TOGGLE,
                phase = OverlayPhase.PAUSED,
                edgeSide = 0f,
                defaultPeekY = 0.25f,
            )!!
        assertEquals(DragPauseAction.RESUME, resumeOutcome.pauseAction)
        assertTrue(resumeOutcome.landingSpot.isSideMini)
        assertEquals(0f, resumeOutcome.landingSpot.x, 0.001f)

        // 接管态拖入左环 -> 交还 AI 自动执行
        val handBackOutcome =
            DragTargetZones.resolveDropAction(
                hitZone = DragTargetZone.PAUSE_TOGGLE,
                phase = OverlayPhase.CONTROLLING,
                edgeSide = 1f,
                defaultPeekY = 0.25f,
            )!!
        assertEquals(DragPauseAction.RESUME_AUTO, handBackOutcome.pauseAction)

        // 运行态拖入右环 -> 收为贴边光刃耳标 EdgePeek
        val hideRunning =
            DragTargetZones.resolveDropAction(
                hitZone = DragTargetZone.HIDE_EDGE,
                phase = OverlayPhase.RUNNING,
                edgeSide = 1f,
                defaultPeekY = 0.25f,
            )!!
        assertEquals(DragPauseAction.NONE, hideRunning.pauseAction)
        assertTrue(hideRunning.landingSpot.isEdgePeek)
        assertFalse(hideRunning.protectedHeldTask)

        // 暂停/接管态拖入右环 -> 保护任务，安全降级至可见 SideMini 绝不隐藏
        val hidePaused =
            DragTargetZones.resolveDropAction(
                hitZone = DragTargetZone.HIDE_EDGE,
                phase = OverlayPhase.PAUSED,
                edgeSide = 1f,
                defaultPeekY = 0.25f,
            )!!
        assertTrue(hidePaused.landingSpot.isSideMini)
        assertTrue(hidePaused.protectedHeldTask)

        val hideControlling =
            DragTargetZones.resolveDropAction(
                hitZone = DragTargetZone.HIDE_EDGE,
                phase = OverlayPhase.CONTROLLING,
                edgeSide = 0f,
                defaultPeekY = 0.25f,
            )!!
        assertTrue(hideControlling.landingSpot.isSideMini)
        assertTrue(hideControlling.protectedHeldTask)
    }

    @Test
    fun sideMiniWindowPlacementEliminatesRightAndLeftEdgeGestureBlindSpots() {
        // 复现模拟器 #58 实测场景：1220px@520dpi，gestures.right=97px，sideMargin=39px -> area.right=1162px
        val screenW = 1220
        val baseW = 234 // (48 + 24) * 3.25
        val areaLeft = 58
        val areaRight = 1162

        val rightPlacement =
            OverlayWindowPolicy.sideMiniWindowPlacement(
                screenWidth = screenW,
                baseWidth = baseW,
                areaLeft = areaLeft,
                areaRight = areaRight,
                leftEdge = false,
                cutoutLeft = 0,
                cutoutRight = 0,
            )
        val rightWinLeft = (screenW - rightPlacement.windowWidthPx) / 2 + rightPlacement.windowXPx
        val rightWinRight = rightWinLeft + rightPlacement.windowWidthPx
        assertEquals("右侧 SideMini 窗口外缘必须直抵物理右屏边消除 17.8dp 盲区", screenW, rightWinRight)
        assertEquals("视觉卡片左缘像素位必须完全不变", areaRight - baseW, rightWinLeft)
        assertEquals(0, rightPlacement.bleedLeftPx)
        assertEquals(58, rightPlacement.bleedRightPx)

        val leftPlacement =
            OverlayWindowPolicy.sideMiniWindowPlacement(
                screenWidth = screenW,
                baseWidth = baseW,
                areaLeft = areaLeft,
                areaRight = areaRight,
                leftEdge = true,
                cutoutLeft = 0,
                cutoutRight = 0,
            )
        val leftWinLeft = (screenW - leftPlacement.windowWidthPx) / 2 + leftPlacement.windowXPx
        assertEquals("左侧 SideMini 窗口外缘必须直抵物理左屏边 x=0", 0, leftWinLeft)
        assertEquals(
            "视觉卡片左缘加上透明边距后仍与原 areaLeft 一致",
            areaLeft,
            leftWinLeft + leftPlacement.bleedLeftPx,
        )
        assertEquals(58, leftPlacement.bleedLeftPx)
        assertEquals(0, leftPlacement.bleedRightPx)
    }

    @Test
    fun sideMiniWindowPlacementRespectsLandscapeCutoutAndExclusionUsesCardVerticalSpan() {
        val screenW = 2656
        val baseW = 234
        // 横屏右挖孔 136px，area.right = screenW - 136 = 2520，外缘严禁侵入挖孔区
        val rightCutout =
            OverlayWindowPolicy.sideMiniWindowPlacement(
                screenWidth = screenW,
                baseWidth = baseW,
                areaLeft = 58,
                areaRight = screenW - 136,
                leftEdge = false,
                cutoutLeft = 0,
                cutoutRight = 136,
            )
        val rightEdge =
            (screenW - rightCutout.windowWidthPx) / 2 +
                rightCutout.windowXPx +
                rightCutout.windowWidthPx
        assertEquals(screenW - 136, rightEdge)
        assertEquals(0, rightCutout.bleedRightPx)

        // 横屏左挖孔 128px，area.left = 180 -> 最多延到 cutoutLeft=128，绝不盖住前摄
        val leftCutout =
            OverlayWindowPolicy.sideMiniWindowPlacement(
                screenWidth = screenW,
                baseWidth = baseW,
                areaLeft = 180,
                areaRight = screenW - 58,
                leftEdge = true,
                cutoutLeft = 128,
                cutoutRight = 0,
            )
        val leftEdge = (screenW - leftCutout.windowWidthPx) / 2 + leftCutout.windowXPx
        assertEquals(128, leftEdge)
        assertEquals(52, leftCutout.bleedLeftPx)

        // 结合 sideMiniRect 上报的真实卡片竖向边界生成排除区，横向占满含透明延伸的整窗宽度
        val exclusion =
            OverlayWindowPolicy.sideMiniExclusionBounds(
                windowWidthPx = 292,
                windowHeightPx = 360,
                topBleedPx = 26,
                bottomBleedPx = 32,
                maxHeightPx = 650,
                sideMiniRect = ExclusionBounds(left = 39, top = 40, right = 195, bottom = 319),
            )
        assertNotNull(exclusion)
        assertEquals(0, exclusion!!.left)
        assertEquals(292, exclusion.right)
        assertEquals(40, exclusion.top)
        assertEquals(319, exclusion.bottom)
    }

    @Test
    fun dismissTargetWindowFlagsAndGeometryAreCompactAndNonInteractive() {
        assertEquals("ZetaDragTargets", DismissTargetOverlay.WINDOW_TITLE)
        assertTrue(
            DismissTargetOverlay.isCompactNonInteractiveFlags(DismissTargetOverlay.WINDOW_FLAGS),
        )
        assertFalse(
            DismissTargetOverlay.isCompactNonInteractiveFlags(
                WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN,
            ),
        )
        assertFalse(
            DismissTargetOverlay.isCompactNonInteractiveFlags(
                WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or
                    WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN,
            ),
        )
        val geom = DragTargetZones.geometry(1080, 2400, safeBottomPx = 72, density = 3f)
        assertEquals(768, geom.overlayWidthPx)
        assertEquals(432 + 72, geom.overlayHeightPx)
    }
}
