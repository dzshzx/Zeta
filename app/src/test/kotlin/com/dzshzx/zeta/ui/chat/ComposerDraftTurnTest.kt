package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.Intake
import com.dzshzx.zeta.core.IntakeSource
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.hub.FakeComposerBridge
import com.dzshzx.zeta.core.hub.FakeDraftStore
import com.dzshzx.zeta.core.offerIntake
import com.dzshzx.zeta.core.placeIntake
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 新对话发出第一条、拿到会话号后，回答期间放进输入栏的截图和打的字记在会话号下；这一轮答完以后草稿里文字和图片都还在，输入栏里也还在。 中枢一侧（换键、存盘、冷启动后放回）见 hub/mobile
 * 的 TestDraftFromUIKeepsImagesWhenConversationGetsSession 等。借截图测试的 Robolectric 环境，不出图。
 */
class ComposerDraftTurnTest : ShotTest() {
    private val store = FakeDraftStore()

    @Test
    fun pictureDraftSurvivesTheTurnEnding() {
        val hub = Fixtures.readyHub(app)
        hub.attachComposerBridge(FakeComposerBridge(hub.drafts, store))
        val core = FakeCore().install(hub)
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ChatScreen(
                    hub = hub,
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
        val conversation = hub.current
        compose.onNode(hasSetTextAction()).performTextInput("zdraft-first")
        compose.onNodeWithContentDescription(Strings.composerSend()).performClick()
        val conv = core.next("conv.send").conv
        core.state(conv) { it.copy(session = SESSION, busy = true) }
        awaitCore { conversation.sessionId == SESSION }

        // 回答期间截了一张屏，放进这个对话的输入栏，再打一句
        compose.runOnUiThread {
            hub.offerIntake(
                Intake(
                    IntakeSource.Screenshot,
                    images = listOf(Attachment(SHOT, ImageBitmap(8, 8), "image/jpeg", "AAAA")),
                ),
            )
            if (hub.pendingIntake != null) hub.placeIntake(intoNew = false)
        }
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).performTextInput("zdraft-image")
        awaitDraft()

        // 这一轮答完
        core.push(
            """{"type":"conv.items","conv":"$conv","full":true,"items":[""" +
                """{"kind":"user","id":"u1","text":"zdraft-first"},""" +
                """{"kind":"answer","id":"a1","text":"答完了。"}]}""",
        )
        core.push("""{"type":"conv.turn","conv":"$conv","phase":"finished","outcome":"done"}""")
        core.state(conv) { it.copy(busy = false) }
        awaitCore { !conversation.busy && conversation.items.size == 2 }
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(2_000)
        compose.waitForIdle()

        val record = store.records[SESSION]
        assertEquals("zdraft-image", record?.text)
        assertEquals(listOf(SHOT), record?.images?.map { it.id })
        assertTrue("图片文件还在", SHOT in store.images)
        compose.onNode(hasSetTextAction()).assertTextEquals("zdraft-image")
        compose.onNodeWithContentDescription(Strings.composerImageAttachment()).assertExists()
    }

    /** 等草稿存进会话号下：文字是打的那句、带着那张截图。 */
    private fun awaitDraft() {
        repeat(60) {
            val record = store.records[SESSION]
            if (record?.text == "zdraft-image" && record.images.size == 1) return
            compose.mainClock.advanceTimeBy(50)
            compose.waitForIdle()
        }
        assertEquals("zdraft-image", store.records[SESSION]?.text)
        assertEquals(1, store.records[SESSION]?.images?.size)
    }

    private companion object {
        const val SESSION = "s-pictured"
        const val SHOT = "shot-1"
    }
}
