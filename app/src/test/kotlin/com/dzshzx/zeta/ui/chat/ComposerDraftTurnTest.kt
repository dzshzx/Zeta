package com.dzshzx.zeta.ui.chat

import android.graphics.Bitmap
import android.net.Uri
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.Intake
import com.dzshzx.zeta.core.IntakeSource
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.offerIntake
import com.dzshzx.zeta.core.placeIntake
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.io.ByteArrayOutputStream
import java.io.File
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ComposerDraftTurnTest : ComposeUiTest() {
    private val store = InMemoryDraftServer()

    @Test
    fun pictureDraftSurvivesTheTurnEnding() {
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().also(store::install).onCall(
                "composer.upload",
            ) { params ->
                val name = params.str("name").orEmpty()
                buildJsonObject { put("path", "/home/zeta/.cache/zeta-dev/files/0/$name") }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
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

        val pngBytes =
            ByteArrayOutputStream()
                .also {
                    Bitmap.createBitmap(8, 8, Bitmap.Config.ARGB_8888)
                        .compress(Bitmap.CompressFormat.PNG, 100, it)
                }
                .toByteArray()
        val file = File(app.filesDir, SHOT_NAME).apply { writeBytes(pngBytes) }
        compose.runOnUiThread {
            runtime.conversations.offerIntake(
                Intake(
                    IntakeSource.Share,
                    uris = listOf(Uri.fromFile(file).toString()),
                ),
            )
            if (runtime.conversations.pendingIntake != null) {
                runtime.conversations.placeIntake(intoNew = false)
            }
        }
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).performTextInput("zdraft-image")
        awaitDraft(runtime)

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
        assertEquals(listOf(UPLOADED_PATH), record?.files?.map { it.entry })
        compose.onNode(hasSetTextAction()).assertTextEquals("zdraft-image")
        compose.onNodeWithContentDescription(SHOT_NAME).assertExists()
    }

    private fun awaitDraft(runtime: ZetaRuntime) {
        repeat(60) {
            runtime.bridge.flush()
            compose.waitForIdle()
            val record = store.records[SESSION]
            if (
                record?.text == "zdraft-image" &&
                    record.files.map { it.entry } == listOf(UPLOADED_PATH)
            )
                return
            compose.mainClock.advanceTimeBy(50)
            compose.waitForIdle()
        }
        runtime.bridge.flush()
        compose.waitForIdle()
        assertEquals("zdraft-image", store.records[SESSION]?.text)
        assertEquals(listOf(UPLOADED_PATH), store.records[SESSION]?.files?.map { it.entry })
    }

    private companion object {
        const val SESSION = "s-pictured"
        const val SHOT_NAME = "shot-1.png"
        const val UPLOADED_PATH = "/home/zeta/.cache/zeta-dev/files/0/shot-1.png"
    }
}
