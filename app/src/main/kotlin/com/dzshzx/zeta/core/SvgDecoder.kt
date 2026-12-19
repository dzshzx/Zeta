package com.dzshzx.zeta.core

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import com.caverock.androidsvg.PreserveAspectRatio
import com.caverock.androidsvg.SVG
import com.caverock.androidsvg.SVGExternalFileResolver
import java.io.ByteArrayInputStream
import kotlin.math.roundToInt

internal object SvgDecoder {
    private const val HEADER_SCAN_LIMIT = 4096

    /** [isSvg] 最多看这么多字节。 */
    const val HEAD_BYTES = HEADER_SCAN_LIMIT * 2
    private const val FALLBACK_INTRINSIC_SIZE = 512f
    private val renderLock = Any()

    private val disabledExternalResolver =
        object : SVGExternalFileResolver() {
            override fun resolveFont(
                fontFamily: String?,
                fontWeight: Int,
                fontStyle: String?,
            ): android.graphics.Typeface? = null

            override fun resolveImage(filename: String?): Bitmap? = null

            override fun resolveCSSStyleSheet(url: String?): String? = null

            override fun isFormatSupported(mimeType: String?): Boolean = false
        }

    fun isSvg(bytes: ByteArray): Boolean {
        if (bytes.isEmpty()) return false
        val scanLen = minOf(bytes.size, HEAD_BYTES)
        for (i in 0 until scanLen) {
            if (bytes[i] == 0.toByte()) return false
        }
        var offset = 0
        if (
            bytes.size >= 3 &&
                bytes[0] == 0xEF.toByte() &&
                bytes[1] == 0xBB.toByte() &&
                bytes[2] == 0xBF.toByte()
        ) {
            offset = 3
        }
        val sliceLen = minOf(bytes.size - offset, HEADER_SCAN_LIMIT)
        if (sliceLen < 4) return false
        val head = String(bytes, offset, sliceLen, Charsets.UTF_8)
        return startsWithSvgRoot(head)
    }

    private fun startsWithSvgRoot(head: String): Boolean {
        var i = 0
        val n = head.length
        while (i < n) {
            while (i < n && head[i].isWhitespace()) i++
            if (i >= n) return false
            if (head.startsWith("<!--", i)) {
                val end = head.indexOf("-->", i + 4)
                if (end < 0) return false
                i = end + 3
                continue
            }
            if (head.startsWith("<?", i)) {
                val end = head.indexOf("?>", i + 2)
                if (end < 0) return false
                i = end + 2
                continue
            }
            if (head.regionMatches(i, "<!doctype", 0, 9, ignoreCase = true)) {
                var after = i + 9
                while (after < n && head[after].isWhitespace()) after++
                if (!head.regionMatches(after, "svg", 0, 3, ignoreCase = true)) return false
                val end = findDoctypeEnd(head, after + 3) ?: return false
                i = end + 1
                continue
            }
            if (!head.regionMatches(i, "<svg", 0, 4, ignoreCase = true)) return false
            if (i + 4 >= n) return false
            val next = head[i + 4]
            return next.isWhitespace() || next == '>' || next == '/'
        }
        return false
    }

    private fun findDoctypeEnd(text: String, start: Int): Int? {
        var bracketDepth = 0
        for (idx in start until text.length) {
            when (text[idx]) {
                '[' -> bracketDepth++
                ']' -> if (bracketDepth > 0) bracketDepth--
                '>' -> if (bracketDepth == 0) return idx
            }
        }
        return null
    }

    fun decodeWithin(
        bytes: ByteArray,
        edge: Int,
        cropPx: Int = 0,
        backgroundColor: Int = Color.WHITE,
    ): Images.Decoded {
        val targetEdge = edge.coerceAtLeast(1)
        return synchronized(renderLock) {
            SVG.registerExternalFileResolver(disabledExternalResolver)
            val svg =
                ByteArrayInputStream(bytes).use { input -> SVG.getFromInputStream(input) }
                    ?: error("invalid svg")
            val viewBox = svg.documentViewBox
            val rawW = svg.documentWidth
            val rawH = svg.documentHeight
            val srcW =
                when {
                    rawW > 0f && rawH > 0f -> rawW
                    viewBox != null && viewBox.width() > 0f && viewBox.height() > 0f ->
                        viewBox.width()
                    rawW > 0f -> rawW
                    rawH > 0f -> rawH
                    else -> FALLBACK_INTRINSIC_SIZE
                }
            val srcH =
                when {
                    rawW > 0f && rawH > 0f -> rawH
                    viewBox != null && viewBox.width() > 0f && viewBox.height() > 0f ->
                        viewBox.height()
                    rawH > 0f -> rawH
                    rawW > 0f -> rawW
                    else -> FALLBACK_INTRINSIC_SIZE
                }
            if (viewBox == null) {
                svg.setDocumentViewBox(0f, 0f, srcW, srcH)
            }
            val longest = maxOf(srcW, srcH).coerceAtLeast(1f)
            val fullScale = targetEdge.toFloat() / longest
            val scale = if (cropPx > 0) minOf(fullScale, cropPx / minOf(srcW, srcH)) else fullScale
            val outW = (srcW * scale).roundToInt().coerceAtLeast(1)
            val outH = (srcH * scale).roundToInt().coerceAtLeast(1)
            svg.setDocumentWidth(outW.toFloat())
            svg.setDocumentHeight(outH.toFloat())
            svg.documentPreserveAspectRatio = PreserveAspectRatio.LETTERBOX
            val bitmap = Bitmap.createBitmap(outW, outH, Bitmap.Config.ARGB_8888)
            val canvas = Canvas(bitmap)
            canvas.drawColor(backgroundColor)
            svg.renderToCanvas(canvas)
            Images.Decoded(
                bitmap = bitmap,
                sourceWidth = srcW.roundToInt().coerceAtLeast(1),
                sourceHeight = srcH.roundToInt().coerceAtLeast(1),
                fullSize = scale == fullScale,
            )
        }
    }
}
