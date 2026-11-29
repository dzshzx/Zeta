package com.dzshzx.zeta.core.diag

import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.HelperServe
import com.dzshzx.zeta.core.callCore
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put

/** 核心 `diag.tail` 返回的单个日志文件尾部。 */
data class DiagTail(val text: String, val size: Long, val truncated: Boolean)

/**
 * 经核心 `diag.files` / `diag.tail`（`docs/core.md`「诊断」）读取任意设备（手机本机、经 Debian 远程或直连远程）的日志。 不依赖手机本机
 * Debian，只读且可由核心直接脱敏。
 */
object DiagCore {
    const val TIMEOUT_MS = 30_000L

    /** 列出设备 [backend] 上的可看日志文件；失败抛异常。 */
    fun files(
        hub: ConversationHub,
        backend: String,
        timeoutMs: Long = TIMEOUT_MS,
    ): List<LogFile> {
        val result = hub.callCore(backend, "diag.files", JsonObject(emptyMap()), timeoutMs)
        return parseFiles(result)
    }

    /** 读取设备 [backend] 上日志文件 [path] 的最后 64 KB；支持通过已有 [serve] 复用连接批量读取。 */
    fun tail(
        serve: HelperServe,
        path: String,
        redact: Boolean = true,
        timeoutMs: Long = TIMEOUT_MS,
    ): DiagTail? {
        val params = buildJsonObject {
            put("path", path)
            put("redact", redact)
        }
        return parseTail(serve.call("diag.tail", params, timeoutMs))
    }

    /** 读取设备 [backend] 上日志文件 [path] 的最后 64 KB；失败抛异常。 */
    fun tail(
        hub: ConversationHub,
        backend: String,
        path: String,
        redact: Boolean = true,
        timeoutMs: Long = TIMEOUT_MS,
    ): DiagTail? {
        val params = buildJsonObject {
            put("path", path)
            put("redact", redact)
        }
        return parseTail(hub.callCore(backend, "diag.tail", params, timeoutMs))
    }

    /** 解析核心 `diag.files` 的应答，忽略未知类别，按类别顺序与修改时间倒序排列。 */
    fun parseFiles(result: JsonElement?): List<LogFile> {
        val array = (result as? JsonObject)?.get("files") as? JsonArray ?: return emptyList()
        val parsed = ArrayList<LogFile>(array.size)
        for (item in array) {
            val obj = runCatching { item.jsonObject }.getOrNull() ?: continue
            val kindCode = obj["kind"]?.jsonPrimitive?.content ?: continue
            val kind = LogKind.entries.firstOrNull { it.code == kindCode } ?: continue
            val path =
                obj["path"]?.jsonPrimitive?.content?.takeIf { it.startsWith("/") } ?: continue
            val size = obj["size"]?.jsonPrimitive?.longOrNull ?: 0L
            val modified = obj["modified"]?.jsonPrimitive?.longOrNull ?: 0L
            val title = obj["title"]?.jsonPrimitive?.content?.trim().orEmpty()
            parsed += LogFile(kind, path, size, modified, title)
        }
        return parsed
            .distinctBy { it.path }
            .sortedWith(compareBy<LogFile> { it.kind.ordinal }.thenByDescending { it.modified })
    }

    /** 解析核心 `diag.tail` 的应答。 */
    fun parseTail(result: JsonElement?): DiagTail? {
        val obj = result as? JsonObject ?: return null
        val text = obj["text"]?.jsonPrimitive?.content ?: return null
        val size = obj["size"]?.jsonPrimitive?.longOrNull ?: text.length.toLong()
        val truncated = obj["truncated"]?.jsonPrimitive?.booleanOrNull ?: false
        return DiagTail(text, size, truncated)
    }
}
