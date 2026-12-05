package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.pane.SelectionHeader
import com.dzshzx.zeta.ui.setup.DocumentCardHeader
import com.dzshzx.zeta.ui.setup.DocumentMode
import org.junit.Assert.assertTrue
import org.junit.Test

/** 大字号和窄屏下各处文字不因固定高度或缺少省略号被裁切。 */
class LargeFontNarrowLayoutTest : ShotTest() {
    private val narrowWidth = 300.dp

    @Test
    fun earlierHistoryRowExpandsUnderLargeFont() {
        val message = "加载更早的聊天记录失败，请检查网络连接后重试"
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(density = 2f, fontScale = 2f)) {
                ZetaTheme(windowBackdrop = false) {
                    Box(Modifier.width(narrowWidth)) {
                        EarlierHistoryRow(
                            skipped = 20,
                            state = EarlierState.Failed(message, retry = true),
                            onLoad = {},
                            modifier = Modifier.testTag("earlier-row"),
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        val rowBounds = compose.onNodeWithTag("earlier-row").getBoundsInRoot()
        val textBounds = compose.onNodeWithText(Strings.chatTapToRetry(message)).getBoundsInRoot()
        assertTrue("大字号下自适应撑高超过 44dp", rowBounds.height > 44.dp)
        assertTrue("文字不被外层行裁切", textBounds.height <= rowBounds.height)
    }

    @Test
    fun selectionHeaderFitsNarrowScreenUnderLargeFont() {
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(density = 2f, fontScale = 2f)) {
                ZetaTheme(windowBackdrop = false) {
                    Box(Modifier.width(narrowWidth).testTag("sel-header")) {
                        SelectionHeader(
                            count = 0,
                            allSelected = false,
                            canSelectAll = true,
                            onToggleAll = {},
                            onExit = {},
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        val header = compose.onNodeWithTag("sel-header").getBoundsInRoot()
        val title = compose.onNodeWithText(Strings.sidebarSelectConversations()).getBoundsInRoot()
        val selectAll =
            compose.onNodeWithContentDescription(Strings.sidebarSelectAll()).getBoundsInRoot()
        assertTrue("标题在全选按钮左侧且不重叠", title.right <= selectAll.left)
        assertTrue("标题垂直完整容纳在顶栏内", title.height <= header.height)
    }

    @Test
    fun chatFindBarKeepsControlsVisibleOnNarrowLargeFont() {
        val find =
            ChatFindState().apply {
                open()
                input = "hello"
                update("hello", emptyList(), emptyMap())
            }
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(density = 2f, fontScale = 2f)) {
                ZetaTheme(windowBackdrop = false) {
                    Box(Modifier.width(narrowWidth)) {
                        ChatFindBar(
                            find = find,
                            earlierLeft = 5,
                            earlierProblem = null,
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        val countBounds = compose.onNodeWithText(Strings.chatFinding()).getBoundsInRoot()
        val closeBounds =
            compose.onNodeWithContentDescription(Strings.chatCloseFind()).getBoundsInRoot()
        assertTrue("计数文本宽度受限，不挤扁搜索框", countBounds.width <= 96.dp)
        assertTrue("关闭按钮在窄屏范围内可见", closeBounds.right <= narrowWidth + 1.dp)
    }

    @Test
    fun documentCardHeaderEllipsizesLongFileLabel() {
        val longName = "very-long-configuration-document-file-name-for-narrow-screen.md"
        compose.setContent {
            CompositionLocalProvider(
                LocalDensity provides Density(density = 2f, fontScale = 1.6f),
            ) {
                ZetaTheme(windowBackdrop = false) {
                    Box(Modifier.width(narrowWidth)) {
                        DocumentCardHeader(
                            fileLabel = longName,
                            sizeLine = "12.4 KiB / 1 MiB",
                            overLimit = false,
                            loading = false,
                            mode = DocumentMode.Preview,
                            onModeChange = {},
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        val labelBounds = compose.onNodeWithText(longName).getBoundsInRoot()
        val previewTabBounds =
            compose.onNodeWithText(Strings.setupClaudePreview()).getBoundsInRoot()
        assertTrue("文件名标签不与右侧分段标签栏重叠", labelBounds.right <= previewTabBounds.left)
    }
}
