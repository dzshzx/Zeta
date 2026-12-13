package com.dzshzx.zeta.core

import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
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

        val item = chatItemOf(raw) as WorkItem
        val step = item.steps.single() as ToolStep
        assertEquals("a1b2c3d4", step.look.detailVer)

        val serialized = chatItemJson(item)
        val roundTripped = chatItemOf(serialized) as WorkItem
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
        val emptyStep = (chatItemOf(emptyVerRaw) as WorkItem).steps.single() as ToolStep
        assertEquals("", emptyStep.look.detailVer)

        val directLook =
            ToolLook.of(
                buildJsonObject {
                    put("icon", "terminal")
                    put("title", "MCP")
                    put("has_detail", true)
                    put("result_in_detail", true)
                    put("detail_ver", "deadbeef")
                },
            )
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
}
