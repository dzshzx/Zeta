package com.dzshzx.zeta.core.harness

import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import java.util.Base64
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class ClaudeConfigCoreTest {
    private fun setup(
        harness: String = Harnesses.DEFAULT,
    ): Pair<HarnessConfigCore, InMemoryHubTransport> {
        val transport = InMemoryHubTransport()
        return HarnessConfigCore.of(transport, "r-1", harness) to transport
    }

    private fun InMemoryHubTransport.replyCore(
        handler: (method: String, params: JsonObject) -> String,
    ) {
        onCall("core") { envelope ->
            val method = envelope.str("method").orEmpty()
            val params = envelope.obj("params") ?: JsonObject(emptyMap())
            Json.parseToJsonElement(handler(method, params))
        }
    }

    private fun InMemoryHubTransport.lastCore(): Pair<String, JsonObject> {
        val envelope = calls("core").last().params
        return envelope.str("method").orEmpty() to
            (envelope.obj("params") ?: JsonObject(emptyMap()))
    }

    @Test
    fun rulesReadsWritesHandlesConflictsAndDeletes() {
        val (client, transport) = setup()
        transport.replyCore { method, params ->
            when (method) {
                "config.memory.read" ->
                    """
                    {
                      "instructions": {"path": "/h/.gemini/config/rules/AGENTS.md", "exists": false, "size": 0},
                      "projects": [{"key": "-h-proj", "label": "/h/proj", "count": 1, "default": true}],
                      "selected": "-h-proj",
                      "dir": "/h/proj/.agents/rules",
                      "index": {"path": "/h/proj/AGENTS.md", "exists": true, "size": 42},
                      "files": [{"path": "/h/proj/.agents/rules/role.md", "fileName": "role.md", "name": "Role", "description": "who", "type": "user", "size": 12}]
                    }
                    """
                        .trimIndent()
                "config.memory.readFile" -> """{"content":"回答用中文\n","sha":"abc123","exists":true}"""
                "config.memory.writeFile" ->
                    if (params.bool("force") == true) """{"sha":"forced-sha"}"""
                    else if (params.str("sha") == "stale") """{"conflict":true}"""
                    else """{"sha":"new-sha"}"""
                else -> "{}"
            }
        }

        val overview = client.rules("/h/proj", null)
        assertEquals(RulesProject("-h-proj", "/h/proj", 1, true), overview.projects.single())
        assertEquals("role.md", overview.files.single().fileName)
        val (_, readParams) = transport.lastCore()
        assertEquals(Harnesses.AGY, readParams.str("harness"))
        assertEquals("/h/proj", readParams.str("cwd"))
        assertEquals("", readParams.str("project"))

        assertEquals(
            TextDocument("回答用中文\n", "abc123", true),
            client.read("/h/.gemini/config/rules/AGENTS.md"),
        )
        transport.clearCalls()

        assertEquals("new-sha", client.write("/h/.gemini/config/rules/AGENTS.md", "v1", ""))
        val (_, normalWrite) = transport.lastCore()
        assertEquals("", normalWrite.str("sha"))
        assertEquals(false, normalWrite.bool("force"))

        assertNull(client.write("/h/.gemini/config/rules/AGENTS.md", "v2", "stale"))
        transport.clearCalls()

        assertEquals("forced-sha", client.write("/h/.gemini/config/rules/AGENTS.md", "v3", null))
        assertEquals(true, transport.lastCore().second.bool("force"))

        client.deleteRule("/h/proj/.agents/rules/role.md")
        assertEquals("config.memory.delete", transport.lastCore().first)
    }

    @Test
    fun skillsImportEncodesZipAndDecodesOutcomes() {
        val (client, transport) = setup()
        val payload = byteArrayOf(1, 2, 3, 4)
        transport.replyCore { method, params ->
            when (method) {
                "config.skills.import" ->
                    if (params.bool("replace") == true)
                        """{"name":"notes","exists":false,"replaced":true,"enabled":true}"""
                    else """{"name":"notes","exists":true,"existingDescription":"记笔记"}"""
                "config.skills.list" ->
                    """
                    {
                      "user": [{"name":"notes","title":"notes","description":"记笔记","enabled":true,"valid":true}]
                    }
                    """
                        .trimIndent()
                else -> "{}"
            }
        }

        assertEquals(
            SkillImport.Exists("notes", "记笔记"),
            client.importSkill("notes.zip", payload, replace = false),
        )
        val (_, importParams) = transport.lastCore()
        assertEquals("notes.zip", importParams.str("fileName"))
        assertEquals(Base64.getEncoder().encodeToString(payload), importParams.str("zip"))
        assertEquals(false, importParams.bool("replace"))

        assertEquals(
            SkillImport.Installed("notes", replaced = true, enabled = true),
            client.importSkill("notes.zip", payload, replace = true),
        )
        transport.clearCalls()

        val list = client.skills()
        assertEquals(listOf(SkillInfo("notes", "notes", "记笔记", true, true)), list.skills)

        client.setSkillEnabled(list.skills.single(), false)
        val (toggleMethod, toggleParams) = transport.lastCore()
        assertEquals("config.skills.setEnabled", toggleMethod)
        assertEquals(false, toggleParams.bool("enabled"))

        transport.clearCalls()
        client.deleteSkill("notes")
        assertEquals("notes", transport.lastCore().second.str("name"))
    }

    @Test
    fun subagentsSerializeOriginalAndDraftAndForwardErrors() {
        val (client, transport) = setup()
        transport.replyCore { method, _ ->
            when (method) {
                "config.agents.list" ->
                    """
                    [
                      {
                        "file": "team/reviewer.md",
                        "name": "reviewer",
                        "description": "Old",
                        "model": "pro",
                        "tools": ["read_file", "grep_search"],
                        "toolLabels": ["读取文件", "在文件中搜索"],
                        "prompt": "Review.",
                        "extraKeys": ["color"],
                        "sha": "s1",
                        "effort": "low"
                      }
                    ]
                    """
                        .trimIndent()
                "config.agents.save" -> """{"file":"team/checker.md"}"""
                else -> "{}"
            }
        }

        val original = client.agents().single()
        assertEquals("team/reviewer.md", original.file)
        assertEquals(listOf("read_file", "grep_search"), original.tools)
        assertEquals(listOf("读取文件", "在文件中搜索"), original.toolLabels)
        assertEquals("low", original.effort)
        transport.clearCalls()

        val savedFile =
            client.saveAgent(
                original,
                SubagentDraft("checker", "New", "pro", null, "Check.", "high"),
            )
        assertEquals("team/checker.md", savedFile)
        val (_, editParams) = transport.lastCore()
        assertEquals("team/reviewer.md", editParams.obj("original")?.str("file"))
        assertEquals(JsonNull, editParams.obj("draft")?.get("tools"))
        assertEquals("high", editParams.obj("draft")?.str("effort"))

        client.saveAgent(null, SubagentDraft("helper", "Helps", "", emptyList(), "Help."))
        val (_, createParams) = transport.lastCore()
        assertEquals(JsonNull, createParams["original"])
        assertEquals(
            emptyList<String>(),
            createParams.obj("draft")?.get("tools")?.jsonArray?.map {
                it.jsonPrimitive.content
            },
        )

        transport.onCall("core") { throw HubException("文件已被修改") }
        val conflict =
            assertThrows(ServeError::class.java) {
                client.saveAgent(original, SubagentDraft("checker", "x", "", emptyList(), "p"))
            }
        assertEquals("文件已被修改", conflict.message)
    }

    @Test
    fun permissionsEncodeQueryAndDecodeView() {
        val (client, transport) = setup()
        val viewJson =
            """
            {
              "rules": [
                {"behavior":"allow","rule":"command(git status)","malformed":false},
                {"behavior":"allow","rule":"command(","malformed":true}
              ],
              "builtin": [
                {"name":"run_command","label":"运行命令","rule":"run_command","own":"allow","more":true,"state":{"behavior":"allow","inherited":false,"specific":[{"behavior":"allow","rule":"command(git status)"}]}}
              ],
              "builtinBulk": {"enable":{"add":[],"remove":[]},"disable":{"add":[{"behavior":"deny","rule":"run_command"}],"remove":[]}},
              "servers": [{"name":"gh","rule":"mcp__gh","scope":"user","oauth":false,"state":{},"bulk":{}}],
              "serverTools": [{"name":"screen","label":"屏幕","rule":"mcp__phone__screen","more":false,"state":{"behavior":"ask","inherited":true,"specific":[]}}],
              "focus": {"name":"phone","rule":"mcp__phone","scope":"user","oauth":false,"state":{"behavior":"ask","inherited":false,"specific":[]},"bulk":{"enable":{},"disable":{"add":[{"behavior":"deny","rule":"mcp__phone"}],"remove":[]}}},
              "version": "v1"
            }
            """
                .trimIndent()
        transport.replyCore { _, _ -> viewJson }

        val query = PermissionsQuery("/h", "phone", listOf("screen", "tap"))
        val view = client.permissions(query)
        assertEquals(setOf(PermissionRule(PermissionBehavior.Allow, "command(")), view.malformed)
        assertEquals("mcp__phone", view.focus!!.rule)
        assertEquals("v1", view.version)
        assertTrue(view.serverTools.single().state.inherited)
        assertFalse(view.focus.bulk.disable.isEmpty)
        val (_, readParams) = transport.lastCore()
        assertEquals(Harnesses.AGY, readParams.str("harness"))
        assertEquals("phone", readParams.str("server"))
        assertEquals(
            listOf("screen", "tap"),
            readParams["tools"]?.jsonArray?.map { it.jsonPrimitive.content },
        )

        client.setToolPermission(query, "mcp__phone", PermissionBehavior.Ask)
        val (_, setParams) = transport.lastCore()
        assertEquals("mcp__phone", setParams.str("tool"))
        assertEquals("ask", setParams.str("behavior"))

        val oldRule = PermissionRule(PermissionBehavior.Ask, "Read(./.env)")
        val newRule = PermissionRule(PermissionBehavior.Deny, "Read(./.env)")
        client.replacePermissionRule(query, oldRule, newRule)
        val (_, replaceParams) = transport.lastCore()
        assertEquals("ask", replaceParams.obj("old")?.str("behavior"))
        assertEquals("deny", replaceParams.obj("new")?.str("behavior"))

        client.setGroupPermission(query, PermissionGroup(server = "phone"), enable = false)
        val (_, bulkParams) = transport.lastCore()
        assertEquals("phone", bulkParams.obj("group")?.str("server"))
        assertEquals(false, bulkParams.bool("enable"))
    }

    @Test
    fun harnessExtensionsCoreForwardsHarnessAndParsesHooksDisabled() {
        val transport = InMemoryHubTransport()
        transport.replyCore { _, _ ->
            """{"userPath":"/h/.codex/hooks.json","disabled":true,"hooks":[{"name":"h1","scope":"user","enabled":true,"event":"PreToolUse","command":"echo hi","rev":"r1"}]}"""
        }
        val codexClient = HarnessExtensionsCore.of(transport, "r-1", Harnesses.CODEX)
        val view = codexClient.hooks("/work")
        assertTrue(view.disabled)
        assertEquals(1, view.hooks.size)
        val (method, params) = transport.lastCore()
        assertEquals("config.hooks.read", method)
        assertEquals(Harnesses.CODEX, params.str("harness"))
        assertEquals("/work", params.str("cwd"))

        // 编辑、删除都带回读到的 rev，核心据此认出条目被改过或挪了位置
        val hook = view.hooks.single()
        codexClient.saveHook(
            "/work",
            HarnessHookDraft(
                originalName = hook.name,
                name = hook.name,
                scope = hook.scope,
                enabled = true,
                event = hook.event,
                command = "echo new",
                originalRev = hook.rev,
            ),
        )
        assertEquals("r1", transport.lastCore().second.obj("draft")?.str("originalRev"))
        codexClient.deleteHook("/work", hook.scope, hook.name, hook.rev)
        assertEquals("r1", transport.lastCore().second.str("rev"))

        val agyClient = HarnessExtensionsCore.of(transport, "r-1", Harnesses.AGY)
        agyClient.setHookEnabled("/work", "user", "*", false)
        val (toggleMethod, toggleParams) = transport.lastCore()
        assertEquals("config.hooks.setEnabled", toggleMethod)
        assertEquals(Harnesses.AGY, toggleParams.str("harness"))
        assertEquals("*", toggleParams.str("name"))
        assertEquals(false, toggleParams.bool("enabled"))

        transport.replyCore { _, _ ->
            """[{"name":"demo@market","version":"2.0.0","description":"Updated","enabled":true,"source":"market","updatable":true},{"name":"local-only","version":"0.1.0","enabled":true,"updatable":false},{"name":"legacy","version":"1.0.0","enabled":true}]"""
        }
        val updatedPlugins = codexClient.updatePlugin("demo@market")
        assertEquals(3, updatedPlugins.size)
        assertEquals("demo@market", updatedPlugins[0].name)
        assertEquals("2.0.0", updatedPlugins[0].version)
        assertTrue(updatedPlugins[0].enabled)
        assertTrue(updatedPlugins[0].updatable)
        assertFalse(updatedPlugins[1].updatable)
        assertTrue("旧版核心缺省 updatable 时应默认视为可更新", updatedPlugins[2].updatable)
        val (updateMethod, updateParams) = transport.lastCore()
        assertEquals("config.plugins.update", updateMethod)
        assertEquals(Harnesses.CODEX, updateParams.str("harness"))
        assertEquals("demo@market", updateParams.str("name"))
    }

    @Test
    fun mcpEncodesRequestsDecodesStatusAndTrimsToken() {
        val (client, transport) = setup()
        transport.replyCore { method, _ ->
            when (method) {
                "config.mcp.list" ->
                    """
                    [
                      {"name":"local","scope":"user","type":"stdio","command":"/bin/c","args":["mcp"],"envKeys":["K"],"shadowedBy":""},
                      {"name":"remote","scope":"user","type":"http","url":"https://a.invalid","bearer":true,"shadowedBy":"project"}
                    ]
                    """
                        .trimIndent()
                "config.mcp.status" ->
                    """
                    {
                      "servers": {"user/remote": {"state": "connected", "issue": ""}}
                    }
                    """
                        .trimIndent()
                "config.mcp.tools" -> """[{"name":"x_read","description":"读"}]"""
                else -> "{}"
            }
        }

        val servers = client.mcpServers("/h")
        assertNull(servers[0].shadowedBy)
        assertEquals("project", servers[1].shadowedBy)
        assertTrue(servers[1].bearer)

        val status = client.mcpStatus("/h")
        assertEquals("connected", status.of("user", "remote")?.state)

        assertEquals(listOf("x_read"), client.mcpTools("user", "local", "/h").map { it.name })
        transport.clearCalls()

        client.setMcpToken(servers[1], "/h", "  tok-1  ")
        val (tokenMethod, tokenParams) = transport.lastCore()
        assertEquals("config.mcp.setToken", tokenMethod)
        assertEquals("tok-1", tokenParams.str("token"))

        client.addStdioServerForm("s", "/bin/x", "a 'b c'", "E=1")
        val (stdioMethod, stdioParams) = transport.lastCore()
        assertEquals("config.mcp.addStdio", stdioMethod)
        assertEquals("a 'b c'", stdioParams.str("argsText"))
        assertEquals("E=1", stdioParams.str("envText"))
    }

    @Test
    fun mcpNamesSanitizeServerAndToolNames() {
        assertEquals("mcp__phone", McpNames.server("phone"))
        assertEquals("mcp__phone__schedule_list", McpNames.tool("phone", "schedule_list"))
        assertEquals("mcp__zeta-phone-use", McpNames.server("zeta-phone-use"))
        assertEquals(
            "mcp__zeta-phone-use__schedule_list",
            McpNames.tool("zeta-phone-use", "schedule_list"),
        )
        assertEquals("mcp__my_server__ping", McpNames.tool("my.server", "ping"))
    }

    @Test
    fun phoneMcpStatusInstallAndUninstallEncodeAndDecode() {
        val (client, transport) = setup(Harnesses.AGY)
        val statusJson =
            """
            {
              "command": "/home/u/.cache/zeta/bin/zeta-phone-use",
              "binaryReady": true,
              "cachedTools": 28,
              "harnesses": [
                {"harness": "agy", "cliInstalled": true, "configured": true, "command": "/home/u/.cache/zeta/bin/zeta-phone-use", "upToDate": true, "legacyRulesCount": 2, "action": "installed"},
                {"harness": "codex", "cliInstalled": false, "configured": false, "upToDate": false, "error": "cli missing"}
              ]
            }
            """
                .trimIndent()
        transport.replyCore { _, _ -> statusJson }

        val status = client.phoneMcpStatus()
        assertEquals("/home/u/.cache/zeta/bin/zeta-phone-use", status.command)
        assertTrue(status.binaryReady)
        assertEquals(28, status.cachedTools)
        assertEquals(2, status.harnesses.size)
        assertEquals(2, status.harnesses[0].legacyRulesCount)
        assertEquals("installed", status.harnesses[0].action)
        assertEquals("cli missing", status.harnesses[1].error)
        val (statusMethod, statusParams) = transport.lastCore()
        assertEquals("config.phone_mcp.status", statusMethod)
        assertNull("主机级 RPC 不得附加 harness 参数", statusParams.str("harness"))

        client.installPhoneMcp()
        val (installAllMethod, installAllParams) = transport.lastCore()
        assertEquals("config.phone_mcp.install", installAllMethod)
        assertNull(installAllParams["harnesses"])
        assertNull(installAllParams.str("harness"))

        client.installPhoneMcp(listOf(Harnesses.AGY, Harnesses.CODEX))
        val (installSomeMethod, installSomeParams) = transport.lastCore()
        assertEquals("config.phone_mcp.install", installSomeMethod)
        assertEquals(
            listOf(Harnesses.AGY, Harnesses.CODEX),
            installSomeParams["harnesses"]?.jsonArray?.map { it.jsonPrimitive.content },
        )

        client.uninstallPhoneMcp(listOf(Harnesses.AGY))
        val (uninstallMethod, uninstallParams) = transport.lastCore()
        assertEquals("config.phone_mcp.uninstall", uninstallMethod)
        assertEquals(
            listOf(Harnesses.AGY),
            uninstallParams["harnesses"]?.jsonArray?.map { it.jsonPrimitive.content },
        )
    }
}
