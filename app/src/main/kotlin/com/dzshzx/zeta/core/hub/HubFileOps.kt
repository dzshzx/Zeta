package com.dzshzx.zeta.core.hub

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.fileBaseName
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.io.File
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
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

@Immutable
data class RemoteFileEntry(
    val name: String,
    val isDir: Boolean,
    val kind: String = "",
    val size: Long = 0L,
    val mtime: Long = 0L,
)

@Immutable
data class RemoteFileListing(
    val path: String,
    val total: Int,
    val truncated: Boolean,
    val entries: List<RemoteFileEntry>,
)

@Immutable
data class ArchiveEntry(
    val path: String,
    val isDir: Boolean,
    val size: Long,
    val compressedSize: Long,
    val mtime: Long,
    val kind: String,
    val mime: String,
)

@Immutable
data class ArchiveListing(
    val path: String,
    val format: String,
    val total: Int,
    val truncated: Boolean,
    val entries: List<ArchiveEntry>,
)

/** 合并进统一 [HubBridge] 的远端文件元信息、文本读取与流式下载操作子模块。 */
class HubFileOps internal constructor(private val runtime: HubBridgeRuntime) {
    fun listDir(backend: String, path: String): Result<RemoteFileListing> = runCatching {
        parseDirListing(call("files.ls", backend, path, LIST_TIMEOUT_MS), fallbackPath = path)
    }

    fun stat(backend: String, path: String): Result<RemoteFileStat> = runCatching {
        parseStat(call("files.stat", backend, path, STAT_TIMEOUT_MS), fallbackPath = path)
    }

    fun read(
        backend: String,
        path: String,
        maxBytes: Long = DEFAULT_TEXT_READ_BYTES,
    ): Result<RemoteFileText> = runCatching {
        parseRead(
            call("files.read", backend, path, READ_TIMEOUT_MS) {
                put("bytes", maxBytes.coerceAtLeast(0L))
            },
        )
    }

    fun download(
        backend: String,
        path: String,
        localFile: File,
        limitBytes: Long = 0L,
        document: String? = null,
    ): Result<Long> = runCatching {
        require(document == null || document.isNotBlank()) { "missing document" }
        localFile.parentFile?.mkdirs()
        val reply =
            call("files.download", backend, path, DOWNLOAD_TIMEOUT_MS) {
                put("local", localFile.absolutePath)
                if (document != null) put("document", document)
                put("limit", limitBytes.coerceAtLeast(0L))
            }
        reply.long("bytes") ?: localFile.length()
    }

    fun archiveList(backend: String, path: String): Result<ArchiveListing> = runCatching {
        parseArchiveListing(
            call("files.archive_ls", backend, path, READ_TIMEOUT_MS),
            fallbackPath = path,
        )
    }

    fun archiveExtractEntry(
        backend: String,
        archivePath: String,
        entryPath: String,
        localFile: File,
        limitBytes: Long = 0L,
    ): Result<Long> = runCatching {
        require(entryPath.isNotBlank()) { "missing entry" }
        localFile.parentFile?.mkdirs()
        val reply =
            call("files.archive_entry", backend, archivePath, DOWNLOAD_TIMEOUT_MS) {
                put("entry", entryPath)
                put("local", localFile.absolutePath)
                put("limit", limitBytes.coerceAtLeast(0L))
            }
        reply.long("bytes") ?: localFile.length()
    }

    private fun call(
        method: String,
        backend: String,
        path: String,
        timeoutMs: Long,
        extra: JsonObjectBuilder.() -> Unit = {},
    ): JsonObject {
        val cleanBackend = backend.trim()
        require(cleanBackend.isNotEmpty()) { "missing backend" }
        require(path.isNotBlank()) { "missing path" }
        val client =
            runtime.ensureReadyClient("files") ?: throw HubException(Strings.sshNoResponse())
        val params = buildJsonObject {
            put("backend", cleanBackend)
            put("path", path)
            extra()
        }
        return client.call(method, params, timeoutMs).jsonObject
    }

    companion object {
        private const val LIST_TIMEOUT_MS = 15_000L
        private const val STAT_TIMEOUT_MS = 70_000L
        private const val READ_TIMEOUT_MS = 90_000L
        private const val DOWNLOAD_TIMEOUT_MS = 6L * 60_000L
        const val DEFAULT_TEXT_READ_BYTES = 4L * 1024 * 1024

        internal fun parseDirListing(obj: JsonObject, fallbackPath: String): RemoteFileListing {
            val entries =
                obj.arr("entries").orEmpty().filterIsInstance<JsonObject>().mapNotNull { e ->
                    val name = e.str("name")?.takeIf { it.isNotBlank() } ?: return@mapNotNull null
                    RemoteFileEntry(
                        name = name,
                        isDir = e.flag("dir"),
                        kind = e.str("kind").orEmpty(),
                        size = e.long("size") ?: 0L,
                        mtime = e.long("mtime") ?: 0L,
                    )
                }
            return RemoteFileListing(
                path = obj.str("path").orEmpty().ifBlank { fallbackPath },
                total = obj.int("total") ?: entries.size,
                truncated = obj.flag("truncated"),
                entries = entries,
            )
        }

        internal fun parseStat(obj: JsonObject, fallbackPath: String): RemoteFileStat {
            val resolvedPath = obj.str("path").orEmpty().ifBlank { fallbackPath }
            return RemoteFileStat(
                path = resolvedPath,
                name = obj.str("name").orEmpty().ifBlank { fileBaseName(resolvedPath) },
                isDir = obj.flag("dir"),
                size = obj.long("size") ?: 0L,
                mtime = obj.long("mtime") ?: 0L,
                kind = obj.str("kind").orEmpty(),
                mime = obj.str("mime").orEmpty(),
            )
        }

        internal fun parseRead(obj: JsonObject): RemoteFileText =
            RemoteFileText(
                size = obj.long("size") ?: 0L,
                truncated = obj.flag("truncated"),
                text = obj.str("text").orEmpty(),
                isBinary = obj.flag("binary"),
            )

        internal fun parseArchiveListing(obj: JsonObject, fallbackPath: String): ArchiveListing {
            val entries =
                obj.arr("entries").orEmpty().filterIsInstance<JsonObject>().mapNotNull { e ->
                    val p = e.str("path")?.takeIf { it.isNotBlank() } ?: return@mapNotNull null
                    ArchiveEntry(
                        path = p,
                        isDir = e.flag("dir"),
                        size = e.long("size") ?: 0L,
                        compressedSize = e.long("compressed_size") ?: 0L,
                        mtime = e.long("mtime") ?: 0L,
                        kind = e.str("kind").orEmpty(),
                        mime = e.str("mime").orEmpty(),
                    )
                }
            return ArchiveListing(
                path = obj.str("path").orEmpty().ifBlank { fallbackPath },
                format = obj.str("format").orEmpty(),
                total = obj.int("total") ?: entries.size,
                truncated = obj.flag("truncated"),
                entries = entries,
            )
        }
    }
}
