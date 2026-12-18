package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test

class HubToolLookWireTest {
    private val look =
        """"icon":"link","title":"Phone · open_app","title_code":"chatToolPhone",""" +
            """"title_args":{"tool":"open_app"},"phone_tool":"open_app","phone_args":{"uri":"tel:10086"}"""

    private val step =
        """"kind":"tool","id":"t1","name":"call_mcp_tool","status":"running",""" +
            """"input":{"ServerName":"phone","ToolName":"open_app","Arguments":{"uri":"tel:10086"}}"""

    private val request =
        """"kind":"permission","request_id":"r1","tool_name":"Write",""" +
            """"input":{"file_path":"/w/a.txt","content":"x"},"notice":"请求使用 Write""""

    private val requestLook =
        """"icon":"edit","title":"Write a.txt","title_code":"chatToolWrite","title_args":{"name":"a.txt"}"""

    private fun chat(stepJson: String, promptJson: String): HubChatState {
        val raw =
            ZetaHubProtocol.parseObject(
                """{"seq":5,"base_seq":4,"full":false,"conversations":[{"conv_id":"r1/w1","backend":"r1",""" +
                    """"key":"c1","prompts":[{$promptJson}],""" +
                    """"items":[{"full":true,"items":[{"kind":"work","id":"w1","steps":[{$stepJson}]}]}]}]}""",
            )
        return HubChatDecoder.decodeDelta(ZetaHubProtocol.decodeDelta(raw)).conversations.single()
    }

    private fun stepOf(state: HubChatState) =
        (state.itemChanges.single().items.single() as WorkItem).steps.single() as ToolStep

    @Test
    fun pushedToolLookIsRead() {
        val pushed = chat("$step,$look", "$request,$requestLook")
        assertEquals(
            ToolLook(
                icon = "link",
                title = "Phone · open_app",
                titleCode = "chatToolPhone",
                titleArgs = buildJsonObject { put("tool", "open_app") },
                phoneTool = "open_app",
                phoneArgs = buildJsonObject { put("uri", "tel:10086") },
            ),
            stepOf(pushed).look,
        )
        val writeLook =
            ToolLook(
                icon = "edit",
                title = "Write a.txt",
                titleCode = "chatToolWrite",
                titleArgs = buildJsonObject { put("name", "a.txt") },
            )
        assertEquals(writeLook, (pushed.state.prompts.single() as PermissionRequest).look)

        val background =
            HubChatDecoder.decodeBackgroundInfo(
                ZetaHubProtocol.parseObject(
                    """{"conv_id":"r1/w2","prompts":[{$request,$requestLook}]}""",
                ),
            )!!
        assertEquals(writeLook, (background.prompts.single() as PermissionRequest).look)

        val bare = chat(step, request)
        assertEquals(ToolLook(), stepOf(bare).look)
        assertEquals(ToolLook(), (bare.state.prompts.single() as PermissionRequest).look)

        val failedWithExit =
            chat("""$step,"icon":"terminal","title":"make","exit_code":2""", request)
        assertEquals(2, stepOf(failedWithExit).look.exitCode)

        val zeroExit = chat("""$step,"icon":"terminal","title":"make","exit_code":0""", request)
        assertEquals(null, stepOf(zeroExit).look.exitCode)
    }

    @Test
    fun composerTurnOptionalTimingFieldsAreDecoded() {
        val raw =
            ZetaHubProtocol.parseObject(
                """{"seq":6,"base_seq":5,"full":false,"conversations":[{"conv_id":"r1/w1","backend":"r1",""" +
                    """"key":"c1","items":[{"at":0,"items":[{"kind":"user","id":"u2","turn_id":"codex-t2","text":"hi"}]}],""" +
                    """"composer":{"usage":{"turn_count":2,"turn_stats":{"u1":"3 秒","codex-t2":"1.2 秒 · 42 tok/s"},"turns":[""" +
                    """{"n":2,"duration":"6 秒","cost":"$0.01","detail":"d2","ttft":"1.2 秒","speed":"42 tok/s"},""" +
                    """{"n":1,"duration":"3 秒","cost":"$0.01","detail":"d1"}]}}}]}""",
            )
        val conv =
            HubChatDecoder.decodeDelta(ZetaHubProtocol.decodeDelta(raw)).conversations.single()
        val usage = conv.state.usage
        assertEquals("1.2 秒", usage.turns[0].ttft)
        assertEquals("42 tok/s", usage.turns[0].speed)
        assertEquals("", usage.turns[1].ttft)
        assertEquals("", usage.turns[1].speed)
        assertEquals(mapOf("u1" to "3 秒", "codex-t2" to "1.2 秒 · 42 tok/s"), usage.turnStats)
        val user = conv.itemChanges.single().items.single() as UserItem
        assertEquals("codex-t2", user.turnId)
    }
}
