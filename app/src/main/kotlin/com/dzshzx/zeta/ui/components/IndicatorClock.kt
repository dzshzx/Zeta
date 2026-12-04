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
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.runtime.withFrameMillis
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import kotlinx.coroutines.delay

/** 一直循环的提示动画每秒走几步。 */
private const val IndicatorFps = 20

private const val IndicatorStepMs = 1000L / IndicatorFps

/** 当前子树是否允许运行循环提示动画；侧栏收起或页面被盖住时设为 false，自动暂停子树内的时钟订阅。 */
val LocalIndicatorsActive = compositionLocalOf { true }

/** 单个窗口/组合树共享的提示时钟：窗口内多个提示共用一条帧调度协程，避免各自唤醒落入相邻 Vsync 撕裂成 40+ fps。 */
@Stable
private class IndicatorClockScope {
    val now = mutableLongStateOf(0L)
    var activeCount by mutableIntStateOf(0)
}

private val LocalIndicatorClock = staticCompositionLocalOf<IndicatorClockScope?> { null }

/** 距离下一个 50 ms 整格还要等多少毫秒；落在格边前不到半步时顺延一格，避免紧挨着上一帧立刻重画。 */
internal fun nextIndicatorDelayMs(frameMs: Long): Long {
    val wait = IndicatorStepMs - frameMs.mod(IndicatorStepMs)
    return if (wait < IndicatorStepMs / 2) wait + IndicatorStepMs else wait
}

/** 为当前窗口提供共享的 [rememberIndicatorClock]；仅在有活跃提示订阅时运行唯一一条低频帧循环。 */
@Composable
fun ProvideIndicatorClock(content: @Composable () -> Unit) {
    val scope = remember { IndicatorClockScope() }
    LaunchedEffect(scope.activeCount > 0) {
        if (scope.activeCount <= 0) return@LaunchedEffect
        runIndicatorClockLoop { scope.now.longValue = it }
    }
    CompositionLocalProvider(LocalIndicatorClock provides scope, content = content)
}

private suspend fun runIndicatorClockLoop(onTick: (Long) -> Unit) {
    var frame = withFrameMillis { it }
    while (true) {
        delay(nextIndicatorDelayMs(frame))
        // 在帧回调里改：要的重画落在这一帧
        withFrameMillis {
            frame = it
            onTick(it)
        }
    }
}

/**
 * 一直循环的提示动画（转圈、呼吸、闪烁的点）的时钟：当前的帧时间（毫秒），每秒只走 20 步。 取帧时间而不是从出现起算：
 * 同屏的几处提示不管什么时候出现都同一个相位，两处「进行中」一起呼吸，不一明一暗交替。 用 [turn]、[pingPong]
 * 换算成角度、透明度；同一个提示里几样东西周期不同时共用一个时钟，每步只重画一次。
 *
 * 不用 `rememberInfiniteTransition`：它每一帧都要一次新画面，手机上是每秒 120 帧整窗重画，
 * 回答进行中等工具跑时屏上没有新字也一直画，绘制线程加主线程常占一个核的一半上下。 这些提示转得慢、变得慢，每秒 20 步看得过去，重画少到约六分之一。
 *
 * 值只在绘制阶段读（`graphicsLayer {}`、`drawBehind`、`Canvas`），每走一步只重画、不重组。 步子跟着 Compose 帧时钟走：界面停止、帧时钟暂停或
 * [LocalIndicatorsActive] 为 false 时停下。
 */
@Composable
fun rememberIndicatorClock(): State<Long> {
    if (!LocalIndicatorsActive.current) return remember { mutableLongStateOf(0L) }
    val shared = LocalIndicatorClock.current
    if (shared != null) {
        DisposableEffect(shared) {
            shared.activeCount += 1
            onDispose { shared.activeCount -= 1 }
        }
        return shared.now
    }
    val now = remember { mutableLongStateOf(0L) }
    LaunchedEffect(Unit) { runIndicatorClockLoop { now.longValue = it } }
    return now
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
    val clock = rememberIndicatorClock()
    return graphicsLayer { alpha = pingPong(clock.value, 800, 0.45f, 1f) }
}
