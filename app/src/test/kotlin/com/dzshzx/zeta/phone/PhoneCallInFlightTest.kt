package com.dzshzx.zeta.phone

import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 应用内更新只等正在处理的手机工具调用：对话在不在回答不算。纯 JVM 单测，无需起 FakeCore 或 Robolectric。 */
class PhoneCallInFlightTest {
    private val call = mcpToolCall("screen")

    @Test
    fun onlyACallInFlightCounts() {
        val entered = CountDownLatch(1)
        val exited = CountDownLatch(1)
        val changes = AtomicInteger(0)
        lateinit var phone: PhoneTools
        phone =
            testPhoneTools(
                // 模拟对话正忙着回答，但没有手机工具调用
                isBusy = { true },
                onChanged = {
                    changes.incrementAndGet()
                    if (phone.inCall) entered.countDown() else exited.countDown()
                },
            )

        assertTrue(phone.slot.busy())
        assertFalse("对话在回答，没有手机工具调用", phone.inCall)

        // 暂停着：调用停在闸门前，算正在处理
        phone.pauseByUser()
        val worker = thread(name = "test-phone-inflight") { phone.handle(call) }
        assertTrue(entered.await(5, TimeUnit.SECONDS))
        assertTrue(phone.inCall)

        phone.cancelWaiting()
        worker.join(5_000)
        assertTrue(exited.await(5, TimeUnit.SECONDS))
        assertFalse(phone.inCall)
        assertEquals(2, changes.get())
    }

    @Test
    fun extractToolUseIdSupportsClaudeAgyAndGenericFields() {
        fun params(raw: String) = Json.parseToJsonElement(raw) as JsonObject
        assertEquals(
            "toolu_claude",
            extractToolUseId(params("""{"_meta":{"claudecode/toolUseId":"toolu_claude"}}""")),
        )
        assertEquals(
            "call_agy",
            extractToolUseId(params("""{"_meta":{"antigravity/toolCallId":"call_agy"}}""")),
        )
        assertEquals(
            "call_generic",
            extractToolUseId(params("""{"_meta":{"toolCallId":"call_generic"}}""")),
        )
        assertEquals(
            "call_param",
            extractToolUseId(params("""{"toolCallId":"call_param"}""")),
        )
        assertNull(extractToolUseId(params("""{"_meta":{"claudecode/toolUseId":"  "}}""")))
        assertNull(extractToolUseId(params("""{"name":"tap","arguments":{}}""")))
    }
}
