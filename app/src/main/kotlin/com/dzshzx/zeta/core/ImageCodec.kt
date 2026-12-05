package com.dzshzx.zeta.core

import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import kotlin.math.roundToInt

/** 把图片文件的字节解成界面能画的图：用 Android 的 ImageDecoder（[Images.decodeWithin]）。 */
object ImageCodec {
    /** 解 [bytes]，长边超过 [edge] 像素时等比缩小到 [edge]。解不开就抛出。 */
    fun decodeWithin(bytes: ByteArray, edge: Int): ImageBitmap =
        Images.decodeWithin(bytes, edge).bitmap.asImageBitmap()

    /** 把 [width]×[height] 等比缩到最长边不超过 [edge]，不放大；四舍五入，至少 1。 */
    fun fitWithin(width: Int, height: Int, edge: Int): Pair<Int, Int> {
        val longest = maxOf(width, height)
        if (longest <= edge || longest <= 0) return width to height
        val scale = edge.toDouble() / longest
        return (width * scale).roundToInt().coerceAtLeast(1) to
            (height * scale).roundToInt().coerceAtLeast(1)
    }
}
