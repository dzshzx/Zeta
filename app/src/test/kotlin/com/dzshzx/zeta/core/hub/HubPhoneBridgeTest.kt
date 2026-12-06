package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.PhoneRegistry
import com.dzshzx.zeta.core.PhoneSession
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 找不到对应 [PhoneSession] 时，[HubPhoneBridge] 仍回送 JSON-RPC 错误应答，不静默丢弃请求。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubPhoneBridgeTest {
    private val emptyRegistry =
        object : PhoneRegistry {
            override fun phoneFor(key: String, backend: String): PhoneSession? = null

            override fun rekey(phone: PhoneSession, from: String, to: String) = Unit

            override fun prune(ids: Set<String>) = Unit

            override fun dropExcept(kept: Set<PhoneSession>) = Unit
        }

    @Test
    fun missingPhoneSessionRepliesWithJsonRpcError() {
        val latch = CountDownLatch(1)
        val reqIdRef = AtomicReference<String>()
        val replyRef = AtomicReference<JsonElement>()
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = emptyRegistry,
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, requestId, response ->
                    reqIdRef.set(requestId)
                    replyRef.set(response)
                    latch.countDown()
                },
            )

        val payload = buildJsonObject {
            put("request_id", "agy-mcp-1")
            putJsonObject("message") {
                put("jsonrpc", "2.0")
                put("id", 2)
                put("method", "initialize")
            }
        }
        val event =
            HubEvent(
                type = "conv.mcp",
                convId = "r-1/8",
                backend = "r-1",
                raw = buildJsonObject { put("payload", payload) },
            )

        assertTrue(bridge.handleEvent(event))
        assertTrue("未收到 conv.mcp_reply 回调", latch.await(5, TimeUnit.SECONDS))
        assertEquals("agy-mcp-1", reqIdRef.get())
        val obj = replyRef.get() as JsonObject
        assertEquals("2.0", obj["jsonrpc"]?.jsonPrimitive?.content)
        assertEquals(2, obj["id"]?.jsonPrimitive?.int)
        assertEquals(-32000, obj["error"]?.jsonObject?.get("code")?.jsonPrimitive?.int)
    }

    @Test
    fun phoneConfigFollowsPhoneToolsToggle() {
        val disabled = HubPhoneBridge.phoneConfigFor(false)
        assertFalse(disabled.phone)
        assertNull(disabled.mcpConfig)

        val enabled = HubPhoneBridge.phoneConfigFor(true)
        assertTrue(enabled.phone)
        assertNotNull(enabled.mcpConfig)
    }
}
