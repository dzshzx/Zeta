package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** Kotlin 侧 [Storage] 对核心 `storage.*` 方法的参数组装、结果解析与错误透传单元测试（具体清理策略由 helper/storage_test.go 锁定）。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HelperStorageTest {
    private class Harness(
        val bridge: HubBridge,
        val transport: InMemoryHubTransport,
    ) : AutoCloseable {
        fun replyCore(handler: (method: String, params: JsonObject) -> String) {
            transport.onCall("core") { envelope ->
                val method = envelope.str("method").orEmpty()
                val params = envelope.obj("params") ?: JsonObject(emptyMap())
                Json.parseToJsonElement(handler(method, params))
            }
        }

        fun lastCore(): Pair<String, JsonObject> {
            val envelope = transport.calls("core").last().params
            return envelope.str("method").orEmpty() to
                (envelope.obj("params") ?: JsonObject(emptyMap()))
        }

        override fun close() {
            bridge.close()
            transport.shutdown()
        }
    }

    private fun harness(): Harness {
        val transport = InMemoryHubTransport()
        val bridge = HubBridge { transport }
        return Harness(bridge, transport)
    }

    @Test
    fun scanSendsKeepAndParsesReport() {
        harness().use { h ->
            h.replyCore { method, _ ->
                when (method) {
                    "storage.scan" ->
                        """
                        {
                          "kinds": [
                            {"key":"claude-residue","bytes":9000,"files":3,"freeable":8000,"items":2,"busy":null,"parts":[{"name":"file-history","bytes":5000,"items":1},{"name":"projects","bytes":3000,"items":1}]},
                            {"key":"npm","bytes":100,"files":1,"freeable":100,"items":1,"busy":"npm","parts":[]},
                            {"key":"tmp","bytes":0,"files":0,"freeable":0,"items":0,"busy":null,"parts":[],"error":true}
                          ],
                          "projects": [
                            {"dir":"-small","bytes":10,"files":1,"sessions":1,"cwd":"/small"},
                            {"dir":"-workspace-test","bytes":1000,"files":9,"sessions":4,"cwd":"/workspace/test"}
                          ],
                          "cleanupPeriodDays": 7
                        }
                        """
                            .trimIndent()
                    else -> "{}"
                }
            }

            val keep = listOf("cccccccc-1111-4222-8333-444444444444")
            val report = Storage.scan(h.bridge, keep)
            assertNotNull(report)
            assertEquals(7, report!!.cleanupPeriodDays)
            assertEquals(listOf("-workspace-test", "-small"), report.projects.map { it.dir })
            assertEquals("/workspace/test", report.projects.first().cwd)
            assertEquals(8000L, report.linux.getValue("claude-residue").freeable)
            assertEquals(
                listOf("file-history", "projects"),
                report.linux.getValue("claude-residue").parts.map { it.name },
            )
            assertEquals("npm", report.linux.getValue("npm").busy)
            assertTrue(report.linux.getValue("tmp").failed)

            assertEquals(1, h.transport.calls("core").size)
            val (method, params) = h.lastCore()
            assertEquals("storage.scan", method)
            assertEquals(keep, params["keep"]?.jsonArray?.map { it.jsonPrimitive.content })
        }
    }

    @Test
    fun scanReturnsNullOnCoreFailureOrUnexpectedReply() {
        harness().use { h ->
            h.transport.onCall("core") { throw HubException("核心不可用") }
            assertNull(Storage.scan(h.bridge, emptyList()))

            h.replyCore { _, _ -> "[]" }
            assertNull(Storage.scan(h.bridge, emptyList()))
        }
    }

    @Test
    fun sessionsSendsProjectAndKeepAndSortsLargestFirst() {
        harness().use { h ->
            val alive = "aaaaaaaa-1111-4222-8333-444444444444"
            val kept = "cccccccc-1111-4222-8333-444444444444"
            h.replyCore { method, _ ->
                when (method) {
                    "storage.sessions" ->
                        """
                        {
                          "sessions": [
                            {"id":"$kept","file":"/p/$kept.jsonl","bytes":128,"updated":200,"live":true},
                            {"id":"$alive","file":"/p/$alive.jsonl","bytes":20480,"updated":100,"live":false}
                          ],
                          "rest": 512
                        }
                        """
                            .trimIndent()
                    else -> "{}"
                }
            }

            val result = Storage.sessions(h.bridge, "-workspace-test", listOf(kept))
            assertNotNull(result)
            val (sessions, rest) = result!!
            assertEquals(listOf(alive, kept), sessions.map { it.id })
            assertFalse(sessions[0].live)
            assertTrue(sessions[1].live)
            assertEquals(512L, rest)

            assertEquals(1, h.transport.calls("core").size)
            val (method, params) = h.lastCore()
            assertEquals("storage.sessions", method)
            assertEquals("-workspace-test", params.str("project"))
            assertEquals(listOf(kept), params["keep"]?.jsonArray?.map { it.jsonPrimitive.content })

            h.transport.onCall("core") { throw HubException("no such project") }
            assertNull(Storage.sessions(h.bridge, "..", emptyList()))
        }
    }

    @Test
    fun cleanSendsKindAndKeepAndForwardsErrors() {
        harness().use { h ->
            val kept = "cccccccc-1111-4222-8333-444444444444"
            h.replyCore { _, _ ->
                """{"key":"claude-residue","freed":4096,"removed":7,"failed":1,"busy":null}"""
            }

            val outcome = Storage.clean(h.bridge, StorageKind.ClaudeResidue, listOf(kept))
            assertEquals(CleanOutcome(freed = 4096, removed = 7, failed = 1, busy = null), outcome)
            val (method, params) = h.lastCore()
            assertEquals("storage.clean", method)
            assertEquals("claude-residue", params.str("kind"))
            assertEquals(listOf(kept), params["keep"]?.jsonArray?.map { it.jsonPrimitive.content })

            h.replyCore { _, _ ->
                """{"key":"npm","freed":0,"removed":0,"failed":0,"busy":"npm"}"""
            }
            assertEquals("npm", Storage.clean(h.bridge, StorageKind.Npm, emptyList()).busy)

            h.transport.onCall("core") { throw HubException("参数不合要求") }
            assertEquals("参数不合要求", Storage.clean(h.bridge, StorageKind.Tmp, emptyList()).error)

            h.replyCore { _, _ -> "null" }
            assertNotNull(Storage.clean(h.bridge, StorageKind.Tmp, emptyList()).error)
        }
    }
}
