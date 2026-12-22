package com.dzshzx.zeta.ui.components

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.LinearOutSlowInEasing
import androidx.compose.animation.core.tween
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.anim.folmeSpring

/**
 * 全仓统一物理动效 Token（四档 `folmeSpring` Spatial / Effects 体系 + 通用按压反馈）：
 * - **Spatial**（位移动效、尺寸展开、页面/抽屉/弹层）：可中断物理弹簧；
 * - **Effects**（透明度、颜色、暗幕等非空间过渡）：临界阻尼（`damping = 1.0f`）严禁过冲。
 */
object ZetaMotion {
    val EmphasizedEasing = CubicBezierEasing(0.2f, 0f, 0f, 1f)
    val ExitEasing = CubicBezierEasing(0.3f, 0f, 1f, 1f)

    const val SpatialStandardDamping = 0.95f
    const val SpatialStandardResponse = 0.35f
    const val SpatialStandardExitResponse = 0.25f

    const val SpatialSnappyDamping = 0.90f
    const val SpatialSnappyResponse = 0.26f

    const val SpatialSlowDamping = 0.95f
    const val SpatialSlowResponse = 0.44f

    const val EffectsStandardDamping = 1.0f
    const val EffectsStandardResponse = 0.22f

    const val EffectsFastDamping = 1.0f
    const val EffectsFastResponse = 0.14f

    const val PressDownDamping = 1.0f
    const val PressDownResponse = 0.25f
    const val PressUpDamping = 0.45f
    const val PressUpResponse = 0.50f

    const val EffectsFastMs = 140
    const val EffectsDefaultMs = 200
    const val EffectsExitMs = 180

    val SpatialStandard: FiniteAnimationSpec<Float> =
        folmeSpring(damping = SpatialStandardDamping, response = SpatialStandardResponse)

    val SpatialStandardExit: FiniteAnimationSpec<Float> =
        folmeSpring(damping = SpatialStandardDamping, response = SpatialStandardExitResponse)

    val SpatialSnappy: FiniteAnimationSpec<Float> =
        folmeSpring(damping = SpatialSnappyDamping, response = SpatialSnappyResponse)

    val EffectsStandard: FiniteAnimationSpec<Float> =
        folmeSpring(damping = EffectsStandardDamping, response = EffectsStandardResponse)

    val EffectsFast: FiniteAnimationSpec<Float> =
        folmeSpring(damping = EffectsFastDamping, response = EffectsFastResponse)

    val PressDown: FiniteAnimationSpec<Float> =
        folmeSpring(damping = PressDownDamping, response = PressDownResponse)

    val PressUp: FiniteAnimationSpec<Float> =
        folmeSpring(damping = PressUpDamping, response = PressUpResponse)

    fun <T> spatialStandard(visibilityThreshold: T? = null): FiniteAnimationSpec<T> =
        folmeSpring(
            damping = SpatialStandardDamping,
            response = SpatialStandardResponse,
            visibilityThreshold = visibilityThreshold,
        )

    fun <T> spatialStandardExit(visibilityThreshold: T? = null): FiniteAnimationSpec<T> =
        folmeSpring(
            damping = SpatialStandardDamping,
            response = SpatialStandardExitResponse,
            visibilityThreshold = visibilityThreshold,
        )

    fun <T> spatialDefault(visibilityThreshold: T? = null): FiniteAnimationSpec<T> =
        spatialStandard(visibilityThreshold)

    fun <T> spatialSnappy(visibilityThreshold: T? = null): FiniteAnimationSpec<T> =
        folmeSpring(
            damping = SpatialSnappyDamping,
            response = SpatialSnappyResponse,
            visibilityThreshold = visibilityThreshold,
        )

    fun <T> spatialFast(visibilityThreshold: T? = null): FiniteAnimationSpec<T> =
        spatialSnappy(visibilityThreshold)

    fun <T> spatialSlow(visibilityThreshold: T? = null): FiniteAnimationSpec<T> =
        folmeSpring(
            damping = SpatialSlowDamping,
            response = SpatialSlowResponse,
            visibilityThreshold = visibilityThreshold,
        )

    fun <T> effectsStandard(visibilityThreshold: T? = null): FiniteAnimationSpec<T> =
        folmeSpring(
            damping = EffectsStandardDamping,
            response = EffectsStandardResponse,
            visibilityThreshold = visibilityThreshold,
        )

    fun <T> effectsFast(visibilityThreshold: T? = null): FiniteAnimationSpec<T> =
        folmeSpring(
            damping = EffectsFastDamping,
            response = EffectsFastResponse,
            visibilityThreshold = visibilityThreshold,
        )

    fun pressDown(): FiniteAnimationSpec<Float> = PressDown

    fun pressUp(): FiniteAnimationSpec<Float> = PressUp

    fun <T> effectsTweenFast(delayMillis: Int = 0): FiniteAnimationSpec<T> =
        tween(EffectsFastMs, delayMillis = delayMillis, easing = FastOutSlowInEasing)

    fun <T> effectsTweenDefault(delayMillis: Int = 0): FiniteAnimationSpec<T> =
        tween(EffectsDefaultMs, delayMillis = delayMillis, easing = LinearOutSlowInEasing)

    fun <T> effectsTweenExit(): FiniteAnimationSpec<T> = tween(EffectsExitMs, easing = ExitEasing)
}

internal fun pressedScale(shortSideDp: Float): Float =
    0.85f + 0.12f * ((shortSideDp - 20f) / 130f).coerceIn(0f, 1f)

/** 按压缩放：按下时按尺寸缩小（临界阻尼弹簧），松手或被外层滚动接走时轻弹回原大。只监听，不消费事件，和点按、滚动并存。 */
@Composable
fun Modifier.pressScale(): Modifier {
    val scale = remember { Animatable(1f) }
    return graphicsLayer {
            scaleX = scale.value
            scaleY = scale.value
        }
        .pointerInput(scale) {
            coroutineScope {
                awaitEachGesture {
                    awaitFirstDown(requireUnconsumed = false)
                    val target = pressedScale(minOf(size.width, size.height) / density)
                    launch { scale.animateTo(target, ZetaMotion.PressDown) }
                    waitForUpOrCancellation()
                    launch { scale.animateTo(1f, ZetaMotion.PressUp) }
                }
            }
        }
}
