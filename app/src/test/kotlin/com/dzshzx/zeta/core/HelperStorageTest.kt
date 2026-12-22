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
                            {"key":"agy-cache","bytes":9000,"files":3,"freeable":8000,"items":2,"busy":null,"parts":[{"name":"cache","bytes":5000,"items":1},{"name":"scratch","bytes":3000,"items":1}]},
                            {"key":"agy-orphan","bytes":4500,"files":2,"freeable":4500,"items":2,"busy":null,"parts":[{"name":"conversations","bytes":3000,"items":1},{"name":"brain","bytes":1500,"items":1}]},
                            {"key":"agy-logs","bytes":100,"files":1,"freeable":100,"items":1,"busy":"agy","parts":[]},
                            {"key":"codex-logs","bytes":0,"files":0,"freeable":0,"items":0,"busy":null,"parts":[],"error":true}
                          ],
                          "projects": [
                            {"dir":"__codex__","bytes":100,"files":1,"sessions":1,"cwd":"Codex"},
                            {"dir":"__agy__","bytes":1000,"files":9,"sessions":4,"cwd":"Antigravity"}
                          ]
                        }
                        """
                            .trimIndent()
                    else -> "{}"
                }
            }

            val keep = listOf("cccccccc-1111-4222-8333-444444444444")
            val report = Storage.scan(h.bridge, "r-1", keep)
            assertNotNull(report)
            assertEquals(
                listOf(ProjectUsage.AGY_DIR, ProjectUsage.CODEX_DIR),
                report!!.projects.map { it.dir },
            )
            assertEquals(Harnesses.title(Harnesses.AGY), report.projects[0].label)
            assertEquals("~/.gemini/antigravity-cli", report.projects[0].subtitlePath)
            assertEquals(Harnesses.title(Harnesses.CODEX), report.projects[1].label)
            assertEquals("~/.codex", report.projects[1].subtitlePath)
            assertEquals(1100L, report.projectBytes)
            assertEquals(8000L, report.remote.getValue("agy-cache").freeable)
            assertEquals(
                listOf("cache", "scratch"),
                report.remote.getValue("agy-cache").parts.map { it.name },
            )
            assertEquals(
                listOf("conversations", "brain"),
                report.remote.getValue("agy-orphan").parts.map { it.name },
            )
            assertEquals("agy", report.remote.getValue("agy-logs").busy)
            assertTrue(report.remote.getValue("codex-logs").failed)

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
            assertNull(Storage.scan(h.bridge, "r-1", emptyList()))

            h.replyCore { _, _ -> "[]" }
            assertNull(Storage.scan(h.bridge, "r-1", emptyList()))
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
                            {"id":"$kept","file":"/p/brain/$kept/.system_generated/logs/transcript.jsonl","bytes":128,"updated":200,"live":true},
                            {"id":"$alive","file":"/p/brain/$alive/.system_generated/logs/transcript.jsonl","bytes":20480,"updated":100,"live":false}
                          ],
                          "rest": 96800
                        }
                        """
                            .trimIndent()
                    else -> "{}"
                }
            }

            val result = Storage.sessions(h.bridge, "r-1", ProjectUsage.AGY_DIR, listOf(kept))
            assertNotNull(result)
            val (sessions, rest) = result!!
            assertEquals(listOf(alive, kept), sessions.map { it.id })
            assertFalse(sessions[0].live)
            assertTrue(sessions[1].live)
            assertEquals(96800L, rest)

            assertEquals(1, h.transport.calls("core").size)
            val (method, params) = h.lastCore()
            assertEquals("storage.sessions", method)
            assertEquals(ProjectUsage.AGY_DIR, params.str("project"))
            assertEquals(listOf(kept), params["keep"]?.jsonArray?.map { it.jsonPrimitive.content })

            h.transport.onCall("core") { throw HubException("no such project") }
            assertNull(Storage.sessions(h.bridge, "r-1", "..", emptyList()))
        }
    }

    @Test
    fun cleanSendsKindAndKeepAndForwardsErrors() {
        harness().use { h ->
            val kept = "cccccccc-1111-4222-8333-444444444444"
            h.replyCore { _, _ ->
                """{"key":"agy-cache","freed":4096,"removed":7,"failed":1,"busy":null}"""
            }

            val outcome = Storage.clean(h.bridge, "r-1", StorageKind.AgyCache, listOf(kept))
            assertEquals(CleanOutcome(freed = 4096, removed = 7, failed = 1, busy = null), outcome)
            val (method, params) = h.lastCore()
            assertEquals("storage.clean", method)
            assertEquals("agy-cache", params.str("kind"))
            assertEquals(listOf(kept), params["keep"]?.jsonArray?.map { it.jsonPrimitive.content })

            h.replyCore { _, _ ->
                """{"key":"agy-orphan","freed":0,"removed":0,"failed":0,"busy":"agy"}"""
            }
            assertEquals(
                "agy",
                Storage.clean(h.bridge, "r-1", StorageKind.AgyOrphan, emptyList()).busy,
            )

            h.transport.onCall("core") { throw HubException("参数不合要求") }
            assertEquals(
                "参数不合要求",
                Storage.clean(h.bridge, "r-1", StorageKind.AgyLogs, emptyList()).error,
            )

            h.replyCore { _, _ -> "null" }
            assertNotNull(
                Storage.clean(h.bridge, "r-1", StorageKind.CodexLogs, emptyList()).error,
            )
        }
    }
}
