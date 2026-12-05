package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Text

/** 验证 [MiuixPage] 的紧凑居中顶栏与列表顶部插项时的滚动锚定行为。借截图测试的 Robolectric 环境，不出图。 */
class MiuixPageCollapseTest : ShotTest() {
    @Test
    fun rendersSingleCenteredCompactTitle() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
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
            ZetaTheme(windowBackdrop = false) {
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

        // 停在顶部时在最上方插入新项：自动滚回顶部把新项露出来
        showBanner = true
        compose.waitForIdle()
        assertEquals(0, state.firstVisibleItemIndex)
        compose.onNodeWithText("顶部横幅").assertIsDisplayed()

        // 用户已滚到下面时再在顶部插项：不强制拉回顶部
        compose.runOnIdle { runBlocking { state.scrollToItem(12) } }
        compose.waitForIdle()
        showSecondBanner = true
        compose.waitForIdle()
        assertTrue(
            "滚离顶部后再插项不应跳回顶部：当前 ${state.firstVisibleItemIndex}",
            state.firstVisibleItemIndex >= 12,
        )
    }

    private companion object {
        const val TITLE = "Two-member numbered board notes"
    }
}
