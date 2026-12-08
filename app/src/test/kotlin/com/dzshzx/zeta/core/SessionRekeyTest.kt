package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.shots.Fixtures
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

/**
 * 对话的会话号换了（新对话拿到会话号、/clear 换了新会话）：按会话登记的各处（手机工具、后台对话、输入栏草稿）都换到新号下， 之后按新号找得回同一份。新加按会话登记的东西时，在
 * [ConversationStore.sessionChanged] 里跟着换，并在这里加一句断言。
 */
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
                            put("backend", Backends.LOCAL)
                            put("connected", true)
                            put("busy", true)
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { chat.busy }
            // 切走使原对话进入后台（parked）
            runtime.conversations.startNew()
            // 发出了、会话号还没来：草稿按对话的 key 放着
            val draft = runtime.drafts.of(chat)
            assertSame(chat.phone, runtime.platform.phoneHost.phoneFor(chat.key, chat.backend))

            // 核心报来会话号（新对话的第一轮）
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Backends.LOCAL)
                            put("session", "s-first")
                            put("connected", true)
                            put("busy", true)
                        },
                    ),
            )
            awaitCore { chat.sessionId == "s-first" }
            assertFoundUnder(runtime, chat, draft, "s-first", chat.key)

            // /clear：换了新会话
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Backends.LOCAL)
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
