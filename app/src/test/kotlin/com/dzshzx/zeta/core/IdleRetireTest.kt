package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.ui.Fixtures
import java.time.Duration
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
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
class IdleRetireTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val limit = ConversationStore.RETIRE_DELAY_MS

    private fun elapse(ms: Long) = shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(ms))

    private fun newRuntime(): Pair<ZetaRuntime, InMemoryHubTransport> {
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
        return runtime to transport
    }

    private fun pushConv(
        transport: InMemoryHubTransport,
        convId: String,
        process: Boolean = true,
        busy: Boolean = false,
    ) {
        transport.pushConversationsDelta(
            conversations =
                listOf(
                    buildJsonObject {
                        put("conv_id", convId)
                        put("backend", Fixtures.workstation.id)
                        put("connected", true)
                        put("process", process)
                        put("busy", busy)
                    },
                ),
            foregroundConvId = convId,
        )
    }

    private fun liveCurrent(runtime: ZetaRuntime, transport: InMemoryHubTransport): String {
        runtime.conversations.current.prepare()
        transport.awaitCall("chat.prepare")
        val convId = checkNotNull(runtime.bridge.convIdOf(runtime.conversations.current))
        pushConv(transport, convId, process = true, busy = false)
        awaitCore { runtime.conversations.current.isProcessAlive }
        return convId
    }

    @Test
    fun idleCurrentIsReleasedSoonAfterZetaLeavesTheScreen() {
        val (runtime, transport) = newRuntime()
        try {
            runtime.conversations.foreground = true
            liveCurrent(runtime, transport)
            elapse(limit * 2)
            assertTrue("看着时不放", runtime.conversations.current.isProcessAlive)

            runtime.conversations.foreground = false
            elapse(limit - 1_000)
            runtime.conversations.foreground = true
            elapse(2_000)
            assertTrue("到点时又回来看着了，不放", runtime.conversations.current.isProcessAlive)

            runtime.conversations.foreground = false
            elapse(limit * 2)
            assertTrue("普通闲置前台对话切后台不误杀", runtime.conversations.current.isProcessAlive)
        } finally {
            runtime.host.shutdown()
        }
    }

    @Test
    fun answeringCurrentIsNotRetiredAfterTurnEndsWhileCurrent() {
        val (runtime, transport) = newRuntime()
        try {
            val convId = liveCurrent(runtime, transport)
            pushConv(transport, convId, process = true, busy = true)
            awaitCore { runtime.conversations.current.busy }
            runtime.conversations.foreground = false
            elapse(limit * 2)
            assertTrue("还在回答的不放", runtime.conversations.current.isProcessAlive)

            pushConv(transport, convId, process = true, busy = false)
            awaitCore { !runtime.conversations.current.busy }
            runtime.conversations.onTurnFinished(runtime.conversations.current)
            elapse(limit * 2)
            assertTrue("仍是前台当前对话时，后台一轮结束不误释放", runtime.conversations.current.isProcessAlive)
        } finally {
            runtime.host.shutdown()
        }
    }
}
