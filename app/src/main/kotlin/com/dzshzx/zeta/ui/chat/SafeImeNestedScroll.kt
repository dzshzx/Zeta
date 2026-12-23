package com.dzshzx.zeta.ui.chat

import android.graphics.Insets
import android.os.CancellationSignal
import android.view.View
import android.view.WindowInsets as AndroidWindowInsets
import android.view.WindowInsetsAnimationControlListener
import android.view.WindowInsetsAnimationController
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.AnimationSpec
import androidx.compose.animation.core.DecayAnimationSpec
import androidx.compose.animation.core.calculateTargetValue
import androidx.compose.animation.core.exponentialDecay
import androidx.compose.animation.splineBasedDecay
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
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

internal class AndroidImeInsetController(private val raw: WindowInsetsAnimationController) :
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
        val hidden = raw.hiddenStateInsets.bottom
        val shown = raw.shownStateInsets.bottom
        val fraction =
            if (shown > hidden) {
                ((bottom - hidden).toFloat() / (shown - hidden)).coerceIn(0f, 1f)
            } else {
                0f
            }
        raw.setInsetsAndAlpha(Insets.of(cur.left, cur.top, cur.right, bottom), 1f, fraction)
    }

    override fun finish(shown: Boolean) {
        if (raw.isReady) raw.finish(shown)
    }
}

internal class AndroidImeAnimationHost(private val view: View) : ImeAnimationHost {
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

private const val PullOverscrollConsumeRatio = 0.88f
private const val BottomFlingConsumeRatio = 0.70f

/**
 * 常驻单连接 1:1 软键盘嵌套滚动控制器（Telegram / iOS 手感）：
 * - 规避 Compose `1.13.0` 上游 `WindowInsetsNestedScrollConnection` 的二次 `resume` 崩溃（每次请求独立
 *   `CancellationSignal` + 递增 `requestToken` + 原子清空 `continuation` + 取消回调清理）；
 * - 永不动态拆装 Modifier，彻底消除 `ImeDismissScrollGate` 造成的首划漏滚窜屏与半途抢占弹回；
 * - 等 `onReady` 期间累计 `pendingDeltaBottom` 并在就绪首帧立即补齐，消除初始空拉卡顿；
 * - 控盘期间在 `onPreScroll` 支持下拉与中途反推回升双向 1:1 跟手，过界帧仅消费键盘实际吃掉的像素把余量无缝交棒列表；
 * - 松手缓速落位采用临界阻尼 [ZetaMotion.EffectsStandard]（`damping = 1.0f`，严格零过冲无弹跳），并全量吸收 键盘呼出期向上过滚与向上惯性防止
 *   HyperOS 底部 `EdgeEffect` 回弹；
 * - 若系统在未聚焦态拒绝 `controlWindowInsetsAnimation`（`onCancelled(null)`），自动平滑降级到 `onFallbackOpen()`。
 */
internal class SafeImeNestedScrollConnection(
    private val host: ImeAnimationHost,
    private val density: Density,
    private val pullUpActivatePx: Float = 0f,
    private val fallbackOpenPx: Float = 0f,
    private val settleSpec: AnimationSpec<Float> = ZetaMotion.EffectsStandard,
    private val onOpeningStart: (() -> Unit)? = null,
    private val onShownCommitted: (() -> Unit)? = null,
    private val onDismissCommitted: (() -> Unit)? = null,
    private val onFallbackOpen: (() -> Boolean)? = null,
) : NestedScrollConnection {
    var enabled: Boolean = true

    private var animationController: ImeInsetController? = null
    private var isControllerRequested: Boolean = false
    private var activeCancellation: ImeControlCancellation? = null
    private var requestToken: Int = 0
    private var partialConsumption: Float = 0f
    private var pendingDeltaBottom: Float = 0f
    private var requestingFromHidden: Boolean = false
    private var pullUpTravel: Float = 0f
    private var controlRejectedWhileHidden: Boolean = false
    private var fallbackOpenedInGesture: Boolean = false
    private var animationJob: Job? = null
    private var continuation: CancellableContinuation<ImeInsetController?>? = null
    private var disposed: Boolean = false

    internal val hasActiveController: Boolean
        get() = animationController?.isReady == true || isControllerRequested

    internal val isSettling: Boolean
        get() = animationJob?.isActive == true

    fun resetGesture() {
        pullUpTravel = 0f
        controlRejectedWhileHidden = false
        fallbackOpenedInGesture = false
        pendingDeltaBottom = 0f
        partialConsumption = 0f
    }

    fun cancelActiveControl() {
        requestToken++
        isControllerRequested = false
        requestingFromHidden = false
        val cancellation = activeCancellation
        activeCancellation = null
        cancellation?.cancel()
        resumeContinuation(null)
        cancelAnimationJob()
        val controller = animationController
        animationController = null
        if (controller != null && controller.isReady) {
            val shown =
                controller.shownBottom > controller.hiddenBottom &&
                    (controller.currentBottom - controller.hiddenBottom) * 2 >
                        (controller.shownBottom - controller.hiddenBottom)
            controller.finish(shown)
        }
        resetGesture()
    }

    override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
        if (disposed || !enabled || source != NestedScrollSource.UserInput || available.y == 0f) {
            return Offset.Zero
        }
        val controller = activeReadyController()
        if (available.y > 0f) {
            // 手指下拉：收起键盘。只要键盘可见或已拿控，就立即 1:1 跟手下拖。
            cancelAnimationJob()
            pullUpTravel = 0f
            if (controller != null) {
                val consumedY = applyControllerDelta(controller, available.y)
                return if (consumedY != 0f) Offset(0f, consumedY) else Offset.Zero
            }
            if (isControllerRequested) {
                pendingDeltaBottom += -available.y
                return Offset(0f, available.y)
            }
            if (!host.isImeVisible()) return Offset.Zero
            pendingDeltaBottom = -available.y
            partialConsumption = 0f
            requestAnimationController(openingFromHidden = false)
            return Offset(0f, available.y)
        }
        // 手指上推（available.y < 0）：若键盘正停在半空（hidden < current < shown），直接反推 1:1 升回。
        if (controller != null) {
            val current = controller.currentBottom
            if (current > controller.hiddenBottom && current < controller.shownBottom) {
                cancelAnimationJob()
                onOpeningStart?.invoke()
                val consumedY = applyControllerDelta(controller, available.y)
                return if (consumedY != 0f) Offset(0f, consumedY) else Offset.Zero
            }
            return Offset.Zero
        }
        if (isControllerRequested) {
            cancelAnimationJob()
            pendingDeltaBottom += -available.y
            return Offset(0f, available.y)
        }
        return Offset.Zero
    }

    override fun onPostScroll(
        consumed: Offset,
        available: Offset,
        source: NestedScrollSource,
    ): Offset {
        if (disposed || !enabled || source != NestedScrollSource.UserInput || available.y >= 0f) {
            return Offset.Zero
        }
        if (fallbackOpenedInGesture) {
            return Offset(0f, available.y)
        }
        val controller = activeReadyController()
        if (controller != null) {
            cancelAnimationJob()
            if (controller.currentBottom == controller.hiddenBottom) {
                onOpeningStart?.invoke()
            }
            applyControllerDelta(controller, available.y)
            // 无论是否已顶到 shownBottom，底端向上过滚均由本连接吃掉，防止撞进 HyperOS EdgeEffect 弹跳。
            return Offset(0f, available.y)
        }
        if (isControllerRequested) {
            cancelAnimationJob()
            pendingDeltaBottom += -available.y
            return Offset(0f, available.y)
        }
        if (host.isImeVisible()) return Offset.Zero
        if (consumed.y < 0f) {
            pullUpTravel = 0f
            return Offset(0f, available.y * PullOverscrollConsumeRatio)
        }
        pullUpTravel = (pullUpTravel - available.y).coerceAtLeast(0f)
        if (controlRejectedWhileHidden) {
            val threshold = fallbackOpenPx.coerceAtLeast(pullUpActivatePx)
            if (pullUpTravel >= threshold && onFallbackOpen != null) {
                fallbackOpenedInGesture = onFallbackOpen.invoke()
                if (fallbackOpenedInGesture) return Offset(0f, available.y)
            }
            return Offset(0f, available.y * PullOverscrollConsumeRatio)
        }
        if (pullUpTravel >= pullUpActivatePx) {
            onOpeningStart?.invoke()
            pendingDeltaBottom = (pullUpTravel - pullUpActivatePx).coerceAtLeast(-available.y)
            partialConsumption = 0f
            requestAnimationController(openingFromHidden = true)
            return Offset(0f, available.y)
        }
        return Offset(0f, available.y * PullOverscrollConsumeRatio)
    }

    override suspend fun onPreFling(available: Velocity): Velocity {
        if (disposed || !enabled) {
            resetGesture()
            return Velocity.Zero
        }
        if (fallbackOpenedInGesture) {
            val consumeUp = available.y < 0f
            resetGesture()
            return if (consumeUp) Velocity(0f, available.y) else Velocity.Zero
        }
        if (!hasActiveController) {
            if (
                controlRejectedWhileHidden &&
                    (pullUpTravel >= fallbackOpenPx.coerceAtLeast(pullUpActivatePx) ||
                        available.y < -1200f)
            ) {
                val opened = onFallbackOpen?.invoke() == true
                resetGesture()
                return if (opened && available.y < 0f) Velocity(0f, available.y) else Velocity.Zero
            }
            resetGesture()
            return Velocity.Zero
        }
        return settleActiveController(available)
    }

    override suspend fun onPostFling(consumed: Velocity, available: Velocity): Velocity {
        if (disposed || !enabled) {
            resetGesture()
            return Velocity.Zero
        }
        if (hasActiveController) {
            return settleActiveController(available)
        }
        val wasFallback = fallbackOpenedInGesture
        resetGesture()
        if (available.y >= 0f) return Velocity.Zero
        if (wasFallback) return Velocity(0f, available.y)
        return Velocity(0f, available.y * BottomFlingConsumeRatio)
    }

    /** 兜底防悬空：所有手指离屏且下一帧仍无活跃惯性/落位动画时（例如用户轻点接住半空动画但未触发拖动或 fling）， 自动以临界阻尼将半空控制器平稳落位，杜绝键盘或底栏卡死在半屏。 */
    suspend fun settleIfOrphaned() {
        if (disposed || !enabled || isSettling || !hasActiveController) return
        settleActiveController(Velocity.Zero)
    }

    private suspend fun settleActiveController(available: Velocity): Velocity {
        cancelAnimationJob()
        partialConsumption = 0f
        val controller =
            getAnimationController()
                ?: run {
                    // 若系统在隐藏态拒绝了控盘（onCancelled(null)），在抬手时若上拉位移/速度足够则兜底呼出。
                    if (
                        controlRejectedWhileHidden &&
                            (pullUpTravel >= fallbackOpenPx.coerceAtLeast(pullUpActivatePx) ||
                                available.y < -1200f)
                    ) {
                        val opened = onFallbackOpen?.invoke() == true
                        resetGesture()
                        return if (opened && available.y < 0f) Velocity(0f, available.y)
                        else Velocity.Zero
                    }
                    resetGesture()
                    return Velocity.Zero
                }
        if (!controller.isReady || disposed) {
            if (animationController === controller) animationController = null
            resetGesture()
            return Velocity.Zero
        }
        val hidden = controller.hiddenBottom
        val shown = controller.shownBottom
        val current = controller.currentBottom
        if (shown <= hidden) {
            finishController(controller, shown = host.isImeVisible())
            resetGesture()
            return Velocity.Zero
        }
        val flingAmount = -available.y
        if (current <= hidden && flingAmount <= 0f) {
            finishController(controller, shown = false)
            onDismissCommitted?.invoke()
            resetGesture()
            // 键盘已完全滑到 0 且继续下拉惯性：完整放行速度交给列表继续平滑滚进历史。
            return Velocity.Zero
        }
        if (current >= shown && flingAmount >= 0f) {
            finishController(controller, shown = true)
            onShownCommitted?.invoke()
            resetGesture()
            // 键盘已完全升满：吸收残留向上速度，防止撞进 HyperOS EdgeEffect 弹跳。
            return if (available.y < 0f) Velocity(0f, available.y) else Velocity.Zero
        }
        val decay = imeDecaySpec(density)
        val rawEnd = current + decay.calculateTargetValue(0f, flingAmount)
        val endPosition = if (rawEnd.isFinite()) rawEnd else current.toFloat()
        val targetShown = (endPosition - hidden) / (shown - hidden) > 0.5f
        val target = if (targetShown) shown else hidden
        val hitsBoundary =
            (targetShown && endPosition > shown) || (!targetShown && endPosition < hidden)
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
                            notifyCommitted(targetShown)
                            cancelAnimationJob()
                        }
                    }
                    if (animationController === controller) {
                        controller.setBottom(target)
                        finishController(controller, shown = targetShown)
                        notifyCommitted(targetShown)
                    }
                }
            }
            if (animationController == null) {
                resetGesture()
            }
            if (targetShown) {
                // 向展开方向触顶时吸收全部向上速度，严禁把余速甩进底部回弹。
                return Velocity(0f, available.y)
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
                    notifyCommitted(targetShown)
                }
            }
        }
        if (animationController == null) {
            resetGesture()
        }
        return Velocity(0f, available.y)
    }

    private fun notifyCommitted(shown: Boolean) {
        if (shown) {
            onShownCommitted?.invoke()
        } else {
            onDismissCommitted?.invoke()
        }
    }

    private fun applyControllerDelta(controller: ImeInsetController, availableY: Float): Float {
        val hidden = controller.hiddenBottom
        val shown = controller.shownBottom
        val current = controller.currentBottom
        if (shown <= hidden || availableY == 0f) return 0f
        val deltaBottom = -availableY
        if (deltaBottom < 0f && current <= hidden) {
            partialConsumption = 0f
            return 0f
        }
        if (deltaBottom > 0f && current >= shown) {
            partialConsumption = 0f
            return 0f
        }
        val desired = current + deltaBottom + partialConsumption
        val rounded = desired.roundToInt()
        val next = rounded.coerceIn(hidden, shown)
        val hitLimit =
            (deltaBottom < 0f && rounded <= hidden) || (deltaBottom > 0f && rounded >= shown)
        partialConsumption = if (hitLimit) 0f else desired - rounded
        if (next != current) {
            controller.setBottom(next)
        }
        return if (hitLimit) {
            val consumedY = -(next - current).toFloat()
            if (availableY > 0f) consumedY.coerceIn(0f, availableY)
            else consumedY.coerceIn(availableY, 0f)
        } else {
            availableY
        }
    }

    private fun activeReadyController(): ImeInsetController? {
        val controller = animationController ?: return null
        if (!controller.isReady) {
            animationController = null
            return null
        }
        return controller
    }

    private suspend fun getAnimationController(): ImeInsetController? {
        activeReadyController()?.let {
            return it
        }
        if (disposed || !isControllerRequested) return null
        return suspendCancellableCoroutine { cont ->
            resumeContinuation(null)
            continuation = cont
            cont.invokeOnCancellation {
                if (continuation === cont) {
                    continuation = null
                }
            }
        }
    }

    private fun requestAnimationController(openingFromHidden: Boolean) {
        if (disposed || isControllerRequested) return
        isControllerRequested = true
        requestingFromHidden = openingFromHidden
        val token = ++requestToken
        val cancellation =
            host.requestControl(
                onReady = { controller -> onControllerReady(token, controller) },
                onFinished = { controller ->
                    onControllerEnded(token, controller, cancelled = false)
                },
                onCancelled = { controller ->
                    onControllerEnded(token, controller, cancelled = true)
                },
            )
        if (!disposed && token == requestToken && isControllerRequested) {
            activeCancellation = cancellation
        }
    }

    private fun onControllerReady(token: Int, controller: ImeInsetController) {
        if (disposed || token != requestToken) {
            if (controller.isReady) {
                controller.finish(controller.currentBottom != controller.hiddenBottom)
            }
            if (token == requestToken) {
                isControllerRequested = false
                requestingFromHidden = false
                activeCancellation = null
                pendingDeltaBottom = 0f
                resumeContinuation(null)
            }
            return
        }
        isControllerRequested = false
        requestingFromHidden = false
        animationController = controller
        val pending = pendingDeltaBottom
        pendingDeltaBottom = 0f
        if (pending != 0f && controller.shownBottom > controller.hiddenBottom) {
            val desired = controller.currentBottom + pending
            val rounded = desired.roundToInt()
            val next = rounded.coerceIn(controller.hiddenBottom, controller.shownBottom)
            partialConsumption =
                if (rounded in controller.hiddenBottom..controller.shownBottom) desired - rounded
                else 0f
            if (next != controller.currentBottom) {
                controller.setBottom(next)
            }
        }
        resumeContinuation(controller)
    }

    private fun onControllerEnded(
        token: Int,
        controller: ImeInsetController?,
        cancelled: Boolean,
    ) {
        if (token != requestToken && controller !== animationController) return
        val rejectedBeforeReady = cancelled && animationController == null && requestingFromHidden
        val active = animationController
        if (active != null && active.isReady) {
            active.finish(host.isImeVisible())
        }
        animationController = null
        activeCancellation = null
        isControllerRequested = false
        requestingFromHidden = false
        pendingDeltaBottom = 0f
        if (rejectedBeforeReady) {
            controlRejectedWhileHidden = true
        }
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
        requestingFromHidden = false
        pendingDeltaBottom = 0f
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
        requestingFromHidden = false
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
        resetGesture()
    }
}

private fun imeDecaySpec(density: Density): DecayAnimationSpec<Float> {
    val spline = splineBasedDecay<Float>(density)
    return if (spline.calculateTargetValue(0f, 1000f).isFinite()) {
        spline
    } else {
        exponentialDecay(frictionMultiplier = 1.8f)
    }
}
