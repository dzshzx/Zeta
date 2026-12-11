package com.dzshzx.zeta.ui.components.miuix

import android.graphics.Matrix
import android.graphics.Path
import android.graphics.RectF
import androidx.compose.ui.graphics.asAndroidPath
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.VectorGroup
import androidx.compose.ui.graphics.vector.VectorPath
import androidx.compose.ui.graphics.vector.toPath
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.ui.chat.effortGauge
import java.lang.reflect.Modifier
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** 自画图标（[ZetaIcons]）的图形边界。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [37])
class ZetaIconsTest {
    /** 规格里「图形落在 2–22 之内」：每条路径（套上所在组的旋转、缩放、平移）按描边中线算边界，不算线宽。 */
    @Test
    fun drawnIconsStayInsideTheMargin() {
        val gauges =
            listOf(3, 4, 5, 6).flatMap { steps ->
                (0..steps).flatMap { level ->
                    listOf(
                        "强度 $level/$steps" to effortGauge(level, steps),
                        "强度 $level/$steps Ultracode" to effortGauge(level, steps, ultracode = true),
                    )
                }
            }
        val icons = drawnZetaIcons() + gauges
        assertTrue("没有列出任何自画图标", icons.size > gauges.size)
        val outside = icons.flatMap { (name, icon) ->
            paths(icon.root, Matrix()).mapNotNull { path ->
                val bounds = RectF().also { path.computeBounds(it, true) }
                val inside =
                    bounds.left >= 2f - SLACK &&
                        bounds.top >= 2f - SLACK &&
                        bounds.right <= 22f + SLACK &&
                        bounds.bottom <= 22f + SLACK
                if (inside) null else "$name：$bounds"
            }
        }
        assertTrue("这些图形超出了 2–22：\n" + outside.joinToString("\n"), outside.isEmpty())
    }

    @Test
    fun gaugeHandlesSmallStepsAndCachesByLevelAndSteps() {
        assertEquals(3, ZetaIcons.gauge(level = 1, steps = 0).root.size)
        assertEquals(3, ZetaIcons.gauge(level = 0, steps = 1).root.size)
        assertSame(effortGauge(3, 3), effortGauge(3, 3))
        assertSame(effortGauge(0, 4), effortGauge(-1, 4))
        assertSame(effortGauge(4, 4), effortGauge(9, 4))
    }

    private fun paths(group: VectorGroup, parent: Matrix): List<Path> {
        val matrix =
            Matrix(parent).apply {
                preTranslate(group.translationX + group.pivotX, group.translationY + group.pivotY)
                preRotate(group.rotation)
                preScale(group.scaleX, group.scaleY)
                preTranslate(-group.pivotX, -group.pivotY)
            }
        return group.flatMap { node ->
            when (node) {
                is VectorGroup -> paths(node, matrix)
                is VectorPath ->
                    listOf(node.pathData.toPath().asAndroidPath().apply { transform(matrix) })
            }
        }
    }

    private companion object {
        /** 坐标写到小数点后两位，旋转后会有一点误差。 */
        const val SLACK = 0.05f
    }
}

/** [ZetaIcons] 里的全部自画图标（名字、图形），按反射列出：新加的图标不用登记。 */
internal fun drawnZetaIcons(): List<Pair<String, ImageVector>> =
    ZetaIcons::class
        .java
        .declaredMethods
        .filter {
            Modifier.isPublic(it.modifiers) &&
                it.parameterCount == 0 &&
                it.returnType == ImageVector::class.java &&
                it.name.startsWith("get")
        }
        .sortedBy { it.name }
        .map { it.name.removePrefix("get") to it.invoke(ZetaIcons) as ImageVector }
