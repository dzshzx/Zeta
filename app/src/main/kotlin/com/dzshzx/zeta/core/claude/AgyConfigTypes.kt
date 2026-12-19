package com.dzshzx.zeta.core.claude

import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.callCore
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubTransport
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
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

@Serializable
data class AgyOrchestratorDraft(
    val plannerModel: String = "",
    val plannerEffort: String = "",
    val executorModel: String = "",
    val executorEffort: String = "",
)

@Serializable
data class AgySandboxProxy(
    val http: String = "",
    val https: String = "",
    val noProxy: String = "",
    val username: String = "",
    val hasPassword: Boolean = false,
)

@Serializable
data class AgySandboxProxyDraft(
    val http: String = "",
    val https: String = "",
    val noProxy: String = "",
    val username: String = "",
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
    val orchestrator: AgyOrchestrator = AgyOrchestrator(),
    val sandboxProxy: AgySandboxProxy = AgySandboxProxy(),
    val trustedWorkspaces: List<String> = emptyList(),
    val customModelsConfig: String = "",
    val gcp: AgyGCP = AgyGCP(),
)

/**
 * 提交给核心 `config.agy.settings.update` 的整页结构化草稿（对应 Go `coreapi.AgySettingsDraft`）。
 *
 * 和打开时读到的 [AgySettings] 一起发，核心只写改过的字段。[toolPermission] 为 null 时不改；代理密码留空不变，
 * [AgySandboxProxyDraft.clearPassword] 为真时清空；[trustedWorkspaces] 总是序列化成 JSON 数组。
 */
@Serializable
data class AgySettingsSaveDraft(
    val toolPermission: String? = null,
    val enableTerminalSandbox: Boolean = false,
    val allowNonWorkspaceAccess: Boolean = false,
    val artifactReviewPolicy: String = "",
    val useG1Credits: Boolean = false,
    val orchestrator: AgyOrchestratorDraft = AgyOrchestratorDraft(),
    val sandboxProxy: AgySandboxProxyDraft = AgySandboxProxyDraft(),
    val trustedWorkspaces: List<String> = emptyList(),
    val customModelsConfig: String = "",
    val gcp: AgyGCP = AgyGCP(),
)

/** 经 `"core"` 透传 `config.agy.settings.read` 读取主机 [backend] 的 Antigravity 高级设置。阻塞，别在主线程上调用。 */
fun HubBridge.readAgySettings(backend: String): AgySettings =
    AgyConfigCore.of(this, backend).settings()

/**
 * 经 `"core"` 透传 `config.agy.settings.update` 保存主机 [backend] 的 Antigravity 高级设置。阻塞，别在主线程上调用。
 *
 * 带上打开（或上次保存）时读到的 [base] 和整页草稿 [draft]，核心只写改过的字段。
 */
fun HubBridge.saveAgySettings(
    backend: String,
    base: AgySettings,
    draft: AgySettingsSaveDraft,
): AgySettings = AgyConfigCore.of(this, backend).saveSettings(base, draft)

data class AgyPlugin(
    val name: String,
    val version: String = "",
    val description: String = "",
    val enabled: Boolean = false,
    val source: String = "",
    val updatable: Boolean = true,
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
    /** 内容校验值，编辑和删除时原样带回，核心据此认出这条被改过。 */
    val rev: String = "",
)

data class AgyHooksView(
    val userPath: String,
    val projectPath: String = "",
    val hooks: List<AgyHookEntry> = emptyList(),
    val disabled: Boolean = false,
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
    val originalRev: String = "",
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

/** 工具扩展配置 RPC 客户端（plugins / hooks / sidecars / Antigravity settings）。 */
class AgyConfigCore(
    harness: String = DEFAULT_HARNESS,
    call: (method: String, params: JsonObject, timeoutMs: Long) -> JsonElement?,
) {
    val harness: String = Harnesses.normalize(harness)

    companion object {
        const val DEFAULT_HARNESS = Harnesses.AGY

        fun of(transport: HubTransport, backend: String, harness: String = DEFAULT_HARNESS) =
            AgyConfigCore(harness) { method, params, timeoutMs ->
                transport.callCore(backend, method, params, timeoutMs)
            }

        fun of(bridge: HubBridge, backend: String, harness: String = DEFAULT_HARNESS) =
            AgyConfigCore(harness) { method, params, timeoutMs ->
                bridge.callCore(backend, method, params, timeoutMs)
            }
    }

    private val core = ClaudeConfigCore(this.harness, call)

    fun settings(): AgySettings = parseAgySettings(core.result("config.agy.settings.read"))

    fun saveSettings(base: AgySettings, draft: AgySettingsSaveDraft): AgySettings =
        parseAgySettings(
            core.result("config.agy.settings.update") {
                put("base", base.toJsonObject())
                put("draft", draft.toJsonObject())
            },
        )

    fun plugins(): List<AgyPlugin> = core.list("config.plugins.list").map(::parseAgyPlugin)

    fun setPluginEnabled(name: String, enabled: Boolean): List<AgyPlugin> =
        core
            .list("config.plugins.setEnabled") {
                put("name", name)
                put("enabled", enabled)
            }
            .map(::parseAgyPlugin)

    fun installPlugin(target: String): List<AgyPlugin> =
        core.list("config.plugins.install") { put("target", target) }.map(::parseAgyPlugin)

    fun uninstallPlugin(name: String): List<AgyPlugin> =
        core.list("config.plugins.uninstall") { put("name", name) }.map(::parseAgyPlugin)

    fun updatePlugin(name: String): List<AgyPlugin> =
        core.list("config.plugins.update") { put("name", name) }.map(::parseAgyPlugin)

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
                        put("originalRev", draft.originalRev)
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

    fun deleteHook(cwd: String, scope: String, name: String, rev: String): AgyHooksView =
        parseAgyHooks(
            core.result("config.hooks.delete") {
                put("cwd", cwd)
                put("scope", scope)
                put("name", name)
                put("rev", rev)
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

private val AgyDraftJson = Json {
    encodeDefaults = true
    explicitNulls = false
}

internal fun AgySettingsSaveDraft.toJsonObject(): JsonObject =
    AgyDraftJson.encodeToJsonElement(AgySettingsSaveDraft.serializer(), this).jsonObject

/** 字段名与 Go `AgySettings` 的 json tag 一致；这里没有的 `toolPermission` 核心当空串，草稿里它为 null 时不参与比较。 */
internal fun AgySettings.toJsonObject(): JsonObject =
    AgyDraftJson.encodeToJsonElement(AgySettings.serializer(), this).jsonObject

internal fun parseAgySettings(o: JsonObject): AgySettings {
    val orch = o.obj("orchestrator")
    val proxy = o.obj("sandboxProxy")
    val gcp = o.obj("gcp")
    return AgySettings(
        enableTerminalSandbox = o.bool("enableTerminalSandbox") == true,
        allowNonWorkspaceAccess = o.bool("allowNonWorkspaceAccess") == true,
        artifactReviewPolicy = o.str("artifactReviewPolicy").orEmpty(),
        useG1Credits = o.bool("useG1Credits") == true,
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
        updatable = o.bool("updatable") != false,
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
                    rev = h.str("rev").orEmpty(),
                )
            },
        disabled = o.bool("disabled") == true,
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
