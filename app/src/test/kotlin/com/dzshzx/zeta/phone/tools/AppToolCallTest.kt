package com.dzshzx.zeta.phone.tools

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class AppToolCallTest {
    @Test
    fun speaksJsonRpcToolsCall() {
        val request =
            Json.parseToJsonElement(
                    AppToolCall.request("time_now", buildJsonObject { put("x", 1) }),
                )
                .jsonObject
        assertEquals(
            Json.parseToJsonElement(
                """{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"time_now","arguments":{"x":1}}}""",
            ),
            request,
        )
        assertEquals(
            AppToolCall.Reply("{\"now\":1}", false),
            AppToolCall.parse(
                """{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"{\"now\":1}"}],"isError":false}}""",
            ),
        )
        assertEquals(
            AppToolCall.Reply("笔记不存在: 9", true),
            AppToolCall.parse(
                """{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"笔记不存在: 9"}],"isError":true}}""",
            ),
        )
    }

    @Test
    fun protocolErrorsThrow() {
        fun failure(message: String, block: () -> Unit) {
            val e = assertThrows(IllegalStateException::class.java) { block() }
            assertTrue(e.message, e.message!!.startsWith(message))
        }
        // 调用方不是系统应用时服务这样答
        failure("服务拒绝了请求：Caller not authorized: requires system signature") {
            AppToolCall.parse(
                """{"jsonrpc":"2.0","id":0,"error":{"code":-32600,"message":"Caller not authorized: requires system signature"}}""",
            )
        }
        failure("服务的回答不是 JSON") { AppToolCall.parse("oops") }
        failure("服务的回答里没有 result") { AppToolCall.parse("""{"jsonrpc":"2.0","id":1}""") }
        failure("service not bound") {
            AppToolCall.reply(
                buildJsonObject {
                    put("ok", false)
                    put("error", "service not bound: x/y")
                },
            )
        }
        failure("服务没有回答") { AppToolCall.reply(buildJsonObject { put("ok", true) }) }
    }

    @Test
    fun wakesThroughAProviderInTheServicesProcess() {
        val providers =
            listOf(
                "com.miui.notes.remote" to "com.miui.notes:remote",
                null to "com.miui.notes",
                "com.miui.notes.AgenticNoteProvider;notes.agentic" to "com.miui.notes",
                "com.miui.notes.other" to "com.miui.notes",
            )
        assertEquals(
            "com.miui.notes.AgenticNoteProvider",
            AppToolCall.pickAuthority("com.miui.notes", providers),
        )
        assertEquals(
            "com.miui.notes.remote",
            AppToolCall.pickAuthority("com.miui.notes:remote", providers),
        )
        assertNull(AppToolCall.pickAuthority("com.other", providers))
        assertNull(AppToolCall.pickAuthority("com.miui.notes", emptyList()))
    }
}
