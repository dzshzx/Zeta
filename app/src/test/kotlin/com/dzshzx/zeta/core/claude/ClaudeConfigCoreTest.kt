package com.dzshzx.zeta.core.claude

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.shots.Fixtures
import java.util.Base64
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * [ClaudeConfigCore] 协议封装与反序列化单元测试（经 [FakeCore] 拦截，不拉起真实 `zeta-helper`； 文件读写、ZIP 校验、权限算法与 MCP 交互由
 * `helper/claudecfg` 的 Go 测试锁定）。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class ClaudeConfigCoreTest {
    private fun setup(
        harness: String = Harnesses.DEFAULT,
    ): Pair<ClaudeConfigCore, FakeCore> {
        val app = ApplicationProvider.getApplicationContext<Application>()
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        return ClaudeConfigCore.of(hub, Backends.LOCAL, harness) to core
    }

    @Test
    fun defaultsEncodeParamsDecodeResponseAndForwardHarness() {
        val (client, core) = setup()
        val defaultsJson =
            """
            {
              "model": "claude-opus-5-5",
              "permissionMode": "bypassPermissions",
              "efforts": [{"model": "claude-opus-5-5", "level": "high"}],
              "effort": "low",
              "compactWindow": 400000
            }
            """
                .trimIndent()
        core.respond = { defaultsJson }

        val parsed = client.defaults()
        assertEquals(
            ClaudeDefaults(
                model = "claude-opus-5-5",
                permissionMode = "bypassPermissions",
                efforts = mapOf("claude-opus-5-5" to "high"),
                effort = "low",
                compactWindow = 400_000L,
            ),
            parsed,
        )
        assertNull(core.calls.poll()!!.str("harness"))

        client.setDefaultModel(null)
        assertEquals("", core.calls.poll()!!.str("value"))

        client.setDefaultPermissionMode("plan")
        assertEquals("plan", core.calls.poll()!!.str("value"))

        client.setDefaultEffort("claude-opus-5-5", null)
        val effortCall = core.calls.poll()!!
        assertEquals("config.defaults.setEffort", effortCall.method)
        assertEquals("claude-opus-5-5", effortCall.str("model"))
        assertEquals("", effortCall.str("value"))

        client.setCompactWindow(null)
        assertEquals(0L, core.calls.poll()!!.params.long("value"))

        core.respond = { throw ServeError("上下文窗口最小为 100000") }
        val err = assertThrows(ServeError::class.java) { client.setCompactWindow(50_000) }
        assertEquals("上下文窗口最小为 100000", err.message)

        val (agy, agyCore) = setup(Harnesses.AGY)
        agyCore.respond = { """{"permissionMode":"auto","toolPermission":"always-proceed"}""" }
        val agyDefaults = agy.setDefaultToolPermission("always-proceed")
        assertEquals("auto", agyDefaults.permissionMode)
        assertEquals("always-proceed", agyDefaults.toolPermission)
        val agyCall = agyCore.calls.poll()!!
        assertEquals("config.defaults.setToolPermission", agyCall.method)
        assertEquals(Harnesses.AGY, agyCall.str("harness"))
        assertEquals("always-proceed", agyCall.str("value"))
    }

    @Test
    fun memoryReadsWritesHandlesConflictsAndDeletes() {
        val (client, core) = setup()
        core.respond = { call ->
            when (call.method) {
                "config.memory.read" ->
                    """
                    {
                      "autoMemory": true,
                      "forcedOff": false,
                      "customDir": "",
                      "instructions": {"path": "/h/.claude/CLAUDE.md", "exists": false, "size": 0},
                      "projects": [{"key": "-h-proj", "label": "/h/proj", "count": 1, "default": true}],
                      "selected": "-h-proj",
                      "dir": "/h/.claude/projects/-h-proj/memory",
                      "index": {"path": "/h/.claude/projects/-h-proj/memory/MEMORY.md", "exists": true, "size": 42},
                      "files": [{"path": "/h/.claude/projects/-h-proj/memory/role.md", "fileName": "role.md", "name": "Role", "description": "who", "type": "user", "size": 12}]
                    }
                    """
                        .trimIndent()
                "config.memory.readFile" -> """{"content":"回答用中文\n","sha":"abc123","exists":true}"""
                "config.memory.writeFile" ->
                    if (call.params.bool("force") == true) """{"sha":"forced-sha"}"""
                    else if (call.str("sha") == "stale") """{"conflict":true}"""
                    else """{"sha":"new-sha"}"""
                else -> "{}"
            }
        }

        val overview = client.memory("/h/proj", null)
        assertTrue(overview.autoMemory)
        assertNull(overview.customDir)
        assertEquals(MemoryProject("-h-proj", "/h/proj", 1, true), overview.projects.single())
        assertEquals("role.md", overview.files.single().fileName)
        val readCall = core.calls.poll()!!
        assertEquals("/h/proj", readCall.str("cwd"))
        assertEquals("", readCall.str("project"))

        assertEquals(
            TextDocument("回答用中文\n", "abc123", true),
            client.read("/h/.claude/CLAUDE.md"),
        )
        core.calls.clear()

        assertEquals("new-sha", client.write("/h/.claude/CLAUDE.md", "v1", ""))
        val normalWrite = core.calls.poll()!!
        assertEquals("", normalWrite.str("sha"))
        assertEquals(false, normalWrite.params.bool("force"))

        assertNull(client.write("/h/.claude/CLAUDE.md", "v2", "stale"))
        core.calls.clear()

        assertEquals("forced-sha", client.write("/h/.claude/CLAUDE.md", "v3", null))
        assertEquals(true, core.calls.poll()!!.params.bool("force"))

        client.deleteMemory("/h/.claude/projects/-h-proj/memory/role.md")
        assertEquals("config.memory.delete", core.calls.poll()!!.method)

        client.setAutoMemory(false)
        val autoCall = core.calls.poll()!!
        assertEquals("config.memory.setAuto", autoCall.method)
        assertEquals(false, autoCall.params.bool("on"))
    }

    @Test
    fun skillsImportEncodesZipAndDecodesOutcomes() {
        val (client, core) = setup()
        val payload = byteArrayOf(1, 2, 3, 4)
        core.respond = { call ->
            when (call.method) {
                "config.skills.import" ->
                    if (call.params.bool("replace") == true)
                        """{"name":"notes","exists":false,"replaced":true,"enabled":true}"""
                    else """{"name":"notes","exists":true,"existingDescription":"记笔记"}"""
                "config.skills.list" ->
                    """
                    {
                      "user": [{"name":"notes","title":"notes","description":"记笔记","enabled":true,"valid":true}],
                      "synced": [{"name":"docx","description":"Word 文档","enabled":true}]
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
        val importCall = core.calls.poll()!!
        assertEquals("notes.zip", importCall.str("fileName"))
        assertEquals(Base64.getEncoder().encodeToString(payload), importCall.str("zip"))
        assertEquals(false, importCall.params.bool("replace"))

        assertEquals(
            SkillImport.Installed("notes", replaced = true, enabled = true),
            client.importSkill("notes.zip", payload, replace = true),
        )
        core.calls.clear()

        val list = client.skills()
        assertEquals(listOf(SkillInfo("notes", "notes", "记笔记", true, true)), list.skills)
        assertEquals(listOf(SyncedSkill("docx", "Word 文档", true)), list.synced)

        client.setSkillEnabled(list.skills.single(), false)
        val toggleCall = core.calls.last()
        assertEquals("config.skills.setEnabled", toggleCall.method)
        assertEquals(false, toggleCall.params.bool("enabled"))

        core.calls.clear()
        client.deleteSkill("notes")
        assertEquals("notes", core.calls.poll()!!.str("name"))
    }

    @Test
    fun subagentsSerializeOriginalAndDraftAndForwardErrors() {
        val (client, core) = setup()
        core.respond = { call ->
            when (call.method) {
                "config.agents.list" ->
                    """
                    [
                      {
                        "file": "team/reviewer.md",
                        "name": "reviewer",
                        "description": "Old",
                        "model": "sonnet",
                        "tools": ["Read", "Grep"],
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
        assertEquals(listOf("Read", "Grep"), original.tools)
        assertEquals(listOf("读取文件", "在文件中搜索"), original.toolLabels)
        assertEquals("low", original.effort)
        core.calls.clear()

        val savedFile =
            client.saveAgent(
                original,
                SubagentDraft("checker", "New", "sonnet", null, "Check.", "high"),
            )
        assertEquals("team/checker.md", savedFile)
        val editCall = core.calls.poll()!!
        assertEquals("team/reviewer.md", editCall.params.obj("original")?.str("file"))
        assertEquals(JsonNull, editCall.params.obj("draft")?.get("tools"))
        assertEquals("high", editCall.params.obj("draft")?.str("effort"))

        client.saveAgent(null, SubagentDraft("helper", "Helps", "", emptyList(), "Help."))
        val createCall = core.calls.poll()!!
        assertEquals(JsonNull, createCall.params["original"])
        assertEquals(
            emptyList<String>(),
            createCall.params.obj("draft")?.get("tools")?.jsonArray?.map {
                it.jsonPrimitive.content
            },
        )

        core.respond = { throw ServeError("文件已被修改") }
        val conflict =
            assertThrows(ServeError::class.java) {
                client.saveAgent(original, SubagentDraft("checker", "x", "", emptyList(), "p"))
            }
        assertEquals("文件已被修改", conflict.message)
    }

    @Test
    fun permissionsEncodeQueryAndDecodeView() {
        val (client, core) = setup()
        val viewJson =
            """
            {
              "rules": [
                {"behavior":"allow","rule":"Bash(git push:*)","malformed":false},
                {"behavior":"allow","rule":"Bash(","malformed":true}
              ],
              "builtin": [
                {"name":"Bash","label":"运行命令","rule":"Bash","own":"allow","more":true,"state":{"behavior":"allow","inherited":false,"specific":[{"behavior":"allow","rule":"Bash(git push:*)"}]}}
              ],
              "builtinBulk": {"enable":{"add":[],"remove":[]},"disable":{"add":[{"behavior":"deny","rule":"Bash"}],"remove":[]}},
              "servers": [{"name":"gh","rule":"mcp__gh","scope":"user","oauth":false,"state":{},"bulk":{}}],
              "serverTools": [{"name":"screen","label":"屏幕","rule":"mcp__phone__screen","more":false,"state":{"behavior":"ask","inherited":true,"specific":[]}}],
              "focus": {"name":"phone","rule":"mcp__phone","scope":"user","oauth":false,"state":{"behavior":"ask","inherited":false,"specific":[]},"bulk":{"enable":{},"disable":{"add":[{"behavior":"deny","rule":"mcp__phone"}],"remove":[]}}}
            }
            """
                .trimIndent()
        core.respond = { viewJson }

        val query = PermissionsQuery("/h", "phone", listOf("screen", "tap"))
        val view = client.permissions(query)
        assertEquals(setOf(PermissionRule(PermissionBehavior.Allow, "Bash(")), view.malformed)
        assertEquals("mcp__phone", view.focus!!.rule)
        assertTrue(view.serverTools.single().state.inherited)
        assertFalse(view.focus.bulk.disable.isEmpty)
        val readCall = core.calls.poll()!!
        assertEquals("phone", readCall.str("server"))
        assertEquals(
            listOf("screen", "tap"),
            readCall.params["tools"]?.jsonArray?.map { it.jsonPrimitive.content },
        )

        client.setToolPermission(query, "mcp__phone", PermissionBehavior.Ask)
        val setCall = core.calls.poll()!!
        assertEquals("mcp__phone", setCall.str("tool"))
        assertEquals("ask", setCall.str("behavior"))

        val oldRule = PermissionRule(PermissionBehavior.Ask, "Read(./.env)")
        val newRule = PermissionRule(PermissionBehavior.Deny, "Read(./.env)")
        client.replacePermissionRule(query, oldRule, newRule)
        val replaceCall = core.calls.poll()!!
        assertEquals("ask", replaceCall.params.obj("old")?.str("behavior"))
        assertEquals("deny", replaceCall.params.obj("new")?.str("behavior"))

        client.setGroupPermission(query, PermissionGroup(server = "phone"), enable = false)
        val bulkCall = core.calls.poll()!!
        assertEquals("phone", bulkCall.params.obj("group")?.str("server"))
        assertEquals(false, bulkCall.params.bool("enable"))
    }

    @Test
    fun mcpEncodesRequestsDecodesStatusAndTrimsToken() {
        val (client, core) = setup()
        core.respond = { call ->
            when (call.method) {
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
                      "servers": {"user/remote": {"state": "connected", "issue": ""}},
                      "connectors": [{"name": "claude.ai Gmail", "label": "Gmail", "state": {"state": "auth", "issue": ""}}]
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
        assertEquals("Gmail", status.connectors.single().label)

        assertEquals(listOf("x_read"), client.mcpTools("user", "local", "/h").map { it.name })
        core.calls.clear()

        client.setMcpToken(servers[1], "/h", "  tok-1  ")
        val tokenCall = core.calls.poll()!!
        assertEquals("config.mcp.setToken", tokenCall.method)
        assertEquals("tok-1", tokenCall.str("token"))

        client.addStdioServer("s", "/bin/x", listOf("a"), mapOf("E" to "1"))
        val stdioCall = core.calls.poll()!!
        assertEquals("config.mcp.addStdio", stdioCall.method)
        assertEquals("1", stdioCall.params.obj("env")?.str("E"))
    }

    @Test
    fun mcpNamesFollowClaudeCode() {
        assertEquals("mcp__phone", McpNames.server("phone"))
        assertEquals("mcp__phone__schedule_list", McpNames.tool("phone", "schedule_list"))
        assertEquals("mcp__my_server__ping", McpNames.tool("my.server", "ping"))
    }
}
