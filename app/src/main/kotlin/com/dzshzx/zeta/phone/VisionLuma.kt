package com.dzshzx.zeta.phone

import android.graphics.Bitmap
import java.util.Base64

/**
 * 守护侧与 [PhoneToolsObserve] 共用的 8×16 亮度网格采样工具。
 *
 * 采样规则与 `PhoneToolsObserve` 保持严格一致：`cols = 8`、`rows = 16`，每个网格取中心像素 `((r + 0.5f) * h / rows, (c +
 * 0.5f) * w / cols)`，按 `(R * 77 + G * 150 + B * 29) shr 8` 计算灰度字节。
 */
internal object VisionLuma {
    const val GRID_COLS = 8
    const val GRID_ROWS = 16
    const val GRID_BYTES = GRID_COLS * GRID_ROWS

    fun sampleLumaGrid(bitmap: Bitmap): ByteArray =
        sampleLumaGridPixels(bitmap.width, bitmap.height) { x, y -> bitmap.getPixel(x, y) }

    internal fun sampleLumaGridPixels(
        width: Int,
        height: Int,
        pixelAt: (x: Int, y: Int) -> Int,
    ): ByteArray {
        if (width <= 0 || height <= 0) return ByteArray(0)
        val out = ByteArray(GRID_BYTES)
        var idx = 0
        for (r in 0 until GRID_ROWS) {
            val y = ((r + 0.5f) * height / GRID_ROWS).toInt().coerceIn(0, height - 1)
            for (c in 0 until GRID_COLS) {
                val x = ((c + 0.5f) * width / GRID_COLS).toInt().coerceIn(0, width - 1)
                val px = pixelAt(x, y)
                val luma =
                    (((px shr 16) and 0xFF) * 77 +
                        ((px shr 8) and 0xFF) * 150 +
                        (px and 0xFF) * 29) shr 8
                out[idx++] = luma.toByte()
            }
        }
        return out
    }
}

/** 守护进程 `capture_display` 响应的结构化结果（[jpegBase64] 保持原始 Base64 文本，避免重复编解码）。 */
internal data class CaptureDisplayResult(
    val width: Int,
    val height: Int,
    val lumaGrid: ByteArray?,
    val jpegBase64: String,
) {
    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is CaptureDisplayResult) return false
        if (width != other.width || height != other.height || jpegBase64 != other.jpegBase64) {
            return false
        }
        return when {
            lumaGrid == null && other.lumaGrid == null -> true
            lumaGrid != null && other.lumaGrid != null -> lumaGrid.contentEquals(other.lumaGrid)
            else -> false
        }
    }

    override fun hashCode(): Int {
        var result = width
        result = 31 * result + height
        result = 31 * result + (lumaGrid?.contentHashCode() ?: 0)
        result = 31 * result + jpegBase64.hashCode()
        return result
    }
}

/** 将 [CaptureDisplayResult] 编码为守护帧载荷：`<w> <h> <gridB64OrDash> <jpegB64>`。 */
internal fun formatCaptureDisplayPayload(result: CaptureDisplayResult): String {
    val gridToken =
        if (result.lumaGrid == null) "-" else Base64.getEncoder().encodeToString(result.lumaGrid)
    return "${result.width} ${result.height} $gridToken ${result.jpegBase64}"
}

/**
 * 零拷贝切头解析 `capture_display` 载荷 `<w> <h> <gridB64OrDash> <jpegB64>`。
 *
 * 仅用 [String.indexOf] 定位前 3 个空格并切出短头部，尾部 `<jpegB64>` 直接 `substring` 原样透传，不做 `split` 也不解码 JPEG。
 */
internal fun parseCaptureDisplayPayload(payload: String): CaptureDisplayResult? {
    val sp1 = payload.indexOf(' ')
    if (sp1 <= 0) return null
    val sp2 = payload.indexOf(' ', sp1 + 1)
    if (sp2 <= sp1 + 1) return null
    val sp3 = payload.indexOf(' ', sp2 + 1)
    if (sp3 <= sp2 + 1) return null
    val jpegStart = sp3 + 1
    if (jpegStart >= payload.length) return null
    for (i in jpegStart until payload.length) {
        if (payload[i] <= ' ') return null
    }

    val width = payload.substring(0, sp1).toIntOrNull() ?: return null
    val height = payload.substring(sp1 + 1, sp2).toIntOrNull() ?: return null
    if (width <= 0 || height <= 0) return null

    val gridToken = payload.substring(sp2 + 1, sp3)
    val lumaGrid =
        if (gridToken == "-") {
            null
        } else {
            val decoded =
                try {
                    Base64.getDecoder().decode(gridToken)
                } catch (_: IllegalArgumentException) {
                    return null
                }
            if (decoded.size != VisionLuma.GRID_BYTES) return null
            decoded
        }
    return CaptureDisplayResult(
        width = width,
        height = height,
        lumaGrid = lumaGrid,
        jpegBase64 = payload.substring(jpegStart),
    )
}
