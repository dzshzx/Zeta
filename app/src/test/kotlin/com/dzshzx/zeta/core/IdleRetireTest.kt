package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.shots.Fixtures
import java.time.Duration
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * Zeta 不在前台时，当前对话闲着就在 [ConversationStore.RETIRE_DELAY_MS] 后放开（进程多久结束由主机的闲置超时定）；
 * 看着时不放，到点时又回来看着了的不放，还在回答的等这一轮结束再算。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class IdleRetireTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val limit = ConversationStore.RETIRE_DELAY_MS

    private fun elapse(ms: Long) = shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(ms))

    private fun newRuntime(): Pair<ZetaRuntime, InMemoryHubTransport> {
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
                        put("backend", Backends.LOCAL)
                        put("connected", true)
                        put("process", process)
                        put("busy", busy)
                    },
                ),
            foregroundConvId = convId,
        )
    }

    /** 当前对话在核心里打开着、接着进程。 */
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
            elapse(limit - 1_000)
            assertTrue("切出去一会儿还拿着", runtime.conversations.current.isProcessAlive)
            elapse(1_001)
            assertFalse("切到后台、闲着，几秒后就放开", runtime.conversations.current.isProcessAlive)
        } finally {
            runtime.host.shutdown()
        }
    }

    @Test
    fun answeringCurrentWaitsForTheTurnToEnd() {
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
            elapse(limit - 1_000)
            assertTrue("从这一轮结束时算起", runtime.conversations.current.isProcessAlive)
            elapse(1_001)
            assertFalse(runtime.conversations.current.isProcessAlive)
        } finally {
            runtime.host.shutdown()
        }
    }
}
