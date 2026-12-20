package com.dzshzx.zeta.core.harness

import com.dzshzx.zeta.core.DEFAULT_CORE_TIMEOUT_MS
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.callCore
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubTransport
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.jsonStrings
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.util.Base64
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject

/**
 * 经一台主机上的核心读写该主机上指定工具（Antigravity / Codex）的配置（`config.*`）：规则指令、Skills、MCP、Subagent、工具权限。 新对话默认值经中枢的
 * `HubConfigOps`（`harnesscfg.*`）读写，不在这里。所有请求均显式携带 `"harness"` 且对非法工具 fail-closed。
 *
 * 出错时抛 [ServeError]，全是阻塞调用，别在主线程上用。
 */
class HarnessConfigCore(
    val harness: String = Harnesses.DEFAULT,
    private val call: (method: String, params: JsonObject, timeoutMs: Long) -> JsonElement?,
) {
    fun forHarness(target: String): HarnessConfigCore =
        HarnessConfigCore(Harnesses.require(target), call)

    companion object {
        /** 经唯一传输接缝 [HubTransport] 读写主机 [backend] 上指定 [harness] 的配置。 */
        fun of(
            transport: HubTransport,
            backend: String,
            harness: String = Harnesses.DEFAULT,
        ) =
            HarnessConfigCore(Harnesses.require(harness)) { method, params, timeoutMs ->
                transport.callCore(backend, method, params, timeoutMs)
            }

        /** 经统一中枢桥接 [HubBridge] 读写主机 [backend] 上指定 [harness] 的配置。 */
        fun of(
            bridge: HubBridge,
            backend: String,
            harness: String = Harnesses.DEFAULT,
        ) =
            HarnessConfigCore(Harnesses.require(harness)) { method, params, timeoutMs ->
                bridge.callCore(backend, method, params, timeoutMs)
            }

        /** 能导入的 Skill ZIP 上限（同 helper/coreapi 的 MaxSkillZip）。 */
        const val MAX_SKILL_ZIP = 45 * 1024 * 1024
    }

    private fun request(
        method: String,
        timeoutMs: Long = DEFAULT_CORE_TIMEOUT_MS,
        params: JsonObjectBuilder.() -> Unit = {},
    ): JsonElement? {
        val resolved =
            Harnesses.parseOrNull(harness) ?: throw ServeError("unsupported harness: $harness")
        return call(
            method,
            buildJsonObject {
                put("harness", resolved)
                params()
            },
            timeoutMs,
        )
    }

    private fun hostResult(
        method: String,
        timeoutMs: Long = DEFAULT_CORE_TIMEOUT_MS,
        params: JsonObjectBuilder.() -> Unit = {},
    ): JsonObject =
        call(method, buildJsonObject(params), timeoutMs) as? JsonObject
            ?: throw ServeError(Strings.coreConfigBadReply(method))

    internal fun result(
        method: String,
        timeoutMs: Long = DEFAULT_CORE_TIMEOUT_MS,
        params: JsonObjectBuilder.() -> Unit = {},
    ): JsonObject =
        request(method, timeoutMs, params) as? JsonObject
            ?: throw ServeError(Strings.coreConfigBadReply(method))

    internal fun list(
        method: String,
        timeoutMs: Long = DEFAULT_CORE_TIMEOUT_MS,
        params: JsonObjectBuilder.() -> Unit = {},
    ): List<JsonObject> = (request(method, timeoutMs, params) as? JsonArray).objects()

    /** 规则/指令页：[cwd] 是默认工作目录，[project] 是要看的项目（null 时选默认工作目录所在的）。 */
    fun rules(cwd: String, project: String?): RulesOverview =
        parseRules(
            result("config.memory.read") {
                put("cwd", cwd)
                put("project", project.orEmpty())
            },
        )

    /** 读规则页上的一个文件（AGENTS.md / GEMINI.md / 规则目录 `.md`）。 */
    fun read(path: String): TextDocument {
        val o = result("config.memory.readFile") { put("path", path) }
        return TextDocument(
            o.str("content").orEmpty(),
            o.str("sha").orEmpty(),
            o.bool("exists") == true,
        )
    }

    /** 写规则页上的一个文件，返回新内容的校验值；文件在编辑期间被别人改过时返回 null。 */
    fun write(path: String, content: String, expectedSha: String?): String? {
        val o =
            result("config.memory.writeFile") {
                put("path", path)
                put("content", content)
                put("sha", expectedSha.orEmpty())
                put("force", expectedSha == null)
            }
        if (o.bool("conflict") == true) return null
        return o.str("sha") ?: throw ServeError(Strings.coreConfigNoSha())
    }

    /** 删一条规则文件。 */
    fun deleteRule(path: String) {
        request("config.memory.delete") { put("path", path) }
    }

    fun skills(): SkillList {
        val o = result("config.skills.list")
        return SkillList(
            skills =
                o.arr("user").objects().map {
                    SkillInfo(
                        name = it.str("name").orEmpty(),
                        title = it.str("title").orEmpty(),
                        description = it.str("description").orEmpty(),
                        enabled = it.bool("enabled") == true,
                        valid = it.bool("valid") == true,
                    )
                },
        )
    }

    /** 从 ZIP 装一个 Skill；同名的已有又没 [replace] 时什么都不装，返回 [SkillImport.Exists]。 */
    fun importSkill(fileName: String, zip: ByteArray, replace: Boolean): SkillImport {
        if (zip.size > MAX_SKILL_ZIP)
            throw ServeError(Strings.coreConfigZipTooLarge(MAX_SKILL_ZIP shr 20))
        val o =
            result("config.skills.import") {
                put("fileName", fileName)
                put("zip", Base64.getEncoder().encodeToString(zip))
                put("replace", replace)
            }
        val name = o.str("name").orEmpty()
        return if (o.bool("exists") == true)
            SkillImport.Exists(name, o.str("existingDescription").orEmpty())
        else SkillImport.Installed(name, o.bool("replaced") == true, o.bool("enabled") == true)
    }

    fun setSkillEnabled(skill: SkillInfo, enabled: Boolean) {
        request("config.skills.setEnabled") {
            put("name", skill.name)
            put("title", skill.title)
            put("enabled", enabled)
        }
    }

    fun deleteSkill(name: String) {
        request("config.skills.delete") { put("name", name) }
    }

    fun agents(): List<Subagent> =
        list("config.agents.list").map {
            Subagent(
                file = it.str("file").orEmpty(),
                name = it.str("name").orEmpty(),
                description = it.str("description").orEmpty(),
                model = it.str("model").orEmpty(),
                tools = it.arr("tools")?.strings(),
                toolLabels = it.arr("toolLabels").strings(),
                prompt = it.str("prompt").orEmpty(),
                extraKeys = it.arr("extraKeys").strings(),
                sha = it.str("sha").orEmpty(),
                effort = it.str("effort").orEmpty(),
            )
        }

    /** 新建（[original] 为 null）或改一个 Subagent，返回保存后的相对路径。 */
    fun saveAgent(original: Subagent?, draft: SubagentDraft): String =
        result("config.agents.save") {
                put("original", original?.let(::agentJson) ?: JsonNull)
                putJsonObject("draft") {
                    put("name", draft.name)
                    put("description", draft.description)
                    put("model", draft.model)
                    put("tools", draft.tools?.let(::jsonStrings) ?: JsonNull)
                    put("prompt", draft.prompt)
                    put("effort", draft.effort)
                }
            }
            .str("file")
            .orEmpty()

    fun deleteAgent(file: String) {
        request("config.agents.delete") { put("file", file) }
    }

    fun mcpServers(cwd: String): List<McpServer> =
        list("config.mcp.list") { put("cwd", cwd) }
            .map {
                McpServer(
                    name = it.str("name").orEmpty(),
                    scope = it.str("scope").orEmpty(),
                    type = it.str("type").orEmpty(),
                    url = it.str("url").orEmpty(),
                    command = it.str("command").orEmpty(),
                    args = it.arr("args").strings(),
                    envKeys = it.arr("envKeys").strings(),
                    headerKeys = it.arr("headerKeys").strings(),
                    bearer = it.bool("bearer") == true,
                    authHeader = it.bool("authHeader") == true,
                    oauth = it.bool("oauth") == true,
                    shadowedBy = it.str("shadowedBy")?.ifEmpty { null },
                    disabled = it.bool("disabled") == true,
                    state = it.obj("state")?.let(::mcpState),
                )
            }

    /** 逐个连接做 MCP 健康检查。 */
    fun mcpStatus(cwd: String): McpStatus {
        val o = result("config.mcp.status") { put("cwd", cwd) }
        return McpStatus(
            statuses =
                o.obj("servers")
                    .orEmpty()
                    .mapNotNull { (key, value) ->
                        (value as? JsonObject)?.let { key to mcpState(it) }
                    }
                    .toMap(),
        )
    }

    /** 连上服务器要工具清单。 */
    fun mcpTools(scope: String, name: String, cwd: String): List<McpTool> =
        (request("config.mcp.tools") { serverParams(scope, name, cwd) } as? JsonArray)
            .objects()
            .map { McpTool(it.str("name").orEmpty(), it.str("description").orEmpty()) }

    /** 统计当前工具的 MCP 工具数与 96/115/128 预警（config.mcp.tool_budget）。 */
    fun mcpToolBudget(
        cwd: String = "",
        refresh: Boolean = false,
        includeProject: Boolean = false,
    ): McpToolBudget =
        parseMcpToolBudget(
            result("config.mcp.tool_budget") {
                put("cwd", cwd)
                if (refresh) put("refresh", true)
                if (includeProject) put("includeProject", true)
            },
        )

    fun addHttpServer(name: String, type: String, url: String, token: String) {
        request("config.mcp.addHttp") {
            put("name", name)
            put("type", type)
            put("url", url)
            put("token", token)
        }
    }

    fun addStdioServerForm(name: String, command: String, argsText: String, envText: String) {
        request("config.mcp.addStdio") {
            put("name", name)
            put("command", command)
            put("argsText", argsText)
            put("envText", envText)
        }
    }

    fun removeMcp(server: McpServer, cwd: String) {
        request("config.mcp.remove") { serverParams(server, cwd) }
    }

    fun setMcpToken(server: McpServer, cwd: String, token: String) {
        request("config.mcp.setToken") {
            serverParams(server, cwd)
            put("token", token.trim())
        }
    }

    private fun JsonObjectBuilder.serverParams(server: McpServer, cwd: String) =
        serverParams(server.scope, server.name, cwd)

    private fun JsonObjectBuilder.serverParams(scope: String, name: String, cwd: String) {
        put("cwd", cwd)
        put("scope", scope)
        put("name", name)
    }

    /** 查询主机上 zeta-phone-use 状态（config.phone_mcp.status）。 */
    fun phoneMcpStatus(): PhoneMcpStatus =
        parsePhoneMcpStatus(hostResult("config.phone_mcp.status"))

    fun installPhoneMcp(harnesses: List<String> = emptyList()): PhoneMcpStatus =
        parsePhoneMcpStatus(
            hostResult("config.phone_mcp.install") {
                if (harnesses.isNotEmpty()) put("harnesses", jsonStrings(harnesses))
            },
        )

    fun uninstallPhoneMcp(harnesses: List<String> = emptyList()): PhoneMcpStatus =
        parsePhoneMcpStatus(
            hostResult("config.phone_mcp.uninstall") {
                if (harnesses.isNotEmpty()) put("harnesses", jsonStrings(harnesses))
            },
        )

    /** 查询主机上 zeta-peers 状态（config.peer_mcp.status）。 */
    fun peerMcpStatus(): PeerMcpStatus = parsePeerMcpStatus(hostResult("config.peer_mcp.status"))

    fun installPeerMcp(harnesses: List<String> = emptyList()): PeerMcpStatus =
        parsePeerMcpStatus(
            hostResult("config.peer_mcp.install") {
                if (harnesses.isNotEmpty()) put("harnesses", jsonStrings(harnesses))
            },
        )

    fun uninstallPeerMcp(harnesses: List<String> = emptyList()): PeerMcpStatus =
        parsePeerMcpStatus(
            hostResult("config.peer_mcp.uninstall") {
                if (harnesses.isNotEmpty()) put("harnesses", jsonStrings(harnesses))
            },
        )

    fun permissions(query: PermissionsQuery): PermissionsView =
        permissionsCall("config.permissions.read", query) {}

    fun setToolPermission(
        query: PermissionsQuery,
        rule: String,
        behavior: PermissionBehavior?,
    ): PermissionsView =
        permissionsCall("config.permissions.setTool", query) {
            put("tool", rule)
            put("behavior", behavior?.key.orEmpty())
        }

    fun addPermissionRule(query: PermissionsQuery, rule: PermissionRule): PermissionsView =
        permissionsCall("config.permissions.add", query) { ruleParams(rule) }

    fun removePermissionRule(query: PermissionsQuery, rule: PermissionRule): PermissionsView =
        permissionsCall("config.permissions.remove", query) { ruleParams(rule) }

    fun replacePermissionRule(
        query: PermissionsQuery,
        old: PermissionRule,
        new: PermissionRule,
    ): PermissionsView =
        permissionsCall("config.permissions.replace", query) {
            putJsonObject("old") { ruleParams(old) }
            putJsonObject("new") { ruleParams(new) }
        }

    fun setGroupPermission(
        query: PermissionsQuery,
        group: PermissionGroup,
        enable: Boolean,
    ): PermissionsView =
        permissionsCall("config.permissions.bulk", query) {
            putJsonObject("group") {
                if (group.tools.isNotEmpty()) put("tools", jsonStrings(group.tools))
                if (group.server.isNotEmpty()) put("server", group.server)
            }
            put("enable", enable)
        }

    private fun JsonObjectBuilder.ruleParams(rule: PermissionRule) {
        put("behavior", rule.behavior.key)
        put("rule", rule.rule)
    }

    private fun permissionsCall(
        method: String,
        query: PermissionsQuery,
        params: JsonObjectBuilder.() -> Unit,
    ): PermissionsView =
        parsePermissions(
            result(method) {
                put("cwd", query.cwd)
                if (query.server.isNotEmpty()) {
                    put("server", query.server)
                    put("tools", jsonStrings(query.tools))
                }
                if (query.expectedVersion.isNotEmpty()) {
                    put("expectedVersion", query.expectedVersion)
                }
                params()
            },
        )
}

private fun JsonArray?.objects(): List<JsonObject> = orEmpty().mapNotNull { it as? JsonObject }

private fun JsonArray?.strings(): List<String> =
    orEmpty().mapNotNull { (it as? JsonPrimitive)?.takeIf { p -> p.isString }?.content }

private fun configFile(o: JsonObject?): ConfigFile? = o?.let {
    ConfigFile(it.str("path").orEmpty(), it.bool("exists") == true, it.long("size") ?: 0)
}

private fun parseRules(o: JsonObject): RulesOverview =
    RulesOverview(
        instructions = configFile(o.obj("instructions")) ?: ConfigFile("", false, 0),
        projects =
            o.arr("projects").objects().map {
                RulesProject(
                    key = it.str("key").orEmpty(),
                    label = it.str("label").orEmpty(),
                    count = it.int("count") ?: 0,
                    isDefault = it.bool("default") == true,
                )
            },
        selected = o.str("selected")?.ifEmpty { null },
        dir = o.str("dir")?.ifEmpty { null },
        index = configFile(o.obj("index")),
        files =
            o.arr("files").objects().map {
                RuleEntry(
                    file = it.str("path").orEmpty(),
                    fileName = it.str("fileName").orEmpty(),
                    name = it.str("name").orEmpty(),
                    description = it.str("description").orEmpty(),
                    type = it.str("type").orEmpty(),
                    size = it.long("size") ?: 0,
                )
            },
    )

private fun agentJson(agent: Subagent): JsonObject = buildJsonObject {
    put("file", agent.file)
    put("name", agent.name)
    put("description", agent.description)
    put("model", agent.model)
    put("tools", agent.tools?.let(::jsonStrings) ?: JsonNull)
    put("prompt", agent.prompt)
    put("extraKeys", jsonStrings(agent.extraKeys))
    put("sha", agent.sha)
    put("effort", agent.effort)
}

private fun mcpState(o: JsonObject?): McpState =
    McpState(o?.str("state").orEmpty(), o?.str("issue").orEmpty())

private fun parseMcpToolBudget(o: JsonObject): McpToolBudget =
    McpToolBudget(
        harness = o.str("harness").orEmpty(),
        limit = o.int("limit") ?: 0,
        cautionAt = o.int("cautionAt") ?: 96,
        warningAt = o.int("warningAt") ?: 115,
        totalTools = o.int("totalTools") ?: 0,
        unknownServers = o.int("unknownServers") ?: 0,
        level = o.str("level").orEmpty().ifEmpty { "ok" },
        servers =
            o.arr("servers").objects().map {
                McpServerBudget(
                    name = it.str("name").orEmpty(),
                    scope = it.str("scope").orEmpty(),
                    enabled = it.bool("enabled") == true,
                    rawCount = it.int("rawCount") ?: 0,
                    effectiveCount = it.int("effectiveCount") ?: 0,
                    known = it.bool("known") == true,
                    source = it.str("source").orEmpty(),
                    error = it.str("error").orEmpty(),
                )
            },
    )

private fun parsePhoneMcpStatus(o: JsonObject): PhoneMcpStatus =
    PhoneMcpStatus(
        command = o.str("command").orEmpty(),
        binaryReady = o.bool("binaryReady") == true,
        cachedTools = o.int("cachedTools") ?: 0,
        harnesses =
            o.arr("harnesses").objects().map {
                PhoneMcpHarnessStatus(
                    harness = it.str("harness").orEmpty(),
                    cliInstalled = it.bool("cliInstalled") == true,
                    configured = it.bool("configured") == true,
                    command = it.str("command").orEmpty(),
                    upToDate = it.bool("upToDate") == true,
                    legacyRulesCount = it.int("legacyRulesCount") ?: 0,
                    action = it.str("action").orEmpty(),
                    error = it.str("error").orEmpty(),
                )
            },
        toolBudgets = o.arr("toolBudgets").objects().map(::parseMcpToolBudget),
    )

private fun parsePeerMcpStatus(o: JsonObject): PeerMcpStatus =
    PeerMcpStatus(
        command = o.str("command").orEmpty(),
        binaryReady = o.bool("binaryReady") == true,
        harnesses =
            o.arr("harnesses").objects().map {
                PeerMcpHarnessStatus(
                    harness = it.str("harness").orEmpty(),
                    cliInstalled = it.bool("cliInstalled") == true,
                    configured = it.bool("configured") == true,
                    command = it.str("command").orEmpty(),
                    upToDate = it.bool("upToDate") == true,
                    action = it.str("action").orEmpty(),
                    error = it.str("error").orEmpty(),
                )
            },
    )

private fun rule(o: JsonObject): PermissionRule? {
    val behavior = PermissionBehavior.of(o.str("behavior")) ?: return null
    return PermissionRule(behavior, o.str("rule") ?: return null)
}

private fun rules(a: JsonArray?): List<PermissionRule> = a.objects().mapNotNull(::rule)

private fun toolState(o: JsonObject?): ToolState =
    ToolState(
        behavior = PermissionBehavior.of(o?.str("behavior")),
        inherited = o?.bool("inherited") == true,
        specific = rules(o?.arr("specific")),
    )

private fun bulkChange(o: JsonObject?): BulkChange =
    BulkChange(rules(o?.arr("add")), rules(o?.arr("remove")), o?.str("summary").orEmpty())

private fun bulkPair(o: JsonObject?): BulkPair =
    BulkPair(bulkChange(o?.obj("enable")), bulkChange(o?.obj("disable")))

private fun toolView(o: JsonObject): ToolView =
    ToolView(
        name = o.str("name").orEmpty(),
        label = o.str("label").orEmpty(),
        rule = o.str("rule").orEmpty(),
        own = PermissionBehavior.of(o.str("own")),
        more = o.bool("more") == true,
        state = toolState(o.obj("state")),
    )

private fun serverView(o: JsonObject): ServerView =
    ServerView(
        name = o.str("name").orEmpty(),
        rule = o.str("rule").orEmpty(),
        scope = o.str("scope").orEmpty(),
        oauth = o.bool("oauth") == true,
        state = toolState(o.obj("state")),
        bulk = bulkPair(o.obj("bulk")),
    )

private fun parsePermissions(o: JsonObject): PermissionsView {
    val ruleViews = o.arr("rules").objects()
    return PermissionsView(
        rules = ruleViews.mapNotNull(::rule),
        malformed = ruleViews.filter { it.bool("malformed") == true }.mapNotNull(::rule).toSet(),
        builtin = o.arr("builtin").objects().map(::toolView),
        builtinBulk = bulkPair(o.obj("builtinBulk")),
        servers = o.arr("servers").objects().map(::serverView),
        serverTools = o.arr("serverTools").objects().map(::toolView),
        focus = o.obj("focus")?.let(::serverView),
        version = o.str("version").orEmpty(),
    )
}
