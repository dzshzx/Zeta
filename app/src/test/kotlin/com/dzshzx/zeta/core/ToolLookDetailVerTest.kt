package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.wire.ChatItemWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.ToolLookWire
import com.dzshzx.zeta.core.hub.wire.WorkStepWire
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class ToolLookDetailVerTest {
    @Test
    fun toolLookDetailVerRoundTripsThroughChatItemJson() {
        val raw = buildJsonObject {
            put("kind", "work")
            put("id", "w1")
            put(
                "steps",
                buildJsonArray {
                    add(
                        buildJsonObject {
                            put("kind", "tool")
                            put("id", "s1")
                            put("name", "mcp__srv__run")
                            put("status", "success")
                            put("has_detail", true)
                            put("result_in_detail", true)
                            put("detail_ver", "a1b2c3d4")
                            put("icon", "terminal")
                            put("title", "Run background task")
                        },
                    )
                },
            )
        }

        val item =
            HubWireJson.decode(ChatItemWire.serializer(), raw, "chat_item").toChatItem() as WorkItem
        val step = item.steps.single() as ToolStep
        assertEquals("a1b2c3d4", step.look.detailVer)

        val serialized = chatItemJson(item)
        val roundTripped =
            HubWireJson.decode(ChatItemWire.serializer(), serialized, "chat_item").toChatItem()
                as WorkItem
        val roundTrippedStep = roundTripped.steps.single() as ToolStep
        assertEquals("a1b2c3d4", roundTrippedStep.look.detailVer)

        val emptyVerRaw = buildJsonObject {
            put("kind", "work")
            put("id", "w2")
            put(
                "steps",
                buildJsonArray {
                    add(
                        buildJsonObject {
                            put("kind", "tool")
                            put("id", "s2")
                            put("name", "Read")
                            put("status", "success")
                        },
                    )
                },
            )
        }
        val emptyStep =
            (HubWireJson.decode(ChatItemWire.serializer(), emptyVerRaw, "chat_item").toChatItem()
                    as WorkItem)
                .steps
                .single() as ToolStep
        assertEquals("", emptyStep.look.detailVer)

        val directLook =
            HubWireJson.decode(
                    ToolLookWire.serializer(),
                    buildJsonObject {
                        put("icon", "terminal")
                        put("title", "MCP")
                        put("has_detail", true)
                        put("result_in_detail", true)
                        put("detail_ver", "deadbeef")
                    },
                    "tool_look",
                )
                .toToolLook()
        assertEquals("deadbeef", directLook.detailVer)
    }

    @Test
    fun toolDetailCacheKeysIsolateDetailVerUpdatesForSameStepAndStatus() {
        val cache = ToolDetailCache()
        val k1 =
            ToolDetailCacheKey(
                langTag = "zh-CN",
                subagentId = "",
                stepId = "mcp-1",
                promptId = "",
                resultInDetail = true,
                detailVer = "v1",
            )
        val k2 =
            ToolDetailCacheKey(
                langTag = "zh-CN",
                subagentId = "",
                stepId = "mcp-1",
                promptId = "",
                resultInDetail = true,
                detailVer = "v2",
            )

        cache.put(k1, ToolDetailData(text = "interim queued report"))
        assertEquals("interim queued report", cache.get(k1)?.text)
        assertNull(cache.get(k2))

        cache.put(k2, ToolDetailData(text = "final background report"))
        assertEquals("final background report", cache.get(k2)?.text)
        assertNotNull(cache.get(k1))
    }

    @Test
    fun strictContractCoversToolLookAndWorkStepDetailVerWire() {
        val lookWire =
            HubWireJson.strictContractJson.decodeFromString(
                ToolLookWire.serializer(),
                """
                {
                  "icon": "terminal",
                  "title": "运行测试",
                  "title_code": "toolRun",
                  "title_args": {"cmd": "go test"},
                  "phone_tool": "screen",
                  "phone_args": {"display": "main"},
                  "path": "/w/a.kt",
                  "act": "run",
                  "hint": "耗时 2s",
                  "outcome": "ok",
                  "has_detail": true,
                  "result_in_detail": true,
                  "detail_ver": "cafe1234",
                  "swarm": true,
                  "live_output": true,
                  "exit_code": 2,
                  "file_activity": {"kind": "read", "start_line": 1, "end_line": 20, "total_lines": 80},
                  "gui_needs_user": true,
                  "gui_standby_id": "standby-1",
                  "gui_standby_name": "微信"
                }
                """
                    .trimIndent(),
            )
        val look = lookWire.toToolLook()
        assertEquals("cafe1234", look.detailVer)
        assertTrue(look.hasDetail)
        assertTrue(look.resultInDetail)
        assertTrue(look.liveOutput)
        assertEquals(2, look.exitCode)
        assertEquals(FileActivityKind.Read, look.fileActivity?.kind)
        assertTrue(look.guiNeedsUser)
        assertEquals("standby-1", look.guiStandbyId)
        assertEquals("微信", look.guiStandbyName)

        val stepWire =
            HubWireJson.strictContractJson.decodeFromString(
                WorkStepWire.serializer(),
                """{"kind":"tool","id":"s-strict","name":"Bash","status":"failed","has_detail":true,"result_in_detail":true,"detail_ver":"babe5678","exit_code":1,"live_output":true}""",
            )
        val step = stepWire.toWorkStep() as ToolStep
        assertEquals("babe5678", step.look.detailVer)
        assertEquals(1, step.look.exitCode)

        assertThrows(SerializationException::class.java) {
            HubWireJson.strictContractJson.decodeFromString(
                ToolLookWire.serializer(),
                """{"icon":"terminal","detail_ver":"v1","drift":1}""",
            )
        }
        assertThrows(SerializationException::class.java) {
            HubWireJson.strictContractJson.decodeFromString(
                WorkStepWire.serializer(),
                """{"kind":"tool","id":"s1","detail_ver":"v1","drift":1}""",
            )
        }
    }
}
