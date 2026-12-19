package com.dzshzx.zeta.core

import java.time.LocalDateTime
import java.time.format.DateTimeFormatter

/**
 * 看大图时要保存或分享的一张图：查看器显示它用的那份原图，按文件头认出的类型和据此起的文件名。 具体的存相册与分享动作由看图页调用 [saveToGallery]、[writeShareFile]
 * 与 [share] 完成。
 */
class ImageExport
internal constructor(internal val original: ImageOriginal, val mime: String, val fileName: String) {
    companion object {
        private val Stamp = DateTimeFormatter.ofPattern("yyyyMMdd_HHmmss")

        /** 拿不到原图（还没取到、取不到）或认不出是哪种图时为 null，查看器的保存、分享按钮置灰。 */
        internal fun of(
            ref: ImageRef,
            original: ImageOriginal?,
            now: LocalDateTime,
        ): ImageExport? {
            val mime = original?.let { mimeOf(it.head) } ?: return null
            return ImageExport(original, mime, fileName(ref, mime, now))
        }

        /**
         * 按文件头认图片类型；认不出返回 null。API 也收的四种照 [imageMediaType]，另认 API 不收、相册收的 BMP 和 HEIF 一族（不加进
         * imageMediaType：它的结果当发给 API 的 media type 用）。
         */
        fun mimeOf(bytes: ByteArray): String? =
            imageMediaType(bytes)
                ?: when {
                    Images.isSvg(bytes) -> "image/svg+xml"
                    bytes.ascii(0, 2) == "BM" -> "image/bmp"
                    bytes.ascii(4, 4) == "ftyp" -> isoImageMime(bytes.ascii(8, 4))
                    else -> null
                }

        /** HEIF 一族（ftyp 盒子）按主品牌分 AVIF 和 HEIC。 */
        private fun isoImageMime(brand: String): String? =
            when (brand) {
                "avif",
                "avis" -> "image/avif"
                "heic",
                "heix",
                "hevc",
                "heim",
                "heis",
                "mif1",
                "msf1" -> "image/heic"
                else -> null
            }

        /** 文件的扩展名，跟着认出的类型走（文件自带的扩展名可能和内容对不上）。 */
        fun extension(mime: String): String =
            when (mime) {
                "image/jpeg" -> "jpg"
                "image/svg+xml" -> "svg"
                else -> mime.substringAfter('/')
            }

        /**
         * 保存、分享用的文件名：本机或主机上的文件用文件自己的名字，网络图用地址里的文件名，换上按内容认出的扩展名； 取不出名字（内嵌的图、会话记录里的图、地址里没有文件名）时是
         * `Zeta_年月日_时分秒`。
         */
        fun fileName(ref: ImageRef, mime: String, now: LocalDateTime): String {
            val raw =
                when (ref) {
                    is FileImage -> ref.path.substringAfterLast('/')
                    is LocalImage -> ref.name
                    is RemoteImage ->
                        ref.url
                            .substringBefore('#')
                            .substringBefore('?')
                            .substringAfter("://")
                            .substringAfter('/', "")
                            .substringAfterLast('/')
                    else -> ""
                }
            val base =
                raw.substringBeforeLast('.')
                    .replace(Regex("""[\\/:*?"<>|\s\p{Cntrl}]+"""), "_")
                    .trim('_', '.', ' ')
                    .take(80)
                    .ifEmpty { "Zeta_" + now.format(Stamp) }
            return base + "." + extension(mime)
        }

        private fun ByteArray.ascii(from: Int, length: Int): String =
            if (size < from + length) "" else String(this, from, length, Charsets.ISO_8859_1)
    }
}
