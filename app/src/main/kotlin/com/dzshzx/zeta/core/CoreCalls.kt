package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.conv.ClaudeUpdate
import com.dzshzx.zeta.core.conv.HostCpu
import com.dzshzx.zeta.core.hub.ConfigHubBridge
import com.dzshzx.zeta.i18n.Strings
import java.io.IOException
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** 核心 RPC 返回错误、连接不可用或超时时抛出的异常；[code] 为核心返回的机器可读错误码（可空）。 */
class ServeError(message: String, val code: String? = null) : IOException(message)

/** 常规核心 RPC 请求默认超时（毫秒）。 */
const val DEFAULT_CORE_TIMEOUT_MS = 30_000L

/** 安装/更新类慢请求（`system.claude_*` / `system.agy_*`）超时（毫秒）。 */
private const val UPDATE_TIMEOUT_MS = 360_000L

/**
 * 经 Go 共用中枢 `zeta-hub` 的 `core` RPC 转发请求到主机 [backend]（`config.*`、`diag.*`、`system.*`、
 * `storage.*`、`images.*` 及只读的 `sessions.image`、`sessions.export`、`conv.image`）。 阻塞，别在主线程上调用。
 */
fun ConversationHub.callCore(
    backend: String,
    method: String,
    params: JsonObject,
    timeoutMs: Long = DEFAULT_CORE_TIMEOUT_MS,
): JsonElement? {
    val bridge = configBridge ?: throw ServeError(unavailableReason(backend))
    if (!ConfigHubBridge.isForwardable(method)) {
        throw ServeError("unsupported core method: $method")
    }
    return bridge.callCore(backend, method, params, timeoutMs)
}

/** 主机 [backend] 设的「闲置超时」（分钟，0 是不自动结束）。阻塞，别在主线程上调用。 */
fun ConversationHub.idleMinutes(backend: String): Int {
    val reply = callCore(backend, "system.idle", JsonObject(emptyMap())) as? JsonObject
    return reply?.int("minutes") ?: throw ServeError(Strings.coreConvNoIdleReply())
}

/** 改主机 [backend] 的「闲置超时」，返回写下的值。阻塞，别在主线程上调用。 */
fun ConversationHub.setIdleMinutes(backend: String, minutes: Int): Int {
    val reply =
        callCore(backend, "system.set_idle", buildJsonObject { put("minutes", minutes) })
            as? JsonObject
    return reply?.int("minutes") ?: throw ServeError(Strings.coreConvNoIdleReply())
}

/** 主机 [backend] 上 Claude Code 的版本，没装时为 null。阻塞，别在主线程上调用。 */
fun ConversationHub.claudeVersion(backend: String): String? =
    (callCore(backend, "system.claude", JsonObject(emptyMap())) as? JsonObject)
        ?.str("version")
        ?.ifEmpty { null }

/** 在主机 [backend] 上执行 `claude update`。阻塞几分钟，别在主线程上调用。 */
fun ConversationHub.updateClaude(backend: String): ClaudeUpdate =
    parseCliUpdate(
        callCore(backend, "system.claude_update", JsonObject(emptyMap()), UPDATE_TIMEOUT_MS),
    )

/** 在主机 [backend] 上通过官方安装脚本安装 Claude Code。阻塞几分钟，别在主线程上调用。 */
fun ConversationHub.installClaude(backend: String): ClaudeUpdate =
    parseCliUpdate(
        callCore(backend, "system.claude_install", JsonObject(emptyMap()), UPDATE_TIMEOUT_MS),
    )

/** 主机 [backend] 上 Antigravity CLI 的版本，没装时为 null。阻塞，别在主线程上调用。 */
fun ConversationHub.agyVersion(backend: String): String? =
    (callCore(backend, "system.agy", JsonObject(emptyMap())) as? JsonObject)
        ?.str("version")
        ?.ifEmpty { null }

/** 在主机 [backend] 上更新 Antigravity CLI。阻塞几分钟，别在主线程上调用。 */
fun ConversationHub.updateAgy(backend: String): ClaudeUpdate =
    parseCliUpdate(
        callCore(backend, "system.agy_update", JsonObject(emptyMap()), UPDATE_TIMEOUT_MS),
    )

/** 在主机 [backend] 上通过官方安装脚本安装 Antigravity CLI。阻塞几分钟，别在主线程上调用。 */
fun ConversationHub.installAgy(backend: String): ClaudeUpdate =
    parseCliUpdate(
        callCore(backend, "system.agy_install", JsonObject(emptyMap()), UPDATE_TIMEOUT_MS),
    )

/** 主机 [backend] 的整机 CPU 忙碌百分比与核数；读不到返回 null。阻塞，别在主线程上调用。 */
fun ConversationHub.hostCpu(backend: String): HostCpu? {
    val reply =
        runCatching { callCore(backend, "system.cpu", JsonObject(emptyMap()), 10_000L) }.getOrNull()
            as? JsonObject ?: return null
    val cores = reply.int("cores") ?: 0
    val percent = reply.int("percent")
    if (percent == null && cores <= 0) return null
    return HostCpu(percent, cores)
}

private fun parseCliUpdate(result: JsonElement?): ClaudeUpdate {
    val obj = result as? JsonObject ?: throw ServeError(Strings.coreConvNoUpdateReply())
    return ClaudeUpdate(
        ok = obj.bool("ok") == true,
        before = obj.str("before")?.ifEmpty { null },
        version = obj.str("version")?.ifEmpty { null },
        output = obj.str("output").orEmpty(),
    )
}

/** 一串字符串写成 JSON 数组（核心方法的参数用）。 */
fun jsonStrings(values: Iterable<String>): JsonArray = JsonArray(values.map { JsonPrimitive(it) })
