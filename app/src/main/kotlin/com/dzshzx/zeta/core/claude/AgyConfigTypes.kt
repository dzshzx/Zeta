package com.dzshzx.zeta.core.claude

import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.callCore
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.jsonStrings
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.put

@Serializable
data class AgyOrchestrator(
    val planner: String = "",
    val executor: String = "",
    val plannerModel: String = "",
    val plannerEffort: String = "",
    val executorModel: String = "",
    val executorEffort: String = "",
)

data class AgyOrchestratorPatch(
    val planner: String? = null,
    val executor: String? = null,
    val plannerModel: String? = null,
    val plannerEffort: String? = null,
    val executorModel: String? = null,
    val executorEffort: String? = null,
) {
    companion object {
        fun planner(model: String, effort: String? = null) =
            AgyOrchestratorPatch(plannerModel = model, plannerEffort = effort)

        fun executor(model: String, effort: String? = null) =
            AgyOrchestratorPatch(executorModel = model, executorEffort = effort)
    }
}

@Serializable
data class AgySandboxProxy(
    val http: String = "",
    val https: String = "",
    val noProxy: String = "",
    val username: String = "",
    val hasPassword: Boolean = false,
)

data class AgySandboxProxyPatch(
    val http: String? = null,
    val https: String? = null,
    val noProxy: String? = null,
    val username: String? = null,
    val password: String? = null,
    val clearPassword: Boolean = false,
)

@Serializable data class AgyGCP(val project: String = "", val location: String = "")

@Serializable
data class AgySettings(
    val enableTerminalSandbox: Boolean = false,
    val allowNonWorkspaceAccess: Boolean = false,
    val artifactReviewPolicy: String = "",
    val useG1Credits: Boolean = false,
    val queuedMessages: String = "",
    val orchestrator: AgyOrchestrator = AgyOrchestrator(),
    val sandboxProxy: AgySandboxProxy = AgySandboxProxy(),
    val trustedWorkspaces: List<String> = emptyList(),
    val customModelsConfig: String = "",
    val gcp: AgyGCP = AgyGCP(),
)

data class AgySettingsPatch(
    val toolPermission: String? = null,
    val enableTerminalSandbox: Boolean? = null,
    val allowNonWorkspaceAccess: Boolean? = null,
    val artifactReviewPolicy: String? = null,
    val useG1Credits: Boolean? = null,
    val queuedMessages: String? = null,
    val orchestrator: AgyOrchestratorPatch? = null,
    val sandboxProxy: AgySandboxProxyPatch? = null,
    val trustedWorkspaces: List<String>? = null,
    val customModelsConfig: String? = null,
    val gcp: AgyGCP? = null,
)

/** 经 Go 共用中枢 `claudecfg.agy.read` 读取主机 [backend] 的 Antigravity 高级设置。阻塞，别在主线程上调用。 */
fun ConversationHub.readAgySettings(backend: String): AgySettings {
    val bridge = configBridge ?: throw ServeError(unavailableReason(backend))
    return bridge.readAgySettings(backend)
}

/** 经 Go 共用中枢 `claudecfg.agy.update` 按类型化补丁局部更新主机 [backend] 的 Antigravity 高级设置。阻塞，别在主线程上调用。 */
fun ConversationHub.updateAgySettings(backend: String, patch: AgySettingsPatch): AgySettings {
    val bridge = configBridge ?: throw ServeError(unavailableReason(backend))
    return bridge.updateAgySettings(backend, patch)
}

data class AgyPlugin(
    val name: String,
    val version: String = "",
    val description: String = "",
    val enabled: Boolean = false,
    val source: String = "",
)

data class AgyHookEntry(
    val name: String,
    val scope: String,
    val plugin: String = "",
    val readOnly: Boolean = false,
    val enabled: Boolean = true,
    val event: String = "",
    val matcher: String = "",
    val command: String = "",
    val timeout: Int = 0,
    val events: List<String> = emptyList(),
    val commandCount: Int = 0,
)

data class AgyHooksView(
    val userPath: String,
    val projectPath: String = "",
    val hooks: List<AgyHookEntry> = emptyList(),
)

data class AgyHookDraft(
    val originalName: String = "",
    val name: String,
    val scope: String,
    val enabled: Boolean,
    val event: String,
    val matcher: String = "",
    val command: String,
    val timeout: Int = 0,
)

data class AgySidecar(
    val id: String,
    val displayName: String,
    val description: String = "",
    val command: String = "",
    val builtin: String = "",
    val restartPolicy: String = "",
    val plugin: String = "",
    val enabled: Boolean = false,
    val projectId: String = "",
)

/** Antigravity 专有配置 RPC 客户端（plugins / hooks / sidecars）。 */
class AgyConfigCore(
    call: (method: String, params: JsonObject, timeoutMs: Long) -> JsonElement?,
) {
    companion object {
        fun of(hub: ConversationHub, backend: String) = AgyConfigCore { method, params, timeoutMs ->
            hub.callCore(backend, method, params, timeoutMs)
        }
    }

    /** 请求的发法（带 `harness`、超时、坏回复报错）与 Claude Code 配置共用一套。 */
    private val core = ClaudeConfigCore(Harnesses.AGY, call)

    fun plugins(): List<AgyPlugin> = core.list("config.plugins.list").map(::parseAgyPlugin)

    fun setPluginEnabled(name: String, enabled: Boolean): List<AgyPlugin> =
        core
            .list("config.plugins.setEnabled") {
                put("name", name)
                put("enabled", enabled)
            }
            .map(::parseAgyPlugin)

    fun installPlugin(target: String): List<AgyPlugin> =
        core
            .list("config.plugins.install", ClaudeConfigCore.SLOW_TIMEOUT_MS) {
                put("target", target)
            }
            .map(::parseAgyPlugin)

    fun uninstallPlugin(name: String): List<AgyPlugin> =
        core
            .list("config.plugins.uninstall", ClaudeConfigCore.SLOW_TIMEOUT_MS) {
                put("name", name)
            }
            .map(::parseAgyPlugin)

    fun hooks(cwd: String): AgyHooksView =
        parseAgyHooks(core.result("config.hooks.read") { put("cwd", cwd) })

    fun setHookEnabled(cwd: String, scope: String, name: String, enabled: Boolean): AgyHooksView =
        parseAgyHooks(
            core.result("config.hooks.setEnabled") {
                put("cwd", cwd)
                put("scope", scope)
                put("name", name)
                put("enabled", enabled)
            },
        )

    fun saveHook(cwd: String, draft: AgyHookDraft): AgyHooksView =
        parseAgyHooks(
            core.result("config.hooks.save") {
                put("cwd", cwd)
                put(
                    "draft",
                    buildJsonObject {
                        put("originalName", draft.originalName)
                        put("name", draft.name)
                        put("scope", draft.scope)
                        put("enabled", draft.enabled)
                        put("event", draft.event)
                        put("matcher", draft.matcher)
                        put("command", draft.command)
                        if (draft.timeout > 0) put("timeout", draft.timeout)
                    },
                )
            },
        )

    fun deleteHook(cwd: String, scope: String, name: String): AgyHooksView =
        parseAgyHooks(
            core.result("config.hooks.delete") {
                put("cwd", cwd)
                put("scope", scope)
                put("name", name)
            },
        )

    fun sidecars(): List<AgySidecar> = core.list("config.sidecars.list").map(::parseAgySidecar)

    fun setSidecarEnabled(id: String, enabled: Boolean): List<AgySidecar> =
        core
            .list("config.sidecars.setEnabled") {
                put("id", id)
                put("enabled", enabled)
            }
            .map(::parseAgySidecar)
}

internal fun AgySettingsPatch.toJsonObject(): JsonObject = buildJsonObject {
    toolPermission?.let { put("toolPermission", it) }
    enableTerminalSandbox?.let { put("enableTerminalSandbox", it) }
    allowNonWorkspaceAccess?.let { put("allowNonWorkspaceAccess", it) }
    artifactReviewPolicy?.let { put("artifactReviewPolicy", it) }
    useG1Credits?.let { put("useG1Credits", it) }
    queuedMessages?.let { put("queuedMessages", it) }
    orchestrator?.let { put("orchestrator", it.toJsonObject()) }
    sandboxProxy?.let { put("sandboxProxy", it.toJsonObject()) }
    trustedWorkspaces?.let { put("trustedWorkspaces", jsonStrings(it)) }
    customModelsConfig?.let { put("customModelsConfig", it) }
    gcp?.let { put("gcp", it.toJsonObject()) }
}

private fun AgyOrchestratorPatch.toJsonObject(): JsonObject = buildJsonObject {
    planner?.let { put("planner", it) }
    executor?.let { put("executor", it) }
    plannerModel?.let { put("plannerModel", it) }
    plannerEffort?.let { put("plannerEffort", it) }
    executorModel?.let { put("executorModel", it) }
    executorEffort?.let { put("executorEffort", it) }
}

private fun AgySandboxProxyPatch.toJsonObject(): JsonObject = buildJsonObject {
    http?.let { put("http", it) }
    https?.let { put("https", it) }
    noProxy?.let { put("noProxy", it) }
    username?.let { put("username", it) }
    password?.takeIf { it.isNotEmpty() }?.let { put("password", it) }
    if (clearPassword) put("clearPassword", true)
}

private fun AgyGCP.toJsonObject(): JsonObject = buildJsonObject {
    put("project", project)
    put("location", location)
}

internal fun parseAgySettings(o: JsonObject): AgySettings {
    val orch = o.obj("orchestrator")
    val proxy = o.obj("sandboxProxy")
    val gcp = o.obj("gcp")
    return AgySettings(
        enableTerminalSandbox = o.bool("enableTerminalSandbox") == true,
        allowNonWorkspaceAccess = o.bool("allowNonWorkspaceAccess") == true,
        artifactReviewPolicy = o.str("artifactReviewPolicy").orEmpty(),
        useG1Credits = o.bool("useG1Credits") == true,
        queuedMessages = o.str("queuedMessages").orEmpty(),
        orchestrator =
            AgyOrchestrator(
                planner = orch?.str("planner").orEmpty(),
                executor = orch?.str("executor").orEmpty(),
                plannerModel = orch?.str("plannerModel").orEmpty(),
                plannerEffort = orch?.str("plannerEffort").orEmpty(),
                executorModel = orch?.str("executorModel").orEmpty(),
                executorEffort = orch?.str("executorEffort").orEmpty(),
            ),
        sandboxProxy =
            AgySandboxProxy(
                http = proxy?.str("http").orEmpty(),
                https = proxy?.str("https").orEmpty(),
                noProxy = proxy?.str("noProxy").orEmpty(),
                username = proxy?.str("username").orEmpty(),
                hasPassword = proxy?.bool("hasPassword") == true,
            ),
        trustedWorkspaces = o.arr("trustedWorkspaces").stringItems(),
        customModelsConfig = o.str("customModelsConfig").orEmpty(),
        gcp = AgyGCP(gcp?.str("project").orEmpty(), gcp?.str("location").orEmpty()),
    )
}

private fun parseAgyPlugin(o: JsonObject): AgyPlugin =
    AgyPlugin(
        name = o.str("name").orEmpty(),
        version = o.str("version").orEmpty(),
        description = o.str("description").orEmpty(),
        enabled = o.bool("enabled") == true,
        source = o.str("source").orEmpty(),
    )

private fun parseAgyHooks(o: JsonObject): AgyHooksView =
    AgyHooksView(
        userPath = o.str("userPath").orEmpty(),
        projectPath = o.str("projectPath").orEmpty(),
        hooks =
            o.arr("hooks").orEmpty().filterIsInstance<JsonObject>().map { h ->
                AgyHookEntry(
                    name = h.str("name").orEmpty(),
                    scope = h.str("scope").orEmpty(),
                    plugin = h.str("plugin").orEmpty(),
                    readOnly = h.bool("readOnly") == true,
                    enabled = h.bool("enabled") != false,
                    event = h.str("event").orEmpty(),
                    matcher = h.str("matcher").orEmpty(),
                    command = h.str("command").orEmpty(),
                    timeout = h.int("timeout") ?: 0,
                    events = h.arr("events").stringItems(),
                    commandCount = h.int("commandCount") ?: 0,
                )
            },
    )

private fun parseAgySidecar(o: JsonObject): AgySidecar =
    AgySidecar(
        id = o.str("id").orEmpty(),
        displayName = o.str("displayName").orEmpty(),
        description = o.str("description").orEmpty(),
        command = o.str("command").orEmpty(),
        builtin = o.str("builtin").orEmpty(),
        restartPolicy = o.str("restartPolicy").orEmpty(),
        plugin = o.str("plugin").orEmpty(),
        enabled = o.bool("enabled") == true,
        projectId = o.str("projectId").orEmpty(),
    )

private fun JsonArray?.stringItems(): List<String> =
    orEmpty().mapNotNull { (it as? JsonPrimitive)?.contentOrNull }
