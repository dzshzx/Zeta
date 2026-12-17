package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.ui.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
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
class LeftBlankConversationTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun aBlankConversationLeftBeforeItOpenedStaysClosed() {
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
            val blank = runtime.conversations.current
            val session =
                SessionSummary(
                    "s-1",
                    "/home/u/.claude/projects/-w/s-1.jsonl",
                    "/home/u/w",
                    "会话",
                    "",
                    0L,
                )
            runtime.conversations.open(session)
            runtime.host.flushSync()
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals("s-1", runtime.conversations.current.sessionId)

            transport.clearCalls()
            blank.ensureOpened()
            runtime.host.flushSync()
            shadowOf(Looper.getMainLooper()).idle()
            assertTrue(transport.calls("new").isEmpty())

            runtime.conversations.startNew()
            runtime.host.flushSync()
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(1, transport.calls("new").size)
            assertNotNull(runtime.bridge.convIdOf(runtime.conversations.current))
        } finally {
            runtime.host.shutdown()
        }
    }
}
