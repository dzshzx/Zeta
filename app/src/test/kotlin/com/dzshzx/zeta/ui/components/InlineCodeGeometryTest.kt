package com.dzshzx.zeta.ui.components

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class InlineCodeGeometryTest {
    @Test
    fun capsuleVerticalSpanPacksAndUnpacksLosslessly() {
        val pairs =
            listOf(
                0f to 0f,
                -12.5f to 34.75f,
                100.125f to 164.875f,
                Float.MIN_VALUE to Float.MAX_VALUE,
            )
        for ((top, bottom) in pairs) {
            val span = CapsuleVerticalSpan(top, bottom)
            assertEquals(top.toRawBits(), span.top.toRawBits())
            assertEquals(bottom.toRawBits(), span.bottom.toRawBits())
        }
    }

    @Test
    fun normalLinesCenterSymmetricallyAcrossProfiles() {
        data class LineProfile(
            val name: String,
            val baseline: Float,
            val lineHeight: Float,
            val bodyCenterRel: Float,
            val inkTopRel: Float,
            val inkBottomRel: Float,
            val verticalPad: Float,
            val minHalfGapPx: Float,
        )

        val profiles =
            listOf(
                LineProfile(
                    name = "Answer 16sp/25sp",
                    baseline = 56f,
                    lineHeight = 75f,
                    bodyCenterRel = -16f,
                    inkTopRel = -35f,
                    inkBottomRel = 5f,
                    verticalPad = 3.3f,
                    minHalfGapPx = 1.5f,
                ),
                LineProfile(
                    name = "Thinking 14sp/22sp",
                    baseline = 49f,
                    lineHeight = 66f,
                    bodyCenterRel = -14f,
                    inkTopRel = -31f,
                    inkBottomRel = 4f,
                    verticalPad = 2.9f,
                    minHalfGapPx = 1.5f,
                ),
                LineProfile(
                    name = "Composer 15sp/24sp",
                    baseline = 53f,
                    lineHeight = 72f,
                    bodyCenterRel = -15f,
                    inkTopRel = -33f,
                    inkBottomRel = 5f,
                    verticalPad = 3.1f,
                    minHalfGapPx = 1.5f,
                ),
                LineProfile(
                    name = "Swarm 14sp/21sp",
                    baseline = 47f,
                    lineHeight = 63f,
                    bodyCenterRel = -14f,
                    inkTopRel = -31f,
                    inkBottomRel = 4f,
                    verticalPad = 2.9f,
                    minHalfGapPx = 1.5f,
                ),
            )

        for (p in profiles) {
            val desiredHalf =
                maxOf(p.bodyCenterRel - p.inkTopRel, p.inkBottomRel - p.bodyCenterRel) +
                    p.verticalPad
            val span =
                computeCapsuleVerticalBounds(
                    baseline = p.baseline,
                    lineTop = 0f,
                    lineBottom = p.lineHeight,
                    bodyCenterRel = p.bodyCenterRel,
                    inkTopRel = p.inkTopRel,
                    inkBottomRel = p.inkBottomRel,
                    verticalPad = p.verticalPad,
                    desiredHalf = desiredHalf,
                    minHalfGapPx = p.minHalfGapPx,
                )
            val expectedCenter = p.baseline + p.bodyCenterRel
            assertEquals(p.name, expectedCenter, (span.top + span.bottom) / 2f, 0.001f)
            assertEquals(p.name, desiredHalf * 2f, span.bottom - span.top, 0.001f)
            assertTrue(p.name, span.top >= p.minHalfGapPx)
            assertTrue(p.name, span.bottom <= p.lineHeight - p.minHalfGapPx)
        }
    }

    @Test
    fun tallInlineMathExpandingLineDoesNotStretchOrShiftCapsule() {
        val bodyCenterRel = -16f
        val inkTopRel = -34f
        val inkBottomRel = 6f
        val verticalPad = 3.2f
        val desiredHalf =
            maxOf(bodyCenterRel - inkTopRel, inkBottomRel - bodyCenterRel) + verticalPad
        val minHalfGapPx = 1.5f

        val normal =
            computeCapsuleVerticalBounds(
                baseline = 56f,
                lineTop = 0f,
                lineBottom = 75f,
                bodyCenterRel = bodyCenterRel,
                inkTopRel = inkTopRel,
                inkBottomRel = inkBottomRel,
                verticalPad = verticalPad,
                desiredHalf = desiredHalf,
                minHalfGapPx = minHalfGapPx,
            )
        // 同行存在高分式，行顶与行底向外双向撑开，基线也随之下移 30px
        val expanded =
            computeCapsuleVerticalBounds(
                baseline = 86f,
                lineTop = 0f,
                lineBottom = 160f,
                bodyCenterRel = bodyCenterRel,
                inkTopRel = inkTopRel,
                inkBottomRel = inkBottomRel,
                verticalPad = verticalPad,
                desiredHalf = desiredHalf,
                minHalfGapPx = minHalfGapPx,
            )

        assertEquals(normal.bottom - normal.top, expanded.bottom - expanded.top, 0.001f)
        assertEquals(30f, expanded.top - normal.top, 0.001f)
        assertEquals(30f, expanded.bottom - normal.bottom, 0.001f)
        assertEquals(
            (expanded.top + expanded.bottom) / 2f,
            86f + bodyCenterRel,
            0.001f,
        )
    }

    @Test
    fun headingLinesMaintainAtLeastOneDpNetGapWithoutTouching() {
        val density = 3f
        val minHalfGapPx = 0.5f * density // 1.5px -> 连续两行净缝至少 3px = 1dp
        val bodyPx = 16f * density
        val lineHeight = bodyPx * 1.33f
        val bodyCenterRel = -16f
        val inkTopRel = -36f
        val inkBottomRel = 7f
        val verticalPad = 3.5f
        val desiredHalf =
            maxOf(bodyCenterRel - inkTopRel, inkBottomRel - bodyCenterRel) + verticalPad

        val first =
            computeCapsuleVerticalBounds(
                baseline = lineHeight * 0.78f,
                lineTop = 0f,
                lineBottom = lineHeight,
                bodyCenterRel = bodyCenterRel,
                inkTopRel = inkTopRel,
                inkBottomRel = inkBottomRel,
                verticalPad = verticalPad,
                desiredHalf = desiredHalf,
                minHalfGapPx = minHalfGapPx,
            )
        val second =
            computeCapsuleVerticalBounds(
                baseline = lineHeight + lineHeight * 0.78f,
                lineTop = lineHeight,
                lineBottom = lineHeight * 2f,
                bodyCenterRel = bodyCenterRel,
                inkTopRel = inkTopRel,
                inkBottomRel = inkBottomRel,
                verticalPad = verticalPad,
                desiredHalf = desiredHalf,
                minHalfGapPx = minHalfGapPx,
            )

        assertTrue(
            "连续两行胶囊净缝应 >= 1dp (${2f * minHalfGapPx}px)，实际 ${second.top - first.bottom}px",
            second.top - first.bottom >= 2f * minHalfGapPx - 0.001f,
        )
    }

    @Test
    fun ultraTightLineYieldsGapInsetDownToZero() {
        val inkTopRel = -30f
        val inkBottomRel = 10f
        val lineHeight = 40f // 正好等于 inkHeight
        val bodyCenterRel = -10f
        val verticalPad = 4f
        val desiredHalf = 24f

        val span =
            computeCapsuleVerticalBounds(
                baseline = 30f,
                lineTop = 0f,
                lineBottom = lineHeight,
                bodyCenterRel = bodyCenterRel,
                inkTopRel = inkTopRel,
                inkBottomRel = inkBottomRel,
                verticalPad = verticalPad,
                desiredHalf = desiredHalf,
                minHalfGapPx = 6f,
            )

        // maxGapInset == 0f，胶囊退让到整行高，完整保住墨迹而不向内压缩
        assertEquals(0f, span.top, 0.001f)
        assertEquals(40f, span.bottom, 0.001f)
    }

    @Test
    fun asymmetricTightLineTriggersEscapeValveToProtectInkWithPadding() {
        // 模拟 Trim.Both 单侧极紧：中心靠上，对称夹紧被顶部安全界限压到 symHalf = 14.5f（bottom = 30.5f < inkBottom = 32f），
        // 逃生阀需向底部放宽到 min(desiredBottom=40f, inkBottom+pad=35f) = 35f，且始终落在 safeTop..safeBottom 内。
        val lineTop = 0f
        val lineBottom = 60f
        val baseline = 26f
        val bodyCenterRel = -10f // center = 16f
        val inkTopRel = -12f // inkTop = 14f
        val inkBottomRel = 6f // inkBottom = 32f
        val verticalPad = 3f
        val desiredHalf = 24f // desiredTop = -8f, desiredBottom = 40f
        val minHalfGapPx = 1.5f
        val safeTop = lineTop + minHalfGapPx
        val safeBottom = lineBottom - minHalfGapPx
        val desiredTop = (baseline + bodyCenterRel) - desiredHalf
        val desiredBottom = (baseline + bodyCenterRel) + desiredHalf

        val escaped =
            computeCapsuleVerticalBounds(
                baseline = baseline,
                lineTop = lineTop,
                lineBottom = lineBottom,
                bodyCenterRel = bodyCenterRel,
                inkTopRel = inkTopRel,
                inkBottomRel = inkBottomRel,
                verticalPad = verticalPad,
                desiredHalf = desiredHalf,
                minHalfGapPx = minHalfGapPx,
            )

        assertEquals(1.5f, escaped.top, 0.001f)
        assertEquals(35f, escaped.bottom, 0.001f)
        assertTrue(
            "逃生阀应保住底部墨迹+留白",
            escaped.bottom >= baseline + inkBottomRel + verticalPad - 0.001f,
        )
        assertTrue(escaped.top >= maxOf(safeTop, desiredTop) - 0.001f)
        assertTrue(escaped.bottom <= minOf(safeBottom, desiredBottom) + 0.001f)
    }

    @Test
    fun zeroHeightAndDegenerateLinesReturnFiniteClampedBounds() {
        val zero =
            computeCapsuleVerticalBounds(
                baseline = 10f,
                lineTop = 10f,
                lineBottom = 10f,
                bodyCenterRel = -12f,
                inkTopRel = -30f,
                inkBottomRel = 5f,
                verticalPad = 3f,
                desiredHalf = 21f,
                minHalfGapPx = 1.5f,
            )
        assertFalse(zero.top.isNaN())
        assertFalse(zero.bottom.isNaN())
        assertEquals(10f, zero.top, 0f)
        assertEquals(10f, zero.bottom, 0f)

        val ultraShort =
            computeCapsuleVerticalBounds(
                baseline = 10f,
                lineTop = 8f,
                lineBottom = 10f,
                bodyCenterRel = -12f,
                inkTopRel = -30f,
                inkBottomRel = 5f,
                verticalPad = 3f,
                desiredHalf = 21f,
                minHalfGapPx = 1.5f,
            )
        assertFalse(ultraShort.top.isNaN())
        assertFalse(ultraShort.bottom.isNaN())
        assertTrue(ultraShort.top in 8f..10f)
        assertTrue(ultraShort.bottom in ultraShort.top..10f)
    }
}
