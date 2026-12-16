package com.dzshzx.zeta.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.AnimatedVisibilityScope
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.Transition
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.rememberTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.layout
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import kotlin.math.roundToInt

/*
 * 独立浮动玻璃与带外扩投影元素的统一显隐原语。
 *
 * 与 [FoldEnter]/[FoldExit]（供卡片内部无外扩投影的正文折叠）区分：
 * 1. 带玻璃投影或高程投影的浮层在 fade/scale 过渡期间会触发离屏合成层，
 *    若动画容器边界紧贴内容，外扩投影会在首末帧被裁平或切成硬框。
 *    此处仅在动画过渡层内部按 [PaddingValues] 预留投影余量，外层通过布局抵消做到零占位。
 * 2. 独立浮条不再用 `expandVertically(clip = true)` 从边缘腰斩圆角和文字，
 *    而是在过渡期间维持完整刚体做轻滑、微缩与淡入淡出，同时平滑过渡外层占位高度；
 *    静止可见态不挂多余 `graphicsLayer` 与扩边测量，隐藏稳态直接退出组合。
 */

/** 足以容纳 `GlassShadows.Regular`、助理浮起面投影（最高 20dp）与悬浮窗高程投影（16dp）的标准余量。 */
val FloatingShadowBleed: Dp = 24.dp

val FloatingShadowBleedPadding: PaddingValues = PaddingValues(FloatingShadowBleed)

private const val FloatingOverlayEnterFadeMs = 160
private const val FloatingOverlayEnterScaleMs = 180
private const val FloatingOverlayExitFadeMs = 100
private const val FloatingOverlayExitScaleMs = 120

private const val FloatingBarEnterMs = 180
private const val FloatingBarExitMs = 130
private val FloatingBarSlideDistance = 6.dp
private const val FloatingBarRestScale = 0.96f

private const val ConstraintsMax18 = 262_142
private const val ConstraintsMax16 = 65_534
private const val ConstraintsMax15 = 32_766
private const val ConstraintsMax13 = 8_190

val FloatingOverlayEnter: EnterTransition =
    fadeIn(tween(FloatingOverlayEnterFadeMs)) +
        scaleIn(tween(FloatingOverlayEnterScaleMs), initialScale = 0.82f)

val FloatingOverlayExit: ExitTransition =
    fadeOut(tween(FloatingOverlayExitFadeMs)) +
        scaleOut(tween(FloatingOverlayExitScaleMs), targetScale = 0.86f)

/** 独立浮动条在父布局中的停靠位置，决定收缩时的贴边方式与轻滑方向。 */
enum class FloatingBarPlacement {
    /** 贴在下方兄弟元素（如输入栏）之上：高度向下方收缩，内容贴底向兄弟元素后方轻滑退场。 */
    AboveBottom,

    /** 位于页面底栏最底端（如 `Scaffold.bottomBar`）：随宿主底栏一起向屏幕底边下沉轻滑退场。 */
    AtBottom,

    /** 贴在顶部边缘：高度向上方收缩，内容向上方轻滑退场。 */
    AtTop,
}

/**
 * 不改变同级排版的浮动元素显隐容器（如回到底部按钮、浏览器底栏、悬浮结果卡、状态胶囊）。 直接将扩边修饰符挂在 [AnimatedVisibility] 上，隐藏稳态完全卸载，不残留外层布局节点。
 */
@Composable
fun FloatingOverlayVisibility(
    visible: Boolean,
    modifier: Modifier = Modifier,
    enter: EnterTransition = FloatingOverlayEnter,
    exit: ExitTransition = FloatingOverlayExit,
    shadowBleed: PaddingValues = FloatingShadowBleedPadding,
    label: String = "floating-overlay",
    content: @Composable AnimatedVisibilityScope.() -> Unit,
) {
    AnimatedVisibility(
        visible = visible,
        modifier = modifier.expandForShadowBleed(shadowBleed),
        enter = enter,
        exit = exit,
        label = label,
    ) {
        FloatingOverlayContent(shadowBleed, content)
    }
}

/** 供需要外部驱动并观察收尾的浮层（[MutableTransitionState]）复用的 [FloatingOverlayVisibility] 重载。 */
@Composable
fun FloatingOverlayVisibility(
    visibleState: MutableTransitionState<Boolean>,
    modifier: Modifier = Modifier,
    enter: EnterTransition = FloatingOverlayEnter,
    exit: ExitTransition = FloatingOverlayExit,
    shadowBleed: PaddingValues = FloatingShadowBleedPadding,
    label: String = "floating-overlay",
    content: @Composable AnimatedVisibilityScope.() -> Unit,
) {
    AnimatedVisibility(
        visibleState = visibleState,
        modifier = modifier.expandForShadowBleed(shadowBleed),
        enter = enter,
        exit = exit,
        label = label,
    ) {
        FloatingOverlayContent(shadowBleed, content)
    }
}

@Composable
private fun AnimatedVisibilityScope.FloatingOverlayContent(
    shadowBleed: PaddingValues,
    content: @Composable AnimatedVisibilityScope.() -> Unit,
) {
    Box(Modifier.padding(shadowBleed)) { content() }
}

/**
 * 需要撑开或让出垂直空间的独立浮动条显隐容器（如输入栏上方状态条、底部保存条、助理建议行）。
 *
 * - 过渡期间：布局占位高度在 `0` 与内容实高之间平滑插值，绘制层始终维持内容完整高度加 [shadowBleed] 余量，
 *   以刚体轻滑、微缩与淡变进退，不裁切文字、圆角与阴影；中途反转可见性会从当前进度平滑折返；
 * - 静止可见态：跳过扩边与 `graphicsLayer`，保持同结构 `Box` 不丢失子状态；
 * - 隐藏稳态：直接退出组合，零占位与零测量开销。
 */
@Composable
fun FloatingBarVisibility(
    visible: Boolean,
    modifier: Modifier = Modifier,
    placement: FloatingBarPlacement = FloatingBarPlacement.AboveBottom,
    animateEnter: Boolean = true,
    shadowBleed: PaddingValues = FloatingShadowBleedPadding,
    label: String = "floating-bar",
    content: @Composable () -> Unit,
) {
    var mounted by remember { mutableStateOf(visible) }
    var initialVisible by remember { mutableStateOf(visible) }
    if (visible && !mounted) {
        initialVisible = !animateEnter
        mounted = true
    }
    if (!mounted) return

    val transitionState = remember { MutableTransitionState(initialVisible) }
    transitionState.targetState = visible
    val transition = rememberTransition(transitionState, label = label)
    val running = transition.currentState != transition.targetState || transition.isRunning
    if (!visible && !transition.currentState && !running) {
        SideEffect { mounted = false }
        return
    }

    val progress = transition.animateBarProgress("$label-progress")
    val fade = transition.animateBarFade("$label-alpha")
    val slideDown = placement != FloatingBarPlacement.AtTop
    val pinBottom = placement == FloatingBarPlacement.AboveBottom
    val pivotY = if (slideDown) 0.75f else 0.25f

    val outerModifier =
        if (running) {
            modifier.floatingBarLayout(shadowBleed, pinBottom) { progress.value }
        } else {
            modifier
        }
    val innerModifier =
        if (running) {
            Modifier.graphicsLayer {
                    val p = progress.value
                    val slide = FloatingBarSlideDistance.toPx() * (1f - p)
                    val scale = FloatingBarRestScale + (1f - FloatingBarRestScale) * p
                    alpha = fade.value
                    scaleX = scale
                    scaleY = scale
                    translationY = if (slideDown) slide else -slide
                    transformOrigin = TransformOrigin(0.5f, pivotY)
                }
                .padding(shadowBleed)
        } else {
            Modifier
        }

    Box(modifier = outerModifier) { Box(modifier = innerModifier) { content() } }
}

@Composable
private fun Transition<Boolean>.animateBarProgress(label: String): State<Float> =
    animateFloat(
        transitionSpec = {
            if (targetState) tween(FloatingBarEnterMs, easing = FastOutSlowInEasing)
            else tween(FloatingBarExitMs, easing = FastOutSlowInEasing)
        },
        label = label,
    ) { shown ->
        if (shown) 1f else 0f
    }

@Composable
private fun Transition<Boolean>.animateBarFade(label: String): State<Float> =
    animateFloat(
        transitionSpec = { foldFadeSpec(targetState) },
        label = label,
    ) { shown ->
        if (shown) 1f else 0f
    }

private fun Modifier.floatingBarLayout(
    bleed: PaddingValues,
    pinBottom: Boolean,
    progress: () -> Float,
): Modifier = layout { measurable, constraints ->
    val start = bleed.calculateStartPadding(layoutDirection).roundToPx()
    val end = bleed.calculateEndPadding(layoutDirection).roundToPx()
    val top = bleed.calculateTopPadding().roundToPx()
    val bottom = bleed.calculateBottomPadding().roundToPx()
    val hExtra = start + end
    val vExtra = top + bottom
    val placeable = measurable.measure(constraints.expandForBleed(hExtra, vExtra))
    val contentWidth = (placeable.width - hExtra).coerceAtLeast(0)
    val contentHeight = (placeable.height - vExtra).coerceAtLeast(0)
    val layoutHeight = (contentHeight * progress()).roundToInt().coerceAtLeast(0)
    val placeY = if (pinBottom) layoutHeight - contentHeight - top else -top
    layout(contentWidth, layoutHeight) { placeable.placeRelative(-start, placeY) }
}

private fun Modifier.expandForShadowBleed(bleed: PaddingValues): Modifier =
    if (bleed.isZero()) this
    else
        layout { measurable, constraints ->
            val start = bleed.calculateStartPadding(layoutDirection).roundToPx()
            val end = bleed.calculateEndPadding(layoutDirection).roundToPx()
            val top = bleed.calculateTopPadding().roundToPx()
            val bottom = bleed.calculateBottomPadding().roundToPx()
            val hExtra = start + end
            val vExtra = top + bottom
            val placeable = measurable.measure(constraints.expandForBleed(hExtra, vExtra))
            if (placeable.width == 0 && placeable.height == 0) {
                layout(0, 0) {}
            } else {
                val width = (placeable.width - hExtra).coerceAtLeast(0)
                val height = (placeable.height - vExtra).coerceAtLeast(0)
                layout(width, height) { placeable.placeRelative(-start, -top) }
            }
        }

private fun PaddingValues.isZero(): Boolean =
    calculateTopPadding() == 0.dp &&
        calculateBottomPadding() == 0.dp &&
        calculateStartPadding(LayoutDirection.Ltr) == 0.dp &&
        calculateEndPadding(LayoutDirection.Ltr) == 0.dp

internal fun Constraints.expandForBleed(horizontalExtra: Int, verticalExtra: Int): Constraints {
    val widthCap = maxBoundForOtherAxis(maxHeight)
    val newMaxW =
        if (hasBoundedWidth) {
            (maxWidth.toLong() + horizontalExtra).coerceAtMost(widthCap.toLong()).toInt()
        } else {
            Constraints.Infinity
        }
    val heightCap = maxBoundForOtherAxis(newMaxW)
    val newMaxH =
        if (hasBoundedHeight) {
            (maxHeight.toLong() + verticalExtra).coerceAtMost(heightCap.toLong()).toInt()
        } else {
            Constraints.Infinity
        }
    val minWCap = if (newMaxW == Constraints.Infinity) maxBoundForOtherAxis(newMaxH) else newMaxW
    val newMinW =
        if (minWidth > 0) {
            (minWidth.toLong() + horizontalExtra).coerceAtMost(minWCap.toLong()).toInt()
        } else {
            0
        }
    val minHCap = if (newMaxH == Constraints.Infinity) maxBoundForOtherAxis(newMaxW) else newMaxH
    val newMinH =
        if (minHeight > 0) {
            (minHeight.toLong() + verticalExtra).coerceAtMost(minHCap.toLong()).toInt()
        } else {
            0
        }
    return Constraints(
        minWidth = newMinW,
        maxWidth = newMaxW,
        minHeight = newMinH,
        maxHeight = newMaxH,
    )
}

private fun maxBoundForOtherAxis(otherMax: Int): Int =
    when {
        otherMax == Constraints.Infinity || otherMax <= ConstraintsMax13 -> ConstraintsMax18
        otherMax <= ConstraintsMax15 -> ConstraintsMax16
        otherMax <= ConstraintsMax16 -> ConstraintsMax15
        else -> ConstraintsMax13
    }
