package com.dzshzx.zeta.phone

/** 手势指示的统一类型：主屏原生 Canvas 与虚拟屏 Compose 动效共用同一套时间轴与采样曲线。 */
enum class GestureKind {
    TAP,
    LONG_PRESS,
    SWIPE,
    SCROLL_ACTION,
}

/**
 * 纯函数手势动效规格（零 View / Compose / Android 框架依赖）：
 * - 统一主屏 [com.dzshzx.zeta.ui.overlay.GestureIndicator] 与虚拟屏预览/缩略图动效曲线；
 * - 所有时间基准统一使用 `SystemClock.uptimeMillis()` 差值，严禁与 `elapsedRealtimeNanos` 混减。
 */
object GestureMotionSpec {
    const val MAX_CONCURRENT_MARKS = 4
    const val FRESH_TOUCH_WINDOW_MS = 800L

    internal const val PRESS_POP_IN_MS = 200L
    internal const val PRESS_FADE_OUT_MS = 180L
    internal const val TAP_HOLD_MS = 100L
    internal const val DEFAULT_LONG_PRESS_MS = 700L
    internal const val MIN_LONG_PRESS_HOLD_MS = 240L
    internal const val MAX_LONG_PRESS_HOLD_MS = 620L

    internal const val DEFAULT_SWIPE_MS = 300L
    internal const val MIN_SWIPE_MS = 300L
    internal const val DEFAULT_SCROLL_ACTION_MS = 320L
    internal const val MIN_SCROLL_ACTION_MS = 240L
    internal const val SWIPE_FADE_MS = 160L
    internal const val TAIL_MAX_FRACTION = 0.56f

    private const val OVERSHOOT_TENSION = 2f
    private const val LONG_PRESS_ECHO_PEAK = 0.72f

    data class PressFrame(
        val scale: Float,
        val alpha: Float,
        val ringRadiusRatio: Float,
        val echoAlpha: Float,
        val finished: Boolean,
    )

    data class SwipeFrame(
        val progress: Float,
        val fade: Float,
        val tailStartFraction: Float,
        val finished: Boolean,
    )

    /** 零 GC 可复用点按采样缓冲，供原生 Canvas 120Hz `onDraw` 使用。 */
    internal class MutablePressFrame {
        var scale: Float = 0.5f
        var alpha: Float = 0f
        var ringRadiusRatio: Float = 0.65f
        var echoAlpha: Float = 0f
        var finished: Boolean = false
    }

    /** 零 GC 可复用滑动采样缓冲，供原生 Canvas 120Hz `onDraw` 使用。 */
    internal class MutableSwipeFrame {
        var progress: Float = 0f
        var fade: Float = 1f
        var tailStartFraction: Float = 0f
        var finished: Boolean = false
    }

    fun kindOf(swipe: Boolean, longPress: Boolean, isScrollAction: Boolean): GestureKind =
        when {
            isScrollAction -> GestureKind.SCROLL_ACTION
            swipe -> GestureKind.SWIPE
            longPress -> GestureKind.LONG_PRESS
            else -> GestureKind.TAP
        }

    fun totalDurationMs(kind: GestureKind, gestureDurationMs: Long = 0L): Long =
        when (kind) {
            GestureKind.TAP -> PRESS_POP_IN_MS + TAP_HOLD_MS + PRESS_FADE_OUT_MS
            GestureKind.LONG_PRESS ->
                PRESS_POP_IN_MS + longPressHoldMs(gestureDurationMs) + PRESS_FADE_OUT_MS
            GestureKind.SWIPE ->
                swipeMoveMs(gestureDurationMs, isScrollAction = false) + SWIPE_FADE_MS
            GestureKind.SCROLL_ACTION ->
                swipeMoveMs(gestureDurationMs, isScrollAction = true) + SWIPE_FADE_MS
        }

    fun samplePress(
        elapsedMs: Long,
        longPress: Boolean,
        gestureDurationMs: Long = 0L,
    ): PressFrame {
        val out = MutablePressFrame()
        samplePressInto(elapsedMs, longPress, gestureDurationMs, out)
        return PressFrame(
            scale = out.scale,
            alpha = out.alpha,
            ringRadiusRatio = out.ringRadiusRatio,
            echoAlpha = out.echoAlpha,
            finished = out.finished,
        )
    }

    internal fun samplePressInto(
        elapsedMs: Long,
        longPress: Boolean,
        gestureDurationMs: Long,
        out: MutablePressFrame,
    ) {
        val holdMs = if (longPress) longPressHoldMs(gestureDurationMs) else TAP_HOLD_MS
        val fadeStart = PRESS_POP_IN_MS + holdMs
        val total = fadeStart + PRESS_FADE_OUT_MS
        val endScale = if (longPress) 1.12f else 1.06f
        val endRing = if (longPress) 1.20f else 1.12f

        if (elapsedMs >= total) {
            out.scale = endScale
            out.alpha = 0f
            out.ringRadiusRatio = endRing
            out.echoAlpha = 0f
            out.finished = true
            return
        }

        val t = elapsedMs.coerceAtLeast(0L)
        if (t < PRESS_POP_IN_MS) {
            val u = t / PRESS_POP_IN_MS.toFloat()
            val eased = overshoot(u, OVERSHOOT_TENSION)
            val smooth = decel(u)
            out.scale = lerp(0.5f, 1.0f, eased)
            // 零延迟起笔：首帧（t=0）即可见，避免等待额外 VSYNC 才露出中心核
            out.alpha = lerp(0.25f, 1.0f, smooth).coerceIn(0f, 1f)
            out.ringRadiusRatio = lerp(0.65f, 1.0f, smooth)
            out.echoAlpha = if (longPress) LONG_PRESS_ECHO_PEAK * smooth else 0f
            out.finished = false
        } else if (t < fadeStart) {
            val u = if (holdMs > 0L) (t - PRESS_POP_IN_MS) / holdMs.toFloat() else 1f
            out.scale = 1.0f
            out.alpha = 1.0f
            out.ringRadiusRatio = if (longPress) lerp(1.0f, 1.04f, u) else 1.0f
            out.echoAlpha = if (longPress) LONG_PRESS_ECHO_PEAK else 0f
            out.finished = false
        } else {
            val u = ((t - fadeStart) / PRESS_FADE_OUT_MS.toFloat()).coerceIn(0f, 1f)
            val d = decel(u)
            val startRing = if (longPress) 1.04f else 1.0f
            out.scale = lerp(1.0f, endScale, d)
            out.alpha = (1f - d).coerceIn(0f, 1f)
            out.ringRadiusRatio = lerp(startRing, endRing, d)
            out.echoAlpha = if (longPress) LONG_PRESS_ECHO_PEAK * (1f - d) else 0f
            out.finished = false
        }
    }

    fun sampleSwipe(
        elapsedMs: Long,
        gestureDurationMs: Long = 0L,
        isScrollAction: Boolean = false,
    ): SwipeFrame {
        val out = MutableSwipeFrame()
        sampleSwipeInto(elapsedMs, gestureDurationMs, isScrollAction, out)
        return SwipeFrame(
            progress = out.progress,
            fade = out.fade,
            tailStartFraction = out.tailStartFraction,
            finished = out.finished,
        )
    }

    internal fun sampleSwipeInto(
        elapsedMs: Long,
        gestureDurationMs: Long,
        isScrollAction: Boolean,
        out: MutableSwipeFrame,
    ) {
        val moveMs = swipeMoveMs(gestureDurationMs, isScrollAction)
        val total = moveMs + SWIPE_FADE_MS
        if (elapsedMs >= total) {
            out.progress = 1f
            out.fade = 0f
            out.tailStartFraction = 1f
            out.finished = true
            return
        }

        val t = elapsedMs.coerceAtLeast(0L)
        if (t < moveMs) {
            val linear = (t / moveMs.toFloat()).coerceIn(0f, 1f)
            val progress = if (isScrollAction) cubicOut(linear) else linear
            out.progress = progress
            out.fade = 1f
            out.tailStartFraction = (progress - TAIL_MAX_FRACTION).coerceAtLeast(0f)
            out.finished = false
        } else {
            val u = ((t - moveMs) / SWIPE_FADE_MS.toFloat()).coerceIn(0f, 1f)
            val baseTailStart = (1f - TAIL_MAX_FRACTION).coerceAtLeast(0f)
            out.progress = 1f
            out.fade = (1f - u).coerceIn(0f, 1f)
            out.tailStartFraction = lerp(baseTailStart, 1f, u * 0.35f)
            out.finished = false
        }
    }

    private fun longPressHoldMs(gestureDurationMs: Long): Long {
        val raw = if (gestureDurationMs > 0L) gestureDurationMs else DEFAULT_LONG_PRESS_MS
        return (raw - PRESS_POP_IN_MS - PRESS_FADE_OUT_MS).coerceIn(
            MIN_LONG_PRESS_HOLD_MS,
            MAX_LONG_PRESS_HOLD_MS,
        )
    }

    private fun swipeMoveMs(gestureDurationMs: Long, isScrollAction: Boolean): Long =
        if (isScrollAction) {
            val raw = if (gestureDurationMs > 0L) gestureDurationMs else DEFAULT_SCROLL_ACTION_MS
            raw.coerceAtLeast(MIN_SCROLL_ACTION_MS)
        } else {
            val raw = if (gestureDurationMs > 0L) gestureDurationMs else DEFAULT_SWIPE_MS
            raw.coerceAtLeast(MIN_SWIPE_MS)
        }

    private fun lerp(start: Float, end: Float, t: Float): Float = start + (end - start) * t

    private fun decel(t: Float): Float {
        val inv = 1f - t
        return 1f - inv * inv
    }

    private fun cubicOut(t: Float): Float {
        val inv = 1f - t
        return 1f - inv * inv * inv
    }

    /** 与 Android OvershootInterpolator 同源的纯函数过冲曲线。 */
    private fun overshoot(t: Float, tension: Float): Float {
        val s = t - 1f
        return s * s * ((tension + 1f) * s + tension) + 1f
    }
}

/** 当前 [nowUptimeMs] 时刻这条触摸是否仍在动效有效期内（超期即丢弃，归零时可停止帧循环）。 */
fun TouchMark.isActiveAt(nowUptimeMs: Long): Boolean {
    val elapsed = nowUptimeMs - at
    if (elapsed < 0L) return false
    val kind =
        GestureMotionSpec.kindOf(
            swipe = swipe,
            longPress = longPress,
            isScrollAction = isScrollAction,
        )
    return elapsed < GestureMotionSpec.totalDurationMs(kind, durationMs)
}
