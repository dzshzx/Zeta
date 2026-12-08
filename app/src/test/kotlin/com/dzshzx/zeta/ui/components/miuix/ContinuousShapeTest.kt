package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.graphics.asAndroidPath
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.RobolectricTests
import kotlin.math.hypot
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
class ContinuousShapeTest {
    private val density = Density(2f)

    @Test
    fun clearGlassShapeEnablesContinuousSmoothing() {
        val shape = clearGlassShape(ZetaCorner.Sheet)
        assertEquals(1f, shape.smoothing, 1e-4f)
        assertTrue(shape.requiresContinuousMask(Size(600f, 800f), density))
    }

    @Test
    fun continuousRoundedShapeProducesGenericContinuousOutline() {
        val shape = ContinuousRoundedShape(ZetaCorner.Sheet)
        val outline = shape.createOutline(Size(600f, 800f), LayoutDirection.Ltr, density)
        assertTrue("应输出连续曲率 Generic Path 而非固定圆弧 Rounded", outline is Outline.Generic)
        val zero = ContinuousRoundedShape(0.dp)
        assertTrue(
            zero.createOutline(Size(600f, 800f), LayoutDirection.Ltr, density) is Outline.Rectangle,
        )
    }

    @Test
    fun continuousRoundedShapeStaysMonotonicAboveHalfHeightRatio() {
        // 50dp 高的按钮（density=2f 时高 100px，minHalf=50px）：超过 16.35dp 后不能被半高截停冻结
        val buttonSize = Size(300f, 100f)
        val d16 = topLeftCornerDistance(16.dp, buttonSize)
        val d20 = topLeftCornerDistance(20.dp, buttonSize)
        val d22 = topLeftCornerDistance(22.dp, buttonSize)
        val d25 = topLeftCornerDistance(25.dp, buttonSize)
        assertTrue("20dp 内缩深度（$d20）应明显大于 16dp（$d16）", d20 - d16 > 2.5f)
        assertTrue("22dp 内缩深度（$d22）应大于 20dp（$d20）", d22 - d20 > 1.0f)
        assertTrue("25dp 内缩深度（$d25）应大于 22dp（$d22）", d25 - d22 > 1.5f)
        assertEquals("20dp 对角内缩应与标准同心深度 r*(√2-1) 贴合", 40f * 0.41421356f, d20, 0.8f)
    }

    @Test
    fun continuousRoundedShapeBlendedCornerStaysStrictlyConvex() {
        val outline =
            ContinuousRoundedShape(20.dp)
                .createOutline(Size(300f, 100f), LayoutDirection.Ltr, density) as Outline.Generic
        val raw = outline.path.asAndroidPath().approximate(0.05f)
        val xs = ArrayList<Float>()
        val ys = ArrayList<Float>()
        var i = 0
        while (i + 2 < raw.size) {
            val x = raw[i + 1]
            val y = raw[i + 2]
            if (xs.isEmpty() || hypot(x - xs.last(), y - ys.last()) > 0.25f) {
                xs.add(x)
                ys.add(y)
            }
            i += 3
        }
        assertTrue("路径应有足够采样点验证凸性", xs.size > 20)
        // 路径按顺时针绘制（屏幕坐标 y 向下）：任意连续三点的二维叉积应始终非负（无内凹折角）
        for (k in 1 until xs.size - 1) {
            val ax = xs[k] - xs[k - 1]
            val ay = ys[k] - ys[k - 1]
            val bx = xs[k + 1] - xs[k]
            val by = ys[k + 1] - ys[k]
            val cross = ax * by - ay * bx
            assertTrue("过渡区间曲线出现内凹折角：k=$k cross=$cross", cross >= -1e-2f)
        }
    }

    private fun topLeftCornerDistance(radius: Dp, size: Size): Float {
        val outline =
            ContinuousRoundedShape(radius).createOutline(size, LayoutDirection.Ltr, density)
                as Outline.Generic
        val pts = outline.path.asAndroidPath().approximate(0.1f)
        val limit = minOf(size.width, size.height) * 0.5f + 1f
        var best = Float.MAX_VALUE
        var i = 0
        while (i + 2 < pts.size) {
            val x = pts[i + 1]
            val y = pts[i + 2]
            if (x <= limit && y <= limit) {
                best = minOf(best, hypot(x, y))
            }
            i += 3
        }
        return best
    }

    @Test
    fun squircleShapeHandlesAsymmetricCornersAndRtl() {
        val shape =
            SquircleShape(
                topStart = ZetaCorner.Surface,
                topEnd = ZetaCorner.Surface,
                bottomEnd = ZetaCorner.Micro,
                bottomStart = ZetaCorner.Surface,
            )
        val ltr = shape.createOutline(Size(200f, 120f), LayoutDirection.Ltr, density)
        val rtl = shape.createOutline(Size(200f, 120f), LayoutDirection.Rtl, density)
        assertTrue(ltr is Outline.Generic)
        assertTrue(rtl is Outline.Generic)
        val abs = AbsoluteSquircleShape(0.dp, ZetaCorner.Panel, ZetaCorner.Panel, 0.dp)
        assertTrue(
            abs.createOutline(Size(200f, 400f), LayoutDirection.Ltr, density) is Outline.Generic,
        )
    }
}
