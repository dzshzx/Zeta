package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.SETTINGS_APP
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.turn
import org.json.JSONArray
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 本机 Debian 的对话（所有对话主干改动都跑的一项），也是写假 Claude 测试的样例：测试版换用按剧本回话的假 Claude，在一个对话里连发三条消息，
 * 三轮分别是纯文字、调一次手机工具在后台屏幕上开系统设置（走 Zeta 真的 phone 服务器）、出错结束。每轮从托管日志核对这一轮的结局。 假 Claude 不写会话记录，没有要删的测试会话。
 */
class LocalChatTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun threeTurnsFollowTheScenario() {
        FakeClaude.play(
            turn(
                "假 Claude · 纯文字",
                Step.thinking("先想一想怎么回答。"),
                Step.text("这是假 Claude 照剧本给的回答，用来测界面，不连模型。\n\n- 第一条\n- 第二条\n\n**完毕**。"),
            ),
            turn(
                "假 Claude · 手机工具",
                Step.text("我在后台屏幕上打开系统设置。"),
                Step.phone("open_app", "app" to SETTINGS_APP, "display" to "background"),
                Step.text("打开了，设置在后台屏幕上。"),
            ),
            turn(
                "假 Claude · 出错",
                Step.pause(800),
                Step.error(
                    """API Error: 529 {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}""",
                    529,
                ),
            ),
        )
        val log = FakeLog()

        Zeta.send("fake-turn-1")
        val text = log.awaitResult(1, TURN_MS)
        assertFalse("纯文字这一轮不该出错：$text", text.getBoolean("is_error"))
        assertTrue("纯文字这一轮的回答不对：$text", text.getString("result").contains("假 Claude 照剧本"))

        Zeta.send("fake-turn-2")
        log.awaitResult(2, TURN_MS)
        // 手机工具真经 Zeta 执行：tool_result 是 Zeta 的 phone 服务器答的，不是出错
        val tool =
            log.toolResults()
                .last()
                .getJSONObject("message")
                .getJSONArray("content")
                .getJSONObject(0)
        assertTrue(
            "手机工具这一轮的结果不对：$tool",
            tool.optBoolean("is_error") != true && tool.opt("content") is JSONArray,
        )
        // 系统设置开在后台屏幕上，不在主屏（0）
        val displays = Zeta.displaysWith("$SETTINGS_APP/")
        assertTrue("设置没开在后台屏幕上：开在屏 $displays", displays.isNotEmpty() && 0 !in displays)

        Zeta.send("fake-turn-3")
        val error = log.awaitResult(3, TURN_MS)
        assertTrue("出错这一轮应当是出错结束：$error", error.getBoolean("is_error"))
        assertEquals("出错这一轮的结束原因不对：$error", "api_error", error.optString("terminal_reason"))
    }

    private companion object {
        const val TURN_MS = 20_000L
    }
}
