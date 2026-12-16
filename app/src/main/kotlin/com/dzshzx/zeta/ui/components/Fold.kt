package com.dzshzx.zeta.ui.components

import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.ui.Alignment
import androidx.compose.ui.unit.IntSize

/*
 * 卡片或面板内部展开、收起一段无外扩投影正文用的动画，时长固定。Compose 默认用弹簧，内容越高收得越慢：
 * 十几个步骤的工作卡收起要将近一秒，正在看的人只能等着。
 *
 * 独立浮动玻璃条与带外扩阴影的浮层不要用这里的 expand/shrink（默认 clip = true 会腰斩圆角文字并切平阴影），
 * 统一改用 FloatingVisibility.kt 中的 [FloatingBarVisibility] 与 [FloatingOverlayVisibility]。
 */

private const val FoldFadeInMs = 150
private const val FoldExpandMs = 180
private const val FoldFadeOutMs = 110
private const val FoldShrinkMs = 150

fun foldEnter(expandFrom: Alignment.Vertical = Alignment.Bottom): EnterTransition =
    fadeIn(tween(FoldFadeInMs)) + expandVertically(tween(FoldExpandMs), expandFrom = expandFrom)

fun foldExit(shrinkTowards: Alignment.Vertical = Alignment.Bottom): ExitTransition =
    fadeOut(tween(FoldFadeOutMs)) +
        shrinkVertically(tween(FoldShrinkMs), shrinkTowards = shrinkTowards)

val FoldEnter: EnterTransition = foldEnter()

val FoldExit: ExitTransition = foldExit()

val FoldResize: FiniteAnimationSpec<IntSize> = tween(FoldShrinkMs)

/** 与 [FoldEnter]、[FoldExit] 同曲线同时长的补间参数，供外框尺寸、圆角与展开度同步。 */
fun <T> foldSpec(expanding: Boolean): FiniteAnimationSpec<T> =
    tween(if (expanding) FoldExpandMs else FoldShrinkMs)

/** 与 [FoldEnter]、[FoldExit] 的淡入淡出段同时长。 */
fun foldFadeSpec(entering: Boolean): FiniteAnimationSpec<Float> =
    tween(if (entering) FoldFadeInMs else FoldFadeOutMs)
