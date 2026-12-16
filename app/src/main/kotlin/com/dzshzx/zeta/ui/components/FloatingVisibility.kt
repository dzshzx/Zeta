package com.dzshzx.zeta.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.AnimatedVisibilityScope
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.tween
import androidx.compose.animation.core.updateTransition
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.layout
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlin.math.roundToInt

/*
 * 独立浮动玻璃与带外扩投影元素的统一显隐原语。
 *
 * 与 [FoldEnter]/[FoldExit]（供卡片内部无外扩投影的正文折叠）区分：
 * 1. 所有带玻璃投影或高程投影的浮层在 fade/scale 过渡期间都会触发离屏合成层，
 *    若动画容器边界紧贴内容，外扩投影会在动画首末帧被裁平或切成方形硬框。
 *    此处在动画层内部统一留出四周 [FloatingShadowBleed] 余量，外层通过布局抵消做到零占位。
 * 2. 独立浮条不再用 `expandVertically(clip = true)` 从边缘腰斩圆角和文字，
 *    而是保持完整刚体做轻滑、微缩与淡入淡出，同时平滑过渡外层占位高度。
 */

/** 足以完整容纳 `GlassShadows.Regular`、助理浮起面投影（最高 20dp）与悬浮窗高程投影（16dp）的四周余量。 */
val FloatingShadowBleed: Dp = 24.dp

private const val FloatingOverlayEnterFadeMs = 160
private const val FloatingOverlayEnterScaleMs = 180
private const val FloatingOverlayExitFadeMs = 100
private const val FloatingOverlayExitScaleMs = 120

private const val FloatingBarEnterMs = 180
private const val FloatingBarExitMs = 130
private const val FloatingBarFadeInMs = 150
private const val FloatingBarFadeOutMs = 110
private val FloatingBarSlideDistance = 6.dp
private const val FloatingBarRestScale = 0.96f

val FloatingOverlayEnter: EnterTransition =
    fadeIn(tween(FloatingOverlayEnterFadeMs)) +
        scaleIn(tween(FloatingOverlayEnterScaleMs), initialScale = 0.86f)

val FloatingOverlayExit: ExitTransition =
    fadeOut(tween(FloatingOverlayExitFadeMs)) +
        scaleOut(tween(FloatingOverlayExitScaleMs), targetScale = 0.86f)

@Stable
interface FloatingBarScope {
    /** 正在播放退场动画（目标状态已不可见），便于子项在退场帧里禁用点击。 */
    val leaving: Boolean
}

private class FloatingBarScopeImpl(override val leaving: Boolean) : FloatingBarScope

/**
 * 不改变同级排版的浮动元素显隐容器（如回到底部按钮、浏览器底栏、悬浮结果卡、状态胶囊）。 在 [AnimatedVisibility] 内部为外扩投影预留
 * [shadowBleed]，外层零占位抵消，避免过渡期间裁切投影。
 */
@Composable
fun FloatingOverlayVisibility(
    visible: Boolean,
    modifier: Modifier = Modifier,
    enter: EnterTransition = FloatingOverlayEnter,
    exit: ExitTransition = FloatingOverlayExit,
    shadowBleed: Dp = FloatingShadowBleed,
    label: String = "floating-overlay",
    content: @Composable AnimatedVisibilityScope.() -> Unit,
) {
    Box(modifier = modifier.expandForShadowBleed(shadowBleed)) {
        AnimatedVisibility(
            visible = visible,
            enter = enter,
            exit = exit,
            label = label,
        ) {
            Box(Modifier.padding(shadowBleed)) { content() }
        }
    }
}

/** 供需要外部驱动并观察收尾的浮层（[MutableTransitionState]）复用的 [FloatingOverlayVisibility] 重载。 */
@Composable
fun FloatingOverlayVisibility(
    visibleState: MutableTransitionState<Boolean>,
    modifier: Modifier = Modifier,
    enter: EnterTransition = FloatingOverlayEnter,
    exit: ExitTransition = FloatingOverlayExit,
    shadowBleed: Dp = FloatingShadowBleed,
    label: String = "floating-overlay",
    content: @Composable AnimatedVisibilityScope.() -> Unit,
) {
    Box(modifier = modifier.expandForShadowBleed(shadowBleed)) {
        AnimatedVisibility(
            visibleState = visibleState,
            enter = enter,
            exit = exit,
            label = label,
        ) {
            Box(Modifier.padding(shadowBleed)) { content() }
        }
    }
}

/**
 * 需要撑开或让出垂直空间的独立浮动条显隐容器（如输入栏上方状态条、底部保存条、助理建议行）。
 *
 * - 布局占位高度在 `0` 与内容实高之间平滑插值；
 * - 绘制层始终维持内容完整高度加四周 [shadowBleed]，以刚体轻滑、微缩与淡变进退，不裁切文字、圆角与阴影；
 * - [anchor] 表示浮条贴靠哪一侧边缘（[Alignment.Bottom] 表示从下方边缘上浮出现、向下轻滑退场）；
 * - [animateEnter] 设为 false 时，进场直接就位（供子项自带错峰入场动画的容器使用），仅退场执行平滑收起。
 */
@Composable
fun FloatingBarVisibility(
    visible: Boolean,
    modifier: Modifier = Modifier,
    anchor: Alignment.Vertical = Alignment.Bottom,
    animateEnter: Boolean = true,
    shadowBleed: Dp = FloatingShadowBleed,
    label: String = "floating-bar",
    content: @Composable FloatingBarScope.() -> Unit,
) {
    val transition = updateTransition(targetState = visible, label = label)
    if (!transition.currentState && !transition.targetState) {
        if (modifier !== Modifier) Box(modifier)
        return
    }
    val progress =
        transition.animateFloat(
            transitionSpec = {
                when {
                    targetState && !animateEnter -> snap()
                    targetState -> tween(FloatingBarEnterMs, easing = FastOutSlowInEasing)
                    else -> tween(FloatingBarExitMs, easing = FastOutSlowInEasing)
                }
            },
            label = "$label-progress",
        ) { shown ->
            if (shown) 1f else 0f
        }
    val fade =
        transition.animateFloat(
            transitionSpec = {
                when {
                    targetState && !animateEnter -> snap()
                    targetState -> tween(FloatingBarFadeInMs, easing = FastOutSlowInEasing)
                    else -> tween(FloatingBarFadeOutMs, easing = FastOutSlowInEasing)
                }
            },
            label = "$label-alpha",
        ) { shown ->
            if (shown) 1f else 0f
        }
    val snapOpen = visible && !animateEnter
    val scope = remember(visible) { FloatingBarScopeImpl(leaving = !visible) }
    val fromBottom = anchor == Alignment.Bottom
    val pivotY = if (fromBottom) 0.75f else 0.25f

    Box(
        modifier =
            modifier.layout { measurable, constraints ->
                val pad = shadowBleed.roundToPx()
                val extra = pad * 2
                val placeable = measurable.measure(constraints.expandForBleed(extra))
                val contentWidth = (placeable.width - extra).coerceAtLeast(0)
                val contentHeight = (placeable.height - extra).coerceAtLeast(0)
                val p = if (snapOpen) 1f else progress.value.coerceIn(0f, 1f)
                val layoutHeight = (contentHeight * p).roundToInt()
                val placeY = if (fromBottom) layoutHeight - contentHeight - pad else -pad
                layout(contentWidth, layoutHeight) { placeable.placeRelative(-pad, placeY) }
            },
    ) {
        Box(
            modifier =
                Modifier.graphicsLayer {
                        val p = if (snapOpen) 1f else progress.value.coerceIn(0f, 1f)
                        val slide = FloatingBarSlideDistance.toPx() * (1f - p)
                        val scale = FloatingBarRestScale + (1f - FloatingBarRestScale) * p
                        alpha = if (snapOpen) 1f else fade.value.coerceIn(0f, 1f)
                        scaleX = scale
                        scaleY = scale
                        translationY = if (fromBottom) slide else -slide
                        transformOrigin = TransformOrigin(0.5f, pivotY)
                    }
                    .padding(shadowBleed),
        ) {
            scope.content()
        }
    }
}

private fun Modifier.expandForShadowBleed(bleed: Dp): Modifier = layout { measurable, constraints ->
    val pad = bleed.roundToPx()
    val extra = pad * 2
    val placeable = measurable.measure(constraints.expandForBleed(extra))
    if (placeable.width == 0 && placeable.height == 0) {
        layout(0, 0) {}
    } else {
        val width = (placeable.width - extra).coerceAtLeast(0)
        val height = (placeable.height - extra).coerceAtLeast(0)
        layout(width, height) { placeable.placeRelative(-pad, -pad) }
    }
}

private fun Constraints.expandForBleed(extra: Int): Constraints =
    copy(
        minWidth = if (minWidth > 0) minWidth + extra else 0,
        maxWidth = if (hasBoundedWidth) maxWidth + extra else Constraints.Infinity,
        minHeight = if (minHeight > 0) minHeight + extra else 0,
        maxHeight = if (hasBoundedHeight) maxHeight + extra else Constraints.Infinity,
    )
