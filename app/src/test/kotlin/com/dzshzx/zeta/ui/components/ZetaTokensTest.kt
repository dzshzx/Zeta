package com.dzshzx.zeta.ui.components

import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.computeBottomFadeGeometry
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

    @Test
    fun expandForBleedClampsNearConstraintPackingLimitsWithoutThrowing() {
        val coupled =
            Constraints(minWidth = 8_190, maxWidth = 8_190, minHeight = 65_534, maxHeight = 65_534)
        val expandedCoupled = coupled.expandForBleed(160, 160)
        assertTrue(expandedCoupled.maxWidth >= coupled.maxWidth)
        assertTrue(expandedCoupled.maxHeight <= 65_534)

        val nearMax =
            Constraints(
                minWidth = 262_100,
                maxWidth = 262_142,
                minHeight = 0,
                maxHeight = Constraints.Infinity,
            )
        val expandedMax = nearMax.expandForBleed(200, 200)
        assertEquals(262_142, expandedMax.maxWidth)
        assertEquals(Constraints.Infinity, expandedMax.maxHeight)
    }

    @Test
    fun bottomFadeFollowsFloatingIslandAcrossImeAndEdgeCases() {
        val nav = 72f
        val span = 144f
        val islandHeight = 228f

        val closed =
            computeBottomFadeGeometry(
                totalHeight = islandHeight + nav,
                bottomInset = nav,
                navBottom = nav,
                fadeSpan = span,
            )
        assertEquals(islandHeight - span, closed.gradientTop, 0.01f)
        assertEquals(islandHeight + nav, closed.gradientBottom, 0.01f)

        // 键盘刚开始抬过导航栏（nav + 20px）与全开（900px）时，渐变带相对浮岛完全不变
        for (ime in listOf(nav + 20f, 900f)) {
            val open =
                computeBottomFadeGeometry(
                    totalHeight = islandHeight + ime,
                    bottomInset = ime,
                    navBottom = nav,
                    fadeSpan = span,
                )
            assertEquals(closed.gradientTop, open.gradientTop, 0.01f)
            assertEquals(closed.gradientBottom, open.gradientBottom, 0.01f)
        }

        // 无导航栏设备（nav = 0）时，渐变止于浮岛底缘
        val noNav =
            computeBottomFadeGeometry(
                totalHeight = islandHeight + 600f,
                bottomInset = 600f,
                navBottom = 0f,
                fadeSpan = span,
            )
        assertEquals(islandHeight - span, noNav.gradientTop, 0.01f)
        assertEquals(islandHeight, noNav.gradientBottom, 0.01f)

        // 极端小屏被压扁（bottomInset >= totalHeight）时，渐变归零、全块铺实底色
        val squished =
            computeBottomFadeGeometry(
                totalHeight = 200f,
                bottomInset = 240f,
                navBottom = nav,
                fadeSpan = span,
            )
        assertEquals(0f, squished.gradientTop, 0.01f)
        assertEquals(0f, squished.gradientBottom, 0.01f)

        // 侧栏模式（fadeSpan < 0）：键盘弹起后渐变仍锚定在底栏高度内，不被拉长到键盘底部
        val paneOpen =
            computeBottomFadeGeometry(
                totalHeight = 128f + 900f,
                bottomInset = 900f,
                navBottom = nav,
                fadeSpan = -1f,
            )
        assertEquals(0f, paneOpen.gradientTop, 0.01f)
        assertEquals(128f + nav, paneOpen.gradientBottom, 0.01f)
    }
}
