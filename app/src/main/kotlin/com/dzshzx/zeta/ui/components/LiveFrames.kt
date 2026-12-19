package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.currentStateAsState
import com.dzshzx.zeta.phone.VirtualScreen
import kotlin.math.roundToInt

internal enum class FrameRate(val intervalMs: Long, val maxHeight: Int = 0) {
    /** 200ms / 5fps，对齐小米 15 档 ARR，软件兜底时降采样至 640px。 */
    Thumbnail(intervalMs = 200L, maxHeight = 640),
    /** 33ms / 30fps 全画质展开预览。 */
    Live(intervalMs = 33L, maxHeight = 0);

    fun toWatchSpec(): VirtualScreen.WatchSpec = VirtualScreen.WatchSpec(intervalMs, maxHeight)
}

internal const val AsleepFrameAlpha = 0.45f
internal const val PausedAsleepFrameAlpha = 0.76f

@Composable
internal fun LiveFrames(screen: VirtualScreen, rate: FrameRate, keepAwake: Boolean = false) {
    val lifecycle by LocalLifecycleOwner.current.lifecycle.currentStateAsState()
    val active = LocalIndicatorsActive.current && lifecycle.isAtLeast(Lifecycle.State.STARTED)
    DisposableEffect(screen, rate, keepAwake, active) {
        val stop = if (active && screen.alive) screen.watch(rate.toWatchSpec(), keepAwake) else null
        onDispose { stop?.invoke() }
    }
}

/**
 * 把一帧画进 [dst]。位图可能比画面宽（行尾对齐的空白），只取左边 [VirtualScreen.Frame.width] 那一截； [crop] 时按 [dst]
 * 的比例居中裁切，否则拉伸铺满。
 */
internal fun DrawScope.drawFrame(
    frame: VirtualScreen.Frame,
    dst: Rect,
    alpha: Float = 1f,
    crop: Boolean = false,
) {
    if (frame.bitmap.isRecycled || dst.width <= 0f || dst.height <= 0f) return
    var srcX = 0
    var srcY = 0
    var srcW = frame.width
    var srcH = frame.height
    if (crop) {
        val ratio = dst.width / dst.height
        if (srcW.toFloat() / srcH > ratio) {
            val w = (srcH * ratio).roundToInt().coerceIn(1, srcW)
            srcX = (srcW - w) / 2
            srcW = w
        } else {
            val h = (srcW / ratio).roundToInt().coerceIn(1, srcH)
            srcY = (srcH - h) / 2
            srcH = h
        }
    }
    drawImage(
        image = frame.bitmap.asImageBitmap(),
        srcOffset = IntOffset(srcX, srcY),
        srcSize = IntSize(srcW, srcH),
        dstOffset = IntOffset(dst.left.roundToInt(), dst.top.roundToInt()),
        dstSize = IntSize(dst.width.roundToInt(), dst.height.roundToInt()),
        alpha = alpha,
        filterQuality = FilterQuality.Medium,
    )
}
