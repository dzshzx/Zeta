package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.runtime.Composable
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
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.dp

/**
 * 在聊天列表上用手指调起输入法：列表已到最底端（或内容不满一屏）且输入法未开（`!imeVisible`）时，接着往上拖满 [openPx] 调 [onOpen]。
 *
 * 下拉收起输入法由列表上的 `Modifier.imeNestedScroll()` 经 `WindowInsetsAnimationController` 逐帧跟手接管，这里不在
 * `onPreScroll` 中硬关键盘以免打断系统跟手动画；输入法可见时往下拖仅经 [onBeforeClose] 通知调用方抑制 `FollowBottom` 误重粘且始终返回
 * `Offset.Zero`。只算手指拖动（惯性滑动不算），一次拖动最多触发一回，松手后重新计。
 */
@Stable
class SwipeKeyboard(
    private val openPx: Float,
    private val onOpen: () -> Unit,
    private val onBeforeClose: (() -> Unit)? = null,
) : NestedScrollConnection {
    var imeVisible = false

    private var travel = 0f
    private var fired = false
    private var openingGesture = false
    private var downwardWithIme = false

    override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
        if (source != NestedScrollSource.UserInput) return Offset.Zero
        if (openingGesture) {
            // 本次上拉已经触发呼出键盘：吞掉手势结束前的残留位移，避免外层 imeNestedScroll 抢走半升起的键盘动画。
            return Offset(0f, available.y)
        }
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

    override fun onPostScroll(
        consumed: Offset,
        available: Offset,
        source: NestedScrollSource,
    ): Offset {
        if (source != NestedScrollSource.UserInput) return Offset.Zero
        if (imeVisible && !openingGesture) return Offset.Zero
        if (available.y >= 0f) return if (openingGesture) Offset(0f, available.y) else Offset.Zero
        if (!fired) {
            travel = if (consumed.y < 0f) 0f else (travel - available.y).coerceAtLeast(0f)
            if (travel >= openPx) {
                fired = true
                openingGesture = true
                onOpen()
            }
        }
        // 键盘未开或本次上拉刚呼出键盘时消费底端向上过滚，防止外层 imeNestedScroll 接管窗口动画导致未聚焦或把键盘拽回关闭。
        return Offset(0f, available.y)
    }

    override suspend fun onPreFling(available: Velocity): Velocity {
        if (downwardWithIme) onBeforeClose?.invoke()
        downwardWithIme = false
        if (openingGesture) {
            // 保持 openingGesture 到 onPostFling 结束，先吞掉向上惯性速度，防止外层 imeNestedScroll 把刚弹出的键盘甩回关闭。
            return Velocity(0f, available.y)
        }
        travel = 0f
        fired = false
        return Velocity.Zero
    }

    override suspend fun onPostFling(consumed: Velocity, available: Velocity): Velocity {
        val suppressImeFling = openingGesture || (!imeVisible && available.y < 0f)
        travel = 0f
        fired = false
        openingGesture = false
        downwardWithIme = false
        return if (suppressImeFling) Velocity(0f, available.y) else Velocity.Zero
    }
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
): NestedScrollConnection {
    val density = LocalDensity.current
    val keyboard = LocalSoftwareKeyboardController.current
    val latestOnBeforeClose by rememberUpdatedState(onBeforeClose)
    val latestOnOpened by rememberUpdatedState(onOpened)
    val connection =
        remember(density, keyboard, field) {
            SwipeKeyboard(
                openPx = with(density) { OpenDistance.toPx() },
                onOpen = {
                    if (field.requestFocus()) {
                        latestOnOpened?.invoke()
                        keyboard?.show()
                    }
                },
                onBeforeClose = { latestOnBeforeClose?.invoke() },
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
