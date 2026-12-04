package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Text

/**
 * 列表被程序滚动（swarm 看板打开消息板时滚到最新、点 #序号定位）后，[MiuixPage] 的大标题要折叠，不能留在原处压住列表。 借截图测试的 Robolectric
 * 环境，不出图；手动滑动时的折叠由 Miuix 的顶栏自己管，这里不验。
 */
class MiuixPageCollapseTest : ShotTest() {
    @Test
    fun programmaticScrollCollapsesLargeTitle() {
        val state = LazyListState()
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                MiuixPage(title = TITLE, onBack = {}, listState = state) {
                    items(60) { i -> Text("item $i", Modifier.fillMaxWidth().height(80.dp)) }
                }
            }
        }
        compose.waitForIdle()
        val expanded = largeTitle()

        compose.runOnIdle { runBlocking { state.scrollToItem(40) } }
        compose.waitForIdle()

        val collapsed = largeTitle()
        assertTrue(
            "程序滚动后大标题没有折叠：展开时 $expanded，滚动后 $collapsed",
            collapsed.bottom <= expanded.top,
        )
    }

    @Test
    fun switchingToListAtTopExpandsLargeTitle() {
        val scrolledList = LazyListState()
        val topList = LazyListState()
        var shown by mutableStateOf(scrolledList)
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                MiuixPage(title = TITLE, onBack = {}, listState = shown) {
                    items(60) { i -> Text("item $i", Modifier.fillMaxWidth().height(80.dp)) }
                }
            }
        }
        compose.waitForIdle()
        val expanded = largeTitle()
        compose.runOnIdle { runBlocking { scrolledList.scrollToItem(40) } }
        compose.waitForIdle()

        // 像 swarm 看板从滚到底的消息板切回停在顶部的概览
        shown = topList
        compose.waitForIdle()

        assertEquals(expanded, largeTitle())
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
        val expanded = largeTitle()

        // 停在顶部时在最上方插入新项：自动滚回顶部把新项露出来，且大标题保持展开不被瞬态误折叠
        showBanner = true
        compose.waitForIdle()
        assertEquals(0, state.firstVisibleItemIndex)
        compose.onNodeWithText("顶部横幅").assertIsDisplayed()
        assertEquals(expanded, largeTitle())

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

    /** 顶栏里标题文字有两份：顶栏一行的小标题和下面的大标题，大标题是靠下的那份。 */
    private fun largeTitle(): Rect {
        val titles = compose.onAllNodesWithText(TITLE).fetchSemanticsNodes().map { it.boundsInRoot }
        assertEquals(2, titles.size)
        return titles.maxBy { it.bottom }
    }

    private companion object {
        const val TITLE = "Two-member numbered board notes"
    }
}
