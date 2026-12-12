package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Text

class TopBarTouchTest : ComposeUiTest() {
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
                        Modifier.miuixPageScroll(),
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

    @Test
    fun pureTextTitlePassesTapsToTheRowBelow() {
        show()
        val titleBounds = compose.onNodeWithText("设置").fetchSemanticsNode().boundsInRoot
        val under =
            compose
                .onAllNodes(hasText("条目 ", substring = true))
                .fetchSemanticsNodes()
                .first { it.boundsInRoot.contains(titleBounds.center) }
                .config[SemanticsProperties.Text]
                .first()
                .text
                .removePrefix("条目 ")
                .toInt()

        compose.onRoot().performTouchInput { click(titleBounds.center) }
        compose.waitForIdle()
        assertEquals("点纯文本标题应透给下面的条目", under, clicked)
    }

    @Test
    fun clickableTitleContentStillTakesTaps() {
        var titleClicks = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Box {
                    LazyColumn(state = state) {
                        items(60) { i ->
                            Text(
                                "条目 $i",
                                Modifier.fillMaxWidth().height(ROW_HEIGHT.dp).clickable {
                                    clicked = i
                                },
                            )
                        }
                    }
                    PageTopBar(
                        title = "",
                        isContentScrolled = true,
                        backdrop = null,
                        centeredTitle = true,
                        titleContent = {
                            Text(TITLE_PILL, Modifier.clickable { titleClicks++ })
                        },
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(TITLE_PILL).performClick()
        compose.waitForIdle()
        assertEquals(1, titleClicks)
        assertTrue("点可点击标题不应穿透到下面条目，点中了 $clicked", clicked == null)
    }

    @Test
    fun backgroundBandMatchesTopBarBounds() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                PageTopBar(
                    title = "设置",
                    isContentScrolled = true,
                    backdrop = null,
                    modifier = Modifier.testTag(TOP_BAR),
                    centeredTitle = true,
                )
            }
        }
        compose.waitForIdle()
        val bar = compose.onNodeWithTag(TOP_BAR).fetchSemanticsNode().boundsInRoot
        val band = compose.onNodeWithTag(PageTopBarBackgroundTag).fetchSemanticsNode().boundsInRoot

        assertTrue("顶栏背景带宽度应大于 0，实际：${band.width}", band.width > 0f)
        assertTrue("顶栏背景带高度应大于 0，实际：${band.height}", band.height > 0f)
        assertEquals("顶栏背景带宽度应等于顶栏宽度", bar.width, band.width, 0.5f)
        assertEquals("顶栏背景带高度应等于顶栏高度", bar.height, band.height, 0.5f)
    }

    private companion object {
        const val ROW_HEIGHT = 30
        const val ACTION = "新建"
        const val SEARCH = "搜索"
        const val TITLE_PILL = "切换模型"
        const val TOP_BAR = "page_top_bar"
    }
}
