package com.dzshzx.zeta.ui.components

import android.os.Looper
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import com.dzshzx.zeta.ui.ComposeUiTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.Shadows.shadowOf

class FloatingVisibilityTest : ComposeUiTest(motionScale = 1f) {
    @Test
    fun floatingOverlayKeepsOuterLayoutSizeEqualToContent() {
        var visible by mutableStateOf(true)
        var outerSize = IntSize.Zero
        var contentSize = IntSize.Zero

        compose.setContent {
            FloatingOverlayVisibility(
                visible = visible,
                modifier = Modifier.testTag(OverlayOuterTag).onSizeChanged { outerSize = it },
            ) {
                Box(
                    Modifier.size(36.dp).testTag(OverlayContentTag).onSizeChanged {
                        contentSize = it
                    },
                )
            }
        }
        compose.waitForIdle()

        assertTrue("可见时外层尺寸应大于零", outerSize.width > 0 && outerSize.height > 0)
        assertEquals("阴影余量不应撑大外层布局宽度", contentSize.width, outerSize.width)
        assertEquals("阴影余量不应撑大外层布局高度", contentSize.height, outerSize.height)
        val outerBounds = compose.onNodeWithTag(OverlayOuterTag).getBoundsInRoot()
        val contentBounds = compose.onNodeWithTag(OverlayContentTag).getBoundsInRoot()
        assertEquals("内容应与外层对齐", outerBounds.left.value, contentBounds.left.value, 0.5f)
        assertEquals("内容应与外层对齐", outerBounds.top.value, contentBounds.top.value, 0.5f)
        assertEquals(36f, contentBounds.width.value, 0.5f)
        assertEquals(36f, contentBounds.height.value, 0.5f)

        visible = false
        compose.waitForIdle()
        assertEquals("隐藏完成后外层应收归零占位", IntSize.Zero, outerSize)
        compose.onAllNodesWithTag(OverlayContentTag).assertCountEquals(0)
    }

    @Test
    fun floatingBarAnimatesLayoutHeightWithoutSquashingContent() {
        var visible by mutableStateOf(true)
        var outerHeightPx = -1
        var contentHeightPx = -1
        var lastLeaving = false

        compose.mainClock.autoAdvance = false
        compose.setContent {
            Column(Modifier.fillMaxWidth()) {
                FloatingBarVisibility(
                    visible = visible,
                    modifier = Modifier.onSizeChanged { outerHeightPx = it.height },
                    anchor = Alignment.Bottom,
                ) {
                    lastLeaving = leaving
                    Box(
                        Modifier.fillMaxWidth().height(40.dp).testTag(BarContentTag).onSizeChanged {
                            contentHeightPx = it.height
                        },
                    )
                }
            }
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()

        val fullHeightPx = contentHeightPx
        assertTrue("初始满高应大于零", fullHeightPx > 0)
        assertEquals("可见静止态外层高度等于内容高度", fullHeightPx, outerHeightPx)
        assertFalse("静止态不应处于退场状态", lastLeaving)

        compose.runOnIdle { visible = false }
        shadowOf(Looper.getMainLooper()).idle()
        compose.mainClock.advanceTimeByFrame()
        compose.mainClock.advanceTimeBy(65L)
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()

        assertTrue("退场中段应标记 leaving", lastLeaving)
        assertTrue(
            "退场中段外层占位高度应在 0 与满高之间平滑过渡，实测=$outerHeightPx/$fullHeightPx",
            outerHeightPx in 1 until fullHeightPx,
        )
        assertEquals("退场中段内容自身高度应保持完整不被腰斩", fullHeightPx, contentHeightPx)

        compose.mainClock.advanceTimeBy(300L)
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
        assertEquals("退场完成后外层高度应归零", 0, outerHeightPx)
        compose.onAllNodesWithTag(BarContentTag).assertCountEquals(0)
    }

    @Test
    fun floatingBarCanEnterImmediatelyWhenAnimateEnterIsFalse() {
        var visible by mutableStateOf(false)
        var outerHeightPx = -1

        compose.mainClock.autoAdvance = false
        compose.setContent {
            FloatingBarVisibility(
                visible = visible,
                modifier = Modifier.onSizeChanged { outerHeightPx = it.height },
                animateEnter = false,
            ) {
                Box(Modifier.fillMaxWidth().height(32.dp).testTag(BarContentTag))
            }
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertEquals(0, outerHeightPx)

        compose.runOnIdle { visible = true }
        shadowOf(Looper.getMainLooper()).idle()
        compose.mainClock.advanceTimeByFrame()
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
        assertTrue("禁用进场动画时首帧应直接就位", outerHeightPx > 0)
        compose.onAllNodesWithTag(BarContentTag).assertCountEquals(1)
    }

    private companion object {
        const val OverlayOuterTag = "floating-overlay-outer"
        const val OverlayContentTag = "floating-overlay-content"
        const val BarContentTag = "floating-bar-content"
    }
}
