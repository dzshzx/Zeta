package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.coreItems
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertEquals
import org.junit.Test

class ComposerDraftScreenTest : ComposeUiTest() {
    private val store = InMemoryDraftServer()

    private fun readyRuntimeWithDrafts(): ZetaRuntime {
        val transport = InMemoryHubTransport().installDefaultConvHandlers().also(store::install)
        return Fixtures.readyRuntime(app, transport = transport)
    }

    private fun ZetaRuntime.openSession(id: String, items: List<ChatItem> = emptyList()) {
        val conversation =
            Conversation(
                conversations,
                Fixtures.workstation.defaultCwd,
                id,
                "会话 $id",
                backend = Fixtures.workstation.id,
            )
        if (items.isNotEmpty()) {
            conversation.coreItems(items)
        }
        conversation.core { it }
        conversations.park(conversation)
        conversations.openConversation(id)
    }

    private fun storedText(key: String): String? = store.records[key]?.text

    private fun show(runtime: ZetaRuntime) = compose.setContent {
        ProvideAppModules(runtime) {
            ZetaTheme {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                )
            }
        }
    }

    private fun pause(ms: Long) {
        repeat((ms / 50).toInt()) {
            compose.mainClock.advanceTimeBy(50)
            compose.waitForIdle()
        }
    }

    private fun awaitStored(runtime: ZetaRuntime, key: String, expected: String) {
        repeat(60) {
            runtime.bridge.flush()
            compose.waitForIdle()
            if (storedText(key) == expected) return
            pause(50)
        }
        runtime.bridge.flush()
        compose.waitForIdle()
        assertEquals(expected, storedText(key))
    }

    @Test
    fun draftComesBackAfterSwitching() {
        val runtime = readyRuntimeWithDrafts()
        compose.runOnUiThread { runtime.openSession("s-a") }
        show(runtime)
        compose.onNode(hasSetTextAction()).performTextInput("写到一半")

        compose.runOnUiThread { runtime.conversations.startNew() }
        compose.waitForIdle()
        runtime.bridge.flush()
        compose.waitForIdle()
        compose.onAllNodesWithText("写到一半").assertCountEquals(0)
        assertEquals("离开时马上存盘", "写到一半", storedText("s-a"))

        compose.runOnUiThread { runtime.openSession("s-a") }
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).assertTextEquals("写到一半")
    }

    @Test
    fun draftsDoNotLeakBetweenConversations() {
        val runtime = readyRuntimeWithDrafts()
        compose.runOnUiThread { runtime.openSession("s-a") }
        show(runtime)
        compose.onNode(hasSetTextAction()).performTextInput("甲的草稿")

        compose.runOnUiThread { runtime.openSession("s-b") }
        compose.waitForIdle()
        runtime.bridge.flush()
        compose.waitForIdle()
        compose.onAllNodesWithText("甲的草稿").assertCountEquals(0)
        compose.onNode(hasSetTextAction()).performTextInput("乙的草稿")

        compose.runOnUiThread { runtime.openSession("s-a") }
        compose.waitForIdle()
        runtime.bridge.flush()
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).assertTextEquals("甲的草稿")
        assertEquals("甲的草稿", storedText("s-a"))
        assertEquals("乙的草稿", storedText("s-b"))
    }

    @Test
    fun typingIsSavedAfterAPause() {
        val runtime = readyRuntimeWithDrafts()
        compose.runOnUiThread { runtime.openSession("s-a") }
        show(runtime)
        compose.onNode(hasSetTextAction()).performTextInput("停手就存")
        awaitStored(runtime, "s-a", "停手就存")
    }
}
