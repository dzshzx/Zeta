package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.RemoteHost
import java.io.File
import java.io.IOException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.put

/** 测试专用的 `hubDir/zeta.json` 单条类型化设置项（格式对齐 `hub/settings/store.go`：`{"t":类型,"v":值}`）。 */
internal data class HubJsonEntry(val type: String, val value: JsonElement) {
    fun toJsonObject(): JsonObject = buildJsonObject {
        put("t", type)
        put("v", value)
    }

    companion object {
        private const val TYPE_STRING = "s"
        private const val TYPE_BOOL = "b"

        fun string(v: String) = HubJsonEntry(TYPE_STRING, JsonPrimitive(v))

        fun bool(v: Boolean) = HubJsonEntry(TYPE_BOOL, JsonPrimitive(v))

        fun fromJson(element: JsonElement): HubJsonEntry? {
            val obj = element as? JsonObject ?: return null
            val type =
                (obj["t"] as? JsonPrimitive)
                    ?.takeIf { it.isString }
                    ?.contentOrNull
                    ?.takeIf { it.isNotEmpty() } ?: return null
            val value = obj["v"]?.takeIf { it !is JsonNull } ?: return null
            return HubJsonEntry(type, value)
        }
    }
}

/** 测试专用的 `hubDir/zeta.json` 读写辅助，供真实 `zeta-hub` 集成测试在临时目录预置与核对设置。 */
internal object HubJsonStore {
    private const val FILE_NAME = "zeta.json"
    private val json = Json { ignoreUnknownKeys = false }

    fun fileIn(hubDir: File): File = File(hubDir, FILE_NAME)

    fun readEntries(file: File): LinkedHashMap<String, HubJsonEntry> {
        if (!file.exists()) return LinkedHashMap()
        if (!file.isFile) throw IOException("not a regular file: ${file.path}")
        val root =
            runCatching { json.parseToJsonElement(file.readText(Charsets.UTF_8)) as? JsonObject }
                .getOrNull() ?: throw IOException("invalid JSON object in ${file.path}")
        val out = LinkedHashMap<String, HubJsonEntry>()
        for ((key, raw) in root) {
            HubJsonEntry.fromJson(raw)?.let { out[key] = it }
        }
        return out
    }

    fun writeAtomic(file: File, entries: Map<String, HubJsonEntry>) {
        val root = buildJsonObject {
            for ((key, entry) in entries) {
                put(key, entry.toJsonObject())
            }
        }
        writeFileAtomic(file, root.toString().toByteArray(Charsets.UTF_8))
    }

    /** 将测试远程设备列表编码为 `hubDir/zeta.json` 的 `remoteHosts` JSON 字符串。 */
    fun encodeRemoteHosts(hosts: List<RemoteHost>): String = buildJsonArray {
        hosts.forEach {
            addJsonObject {
                put("id", it.id)
                it.customName?.let { name -> put("name", name) }
                it.hostname?.let { name -> put("hostname", name) }
                put("target", it.target)
                put("home", it.home)
                put("cwd", it.defaultCwd)
                put("via", it.via.key)
                it.hostKey?.let { key -> put("hostKey", key) }
                if (!it.connected) put("off", true)
                it.key
                    ?.takeIf { k -> it.via == RemoteHost.Via.Direct && k.isNotEmpty() }
                    ?.let { key -> put("key", key) }
            }
        }
    }
        .toString()
}
