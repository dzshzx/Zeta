package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.conv.ClaudeUpdate
import com.dzshzx.zeta.core.conv.HostCpu
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubTransport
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

/** 主机 [backend] 上命令行工具 [harness] 的版本（`system.<工具名>`），没装时为 null。阻塞，别在主线程上调用。 */
fun HubBridge.cliVersion(backend: String, harness: String): String? =
    (callCore(backend, "system.$harness", JsonObject(emptyMap())) as? JsonObject)
        ?.str("version")
        ?.ifEmpty { null }

/** 在主机 [backend] 上更新命令行工具 [harness]（`system.<工具名>_update`）。阻塞几分钟，别在主线程上调用。 */
fun HubBridge.updateCli(backend: String, harness: String): ClaudeUpdate =
    parseCliUpdate(callCore(backend, "system.${harness}_update", JsonObject(emptyMap())))

/** 在主机 [backend] 上通过官方安装脚本安装命令行工具 [harness]（`system.<工具名>_install`）。阻塞几分钟，别在主线程上调用。 */
fun HubBridge.installCli(backend: String, harness: String): ClaudeUpdate =
    parseCliUpdate(callCore(backend, "system.${harness}_install", JsonObject(emptyMap())))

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

private fun parseCliUpdate(result: JsonElement?): ClaudeUpdate {
    val obj = result as? JsonObject ?: throw ServeError(Strings.coreConvNoUpdateReply())
    return ClaudeUpdate(
        ok = obj.bool("ok") == true,
        before = obj.str("before")?.ifEmpty { null },
        version = obj.str("version")?.ifEmpty { null },
        output = obj.str("output").orEmpty(),
        note = obj.str("note").orEmpty(),
    )
}

/** 一次核心 CLI 安装/更新的结果摘要：优先用核心生成的本地化 [ClaudeUpdate.note]，缺失时回退输出最后一行或通用兜底。 */
internal fun cliActionNote(u: ClaudeUpdate, harness: String = Harnesses.DEFAULT): String =
    u.note.ifBlank {
        u.output.lines().lastOrNull { it.isNotBlank() }
            ?: if (u.ok) Strings.updateUpToDate() else cliUpdateFallbackError(harness)
    }

internal fun cliUpdateFallbackError(harness: String): String =
    Strings.settingsClaudeUpdateError(Harnesses.desc(harness).command)

/** 一串字符串写成 JSON 数组（核心方法的参数用）。 */
fun jsonStrings(values: Iterable<String>): JsonArray = JsonArray(values.map { JsonPrimitive(it) })
