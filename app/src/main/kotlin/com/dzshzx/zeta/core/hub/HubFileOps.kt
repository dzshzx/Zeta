package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.io.File
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put

data class RemoteFileStat(
    val path: String,
    val name: String,
    val isDir: Boolean,
    val size: Long,
    val mtime: Long,
    val kind: String,
    val mime: String,
)

data class RemoteFileText(
    val size: Long,
    val truncated: Boolean,
    val text: String,
    val isBinary: Boolean,
)

/** 合并进统一 [HubBridge] 的远端文件元信息、文本读取与流式下载操作子模块。 */
class HubFileOps internal constructor(private val runtime: HubBridgeRuntime) {
    fun stat(backend: String, path: String): Result<RemoteFileStat> = runCatching {
        val cleanBackend = backend.trim()
        require(cleanBackend.isNotEmpty()) { "missing backend" }
        require(path.isNotBlank()) { "missing path" }
        val client =
            runtime.ensureReadyClient("files") ?: throw HubException(Strings.sshNoResponse())
        val params = buildJsonObject {
            put("backend", cleanBackend)
            put("path", path)
        }
        val reply = client.call("files.stat", params, STAT_TIMEOUT_MS).jsonObject
        parseStat(reply, fallbackPath = path)
    }

    fun read(
        backend: String,
        path: String,
        maxBytes: Long = DEFAULT_TEXT_READ_BYTES,
    ): Result<RemoteFileText> = runCatching {
        val cleanBackend = backend.trim()
        require(cleanBackend.isNotEmpty()) { "missing backend" }
        require(path.isNotBlank()) { "missing path" }
        val client =
            runtime.ensureReadyClient("files") ?: throw HubException(Strings.sshNoResponse())
        val params = buildJsonObject {
            put("backend", cleanBackend)
            put("path", path)
            put("bytes", maxBytes.coerceAtLeast(0L))
        }
        val reply = client.call("files.read", params, READ_TIMEOUT_MS).jsonObject
        parseRead(reply)
    }

    fun download(
        backend: String,
        path: String,
        localFile: File,
        limitBytes: Long = 0L,
        document: String? = null,
    ): Result<Long> = runCatching {
        val cleanBackend = backend.trim()
        require(cleanBackend.isNotEmpty()) { "missing backend" }
        require(path.isNotBlank()) { "missing path" }
        localFile.parentFile?.mkdirs()
        val client =
            runtime.ensureReadyClient("files") ?: throw HubException(Strings.sshNoResponse())
        val params = buildJsonObject {
            put("backend", cleanBackend)
            put("path", path)
            put("local", localFile.absolutePath)
            if (document != null) {
                require(document.isNotBlank())
                put("document", document)
            }
            put("limit", limitBytes.coerceAtLeast(0L))
        }
        val reply = client.call("files.download", params, DOWNLOAD_TIMEOUT_MS).jsonObject
        reply["bytes"]?.jsonPrimitive?.longOrNull ?: localFile.length()
    }

    companion object {
        private const val STAT_TIMEOUT_MS = 70_000L
        private const val READ_TIMEOUT_MS = 90_000L
        private const val DOWNLOAD_TIMEOUT_MS = 6L * 60_000L
        const val DEFAULT_TEXT_READ_BYTES = 4L * 1024 * 1024

        internal fun parseStat(obj: JsonObject, fallbackPath: String): RemoteFileStat {
            val resolvedPath = obj.str("path").orEmpty().ifBlank { fallbackPath }
            val fallbackName =
                resolvedPath.substringAfterLast('/', resolvedPath).substringAfterLast('\\')
            return RemoteFileStat(
                path = resolvedPath,
                name = obj.str("name").orEmpty().ifBlank { fallbackName },
                isDir = obj.flag("dir"),
                size = obj["size"]?.jsonPrimitive?.longOrNull ?: 0L,
                mtime = obj["mtime"]?.jsonPrimitive?.longOrNull ?: 0L,
                kind = obj.str("kind").orEmpty(),
                mime = obj.str("mime").orEmpty(),
            )
        }

        internal fun parseRead(obj: JsonObject): RemoteFileText =
            RemoteFileText(
                size = obj["size"]?.jsonPrimitive?.longOrNull ?: 0L,
                truncated = obj.flag("truncated"),
                text = obj.str("text").orEmpty(),
                isBinary = obj.flag("binary"),
            )
    }
}
