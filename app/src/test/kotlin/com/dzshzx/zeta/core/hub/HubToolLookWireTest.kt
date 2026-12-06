package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WorkItem
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 中枢发来的工具步骤和工具确认带着核心算好的样子（icon、title、title_code、title_args、phone_tool、phone_args），手机版照着画：
 * 步骤、确认（聊天窗格的和后台对话的）都读出这几项，没带时是空的样子。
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
            """"input":{"file_path":"/w/a.txt","content":"x"},"notice":"Zeta 请求使用 Write""""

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

        // 后台对话（bg.*、事件里的 prompts）走同一个解法
        val background =
            HubChatDecoder.decodeBackgroundInfo(
                ZetaHubProtocol.parseObject(
                    """{"conv_id":"r1/w2","prompts":[{$request,$requestLook}]}""",
                ),
            )!!
        assertEquals(writeLook, (background.prompts.single() as PermissionRequest).look)

        // 没带样子时是空的样子
        val bare = chat(step, request)
        assertEquals(ToolLook(), stepOf(bare).look)
        assertEquals(ToolLook(), (bare.state.prompts.single() as PermissionRequest).look)
    }
}
