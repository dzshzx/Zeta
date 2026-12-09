package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.shots.Fixtures
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 顶栏的模型名直接取中枢推送的 `composer.model`（优先 `chosenName`，其次 `inUse`，都没有时写「默认」）。
 * 接着已有会话时恢复哪个模型、思考强度由核心定（helper/conv，行为由 helper/tests/contract/resume 固定）；
 * 这里只看这边怎么显示、分支怎么交给核心。新对话的默认值见 [ClaudeDefaultsTest]。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SessionRestoreTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun shownModelFollowsComposerMenuFromHub() {
        val deviceSettings =
            DeviceSettingsStore(settings = Settings.of(app), isLocalDebianReady = { true })
        val conversations = ConversationStore(deviceSettings = deviceSettings)
        val conversation = conversations.current
        assertNull(conversation.model)
        assertFalse(conversation.modelFromSession)
        // 中枢还没推来模型名时写「默认」
        assertEquals("默认", conversation.shownModelName)
        assertEquals("", conversation.usage.model)
        // 中枢报了在用的具体模型
        conversation.core {
            it.copy(
                composerModel =
                    ComposerModelMenu(
                        available = true,
                        canOpen = true,
                        harness = true,
                        inUse = "Opus 5.5",
                        inUseDefault = true,
                    ),
                usage = UsageView(model = "Opus 5.5"),
                effortLevels = listOf("low", "medium", "high"),
            )
        }
        assertEquals("Opus 5.5", conversation.shownModelName)
        assertEquals("Opus 5.5", conversation.usage.model)
        assertEquals(listOf("low", "medium", "high"), conversation.effortLevels)
        // 对话里选了的模型优先于 inUse
        conversation.core {
            it.copy(
                model = "fable",
                composerModel =
                    it.composerModel.copy(
                        chosen = "fable",
                        chosenName = "Fable 5.2",
                        inUse = "Sonnet 5.5",
                    ),
            )
        }
        assertEquals("Fable 5.2", conversation.shownModelName)
    }

    /** 分支：在原对话的请求队列里发 `fork`（从哪一条之后），新对话由中枢建好，这边还没有会话号。 */
    @Test
    fun branchForksInTheCore() {
        Settings.of(app).env = Fixtures.env
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        runtime.platform.environment.setup = SetupState.Ready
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
                            put("backend", Backends.LOCAL)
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
