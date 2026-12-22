package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import kotlin.math.abs
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class MarkdownHorizontalScrollGestureTest : ComposeUiTest() {
    private var outer = 0f

    private fun show(content: String, shown: String, padded: Boolean, wrap: Boolean = false) {
        val deviceSettings = DeviceSettingsStore(Settings.of(app)).apply { setWrapLines(wrap) }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(
                    LocalSquircleEnabled provides false,
                    LocalDeviceSettings provides deviceSettings,
                ) {
                    val drag = rememberDraggableState { outer += it }
                    val host =
                        Modifier.fillMaxSize().testTag(HOST).draggable(drag, Orientation.Horizontal)
                    if (padded) {
                        Box(host) {
                            Column(Modifier.padding(16.dp)) {
                                StaticMarkdown(
                                    content,
                                    MarkdownTone.Answer,
                                    Modifier.testTag(MARKDOWN),
                                )
                            }
                        }
                    } else {
                        Box(host.padding(16.dp)) {
                            StaticMarkdown(content, MarkdownTone.Answer, Modifier.testTag(MARKDOWN))
                        }
                    }
                }
            }
        }
        awaitNodes(hasText(shown))
        advanceUi(32)
    }

    private fun swipeAcross(text: String, fromLeft: Boolean) {
        val y = compose.onNodeWithText(text).fetchSemanticsNode().boundsInRoot.center.y
        swipeAcrossAtY(y, fromLeft)
    }

    private fun swipeAcrossAtY(y: Float, fromLeft: Boolean) {
        val area = compose.onNodeWithTag(MARKDOWN).fetchSemanticsNode().boundsInRoot
        compose.onNodeWithTag(HOST).performTouchInput {
            val left = Offset(area.left + EDGE_PX, y)
            val right = Offset(area.right - EDGE_PX, y)
            if (fromLeft) swipe(left, right) else swipe(right, left)
        }
        compose.waitForIdle()
    }

    @Test
    fun narrowCodeBlockLocksHorizontalSwipeFromOuter() {
        show("```kotlin\nval x = 1\n```", "val x = 1", padded = true)
        swipeAcross("val x = 1", fromLeft = true)
        assertTrue("短代码块内横滑应锁定消费、不透传给外层抽屉：外层位移 $outer", abs(outer) < 5f)
    }

    @Test
    fun narrowTableLocksHorizontalSwipeFromOuter() {
        show("| A | B |\n| - | - |\n| 1 | 2 |", "A", padded = false)
        swipeAcross("1", fromLeft = true)
        assertTrue("短表格内横滑应锁定消费、不透传给外层抽屉：外层位移 $outer", abs(outer) < 5f)
    }

    private fun leftOf(text: String) =
        compose.onNodeWithText(text).fetchSemanticsNode().boundsInRoot.left

    @Test
    fun wideCodeBlockConsumesSwipe() {
        val line = "val longValue = \"" + "abcdefghij".repeat(12) + "\""
        show("```kotlin\n$line\n```", line, padded = true)
        val before = leftOf(line)
        swipeAcross(line, fromLeft = false)
        assertTrue("超宽代码块要自己消费左滑：外层位移 $outer", abs(outer) < 5f)
        assertTrue("代码块自己滚动了：左边缘 $before → ${leftOf(line)}", leftOf(line) < before - 40f)
        // 回滑到左边界（回零）也不应漏穿拉出外层抽屉
        swipeAcross(line, fromLeft = true)
        swipeAcross(line, fromLeft = true)
        assertTrue("超宽代码块回零右滑仍应锁定不透传：外层位移 $outer", abs(outer) < 5f)
    }

    @Test
    fun wrappedWideCodeBlockLocksHorizontalSwipeFromOuter() {
        val line = "val longValue = \"" + "abcdefghij".repeat(12) + "\""
        show("```kotlin\n$line\n```", line, padded = true, wrap = true)
        swipeAcross(line, fromLeft = true)
        assertTrue("折行代码块内横滑应锁定消费、不误拉外层抽屉（P1-07）：外层位移 $outer", abs(outer) < 5f)
    }

    @Test
    fun wideTableConsumesSwipe() {
        val columns = (1..12).map { "列$it" + "宽".repeat(6) }
        val table =
            columns.joinToString(" | ", "| ", " |\n") +
                columns.joinToString(" | ", "| ", " |\n") { "-" } +
                columns.indices.joinToString(" | ", "| ", " |\n") { "值$it" }
        show(table, columns.first(), padded = false)
        val rowY = compose.onNodeWithText("值0").fetchSemanticsNode().boundsInRoot.center.y
        val before = leftOf("值0")
        swipeAcrossAtY(rowY, fromLeft = false)
        assertTrue("超宽表格要自己消费左滑：外层位移 $outer", abs(outer) < 5f)
        assertTrue("表格自己滚动了：左边缘 $before → ${leftOf("值0")}", leftOf("值0") < before - 40f)
        // 回滑到左边界（回零）也不应漏穿拉出外层抽屉
        swipeAcrossAtY(rowY, fromLeft = true)
        swipeAcrossAtY(rowY, fromLeft = true)
        assertTrue("超宽表格回零右滑仍应锁定不透传：外层位移 $outer", abs(outer) < 5f)
    }

    @Test
    fun proseParagraphLeavesSwipeToOuter() {
        val text = "这是一段普通聊天正文，右滑应照常交给外层侧栏抽屉。"
        show(text, text, padded = true)
        swipeAcross(text, fromLeft = true)
        assertTrue("普通正文不应拦截外层右滑：外层位移 $outer", outer > 40f)
    }

    private companion object {
        const val HOST = "host"
        const val MARKDOWN = "markdown"
        const val EDGE_PX = 20f
    }
}
