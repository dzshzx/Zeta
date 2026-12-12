package com.dzshzx.zeta.core.claude

import com.dzshzx.zeta.core.DEFAULT_CORE_TIMEOUT_MS
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.callCore
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubConfigDecoder
import com.dzshzx.zeta.core.hub.HubFormatException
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
 * 经一台主机上的核心读写那台 Claude Code 自己的配置（docs/core.md「Claude Code 配置」的
 * config.*）：新对话默认、记忆、Skills、MCP、Subagent、工具权限。
 * 解析、校验、路径、改写文件都在核心里（helper/claudecfg），手机本机和远程主机一样，桌面版用的也是同一套；这里只发请求、把结果读成界面要的样子。
 *
 * 出错时抛 [ServeError]，message 是核心给的中文说明（不含 Token）。全是阻塞调用，别在主线程上用。
 */
class ClaudeConfigCore(
    val harness: String = Harnesses.DEFAULT,
    /** 发一个请求：方法、参数、最多等多久；ok 时返回 result（同 [com.dzshzx.zeta.core.ServeRequests.call]）。 */
    private val call: (method: String, params: JsonObject, timeoutMs: Long) -> JsonElement?,
) {
    companion object {
        /** 经唯一传输接缝 [HubTransport] 读写主机 [backend] 上指定 [harness] 的配置。 */
        fun of(
            transport: HubTransport,
            backend: String,
            harness: String = Harnesses.DEFAULT,
        ) =
            ClaudeConfigCore(Harnesses.normalize(harness)) { method, params, timeoutMs ->
                transport.callCore(backend, method, params, timeoutMs)
            }

        /** 经统一中枢桥接 [HubBridge] 读写主机 [backend] 上指定 [harness] 的配置。 */
        fun of(
            bridge: HubBridge,
            backend: String,
            harness: String = Harnesses.DEFAULT,
        ) =
            ClaudeConfigCore(Harnesses.normalize(harness)) { method, params, timeoutMs ->
                bridge.callCore(backend, method, params, timeoutMs)
            }

        /**
         * 能导入的 Skill ZIP 的上限：经 serve 的一行最长 64 MiB，base64 以后要放得下（同 helper/coreapi 的 MaxSkillZip）。
         */
        const val MAX_SKILL_ZIP = 45 * 1024 * 1024
    }

    private fun request(
        method: String,
        timeoutMs: Long = DEFAULT_CORE_TIMEOUT_MS,
        params: JsonObjectBuilder.() -> Unit = {},
    ): JsonElement? =
        call(
            method,
            buildJsonObject {
                // 缺省是默认工具，核心照旧认
                Harnesses.normalize(harness)
                    .takeIf { it != Harnesses.DEFAULT }
                    ?.let { put("harness", it) }
                params()
            },
            timeoutMs,
        )

    /** 发主机级请求（不附加 harness 参数），结果须是 JSON 对象。 */
    private fun hostResult(
        method: String,
        timeoutMs: Long = DEFAULT_CORE_TIMEOUT_MS,
        params: JsonObjectBuilder.() -> Unit = {},
    ): JsonObject =
        call(method, buildJsonObject(params), timeoutMs) as? JsonObject
            ?: throw ServeError(Strings.coreConfigBadReply(method))

    /** 发 [method]，结果须是 JSON 对象（[AgyConfigCore] 也用它）。 */
    internal fun result(
        method: String,
        timeoutMs: Long = DEFAULT_CORE_TIMEOUT_MS,
        params: JsonObjectBuilder.() -> Unit = {},
    ): JsonObject =
        request(method, timeoutMs, params) as? JsonObject
            ?: throw ServeError(Strings.coreConfigBadReply(method))

    /** 发 [method]，取结果数组里的对象（[AgyConfigCore] 也用它）。 */
    internal fun list(
        method: String,
        timeoutMs: Long = DEFAULT_CORE_TIMEOUT_MS,
        params: JsonObjectBuilder.() -> Unit = {},
    ): List<JsonObject> = (request(method, timeoutMs, params) as? JsonArray).objects()

    // ---------- 新对话默认 ----------

    fun defaults(): ClaudeDefaults = parseDefaults(result("config.defaults.read"))

    /** 默认模型由核心按来源写入；null 是删掉当前来源的覆盖。 */
    fun setDefaultModel(value: String?): ClaudeDefaults =
        parseDefaults(result("config.defaults.setModel") { put("value", value.orEmpty()) })

    /** 上下文窗口（token 数）；null 是删掉，按模型本身的窗口。比核心肯认的最小值小时出错。 */
    fun setCompactWindow(tokens: Long?): ClaudeDefaults =
        parseDefaults(result("config.defaults.setCompactWindow") { put("value", tokens ?: 0L) })

    /** Codex 的自动压缩阈值（token 数）与计数范围；[tokens] 为 null 表示清除恢复默认。 */
    fun setAutoCompactLimit(tokens: Long?, scope: String = ""): ClaudeDefaults =
        parseDefaults(
            result("config.defaults.setAutoCompactLimit") {
                put("value", tokens ?: 0L)
                put("scope", scope)
            },
        )

    /** 设置这台设备上新对话的默认权限模式。 */
    fun setDefaultPermissionMode(mode: String): ClaudeDefaults =
        parseDefaults(result("config.defaults.setPermissionMode") { put("value", mode) })

    /** Antigravity 的默认工具放行（toolPermission），agentMode 不动；Claude Code 的核心答出错。 */
    fun setDefaultToolPermission(value: String): ClaudeDefaults =
        parseDefaults(result("config.defaults.setToolPermission") { put("value", value) })

    /** Codex 的默认审批策略（approval_policy）；null 表示清除恢复内置默认。 */
    fun setDefaultApprovalPolicy(value: String?): ClaudeDefaults =
        parseDefaults(result("config.defaults.setApprovalPolicy") { put("value", value.orEmpty()) })

    /** Codex 的默认审批人（approvals_reviewer）。 */
    fun setDefaultApprovalsReviewer(value: String): ClaudeDefaults =
        parseDefaults(result("config.defaults.setApprovalsReviewer") { put("value", value) })

    /** Codex 的默认沙箱模式（sandbox_mode）；null 表示清除恢复内置默认。 */
    fun setDefaultSandboxMode(value: String?): ClaudeDefaults =
        parseDefaults(result("config.defaults.setSandboxMode") { put("value", value.orEmpty()) })

    /** 默认思考强度：[model] 是完整模型 ID 时只改这个模型的，null 时改没单独设的模型用的那一档；[level] 为 null 是删掉。 */
    fun setDefaultEffort(model: String?, level: String?): ClaudeDefaults =
        parseDefaults(
            result("config.defaults.setEffort") {
                put("model", model.orEmpty())
                put("value", level.orEmpty())
            },
        )

    // ---------- 记忆 ----------

    /** 记忆页：[cwd] 是默认工作目录，[project] 是要看的项目（null 时选默认工作目录所在的）。 */
    fun memory(cwd: String, project: String?): MemoryOverview =
        parseMemory(
            result("config.memory.read") {
                put("cwd", cwd)
                put("project", project.orEmpty())
            },
        )

    /** 读记忆页上的一个文件（CLAUDE.md、MEMORY.md、一条记忆）。 */
    fun read(path: String): TextDocument {
        val o = result("config.memory.readFile") { put("path", path) }
        return TextDocument(
            o.str("content").orEmpty(),
            o.str("sha").orEmpty(),
            o.bool("exists") == true,
        )
    }

    /**
     * 写记忆页上的一个文件，返回新内容的校验值；文件在编辑期间被别人改过时返回 null，什么都没写。 [expectedSha] 是读到时的（文件原来不存在时是空串），null
     * 表示不比对、直接覆盖。
     */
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

    /** 删一条记忆，连同 MEMORY.md 里指向它的那一行。 */
    fun deleteMemory(path: String) {
        request("config.memory.delete") { put("path", path) }
    }

    fun setAutoMemory(on: Boolean) {
        request("config.memory.setAuto") { put("on", on) }
    }

    fun setAutoDream(on: Boolean) {
        request("config.memory.setAutoDream") { put("on", on) }
    }

    // ---------- Skills ----------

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
            synced =
                o.arr("synced").objects().map {
                    SyncedSkill(
                        it.str("name").orEmpty(),
                        it.str("description").orEmpty(),
                        it.bool("enabled") == true,
                    )
                },
        )
    }

    /** 从 ZIP 装一个 Skill；同名的已有又没 [replace] 时什么都不装，返回 [SkillImport.Exists] 让用户确认。 */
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

    /** 停用写进 settings.json 的 skillOverrides（"off"），和 Claude Code 里 /skills 关掉的效果一样；启用就把它去掉。 */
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

    // ---------- Subagent ----------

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

    /** 新建（[original] 为 null）或改一个 Subagent，返回保存后的文件（相对 ~/.claude/agents）。改了名字时旧文件会删掉。 */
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

    // ---------- MCP ----------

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

    /** 逐个连接做健康检查（claude mcp list），可能要十几秒；它会把配置里的 stdio 服务器都起一遍（和每次开对话时一样）。 */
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
            connectors =
                o.arr("connectors").objects().map {
                    val name = it.str("name").orEmpty()
                    McpConnector(
                        name,
                        it.str("label")?.ifEmpty { null } ?: name,
                        mcpState(it.obj("state")),
                    )
                },
        )
    }

    /** 连上服务器要工具清单：HTTP、SSE 从主机连，stdio 在主机上经登录 shell 起。 */
    fun mcpTools(scope: String, name: String, cwd: String): List<McpTool> =
        (request("config.mcp.tools") { serverParams(scope, name, cwd) } as? JsonArray)
            .objects()
            .map { McpTool(it.str("name").orEmpty(), it.str("description").orEmpty()) }

    /** 新服务器放进用户配置（所有项目可用）。[token] 只经标准输入交给 claude mcp add-json。 */
    fun addHttpServer(name: String, type: String, url: String, token: String) {
        request("config.mcp.addHttp") {
            put("name", name)
            put("type", type)
            put("url", url)
            put("token", token)
        }
    }

    /** 新建 stdio 服务器：直接将原始参数串与环境变量文本交给核心统一解析和校验。 */
    fun addStdioServerForm(name: String, command: String, argsText: String, envText: String) {
        request("config.mcp.addStdio") {
            put("name", name)
            put("command", command)
            put("argsText", argsText)
            put("envText", envText)
        }
    }

    fun addStdioServer(
        name: String,
        command: String,
        args: List<String>,
        env: Map<String, String>,
    ) {
        request("config.mcp.addStdio") {
            put("name", name)
            put("command", command)
            put("args", jsonStrings(args))
            putJsonObject("env") { env.forEach { (k, v) -> put(k, v) } }
        }
    }

    fun removeMcp(server: McpServer, cwd: String) {
        request("config.mcp.remove") { serverParams(server, cwd) }
    }

    /** 换掉 Bearer Token；空串表示去掉身份认证。核心经 claude mcp 删掉重加，重加失败时把原样放回去。 */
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

    // ---------- 主机级手机工具 MCP（zeta-phone-use） ----------

    /** 查询这台主机上 zeta-phone-use 的软链接、缓存工具数及三家工具配置状态（config.phone_mcp.status）。 */
    fun phoneMcpStatus(): PhoneMcpStatus =
        parsePhoneMcpStatus(hostResult("config.phone_mcp.status"))

    /** 在指定（或全部已安装）工具用户级配置中幂等安装/更新 zeta-phone-use（config.phone_mcp.install）。 */
    fun installPhoneMcp(harnesses: List<String> = emptyList()): PhoneMcpStatus =
        parsePhoneMcpStatus(
            hostResult("config.phone_mcp.install") {
                if (harnesses.isNotEmpty()) put("harnesses", jsonStrings(harnesses))
            },
        )

    /** 从指定（或全部已配置）工具用户级配置中幂等卸载 zeta-phone-use（config.phone_mcp.uninstall）。 */
    fun uninstallPhoneMcp(harnesses: List<String> = emptyList()): PhoneMcpStatus =
        parsePhoneMcpStatus(
            hostResult("config.phone_mcp.uninstall") {
                if (harnesses.isNotEmpty()) put("harnesses", jsonStrings(harnesses))
            },
        )

    // ---------- 主机级跨对话互通 MCP（zeta-peers） ----------

    /** 查询这台主机上 zeta-peers 的软链接及三家工具配置状态（config.peer_mcp.status）。 */
    fun peerMcpStatus(): PeerMcpStatus = parsePeerMcpStatus(hostResult("config.peer_mcp.status"))

    /** 在指定（或全部已安装）工具用户级配置中幂等安装/更新 zeta-peers（config.peer_mcp.install）。 */
    fun installPeerMcp(harnesses: List<String> = emptyList()): PeerMcpStatus =
        parsePeerMcpStatus(
            hostResult("config.peer_mcp.install") {
                if (harnesses.isNotEmpty()) put("harnesses", jsonStrings(harnesses))
            },
        )

    /** 从指定（或全部已配置）工具用户级配置中幂等卸载 zeta-peers（config.peer_mcp.uninstall）。 */
    fun uninstallPeerMcp(harnesses: List<String> = emptyList()): PeerMcpStatus =
        parsePeerMcpStatus(
            hostResult("config.peer_mcp.uninstall") {
                if (harnesses.isNotEmpty()) put("harnesses", jsonStrings(harnesses))
            },
        )

    // ---------- 工具权限 ----------

    fun permissions(query: PermissionsQuery): PermissionsView =
        permissionsCall("config.permissions.read", query) {}

    /** 整个工具（内置工具、mcp__zeta-phone-use__xxx，或整个 MCP 服务器 mcp__xxx）设成允许、询问、拒绝，null 是去掉。 */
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

    /** 原来那条已经被别人删了或改了时出错，界面重新读。 */
    fun replacePermissionRule(
        query: PermissionsQuery,
        old: PermissionRule,
        new: PermissionRule,
    ): PermissionsView =
        permissionsCall("config.permissions.replace", query) {
            putJsonObject("old") { ruleParams(old) }
            putJsonObject("new") { ruleParams(new) }
        }

    /** 一键开启或关闭一组工具；核心按文件里最新的内容算要加、要删的。 */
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

    /** 写入或清除 Claude Code 顶层 autoMode 规则集；[autoMode] 为 null 时清除。 */
    fun setAutoMode(query: PermissionsQuery, autoMode: AutoModeConfig?): PermissionsView =
        permissionsCall("config.permissions.setAutoMode", query) {
            put("autoMode", autoModeJson(autoMode))
        }

    /** 写入 Claude Code permissions.additionalDirectories；空列表表示清除。 */
    fun setAdditionalDirectories(
        query: PermissionsQuery,
        directories: List<String>,
    ): PermissionsView =
        permissionsCall("config.permissions.setAdditionalDirectories", query) {
            put("directories", jsonStrings(directories))
        }

    /** 写入 Claude Code permissions.disableBypassPermissionsMode（"" 或 "disable"）。 */
    fun setDisableBypassPermissions(query: PermissionsQuery, value: String): PermissionsView =
        permissionsCall("config.permissions.setDisableBypassPermissions", query) {
            put("value", value)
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

// ---------- 读结果 ----------

private fun JsonArray?.objects(): List<JsonObject> = orEmpty().mapNotNull { it as? JsonObject }

private fun JsonArray?.strings(): List<String> =
    orEmpty().mapNotNull { (it as? JsonPrimitive)?.takeIf { p -> p.isString }?.content }

internal fun parseDefaults(o: JsonObject): ClaudeDefaults =
    try {
        HubConfigDecoder.decodeDefaults(o)
    } catch (_: HubFormatException) {
        throw ServeError(Strings.coreConfigBadReply("config.defaults"))
    }

private fun configFile(o: JsonObject?): ConfigFile? = o?.let {
    ConfigFile(it.str("path").orEmpty(), it.bool("exists") == true, it.long("size") ?: 0)
}

private fun parseMemory(o: JsonObject): MemoryOverview =
    MemoryOverview(
        autoMemory = o.bool("autoMemory") == true,
        forcedOff = o.bool("forcedOff") == true,
        customDir = o.str("customDir")?.ifEmpty { null },
        instructions = configFile(o.obj("instructions")) ?: ConfigFile("", false, 0),
        projects =
            o.arr("projects").objects().map {
                MemoryProject(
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
                MemoryEntry(
                    file = it.str("path").orEmpty(),
                    fileName = it.str("fileName").orEmpty(),
                    name = it.str("name").orEmpty(),
                    description = it.str("description").orEmpty(),
                    type = it.str("type").orEmpty(),
                    size = it.long("size") ?: 0,
                )
            },
        autoDream = o.bool("autoDream") == true,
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

private fun autoModeJson(autoMode: AutoModeConfig?): JsonElement {
    if (autoMode == null) return JsonNull
    return buildJsonObject {
        if (autoMode.allow.isNotEmpty()) put("allow", jsonStrings(autoMode.allow))
        if (autoMode.environment.isNotEmpty()) put("environment", jsonStrings(autoMode.environment))
        if (autoMode.hardDeny.isNotEmpty()) put("hard_deny", jsonStrings(autoMode.hardDeny))
        if (autoMode.softDeny.isNotEmpty()) put("soft_deny", jsonStrings(autoMode.softDeny))
    }
}

private fun parseAutoMode(o: JsonObject?): AutoModeConfig? = o?.let {
    AutoModeConfig(
        allow = it.arr("allow").strings(),
        environment = it.arr("environment").strings(),
        hardDeny = it.arr("hard_deny").strings(),
        softDeny = it.arr("soft_deny").strings(),
    )
}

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
        autoMode = parseAutoMode(o.obj("autoMode")),
        additionalDirectories = o.arr("additionalDirectories").strings(),
        disableBypassPermissionsMode = o.str("disableBypassPermissionsMode").orEmpty(),
    )
}
