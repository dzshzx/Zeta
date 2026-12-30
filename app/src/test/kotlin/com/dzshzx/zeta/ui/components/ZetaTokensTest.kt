package com.dzshzx.zeta.ui.components

import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.computeBottomFadeGeometry
import com.dzshzx.zeta.ui.overlay.CapsuleLayout
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ZetaTokensTest {
    @Test
    fun spacingAndStrokeFollowMonotonicScale() {
        val spacingScale =
            listOf(
                ZetaSpacing.Xxs,
                ZetaSpacing.Xs,
                ZetaSpacing.XsPlus,
                ZetaSpacing.Sm,
                ZetaSpacing.SmPlus,
                ZetaSpacing.Md,
                ZetaSpacing.MdPlus,
                ZetaSpacing.Lg,
                ZetaSpacing.Xl,
                ZetaSpacing.Xxl,
            )
        assertTrue(spacingScale.zipWithNext().all { (a, b) -> a < b })
        assertEquals(2.dp, ZetaSpacing.Xxs)
        assertEquals(4.dp, ZetaSpacing.Xs)
        assertEquals(6.dp, ZetaSpacing.XsPlus)
        assertEquals(8.dp, ZetaSpacing.Sm)
        assertEquals(10.dp, ZetaSpacing.SmPlus)
        assertEquals(12.dp, ZetaSpacing.Md)
        assertEquals(14.dp, ZetaSpacing.MdPlus)
        assertEquals(16.dp, ZetaSpacing.Lg)
        assertEquals(20.dp, ZetaSpacing.Xl)
        assertEquals(24.dp, ZetaSpacing.Xxl)

        val strokeScale =
            listOf(
                ZetaStroke.Hairline.dp,
                ZetaStroke.Rim.dp,
                ZetaStroke.Focus.dp,
                ZetaStroke.Emphasis.dp,
                ZetaStroke.AccentBar.dp,
            )
        assertTrue(strokeScale.zipWithNext().all { (a, b) -> a < b })
        assertEquals(0.5.dp, ZetaStroke.Hairline.dp)
        assertEquals(0.75.dp, ZetaStroke.Rim.dp)
        assertEquals(1.dp, ZetaStroke.Focus.dp)
        assertEquals(1.5.dp, ZetaStroke.Emphasis.dp)
        assertEquals(2.dp, ZetaStroke.AccentBar.dp)

        val elevationScale =
            listOf(
                ZetaElevation.None.dp,
                ZetaElevation.Capsule.dp,
                ZetaElevation.Panel.dp,
                ZetaElevation.Menu.dp,
                ZetaElevation.Overlay.dp,
            )
        assertTrue(elevationScale.zipWithNext().all { (a, b) -> a < b })
        assertEquals(0.dp, ZetaElevation.None.dp)
        assertEquals(4.dp, ZetaElevation.Capsule.dp)
        assertEquals(8.dp, ZetaElevation.Panel.dp)
        assertEquals(12.dp, ZetaElevation.Menu.dp)
        assertEquals(16.dp, ZetaElevation.Overlay.dp)

        val cornerScale =
            listOf(
                ZetaCorner.Micro.dp,
                ZetaCorner.Compact.dp,
                ZetaCorner.Control.dp,
                ZetaCorner.Nested.dp,
                ZetaCorner.Card.dp,
                ZetaCorner.Surface.dp,
                ZetaCorner.Menu.dp,
                ZetaCorner.Panel.dp,
                ZetaCorner.Sheet.dp,
            )
        assertTrue(cornerScale.zipWithNext().all { (a, b) -> a < b })
        assertEquals(4.dp, ZetaCorner.Micro.dp)
        assertEquals(6.dp, ZetaCorner.Compact.dp)
        assertEquals(8.dp, ZetaCorner.Control.dp)
        assertEquals(12.dp, ZetaCorner.Nested.dp)
        assertEquals(16.dp, ZetaCorner.Card.dp)
        assertEquals(20.dp, ZetaCorner.Surface.dp)
        assertEquals(22.dp, ZetaCorner.Menu.dp)
        assertEquals(24.dp, ZetaCorner.Panel.dp)
        assertEquals(32.dp, ZetaCorner.Sheet.dp)

        assertEquals(12.sp, ZetaType.CodeCompact.fontSize)
        assertEquals(17.sp, ZetaType.CodeCompact.lineHeight)
        assertEquals(0f, ZetaType.CodeCompact.fontSize.value % 1f, 0f)
        assertEquals(0f, ZetaType.CodeCompact.lineHeight.value % 1f, 0f)
    }

    @Test
    fun alphaTiersStayBoundedAndDarkHasHigherContrast() {
        val values =
            listOf(
                ZetaAlpha.SubtleLight,
                ZetaAlpha.SubtleDark,
                ZetaAlpha.Disabled,
                ZetaAlpha.Backing,
            )
        assertTrue(values.all { it in 0f..1f })
        assertTrue(ZetaAlpha.subtle(dark = true) > ZetaAlpha.subtle(dark = false))
    }

    @Test
    fun motionInvariantsPreventEffectsOvershootAndClampFloatingBarHeight() {
        assertTrue("Effects 动效严禁过冲", ZetaMotion.EffectsStandardDamping >= 1f)
        assertTrue("EffectsFast 严禁过冲", ZetaMotion.EffectsFastDamping >= 1f)
        assertTrue(ZetaMotion.SpatialSnappyResponse < ZetaMotion.SpatialStandardResponse)

        assertEquals(0, floatingBarLayoutHeight(contentHeight = 120, progress = -0.1f))
        assertEquals(60, floatingBarLayoutHeight(contentHeight = 120, progress = 0.5f))
        assertEquals(120, floatingBarLayoutHeight(contentHeight = 120, progress = 1.04f))
    }

    @Test
    fun overlayCapsuleCornersAlignWithZetaCornerAndStayConcentric() {
        assertEquals(ZetaCorner.Nested.dp.value, CapsuleLayout.DOCKED_PIP_CORNER_DP, 0.001f)
        assertEquals(ZetaCorner.Control.dp.value, CapsuleLayout.DOCKED_PIP_INNER_CORNER_DP, 0.001f)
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
