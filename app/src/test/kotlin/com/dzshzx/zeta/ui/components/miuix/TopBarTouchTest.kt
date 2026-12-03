package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Text

/** 页面滚动后，露在玻璃顶栏下面的条目点得到：顶栏只在自己的按钮和下面固定的一块上接点按，空白处透给下面的列表。借截图测试的 Robolectric 环境，不出图。 */
class TopBarTouchTest : ShotTest() {
    private val state = LazyListState()
    private var clicked: Int? = null
    private var backs = 0
    private var actions = 0

    private fun show() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                MiuixPage(
                    title = "设置",
                    onBack = { backs++ },
                    actions = { IconActionButton(MiuixSymbolIcons.Sidebar, ACTION) { actions++ } },
                    listState = state,
                ) {
                    items(60) { i ->
                        Text(
                            "条目 $i",
                            Modifier.fillMaxWidth().height(ROW_HEIGHT.dp).clickable { clicked = i },
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.runOnIdle { runBlocking { state.scrollToItem(20) } }
        compose.waitForIdle()
    }

    @Test
    fun blankPartOfTopBarPassesTapsToTheRowBelow() {
        show()
        val back = compose.onNodeWithContentDescription(Strings.commonBack()).fetchSemanticsNode()
        val y = back.boundsInRoot.center.y
        val x = compose.onRoot().fetchSemanticsNode().boundsInRoot.width * 0.7f
        // 点下去的位置下面是哪一行：照各行此刻在屏幕上的位置找
        val under =
            compose
                .onAllNodes(hasText("条目 ", substring = true))
                .fetchSemanticsNodes()
                .first { it.boundsInRoot.contains(Offset(x, y)) }
                .config[SemanticsProperties.Text]
                .first()
                .text
                .removePrefix("条目 ")
                .toInt()

        compose.onRoot().performTouchInput { click(Offset(x, y)) }
        compose.waitForIdle()

        assertEquals("点顶栏空白处应点中下面的条目", under, clicked)
        assertEquals(0, backs)
    }

    @Test
    fun topBarButtonsStillTakeTheirTaps() {
        show()
        compose.onNodeWithContentDescription(Strings.commonBack()).performClick()
        compose.onNodeWithContentDescription(ACTION).performClick()
        compose.waitForIdle()

        assertEquals(1, backs)
        assertEquals(1, actions)
        assertTrue("点顶栏的按钮不该点中下面的条目，点中了 $clicked", clicked == null)
    }

    /** 顶栏下面固定的一块（比如搜索框）也照常接点按。 */
    @Test
    fun topBarBottomContentStillTakesTaps() {
        var searched = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                MiuixPageScaffold(
                    title = "设置",
                    topBarBottomContent = {
                        Text(SEARCH, Modifier.fillMaxWidth().height(40.dp).clickable { searched++ })
                    },
                ) { scope ->
                    LazyColumn(
                        Modifier.miuixPageScroll(scope),
                        state = state,
                        contentPadding = scope.contentPadding,
                    ) {
                        items(60) { i ->
                            Text(
                                "条目 $i",
                                Modifier.fillMaxWidth().height(ROW_HEIGHT.dp).clickable {
                                    clicked = i
                                },
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(SEARCH).performClick()
        compose.waitForIdle()

        assertEquals(1, searched)
        assertTrue("点搜索框不该点中下面的条目，点中了 $clicked", clicked == null)
    }

    private companion object {
        const val ROW_HEIGHT = 30
        const val ACTION = "新建"
        const val SEARCH = "搜索"
    }
}
