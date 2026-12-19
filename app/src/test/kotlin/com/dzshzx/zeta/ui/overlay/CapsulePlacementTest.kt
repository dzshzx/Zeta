package com.dzshzx.zeta.ui.overlay

import com.dzshzx.zeta.phone.Box
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class CapsulePlacementTest {
    private val portrait =
        CapsulePlacement.area(
            width = 1200,
            height = 2600,
            safe = Edges(top = 100, bottom = 60),
            gestures = Edges(left = 90, right = 90),
            sideMargin = 40,
            imeTop = null,
        )

    private fun release(
        left: Int,
        top: Int,
        width: Int = 600,
        restWidth: Int = width,
        velocity: Float = 0f,
        canDock: Boolean = true,
    ) =
        CapsulePlacement.release(
            portrait,
            left,
            top,
            width,
            height = 150,
            restWidth = restWidth,
            velocity = velocity,
            snap = 70,
            canDock = canDock,
        )

    private fun left(spot: CapsuleSpot, width: Int, area: Box = portrait) =
        CapsulePlacement.start(area.left, area.right, width, spot.x)

    private fun top(spot: CapsuleSpot, height: Int, area: Box = portrait) =
        CapsulePlacement.start(area.top, area.bottom, height, spot.y)

    @Test
    fun areaKeepsClearOfBarsAndBackGesture() {
        assertEquals(Box(50, 100, 1150, 2540), portrait)
        val typing = CapsulePlacement.area(1200, 2600, Edges(top = 100), Edges(), 40, imeTop = 1500)
        assertEquals("键盘开着时到键盘上沿为止", Box(0, 100, 1200, 1500), typing)
    }

    @Test
    fun pillStaysWhereItWasDropped() {
        val spot = release(left = 300, top = 1200)
        assertFalse(spot.docked)
        assertEquals(300, left(spot, 600))
        assertEquals(1200, top(spot, 150))
    }

    @Test
    fun pushingOrFlingingToASideDocks() {
        assertEquals(CapsuleSpot(0f, 0f, docked = true), release(left = 30, top = 100))
        assertTrue(release(left = 560, top = 900).let { it.docked && it.x == 1f })
        assertFalse("离侧边还远", release(left = 400, top = 900).docked)
        assertTrue("甩过去", release(left = 400, top = 900, velocity = 2_000f).docked)
        assertFalse("展开着拖不停靠", release(left = 30, top = 900, canDock = false).docked)
    }

    @Test
    fun droppingNearTheTopCenterGoesHome() {
        assertEquals(CapsuleSpot.Home, release(left = 340, top = 130))
        assertFalse(release(left = 340, top = 400) == CapsuleSpot.Home)
    }

    @Test
    fun undockedPillOpensAroundTheFinger() {
        val spot = release(left = 550, top = 900, width = 150, restWidth = 500)
        assertEquals(550 + 150 / 2, left(spot, 500) + 500 / 2)
    }

    @Test
    fun rotationAndExpansionStayOnScreen() {
        val landscape =
            CapsulePlacement.area(2600, 1200, Edges(left = 100, top = 60), Edges(), 40, null)
        for (spot in listOf(CapsuleSpot.Home, CapsuleSpot(1f, 1f, true), CapsuleSpot(0.2f, 0.9f))) {
            for ((area, w, h) in
                listOf(
                    Triple(portrait, 900, 1600),
                    Triple(landscape, 900, 1100),
                    Triple(landscape, 600, 150),
                )) {
                val x = left(spot, w, area)
                val y = top(spot, h, area)
                assertTrue("$spot 在 $area 里放 $w×$h：$x,$y", x >= area.left && x + w <= area.right)
                assertTrue("$spot 在 $area 里放 $w×$h：$x,$y", y >= area.top && y + h <= area.bottom)
            }
        }
        assertEquals("放不下时从上沿起", portrait.top, top(CapsuleSpot(0f, 1f), 5000))
    }

    @Test
    fun savedSpotSurvivesAndBadDataGoesHome() {
        val spot = CapsuleSpot(1f, 0.375f, docked = true)
        assertEquals(spot, CapsuleSpot.decode(spot.encode()))
        val peek = CapsuleSpot.edgePeek(0f, 0.25f)
        assertTrue(peek.docked && peek.isEdgePeek && !peek.isSideMini)
        assertEquals(peek, CapsuleSpot.decode(peek.encode()))
        for (bad in listOf("", "x,y", "2,0,false", "NaN,0,false")) {
            assertEquals(CapsuleSpot.Home, CapsuleSpot.decode(bad))
        }
    }

    @Test
    fun smoothstepMorphMapsDisplacementMonotonically() {
        assertEquals(0f, CapsulePlacement.morphProgress(0f, 20f, 108f), 0.0001f)
        assertEquals(0f, CapsulePlacement.morphProgress(20f, 20f, 108f), 0.0001f)
        assertEquals(0.5f, CapsulePlacement.morphProgress(64f, 20f, 108f), 0.0001f)
        assertEquals(1f, CapsulePlacement.morphProgress(108f, 20f, 108f), 0.0001f)
        assertEquals(1f, CapsulePlacement.morphProgress(200f, 20f, 108f), 0.0001f)
        val q1 = CapsulePlacement.morphProgress(42f, 20f, 108f)
        val q3 = CapsulePlacement.morphProgress(86f, 20f, 108f)
        assertTrue("25% 处应慢启动小于 0.25：$q1", q1 > 0f && q1 < 0.25f)
        assertTrue("75% 处应缓收尾大于 0.75：$q3", q3 > 0.75f && q3 < 1f)
    }

    @Test
    fun pushingPastEdgeThresholdEntersEdgePeek() {
        val sideMini =
            CapsulePlacement.release(
                area = portrait,
                left = 20,
                top = 500,
                width = 144,
                height = 258,
                restWidth = 500,
                velocity = 0f,
                snap = 70,
                canDock = true,
                peekThreshold = 108,
            )
        assertEquals(CapsuleSpot(0f, sideMini.y, docked = true, edgePeek = false), sideMini)

        val leftPeek =
            CapsulePlacement.release(
                area = portrait,
                left = -70,
                top = 500,
                width = 144,
                height = 258,
                restWidth = 500,
                velocity = 0f,
                snap = 70,
                canDock = true,
                peekThreshold = 108,
            )
        assertTrue("继续推出左缘应进入 EdgePeek", leftPeek.isEdgePeek && leftPeek.x == 0f)

        val rightNudgePeek =
            CapsulePlacement.release(
                area = portrait,
                left = 1070,
                top = 500,
                width = 144,
                height = 258,
                restWidth = 500,
                velocity = 0f,
                snap = 70,
                canDock = true,
                peekThreshold = 108,
                alreadyDocked = true,
                dockedPeekThreshold = 60,
            )
        assertTrue(
            "已在 SideMini 时轻推右缘应进入 EdgePeek",
            rightNudgePeek.isEdgePeek && rightNudgePeek.x == 1f,
        )
        assertEquals(
            1f,
            CapsulePlacement.peekPreviewSide(
                area = portrait,
                left = 1070,
                width = 144,
                velocity = 0f,
                peekThreshold = 108,
                alreadyDocked = true,
                dockedPeekThreshold = 60,
            ),
        )
    }

    @Test(expected = IllegalArgumentException::class)
    fun undockedEdgePeekIsRejected() {
        CapsuleSpot(0.5f, 0.25f, docked = false, edgePeek = true)
    }

    @Test
    fun topFlickWithVelocityYDocksToNearestOrVelocitySide() {
        val flickRight =
            CapsulePlacement.release(
                area = portrait,
                left = 320,
                top = 120,
                width = 560,
                height = 150,
                restWidth = 560,
                velocity = 300f,
                snap = 70,
                canDock = true,
                velocityY = -1_800f,
            )
        assertTrue("顶部上甩向右应直接贴右侧停靠：$flickRight", flickRight.isSideMini && flickRight.x == 1f)

        val flickLeft =
            CapsulePlacement.release(
                area = portrait,
                left = 320,
                top = 120,
                width = 560,
                height = 150,
                restWidth = 560,
                velocity = -350f,
                snap = 70,
                canDock = true,
                velocityY = -1_800f,
            )
        assertTrue("顶部上甩向左应直接贴左侧停靠：$flickLeft", flickLeft.isSideMini && flickLeft.x == 0f)

        val slowUp =
            CapsulePlacement.release(
                area = portrait,
                left = 320,
                top = 120,
                width = 560,
                height = 150,
                restWidth = 560,
                velocity = 0f,
                snap = 70,
                canDock = true,
                velocityY = -200f,
            )
        assertEquals("轻推回顶部仍归位 Home", CapsuleSpot.Home, slowUp)
    }

    @Test
    fun cornerRadiusClampsDockedVerticalRangeAndExclusionHeightCapsAt200Dp() {
        val dockedArea =
            CapsulePlacement.area(
                width = 1220,
                height = 2656,
                safe = Edges(top = 120, bottom = 72),
                gestures = Edges(left = 68, right = 68),
                sideMargin = 36,
                imeTop = null,
                cornerRadiusPx = 190,
                docked = true,
            )
        assertEquals("侧边停靠顶部应让开 190px 屏幕大圆角", 190, dockedArea.top)
        assertEquals("侧边停靠底部应让开 190px 屏幕大圆角", 2656 - 190, dockedArea.bottom)

        val freeArea =
            CapsulePlacement.area(
                width = 1220,
                height = 2656,
                safe = Edges(top = 120, bottom = 72),
                gestures = Edges(left = 68, right = 68),
                sideMargin = 36,
                imeTop = null,
                cornerRadiusPx = 190,
                docked = false,
            )
        assertEquals("顶部正中胶囊不受大圆角纵坐标抬高影响", 120, freeArea.top)

        val maxPx = (CapsulePlacement.MAX_SIDE_EXCLUSION_DP * 3.25f).toInt()
        val (clampedTop, clampedBottom) =
            CapsulePlacement.clampExclusionHeight(top = 100, bottom = 1200, maxHeightPx = maxPx)
        assertEquals("侧边排除区高度不得超过 200dp", maxPx, clampedBottom - clampedTop)
        assertEquals("围绕原中心对称收紧", 650, (clampedTop + clampedBottom) / 2)

        val (untouchedTop, untouchedBottom) =
            CapsulePlacement.clampExclusionHeight(top = 200, bottom = 400, maxHeightPx = maxPx)
        assertEquals(200 to 400, untouchedTop to untouchedBottom)
    }
}
