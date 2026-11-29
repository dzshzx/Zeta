package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.conv.HostCpu
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 主机负载借中枢配置桥接问 `system.cpu`，只发这一个请求，不打开对话。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class ConversationCoreTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun hostCpuAsksOnlySystemCpu() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        core.respond = { call ->
            if (call.method == "system.cpu") """{"percent":42,"cores":8}"""
            else core.defaultReply(call)
        }
        assertEquals(HostCpu(42, 8), hub.hostCpu(Backends.LOCAL))
        assertEquals("system.cpu", core.calls.poll()?.method)
        assertNull("问负载时打开了对话", core.calls.poll())
    }
}
