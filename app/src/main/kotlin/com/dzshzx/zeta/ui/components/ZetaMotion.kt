package com.dzshzx.zeta.ui.components

import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.FloatSpringSpec
import androidx.compose.animation.core.tween
import top.yukonga.miuix.kmp.anim.folmeSpring

/**
 * 全仓统一物理动效 Token（`folmeSpring` Spatial / Effects 体系 + 悬浮窗物理弹簧）：
 * - **Spatial**（位移动效、尺寸展开、页面/抽屉/弹层）：可中断物理弹簧；
 * - **Effects**（透明度、颜色、暗幕等非空间过渡）：临界阻尼（`damping = 1.0f`）严禁过冲。
 */
object ZetaMotion {
    private const val SpatialStandardDamping = 0.95f
    internal const val SpatialStandardResponse = 0.35f
    private const val SpatialStandardExitResponse = 0.25f

    private const val SpatialSnappyDamping = 0.90f
    internal const val SpatialSnappyResponse = 0.26f

    internal const val EffectsStandardDamping = 1.0f
    private const val EffectsStandardResponse = 0.22f

    internal const val EffectsFastDamping = 1.0f
    private const val EffectsFastResponse = 0.14f

    private const val EffectsFastMs = 140

    val SpatialStandard: FiniteAnimationSpec<Float> =
        folmeSpring(damping = SpatialStandardDamping, response = SpatialStandardResponse)

    val SpatialSnappy: FiniteAnimationSpec<Float> =
        folmeSpring(damping = SpatialSnappyDamping, response = SpatialSnappyResponse)

    val EffectsStandard: FiniteAnimationSpec<Float> =
        folmeSpring(damping = EffectsStandardDamping, response = EffectsStandardResponse)

    val EffectsFast: FiniteAnimationSpec<Float> =
        folmeSpring(damping = EffectsFastDamping, response = EffectsFastResponse)

    /** 超椭圆按压反馈（对齐 Miuix 压暗手感）：快进慢出。 */
    val PressEnter: FiniteAnimationSpec<Float> = folmeSpring(damping = 0.99f, response = 0.15f)

    val PressExit: FiniteAnimationSpec<Float> = folmeSpring(damping = 0.99f, response = 0.30f)

    /** 悬浮状态胶囊松手归位弹簧（`WindowManager` 窗口坐标驱动）。 */
    val WindowLandSpring: FloatSpringSpec =
        FloatSpringSpec(dampingRatio = 0.84f, stiffness = 460f, visibilityThreshold = 0.5f)

    /** 悬浮状态胶囊跟随键盘上下让位弹簧（`WindowManager` 窗口坐标驱动）。 */
    val WindowImeSpring: FloatSpringSpec =
        FloatSpringSpec(dampingRatio = 0.92f, stiffness = 1_200f, visibilityThreshold = 0.5f)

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

    fun <T> spatialSnappy(visibilityThreshold: T? = null): FiniteAnimationSpec<T> =
        folmeSpring(
            damping = SpatialSnappyDamping,
            response = SpatialSnappyResponse,
            visibilityThreshold = visibilityThreshold,
        )

    fun <T> effectsStandard(): FiniteAnimationSpec<T> =
        folmeSpring(damping = EffectsStandardDamping, response = EffectsStandardResponse)

    fun <T> effectsFast(): FiniteAnimationSpec<T> =
        folmeSpring(damping = EffectsFastDamping, response = EffectsFastResponse)

    fun <T> effectsTweenFast(delayMillis: Int = 0): FiniteAnimationSpec<T> =
        tween(EffectsFastMs, delayMillis = delayMillis, easing = FastOutSlowInEasing)
}
