package com.dzshzx.zeta.ui.setup

import com.dzshzx.zeta.core.DEFAULT_CORE_TIMEOUT_MS
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.core.claude.PermissionBehavior
import com.dzshzx.zeta.core.claude.PermissionRule
import com.dzshzx.zeta.core.claude.PermissionsQuery
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Test

/** 验证核心下发的批量权限确认摘要、版本并发校验透传、MCP 展示终态与原始表单参数透传。 */
class BulkMessageTest {
    @Test
    fun permissionsParsesVersionAndBulkSummaryAndForwardsExpectedVersion() {
        var sentMethod = ""
        var sentParams = JsonObject(emptyMap())
        var sentTimeout = 0L
        val core = ClaudeConfigCore { method, params, timeoutMs ->
            sentMethod = method
            sentParams = params
            sentTimeout = timeoutMs
            Json.parseToJsonElement(
                """
                {
                  "version": "sha256:abc123",
                  "rules": [],
                  "builtin": [],
                  "builtinBulk": {
                    "enable": {"add": [], "remove": [], "summary": ""},
                    "disable": {
                      "add": [{"behavior": "deny", "rule": "Bash"}],
                      "remove": [],
                      "summary": "添加到拒绝（1 条）：Bash\n\n关闭后，Zeta 将无法读写文件或执行命令。"
                    }
                  },
                  "servers": [],
                  "serverTools": []
                }
                """
                    .trimIndent(),
            )
        }

        val view =
            core.addPermissionRule(
                PermissionsQuery(cwd = "/repo", expectedVersion = "sha256:prev"),
                PermissionRule(PermissionBehavior.Allow, "Read"),
            )
        assertEquals("config.permissions.add", sentMethod)
        assertEquals("sha256:prev", sentParams["expectedVersion"]?.jsonPrimitive?.content)
        assertEquals(DEFAULT_CORE_TIMEOUT_MS, sentTimeout)
        assertEquals("sha256:abc123", view.version)
        assertEquals(
            "添加到拒绝（1 条）：Bash\n\n关闭后，Zeta 将无法读写文件或执行命令。",
            view.builtinBulk.disable.summary,
        )
    }

    @Test
    fun mcpParsesTerminalStateAndForwardsRawFormText() {
        var sentParams = JsonObject(emptyMap())
        val core = ClaudeConfigCore { method, params, _ ->
            sentParams = params
            if (method == "config.mcp.list") {
                Json.parseToJsonElement(
                    """
                    [{
                      "name": "gh",
                      "scope": "user",
                      "type": "stdio",
                      "command": "npx",
                      "shadowedBy": "local",
                      "state": {"state": "shadowed", "issue": "被「仅默认工作目录」中的同名服务器覆盖"}
                    }]
                    """
                        .trimIndent(),
                )
            } else {
                JsonObject(emptyMap())
            }
        }

        val servers = core.mcpServers("/repo")
        assertEquals(1, servers.size)
        assertNotNull(servers[0].state)
        assertEquals("shadowed", servers[0].state?.state)
        assertEquals("被「仅默认工作目录」中的同名服务器覆盖", servers[0].state?.issue)

        core.addStdioServerForm("srv", "npx", "-y @pkg/a \"hello world\"", "A=1\nB=2")
        assertEquals("srv", sentParams["name"]?.jsonPrimitive?.content)
        assertEquals("npx", sentParams["command"]?.jsonPrimitive?.content)
        assertEquals("-y @pkg/a \"hello world\"", sentParams["argsText"]?.jsonPrimitive?.content)
        assertEquals("A=1\nB=2", sentParams["envText"]?.jsonPrimitive?.content)
    }
}
