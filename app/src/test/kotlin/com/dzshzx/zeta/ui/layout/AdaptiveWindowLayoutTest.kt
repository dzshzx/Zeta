package com.dzshzx.zeta.ui.layout

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.width
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ConversationSidePaneScaffold
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.Config

class AdaptiveWindowLayoutTest : ComposeUiTest() {
    @Test
    @Config(qualifiers = "w960dp-h720dp-land-320dpi")
    fun tabletExpandedLayoutShowsPermanentCollapsibleDualPane() {
        var expanded by mutableStateOf(true)
        val tabletLayout =
            ZetaWindowLayout(
                widthDp = 960.dp,
                heightDp = 720.dp,
                widthClass = WidthClass.Expanded,
                heightClass = HeightClass.Medium,
            )
        compose.setContent {
            CompositionLocalProvider(LocalWindowLayout provides tabletLayout) {
                ZetaTheme {
                    ConversationSidePaneScaffold(
                        visible = expanded,
                        backHandlerEnabled = true,
                        onOpen = { expanded = true },
                        onDismiss = { expanded = false },
                        pane = { _, _, _, modifier ->
                            Box(modifier.testTag("permanent-pane")) {}
                        },
                    ) {
                        Box(Modifier.fillMaxSize().testTag("permanent-stage")) {}
                    }
                }
            }
        }
        compose.waitForIdle()

        val paneBounds = compose.onNodeWithTag("permanent-pane").getBoundsInRoot()
        val stageBounds = compose.onNodeWithTag("permanent-stage").getBoundsInRoot()
        assertTrue("常驻左栏应完整展开：width=${paneBounds.width}", paneBounds.width >= 298.dp)
        assertTrue(
            "双栏应左右并排无覆盖：paneRight=${paneBounds.right} stageLeft=${stageBounds.left}",
            paneBounds.right <= stageBounds.left + 2.dp,
        )
        assertTrue("右栏应占据剩余宽屏区域：width=${stageBounds.width}", stageBounds.width >= 600.dp)

        compose.runOnUiThread { expanded = false }
        advanceUi(500)
        compose.onAllNodesWithTag("permanent-pane").assertCountEquals(0)
        val expandedStageBounds = compose.onNodeWithTag("permanent-stage").getBoundsInRoot()
        assertTrue(
            "折叠左栏后右栏应铺满整屏：width=${expandedStageBounds.width}",
            expandedStageBounds.width >= 950.dp,
        )
    }

    @Test
    @Config(qualifiers = "w960dp-h720dp-land-320dpi")
    fun bookPostureSnapsPermanentPaneWidthToPhysicalHinge() {
        // 320dpi -> density = 2f -> hinge left 720px = 360dp
        val bookLayout =
            ZetaWindowLayout(
                widthDp = 960.dp,
                heightDp = 720.dp,
                widthClass = WidthClass.Expanded,
                heightClass = HeightClass.Medium,
                posture = FoldPosture.BookPosture(IntRect(720, 0, 740, 1440)),
            )
        compose.setContent {
            CompositionLocalProvider(LocalWindowLayout provides bookLayout) {
                ZetaTheme {
                    ConversationSidePaneScaffold(
                        visible = true,
                        backHandlerEnabled = true,
                        onOpen = {},
                        onDismiss = {},
                        pane = { _, _, _, modifier -> Box(modifier.testTag("book-pane")) {} },
                    ) {
                        Box(Modifier.fillMaxSize().testTag("book-stage")) {}
                    }
                }
            }
        }
        compose.waitForIdle()

        val paneBounds = compose.onNodeWithTag("book-pane").getBoundsInRoot()
        assertTrue(
            "BookPosture 左栏应贴齐物理铰链宽度 360dp：actual=${paneBounds.width}",
            paneBounds.width in 358.dp..362.dp,
        )
    }
}
