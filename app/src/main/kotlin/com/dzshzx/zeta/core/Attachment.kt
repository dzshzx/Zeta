package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import java.io.InputStream
import java.util.Base64

/**
 * 随消息内联发给模型看的一张图片：已缩小并编码好，另带一张界面用的小图。用户选的图片另把原文件复制进主机（[FileUpload.inline]）， 这时 [original]
 * 是那个文件的附件说明（核心协议里图的 original）。
 */
@Immutable
class Attachment(
    val id: String,
    val preview: ImageBitmap,
    val mediaType: String,
    val base64: String,
    val original: String? = null,
) {
    fun withOriginal(path: String) = Attachment(id, preview, mediaType, base64, path)
}

object Attachments {
    const val PREVIEW_EDGE = 360

    /** 已经编码好的一张图（草稿里存下的、会话记录里取回的）重新做成附件：内容原样发送，只另解一张界面用的小图。 解不开返回 null。耗时，别在主线程调用。 */
    fun restore(
        id: String,
        mediaType: String,
        bytes: ByteArray,
        original: String? = null,
    ): Attachment? = runCatching {
        val preview = Images.decodeWithin(bytes, PREVIEW_EDGE).bitmap.asImageBitmap()
        Attachment(
            id,
            preview,
            mediaType,
            Base64.getEncoder().encodeToString(bytes),
            original,
        )
    }
        .getOrNull()
}

/**
 * 要随消息送进对话所在主机的一个文件。复制完成后 [path] 才有值。
 *
 * 图片文件在本地解码一张小预览缩略图 [imagePreview] 供输入栏即时显示（不再生成 1568px 内联 JPEG 副本）；没有本地预览时（草稿恢复）从主机上的 [path] 取缩略图。
 */
@Stable
class FileUpload(
    val id: String,
    val name: String,
    /** 这次复制进主机的文件是这份草稿自己传的、还没随消息发出去：从输入栏移除时经中枢把主机上那份删掉。放回的、草稿里恢复的可能是发过的消息里的，不删。 */
    val fresh: Boolean = false,
    /** 这份草稿自己选的、分享来的本机文件：输入栏点开看大图或播放视频时读它（不经主机）。放回的、草稿里恢复的没有。 */
    val local: PickedFile? = null,
    /** 未拼接大小后缀的原始文件名，供按扩展名选图标与预览标题使用。 */
    val rawName: String = name,
    /** 选择或分享时解析出的 MIME 类型（扩展名缺失时仍可识别图片/视频）。 */
    val mimeType: String? = null,
    /** 文件字节数（未知时为 null），供视频预览页展示大小。 */
    val sizeBytes: Long? = null,
) {
    /** 用户从输入栏移除了它（IntakeSink.remove）；还在复制的，复制完由复制的那边删掉主机上那份。 */
    var removed = false
    var path by mutableStateOf<String?>(null)
    var imagePreview by mutableStateOf<ImageBitmap?>(null)
    var videoPreview by mutableStateOf<ImageBitmap?>(null)
    var failed by mutableStateOf(false)
    val uploading: Boolean
        get() = path == null && !failed

    val isImage: Boolean
        get() =
            mimeType?.startsWith("image/", ignoreCase = true) == true ||
                AttachedPaths.isImage(path ?: rawName)

    val isVideo: Boolean
        get() =
            mimeType?.startsWith("video/", ignoreCase = true) == true ||
                AttachedPaths.isVideo(path ?: rawName)
}

object Uploads {
    /** 复制的结果：成功时 [path] 是 Linux 里的路径；[tooLarge] 是读到一半超过了上限，复制了一半的已经删掉。 */
    class Copied(val path: String?, val tooLarge: Boolean = false)
}

/**
 * 用户选的、分享进来的一个文件：content:// 地址（app 的 core/AttachmentsAndroid.kt）。
 * 输入栏据此决定当图片附件还是复制进对话所在的主机。各项都可能耗时，别在主线程调用。
 */
interface PickedFile {
    /** 文件名（已去掉斜杠和控制字符，拿不到时是 "file"）和类型（问不到是 null）。 */
    fun describe(): Pair<String, String?>

    /** 多大；问不到是 null。 */
    fun size(): Long?

    /** 打开读内容；打不开是 null。 */
    fun open(): InputStream?

    /** 解码一张输入栏用的小预览缩略图；不是图片、读不了是 null。 */
    fun loadImagePreview(): ImageBitmap? = null

    /** 截取视频首帧缩略图；不是视频、解不了是 null。 */
    fun loadVideoThumbnail(): ImageBitmap? = null

    /** 本机 `content://` 或 `file://` 地址；无本机地址时为 null。 */
    fun localUri(): String? = null
}

/** 文件名里不能有的字符换掉，限长；空了用 "file"。 */
fun Uploads.cleanName(name: String): String =
    name.replace(Regex("[/\\u0000-\\u001f]"), "_").trim().take(120).ifBlank { "file" }
