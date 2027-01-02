package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.conv.CliUpdate
import com.dzshzx.zeta.core.conv.HostCpu
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubDeviceCoreSettings
import com.dzshzx.zeta.core.hub.HubTransport
import com.dzshzx.zeta.core.hub.toDomain
import com.dzshzx.zeta.core.hub.wire.CoreSettingsWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.i18n.Strings
import java.io.IOException
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** 核心 RPC 返回错误、连接不可用或超时时抛出的异常；[code] 为核心返回的机器可读错误码（可空）。 */
class ServeError(message: String, val code: String? = null) : IOException(message)

/**
 * `"core"` 转发通道的单一固定管道护栏超时（7 分钟 > 中枢 `CLIActionTimeout` 6 分钟）。 业务超时统一由 Go 共用中枢
 * `hub/mobile/routes.go` 的 `coreTimeout` / `slowMethods` 管理，这里仅防管道死锁。
 */
const val DEFAULT_CORE_TIMEOUT_MS = 7 * 60_000L

/**
 * 经唯一中枢传输接缝 [HubTransport] 的 `core` RPC 转发请求到主机 [backend]。能转哪些方法由中枢定（hub/mobile/routes.go 的
 * `forwarded`），不在里面的中枢答出错，照常以 [ServeError] 抛出。阻塞，别在主线程上调用。
 */
fun HubTransport.callCore(
    backend: String,
    method: String,
    params: JsonObject,
    timeoutMs: Long = DEFAULT_CORE_TIMEOUT_MS,
): JsonElement? {
    val request = buildJsonObject {
        put("backend", backend)
        put("method", method)
        if (params.isNotEmpty()) put("params", params)
    }
    val result = runCatching {
        call("core", request, timeoutMs)
    }
        .getOrElse { err -> throw ServeError(err.message ?: err.javaClass.simpleName) }
    return result.takeUnless { it is JsonNull }
}

/** 经统一中枢桥接 [HubBridge] 转发 `core` RPC 到主机 [backend]。阻塞，别在主线程上调用。 */
fun HubBridge.callCore(
    backend: String,
    method: String,
    params: JsonObject,
    timeoutMs: Long = DEFAULT_CORE_TIMEOUT_MS,
): JsonElement? = config.callCore(backend, method, params, timeoutMs)

/** 主机 [backend] 设的「闲置超时」（分钟，0 是不自动结束，取自 `system.settings`）。阻塞，别在主线程上调用。 */
fun HubBridge.idleMinutes(backend: String): Int {
    val reply = callCore(backend, "system.settings", JsonObject(emptyMap())) as? JsonObject
    return reply?.int("idle_minutes") ?: throw ServeError(Strings.coreConvNoIdleReply())
}

/** 改主机 [backend] 的「闲置超时」（写入 `system.set_settings`），返回写下的值。阻塞，别在主线程上调用。 */
fun HubBridge.setIdleMinutes(backend: String, minutes: Int): Int {
    val reply =
        callCore(backend, "system.set_settings", buildJsonObject { put("idle_minutes", minutes) })
            as? JsonObject
    return reply?.int("idle_minutes") ?: throw ServeError(Strings.coreConvNoIdleReply())
}

/** 读取主机 [backend] 的核心整机配置（`system.settings`）。阻塞，别在主线程上调用。 */
fun HubBridge.coreSettings(backend: String): HubDeviceCoreSettings {
    val reply =
        callCore(backend, "system.settings", JsonObject(emptyMap())) as? JsonObject
            ?: throw ServeError(Strings.settingsThinkingTranslateLoadFailed())
    return parseCoreSettingsReply(reply)
}

/** 写入主机 [backend] 的思维链翻译配置补丁（`system.set_settings`），返回最新整机配置（绝不含明文密钥）。阻塞，别在主线程上调用。 */
fun HubBridge.setThinkingTranslateSettings(
    backend: String,
    patch: ThinkingTranslatePatch,
): HubDeviceCoreSettings {
    val params = buildJsonObject {
        patch.enabled?.let { put("thinking_translate_enabled", it) }
        patch.baseUrl?.let { put("thinking_translate_base_url", it) }
        patch.model?.let { put("thinking_translate_model", it) }
        patch.reasoningEffort?.let { put("thinking_translate_reasoning_effort", it) }
        patch.apiKey?.let { put("thinking_translate_api_key", it) }
    }
    val reply =
        callCore(backend, "system.set_settings", params) as? JsonObject
            ?: throw ServeError(Strings.settingsThinkingTranslateLoadFailed())
    return parseCoreSettingsReply(reply)
}

/**
 * 经主机 [backend] 的 `system.translate_thinking` 异步翻译单段思维链（`serve[bulk]` 通道，显式短护栏超时
 * [THINKING_TRANSLATE_TIMEOUT_MS]）。阻塞，必须在 `Dispatchers.IO` 调用。
 */
fun HubBridge.translateThinking(
    backend: String,
    text: String,
    lang: String? = null,
    manual: Boolean = false,
): ThinkingTranslateReply {
    val params = buildJsonObject {
        put("text", text)
        lang?.takeIf { it.isNotBlank() }?.let { put("lang", it) }
        put("manual", manual)
    }
    val reply =
        callCore(backend, "system.translate_thinking", params, THINKING_TRANSLATE_TIMEOUT_MS)
            as? JsonObject ?: return ThinkingTranslateReply(status = "error")
    return ThinkingTranslateReply(
        status = reply.str("status").orEmpty().ifEmpty { "error" },
        translation = reply.str("translation").orEmpty(),
        reason = reply.str("reason").orEmpty(),
    )
}

/**
 * 经主机 [backend] 的 `system.test_thinking_translate` 探测思维链翻译端点连通性（`serve[bulk]` 通道，显式短护栏超时
 * [THINKING_TRANSLATE_TIMEOUT_MS]）。[apiKey] 为 `null` 时省略该键（同源站使用已存密钥）；为 `""` 时按无密钥探测；非空时使用草稿密钥。
 * 阻塞，必须在 `Dispatchers.IO` 调用。
 */
fun HubBridge.testThinkingTranslate(
    backend: String,
    baseUrl: String? = null,
    apiKey: String? = null,
    model: String? = null,
    reasoningEffort: String? = null,
): ThinkingTranslateTestReply {
    val params = buildJsonObject {
        baseUrl?.let { put("base_url", it) }
        apiKey?.let { put("api_key", it) }
        model?.let { put("model", it) }
        reasoningEffort?.let { put("reasoning_effort", it) }
    }
    val reply =
        callCore(backend, "system.test_thinking_translate", params, THINKING_TRANSLATE_TIMEOUT_MS)
            as? JsonObject ?: return ThinkingTranslateTestReply(ok = false)
    return ThinkingTranslateTestReply(
        ok = reply.bool("ok") == true,
        error = reply.str("error").orEmpty(),
    )
}

/** `system.test_fastgui` 的显式管道护栏超时（ms，略高于中枢 `bulkMethodTimeouts` 45s，避免继承默认 7 分钟超时）。 */
const val FASTGUI_TEST_TIMEOUT_MS = 50_000L

/** `system.set_settings` 中 FastGUI 顶层配置补丁（仅写非空字段）。 */
@Immutable
data class FastGuiSettingsPatch(
    val enabled: Boolean? = null,
    val activeId: String? = null,
    val maxTurns: Int? = null,
)

/**
 * `system.save_fastgui_endpoint` 的入参：
 * - [endpointId] 为 `null` 时新建端点（省略 `endpoint_id` 由服务端生成安全 ID）；非空时更新对应端点；
 * - [apiKey] 三态：`null` 保持不变，`""` 清空已存密钥，非空写入新密钥。
 */
@Immutable
data class FastGuiEndpointSaveParams(
    val endpointId: String? = null,
    val name: String,
    val baseUrl: String,
    val model: String,
    val reasoningEffort: String = "",
    val apiKey: String? = null,
    val activate: Boolean? = null,
    val allowFailover: Boolean = false,
)

/** `system.test_fastgui` 的 RPC 返回结果。 */
@Immutable
data class FastGuiTestReply(
    val ok: Boolean,
    val error: String = "",
    val latencyMs: Long = 0L,
)

/** 写入主机 [backend] 的 FastGUI 顶层设置补丁（`system.set_settings`），返回最新整机配置。阻塞，别在主线程上调用。 */
fun HubBridge.setFastGuiSettings(
    backend: String,
    patch: FastGuiSettingsPatch,
): HubDeviceCoreSettings {
    val params = buildJsonObject {
        patch.enabled?.let { put("fastgui_enabled", it) }
        patch.activeId?.let { put("fastgui_active_id", it) }
        patch.maxTurns?.let { put("fastgui_max_turns", it) }
    }
    val reply =
        callCore(backend, "system.set_settings", params) as? JsonObject
            ?: throw ServeError(Strings.settingsFastGuiLoadFailed())
    return parseCoreSettingsReply(reply)
}

/**
 * 新增或更新主机 [backend] 的单个 FastGUI 端点配置（`system.save_fastgui_endpoint`，顶层一律用
 * `endpoint_id`）。阻塞，别在主线程上调用。
 */
fun HubBridge.saveFastGuiEndpoint(
    backend: String,
    params: FastGuiEndpointSaveParams,
): HubDeviceCoreSettings {
    val jsonParams = buildJsonObject {
        params.endpointId?.takeIf { it.isNotEmpty() }?.let { put("endpoint_id", it) }
        put("name", params.name)
        put("base_url", params.baseUrl)
        put("model", params.model)
        put("reasoning_effort", params.reasoningEffort)
        params.apiKey?.let { put("api_key", it) }
        params.activate?.let { put("activate", it) }
        put("allow_failover", params.allowFailover)
    }
    val reply =
        callCore(backend, "system.save_fastgui_endpoint", jsonParams) as? JsonObject
            ?: throw ServeError(Strings.settingsFastGuiLoadFailed())
    return parseCoreSettingsReply(reply)
}

/**
 * 删除主机 [backend] 的单个 FastGUI 端点配置（`system.delete_fastgui_endpoint`，顶层用 `endpoint_id`）。阻塞，别在主线程上调用。
 */
fun HubBridge.deleteFastGuiEndpoint(
    backend: String,
    endpointId: String,
): HubDeviceCoreSettings {
    val reply =
        callCore(
            backend,
            "system.delete_fastgui_endpoint",
            buildJsonObject { put("endpoint_id", endpointId) },
        )
            as? JsonObject ?: throw ServeError(Strings.settingsFastGuiLoadFailed())
    return parseCoreSettingsReply(reply)
}

/**
 * 经主机 [backend] 的 `system.test_fastgui` 探测 FastGUI 端点连通性（`serve[bulk]` 通道，显式护栏超时
 * [FASTGUI_TEST_TIMEOUT_MS]）。顶层一律用 `endpoint_id`；[apiKey] 为 `null` 时省略该键，为 `""` 时按无密钥探测，非空时使用草稿密钥。
 * 阻塞，必须在 `Dispatchers.IO` 调用。
 */
fun HubBridge.testFastGui(
    backend: String,
    endpointId: String? = null,
    baseUrl: String? = null,
    apiKey: String? = null,
    model: String? = null,
    reasoningEffort: String? = null,
): FastGuiTestReply {
    val params = buildJsonObject {
        endpointId?.takeIf { it.isNotEmpty() }?.let { put("endpoint_id", it) }
        baseUrl?.let { put("base_url", it) }
        apiKey?.let { put("api_key", it) }
        model?.let { put("model", it) }
        reasoningEffort?.let { put("reasoning_effort", it) }
    }
    val reply =
        callCore(backend, "system.test_fastgui", params, FASTGUI_TEST_TIMEOUT_MS) as? JsonObject
            ?: return FastGuiTestReply(ok = false)
    return FastGuiTestReply(
        ok = reply.bool("ok") == true,
        error = reply.str("error").orEmpty(),
        latencyMs = reply.long("latency_ms") ?: 0L,
    )
}

internal fun parseCoreSettingsReply(reply: JsonObject): HubDeviceCoreSettings =
    HubWireJson.decode(CoreSettingsWire.serializer(), reply, "system.settings").toDomain()

/** 主机 [backend] 上命令行工具 [harness] 的版本（`system.cli`），没装时为 null。阻塞，别在主线程上调用。 */
fun HubBridge.cliVersion(backend: String, harness: String): String? =
    (callCore(backend, "system.cli", buildJsonObject { put("harness", harness) }) as? JsonObject)
        ?.str("version")
        ?.ifEmpty { null }

/** 在主机 [backend] 上更新命令行工具 [harness]（`system.cli_update`）。阻塞几分钟，别在主线程上调用。 */
fun HubBridge.updateCli(backend: String, harness: String): CliUpdate =
    parseCliUpdate(
        callCore(backend, "system.cli_update", buildJsonObject { put("harness", harness) }),
    )

/** 在主机 [backend] 上通过官方安装脚本安装命令行工具 [harness]（`system.cli_install`）。阻塞几分钟，别在主线程上调用。 */
fun HubBridge.installCli(backend: String, harness: String): CliUpdate =
    parseCliUpdate(
        callCore(backend, "system.cli_install", buildJsonObject { put("harness", harness) }),
    )

/** 主机 [backend] 的整机 CPU 忙碌百分比与核数；读不到返回 null。阻塞，别在主线程上调用。 */
fun HubBridge.hostCpu(backend: String): HostCpu? {
    val reply =
        runCatching { callCore(backend, "system.cpu", JsonObject(emptyMap()), 10_000L) }.getOrNull()
            as? JsonObject ?: return null
    val cores = reply.int("cores") ?: 0
    val percent = reply.int("percent")
    if (percent == null && cores <= 0) return null
    return HostCpu(percent, cores)
}

private fun parseCliUpdate(result: JsonElement?): CliUpdate {
    val obj = result as? JsonObject ?: throw ServeError(Strings.coreConvNoUpdateReply())
    return CliUpdate(
        ok = obj.bool("ok") == true,
        before = obj.str("before")?.ifEmpty { null },
        version = obj.str("version")?.ifEmpty { null },
        output = obj.str("output").orEmpty(),
        note = obj.str("note").orEmpty(),
    )
}

/** 一次核心 CLI 安装/更新的结果摘要：优先用核心生成的本地化 [CliUpdate.note]，缺失时回退输出最后一行或通用兜底。 */
internal fun cliActionNote(u: CliUpdate, harness: String = Harnesses.DEFAULT): String =
    u.note.ifBlank {
        u.output.lines().lastOrNull { it.isNotBlank() }
            ?: if (u.ok) Strings.updateUpToDate() else cliUpdateFallbackError(harness)
    }

internal fun cliUpdateFallbackError(harness: String): String =
    Strings.settingsCliUpdateError(Harnesses.desc(harness).command)

/** 一串字符串写成 JSON 数组（核心方法的参数用）。 */
fun jsonStrings(values: Iterable<String>): JsonArray = JsonArray(values.map { JsonPrimitive(it) })
