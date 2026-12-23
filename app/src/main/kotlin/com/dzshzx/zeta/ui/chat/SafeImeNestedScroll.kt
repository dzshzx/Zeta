package com.dzshzx.zeta.ui.chat

import android.graphics.Insets
import android.os.CancellationSignal
import android.view.View
import android.view.WindowInsets as AndroidWindowInsets
import android.view.WindowInsetsAnimationControlListener
import android.view.WindowInsetsAnimationController
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.AnimationSpec
import androidx.compose.animation.core.calculateTargetValue
import androidx.compose.animation.splineBasedDecay
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Velocity
import com.dzshzx.zeta.ui.components.ZetaMotion
import kotlin.coroutines.cancellation.CancellationException
import kotlin.math.roundToInt
import kotlinx.coroutines.CancellableContinuation
import kotlinx.coroutines.Job
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine

/**
 * 规避 Jetpack Compose `1.13.0` 上游 `WindowInsetsNestedScrollConnection` 的两处崩溃缺陷：
 * 1. `dispose()` 调用 `continuation.resume(null)` 后未把 `continuation` 置空且未取消 `CancellationSignal`，
 *    导致下一帧 `ViewRootInsetsControllerHost.onPreDraw` 回调 `onReady()` 时二次 `resume` 抛出
 *    `IllegalStateException: Already resumed, but proposed with update InsetsAnimationControlImpl`；
 * 2. `getAnimationController()` 协程被取消时未清理 `continuation`，且复用单个永不重置的 `CancellationSignal`。
 */
@Composable
internal fun Modifier.safeImeNestedScroll(): Modifier {
    val view = LocalView.current
    val density = LocalDensity.current
    val connection =
        remember(view, density) {
            SafeImeNestedScrollConnection(
                host = AndroidImeAnimationHost(view),
                density = density,
            )
        }
    DisposableEffect(connection) { onDispose { connection.dispose() } }
    return nestedScroll(connection)
}

internal fun interface ImeControlCancellation {
    fun cancel()
}

internal interface ImeInsetController {
    val hiddenBottom: Int
    val shownBottom: Int
    val currentBottom: Int
    val isReady: Boolean

    fun setBottom(bottom: Int)

    fun finish(shown: Boolean)
}

internal interface ImeAnimationHost {
    fun isImeVisible(): Boolean

    fun requestControl(
        onReady: (ImeInsetController) -> Unit,
        onFinished: (ImeInsetController) -> Unit,
        onCancelled: (ImeInsetController?) -> Unit,
    ): ImeControlCancellation
}

private class AndroidImeInsetController(private val raw: WindowInsetsAnimationController) :
    ImeInsetController {
    override val hiddenBottom: Int
        get() = raw.hiddenStateInsets.bottom

    override val shownBottom: Int
        get() = raw.shownStateInsets.bottom

    override val currentBottom: Int
        get() = raw.currentInsets.bottom

    override val isReady: Boolean
        get() = raw.isReady

    override fun setBottom(bottom: Int) {
        if (!raw.isReady) return
        val cur = raw.currentInsets
        raw.setInsetsAndAlpha(Insets.of(cur.left, cur.top, cur.right, bottom), 1f, 0f)
    }

    override fun finish(shown: Boolean) {
        if (raw.isReady) raw.finish(shown)
    }
}

private class AndroidImeAnimationHost(private val view: View) : ImeAnimationHost {
    override fun isImeVisible(): Boolean =
        view.rootWindowInsets?.isVisible(AndroidWindowInsets.Type.ime()) == true

    override fun requestControl(
        onReady: (ImeInsetController) -> Unit,
        onFinished: (ImeInsetController) -> Unit,
        onCancelled: (ImeInsetController?) -> Unit,
    ): ImeControlCancellation {
        val insetsController = view.windowInsetsController
        if (insetsController == null) {
            onCancelled(null)
            return ImeControlCancellation {}
        }
        val signal = CancellationSignal()
        var wrapped: AndroidImeInsetController? = null
        val listener =
            object : WindowInsetsAnimationControlListener {
                override fun onReady(controller: WindowInsetsAnimationController, types: Int) {
                    val c = AndroidImeInsetController(controller)
                    wrapped = c
                    onReady(c)
                }

                override fun onFinished(controller: WindowInsetsAnimationController) {
                    onFinished(wrapped ?: AndroidImeInsetController(controller))
                }

                override fun onCancelled(controller: WindowInsetsAnimationController?) {
                    onCancelled(wrapped ?: controller?.let(::AndroidImeInsetController))
                }
            }
        insetsController.controlWindowInsetsAnimation(
            AndroidWindowInsets.Type.ime(),
            -1L,
            null,
            signal,
            listener,
        )
        return ImeControlCancellation { signal.cancel() }
    }
}

internal class SafeImeNestedScrollConnection(
    private val host: ImeAnimationHost,
    private val density: Density,
    private val settleSpec: AnimationSpec<Float> = ZetaMotion.SpatialSnappy,
) : NestedScrollConnection {
    private var animationController: ImeInsetController? = null
    private var isControllerRequested: Boolean = false
    private var activeCancellation: ImeControlCancellation? = null
    private var requestToken: Int = 0
    private var partialConsumption: Float = 0f
    private var animationJob: Job? = null
    private var continuation: CancellableContinuation<ImeInsetController?>? = null
    private var disposed: Boolean = false

    override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
        if (disposed || available.y <= 0f) return Offset.Zero
        return scroll(available, -available.y)
    }

    override fun onPostScroll(
        consumed: Offset,
        available: Offset,
        source: NestedScrollSource,
    ): Offset {
        if (disposed || available.y >= 0f) return Offset.Zero
        return scroll(available, -available.y)
    }

    override suspend fun onPreFling(available: Velocity): Velocity {
        if (disposed) return Velocity.Zero
        val hideVelocity = -available.y.coerceAtLeast(0f)
        return fling(available, hideVelocity, towardShown = false)
    }

    override suspend fun onPostFling(consumed: Velocity, available: Velocity): Velocity {
        if (disposed) return Velocity.Zero
        val showVelocity = (-available.y).coerceAtLeast(0f)
        return fling(available, showVelocity, towardShown = true)
    }

    private fun scroll(available: Offset, deltaBottom: Float): Offset {
        cancelAnimationJob()
        val controller = animationController?.takeIf { it.isReady }
        if (controller == null && animationController != null) {
            animationController = null
        }
        if (
            deltaBottom == 0f || (host.isImeVisible() == (deltaBottom > 0f) && controller == null)
        ) {
            return Offset.Zero
        }
        if (controller == null) {
            partialConsumption = 0f
            requestAnimationController()
            return Offset(0f, available.y)
        }
        val hidden = controller.hiddenBottom
        val shown = controller.shownBottom
        val current = controller.currentBottom
        val target = if (deltaBottom > 0f) shown else hidden
        if (current == target || shown <= hidden) {
            partialConsumption = 0f
            return Offset.Zero
        }
        val desired = current + deltaBottom + partialConsumption
        val rounded = desired.roundToInt()
        val next = rounded.coerceIn(hidden, shown)
        partialConsumption = desired - rounded
        if (next != current) {
            controller.setBottom(next)
        }
        return Offset(0f, available.y)
    }

    private suspend fun fling(
        available: Velocity,
        flingAmount: Float,
        towardShown: Boolean,
    ): Velocity {
        cancelAnimationJob()
        partialConsumption = 0f
        if (animationController?.isReady == false) {
            animationController = null
        }
        if (
            (flingAmount == 0f && !towardShown) ||
                (animationController == null && host.isImeVisible() == towardShown)
        ) {
            return Velocity.Zero
        }
        val controller = getAnimationController() ?: return Velocity.Zero
        if (!controller.isReady || disposed) {
            if (animationController === controller) animationController = null
            return Velocity.Zero
        }
        val hidden = controller.hiddenBottom
        val shown = controller.shownBottom
        val current = controller.currentBottom
        if (shown <= hidden) {
            finishController(controller, shown = host.isImeVisible())
            return Velocity.Zero
        }
        if ((flingAmount <= 0f && current == hidden) || (flingAmount >= 0f && current == shown)) {
            finishController(controller, shown = current == shown)
            return Velocity.Zero
        }
        val decay = splineBasedDecay<Float>(density)
        val endPosition = current + decay.calculateTargetValue(0f, flingAmount)
        val targetShown = (endPosition - hidden) / (shown - hidden) > 0.5f
        val target = if (targetShown) shown else hidden
        val hitsBoundary = endPosition > shown || endPosition < hidden
        if (hitsBoundary) {
            var leftoverVelocity = 0f
            coroutineScope {
                animationJob = launch {
                    val anim = Animatable(current.toFloat())
                    anim.animateDecay(flingAmount, decay) {
                        if (!controller.isReady || disposed) {
                            cancelAnimationJob()
                            return@animateDecay
                        }
                        val next = value.roundToInt().coerceIn(hidden, shown)
                        controller.setBottom(next)
                        if ((targetShown && value >= shown) || (!targetShown && value <= hidden)) {
                            leftoverVelocity = velocity
                            controller.setBottom(target)
                            finishController(controller, shown = targetShown)
                            cancelAnimationJob()
                        }
                    }
                    if (animationController === controller) {
                        controller.setBottom(target)
                        finishController(controller, shown = targetShown)
                    }
                }
            }
            val consumedY =
                if (available.y >= 0f) (available.y + leftoverVelocity).coerceIn(0f, available.y)
                else (available.y + leftoverVelocity).coerceIn(available.y, 0f)
            return Velocity(0f, consumedY)
        }
        coroutineScope {
            animationJob = launch {
                val anim = Animatable(current.toFloat())
                anim.animateTo(
                    targetValue = target.toFloat(),
                    animationSpec = settleSpec,
                    initialVelocity = flingAmount,
                ) {
                    if (!controller.isReady || disposed) {
                        cancelAnimationJob()
                        return@animateTo
                    }
                    val next = value.roundToInt().coerceIn(hidden, shown)
                    controller.setBottom(next)
                }
                if (animationController === controller) {
                    controller.setBottom(target)
                    finishController(controller, shown = targetShown)
                }
            }
        }
        return Velocity(0f, available.y)
    }

    private suspend fun getAnimationController(): ImeInsetController? {
        animationController
            ?.takeIf { it.isReady }
            ?.let {
                return it
            }
        if (disposed) return null
        return suspendCancellableCoroutine { cont ->
            resumeContinuation(null)
            continuation = cont
            cont.invokeOnCancellation {
                if (continuation === cont) {
                    continuation = null
                }
            }
            requestAnimationController()
        }
    }

    private fun requestAnimationController() {
        if (disposed || isControllerRequested) return
        isControllerRequested = true
        val token = ++requestToken
        val cancellation =
            host.requestControl(
                onReady = { controller -> onControllerReady(token, controller) },
                onFinished = { controller -> onControllerEnded(token, controller) },
                onCancelled = { controller -> onControllerEnded(token, controller) },
            )
        if (!disposed && token == requestToken && isControllerRequested) {
            activeCancellation = cancellation
        }
    }

    private fun onControllerReady(token: Int, controller: ImeInsetController) {
        if (disposed || token != requestToken) {
            // 连接已卸载或已被新请求替代：安全结束迟到的控制器且绝不再 resume 已失效的 continuation。
            if (controller.isReady) {
                controller.finish(controller.currentBottom != controller.hiddenBottom)
            }
            if (token == requestToken) {
                isControllerRequested = false
                activeCancellation = null
                resumeContinuation(null)
            }
            return
        }
        isControllerRequested = false
        animationController = controller
        resumeContinuation(controller)
    }

    private fun onControllerEnded(token: Int, controller: ImeInsetController?) {
        if (token != requestToken && controller !== animationController) return
        val active = animationController
        if (active != null && active.isReady) {
            active.finish(host.isImeVisible())
        }
        animationController = null
        activeCancellation = null
        isControllerRequested = false
        resumeContinuation(null)
        cancelAnimationJob()
        partialConsumption = 0f
    }

    private fun finishController(controller: ImeInsetController, shown: Boolean) {
        if (animationController === controller) {
            animationController = null
        }
        activeCancellation = null
        isControllerRequested = false
        controller.finish(shown)
    }

    private fun resumeContinuation(value: ImeInsetController?) {
        val cont = continuation ?: return
        continuation = null
        if (cont.isActive) {
            cont.resume(value) { _, _, _ -> }
        }
    }

    private fun cancelAnimationJob() {
        val job = animationJob ?: return
        animationJob = null
        job.cancel(CancellationException("IME nested scroll animation cancelled"))
    }

    fun dispose() {
        disposed = true
        requestToken++
        isControllerRequested = false
        val cancellation = activeCancellation
        activeCancellation = null
        cancellation?.cancel()
        resumeContinuation(null)
        cancelAnimationJob()
        val controller = animationController
        animationController = null
        if (controller != null && controller.isReady) {
            controller.finish(controller.currentBottom != controller.hiddenBottom)
        }
        partialConsumption = 0f
    }
}
