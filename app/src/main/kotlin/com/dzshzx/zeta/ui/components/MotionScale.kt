package com.dzshzx.zeta.ui.components

import android.animation.ValueAnimator
import androidx.compose.ui.MotionDurationScale
import kotlin.math.roundToLong
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay

/**
 * 系统动画时长倍率（开发者选项里的「动画程序时长缩放」，界面测试默认 0）：Compose 把它放在 effect 协程上下文的 [MotionDurationScale] 里， 没有时按
 * 1。要和动画一起缩放的等待、自己逐帧推进的效果用它。
 */
internal suspend fun currentMotionScale(): Float =
    currentCoroutineContext()[MotionDurationScale]?.scaleFactor ?: 1f

internal fun scaleDurationMs(millis: Long, scale: Float): Long {
    if (millis <= 0L || !scale.isFinite() || scale <= 0f) return 0L
    return (millis * scale.toDouble()).roundToLong().coerceAtLeast(1L)
}

internal suspend fun scaledDelay(millis: Long) {
    val wait = scaleDurationMs(millis, currentMotionScale())
    if (wait > 0L) delay(wait)
}

/** 测试覆写 View 侧动画时长倍率的钩子；生产环境始终为 null，直接读 [ValueAnimator.getDurationScale]。 */
internal var platformMotionScaleOverride: (() -> Float)? = null

/** 无 Compose 协程上下文的 `Handler` / `Choreographer` / `Activity` 读取系统动画时长倍率。 关闭动画或异常值统一收敛为 `0f`。 */
internal fun platformMotionScale(): Float {
    val raw =
        platformMotionScaleOverride?.invoke()
            ?: runCatching { ValueAnimator.getDurationScale() }.getOrDefault(1f)
    return if (raw.isFinite() && raw > 0f) raw else 0f
}

internal fun scaledPlatformDelayMs(baseMs: Long, scale: Float = platformMotionScale()): Long =
    scaleDurationMs(baseMs, scale)

/** 兜底超时在慢放（`scale > 1`）时按倍率拉长防止误截断动画，在 `scale <= 1` 时保持至少 [minMs] 以保底收尾。 */
internal fun scaledPlatformSafetyTimeoutMs(
    baseMs: Long,
    minMs: Long = baseMs,
    scale: Float = platformMotionScale(),
): Long = maxOf(minMs, scaleDurationMs(baseMs, scale))
