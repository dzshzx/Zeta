package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.conv.HostCpu
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Test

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
