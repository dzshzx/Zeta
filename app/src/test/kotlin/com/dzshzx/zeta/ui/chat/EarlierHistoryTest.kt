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

class EarlierHistoryTest : ComposeUiTest() {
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
        awaitMain { conversation.earlierState is EarlierState.Failed }
        val failed = conversation.earlierState as EarlierState.Failed
        assertTrue(failed.retry)
        awaitNodes(hasText(Strings.chatFindHintEarlierFailed(failed.message, 120)))
        compose.onNodeWithText(Strings.chatFindHintEarlierFailed(failed.message, 120)).assertFound()
    }

    @Test
    fun readingPositionStaysWhenAPageLands() {
        val runtime = Fixtures.readyRuntime(app)
        val conversation = runtime.conversations.current
        runtime.showChat("长对话", chatTurns("h", 1000 until 1020))
        conversation.core { it.copy(earlier = 4000) }
        conversation.setEarlierState(EarlierState.Loading)
        compose.mainClock.autoAdvance = false
        compose.setContent { Chat(runtime) }
        advanceUi()
        val list = compose.onNode(hasScrollToIndexAction())
        compose.mainClock.autoAdvance = true
        repeat(40) {
            list.performTouchInput { swipeDown(startY = height * 0.3f, endY = height * 0.9f) }
        }
        compose.mainClock.autoAdvance = false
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
        deliver(conversation, chatTurns("p1", 700 until 1000), left = 2800)
        landed("第 999 轮的回答")
        assertEquals(before.value, first.getBoundsInRoot().top.value, 1f)
        compose.onNodeWithText("第 999 轮的回答", substring = true).assertFound()

        conversation.setEarlierState(EarlierState.Loading)
        compose.mainClock.autoAdvance = true
        list.performTouchInput { swipeUp(startY = centerY, endY = centerY - 200.dp.toPx()) }
        compose.mainClock.autoAdvance = false
        advanceUi()
        val anchor = compose.onNodeWithText("第 1001 轮的提问")
        val top = anchor.getBoundsInRoot().top
        deliver(conversation, chatTurns("p2", 0 until 700), left = 0)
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

    private fun deliver(conversation: Conversation, items: List<ChatItem>, left: Int) {
        compose.runOnUiThread {
            val view = conversation.view
            conversation.mirror(
                view.copy(items = items + view.items, state = view.state.copy(earlier = left)),
            )
            conversation.setEarlierState(EarlierState.Idle)
        }
    }

    private fun openChatFind() {
        compose.tapNode(compose.onNodeWithContentDescription(Strings.componentsMore()))
        compose.tap(Strings.chatFindInChat())
    }
}
