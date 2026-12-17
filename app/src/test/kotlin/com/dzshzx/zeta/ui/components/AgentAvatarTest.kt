package com.dzshzx.zeta.ui.components

import androidx.compose.ui.graphics.vector.addPathNodes
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class AgentAvatarTest {
    @Test
    fun sameIdentityAsDesktop() {
        assertEquals(18, agentAvatarIndex("actor-5"))
        assertEquals(11, agentAvatarIndex("检查🪐"))
        assertEquals(12, agentAvatarIndex("agent_7ffe386d-bd62-4320-8a81-90b3cb933bb2"))
    }

    @Test
    fun bundledCatalogLoadsAndParsesAllPaths() {
        val catalog = agentAvatarCatalog
        assertEquals(24, catalog.render.viewBox)
        assertEquals(0.72f, catalog.render.strokeWidth, 0.0001f)
        assertEquals(0.74f, catalog.render.lightFillAlpha, 0.0001f)
        assertEquals(0.9f, catalog.render.darkFillAlpha, 0.0001f)
        assertEquals(0.82f, catalog.render.lightStrokeAlpha, 0.0001f)
        assertEquals(0.68f, catalog.render.darkStrokeAlpha, 0.0001f)

        assertEquals(11, catalog.colors.size)
        // 验证首个与末尾配色（ffac4d 与 c8bae2）解码无误。
        assertEquals(255f / 255f, catalog.colors.first().red, 0.001f)
        assertEquals(172f / 255f, catalog.colors.first().green, 0.001f)
        assertEquals(77f / 255f, catalog.colors.first().blue, 0.001f)
        assertEquals(200f / 255f, catalog.colors.last().red, 0.001f)
        assertEquals(186f / 255f, catalog.colors.last().green, 0.001f)
        assertEquals(226f / 255f, catalog.colors.last().blue, 0.001f)

        assertEquals(28, catalog.shapes.size)
        catalog.shapes.forEachIndexed { index, shape ->
            assertTrue("shape[$index].color 越界", shape.color in catalog.colors.indices)
            assertTrue("shape[$index].copies 应大于 0", shape.copies > 0)
            assertTrue("shape[$index].pathData 为空", shape.pathData.isNotEmpty())
            shape.pathData.forEachIndexed { pathIndex, data ->
                assertTrue(
                    "shape[$index].pathData[$pathIndex] 解析为空",
                    addPathNodes(data).isNotEmpty(),
                )
            }
        }
    }
}
