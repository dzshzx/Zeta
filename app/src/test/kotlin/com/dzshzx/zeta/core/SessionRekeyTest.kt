package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.ui.Fixtures
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SessionRekeyTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun assertFoundUnder(
        runtime: ZetaRuntime,
        chat: Conversation,
        draft: ComposerDraft,
        id: String,
        old: String,
    ) {
        assertSame("后台对话", chat, runtime.conversations.findConversation(id))
        assertNull("旧号下不再登记", runtime.conversations.findConversation(old))
        assertSame("手机工具", chat.phone, runtime.platform.phoneHost.phoneFor(id, chat.backend))
        assertSame("输入栏草稿", draft, runtime.drafts.of(chat))
    }

    @Test
    fun registriesFollowTheSessionId() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        runtime.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
        runtime.deviceSettings.selectBackend(Fixtures.workstation.id)
        runtime.conversations.renewBlank()
        try {
            val chat = runtime.conversations.current
            chat.send("先问一句")
            transport.awaitCall("chat.send")
            runtime.host.flushSync()
            shadowOf(Looper.getMainLooper()).idle()
            val convId = checkNotNull(runtime.bridge.convIdOf(chat))
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Fixtures.workstation.id)
                            put("connected", true)
                            put("busy", true)
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { chat.busy }
            runtime.conversations.startNew()
            val draft = runtime.drafts.of(chat)
            assertSame(chat.phone, runtime.platform.phoneHost.phoneFor(chat.key, chat.backend))

            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Fixtures.workstation.id)
                            put("session", "s-first")
                            put("connected", true)
                            put("busy", true)
                        },
                    ),
            )
            awaitCore { chat.sessionId == "s-first" }
            assertFoundUnder(runtime, chat, draft, "s-first", chat.key)

            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Fixtures.workstation.id)
                            put("session", "s-second")
                            put("connected", true)
                            put("busy", true)
                        },
                    ),
            )
            awaitCore { chat.sessionId == "s-second" }
            assertFoundUnder(runtime, chat, draft, "s-second", "s-first")
        } finally {
            runtime.host.shutdown()
        }
    }
}
