package com.dzshzx.zeta.ui.components

import androidx.compose.ui.MotionDurationScale
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay

/**
 * 系统动画时长倍率（开发者选项里的「动画程序时长缩放」，界面测试默认 0）：Compose 把它放在 effect 协程上下文的 [MotionDurationScale] 里， 没有时按
 * 1。要和动画一起缩放的等待、自己逐帧推进的效果用它。
 */
internal suspend fun currentMotionScale(): Float =
    currentCoroutineContext()[MotionDurationScale]?.scaleFactor ?: 1f

internal suspend fun scaledDelay(millis: Long) {
    val scale = currentMotionScale()
    if (scale > 0f) delay((millis * scale).toLong())
}
