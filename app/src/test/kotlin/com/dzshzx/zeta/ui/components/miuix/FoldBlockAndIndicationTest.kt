package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.indication
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.PressInteraction
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.Text

class FoldBlockAndIndicationTest : ComposeUiTest() {
    @Test
    fun foldBlockCollapsedDoesNotComposeContentUntilOpened() {
        var open by mutableStateOf(false)
        var bodyCompositions = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                FoldBlock(
                    open = open,
                    header = { Text("折叠标题") },
                ) {
                    bodyCompositions++
                    Text("折叠正文")
                }
            }
        }
        compose.waitForIdle()
        assertEquals("初始折叠态不应组合正文与过渡子树", 0, bodyCompositions)
        assertEquals(0, placed("折叠正文"))

        open = true
        advanceUi(500)
        assertTrue("首次展开后应组合正文", bodyCompositions >= 1)
        compose.onNodeWithText("折叠正文").assertIsDisplayed()

        open = false
        advanceUi(600)
        assertEquals("收起动画完成后应卸载正文", 0, placed("折叠正文"))
    }

    @Test
    fun foldBlockInitiallyExpandedRemountsWithoutHiding() {
        var open by mutableStateOf(true)
        var mounted by mutableStateOf(true)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                if (mounted) {
                    FoldBlock(
                        open = open,
                        header = { Text("常开标题") },
                    ) {
                        Text("常开正文")
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("常开正文").assertIsDisplayed()

        // 模拟 LazyColumn 滚出回收后再滚回（仍处于展开态）
        mounted = false
        compose.waitForIdle()
        mounted = true
        compose.waitForIdle()
        compose.onNodeWithText("常开正文").assertIsDisplayed()
    }

    @Test
    fun squircleIndicationLazilyAllocatesPathAndClearsOnDetach() {
        val interactionSource = MutableInteractionSource()
        val indication =
            SquircleIndication(
                cornerRadius = ZetaCorner.Control.dp,
                color = Color.Black,
                pressAlpha = 0.08f,
                hoverAlpha = 0.08f,
                focusAlpha = 0.08f,
            )
        var createdNode: SquircleIndicationNode? = null
        val trackingIndication =
            object : androidx.compose.foundation.IndicationNodeFactory {
                override fun create(
                    interactionSource: androidx.compose.foundation.interaction.InteractionSource,
                ) =
                    (indication.create(interactionSource) as SquircleIndicationNode).also {
                        createdNode = it
                    }

                override fun equals(other: Any?): Boolean = this === other

                override fun hashCode(): Int = System.identityHashCode(this)
            }
        var show by mutableStateOf(true)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                if (show) {
                    Box(
                        Modifier.size(80.dp, 40.dp)
                            .indication(interactionSource, trackingIndication),
                    )
                }
            }
        }
        compose.waitForIdle()
        val node = requireNotNull(createdNode)
        assertNull("空闲态不应分配 Path", node.cachedPath)

        val press = PressInteraction.Press(Offset(10f, 10f))
        interactionSource.tryEmit(press)
        advanceUi(100)
        compose.runOnUiThread {
            val content = compose.activity.findViewById<android.view.View>(android.R.id.content)
            content.draw(android.graphics.Canvas())
        }
        assertNotNull("按压态绘制时应按需懒分配 Path", node.cachedPath)

        interactionSource.tryEmit(PressInteraction.Release(press))
        show = false
        advanceUi(50)
        assertNull("节点卸载后应释放缓存 Path", node.cachedPath)
    }

    @Test
    fun longPressMenuLazyEntriesNotEvaluatedUntilLongPressAndIgnoresEmpty() {
        var buildCount = 0
        var emptyMode by mutableStateOf(true)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        LongPressMenu(
                            entries = {
                                buildCount++
                                if (emptyMode) emptyList()
                                else listOf(MenuEntry(listOf(MenuItem("懒菜单项", onClick = {}))))
                            },
                            modifier = Modifier.align(Alignment.TopCenter).size(120.dp, 48.dp),
                        ) {
                            Box(Modifier.fillMaxSize().testTag("target"))
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        assertEquals("未长按前不应求值 entries()", 0, buildCount)

        compose.onNodeWithTag("target").performTouchInput { longClick() }
        advanceUi(500)
        assertEquals("长按时应求值 entries()", 1, buildCount)
        assertEquals("求值为空时不应弹出菜单", 0, placed("懒菜单项"))

        emptyMode = false
        compose.onNodeWithTag("target").performTouchInput { longClick() }
        advanceUi(800)
        assertEquals("再次长按应重新求值并打开", 2, buildCount)
        assertEquals("非空时应正常弹出菜单", 1, placed("懒菜单项"))
    }
}
