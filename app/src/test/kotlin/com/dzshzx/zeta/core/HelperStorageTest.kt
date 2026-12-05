package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.shots.Fixtures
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
    private fun hubWithFakeCore(): Pair<ConversationHub, FakeCore> {
        val app = ApplicationProvider.getApplicationContext<Application>()
        val hub = Fixtures.readyHub(app)
        return hub to FakeCore().install(hub)
    }

    @Test
    fun scanSendsKeepAndParsesReport() {
        val (hub, core) = hubWithFakeCore()
        core.respond = { call ->
            when (call.method) {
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
                else -> core.defaultReply(call)
            }
        }

        val keep = listOf("cccccccc-1111-4222-8333-444444444444")
        val report = Storage.scan(hub, keep)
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

        val call = core.calls.single()
        assertEquals("storage.scan", call.method)
        assertEquals(keep, call.params["keep"]?.jsonArray?.map { it.jsonPrimitive.content })
    }

    @Test
    fun scanReturnsNullOnCoreFailureOrUnexpectedReply() {
        val (hub, core) = hubWithFakeCore()
        core.respond = { throw ServeError("核心不可用") }
        assertNull(Storage.scan(hub, emptyList()))

        core.respond = { "[]" }
        assertNull(Storage.scan(hub, emptyList()))
    }

    @Test
    fun sessionsSendsProjectAndKeepAndSortsLargestFirst() {
        val (hub, core) = hubWithFakeCore()
        val alive = "aaaaaaaa-1111-4222-8333-444444444444"
        val kept = "cccccccc-1111-4222-8333-444444444444"
        core.respond = { call ->
            when (call.method) {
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
                else -> core.defaultReply(call)
            }
        }

        val result = Storage.sessions(hub, "-workspace-test", listOf(kept))
        assertNotNull(result)
        val (sessions, rest) = result!!
        assertEquals(listOf(alive, kept), sessions.map { it.id })
        assertFalse(sessions[0].live)
        assertTrue(sessions[1].live)
        assertEquals(512L, rest)

        val call = core.calls.single()
        assertEquals("storage.sessions", call.method)
        assertEquals("-workspace-test", call.str("project"))
        assertEquals(listOf(kept), call.params["keep"]?.jsonArray?.map { it.jsonPrimitive.content })

        core.respond = { throw ServeError("no such project") }
        assertNull(Storage.sessions(hub, "..", emptyList()))
    }

    @Test
    fun cleanSendsKindAndKeepAndForwardsErrors() {
        val (hub, core) = hubWithFakeCore()
        val kept = "cccccccc-1111-4222-8333-444444444444"
        core.respond = {
            """{"key":"claude-residue","freed":4096,"removed":7,"failed":1,"busy":null}"""
        }

        val outcome = Storage.clean(hub, StorageKind.ClaudeResidue, listOf(kept))
        assertEquals(CleanOutcome(freed = 4096, removed = 7, failed = 1, busy = null), outcome)
        val call = core.calls.poll()!!
        assertEquals("storage.clean", call.method)
        assertEquals("claude-residue", call.str("kind"))
        assertEquals(listOf(kept), call.params["keep"]?.jsonArray?.map { it.jsonPrimitive.content })

        core.respond = { """{"key":"npm","freed":0,"removed":0,"failed":0,"busy":"npm"}""" }
        assertEquals("npm", Storage.clean(hub, StorageKind.Npm, emptyList()).busy)

        core.respond = { throw ServeError("参数不合要求") }
        assertEquals("参数不合要求", Storage.clean(hub, StorageKind.Tmp, emptyList()).error)

        core.respond = { "null" }
        assertNotNull(Storage.clean(hub, StorageKind.Tmp, emptyList()).error)
    }
}
