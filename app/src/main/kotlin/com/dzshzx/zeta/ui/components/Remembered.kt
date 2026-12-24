package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.Dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.currentStateAsState
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.WallClock
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.delay

@Composable
fun <T> rememberRetained(value: T?): T? {
    var last by remember { mutableStateOf(value) }
    if (value != null) last = value
    return last
}

internal class RetainedWhileHolder<T>(var value: T? = null) {
    fun update(value: T?, keepWhenNull: Boolean): T? {
        if (value != null) {
            this.value = value
        } else if (!keepWhenNull) {
            this.value = null
        }
        return this.value
    }
}

/**
 * 在 [value] 变空但退场过渡尚未收尾（[keepWhenNull] 为真）期间保留最后一份非空值， 退场收尾（[keepWhenNull]
 * 为假）后立即清空引用，避免长生命周期宿主永久滞留重对象（如已切换或已删除的会话）。
 */
@Composable
fun <T> rememberRetainedWhile(value: T?, keepWhenNull: Boolean): T? {
    val holder = remember { RetainedWhileHolder<T>() }
    return holder.update(value, keepWhenNull)
}

/** 每秒走一次的“现在”；优先复用窗口共享时钟（与提示动画同相、退后台或被遮挡时暂停），回到前台立刻刷新。读它的地方每次走都重组，所以只在真要显示时间的那一小块里读，别在整页的最外层读。 */
@Composable
fun rememberNow(): Long {
    rememberSharedNow()?.let {
        return it
    }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val active = LocalIndicatorsActive.current
    var now by remember { mutableLongStateOf(WallClock.millis()) }
    LaunchedEffect(lifecycle, active) {
        if (!active) return@LaunchedEffect
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            now = WallClock.millis()
            while (true) {
                delay(nextSecondDelayMs(now))
                now = WallClock.millis()
            }
        }
    }
    return now
}

/**
 * [read] 读到的值，只在界面看得见（生命周期至少 STARTED）时跟着变；看不见时停在最后一份、也不读 [read]， 回到前台再一次补上。Compose
 * 在界面停止后只暂停动画帧，重组和测量照做：随回答流式输出频繁变的状态， 经它读就不会让看不见的界面跟着重组、测量。
 */
@Composable
fun <T> whileStarted(read: () -> T): T {
    val state by LocalLifecycleOwner.current.lifecycle.currentStateAsState()
    val occluded = LocalPageOccluded.current
    val active = state.isAtLeast(Lifecycle.State.STARTED) && !occluded
    val last = remember { LastValue<Any?>(Uninitialized) }
    if (active) {
        last.value = read()
    } else if (last.value === Uninitialized) {
        last.value = Snapshot.withoutReadObservation(read)
    }
    @Suppress("UNCHECKED_CAST")
    return last.value as T
}

private object Uninitialized

private class LastValue<T>(var value: T)

/**
 * 随界面可见生命周期（至少 STARTED）配对执行订阅与暂停：进入前台调用 [onStart]，退到后台或离开组合时调用 [onStop]。 回调经 [rememberUpdatedState]
 * 包装，筛选词等非键状态变化后下次回到前台按最新回调恢复订阅；通过 [key] 隔离不同订阅目标，避免切换键时误用新回调取消旧目标。
 */
@Composable
fun WatchWhileStarted(
    vararg keys: Any?,
    onStart: () -> Unit,
    onStop: () -> Unit,
) {
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    key(keys.toList()) {
        val currentOnStart by rememberUpdatedState(onStart)
        val currentOnStop by rememberUpdatedState(onStop)
        LaunchedEffect(lifecycle) {
            lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
                currentOnStart()
                try {
                    awaitCancellation()
                } finally {
                    currentOnStop()
                }
            }
        }
    }
}

@Composable
fun rememberLineHeight(style: TextStyle): Dp {
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    return remember(style, density) {
        with(density) { measurer.measure("中", style, maxLines = 1).size.height.toDp() }
    }
}
