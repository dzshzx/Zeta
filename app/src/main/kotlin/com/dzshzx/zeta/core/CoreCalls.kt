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
 * `storage.*`、`images.*` 及只读的 `sessions.image`、`sessions.export`、`conv.image`，另有退出登录的
 * `accounts.logout`）。 阻塞，别在主线程上调用。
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

/** 主机 [backend] 上命令行工具 [harness] 的版本（`system.<工具名>`），没装时为 null。阻塞，别在主线程上调用。 */
fun ConversationHub.cliVersion(backend: String, harness: String): String? =
    (callCore(backend, "system.$harness", JsonObject(emptyMap())) as? JsonObject)
        ?.str("version")
        ?.ifEmpty { null }

/** 在主机 [backend] 上更新命令行工具 [harness]（`system.<工具名>_update`）。阻塞几分钟，别在主线程上调用。 */
fun ConversationHub.updateCli(backend: String, harness: String): ClaudeUpdate =
    parseCliUpdate(
        callCore(backend, "system.${harness}_update", JsonObject(emptyMap()), UPDATE_TIMEOUT_MS),
    )

/** 在主机 [backend] 上通过官方安装脚本安装命令行工具 [harness]（`system.<工具名>_install`）。阻塞几分钟，别在主线程上调用。 */
fun ConversationHub.installCli(backend: String, harness: String): ClaudeUpdate =
    parseCliUpdate(
        callCore(backend, "system.${harness}_install", JsonObject(emptyMap()), UPDATE_TIMEOUT_MS),
    )

/** 退出登录最多等多久：核心自己最多做 2 分钟（Antigravity 要等它的对话进程都闲下来），这里多留半分钟。 */
private const val LOGOUT_TIMEOUT_MS = 150_000L

/**
 * 退出主机 [backend] 上工具 [harness] 在用的登录（核心 `accounts.logout`，怎么退由核心按工具定）。阻塞，别在主线程上调用；没退成时抛
 * [ServeError]，message 是核心给的原因。
 */
fun ConversationHub.logoutAccount(backend: String, harness: String) {
    callCore(
        backend,
        "accounts.logout",
        buildJsonObject { put("harness", Harnesses.normalize(harness)) },
        LOGOUT_TIMEOUT_MS,
    )
}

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
