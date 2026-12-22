package com.dzshzx.zeta.ui.components

import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.overlay.CapsuleLayout
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ZetaTokensTest {
    @Test
    fun spacingAndStrokeFollowMonotonicScale() {
        assertEquals(2.dp, ZetaSpacing.Xxs)
        assertEquals(4.dp, ZetaSpacing.Xs)
        assertEquals(8.dp, ZetaSpacing.Sm)
        assertEquals(12.dp, ZetaSpacing.Md)
        assertEquals(16.dp, ZetaSpacing.Lg)
        assertEquals(20.dp, ZetaSpacing.Xl)
        assertEquals(24.dp, ZetaSpacing.Xxl)
        assertEquals(ZetaSpacing.Lg, ZetaSpacing.ScreenGutter)

        assertTrue(ZetaStroke.Hairline < ZetaStroke.Focus)
        assertTrue(ZetaStroke.Focus < ZetaStroke.Emphasis)
        assertTrue(ZetaStroke.Emphasis < ZetaStroke.AccentBar)
        assertEquals(0.5.dp, ZetaStroke.Hairline)
        assertEquals(1.dp, ZetaStroke.Focus)
    }

    @Test
    fun alphaTiersStayBoundedAndDarkHasHigherContrast() {
        val values =
            listOf(
                ZetaAlpha.SubtleLight,
                ZetaAlpha.SubtleDark,
                ZetaAlpha.WashLight,
                ZetaAlpha.WashDark,
                ZetaAlpha.BorderLight,
                ZetaAlpha.BorderDark,
                ZetaAlpha.HandleLight,
                ZetaAlpha.HandleDark,
                ZetaAlpha.FocusRingLight,
                ZetaAlpha.FocusRingDark,
                ZetaAlpha.Disabled,
                ZetaAlpha.Secondary,
                ZetaAlpha.ScrimIdleLight,
                ZetaAlpha.ScrimIdleDark,
                ZetaAlpha.ScrimPanelLight,
                ZetaAlpha.ScrimPanelDark,
                ZetaAlpha.Backing,
            )
        assertTrue(values.all { it in 0f..1f })
        assertTrue(ZetaAlpha.border(dark = true) > ZetaAlpha.border(dark = false))
        assertTrue(ZetaAlpha.scrimIdle(dark = true) > ZetaAlpha.scrimIdle(dark = false))
        assertTrue(ZetaAlpha.scrimPanel(dark = true) > ZetaAlpha.scrimPanel(dark = false))
        assertTrue(ZetaAlpha.scrimPanel(dark = false) > ZetaAlpha.scrimIdle(dark = false))
    }

    @Test
    fun motionInvariantsPreventEffectsOvershootAndBoundPressedScale() {
        assertTrue("Effects 动效严禁过冲", ZetaMotion.EffectsStandardDamping >= 1f)
        assertTrue("EffectsFast 严禁过冲", ZetaMotion.EffectsFastDamping >= 1f)
        assertTrue("按下反馈严禁过冲", ZetaMotion.PressDownDamping >= 1f)
        assertTrue(ZetaMotion.SpatialSnappyResponse < ZetaMotion.SpatialStandardResponse)
        assertTrue(ZetaMotion.SpatialStandardResponse < ZetaMotion.SpatialSlowResponse)

        val small = pressedScale(20f)
        val medium = pressedScale(48f)
        val large = pressedScale(200f)
        assertEquals(0.85f, small, 0.0001f)
        assertTrue(medium in small..large)
        assertEquals(0.97f, large, 0.0001f)
    }

    @Test
    fun overlayCapsuleCornersAlignWithZetaCornerAndStayConcentric() {
        assertEquals(ZetaCorner.Nested.value, CapsuleLayout.DOCKED_PIP_CORNER_DP, 0.001f)
        assertEquals(ZetaCorner.Control.value, CapsuleLayout.DOCKED_PIP_INNER_CORNER_DP, 0.001f)
        assertTrue(
            "画中画内角须严格小于外角保持同心圆角",
            CapsuleLayout.DOCKED_PIP_INNER_CORNER_DP < CapsuleLayout.DOCKED_PIP_CORNER_DP,
        )
    }
}
