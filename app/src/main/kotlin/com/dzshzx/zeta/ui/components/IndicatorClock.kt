package com.dzshzx.zeta.ui.components

import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.State
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.runtime.withFrameMillis
import androidx.compose.ui.Modifier
import androidx.compose.ui.MotionDurationScale
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.WallClock
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged

enum class IndicatorPace(val stepMs: Long) {
    Slow(100L),
    Fast(50L),
}

val LocalIndicatorsActive = compositionLocalOf { true }

@Stable
private class IndicatorClockScope {
    val slow = mutableLongStateOf(0L)
    val fast = mutableLongStateOf(0L)
    val nowMillis = mutableLongStateOf(WallClock.millis())
    var slowCount by mutableIntStateOf(0)
    var fastCount by mutableIntStateOf(0)
    var secondCount by mutableIntStateOf(0)
    private var pendingInitialNow: Long? = null

    val hasAnimation: Boolean
        get() = slowCount > 0 || fastCount > 0

    val hasSecond: Boolean
        get() = secondCount > 0

    val active: Boolean
        get() = hasAnimation || hasSecond

    val stepMs: Long
        get() = if (fastCount > 0) IndicatorPace.Fast.stepMs else IndicatorPace.Slow.stepMs

    fun subscribe(pace: IndicatorPace) {
        when (pace) {
            IndicatorPace.Slow -> slowCount += 1
            IndicatorPace.Fast -> fastCount += 1
        }
    }

    fun unsubscribe(pace: IndicatorPace) {
        when (pace) {
            IndicatorPace.Slow -> slowCount -= 1
            IndicatorPace.Fast -> fastCount -= 1
        }
    }

    fun readNow(): Long {
        val current = nowMillis.longValue
        if (Snapshot.withoutReadObservation { secondCount == 0 }) {
            return pendingInitialNow ?: WallClock.millis().also { pendingInitialNow = it }
        }
        return current
    }

    fun subscribeSecond() {
        if (secondCount == 0) {
            nowMillis.longValue = pendingInitialNow ?: WallClock.millis()
            pendingInitialNow = null
        }
        secondCount += 1
    }

    fun unsubscribeSecond() {
        secondCount -= 1
        if (secondCount == 0) pendingInitialNow = null
    }

    fun refreshNow() {
        nowMillis.longValue = WallClock.millis()
    }

    fun onTick(frameMs: Long) {
        fast.longValue = frameMs
        if (shouldUpdateSlowIndicator(frameMs, slow.longValue)) {
            slow.longValue = frameMs
            if (secondCount > 0) {
                val wallNow = WallClock.millis()
                if (shouldUpdateSecondClock(wallNow, nowMillis.longValue)) {
                    nowMillis.longValue = wallNow
                }
            }
        }
    }
}

private val LocalIndicatorClock = staticCompositionLocalOf<IndicatorClockScope?> { null }

private val InactiveIndicatorClock: State<Long> = mutableLongStateOf(0L)

internal fun nextSecondDelayMs(nowMs: Long): Long {
    val rem = nowMs.mod(1_000L)
    return if (rem == 0L) 1_000L else 1_000L - rem
}

internal fun shouldUpdateSecondClock(nowMs: Long, lastNowMs: Long): Boolean =
    nowMs < lastNowMs || nowMs / 1_000L != lastNowMs / 1_000L || nowMs - lastNowMs >= 1_000L

internal fun nextIndicatorDelayMs(
    frameMs: Long,
    stepMs: Long = IndicatorPace.Fast.stepMs,
): Long {
    val wait = stepMs - frameMs.mod(stepMs)
    return if (wait < stepMs / 2) wait + stepMs else wait
}

internal fun shouldUpdateSlowIndicator(frameMs: Long, lastSlowMs: Long): Boolean {
    val fastStep = IndicatorPace.Fast.stepMs
    val slot = (frameMs + fastStep / 2) / fastStep
    return slot % 2L == 0L ||
        frameMs < lastSlowMs ||
        frameMs - lastSlowMs >= IndicatorPace.Slow.stepMs
}

private enum class ClockMode {
    Idle,
    SecondOnly,
    Animation,
}

/**
 * 为当前窗口提供共享的 [rememberIndicatorClock] 与整秒墙钟；仅在有活跃订阅且界面可见时运行唯一一条低频帧循环。 当系统关闭动画（`MotionDurationScale
 * <= 0f`）时熔断 10/20 fps 动画帧循环，仅在存在整秒订阅时保留 1 fps 墙钟。
 */
@Composable
fun ProvideIndicatorClock(content: @Composable () -> Unit) {
    val scope = remember { IndicatorClockScope() }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(lifecycle, scope.active) {
        if (!scope.active) return@LaunchedEffect
        val motionScale = currentCoroutineContext()[MotionDurationScale]
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            if (scope.hasSecond) scope.refreshNow()
            snapshotFlow {
                val scale = motionScale?.scaleFactor ?: 1f
                val animEnabled = scope.hasAnimation && scale.isFinite() && scale > 0f
                when {
                    animEnabled -> ClockMode.Animation
                    scope.hasSecond -> ClockMode.SecondOnly
                    else -> ClockMode.Idle
                }
            }
                .distinctUntilChanged()
                .collectLatest { mode ->
                    when (mode) {
                        ClockMode.Animation ->
                            runIndicatorClockLoop(stepMs = { scope.stepMs }) { scope.onTick(it) }
                        ClockMode.SecondOnly -> {
                            scope.refreshNow()
                            runSecondClockLoop { scope.refreshNow() }
                        }
                        ClockMode.Idle -> Unit
                    }
                }
        }
    }
    CompositionLocalProvider(LocalIndicatorClock provides scope, content = content)
}

private suspend fun runSecondClockLoop(onTick: () -> Unit) {
    while (true) {
        delay(nextSecondDelayMs(WallClock.millis()))
        withFrameMillis { onTick() }
    }
}

private suspend fun runIndicatorClockLoop(stepMs: () -> Long, onTick: (Long) -> Unit) {
    var frame = withFrameMillis { it }
    while (true) {
        delay(nextIndicatorDelayMs(frame, stepMs()))
        withFrameMillis {
            frame = it
            onTick(it)
        }
    }
}

/**
 * 一直循环的提示动画（转圈、呼吸、闪烁的点）的时钟：当前的帧时间（毫秒）。
 * - 默认 [IndicatorPace.Slow] 为 10 fps（100 ms 一步），用于呼吸、跳点、慢速边缘流光；
 * - 绕圈小点（`LoadingSpinner`、`StatusMark`）传入 [IndicatorPace.Fast] 为 20 fps（50 ms 一步）。
 *
 * 同一窗口内无论多少提示始终共用唯一一条时钟协程：仅存在慢提示时按 100 ms 唤醒，出现快提示时按 50 ms 唤醒并在偶数格上同相更新慢提示，
 * 同屏的几处提示不管何时出现都同一相位，也不会错相叠加出更高帧率。
 *
 * 不用 `rememberInfiniteTransition`：它每一帧都要一次新画面，手机上是每秒 120 帧整窗重画。 值只在绘制阶段读（`graphicsLayer {}`、
 * `drawBehind`、`Canvas`），每走一步只重画、不重组。步子跟着 Compose 帧时钟走：界面停止、帧时钟暂停或 [LocalIndicatorsActive] 为 false
 * 时停下。
 */
@Composable
fun rememberIndicatorClock(pace: IndicatorPace = IndicatorPace.Slow): State<Long> {
    if (!LocalIndicatorsActive.current) return InactiveIndicatorClock
    val shared = LocalIndicatorClock.current
    if (shared != null) {
        DisposableEffect(shared, pace) {
            shared.subscribe(pace)
            onDispose { shared.unsubscribe(pace) }
        }
        return when (pace) {
            IndicatorPace.Slow -> shared.slow
            IndicatorPace.Fast -> shared.fast
        }
    }
    val now = remember { mutableLongStateOf(0L) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(pace, lifecycle) {
        val motionScale = currentCoroutineContext()[MotionDurationScale]
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            snapshotFlow {
                val scale = motionScale?.scaleFactor ?: 1f
                scale.isFinite() && scale > 0f
            }
                .distinctUntilChanged()
                .collectLatest { animEnabled ->
                    if (animEnabled) {
                        runIndicatorClockLoop(stepMs = { pace.stepMs }) { now.longValue = it }
                    }
                }
        }
    }
    return now
}

private class LongHolder(var value: Long)

@Composable
internal fun rememberSharedNow(): Long? {
    val shared = LocalIndicatorClock.current ?: return null
    val active = LocalIndicatorsActive.current
    val lastShown = remember(shared) { LongHolder(WallClock.millis()) }
    DisposableEffect(shared, active) {
        if (!active) return@DisposableEffect onDispose {}
        shared.subscribeSecond()
        onDispose { shared.unsubscribeSecond() }
    }
    if (active) {
        lastShown.value = shared.readNow()
    }
    return lastShown.value
}

/** 匀速转圈：[elapsed] 毫秒时转到的角度（0 到 360），每 [periodMs] 毫秒一圈。 */
fun turn(elapsed: Long, periodMs: Int): Float = (elapsed % periodMs) * 360f / periodMs

/**
 * 来回变的值：每 [halfMs] 毫秒从 [from] 缓动到 [to]，再同样缓动回来，同 `infiniteRepeatable(tween(halfMs),
 * RepeatMode.Reverse)`。 [delayMs] 把起点往后错开，几个点依次闪时用。
 */
fun pingPong(elapsed: Long, halfMs: Int, from: Float, to: Float, delayMs: Int = 0): Float {
    val c = (elapsed - delayMs).mod(2L * halfMs).toFloat() / halfMs
    val t = FastOutSlowInEasing.transform(if (c < 1f) c else 2f - c)
    return from + (to - from) * t
}

private const val SweepMs = 1_600

/**
 * 一行文字上自左向右扫过的高光 [highlight]，表示这件事正在进行；只给单行文字用，离屏层就这一行大。同屏几行同相位，跟慢速共用时钟（10 fps）走，不把整窗时钟拉高到 20 fps。
 */
@Composable
fun Modifier.sweeping(active: Boolean, highlight: Color): Modifier {
    if (!active) return this
    val clock = rememberIndicatorClock(IndicatorPace.Slow)
    return graphicsLayer { compositingStrategy = CompositingStrategy.Offscreen }
        .drawWithContent {
            drawContent()
            val half = maxOf(size.width * 0.3f, 64.dp.toPx())
            val progress = (clock.value % SweepMs) / SweepMs.toFloat()
            val center = -half + (size.width + 2 * half) * progress
            drawRect(
                Brush.horizontalGradient(
                    0f to Color.Transparent,
                    0.5f to highlight,
                    1f to Color.Transparent,
                    startX = center - half,
                    endX = center + half,
                ),
                blendMode = BlendMode.SrcAtop,
            )
        }
}

/**
 * 缓慢呼吸淡入淡出修饰符（800ms 往返，透明度 0.45~1.0）。内部启用 `CompositingStrategy.ModulateAlpha` 避免 HWUI 分配离屏
 * `saveLayer`，**仅限单行文字、单一圆点等无重叠绘制原语使用**，不可直接包裹带背景/边框或重叠子节点的复合容器。
 */
@Composable
fun Modifier.breathing(active: Boolean): Modifier {
    if (!active) return this
    val clock = rememberIndicatorClock(IndicatorPace.Slow)
    return graphicsLayer {
        compositingStrategy = CompositingStrategy.ModulateAlpha
        alpha = pingPong(clock.value, 800, 0.45f, 1f)
    }
}
