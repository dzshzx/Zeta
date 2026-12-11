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
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalWrapLines
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled

/** 会横向滚动的块（代码块、表格）只在内容超宽时才自己消费横滑并在块内滚动；不超宽时横滑完整交给外层（例如侧栏的右滑打开手势）。 外层是一个横向 draggable，记下它累计收到的拖动量。 */
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class MarkdownHorizontalScrollGestureTest : ComposeUiTest() {
    private var outer = 0f

    /**
     * 画 [content]，[padded] 时 Markdown 放在带 16dp 内边距的列里，否则宿主自己带内边距。等后台解析出 [shown] 这段文字。
     *
     * [wrap] 是全局自动折行设置（应用里默认打开）：代码块折行时不会超宽，测块内横向滚动要显式关掉。
     */
    private fun show(content: String, shown: String, padded: Boolean, wrap: Boolean = false) {
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                CompositionLocalProvider(
                    LocalSquircleEnabled provides false,
                    LocalWrapLines provides wrap,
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

    /**
     * 在 [text] 那一行的高度上横滑：从 Markdown 一侧边缘内缩 20px 处按下，移到另一侧内缩 20px 处抬起。 按在 Markdown 范围里，
     * 横滑先经过里面的块，再看外层收到多少。
     */
    private fun swipeAcross(text: String, fromLeft: Boolean) {
        val y = compose.onNodeWithText(text).fetchSemanticsNode().boundsInRoot.center.y
        val area = compose.onNodeWithTag(MARKDOWN).fetchSemanticsNode().boundsInRoot
        compose.onNodeWithTag(HOST).performTouchInput {
            val left = Offset(area.left + EDGE_PX, y)
            val right = Offset(area.right - EDGE_PX, y)
            if (fromLeft) swipe(left, right) else swipe(right, left)
        }
        compose.waitForIdle()
    }

    @Test
    fun narrowCodeBlockLeavesSwipeToOuter() {
        show("```kotlin\nval x = 1\n```", "val x = 1", padded = true)
        swipeAcross("val x = 1", fromLeft = true)
        assertTrue("不超宽的代码块不该吞掉右滑：外层位移 $outer", outer > 40f)
    }

    @Test
    fun narrowTableLeavesSwipeToOuter() {
        show("| A | B |\n| - | - |\n| 1 | 2 |", "A", padded = false)
        swipeAcross("1", fromLeft = true)
        assertTrue("不超宽的表格不该吞掉右滑：外层位移 $outer", outer > 40f)
    }

    /** [text] 那个节点在根坐标里的左边缘：块内横向滚动后它往左移。 */
    private fun leftOf(text: String) =
        compose.onNodeWithText(text).fetchSemanticsNode().boundsInRoot.left

    @Test
    fun wideCodeBlockConsumesSwipe() {
        val line = "val longValue = \"" + "abcdefghij".repeat(12) + "\""
        show("```kotlin\n$line\n```", line, padded = true)
        val before = leftOf(line)
        swipeAcross(line, fromLeft = false)
        assertTrue("超宽代码块要自己消费左滑：外层位移 $outer", outer > -5f)
        assertTrue("代码块自己滚动了：左边缘 $before → ${leftOf(line)}", leftOf(line) < before - 40f)
    }

    /** 打开自动折行时，再长的代码行也折进块宽：块不超宽，横滑完整交给外层。 */
    @Test
    fun wrappedWideCodeBlockLeavesSwipeToOuter() {
        val line = "val longValue = \"" + "abcdefghij".repeat(12) + "\""
        show("```kotlin\n$line\n```", line, padded = true, wrap = true)
        swipeAcross(line, fromLeft = true)
        assertTrue("折行后的代码块不该吞掉右滑：外层位移 $outer", outer > 40f)
    }

    @Test
    fun wideTableConsumesSwipe() {
        val columns = (1..12).map { "列$it" + "宽".repeat(6) }
        val table =
            columns.joinToString(" | ", "| ", " |\n") +
                columns.joinToString(" | ", "| ", " |\n") { "-" } +
                columns.indices.joinToString(" | ", "| ", " |\n") { "值$it" }
        show(table, columns.first(), padded = false)
        val before = leftOf("值0")
        swipeAcross("值0", fromLeft = false)
        assertTrue("超宽表格要自己消费左滑：外层位移 $outer", outer > -5f)
        assertTrue("表格自己滚动了：左边缘 $before → ${leftOf("值0")}", leftOf("值0") < before - 40f)
    }

    private companion object {
        const val HOST = "host"
        const val MARKDOWN = "markdown"
        const val EDGE_PX = 20f
    }
}
