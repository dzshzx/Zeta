package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imeAnimationTarget
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.dp

/**
 * 在聊天列表上用手指调起/联动输入法：拆分为共享状态的 [pre]（挂在 `Modifier.imeNestedScroll()` 外侧）与 [post]（挂在
 * `Modifier.imeNestedScroll()` 内侧）两段连接：
 * - [pre] 先于 `imeNestedScroll` 收到 `onPreScroll`/`onPreFling`：键盘可见时下拉先触发 [onBeforeClose] 抑制
 *   `FollowBottom` 误重粘（不消费位移，把完整下拉交给 `imeNestedScroll` 跟手收键盘）；刚上拉呼出键盘时在 `onPreScroll`/ `onPreFling`
 *   吞掉残留位移与惯性，并立即清零 [openingGesture] 交棒给 [suppressPostFling] 防止协程取消卡死滚动。
 * - [post] 先于 `imeNestedScroll` 收到 `onPostScroll`/`onPostFling`：列表已到底端且 `!imeVisible` 时消费底端向上过滚并在拖满
 *   [openPx] 时调 [onOpen]（仅成功获焦才置 [openingGesture] 与 [openingSequenceActive]），同时吞掉收尾向上惯性以免
 *   `imeNestedScroll` 抢开未聚焦键盘或把刚弹出的键盘甩回关闭。
 */
@Stable
class SwipeKeyboard(
    private val openPx: Float,
    private val onOpen: () -> Boolean,
    private val onBeforeClose: (() -> Unit)? = null,
) {
    var imeVisible = false

    /** 本次上拉已触发键盘打开，直到惯性收尾或外部重置期间禁止挂载 `Modifier.imeNestedScroll()` 抢占入场动画。 */
    var openingSequenceActive by mutableStateOf(false)
        private set

    private var travel = 0f
    private var openAttempted = false
    private var openingGesture = false
    private var suppressPostFling = false
    private var downwardWithIme = false

    fun reset() {
        travel = 0f
        openAttempted = false
        openingGesture = false
        suppressPostFling = false
        downwardWithIme = false
        openingSequenceActive = false
    }

    internal fun clearOpeningSequenceIfIdle() {
        if (!openingGesture && !suppressPostFling) {
            openingSequenceActive = false
        }
    }

    val pre: NestedScrollConnection =
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                if (source != NestedScrollSource.UserInput) return Offset.Zero
                suppressPostFling = false
                if (openingGesture) {
                    // 本次上拉已呼出键盘：在 imeNestedScroll 之前吞掉手势结束前的残留位移，避免抢走半升起的键盘动画。
                    return Offset(0f, available.y)
                }
                openingSequenceActive = false
                if (!imeVisible) return Offset.Zero
                if (available.y > 0f) {
                    if (!downwardWithIme) {
                        downwardWithIme = true
                        onBeforeClose?.invoke()
                    }
                } else if (available.y < 0f) {
                    downwardWithIme = false
                }
                return Offset.Zero
            }

            override suspend fun onPreFling(available: Velocity): Velocity {
                if (downwardWithIme) onBeforeClose?.invoke()
                downwardWithIme = false
                travel = 0f
                openAttempted = false
                if (openingGesture) {
                    // 立即清零 openingGesture 改由 suppressPostFling 接力，避免惯性协程中途取消时后续拖拽被永久吞掉。
                    openingGesture = false
                    suppressPostFling = true
                    return Velocity(0f, available.y)
                }
                return Velocity.Zero
            }
        }

    val post: NestedScrollConnection =
        object : NestedScrollConnection {
            override fun onPostScroll(
                consumed: Offset,
                available: Offset,
                source: NestedScrollSource,
            ): Offset {
                if (source != NestedScrollSource.UserInput) return Offset.Zero
                if (imeVisible && !openingGesture) return Offset.Zero
                if (available.y >= 0f)
                    return if (openingGesture) Offset(0f, available.y) else Offset.Zero
                if (!openAttempted) {
                    travel = if (consumed.y < 0f) 0f else (travel - available.y).coerceAtLeast(0f)
                    if (travel >= openPx) {
                        openAttempted = true
                        if (onOpen()) {
                            openingGesture = true
                            openingSequenceActive = true
                        }
                    }
                }
                // 键盘未开或本次上拉刚呼出键盘时消费底端向上过滚，防止外层 imeNestedScroll 接管窗口动画导致未聚焦或把键盘拽回关闭。
                return Offset(0f, available.y)
            }

            override suspend fun onPostFling(consumed: Velocity, available: Velocity): Velocity {
                val suppressImeFling =
                    suppressPostFling || openingGesture || (!imeVisible && available.y < 0f)
                reset()
                return if (suppressImeFling) Velocity(0f, available.y) else Velocity.Zero
            }
        }
}

/**
 * 仅在键盘已稳态展开时挂载 `Modifier.imeNestedScroll()` 供下拉跟手收起，并在整个下拉收键盘过程中保持挂载直至键盘完全回落； 键盘关闭或正在弹起动画期间绝不挂载
 * `imeNestedScroll()`，防止其 `onPostFling(Velocity.Zero)` 无条件调用 `controlWindowInsetsAnimation(IME)`
 * 劫持原生键盘入场动画导致回弹、空白插槽或入场动画瞬跳消失。
 */
internal class ImeDismissScrollGate(initiallyArmed: Boolean = false) {
    var armed: Boolean = initiallyArmed
        private set

    fun update(
        enabled: Boolean,
        imeVisible: Boolean,
        imeBottomPx: Int,
        imeTargetBottomPx: Int,
        isScrollInProgress: Boolean,
        openingSequenceActive: Boolean,
    ): Boolean {
        if (!enabled || openingSequenceActive) {
            armed = false
            return false
        }
        if (armed) {
            if (!imeVisible && imeBottomPx <= 0 && !isScrollInProgress) {
                armed = false
            }
        } else {
            val settledOpen =
                imeVisible &&
                    imeBottomPx > 0 &&
                    (imeTargetBottomPx <= 0 || imeBottomPx == imeTargetBottomPx)
            if (settledOpen && !isScrollInProgress) {
                armed = true
            }
        }
        return armed
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun rememberImeDismissScrollArmed(
    enabled: Boolean,
    listState: LazyListState,
    swipeKeyboard: SwipeKeyboard,
): Boolean {
    val density = LocalDensity.current
    val imeInsets = WindowInsets.ime
    val imeTargetInsets = WindowInsets.imeAnimationTarget
    val gate = remember(listState, swipeKeyboard) { ImeDismissScrollGate() }
    var armed by remember(listState, swipeKeyboard) { mutableStateOf(false) }
    val latestEnabled by rememberUpdatedState(enabled)
    val latestImeVisible = imeVisible()
    val imeVisibleState = rememberUpdatedState(latestImeVisible)
    LaunchedEffect(gate, listState, swipeKeyboard, density, imeInsets, imeTargetInsets) {
        snapshotFlow {
            if (!listState.isScrollInProgress) {
                swipeKeyboard.clearOpeningSequenceIfIdle()
            }
            gate.update(
                enabled = latestEnabled,
                imeVisible = imeVisibleState.value,
                imeBottomPx = imeInsets.getBottom(density),
                imeTargetBottomPx = imeTargetInsets.getBottom(density),
                isScrollInProgress = listState.isScrollInProgress,
                openingSequenceActive = swipeKeyboard.openingSequenceActive,
            )
        }
            .collect { next -> armed = next }
    }
    return armed && enabled && !swipeKeyboard.openingSequenceActive
}

val OpenDistance = 72.dp

/**
 * 聊天页的 [SwipeKeyboard]：列表底端继续上拖时把焦点给输入框 [field]，拿到了才弹输入法（输入框不在屏上或不能输入时拿不到）；输入法开启期间下拉时经
 * [onBeforeClose] 通知抑制贴底误重粘，键盘跟手收起由 `Modifier.imeNestedScroll()` 接管。
 */
@Composable
fun rememberSwipeKeyboard(
    field: FocusRequester,
    onBeforeClose: (() -> Unit)? = null,
    onOpened: (() -> Unit)? = null,
): SwipeKeyboard {
    val density = LocalDensity.current
    val keyboard = LocalSoftwareKeyboardController.current
    val latestOnBeforeClose by rememberUpdatedState(onBeforeClose)
    val latestOnOpened by rememberUpdatedState(onOpened)
    val connection =
        remember(density, keyboard, field) {
            SwipeKeyboard(
                openPx = with(density) { OpenDistance.toPx() },
                onOpen = {
                    val focused = field.requestFocus()
                    if (focused) {
                        latestOnOpened?.invoke()
                        keyboard?.show()
                    }
                    focused
                },
                onBeforeClose = { latestOnBeforeClose?.invoke() },
            )
        }
    TrackIme(connection)
    DisposableEffect(connection) { onDispose { connection.reset() } }
    return connection
}

@Composable
private fun TrackIme(connection: SwipeKeyboard) {
    val visible = imeVisible()
    SideEffect { connection.imeVisible = visible }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun imeVisible(): Boolean = WindowInsets.isImeVisible
