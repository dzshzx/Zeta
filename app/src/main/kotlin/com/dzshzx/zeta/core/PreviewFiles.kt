package com.dzshzx.zeta.core

import android.content.Context
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.hub.HubFileOps
import com.dzshzx.zeta.core.hub.RemoteFileStat
import java.io.File
import java.security.MessageDigest
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.withLock

/** 在应用内直接预览 HTML / PDF 的默认文件大小上限（30 MiB），超限时提示用户下载到本地。 */
const val MAX_PREVIEW_FILE_BYTES: Long = 30L * 1024 * 1024

/** 点击聊天里的 `file://` 链接并在 `files.stat` 之后决定打开或下载的分类动作。 */
sealed interface FileOpenAction {
    data object Directory : FileOpenAction

    data object Image : FileOpenAction

    data object Document : FileOpenAction

    data object Html : FileOpenAction

    data object Pdf : FileOpenAction

    data class ConfirmDownload(val tooLargeForPreview: Boolean) : FileOpenAction
}

fun classifyFileClickAction(stat: RemoteFileStat): FileOpenAction {
    return if (stat.isDir) FileOpenAction.Directory
    else classifyFileClickAction(stat.kind, stat.size)
}

internal fun classifyFileClickAction(kind: String, size: Long): FileOpenAction {
    return when (kind.lowercase()) {
        ArtifactKind.IMAGE,
        ArtifactKind.SVG ->
            if (size <= MAX_PREVIEW_FILE_BYTES) FileOpenAction.Image
            else FileOpenAction.ConfirmDownload(true)
        ArtifactKind.MARKDOWN,
        ArtifactKind.TEXT -> FileOpenAction.Document
        ArtifactKind.HTML ->
            if (size <= MAX_PREVIEW_FILE_BYTES) {
                FileOpenAction.Html
            } else {
                FileOpenAction.ConfirmDownload(tooLargeForPreview = true)
            }
        ArtifactKind.PDF ->
            if (size <= MAX_PREVIEW_FILE_BYTES) {
                FileOpenAction.Pdf
            } else {
                FileOpenAction.ConfirmDownload(tooLargeForPreview = true)
            }
        else -> FileOpenAction.ConfirmDownload(tooLargeForPreview = false)
    }
}

/**
 * 安全解析 HTML 相对资源路径：
 * - 禁止空字节、`\`、绝对路径（`/` 开头、`\\`）、协议 URL（`http:`/`https:`/`file:`/`javascript:`/`data:`/`//...` 等）与
 *   `..` 路径段；
 * - 拒绝目录结尾 `/`；
 * - 支持忽略 `?query` 与 `#fragment` 以及 `%XX` 百分号编码检查；
 * - 仅允许解析到 [htmlFilePath] 所在同目录及其子目录下，越界一律返回 `null`。
 */
fun resolveHtmlAssetPath(htmlFilePath: String, relPath: String): String? {
    if (htmlFilePath.isBlank() || relPath.isBlank()) return null
    if (relPath.indexOf('\u0000') >= 0 || relPath.indexOf('\\') >= 0) return null

    val strippedRaw = relPath.substringBefore('#').substringBefore('?')
    if (strippedRaw.isBlank()) return null
    if (hasControlChars(strippedRaw)) return null
    if (strippedRaw.startsWith("/") || strippedRaw.startsWith("//")) return null

    // 任意未百分号解码的 scheme（如 http://, file://, javascript:, data:, C:...）都不允许
    val beforeFirstSlash = strippedRaw.substringBefore('/')
    if (beforeFirstSlash.contains(':')) return null

    val decoded = decodePercentUtf8(strippedRaw) ?: return null
    if (decoded.isBlank()) return null
    if (decoded.indexOf('\u0000') >= 0 || decoded.indexOf('\\') >= 0) return null
    if (hasControlChars(decoded)) return null
    if (decoded.startsWith("/") || decoded.startsWith("//")) return null
    if (decoded.substringBefore('/').contains(':')) return null
    if (decoded.endsWith('/')) return null

    val normalizedParts = ArrayList<String>(4)
    for (segment in decoded.split('/')) {
        when (segment) {
            "" -> continue
            "." -> continue
            ".." -> return null
            else -> normalizedParts.add(segment)
        }
    }
    if (normalizedParts.isEmpty()) return null

    val lastSep = maxOf(htmlFilePath.lastIndexOf('/'), htmlFilePath.lastIndexOf('\\'))
    if (lastSep < 0) return null
    val sep = htmlFilePath[lastSep]
    val baseDir = htmlFilePath.substring(0, lastSep)
    val joinedSuffix = normalizedParts.joinToString(sep.toString())
    return when {
        baseDir.isEmpty() -> "$sep$joinedSuffix"
        baseDir.endsWith(sep) -> "$baseDir$joinedSuffix"
        else -> "$baseDir$sep$joinedSuffix"
    }
}

private fun hasControlChars(text: String): Boolean {
    for (ch in text) {
        if (ch.code < 0x20 || ch.code == 0x7F) return true
    }
    return false
}

/**
 * 预览文件缓存管理：`cacheDir/preview_files/`。
 *
 * 按 `(backend, path, mtime, size)` 命中稳定缓存文件，避免重复下载，并在应用启动时异步清理过期缓存。
 */
object PreviewFileCache {
    const val DIR_NAME = "preview_files"
    private const val MAX_AGE_MS = 7L * 24 * 60 * 60 * 1000
    private const val STALE_TEMP_AGE_MS = 60L * 60 * 1000
    private const val MAX_TOTAL_BYTES = 150L * 1024 * 1024
    private const val TEMP_SUFFIX = ".tmp"

    private val keyLocks = Array(64) { ReentrantLock() }

    fun cacheDir(context: Context): File = File(context.cacheDir, DIR_NAME)

    fun cacheKey(backend: String, path: String, mtime: Long, size: Long): String {
        val digest = MessageDigest.getInstance("SHA-256")
        digest.update(backend.toByteArray(Charsets.UTF_8))
        digest.update(0)
        digest.update(path.toByteArray(Charsets.UTF_8))
        digest.update(0)
        digest.update(mtime.toString().toByteArray(Charsets.UTF_8))
        digest.update(0)
        digest.update(size.toString().toByteArray(Charsets.UTF_8))
        val hex = digest.digest().joinToString("") { "%02x".format(it) }
        val ext = safeExtensionOf(path)
        return if (ext.isNotEmpty()) "$hex.$ext" else hex
    }

    fun getOrDownload(
        context: Context,
        files: HubFileOps,
        backend: String,
        path: String,
        mtime: Long = 0L,
        size: Long = 0L,
        limitBytes: Long = 0L,
    ): Result<File> =
        getOrDownload(
            cacheDir = cacheDir(context),
            files = files,
            backend = backend,
            path = path,
            mtime = mtime,
            size = size,
            limitBytes = limitBytes,
        )

    fun getOrDownload(
        cacheDir: File,
        files: HubFileOps,
        backend: String,
        path: String,
        mtime: Long = 0L,
        size: Long = 0L,
        limitBytes: Long = 0L,
    ): Result<File> {
        // 没有版本的产物不能跨次复用，也不能改写已交给外部应用的文件。
        if (mtime == 0L)
            return runCatching {
                cacheDir.mkdirs()
                val file = File.createTempFile("preview-", "." + safeExtensionOf(path), cacheDir)
                try {
                    check(
                        files.download(backend, path, file, limitBytes).getOrThrow() ==
                            file.length(),
                    )
                    file
                } catch (err: Throwable) {
                    file.delete()
                    throw err
                }
            }
        val key = cacheKey(backend, path, mtime, size)
        val lock = keyLocks[key.hashCode().mod(keyLocks.size)]
        return lock.withLock {
            runCatching {
                cacheDir.mkdirs()
                val target = File(cacheDir, key)
                if (
                    target.isFile &&
                        (size <= 0L || target.length() == size) &&
                        (limitBytes <= 0L || target.length() <= limitBytes)
                ) {
                    target.setLastModified(System.currentTimeMillis())
                    return@runCatching target
                }
                val temp = File(cacheDir, "$key$TEMP_SUFFIX")
                temp.delete()
                val downloaded = files.download(backend, path, temp, limitBytes).getOrThrow()
                if (downloaded < 0L || !temp.isFile) error("downloaded file missing")
                if (target.exists()) target.delete()
                if (!temp.renameTo(target)) {
                    temp.copyTo(target, overwrite = true)
                    temp.delete()
                }
                target
            }
        }
    }

    fun cleanOldAsync(context: Context) {
        val dir = cacheDir(context)
        Thread(
                { cleanOld(dir) },
                "zeta-preview-cache-clean",
            )
            .apply {
                isDaemon = true
                start()
            }
    }

    fun cleanOld(
        dir: File,
        maxAgeMs: Long = MAX_AGE_MS,
        maxTotalBytes: Long = MAX_TOTAL_BYTES,
        nowMs: Long = System.currentTimeMillis(),
    ) {
        val entries = dir.listFiles()?.filter { it.isFile } ?: return
        val kept = ArrayList<File>(entries.size)
        for (file in entries) {
            val age = (nowMs - file.lastModified()).coerceAtLeast(0L)
            if (file.name.endsWith(TEMP_SUFFIX)) {
                if (age >= STALE_TEMP_AGE_MS) file.delete()
                continue
            }
            if (age >= maxAgeMs) {
                file.delete()
            } else {
                kept.add(file)
            }
        }
        var total = kept.sumOf { it.length() }
        if (total <= maxTotalBytes) return
        kept.sortBy { it.lastModified() }
        for (file in kept) {
            if (total <= maxTotalBytes) break
            val len = file.length()
            if (file.delete()) {
                total -= len
            }
        }
    }

    private fun safeExtensionOf(path: String): String {
        val base = path.substringAfterLast('/').substringAfterLast('\\')
        val ext = base.substringAfterLast('.', "").lowercase()
        if (ext.isEmpty() || ext.length > 12) return ""
        return if (ext.all { it in 'a'..'z' || it in '0'..'9' }) ext else ""
    }
}
