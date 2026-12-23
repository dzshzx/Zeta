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

private const val PullOverscrollConsumeRatio = 0.88f
private const val BottomFlingConsumeRatio = 0.70f

/**
 * 在聊天列表上用手指调起、收起输入法：列表已到最底端（或内容不满一屏）且输入法未开（`!imeVisible`）时，接着往上拖满 [openPx] 调 [onOpen]；
 * 输入法开着（[imeVisible]）时往下拖满 [closePx] 先经 [onBeforeClose] 通知调用方抑制贴底自动重粘，再调 [onClose] 收起系统键盘。
 *
 * 下拉收键盘全程零消费，保留列表零延迟跟手与系统原生 120Hz 退场动画；底端上拉呼键盘时按比例阻尼向上过滚并在触发后吃掉余量与向上惯性，
 * 避免底部回弹把正文顶出大截空白再弹落。同一次触摸不抬手时允许在键盘状态翻转后反向触发（先上拉弹开再直接下拉收起，或先下拉收起再上拉弹开）， 同方向只触发一回，松手或重置后重新计。
 */
@Stable
class SwipeKeyboard(
    private val openPx: Float,
    private val closePx: Float,
    private val onOpen: () -> Boolean,
    private val onClose: () -> Unit,
    private val onBeforeClose: (() -> Unit)? = null,
) : NestedScrollConnection {
    var imeVisible = false
    var enabled = true

    private var openTravel = 0f
    private var closeTravel = 0f
    private var openAttempted = false
    private var openedInGesture = false
    private var closedInGesture = false

    fun reset() {
        openTravel = 0f
        closeTravel = 0f
        openAttempted = false
        openedInGesture = false
        closedInGesture = false
    }

    override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
        if (!enabled || source != NestedScrollSource.UserInput || !imeVisible) {
            return Offset.Zero
        }
        if (closedInGesture) return Offset.Zero
        closeTravel = (closeTravel + available.y).coerceAtLeast(0f)
        if (closeTravel >= closePx) {
            closedInGesture = true
            openedInGesture = false
            openAttempted = false
            openTravel = 0f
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
        if (!enabled || source != NestedScrollSource.UserInput || available.y >= 0f) {
            return Offset.Zero
        }
        if (openedInGesture) {
            // 本次上拉已触发键盘入场：吃掉剩余向上过滚，防止继续拉长底部回弹把正文顶过头再回落。
            return Offset(0f, available.y)
        }
        if (imeVisible) return Offset.Zero
        if (!openAttempted) {
            openTravel = if (consumed.y < 0f) 0f else (openTravel - available.y).coerceAtLeast(0f)
            if (openTravel >= openPx) {
                openAttempted = true
                closedInGesture = false
                closeTravel = 0f
                openedInGesture = onOpen()
                if (openedInGesture) return Offset(0f, available.y)
            }
        }
        // 未达阈值前吸收 88% 底端向上过滚，只保留极轻阻尼触感，压平键盘呼出时的弹跳跳跃感。
        return Offset(0f, available.y * PullOverscrollConsumeRatio)
    }

    override suspend fun onPreFling(available: Velocity): Velocity {
        val consumeOpeningUpFling = openedInGesture && available.y < 0f
        reset()
        return if (consumeOpeningUpFling) Velocity(0f, available.y) else Velocity.Zero
    }

    override suspend fun onPostFling(consumed: Velocity, available: Velocity): Velocity {
        val wasOpening = openedInGesture
        reset()
        if (!enabled || available.y >= 0f) return Velocity.Zero
        if (wasOpening) return Velocity(0f, available.y)
        // 惯性撞到底端时缓释 70% 残余冲击速度，减少底部回弹而不影响正常滚动速度。
        return Velocity(0f, available.y * BottomFlingConsumeRatio)
    }
}

val OpenDistance = 56.dp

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
                    val focused = field.requestFocus()
                    if (focused) {
                        latestOnOpened?.invoke()
                        keyboard?.show()
                    }
                    focused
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
