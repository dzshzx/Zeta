package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.conv.replyJson
import com.dzshzx.zeta.core.conv.userPromptOf
import com.dzshzx.zeta.core.hub.HubChatDecoder
import com.dzshzx.zeta.core.hub.HubConvParams
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.ChatItemWire
import com.dzshzx.zeta.core.hub.wire.ChatWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.ui.Fixtures
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class AgyNativeAndColdStartTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun coldStartNeverRequestsClaudeBeforeOrAfterRemoteSettings() {
        val transport =
            InMemoryHubTransport()
                .installDefaultConvHandlers()
                .onCall("harnesscfg.models") {
                    Json.parseToJsonElement("""{"source":"harness","models":[]}""")
                }
                .onCall("harnesscfg.defaults") {
                    Json.parseToJsonElement(
                        """{"defaults":{"model":"gemini-4-neon"},"local":{"autoTitle":true,"cwd":"/w"}}""",
                    )
                }
        testDeviceHarness(app, transport = transport).use { h ->
            assertEquals(Harnesses.AGY, h.deviceSettings.defaultHarness(Fixtures.workstation.id))
            // 冷启动同步前切换或请求不允许发送 "claude"
            h.deviceSettings.followBackend(Fixtures.workstation.id)
            h.deviceSettings.refreshHarnessDefaults(Fixtures.workstation.id, "claude")
            h.deviceSettings.refreshModelChoices(Fixtures.workstation.id, "claude")
            joinThreadsNamed("zeta-defaults")
            joinThreadsNamed("zeta-models")
            val allHarnesses =
                (transport.calls("harnesscfg.defaults") + transport.calls("harnesscfg.models"))
                    .mapNotNull { it.params.str("harness") }
            assertFalse("冷启动绝不能发送 claude：$allHarnesses", "claude" in allHarnesses)
        }
    }

    @Test
    fun decodesAllSevenAgyNativeCapabilitiesLosslessly() {
        // 1, 2, 4: config_options + mode.native + thought_tokens + stop_reason + 6 态 todos &
        // priority
        val chatObj =
            HubWireJson.parseObject(
                """
                {
                  "conv_id": "c-agy",
                  "backend": "r-1",
                  "harness": "agy",
                  "connected": true,
                  "stop_reason": "max_tokens",
                  "conv_mode": {"user": "plan", "process": "default", "shown": "plan", "native": "review_plan"},
                  "config_options": [
                    {
                      "id": "thought_level",
                      "category": "reasoning",
                      "name": "Thinking",
                      "current_value": "high",
                      "options": [{"value": "low", "name": "Low"}, {"value": "high", "name": "High"}]
                    }
                  ],
                  "todos": [
                    {"key": "1", "content": "Pending", "status": "pending", "priority": "high"},
                    {"key": "2", "content": "Working", "active_form": "Running", "status": "in_progress", "priority": "medium"},
                    {"key": "3", "content": "Done", "status": "completed", "priority": "low"},
                    {"key": "4", "content": "Broken", "status": "failed", "priority": "high"},
                    {"key": "5", "content": "Stopped", "status": "cancelled"},
                    {"key": "6", "content": "Bypassed", "status": "skipped"}
                  ],
                  "composer": {
                    "usage": {
                      "thought_tokens": "1.2K",
                      "total_thought_tokens": 1200,
                      "turns": [{"n": 1, "thought_tokens": 1200, "duration": "2s"}]
                    }
                  }
                }
                """
                    .trimIndent(),
            )
        val decoded =
            HubChatDecoder.fromChatWire(
                HubWireJson.decode(ChatWire.serializer(), chatObj, "chat"),
                isDelta = false,
            )
        assertEquals("max_tokens", decoded.state.stopReason)
        assertEquals("review_plan", decoded.state.mode.native)
        assertEquals(1, decoded.state.configOptions.size)
        assertEquals("thought_level", decoded.state.configOptions.single().id)
        assertEquals("high", decoded.state.configOptions.single().currentValue)
        assertEquals("1.2K", decoded.state.usage.thoughtTokens)
        assertEquals(1200L, decoded.state.usage.totalThoughtTokens)
        assertEquals(1200L, decoded.state.usage.turns.single().thoughtTokens)

        val todos = checkNotNull(decoded.state.todos)
        assertEquals(
            listOf(
                TodoStatus.Pending,
                TodoStatus.InProgress,
                TodoStatus.Completed,
                TodoStatus.Failed,
                TodoStatus.Cancelled,
                TodoStatus.Skipped,
            ),
            todos.entries.map { it.status },
        )
        assertEquals("high", todos.entries[0].priority)
        assertEquals(1, todos.failed)
        assertFalse(todos.allDone)

        // 增量省略 config_options 时保留原值
        val omittedDelta =
            HubChatDecoder.fromChatWire(
                HubWireJson.decode(
                    ChatWire.serializer(),
                    buildJsonObject {
                        put("conv_id", "c-agy")
                        put("backend", "r-1")
                        put("harness", "agy")
                    },
                    "chat",
                ),
                isDelta = true,
            )
        val merged = omittedDelta.mergeState(decoded.state)
        assertEquals(decoded.state.configOptions, merged.configOptions)

        // 2 & 3: ThinkingStep.thoughtTokens + ToolStatus.InProgress + diffs[] + locations[] +
        // terminals[]
        val workObj =
            Json.parseToJsonElement(
                    """
                    {
                      "kind": "work",
                      "id": "w1",
                      "steps": [
                        {"kind": "thinking", "id": "th1", "text": "plan", "running": false, "thought_tokens": 480},
                        {
                          "kind": "tool",
                          "id": "tl1",
                          "name": "run_command",
                          "status": "in_progress",
                          "diffs": [
                            {"path": "a.kt", "added": 2, "removed": 1},
                            {"path": "b.kt", "created": true, "added": 5}
                          ],
                          "locations": [{"path": "a.kt", "line": 42}],
                          "terminals": [{"terminal_id": "term-1", "command": "go test", "output": "ok", "running": true}]
                        }
                      ]
                    }
                    """
                        .trimIndent(),
                )
                .jsonObject
        val work =
            HubWireJson.decode(ChatItemWire.serializer(), workObj, "chat_item").toChatItem()
                as WorkItem
        val thinking = work.steps[0] as ThinkingStep
        assertEquals(480L, thinking.thoughtTokens)
        val tool = work.steps[1] as ToolStep
        assertEquals(ToolStatus.InProgress, tool.status)
        assertTrue(tool.running)
        assertEquals(listOf("a.kt", "b.kt"), tool.diffs.map { it.path })
        assertEquals(listOf(ToolLocation("a.kt", 42)), tool.locations)
        assertEquals("a.kt", tool.filePath)
        assertEquals("term-1", tool.terminals.single().terminalId)
        assertTrue(tool.terminals.single().running)

        // 5: 动态多选项 request_permission + option_id 回传
        val permPrompt =
            userPromptOf(
                Json.parseToJsonElement(
                        """
                        {
                          "kind": "permission",
                          "request_id": "req-1",
                          "tool_name": "run_command",
                          "locations": [{"path": "build.gradle.kts", "line": 10}],
                          "options": [
                            {"option_id": "allow_once", "name": "Allow once", "kind": "allow_once"},
                            {"option_id": "allow_always", "name": "Always allow", "kind": "allow_always"},
                            {"option_id": "reject_once", "name": "Reject", "kind": "reject_once"}
                          ]
                        }
                        """
                            .trimIndent(),
                    )
                    .jsonObject,
            )
                as PermissionRequest
        assertEquals(3, permPrompt.options.size)
        assertEquals("allow_always", permPrompt.options[1].optionId)
        assertTrue(permPrompt.options[1].isAlways)
        assertTrue(permPrompt.options[2].isReject)
        assertEquals(listOf(ToolLocation("build.gradle.kts", 10)), permPrompt.locations)

        val encodedReply = replyJson(PermissionReply.SelectOption("allow_always"))
        assertEquals("select_option", encodedReply.str("kind"))
        assertEquals("allow_always", encodedReply.str("option_id"))
        val answerParams =
            HubConvParams.answerParams("req-1", PermissionReply.SelectOption("allow_always"))
        assertEquals("allow_always", answerParams["reply"]!!.jsonObject.str("option_id"))

        // 6: 结构化 JSON-Schema elicitation
        val elicit =
            userPromptOf(
                Json.parseToJsonElement(
                        """
                        {
                          "kind": "elicitation",
                          "request_id": "el-1",
                          "server": "mcp-db",
                          "message": "Provide credentials",
                          "requested_schema": {"type": "object", "properties": {"token": {"type": "string"}}}
                        }
                        """
                            .trimIndent(),
                    )
                    .jsonObject,
            )
                as ElicitationRequest
        assertNotNull(elicit.requestedSchema)
        assertEquals("object", elicit.requestedSchema!!.str("type"))
    }
}
