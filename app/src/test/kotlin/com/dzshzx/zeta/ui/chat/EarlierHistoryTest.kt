package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.Composable
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.test.swipeUp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.markdown.staticMarkdownDocumentCache
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 长对话往上翻：更早的一页接上来时正看着的那条不动；打开查找栏就去载剩下的，读不成时查找栏里说明。 */
class EarlierHistoryTest : ComposeUiTest() {
    /** 打开查找栏就去载更早的记录；读不成时停下，查找栏里说明没查到的部分。 */
    @Test
    fun openingFindLoadsTheRest() {
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().failCall("earlier", "读不到会话记录")
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val conv = runtime.bridge.convIdOf(conversation)!!
        transport.pushChat(conv, full = true) {
            put("title", "长对话")
            put("earlier", 120)
            put(
                "items",
                fullItemsChange(
                    """[{"kind":"user","id":"h-u0","text":"第 0 轮的提问"},{"kind":"answer","id":"h-a0","text":"第 0 轮的回答。"}]""",
                ),
            )
        }
        awaitCore { conversation.earlier == 120 }
        compose.setContent { Chat(runtime) }
        advanceUi()
        assertEquals(EarlierState.Idle, conversation.earlierState)
        openChatFind()
        // 读不成，状态从 Idle 变成可以重试的失败
        awaitMain { conversation.earlierState is EarlierState.Failed }
        val failed = conversation.earlierState as EarlierState.Failed
        assertTrue(failed.retry)
        awaitNodes(hasText(Strings.chatFindHintEarlierFailed(failed.message, 120)))
        compose.onNodeWithText(Strings.chatFindHintEarlierFailed(failed.message, 120)).assertFound()
    }

    /**
     * 翻到最顶上（“更早的记录”那行露出来）时接上几百项：最前面那条提问停在原处，不被新内容往下推。 再往下翻一点（那行不在屏上了）时接上一千多项（最后一页，那行跟着没了）：屏上那条也不动。
     * LazyColumn 自己只在第一项附近约 130 项里找 key，插这么多它找不到，靠 KeepReadingPosition 定位。页和核心推来的一样经
     * [Conversation.mirror] 接上。
     */
    @Test
    fun readingPositionStaysWhenAPageLands() {
        val runtime = Fixtures.readyRuntime(app)
        val conversation = runtime.conversations.current
        runtime.showChat("长对话", chatTurns("h", 1000 until 1020))
        conversation.core { it.copy(earlier = 4000) }
        // 标成正在载入：往上翻时不自己去读（没连核心），页由下面直接交给它
        conversation.setEarlierState(EarlierState.Loading)
        compose.mainClock.autoAdvance = false
        compose.setContent { Chat(runtime) }
        advanceUi()
        val list = compose.onNode(hasScrollToIndexAction())
        // 用手指往上翻到顶（这样才会停掉贴底跟随）
        compose.mainClock.autoAdvance = true
        // 从中间往下拖：列表顶边盖在顶栏下面，从那里按到的是顶栏
        repeat(40) {
            list.performTouchInput { swipeDown(startY = height * 0.3f, endY = height * 0.9f) }
        }
        compose.mainClock.autoAdvance = false
        // 顶上拉过头的回弹放完再量
        advanceUi(3_000)
        val answer1000 =
            (conversation.items.first { it is AnswerItem && it.text.contains("第 1000 轮的回答") }
                    as AnswerItem)
                .text
        awaitUi { staticMarkdownDocumentCache.hasContent(answer1000) }
        advanceUi()
        compose.onNodeWithText(Strings.chatLoadingEarlier()).assertFound()
        val first = compose.onNodeWithText("第 1000 轮的提问")
        val before = first.getBoundsInRoot().top
        // 300 轮，600 项
        deliver(conversation, chatTurns("p1", 700 until 1000), left = 2800)
        landed("第 999 轮的回答")
        assertEquals(before.value, first.getBoundsInRoot().top.value, 1f)
        compose.onNodeWithText("第 999 轮的回答", substring = true).assertFound()

        // 往下翻一点，再接最后一页：700 轮，1400 项，“更早的记录”那行没了
        conversation.setEarlierState(EarlierState.Loading)
        compose.mainClock.autoAdvance = true
        list.performTouchInput { swipeUp(startY = centerY, endY = centerY - 200.dp.toPx()) }
        compose.mainClock.autoAdvance = false
        advanceUi()
        val anchor = compose.onNodeWithText("第 1001 轮的提问")
        val top = anchor.getBoundsInRoot().top
        deliver(conversation, chatTurns("p2", 0 until 700), left = 0)
        // 这时正看着的那条就是屏上第一项：上面的回答解析完、高度变了也不挪，等排版都停下再量
        awaitUi { staticMarkdownDocumentCache.hasContent(answer1000) }
        advanceUi()
        assertEquals(top.value, anchor.getBoundsInRoot().top.value, 1f)
        assertEquals(null, conversation.earlier)
        assertEquals(1020 * 2, conversation.items.size)
    }

    @Composable
    private fun Chat(runtime: ZetaRuntime) {
        ProvideAppModules(runtime) {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    /**
     * 一帧一帧走，直到新接上的那页排版出来（[text] 是页里最后那条回答）。在这一帧量位置：没缓存过的回答先用原文占位，
     * 解析完高度会差一点，翻到最顶上时正看着的那条上面紧挨着的就是这样一条，再过一帧会跟着它挪几个 dp （往上翻进没解析过的回答时也一样），那不是接页造成的。
     */
    private fun landed(text: String) {
        repeat(10) {
            compose.mainClock.advanceTimeByFrame()
            compose.waitForIdle()
            if (
                runCatching { compose.onNodeWithText(text, substring = true).fetchSemanticsNode() }
                    .isSuccess
            )
                return
        }
        throw AssertionError("接上的那页一直没排版出来")
    }

    private fun SemanticsNodeInteraction.assertFound() {
        assertTrue(runCatching { fetchSemanticsNode() }.isSuccess)
    }

    /** 核心推来接上的一页（条目整份换成接上后的，还剩 [left] 条），再像 conv.earlier 答了那样回到闲着。 */
    private fun deliver(conversation: Conversation, items: List<ChatItem>, left: Int) {
        compose.runOnUiThread {
            val view = conversation.view
            conversation.mirror(
                view.copy(items = items + view.items, state = view.state.copy(earlier = left)),
            )
            conversation.setEarlierState(EarlierState.Idle)
        }
    }

    /** 从顶栏的「更多」菜单打开查找栏，复用基类菜单展开与空闲等待节奏。 */
    private fun openChatFind() {
        compose.tapNode(compose.onNodeWithContentDescription(Strings.componentsMore()))
        compose.tap(Strings.chatFindInChat())
    }
}
