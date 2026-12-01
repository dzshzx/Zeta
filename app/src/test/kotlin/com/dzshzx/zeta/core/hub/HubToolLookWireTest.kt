package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WorkItem
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 中枢发来的工具步骤和工具确认带着核心算好的样子（icon、title、title_code、title_args、phone_tool、phone_args）。手机版现在的解码
 * 不读这些字段：带不带它们解出来的步骤、确认都一样。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubToolLookWireTest {
    private val look =
        """"icon":"link","title":"Phone · open_app","title_code":"chatToolPhone",""" +
            """"title_args":{"tool":"open_app"},"phone_tool":"open_app","phone_args":{"uri":"tel:10086"}"""

    private val step =
        """"kind":"tool","id":"t1","name":"call_mcp_tool","status":"running",""" +
            """"input":{"ServerName":"phone","ToolName":"open_app","Arguments":{"uri":"tel:10086"}}"""

    private val request =
        """"kind":"permission","request_id":"r1","tool_name":"Write",""" +
            """"input":{"file_path":"/w/a.txt","content":"x"},"notice":"Claude 请求使用 Write""""

    private val requestLook =
        """"icon":"edit","title":"Write a.txt","title_code":"chatToolWrite","title_args":{"name":"a.txt"}"""

    private fun chat(stepJson: String, promptJson: String): HubChatState {
        val raw =
            ZetaHubProtocol.parseObject(
                """{"seq":5,"base_seq":4,"full":false,"chat":{"conv_id":"r1/w1","backend":"r1",""" +
                    """"key":"c1","prompts":[{$promptJson}],""" +
                    """"items":[{"full":true,"items":[{"kind":"work","id":"w1","steps":[{$stepJson}]}]}]}}""",
            )
        return HubChatDecoder.decodeDelta(ZetaHubProtocol.decodeDelta(raw)).chat!!
    }

    @Test
    fun pushedToolLookIsIgnored() {
        val bare = chat(step, request)
        val pushed = chat("$step,$look", "$request,$requestLook")

        val bareStep = (bare.itemChanges.single().items.single() as WorkItem).steps.single()
        val pushedStep = (pushed.itemChanges.single().items.single() as WorkItem).steps.single()
        assertTrue(bareStep is ToolStep)
        assertEquals(bareStep, pushedStep)

        val barePrompt = bare.state.prompts.single()
        assertTrue(barePrompt is PermissionRequest)
        assertEquals(barePrompt, pushed.state.prompts.single())

        // 后台对话（bg.*、事件里的 prompts）走同一个解法
        val background =
            HubChatDecoder.decodeBackgroundInfo(
                ZetaHubProtocol.parseObject(
                    """{"conv_id":"r1/w2","prompts":[{$request,$requestLook}]}""",
                ),
            )!!
        assertEquals(barePrompt, background.prompts.single())
    }
}
