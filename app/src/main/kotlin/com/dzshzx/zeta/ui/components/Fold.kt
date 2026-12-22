package com.dzshzx.zeta.ui.components

import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.ui.Alignment
import androidx.compose.ui.unit.IntSize

/*
 * 卡片或面板内部展开、收起一段无外扩投影正文用的动画：尺寸走 [ZetaMotion.spatialSnappy]，淡入淡出走 [ZetaMotion.EffectsFast]。
 * 物理弹簧收敛时间只随距离对数增长，十几个步骤的工作卡收起也不会拖成将近一秒；尺寸阈值取 1px，避免长尾。
 *
 * 独立浮动玻璃条与带外扩阴影的浮层不要用这里的 expand/shrink（默认 clip = true 会腰斩圆角文字并切平阴影），
 * 统一改用 FloatingVisibility.kt 中的 [FloatingBarVisibility] 与 [FloatingOverlayVisibility]。
 */

private val FoldSizeSpec: FiniteAnimationSpec<IntSize> =
    ZetaMotion.spatialSnappy(IntSize.VisibilityThreshold)

fun foldEnter(expandFrom: Alignment.Vertical = Alignment.Bottom): EnterTransition =
    fadeIn(ZetaMotion.EffectsFast) + expandVertically(FoldSizeSpec, expandFrom = expandFrom)

fun foldExit(shrinkTowards: Alignment.Vertical = Alignment.Bottom): ExitTransition =
    fadeOut(ZetaMotion.EffectsFast) + shrinkVertically(FoldSizeSpec, shrinkTowards = shrinkTowards)

val FoldEnter: EnterTransition = foldEnter()

val FoldExit: ExitTransition = foldExit()

val FoldResize: FiniteAnimationSpec<IntSize> = FoldSizeSpec

/** 与 [FoldEnter]、[FoldExit] 同档的空间弹簧，供外框尺寸、圆角与展开度同步；展开与收起同曲线，[expanding] 仅为调用处保留。 */
@Suppress("UNUSED_PARAMETER")
fun <T> foldSpec(expanding: Boolean): FiniteAnimationSpec<T> = ZetaMotion.spatialSnappy()

/** 与 [FoldEnter]、[FoldExit] 的淡入淡出段同档；进出同曲线，[entering] 仅为调用处保留。 */
@Suppress("UNUSED_PARAMETER")
fun foldFadeSpec(entering: Boolean): FiniteAnimationSpec<Float> = ZetaMotion.EffectsFast
