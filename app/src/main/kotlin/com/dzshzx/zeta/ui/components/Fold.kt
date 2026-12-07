package com.dzshzx.zeta.ui.components

import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandHorizontally
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkHorizontally
import androidx.compose.animation.shrinkVertically
import androidx.compose.ui.Alignment
import androidx.compose.ui.unit.IntSize

/*
 * 卡片里展开、收起一段内容用的动画，时长固定。Compose 默认用弹簧，内容越高收得越慢：
 * 十几个步骤的工作卡收起要将近一秒，正在看的人只能等着。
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

val FoldHorizontalEnter: EnterTransition =
    fadeIn(tween(FoldFadeInMs)) + expandHorizontally(tween(FoldExpandMs))

val FoldHorizontalExit: ExitTransition =
    fadeOut(tween(FoldFadeOutMs)) + shrinkHorizontally(tween(FoldShrinkMs))

/** 给 animateContentSize 用，和 [FoldExit] 一样快。 */
val FoldResize: FiniteAnimationSpec<IntSize> = tween(FoldShrinkMs)

/** 与 [FoldEnter]、[FoldExit] 同曲线同时长的补间参数，供外框尺寸、圆角与展开度同步。 */
fun <T> foldSpec(expanding: Boolean): FiniteAnimationSpec<T> =
    tween(if (expanding) FoldExpandMs else FoldShrinkMs)

/** 与 [FoldEnter]、[FoldExit] 的淡入淡出段同时长。 */
fun foldFadeSpec(entering: Boolean): FiniteAnimationSpec<Float> =
    tween(if (entering) FoldFadeInMs else FoldFadeOutMs)
