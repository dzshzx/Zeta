package com.dzshzx.zeta.ui.overlay

import com.dzshzx.zeta.phone.OverlayPhase
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.theme.darkColorScheme
import top.yukonga.miuix.kmp.theme.lightColorScheme

class OverlayLogicTest {
    @Test
    fun phaseSeparatesPauseFromTakeover() {
        assertEquals(
            OverlayPhase.RUNNING,
            OverlayPhase.of(finishing = false, controlling = false, paused = false),
        )
        assertEquals(
            OverlayPhase.PAUSED,
            OverlayPhase.of(finishing = false, controlling = false, paused = true),
        )
        assertEquals(
            OverlayPhase.CONTROLLING,
            OverlayPhase.of(finishing = false, controlling = true, paused = false),
        )
        assertEquals(
            OverlayPhase.CONTROLLING,
            OverlayPhase.of(finishing = false, controlling = true, paused = true),
        )
        assertEquals(
            OverlayPhase.FINISHED,
            OverlayPhase.of(finishing = true, controlling = true, paused = true),
        )
        assertTrue(OverlayPhase.PAUSED.held && OverlayPhase.CONTROLLING.held)
        assertFalse(OverlayPhase.RUNNING.held || OverlayPhase.FINISHED.held)
    }

    @Test
    fun pauseAndTakeoverReadDifferently() {
        assertEquals("已暂停", phaseLabel(OverlayPhase.PAUSED))
        assertEquals("接管中", phaseLabel(OverlayPhase.CONTROLLING))
        assertEquals("已暂停，等待继续", stageModeLabel(OverlayPhase.PAUSED))
        assertEquals("手动接管中", stageModeLabel(OverlayPhase.CONTROLLING))
        assertEquals("后台画布", stageModeLabel(OverlayPhase.RUNNING))
        for (colors in listOf(lightColorScheme(), darkColorScheme())) {
            val accents = OverlayPhase.entries.map { phaseAccent(it, colors) }
            assertEquals("四个阶段的颜色各不相同", accents.size, accents.toSet().size)
        }
    }

    @Test
    fun portraitStageKeepsEtaSize() {
        val canvas = CapsuleLayout.stageCanvas(1220f / 2656f, 817f, 40f)
        assertEquals(336f, canvas.height, 0.01f)
        assertEquals(336f * 1220f / 2656f, canvas.width, 0.01f)
        assertEquals(523f, CapsuleLayout.stageWindowHeight(canvas), 0.01f)
    }

    @Test
    fun landscapeStageFitsOnScreen() {
        val ratio = 1220f / 2656f
        val canvas = CapsuleLayout.stageCanvas(ratio, 375f, 30f)
        assertTrue(canvas.height < 336f)
        assertTrue(30f + CapsuleLayout.stageWindowHeight(canvas) <= 375f)
        assertEquals(ratio, canvas.width / canvas.height, 0.001f)
    }

    @Test
    fun landscapeAgentDisplayIsWidthBound() {
        val ratio = 2656f / 1220f
        val canvas = CapsuleLayout.stageCanvas(ratio, 817f, 40f)
        assertEquals(CapsuleLayout.STAGE_CANVAS_MAX_WIDTH_DP, canvas.width, 0.01f)
        assertEquals(ratio, canvas.width / canvas.height, 0.001f)
    }

    @Test
    fun tinyScreenKeepsMinimumCanvas() {
        val canvas = CapsuleLayout.stageCanvas(0.5f, 200f, 30f)
        assertEquals(CapsuleLayout.STAGE_CANVAS_MIN_HEIGHT_DP, canvas.height, 0.01f)
        val fallback = CapsuleLayout.stageCanvas(Float.NaN, 817f, 40f)
        assertEquals(CapsuleLayout.DEFAULT_RATIO, fallback.width / fallback.height, 0.001f)
    }

    @Test
    fun lockHidesOnlyTheRealMainScreen() {
        assertTrue(screenLocked(interactive = false, keyguardLocked = false))
        assertTrue(screenLocked(interactive = true, keyguardLocked = true))
        assertFalse(screenLocked(interactive = true, keyguardLocked = false))
        assertTrue(overlayHiddenByLock(displayId = 0, locked = true, testBuild = true))
        assertFalse(overlayHiddenByLock(displayId = 7, locked = true, testBuild = true))
        assertTrue(overlayHiddenByLock(displayId = 7, locked = true, testBuild = false))
        assertFalse(overlayHiddenByLock(displayId = 0, locked = false, testBuild = false))
    }
}
