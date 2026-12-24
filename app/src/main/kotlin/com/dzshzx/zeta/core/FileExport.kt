package com.dzshzx.zeta.core

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.webkit.MimeTypeMap
import androidx.core.content.FileProvider
import java.io.File

class NoAppToOpenException(cause: Throwable) : Exception(cause)

class ApkOpenBlockedException : Exception("apk direct open is blocked")

internal fun errorReason(err: Throwable): String =
    err.message?.takeIf { it.isNotBlank() } ?: err.javaClass.simpleName

object FileExport {
    private const val BUFFER_BYTES = 32 * 1024
    private const val APK_MIME = "application/vnd.android.package-archive"
    private const val OCTET_STREAM_MIME = "application/octet-stream"

    fun isApk(fileName: String, mime: String? = null): Boolean {
        val cleanMime = mime?.substringBefore(';')?.trim()?.lowercase().orEmpty()
        if (cleanMime == APK_MIME) return true
        val base = fileName.substringBefore('#').substringBefore('?').trim().lowercase()
        return base.endsWith(".apk")
    }

    fun normalizeMimeType(mime: String?, fileName: String = ""): String {
        val clean = mime?.substringBefore(';')?.trim()?.lowercase().orEmpty()
        if (clean.isNotEmpty() && clean != OCTET_STREAM_MIME) {
            return clean
        }
        val ext = fileName.substringAfterLast('.', "").lowercase()
        return when (ext) {
            "svg" -> "image/svg+xml"
            "html",
            "htm" -> "text/html"
            "css" -> "text/css"
            "js",
            "mjs" -> "text/javascript"
            "json" -> "application/json"
            "wasm" -> "application/wasm"
            "woff" -> "font/woff"
            "woff2" -> "font/woff2"
            "ttf" -> "font/ttf"
            "otf" -> "font/otf"
            "png" -> "image/png"
            "jpg",
            "jpeg" -> "image/jpeg"
            "gif" -> "image/gif"
            "webp" -> "image/webp"
            "pdf" -> "application/pdf"
            "md",
            "markdown" -> "text/markdown"
            "csv" -> "text/csv"
            "tsv" -> "text/tab-separated-values"
            "mp3" -> "audio/mpeg"
            "wav" -> "audio/wav"
            "m4a" -> "audio/mp4"
            "aac" -> "audio/aac"
            "ogg" -> "audio/ogg"
            "flac" -> "audio/flac"
            "opus" -> "audio/opus"
            "weba" -> "audio/webm"
            "mp4",
            "m4v" -> "video/mp4"
            "webm" -> "video/webm"
            "mov" -> "video/quicktime"
            "mkv" -> "video/x-matroska"
            "ogv" -> "video/ogg"
            "3gp" -> "video/3gpp"
            "zip" -> "application/zip"
            "tar" -> "application/x-tar"
            "gz",
            "tgz" -> "application/gzip"
            "apk" -> APK_MIME
            "xlsx" -> "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
            "docx" -> "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
            "pptx" -> "application/vnd.openxmlformats-officedocument.presentationml.presentation"
            "txt",
            "log",
            "yaml",
            "yml" -> MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext) ?: "text/plain"
            else -> {
                if (ext.isNotEmpty()) {
                    MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext)
                } else {
                    null
                } ?: clean.ifEmpty { OCTET_STREAM_MIME }
            }
        }
    }

    fun safeDownloadName(raw: String, fallback: String = "download"): String {
        val base = fileBaseName(raw).trim()
        val sanitized =
            buildString(base.length) {
                    for (ch in base) {
                        if (ch.code < 0x20 || ch == '/' || ch == '\\') append('_') else append(ch)
                    }
                }
                .trim()
        return if (sanitized.isEmpty() || sanitized == "." || sanitized == "..") fallback
        else sanitized
    }

    fun copyFileToUri(context: Context, source: File, destUri: Uri): Result<Long> = runCatching {
        require(source.isFile) { "source file missing: ${source.absolutePath}" }
        val resolver = context.contentResolver
        val out =
            // 单写 "w" 不保证清空原有内容，覆盖更大的旧文件会留下尾巴
            resolver.openOutputStream(destUri, "wt")
                ?: throw IllegalStateException("cannot open output stream for $destUri")
        out.use { output ->
            source.inputStream().use { input -> input.copyTo(output, BUFFER_BYTES) }
        }
    }

    fun shareFile(
        context: Context,
        file: File,
        mime: String?,
        title: String = file.name,
    ): Result<Unit> = runCatching {
        require(file.isFile) { "file missing: ${file.absolutePath}" }
        val resolvedMime = normalizeMimeType(mime, file.name)
        val uri = FileProvider.getUriForFile(context, AppVariant.current.authority("images"), file)
        val send =
            Intent(Intent.ACTION_SEND).apply {
                type = resolvedMime
                putExtra(Intent.EXTRA_STREAM, uri)
                putExtra(Intent.EXTRA_SUBJECT, file.name)
                clipData = ClipData.newUri(context.contentResolver, file.name, uri)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
        val chooser =
            Intent.createChooser(send, title).apply {
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                if (context !is Activity) addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
        context.startActivity(chooser)
    }

    fun openWithOtherApp(
        context: Context,
        file: File,
        mime: String?,
        chooserTitle: String = file.name,
    ): Result<Unit> = runCatching {
        require(file.isFile) { "file missing: ${file.absolutePath}" }
        val resolvedMime = normalizeMimeType(mime, file.name)
        if (isApk(file.name, resolvedMime)) throw ApkOpenBlockedException()
        val uri = FileProvider.getUriForFile(context, AppVariant.current.authority("images"), file)
        launchViewChooser(context, uri, resolvedMime, file.name, chooserTitle)
    }

    fun openUriWithOtherApp(
        context: Context,
        uri: Uri,
        mime: String?,
        fileName: String = "",
        chooserTitle: String = fileName,
    ): Result<Unit> {
        if (uri.scheme.equals("file", ignoreCase = true)) {
            val path =
                uri.path?.takeIf { it.isNotBlank() }
                    ?: return Result.failure(IllegalArgumentException("empty file uri path"))
            val file = File(path)
            return openWithOtherApp(
                context,
                file,
                mime,
                chooserTitle = chooserTitle.ifBlank { file.name },
            )
        }
        return runCatching {
            val providerMime = runCatching { context.contentResolver.getType(uri) }.getOrNull()
            val uriSegment = uri.lastPathSegment?.substringAfterLast('/').orEmpty()
            if (isApk(fileName, mime) || isApk(uriSegment, providerMime)) {
                throw ApkOpenBlockedException()
            }
            val effectiveMime =
                mime?.substringBefore(';')?.trim()?.takeIf {
                    it.isNotEmpty() && !it.equals(OCTET_STREAM_MIME, ignoreCase = true)
                } ?: providerMime
            val fallbackName = fileName.ifBlank { uriSegment }
            val resolvedMime = normalizeMimeType(effectiveMime, fallbackName)
            if (isApk(fileName, resolvedMime) || isApk(uriSegment, resolvedMime)) {
                throw ApkOpenBlockedException()
            }
            val label = fallbackName.ifBlank { "file" }
            launchViewChooser(
                context,
                uri,
                resolvedMime,
                label,
                chooserTitle.ifBlank { label },
            )
        }
    }

    private fun launchViewChooser(
        context: Context,
        uri: Uri,
        resolvedMime: String,
        clipLabel: String,
        chooserTitle: String,
    ) {
        val view =
            Intent(Intent.ACTION_VIEW).apply {
                setDataAndType(uri, resolvedMime)
                clipData = ClipData.newUri(context.contentResolver, clipLabel, uri)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
        val chooser =
            Intent.createChooser(view, chooserTitle).apply {
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                if (context !is Activity) addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
        try {
            context.startActivity(chooser)
        } catch (err: ActivityNotFoundException) {
            throw NoAppToOpenException(err)
        }
    }
}
