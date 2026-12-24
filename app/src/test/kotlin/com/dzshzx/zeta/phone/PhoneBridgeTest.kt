package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.PhoneCallKind
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.PipedInputStream
import java.io.PipedOutputStream
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class PhoneBridgeTest {
    private fun reply(message: JsonObject): JsonObject = buildJsonObject {
        put("jsonrpc", "2.0")
        put("id", message["id"]!!)
        put("result", message["method"]!!)
    }

    private fun serve(
        input: String,
        onCall: (Boolean) -> Unit = {},
        handle: (JsonObject) -> JsonObject,
    ): List<JsonObject> {
        val out = ByteArrayOutputStream()
        val inFlight = AtomicInteger()
        PhoneBridge.serve(ByteArrayInputStream(input.toByteArray()), out, inFlight, onCall, handle)
        assertEquals("答完才返回，正在处理的归零", 0, inFlight.get())
        return out.toString(Charsets.UTF_8)
            .lines()
            .filter { it.isNotBlank() }
            .map {
                Json.parseToJsonElement(it).jsonObject
            }
    }

    @Test
    fun answersRequestsSkipsNotificationsAndJunk() {
        val replies =
            serve(
                """
                {"jsonrpc":"2.0","id":1,"method":"initialize"}
                {"jsonrpc":"2.0","method":"notifications/initialized"}
                not json
                {"jsonrpc":"2.0","id":2,"method":"tools/list"}
                """
                    .trimIndent(),
                handle = ::reply,
            )
        assertEquals(setOf(1, 2), replies.map { it["id"]!!.jsonPrimitive.int }.toSet())
    }

    @Test
    fun callsRunConcurrently() {
        val both = CountDownLatch(2)
        val metEachOther = java.util.Collections.synchronizedList(mutableListOf<Boolean>())
        val replies =
            serve(
                """
                {"jsonrpc":"2.0","id":1,"method":"a"}
                {"jsonrpc":"2.0","id":2,"method":"b"}
                """
                    .trimIndent(),
            ) {
                both.countDown()
                metEachOther += both.await(5, TimeUnit.SECONDS)
                reply(it)
            }
        assertEquals("两个调用要同时在处理", listOf(true, true), metEachOther.toList())
        assertEquals(setOf("a", "b"), replies.map { it["result"]?.jsonPrimitive?.content }.toSet())
    }

    @Test
    fun failureBecomesErrorReply() {
        val replies = serve("""{"jsonrpc":"2.0","id":"x","method":"tools/call"}""") { error("坏了") }
        val only = replies.single()
        assertEquals("x", only["id"]!!.jsonPrimitive.content)
        assertEquals("坏了", only["error"]!!.jsonObject["message"]!!.jsonPrimitive.content)
    }

    @Test
    fun reportsToolCallsOnly() {
        val events = java.util.Collections.synchronizedList(mutableListOf<Boolean>())
        serve(
            """
            {"jsonrpc":"2.0","id":1,"method":"initialize"}
            {"jsonrpc":"2.0","id":2,"method":"tools/list"}
            {"jsonrpc":"2.0","id":3,"method":"tools/call"}
            {"jsonrpc":"2.0","id":4,"method":"tools/call"}
            """
                .trimIndent(),
            onCall = { events += it },
        ) {
            if (it["id"]!!.jsonPrimitive.int == 4) error("坏了") else reply(it)
        }
        assertEquals(listOf(true, true, false, false), events.sortedDescending())
    }

    @Test
    fun emptyReplyIsNotWritten() {
        assertEquals(emptyList<JsonObject>(), serve("""{"id":3}""") { JsonObject(emptyMap()) })
    }

    @Test
    fun headerNamesTheClient() {
        assertEquals("desk-1", PhoneBridge.clientKey("ZETA-BRIDGE desk-1"))
        for (bad in listOf(null, "", "desk-1", "ZETA-BRIDGE ", "ZETA-BRIDGE a b", """{"id":1}""")) {
            assertEquals(bad, null, PhoneBridge.clientKey(bad))
        }
    }

    @Test
    fun socketNameFollowsPackage() {
        assertEquals("com.dzshzx.zeta.dev.phone", PhoneBridge.socketName("com.dzshzx.zeta.dev"))
    }

    @Test
    fun serveWithKindFlagsReleaseGuiCalls() {
        val events =
            java.util.Collections.synchronizedList(mutableListOf<Pair<Boolean, PhoneCallKind>>())
        val input =
            """
            {"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tap"}}
            {"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"release_gui"}}
            """
                .trimIndent()
        val out = ByteArrayOutputStream()
        PhoneBridge.serveWithKind(
            ByteArrayInputStream(input.toByteArray()),
            out,
            AtomicInteger(),
            onCall = { started, callKind -> events += started to callKind },
            handle = ::reply,
        )
        assertEquals(
            2,
            events.count {
                it == (true to PhoneCallKind.GUI_ENGAGING) ||
                    it == (false to PhoneCallKind.GUI_ENGAGING)
            },
        )
        assertEquals(1, events.count { it == (true to PhoneCallKind.RELEASE_GUI) })
        assertEquals(1, events.count { it == (false to PhoneCallKind.RELEASE_GUI) })
    }

    @Test
    fun notificationsCancelledInterruptsInFlightWorkerSuppressesReplyAndAllowsFollowUp() {
        val pipeOut = PipedOutputStream()
        val pipeIn = PipedInputStream(pipeOut)
        val out = ByteArrayOutputStream()
        val inFlight = AtomicInteger()
        val entered = CountDownLatch(1)
        val interrupted = AtomicBoolean(false)
        val cancelHookSeen = AtomicReference<Pair<JsonElement, String?>?>(null)

        val server =
            thread(isDaemon = true) {
                PhoneBridge.serveWithKind(
                    pipeIn,
                    out,
                    inFlight,
                    onCall = { _, _ -> },
                    onCancel = { reqId, reason -> cancelHookSeen.set(reqId to reason) },
                ) { message ->
                    val name = message["params"]?.jsonObject?.get("name")?.jsonPrimitive?.content
                    if (name == "hang") {
                        entered.countDown()
                        try {
                            Thread.sleep(10_000)
                        } catch (_: InterruptedException) {
                            interrupted.set(true)
                        }
                    }
                    reply(message)
                }
            }

        pipeOut.write(
            ("""{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"hang"}}""" + "\n")
                .toByteArray(),
        )
        pipeOut.flush()
        assertTrue("hang 请求应已进入工作线程", entered.await(3, TimeUnit.SECONDS))

        // 发送标准 MCP 取消通知 + 未知 id 取消通知（须忽略）+ 紧随其后的 release_gui
        pipeOut.write(
            ("""{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":7,"reason":"request timed out"}}""" +
                    "\n" +
                    """{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":999,"reason":"stale"}}""" +
                    "\n" +
                    """{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"release_gui"}}""" +
                    "\n")
                .toByteArray(),
        )
        pipeOut.flush()
        pipeOut.close()
        server.join(5_000)

        assertTrue("取消通知必须触发 onCancel 回调", cancelHookSeen.get() != null)
        assertEquals(7, cancelHookSeen.get()!!.first.jsonPrimitive.int)
        assertEquals("request timed out", cancelHookSeen.get()!!.second)
        assertTrue("取消通知必须中断在途工作线程", interrupted.get())
        assertEquals("所有调用结束后 inFlight 归零", 0, inFlight.get())

        val replies =
            out.toString(Charsets.UTF_8)
                .lines()
                .filter { it.isNotBlank() }
                .map { Json.parseToJsonElement(it).jsonObject }
        assertEquals(
            "已取消请求 7 不得写回过时响应，仅返回后续 release_gui（id=8）",
            listOf(8),
            replies.map { it["id"]!!.jsonPrimitive.int },
        )
    }

    @Test
    fun notificationsCancelledMatchesStringRequestId() {
        val pipeOut = PipedOutputStream()
        val pipeIn = PipedInputStream(pipeOut)
        val out = ByteArrayOutputStream()
        val entered = CountDownLatch(1)
        val interrupted = AtomicBoolean(false)
        val server =
            thread(isDaemon = true) {
                PhoneBridge.serveWithKind(pipeIn, out, AtomicInteger(), onCall = { _, _ -> }) { msg
                    ->
                    entered.countDown()
                    try {
                        Thread.sleep(10_000)
                    } catch (_: InterruptedException) {
                        interrupted.set(true)
                    }
                    reply(msg)
                }
            }
        pipeOut.write(
            ("""{"jsonrpc":"2.0","id":"req-str-1","method":"tools/call","params":{"name":"wait"}}""" +
                    "\n")
                .toByteArray(),
        )
        pipeOut.flush()
        assertTrue(entered.await(3, TimeUnit.SECONDS))
        pipeOut.write(
            ("""{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"req-str-1","reason":"abort"}}""" +
                    "\n")
                .toByteArray(),
        )
        pipeOut.flush()
        pipeOut.close()
        server.join(5_000)
        assertTrue("字符串 requestId 也必须准确中断在途请求", interrupted.get())
        assertEquals("", out.toString(Charsets.UTF_8).trim())
    }
}
