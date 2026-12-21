package com.dzshzx.zeta.ui.tasks

import com.dzshzx.zeta.core.hub.HubSwarmDecoder
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class SwarmDashboardPolicyTest {
    @Test
    fun decideRequestOnlyAllowsRootDashboardGet() {
        assertEquals(
            SwarmDashboardPolicy.RequestDecision.ServeDashboard,
            SwarmDashboardPolicy.decideRequest("https://zeta-swarm.local/", "GET"),
        )
        assertEquals(
            SwarmDashboardPolicy.RequestDecision.ServeDashboard,
            SwarmDashboardPolicy.decideRequest("https://zeta-swarm.local", "get"),
        )
        assertEquals(
            SwarmDashboardPolicy.RequestDecision.BlockForbidden,
            SwarmDashboardPolicy.decideRequest("https://zeta-swarm.local/", "POST"),
        )
        assertEquals(
            SwarmDashboardPolicy.RequestDecision.BlockForbidden,
            SwarmDashboardPolicy.decideRequest("https://zeta-swarm.local/app.js", "GET"),
        )
        assertEquals(
            SwarmDashboardPolicy.RequestDecision.BlockForbidden,
            SwarmDashboardPolicy.decideRequest("https://example.com/", "GET"),
        )
        assertEquals(
            SwarmDashboardPolicy.RequestDecision.BlockForbidden,
            SwarmDashboardPolicy.decideRequest("http://zeta-swarm.local/", "GET"),
        )
        assertEquals(
            SwarmDashboardPolicy.RequestDecision.BlockForbidden,
            SwarmDashboardPolicy.decideRequest("file:///etc/passwd", "GET"),
        )
    }

    @Test
    fun parseOpenMemberActionDecodesValidIdsAndRejectsOthers() {
        assertEquals(
            "conv-alpha-1",
            SwarmDashboardPolicy.parseOpenMemberAction("zeta-action://open-member?id=conv-alpha-1"),
        )
        assertEquals(
            "sub/42",
            SwarmDashboardPolicy.parseOpenMemberAction(
                "ZETA-ACTION://OPEN-MEMBER?foo=1&id=sub%2F42",
            ),
        )
        assertEquals(
            "agent+1",
            SwarmDashboardPolicy.parseOpenMemberAction("zeta-action://open-member?id=agent+1"),
        )
        assertNull(
            SwarmDashboardPolicy.parseOpenMemberAction("zeta-action://open-member:8080?id=conv-1"),
        )
        assertNull(
            SwarmDashboardPolicy.parseOpenMemberAction("zeta-action://user@open-member?id=conv-1"),
        )
        assertNull(
            SwarmDashboardPolicy.parseOpenMemberAction("zeta-action://open-member/extra?id=conv-1"),
        )
        assertNull(SwarmDashboardPolicy.parseOpenMemberAction("zeta-action://open-member?id="))
        assertNull(SwarmDashboardPolicy.parseOpenMemberAction("zeta-action://other?id=conv-1"))
        assertNull(SwarmDashboardPolicy.parseOpenMemberAction("https://example.com/?id=conv-1"))
        assertNull(SwarmDashboardPolicy.parseOpenMemberAction("javascript:alert(1)"))
    }

    @Test
    fun buildUpdateScriptEscapesSeparatorsAndClosingTag() {
        val script =
            SwarmDashboardPolicy.buildUpdateScript(
                """{"title":"a</script>\u2028b\u2029c"}""",
                dark = true,
            )
        assertTrue(script.startsWith("window.__zetaSwarmUpdate && window.__zetaSwarmUpdate("))
        assertTrue(script.endsWith(", true);"))
        assertTrue(script.contains("<\\/script>"))
        assertTrue(!script.contains("\u2028"))
        assertTrue(!script.contains("\u2029"))
    }

    @Test
    fun hubSwarmDecoderExtractsDashboardJsonLazily() {
        val raw =
            """
            {
              "watched": true,
              "loaded": true,
              "rev": 3,
              "title": "Mobile Swarm",
              "dashboard": {
                "locale": "zh-Hans",
                "loaded": true,
                "progress": {"total": 1, "working": 1, "percent": 50},
                "members": [
                  {
                    "name": "alpha",
                    "model": "gemini-neon",
                    "workspaceMode": "share",
                    "workspace": "/repo/alpha",
                    "channels": ["main", "review"],
                    "posts": 9,
                    "conversationId": "conv-alpha"
                  }
                ]
              }
            }
            """
                .trimIndent()
        val page = HubSwarmDecoder.decodeSwarmPage(Json.parseToJsonElement(raw).jsonObject)
        assertTrue(page.hasDashboard)
        val dashJson = page.resolveDashboardJson()
        assertTrue(dashJson.contains("\"progress\""))
        assertTrue(dashJson.contains("gemini-neon"))
        assertTrue(dashJson.contains("/repo/alpha"))
    }
}
