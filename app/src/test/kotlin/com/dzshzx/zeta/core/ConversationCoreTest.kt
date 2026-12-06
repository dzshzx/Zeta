package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.conv.HostCpu
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 主机负载借统一中枢桥接问 `system.cpu`，只发这一个请求，不打开对话。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class ConversationCoreTest {
    @Test
    fun hostCpuAsksOnlySystemCpu() {
        val transport =
            InMemoryHubTransport().onCore("system.cpu") {
                Json.parseToJsonElement("""{"percent":42,"cores":8}""")
            }
        val bridge = HubBridge { transport }
        try {
            assertEquals(HostCpu(42, 8), bridge.hostCpu(Backends.LOCAL))
            assertEquals(1, transport.recordedCalls.size)
            assertEquals(1, transport.coreCalls("system.cpu").size)
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }
}
