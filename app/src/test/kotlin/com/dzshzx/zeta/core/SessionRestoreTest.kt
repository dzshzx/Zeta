package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.ui.Fixtures
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SessionRestoreTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun shownModelFollowsComposerMenuFromHub() {
        val deviceSettings = DeviceSettingsStore(settings = Settings.of(app))
        val conversations = ConversationStore(deviceSettings = deviceSettings)
        val conversation = conversations.current
        assertNull(conversation.model)

        assertEquals("模型", conversation.shownModelName)
        assertEquals("", conversation.usage.model)
        conversation.core {
            it.copy(
                composerModel =
                    ComposerModelMenu(
                        available = true,
                        canOpen = true,
                        chosen = "opus",
                        chosenName = "Opus 5.5",
                    ),
                usage = UsageView(model = "Opus 5.5"),
                effortLevels = listOf("low", "medium", "high"),
            )
        }
        assertEquals("Opus 5.5", conversation.shownModelName)
        assertEquals("Opus 5.5", conversation.usage.model)
        assertEquals(listOf("low", "medium", "high"), conversation.effortLevels)
        conversation.core {
            it.copy(
                model = "fable",
                composerModel =
                    it.composerModel.copy(
                        chosen = "fable",
                        chosenName = "Fable 5.2",
                    ),
            )
        }
        assertEquals("Fable 5.2", conversation.shownModelName)
    }

    @Test
    fun aNotificationThatWakesTheProcessOpensItsConversationOnceTheDeviceListArrives() {
        val transport =
            InMemoryHubTransport().setPendingSnapshot().installDefaultConvHandlers().onCall(
                "sessions.lookup_any",
            ) { _ ->
                Json.parseToJsonElement(
                    """{"found":true,"session":{"backend":"${Fixtures.workstation.id}","id":"s-done","file":"/home/user/.claude/projects/-w/s-done.jsonl","cwd":"/w","title":"跑完的"}}""",
                )
            }
        val runtime = testRuntime(app, transport = transport, syncInitialSnapshot = false)
        try {
            runtime.conversations.openConversation("s-done")
            runtime.bridge.flush()
            shadowOf(Looper.getMainLooper()).idle()
            assertNull(runtime.conversations.current.sessionId)

            runtime.deviceSettings.useHost()
            awaitMain { runtime.conversations.current.sessionId == "s-done" }
            assertEquals(Fixtures.workstation.id, runtime.conversations.current.backend)
        } finally {
            runtime.host.shutdown()
        }
    }

    @Test
    fun branchForksInTheCore() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        runtime.deviceSettings.useHost(Fixtures.workstation)
        runtime.conversations.renewBlank()
        try {
            runtime.conversations.open(
                SessionSummary("s-old", "", "/workspace/claude", "旧对话", "", 0),
            )
            val source = runtime.conversations.current
            runtime.host.flushSync()
            val convId = checkNotNull(runtime.bridge.convIdOf(source))
            val itemsChange =
                Json.parseToJsonElement(
                        """[{"full":true,"items":[""" +
                            """{"kind":"user","id":"u1","text":"你好","uuid":"uuid-1"},""" +
                            """{"kind":"answer","id":"a1","text":"你好！"}]}]""",
                    )
                    .jsonArray
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Fixtures.workstation.id)
                            put("session", "s-old")
                            put("connected", true)
                            put("can_rewind", true)
                            put("items", itemsChange)
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { source.canRewind && source.items.size == 2 }
            runtime.conversations.branch("a1")
            val fork = transport.awaitCall("fork")
            runtime.host.flushSync()
            shadowOf(Looper.getMainLooper()).idle()
            val branch = runtime.conversations.current
            assertTrue(branch !== source)
            assertNull(branch.sessionId)
            assertEquals(convId, fork.params.str("conv_id"))
            assertEquals("a1", fork.params.str("last"))
        } finally {
            runtime.host.shutdown()
        }
    }
}
