package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Job
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch

/** 底端上拉激活 1:1 软键盘跟手控盘的最小门槛（高于 4% 屏幕高度短划误触，约 1cm 即刻接管）。 */
val PullUpActivateDistance = 32.dp

/** 若系统在未聚焦态拒绝 `controlWindowInsetsAnimation`，上拉降级呼出键盘的距离门槛。 */
val OpenDistance = 56.dp

/**
 * 聊天页常驻软键盘 1:1 跟手控制器包装：统一承接下拉逐像素跟手收起、中途反推回升、底端上拉跟手拉起与兜底降级， 避免拆分成多个互相抢事件的 `NestedScrollConnection`
 * 或动态挂载卸载引发的闪退与窜屏。
 */
@Stable
class SwipeKeyboard internal constructor(internal val connection: SafeImeNestedScrollConnection) :
    NestedScrollConnection by connection {
    var enabled: Boolean
        get() = connection.enabled
        set(value) {
            connection.enabled = value
        }

    fun reset() {
        connection.cancelActiveControl()
    }

    internal suspend fun settleOrResetIfIdle() {
        if (connection.hasActiveController) {
            connection.settleIfOrphaned()
        } else {
            connection.resetGestureIfIdle()
        }
    }
}

/** 挂到聊天列表上的 1:1 软键盘联动修饰符：常驻挂载 [SwipeKeyboard] 并在全部手指离屏后延迟 1 帧兜底收口任何未启动惯性的半空控制器或残留手势标记。 */
internal fun Modifier.swipeKeyboard(swipeKeyboard: SwipeKeyboard): Modifier =
    this.nestedScroll(swipeKeyboard).pointerInput(swipeKeyboard) {
        coroutineScope {
            var orphanSettleJob: Job? = null
            var wasPressed = false
            awaitPointerEventScope {
                while (true) {
                    val event = awaitPointerEvent(PointerEventPass.Final)
                    val pressed = event.changes.any { it.pressed }
                    if (pressed) {
                        if (!wasPressed) {
                            wasPressed = true
                            swipeKeyboard.connection.resetGestureIfIdle()
                        }
                        orphanSettleJob?.cancel()
                        orphanSettleJob = null
                    } else if (wasPressed) {
                        wasPressed = false
                        orphanSettleJob?.cancel()
                        orphanSettleJob = launch {
                            // 等 1 帧让正常的 onPreFling 优先接管；仅当无活跃落位动画时兜底收口或清理手势残留态。
                            withFrameNanos {}
                            swipeKeyboard.settleOrResetIfIdle()
                        }
                    }
                }
            }
        }
    }

private fun FocusRequester.tryRequestFocus(): Boolean = runCatching {
    requestFocus()
}
    .getOrDefault(false)

/**
 * 聊天页的 [SwipeKeyboard]：
 * - 键盘展开时下拉列表即刻经 `WindowInsetsAnimationController` 1:1 逐像素跟手拖动，并支持中途反推回升；
 * - 键盘收起时在列表底端上拉越过 [PullUpActivateDistance] 即刻启动 1:1 跟手拉起（并在落位展开后聚焦输入框）， 若 OEM 在未聚焦态拒绝控盘则在越过
 *   [OpenDistance] 时平滑降级聚焦呼出；
 * - 松手使用临界阻尼（`damping = 1.0f`）无过冲落位，下拉开始/收起时经 [onBeforeClose] 抑制贴底误重粘，彻底收起后清空焦点。
 */
@Composable
fun rememberSwipeKeyboard(
    field: FocusRequester,
    onBeforeClose: (() -> Unit)? = null,
    onOpened: (() -> Unit)? = null,
    canOpenFromHidden: (() -> Boolean)? = null,
): SwipeKeyboard {
    val view = LocalView.current
    val density = LocalDensity.current
    val keyboard = LocalSoftwareKeyboardController.current
    val focusManager = LocalFocusManager.current
    val latestOnBeforeClose by rememberUpdatedState(onBeforeClose)
    val latestOnOpened by rememberUpdatedState(onOpened)
    val latestCanOpenFromHidden by rememberUpdatedState(canOpenFromHidden)
    val swipe =
        remember(view, density, keyboard, focusManager, field) {
            SwipeKeyboard(
                SafeImeNestedScrollConnection(
                    host = AndroidImeAnimationHost(view),
                    density = density,
                    pullUpActivatePx = with(density) { PullUpActivateDistance.toPx() },
                    fallbackOpenPx = with(density) { OpenDistance.toPx() },
                    canOpenFromHidden = { latestCanOpenFromHidden?.invoke() != false },
                    onOpeningStart = { latestOnOpened?.invoke() },
                    onDismissStart = { latestOnBeforeClose?.invoke() },
                    onShownCommitted = {
                        if (field.tryRequestFocus()) {
                            latestOnOpened?.invoke()
                        }
                    },
                    onDismissCommitted = { focusManager.clearFocus() },
                    onFallbackOpen = {
                        val focused = field.tryRequestFocus()
                        if (focused) {
                            latestOnOpened?.invoke()
                            keyboard?.show()
                        }
                        focused
                    },
                ),
            )
        }
    DisposableEffect(swipe) { onDispose { swipe.connection.dispose() } }
    return swipe
}
