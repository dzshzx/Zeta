package com.dzshzx.zeta.core

import android.content.Context
import android.graphics.ImageDecoder
import android.media.MediaMetadataRetriever
import android.net.Uri
import android.provider.OpenableColumns
import android.webkit.MimeTypeMap
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import java.io.File
import java.io.InputStream

/** 按 [Attachments.PREVIEW_EDGE] 直接下采样解码一张本地图片预览缩略图（不编码 1568px JPEG）；读不了返回 null。耗时，别在主线程调用。 */
fun Attachments.loadPreview(context: Context, uri: Uri): ImageBitmap? = runCatching {
    Images.decodeWithin(
            ImageDecoder.createSource(context.contentResolver, uri),
            Attachments.PREVIEW_EDGE,
        )
        .bitmap
        .asImageBitmap()
}
    .getOrNull()

/** 抽取视频一帧并缩放到 [Attachments.PREVIEW_EDGE] 以内供输入栏缩略图使用；读不了返回 null。耗时，别在主线程调用。 */
fun Attachments.loadVideoThumbnail(context: Context, uri: Uri): ImageBitmap? = runCatching {
    MediaMetadataRetriever().use { retriever ->
        retriever.setDataSource(context, uri)
        val frame =
            retriever.getScaledFrameAtTime(
                -1L,
                MediaMetadataRetriever.OPTION_CLOSEST_SYNC,
                Attachments.PREVIEW_EDGE,
                Attachments.PREVIEW_EDGE,
            )
                ?: retriever.frameAtTime?.let { raw ->
                    val scaled = Images.scaleWithin(raw, Attachments.PREVIEW_EDGE)
                    if (scaled !== raw) raw.recycle()
                    scaled
                }
        frame?.asImageBitmap()
    }
}
    .getOrNull()

/** 文件名和类型；拿不到名字时用地址的最后一段。 */
fun Uploads.describe(context: Context, uri: Uri): Pair<String, String?> {
    val name =
        runCatching {
            context.contentResolver
                .query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)
                ?.use { cursor ->
                    if (cursor.moveToFirst()) cursor.getString(0) else null
                }
        }
            .getOrNull() ?: uri.lastPathSegment?.substringAfterLast('/') ?: "file"
    val clean = Uploads.cleanName(name)
    // file:// 这类地址问不到类型，按扩展名猜
    val type =
        runCatching { context.contentResolver.getType(uri) }.getOrNull()
            ?: MimeTypeMap.getSingleton()
                .getMimeTypeFromExtension(clean.substringAfterLast('.', "").lowercase())
    return clean to type
}

/** 文件有多大；问不到（有的应用不给）时为 null。 */
fun Uploads.size(context: Context, uri: Uri): Long? = runCatching {
    if (uri.scheme == "file") {
        return@runCatching uri.path?.let(::File)?.takeIf { it.isFile && it.canRead() }?.length()
    }
    context.contentResolver.query(uri, arrayOf(OpenableColumns.SIZE), null, null, null)?.use {
        cursor ->
        if (cursor.moveToFirst() && !cursor.isNull(0)) cursor.getLong(0) else null
    }
}
    .getOrNull()
    ?.takeIf { it >= 0 }

/** 手机上选的、分享来的一个文件：content://（或 file://）地址 [uri]。 */
class UriFile(private val context: Context, val uri: Uri) : PickedFile {
    override fun describe(): Pair<String, String?> = Uploads.describe(context, uri)

    override fun size(): Long? = Uploads.size(context, uri)

    override fun open(): InputStream? = context.contentResolver.openInputStream(uri)

    override fun loadImagePreview(): ImageBitmap? = Attachments.loadPreview(context, uri)

    override fun loadVideoThumbnail(): ImageBitmap? = Attachments.loadVideoThumbnail(context, uri)

    override fun localUri(): String = uri.toString()
}
