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

object FileExport {
    private const val BUFFER_BYTES = 32 * 1024

    fun normalizeMimeType(mime: String?, fileName: String = ""): String {
        val clean = mime?.substringBefore(';')?.trim()?.lowercase().orEmpty()
        if (clean.isNotEmpty() && clean != "application/octet-stream") {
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
            "txt",
            "log",
            "csv",
            "yaml",
            "yml" -> MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext) ?: "text/plain"
            else -> {
                if (ext.isNotEmpty()) {
                    MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext)
                } else {
                    null
                } ?: clean.ifEmpty { "application/octet-stream" }
            }
        }
    }

    fun safeDownloadName(raw: String, fallback: String = "download"): String {
        val base = raw.substringAfterLast('/').substringAfterLast('\\').trim()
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
            resolver.openOutputStream(destUri)
                ?: throw IllegalStateException("cannot open output stream for $destUri")
        var total = 0L
        out.use { output ->
            source.inputStream().use { input ->
                val buf = ByteArray(BUFFER_BYTES)
                while (true) {
                    val read = input.read(buf)
                    if (read < 0) break
                    output.write(buf, 0, read)
                    total += read
                }
            }
        }
        total
    }

    fun writeBytesToUri(context: Context, bytes: ByteArray, destUri: Uri): Result<Long> =
        runCatching {
            val resolver = context.contentResolver
            val out =
                resolver.openOutputStream(destUri)
                    ?: throw IllegalStateException("cannot open output stream for $destUri")
            out.use { it.write(bytes) }
            bytes.size.toLong()
        }

    fun writeTextToUri(context: Context, text: String, destUri: Uri): Result<Long> =
        writeBytesToUri(context, text.toByteArray(Charsets.UTF_8), destUri)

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

    fun openWithOtherApp(context: Context, file: File, mime: String?): Result<Unit> = runCatching {
        require(file.isFile) { "file missing: ${file.absolutePath}" }
        val resolvedMime = normalizeMimeType(mime, file.name)
        val uri = FileProvider.getUriForFile(context, AppVariant.current.authority("images"), file)
        val view =
            Intent(Intent.ACTION_VIEW).apply {
                setDataAndType(uri, resolvedMime)
                clipData = ClipData.newUri(context.contentResolver, file.name, uri)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                if (context !is Activity) addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
        try {
            context.startActivity(view)
        } catch (err: ActivityNotFoundException) {
            throw NoAppToOpenException(err)
        }
    }
}
