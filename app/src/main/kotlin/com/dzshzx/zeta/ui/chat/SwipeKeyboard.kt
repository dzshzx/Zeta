package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.dp

/**
 * 在聊天列表上用手指调起、收起输入法：列表已到最底端（或内容不满一屏）且输入法未开（`!imeVisible`）时，接着往上拖满 [openPx] 调 [onOpen]；
 * 输入法开着（[imeVisible]）时往下拖满 [closePx] 先经 [onBeforeClose] 通知调用方抑制贴底自动重粘，再调 [onClose] 收起系统键盘。
 *
 * 列表照常滚动，这里只观测、不消费位移也不接管 `WindowInsetsAnimationController`，保留系统原生 120Hz 软键盘入场/退场动画与零延迟跟手滚动。
 * 只算手指拖动（惯性滑动不算），一次拖动最多触发一回，松手或重置后重新计。
 */
@Stable
class SwipeKeyboard(
    private val openPx: Float,
    private val closePx: Float,
    private val onOpen: () -> Unit,
    private val onClose: () -> Unit,
    private val onBeforeClose: (() -> Unit)? = null,
) : NestedScrollConnection {
    var imeVisible = false
    var enabled = true

    private var travel = 0f
    private var fired = false

    fun reset() {
        travel = 0f
        fired = false
    }

    override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
        if (!enabled || source != NestedScrollSource.UserInput || fired || !imeVisible) {
            return Offset.Zero
        }
        travel = (travel + available.y).coerceAtLeast(0f)
        if (travel >= closePx) {
            fired = true
            onBeforeClose?.invoke()
            onClose()
        }
        return Offset.Zero
    }

    override fun onPostScroll(
        consumed: Offset,
        available: Offset,
        source: NestedScrollSource,
    ): Offset {
        if (!enabled || source != NestedScrollSource.UserInput || fired || imeVisible) {
            return Offset.Zero
        }
        travel = if (consumed.y < 0f) 0f else (travel - available.y).coerceAtLeast(0f)
        if (travel >= openPx) {
            fired = true
            onOpen()
        }
        return Offset.Zero
    }

    override suspend fun onPreFling(available: Velocity): Velocity {
        reset()
        return Velocity.Zero
    }

    override suspend fun onPostFling(consumed: Velocity, available: Velocity): Velocity {
        reset()
        return Velocity.Zero
    }
}

val OpenDistance = 72.dp

val CloseDistance = 24.dp

/**
 * 聊天页的 [SwipeKeyboard]：列表底端继续上拖时把焦点给输入框 [field]，拿到了才经 [onOpened] 锁定键盘升起期贴底并弹输入法； 输入法开启期间下拉满
 * [CloseDistance] 时先经 [onBeforeClose] 抑制贴底误重粘，再收起系统输入法并清掉焦点。
 */
@Composable
fun rememberSwipeKeyboard(
    field: FocusRequester,
    onBeforeClose: (() -> Unit)? = null,
    onOpened: (() -> Unit)? = null,
): SwipeKeyboard {
    val density = LocalDensity.current
    val keyboard = LocalSoftwareKeyboardController.current
    val focusManager = LocalFocusManager.current
    val latestOnBeforeClose by rememberUpdatedState(onBeforeClose)
    val latestOnOpened by rememberUpdatedState(onOpened)
    val connection =
        remember(density, keyboard, focusManager, field) {
            SwipeKeyboard(
                openPx = with(density) { OpenDistance.toPx() },
                closePx = with(density) { CloseDistance.toPx() },
                onOpen = {
                    if (field.requestFocus()) {
                        latestOnOpened?.invoke()
                        keyboard?.show()
                    }
                },
                onClose = {
                    keyboard?.hide()
                    focusManager.clearFocus()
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
