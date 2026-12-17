package com.dzshzx.zeta.core

import android.app.Application
import android.content.ComponentName
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.ui.Fixtures
import java.time.Duration
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class ForegroundServiceReleaseTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val service = ComponentName(app, AgentService::class.java)

    private fun elapse(ms: Long) = shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(ms))

    @Test
    fun foregroundServiceStopsSoonAfterLeavingIdle() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
                registerProcess = true,
            )
        runtime.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
        runtime.deviceSettings.selectBackend(Fixtures.workstation.id)
        runtime.conversations.renewBlank()
        try {
            runtime.conversations.foreground = true
            runtime.conversations.current.prepare()
            transport.awaitCall("chat.prepare")
            val convId = checkNotNull(runtime.bridge.convIdOf(runtime.conversations.current))
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Fixtures.workstation.id)
                            put("connected", true)
                            put("process", true)
                            put("busy", true)
                            put("title", "release-probe")
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { runtime.conversations.current.busy }

            val started = shadowOf(app).nextStartedService
            assertEquals(service, started.component)
            Robolectric.buildService(AgentService::class.java, started).create().startCommand(0, 1)

            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Fixtures.workstation.id)
                            put("connected", true)
                            put("process", true)
                            put("busy", false)
                            put("title", "release-probe")
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { !runtime.conversations.current.busy }
            runtime.conversations.foreground = false
            elapse(15_000)
            assertEquals(
                "离开屏幕 15 秒、没有对话在忙：前台服务停下",
                service,
                shadowOf(app).nextStoppedService?.component,
            )
            assertTrue("普通闲置前台当前对话切后台不误释放", runtime.conversations.current.isProcessAlive)
            assertNull("没再叫起", shadowOf(app).nextStartedService)
        } finally {
            runtime.host.shutdown()
            ZetaRuntime.setForTest(null)
        }
    }
}
