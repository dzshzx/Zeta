package com.dzshzx.zeta.core

import android.content.Context
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.hub.HubFileOps
import com.dzshzx.zeta.core.hub.RemoteFileStat
import java.io.File
import java.nio.ByteBuffer
import java.nio.charset.CharacterCodingException
import java.nio.charset.Charset
import java.security.MessageDigest
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.withLock

/** 在应用内直接预览 HTML / PDF 的默认文件大小上限（30 MiB），超限时提示用户下载到本地。 */
const val MAX_PREVIEW_FILE_BYTES: Long = 30L * 1024 * 1024

data class BoundedTextRead(
    val text: String,
    val truncated: Boolean,
    val totalBytes: Long,
    /** 内容不是文字，[text] 为空。 */
    val binary: Boolean = false,
)

/** 在不破坏多字节字符边界的前提下，按 [maxBytes] 上限流式读取本地文本文件；编码和主机上的文件一样认（[decodeText]）。 */
internal fun readFileTextBounded(
    file: File,
    maxBytes: Int = HubFileOps.DEFAULT_TEXT_READ_BYTES.toInt(),
): BoundedTextRead {
    val limit = maxBytes.coerceAtLeast(0)
    val totalBytes = file.length()
    val bytes = file.inputStream().use { it.readNBytes(limit + 1) }
    val text = decodeText(bytes, limit)
    return BoundedTextRead(
        text = text.orEmpty(),
        truncated = bytes.size > limit,
        totalBytes = totalBytes,
        binary = text == null,
    )
}

/** 前 [limit] 个字节对应的文字：依次按带 BOM 的 UTF-16、UTF-8、GB18030 认，都不对时按 UTF-8 尽量显示；含空字节的不是文字，返回 null。 */
private fun decodeText(bytes: ByteArray, limit: Int): String? {
    val end = minOf(bytes.size, limit)
    if (end >= 2) {
        val bom = (bytes[0].toInt() and 0xff shl 8) or (bytes[1].toInt() and 0xff)
        if (bom == 0xfeff || bom == 0xfffe)
            return String(bytes, 0, end and 1.inv(), Charsets.UTF_16)
    }
    for (i in 0 until end) if (bytes[i].toInt() == 0) return null
    val cut = if (end < bytes.size) MAX_CHAR_BYTES - 1 else 0
    return decodeStrict(bytes, end, cut, Charsets.UTF_8)
        ?: decodeStrict(bytes, end, cut, Charset.forName("GB18030"))
        ?: utf8Prefix(bytes, limit)
}

private const val MAX_CHAR_BYTES = 4

/** 严格解码，有一个字节不对就返回 null；末尾最多 [cut] 个字节可能是截断剩下的半个字，去掉再试。 */
private fun decodeStrict(bytes: ByteArray, end: Int, cut: Int, charset: Charset): String? {
    for (drop in 0..minOf(cut, end)) {
        try {
            return charset.newDecoder().decode(ByteBuffer.wrap(bytes, 0, end - drop)).toString()
        } catch (_: CharacterCodingException) {
            continue
        }
    }
    return null
}

/** 前 [limit] 个字节对应的文字；截断点落在多字节字符中间时退到这个字符之前。 */
internal fun utf8Prefix(bytes: ByteArray, limit: Int): String {
    var end = minOf(bytes.size, limit)
    while (end > 0 && end < bytes.size && (bytes[end].toInt() and 0xc0) == 0x80) end--
    return String(bytes, 0, end, Charsets.UTF_8)
}

/** 路径的最后一段，`/` 与 `\` 都当分隔符；以分隔符结尾时为空。 */
internal fun fileBaseName(path: String): String =
    path.substringAfterLast('/').substringAfterLast('\\')

/** 点击聊天里的 `file://` 链接并在 `files.stat` 之后决定打开或下载的分类动作。 */
sealed interface FileOpenAction {
    data object Directory : FileOpenAction

    data object Image : FileOpenAction

    data object Audio : FileOpenAction

    data object Video : FileOpenAction

    data object Document : FileOpenAction

    data object Csv : FileOpenAction

    data object Html : FileOpenAction

    data object Pdf : FileOpenAction

    data object Archive : FileOpenAction

    data class ConfirmDownload(val tooLargeForPreview: Boolean) : FileOpenAction
}

fun classifyFileClickAction(stat: RemoteFileStat): FileOpenAction {
    return if (stat.isDir) FileOpenAction.Directory
    else classifyFileClickAction(stat.kind, stat.size)
}

internal fun classifyFileClickAction(kind: String, size: Long): FileOpenAction {
    val action =
        when (kind.lowercase()) {
            ArtifactKind.IMAGE,
            ArtifactKind.SVG -> FileOpenAction.Image
            ArtifactKind.AUDIO -> FileOpenAction.Audio
            ArtifactKind.VIDEO -> FileOpenAction.Video
            ArtifactKind.HTML -> FileOpenAction.Html
            ArtifactKind.PDF -> FileOpenAction.Pdf
            // 以下几类读取时自行截断，不受预览大小上限约束。
            ArtifactKind.MARKDOWN,
            ArtifactKind.TEXT -> return FileOpenAction.Document
            ArtifactKind.CSV -> return FileOpenAction.Csv
            ArtifactKind.ARCHIVE -> return FileOpenAction.Archive
            else -> return FileOpenAction.ConfirmDownload(tooLargeForPreview = false)
        }
    return if (size <= MAX_PREVIEW_FILE_BYTES) action
    else FileOpenAction.ConfirmDownload(tooLargeForPreview = true)
}

private val AudioExtensions = setOf("mp3", "wav", "m4a", "aac", "ogg", "flac", "opus", "weba")
private val VideoExtensions = setOf("mp4", "webm", "mov", "m4v", "mkv", "ogv", "3gp")
private val ImageExtensions =
    setOf("png", "jpg", "jpeg", "webp", "gif", "bmp", "heic", "avif", "svg", "ico")

internal fun fileExtensionLower(path: String): String {
    val clean = path.substringBefore('#').substringBefore('?')
    return fileBaseName(clean).substringAfterLast('.', "").lowercase()
}

internal fun isAudioFilePath(path: String): Boolean = fileExtensionLower(path) in AudioExtensions

internal fun isVideoFilePath(path: String): Boolean = fileExtensionLower(path) in VideoExtensions

internal fun isImageFilePath(path: String): Boolean = fileExtensionLower(path) in ImageExtensions

internal fun isTsvFilePath(path: String): Boolean = fileExtensionLower(path) == "tsv"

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
        val hex = digest.digest().toHexString()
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
            return newFile(cacheDir, "preview-", "." + safeExtensionOf(path)) { file ->
                val bytes = files.download(backend, path, file, limitBytes).getOrThrow()
                check(bytes == file.length())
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

    /** 预览用的文件：已有本地文件就直接用，否则按预览大小上限下载。没有连接时返回 null。 */
    fun localOrDownload(
        context: Context,
        files: HubFileOps?,
        localFile: File?,
        backend: String,
        path: String,
        mtime: Long,
        size: Long,
    ): Result<File>? {
        localFile
            ?.takeIf { it.isFile }
            ?.let {
                return Result.success(it)
            }
        return files?.let {
            getOrDownload(context, it, backend, path, mtime, size, MAX_PREVIEW_FILE_BYTES)
        }
    }

    /** 在缓存目录新建一个独立文件并由 [fill] 写入，写入失败时删掉它。 */
    fun newFile(
        dir: File,
        prefix: String,
        suffix: String,
        fill: (File) -> Unit,
    ): Result<File> = runCatching {
        dir.mkdirs()
        val file = File.createTempFile(prefix, suffix, dir)
        try {
            fill(file)
            // 每次都新建的文件不会被下次复用，应用一直开着也要收；刚用过的可能还在看，或已交给别的应用
            cleanOld(dir, keepRecentMs = STALE_TEMP_AGE_MS)
            file
        } catch (err: Throwable) {
            file.delete()
            throw err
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
        keepRecentMs: Long = 0L,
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
            if (total <= maxTotalBytes || nowMs - file.lastModified() < keepRecentMs) break
            val len = file.length()
            if (file.delete()) {
                total -= len
            }
        }
    }

    private fun safeExtensionOf(path: String): String {
        val ext = fileBaseName(path).substringAfterLast('.', "").lowercase()
        if (ext.isEmpty() || ext.length > 12) return ""
        return if (ext.all { it in 'a'..'z' || it in '0'..'9' }) ext else ""
    }
}
