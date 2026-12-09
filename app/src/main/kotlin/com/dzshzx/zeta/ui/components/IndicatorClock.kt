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
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.runtime.withFrameMillis
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.WallClock
import kotlinx.coroutines.delay

/** 一直循环的提示动画的步频档位：慢提示（呼吸、跳点、边缘流光）用 10 fps，绕圈小点用 20 fps，两者共享同一条时钟协程并严格 2:1 同相。 */
enum class IndicatorPace(val stepMs: Long) {
    /** 10 fps（100 ms 一步）：呼吸、跳点、慢速流光。 */
    Slow(100L),

    /** 20 fps（50 ms 一步）：小圆点绕圈旋转（LoadingSpinner、StatusMark）。 */
    Fast(50L),
}

/** 当前子树是否允许运行循环提示动画；侧栏收起或页面被盖住时设为 false，自动暂停子树内的时钟订阅。 */
val LocalIndicatorsActive = compositionLocalOf { true }

/** 单个窗口/组合树共享的提示与整秒时钟：窗口内多个提示与秒表共用唯一一条协程，按需在 10 fps、20 fps 与 1 Hz 间同相分频，避免错相叠帧。 */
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

    val active: Boolean
        get() = hasAnimation || secondCount > 0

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

    /** 组合期读取共享当前时间：尚无活跃秒表订阅时先复用同帧即时墙钟，避免首帧读到过期时间戳，同时订阅 [nowMillis]。 */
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

/** 非激活子树共用的零值只读时钟，避免重复分配状态对象。 */
private val InactiveIndicatorClock: State<Long> = mutableLongStateOf(0L)

/** 距下一个整秒边界还要等多少毫秒（至少 1 ms），供纯秒表态共享协程对齐整秒。 */
internal fun nextSecondDelayMs(nowMs: Long): Long {
    val rem = nowMs.mod(1_000L)
    return if (rem == 0L) 1_000L else 1_000L - rem
}

/** 墙钟是否已跨入新整秒（或发生时钟回拨 / 跨度满 1 秒），决定是否在 100 ms 同相格上推进共享秒表。 */
internal fun shouldUpdateSecondClock(nowMs: Long, lastNowMs: Long): Boolean =
    nowMs < lastNowMs || nowMs / 1_000L != lastNowMs / 1_000L || nowMs - lastNowMs >= 1_000L

/** 距离下一个 [stepMs] 整格还要等多少毫秒；落在格边前不到半步时顺延一格，避免紧挨着上一帧立刻重画。默认按 50 ms（20 fps）整格对齐，供逐字显现与高频提示共用。 */
internal fun nextIndicatorDelayMs(
    frameMs: Long,
    stepMs: Long = IndicatorPace.Fast.stepMs,
): Long {
    val wait = stepMs - frameMs.mod(stepMs)
    return if (wait < stepMs / 2) wait + stepMs else wait
}

/** 当前帧是否应同步推进慢速提示（100 ms 格）：落在 50 ms 偶数格上，或距上次慢步已满 100 ms 时推进。 */
internal fun shouldUpdateSlowIndicator(frameMs: Long, lastSlowMs: Long): Boolean {
    val fastStep = IndicatorPace.Fast.stepMs
    val slot = (frameMs + fastStep / 2) / fastStep
    return slot % 2L == 0L ||
        frameMs < lastSlowMs ||
        frameMs - lastSlowMs >= IndicatorPace.Slow.stepMs
}

/** 为当前窗口提供共享的 [rememberIndicatorClock] 与整秒墙钟；仅在有活跃订阅且界面可见时运行唯一一条低频帧循环。 */
@Composable
fun ProvideIndicatorClock(content: @Composable () -> Unit) {
    val scope = remember { IndicatorClockScope() }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(lifecycle, scope.active, scope.hasAnimation) {
        if (!scope.active) return@LaunchedEffect
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            if (scope.secondCount > 0) scope.refreshNow()
            if (scope.hasAnimation) {
                runIndicatorClockLoop(stepMs = { scope.stepMs }) { scope.onTick(it) }
            } else {
                runSecondClockLoop { scope.refreshNow() }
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
        // 在帧回调里改：要的重画落在这一帧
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
    LaunchedEffect(pace) { runIndicatorClockLoop(stepMs = { pace.stepMs }) { now.longValue = it } }
    return now
}

/** 非快照长整型容器：记录暂停前的最后一次显示时间，切换暂停态时不倒退也不前跳。 */
private class LongHolder(var value: Long)

/** 订阅窗口共享的整秒墙钟：有提示动画时落在同一 100 ms 格内推进，无提示动画时整秒同相唤醒；不在 [ProvideIndicatorClock] 宿主内返回 null。 */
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

/** 「进行中」的呼吸：[active] 时透明度在 45% 和 100% 之间来回变，半个来回 800 毫秒；状态圆点、可折叠块进行中的标题都用这一种。 */
@Composable
fun Modifier.breathing(active: Boolean): Modifier {
    if (!active) return this
    val clock = rememberIndicatorClock(IndicatorPace.Slow)
    return graphicsLayer { alpha = pingPong(clock.value, 800, 0.45f, 1f) }
}
