package com.dzshzx.zeta.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.unit.IntOffset
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/**
 * 盖在下面那页上的一层整页：从右侧滑入，触摸不漏到下面那页。 [onBack] 不为空时，打开期间返回手势交给它并支持跟手预测性返回； 它先于页面内容注册，页面里再往下的一层先收到返回键。
 * 应用里一层层盖上去的页面（聊天页上的页面栈、设置的子页、页面里再往下的一层）都用它。
 */
@Composable
fun SlideInPage(
    visible: Boolean,
    onBack: (() -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val state = remember { MutableTransitionState(visible) }
    state.targetState = visible
    SlideInPage(state, onBack, content = content)
}

/**
 * 带值的 [SlideInPage]：[value] 不为空时打开，内容拿到这个值。关掉（[value] 变空）后退场动画期间仍用最后一个非空值画， 页面不会先变空再滑走。[value]
 * 从一个值直接换成另一个值时页面不重放动画，内容原地换成新值的。
 */
@Composable
fun <T : Any> SlideInPage(
    value: T?,
    onBack: (() -> Unit)? = null,
    content: @Composable (T) -> Unit,
) {
    val shown = rememberRetained(value)
    SlideInPage(visible = value != null, onBack = onBack) { shown?.let { content(it) } }
}

/**
 * 由 [state] 管显示和动画的 [SlideInPage]：要知道退场动画什么时候放完时用。
 *
 * 退场动画期间（目标是收起）页面还画着，但不再接受输入：触摸在最先的 Initial 阶段整个消费掉，页面里的焦点清掉； 页面内容从 [LocalPageLeaving] 读到真。 当提供
 * [onBack] 时，启用跟手预测性返回并通过 [onBackScrubChange] 通知宿主提前解除底层遮挡。
 */
@Composable
fun SlideInPage(
    state: MutableTransitionState<Boolean>,
    onBack: (() -> Unit)? = null,
    onBackScrubChange: ((Boolean) -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val exiting = !state.targetState && (state.currentState || !state.isIdle)
    val back = rememberPredictiveBackProgress()
    var gestureInProgress by remember { mutableStateOf(false) }
    var pendingResetJob by remember { mutableStateOf<Job?>(null) }
    val scope = rememberCoroutineScope()
    val latestOnBack by rememberUpdatedState(onBack)

    if (onBack != null) {
        PredictiveBackHandler(
            enabled = state.targetState,
            onProgress = { progress, _ ->
                pendingResetJob?.cancel()
                pendingResetJob = null
                gestureInProgress = true
                back.update(progress)
            },
            onCancel = {
                gestureInProgress = false
                pendingResetJob?.cancel()
                pendingResetJob = null
                back.settleToZero(ZetaMotion.SpatialStandard)
            },
            onBack = {
                gestureInProgress = false
                pendingResetJob?.cancel()
                pendingResetJob = null
                back.cancel()
                if (state.targetState) {
                    latestOnBack?.invoke()
                    // 若 onBack 未关闭页面（如弹出未保存确认框），下一帧柔和回弹归位；已退场则保持偏移续播退场。
                    pendingResetJob = scope.launch {
                        withFrameNanos {}
                        if (state.targetState && !gestureInProgress && back.progress > 0f) {
                            back.settleToZero(ZetaMotion.SpatialStandard)
                        }
                    }
                }
            },
        )
        BackHandler(enabled = exiting) {}
    }

    LaunchedEffect(state.targetState) {
        if (!state.targetState) {
            gestureInProgress = false
        } else if (!gestureInProgress && back.progress > 0f) {
            pendingResetJob?.cancel()
            pendingResetJob = null
            back.snapZero()
        }
    }
    val hiddenIdle = !state.targetState && !state.currentState && state.isIdle
    LaunchedEffect(hiddenIdle) {
        if (hiddenIdle && back.progress != 0f) {
            pendingResetJob?.cancel()
            pendingResetJob = null
            back.snapZero()
        }
    }

    val scrubbing by remember {
        derivedStateOf { gestureInProgress || back.progress > 0.001f }
    }
    val latestScrubChange by rememberUpdatedState(onBackScrubChange)
    LaunchedEffect(scrubbing) { latestScrubChange?.invoke(scrubbing) }
    DisposableEffect(Unit) { onDispose { latestScrubChange?.invoke(false) } }

    val leaving = !state.targetState || LocalPageLeaving.current
    AnimatedVisibility(visibleState = state, enter = PageEnter, exit = PageExit) {
        var focused by remember { mutableStateOf(false) }
        val focusManager = LocalFocusManager.current
        LaunchedEffect(leaving) { if (leaving && focused) focusManager.clearFocus(force = true) }
        Box(
            Modifier.fillMaxSize()
                .graphicsLayer {
                    val p = back.progress
                    if (p > 0f) {
                        translationX = size.width * BackScrubWidthFraction * p
                        alpha = 1f - BackScrubFadeFraction * p
                    }
                }
                .pointerInput(leaving) { if (leaving) swallowAll() }
                .onFocusChanged { focused = it.hasFocus },
        ) {
            CompositionLocalProvider(LocalPageLeaving provides leaving, content = content)
        }
    }
}

/**
 * 所在的 [SlideInPage] 正在退场：页面已经要关了，退场动画还在放。页面要在这段时间里保持关闭前那一刻的样子时读它（比如原对象刚被删掉、不该闪成新建页）。 不在
 * [SlideInPage] 里时为假。
 */
val LocalPageLeaving: ProvidableCompositionLocal<Boolean> = compositionLocalOf { false }

private suspend fun PointerInputScope.swallowAll(): Unit = awaitPointerEventScope {
    while (true) {
        awaitPointerEvent(PointerEventPass.Initial).changes.forEach { it.consume() }
    }
}

private const val BackScrubWidthFraction = 0.38f
private const val BackScrubFadeFraction = 0.12f

private val PageEnter: EnterTransition =
    slideInHorizontally(ZetaMotion.spatialStandard(IntOffset.VisibilityThreshold)) { it / 3 } +
        fadeIn(ZetaMotion.effectsStandard())
private val PageExit: ExitTransition =
    slideOutHorizontally(ZetaMotion.spatialStandardExit(IntOffset.VisibilityThreshold)) { it / 3 } +
        fadeOut(ZetaMotion.effectsStandard())
