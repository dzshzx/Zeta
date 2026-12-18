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
        for (bad in listOf("", "x,y", "2,0,false", "NaN,0,false")) {
            assertEquals(CapsuleSpot.Home, CapsuleSpot.decode(bad))
        }
    }
}
