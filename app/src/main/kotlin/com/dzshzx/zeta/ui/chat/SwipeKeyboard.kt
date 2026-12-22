package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.remember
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
 * 在聊天列表上用手指调起、收起输入法：列表已到最底端（或内容不满一屏）时接着往上拖满 [openPx]，调 [onOpen]； 输入法开着（[imeVisible]）时往下拖满
 * [closePx]，调 [onClose]。列表照常滚动，这里只看不吃位移。 只算手指拖动（惯性滑动不算），一次拖动最多触发一回，松手后重新计。
 */
@Stable
class SwipeKeyboard(
    private val openPx: Float,
    private val closePx: Float,
    private val onOpen: () -> Unit,
    private val onClose: () -> Unit,
) : NestedScrollConnection {
    var imeVisible = false

    private var travel = 0f
    private var fired = false

    override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
        if (source != NestedScrollSource.UserInput || fired || !imeVisible) return Offset.Zero
        travel = (travel + available.y).coerceAtLeast(0f)
        if (travel >= closePx) fire(onClose)
        return Offset.Zero
    }

    override fun onPostScroll(
        consumed: Offset,
        available: Offset,
        source: NestedScrollSource,
    ): Offset {
        if (source != NestedScrollSource.UserInput || fired || imeVisible) return Offset.Zero
        travel = if (consumed.y < 0f) 0f else (travel - available.y).coerceAtLeast(0f)
        if (travel >= openPx) fire(onOpen)
        return Offset.Zero
    }

    override suspend fun onPreFling(available: Velocity): Velocity {
        travel = 0f
        fired = false
        return Velocity.Zero
    }

    private fun fire(action: () -> Unit) {
        fired = true
        action()
    }
}

val OpenDistance = 72.dp

val CloseDistance = 24.dp

/**
 * 聊天页的 [SwipeKeyboard]：调起时把焦点给输入框 [field]，拿到了才弹输入法（输入框不在屏上或不能输入时拿不到）；收起时连焦点一起清掉，并在提供
 * [onBeforeClose] 时通知调用方抑制贴底误重粘。
 */
@Composable
fun rememberSwipeKeyboard(
    field: FocusRequester,
    onBeforeClose: (() -> Unit)? = null,
): NestedScrollConnection {
    val density = LocalDensity.current
    val keyboard = LocalSoftwareKeyboardController.current
    val focusManager = LocalFocusManager.current
    val connection =
        remember(density, keyboard, focusManager, field, onBeforeClose) {
            SwipeKeyboard(
                openPx = with(density) { OpenDistance.toPx() },
                closePx = with(density) { CloseDistance.toPx() },
                onOpen = { if (field.requestFocus()) keyboard?.show() },
                onClose = {
                    onBeforeClose?.invoke()
                    keyboard?.hide()
                    focusManager.clearFocus()
                },
            )
        }
    TrackIme(connection)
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
