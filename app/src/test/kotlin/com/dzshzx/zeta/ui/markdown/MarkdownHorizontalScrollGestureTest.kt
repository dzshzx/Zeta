package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeRight
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.miuix.MonoBlock
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled

/** 验证未溢出的代码块、表格与等宽块不拦截水平拖动，避免吞掉外层侧栏的右滑手势。 */
class MarkdownHorizontalScrollGestureTest : ShotTest() {
    @Test
    fun shortCodeBlockPassesHorizontalDragToParent() {
        var parentDelta by mutableFloatStateOf(0f)
        val doc = parseMarkdown("```kotlin\nval x = 1\n```").document
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                CompositionLocalProvider(LocalSquircleEnabled provides false) {
                    val style = rememberMarkdownStyle(MarkdownTone.Answer)
                    Box(
                        modifier =
                            Modifier.fillMaxSize()
                                .draggable(
                                    state =
                                        rememberDraggableState { delta -> parentDelta += delta },
                                    orientation = Orientation.Horizontal,
                                ),
                    ) {
                        Column(Modifier.fillMaxWidth().padding(16.dp).testTag("code-host")) {
                            MarkdownContent(document = doc, style = style)
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        compose.onNodeWithTag("code-host").performTouchInput {
            swipeRight(startX = centerLeft.x + 20f, endX = centerRight.x - 20f)
        }
        compose.waitForIdle()

        assertTrue("未溢出代码块不应吞掉外层水平右滑 (parentDelta=$parentDelta)", parentDelta > 40f)
    }

    @Test
    fun shortTableAndMonoBlockPassHorizontalDragToParent() {
        var tableParentDelta by mutableFloatStateOf(0f)
        var monoParentDelta by mutableFloatStateOf(0f)
        val doc = parseMarkdown("| A | B |\n| - | - |\n| 1 | 2 |").document
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                CompositionLocalProvider(LocalSquircleEnabled provides false) {
                    val style = rememberMarkdownStyle(MarkdownTone.Answer)
                    Column(Modifier.fillMaxSize()) {
                        Box(
                            modifier =
                                Modifier.fillMaxWidth()
                                    .draggable(
                                        state =
                                            rememberDraggableState { delta ->
                                                tableParentDelta += delta
                                            },
                                        orientation = Orientation.Horizontal,
                                    )
                                    .padding(16.dp)
                                    .testTag("table-host"),
                        ) {
                            MarkdownContent(document = doc, style = style)
                        }
                        Box(
                            modifier =
                                Modifier.fillMaxWidth()
                                    .draggable(
                                        state =
                                            rememberDraggableState { delta ->
                                                monoParentDelta += delta
                                            },
                                        orientation = Orientation.Horizontal,
                                    )
                                    .padding(16.dp)
                                    .testTag("mono-host"),
                        ) {
                            MonoBlock("echo hi")
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        compose.onNodeWithTag("table-host").performTouchInput {
            swipeRight(startX = centerLeft.x + 20f, endX = centerRight.x - 20f)
        }
        compose.onNodeWithTag("mono-host").performTouchInput {
            swipeRight(startX = centerLeft.x + 20f, endX = centerRight.x - 20f)
        }
        compose.waitForIdle()

        assertTrue(
            "未溢出表格不应吞掉外层水平右滑 (tableParentDelta=$tableParentDelta)",
            tableParentDelta > 40f,
        )
        assertTrue(
            "未溢出等宽块不应吞掉外层水平右滑 (monoParentDelta=$monoParentDelta)",
            monoParentDelta > 40f,
        )
    }

    @Test
    fun overflowingCodeBlockStillScrollsHorizontally() {
        var parentDelta by mutableFloatStateOf(0f)
        val longLine = "val longValue = \"" + "abcdefghij".repeat(12) + "\""
        val doc = parseMarkdown("```kotlin\n$longLine\n```").document
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                CompositionLocalProvider(LocalSquircleEnabled provides false) {
                    val style = rememberMarkdownStyle(MarkdownTone.Answer)
                    Box(
                        modifier =
                            Modifier.fillMaxSize()
                                .draggable(
                                    state =
                                        rememberDraggableState { delta -> parentDelta += delta },
                                    orientation = Orientation.Horizontal,
                                ),
                    ) {
                        Column(Modifier.fillMaxWidth().padding(16.dp).testTag("overflow-code")) {
                            MarkdownContent(document = doc, style = style)
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        compose.onNodeWithTag("overflow-code").performTouchInput {
            down(Offset(centerRight.x - 20f, center.y))
            moveTo(Offset(centerLeft.x + 20f, center.y))
            up()
        }
        compose.waitForIdle()

        assertTrue("溢出代码块向左滚动应由代码块自己消费 (parentDelta=$parentDelta)", parentDelta > -5f)
    }
}
