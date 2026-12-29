package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Text

class MiuixPageCollapseTest : ComposeUiTest() {
    @Test
    fun rendersSingleCenteredCompactTitle() {
        compose.setContent {
            ZetaTheme {
                MiuixPage(title = TITLE, onBack = {}) {
                    items(10) { i -> Text("item $i", Modifier.fillMaxWidth().height(80.dp)) }
                }
            }
        }
        compose.waitForIdle()

        val titles = compose.onAllNodesWithText(TITLE).fetchSemanticsNodes()
        assertEquals("紧凑居中顶栏应只渲染一份标题节点", 1, titles.size)
        val rootBounds = compose.onRoot().fetchSemanticsNode().boundsInRoot
        val titleBounds = titles.single().boundsInRoot
        assertEquals(
            "顶栏标题应在页面水平居中",
            rootBounds.center.x,
            titleBounds.center.x,
            2f,
        )
    }

    @Test
    fun prependingItemAtTopScrollsBackToTopWithoutDisturbingScrolledUser() {
        val state = LazyListState()
        var showBanner by mutableStateOf(false)
        var showSecondBanner by mutableStateOf(false)
        compose.setContent {
            ZetaTheme {
                MiuixPage(title = TITLE, onBack = {}, listState = state) {
                    if (showSecondBanner) {
                        item(key = "banner2") {
                            Text("第二条横幅", Modifier.fillMaxWidth().height(80.dp))
                        }
                    }
                    if (showBanner) {
                        item(key = "banner") { Text("顶部横幅", Modifier.fillMaxWidth().height(80.dp)) }
                    }
                    items(count = 30, key = { "row-$it" }) { i ->
                        Text("item $i", Modifier.fillMaxWidth().height(80.dp))
                    }
                }
            }
        }
        compose.waitForIdle()
        assertEquals(0, state.firstVisibleItemIndex)

        showBanner = true
        compose.waitForIdle()
        assertEquals(0, state.firstVisibleItemIndex)
        compose.onNodeWithText("顶部横幅").assertIsDisplayed()

        compose.runOnIdle { runBlocking { state.scrollToItem(12) } }
        compose.waitForIdle()
        showSecondBanner = true
        compose.waitForIdle()
        assertTrue(
            "滚离顶部后再插项不应跳回顶部：当前 ${state.firstVisibleItemIndex}",
            state.firstVisibleItemIndex >= 12,
        )
    }

    @Test
    fun bottomBarStaysAtBottomWithoutCollapsingContent() {
        compose.setContent {
            ZetaTheme {
                MiuixPageScaffold(
                    title = TITLE,
                    onBack = {},
                    bottomBar = {
                        Box(Modifier.fillMaxWidth().height(56.dp).testTag("bottom_bar")) {
                            Text("保存更改")
                        }
                    },
                ) { scope ->
                    Column(
                        Modifier.fillMaxSize().padding(scope.contentPadding).testTag("page_body"),
                    ) {
                        Text("正文内容")
                    }
                }
            }
        }
        compose.waitForIdle()

        val rootBounds = compose.onRoot().fetchSemanticsNode().boundsInRoot
        val bodyBounds =
            compose.onNodeWithTag("page_body").assertIsDisplayed().fetchSemanticsNode().boundsInRoot
        val barBounds =
            compose
                .onNodeWithTag("bottom_bar")
                .assertIsDisplayed()
                .fetchSemanticsNode()
                .boundsInRoot
        assertTrue(
            "内容区高度不应被底栏压扁：body=${bodyBounds.height}, root=${rootBounds.height}",
            bodyBounds.height > rootBounds.height * 0.5f,
        )
        assertTrue(
            "底栏应位于页面底部而非顶部：bar.top=${barBounds.top}, root.height=${rootBounds.height}",
            barBounds.top > rootBounds.height * 0.5f,
        )
        assertTrue(
            "底栏应位于内容区下方：bar.top=${barBounds.top}, body.top=${bodyBounds.top}",
            barBounds.top >= bodyBounds.top,
        )
    }

    @Test
    fun emptyBottomBarCollapsesToZeroHeightWithoutObstructingBody() {
        compose.setContent {
            ZetaTheme {
                MiuixPageScaffold(
                    title = TITLE,
                    onBack = {},
                    bottomBar = {},
                ) { scope ->
                    Column(
                        Modifier.fillMaxSize().padding(scope.contentPadding).testTag("page_body"),
                    ) {
                        Text("正文内容")
                    }
                }
            }
        }
        compose.waitForIdle()

        val rootBounds = compose.onRoot().fetchSemanticsNode().boundsInRoot
        val bodyBounds =
            compose.onNodeWithTag("page_body").assertIsDisplayed().fetchSemanticsNode().boundsInRoot
        assertEquals(
            "空底栏不应占用底部高度",
            rootBounds.bottom,
            bodyBounds.bottom,
            1f,
        )
    }

    @Test
    fun bottomGestureSafeViewportClipsContentAboveBottomInset() {
        val insetPx = 48
        compose.setContent {
            ZetaTheme {
                Box(Modifier.fillMaxSize().testTag("outer_root")) {
                    Box(
                        Modifier.fillMaxSize()
                            .bottomGestureSafeViewport(
                                enabled = true,
                                bottomInsetPx = { insetPx },
                            )
                            .testTag("clipped_viewport"),
                    ) {
                        Column(Modifier.fillMaxSize()) {
                            Spacer(Modifier.weight(1f))
                            Text(
                                "底部临界操作行",
                                Modifier.fillMaxWidth().height(80.dp).testTag("tail_row"),
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        val outerBounds = compose.onNodeWithTag("outer_root").fetchSemanticsNode().boundsInRoot
        val viewportBounds =
            compose.onNodeWithTag("clipped_viewport").fetchSemanticsNode().boundsInRoot
        val rowBounds = compose.onNodeWithTag("tail_row").fetchSemanticsNode().boundsInRoot
        assertEquals(
            "视口底边应精确停在底部手势安全区上方",
            outerBounds.bottom - insetPx,
            viewportBounds.bottom,
            1f,
        )
        assertTrue(
            "视口内文字节点底边不得越入底部手势条禁区：row.bottom=${rowBounds.bottom}, limit=${outerBounds.bottom - insetPx}",
            rowBounds.bottom <= outerBounds.bottom - insetPx + 0.5f,
        )
    }

    private companion object {
        const val TITLE = "Two-member numbered board notes"
    }
}
