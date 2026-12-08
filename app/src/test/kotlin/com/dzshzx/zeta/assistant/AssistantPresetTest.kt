package com.dzshzx.zeta.assistant

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.testRuntime
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 数字助理单独定的模型和思考强度只用在它开的对话上，不改新对话的设置。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class AssistantPresetTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun presetAppliesToThisConversationOnly() {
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
            val conversation =
                Conversation(
                    runtime.conversations,
                    "/workspace/claude",
                    sessionId = null,
                    title = "",
                )
            conversation.startOutsideChat(
                "hi",
                emptyList(),
                model = "sonnet",
                effort = "low",
                hint = "h",
            )
            val sent = transport.awaitCall("bg.open_and_send")
            assertEquals("sonnet", sent.params.str("model"))
            assertEquals("low", sent.params.str("effort"))
            val other =
                Conversation(
                    runtime.conversations,
                    "/workspace/claude",
                    sessionId = null,
                    title = "",
                )
            assertNull(other.model)
            assertNull(other.effort)
        } finally {
            runtime.host.shutdown()
        }
    }

    /** 没单独定：和新对话一样不指定，由 Claude Code 照它的设置定。 */
    @Test
    fun unsetFollowsClaudeCode() {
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
            assertNull(runtime.settings.assistantModel)
            assertNull(runtime.settings.assistantEffort)
            val conversation =
                Conversation(
                    runtime.conversations,
                    "/workspace/claude",
                    sessionId = null,
                    title = "",
                )
            conversation.startOutsideChat(
                "hi",
                emptyList(),
                model = runtime.settings.assistantModel,
                effort = runtime.settings.assistantEffort,
                hint = "h",
            )
            val sent = transport.awaitCall("bg.open_and_send")
            assertNull(sent.params["model"])
            assertNull(sent.params["effort"])
        } finally {
            runtime.host.shutdown()
        }
    }
}
