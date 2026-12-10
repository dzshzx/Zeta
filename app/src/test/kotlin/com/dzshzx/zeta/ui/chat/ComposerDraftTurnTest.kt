package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.Intake
import com.dzshzx.zeta.core.IntakeSource
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.offerIntake
import com.dzshzx.zeta.core.placeIntake
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

/**
 * 新对话发出第一条、拿到会话号后，回答期间放进输入栏的截图和打的字记在会话号下；这一轮答完以后草稿里文字和图片都还在，输入栏里也还在。 中枢一侧（换键、存盘、冷启动后放回）见 hub/mobile
 * 的 TestDraftFromUIKeepsImagesWhenConversationGetsSession 等。
 */
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ComposerDraftTurnTest : ComposeUiTest() {
    private val store = InMemoryDraftServer()

    @Test
    fun pictureDraftSurvivesTheTurnEnding() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers().also(store::install)
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        val conversation = runtime.conversations.current
        compose.onNode(hasSetTextAction()).performTextInput("zdraft-first")
        compose.onNodeWithContentDescription(Strings.composerSend()).performClick()
        transport.awaitCall("chat.send")
        runtime.bridge.flush()
        val conv = runtime.bridge.convIdOf(conversation)!!
        transport.pushChat(conv, full = true) {
            put("session", SESSION)
            put("busy", true)
        }
        awaitCore { conversation.sessionId == SESSION }

        // 回答期间截了一张屏，放进这个对话的输入栏，再打一句
        compose.runOnUiThread {
            runtime.conversations.offerIntake(
                Intake(
                    IntakeSource.Screenshot,
                    images = listOf(Attachment(SHOT, ImageBitmap(8, 8), "image/jpeg", "AAAA")),
                ),
            )
            if (runtime.conversations.pendingIntake != null) {
                runtime.conversations.placeIntake(intoNew = false)
            }
        }
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).performTextInput("zdraft-image")
        awaitDraft(runtime)

        // 这一轮答完
        transport.pushChat(conv, full = false) {
            put("session", SESSION)
            put("busy", false)
            put(
                "items",
                fullItemsChange(
                    """[{"kind":"user","id":"u1","text":"zdraft-first"},""" +
                        """{"kind":"answer","id":"a1","text":"答完了。"}]""",
                ),
            )
        }
        transport.pushEvent(
            buildJsonObject {
                put("type", "turnFinished")
                put("conv_id", conv)
                put("session_id", SESSION)
                put("outcome", "done")
            },
        )
        awaitCore { !conversation.busy && conversation.items.size == 2 }
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(2_000)
        compose.waitForIdle()
        runtime.bridge.flush()
        compose.waitForIdle()

        val record = store.records[SESSION]
        assertEquals("zdraft-image", record?.text)
        assertEquals(listOf(SHOT), record?.images?.map { it.id })
        assertTrue("图片文件还在", store.images.containsKey(SHOT))
        compose.onNode(hasSetTextAction()).assertTextEquals("zdraft-image")
        compose.onNodeWithContentDescription(Strings.composerImageAttachment()).assertExists()
    }

    /** 等草稿存进会话号下：文字是打的那句、带着那张截图。 */
    private fun awaitDraft(runtime: ZetaRuntime) {
        repeat(60) {
            runtime.bridge.flush()
            compose.waitForIdle()
            val record = store.records[SESSION]
            if (record?.text == "zdraft-image" && record.images.size == 1) return
            compose.mainClock.advanceTimeBy(50)
            compose.waitForIdle()
        }
        runtime.bridge.flush()
        compose.waitForIdle()
        assertEquals("zdraft-image", store.records[SESSION]?.text)
        assertEquals(1, store.records[SESSION]?.images?.size)
    }

    private companion object {
        const val SESSION = "s-pictured"
        const val SHOT = "shot-1"
    }
}
