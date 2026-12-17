package com.dzshzx.zeta.assistant

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.testRuntime
import com.dzshzx.zeta.core.updateRemoteHosts
import com.dzshzx.zeta.ui.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class AssistantPresetTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun presetAppliesToThisConversationOnly() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        runtime.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
        try {
            val conversation =
                Conversation(
                    runtime.conversations,
                    Fixtures.workstation.defaultCwd,
                    sessionId = null,
                    title = "",
                    backend = Fixtures.workstation.id,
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
                    Fixtures.workstation.defaultCwd,
                    sessionId = null,
                    title = "",
                    backend = Fixtures.workstation.id,
                )
            assertNull(other.model)
            assertNull(other.effort)
        } finally {
            runtime.host.shutdown()
        }
    }

    @Test
    fun unsetFollowsClaudeCode() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        runtime.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
        try {
            assertNull(runtime.settings.assistantModel)
            assertNull(runtime.settings.assistantEffort)
            val conversation =
                Conversation(
                    runtime.conversations,
                    Fixtures.workstation.defaultCwd,
                    sessionId = null,
                    title = "",
                    backend = Fixtures.workstation.id,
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
