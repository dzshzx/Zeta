package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.AwaitPointerEventScope
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerId
import androidx.compose.ui.input.pointer.PointerInputChange
import androidx.compose.ui.input.pointer.isSecondaryPressed
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import com.dzshzx.zeta.i18n.Strings
import kotlinx.coroutines.withTimeoutOrNull

/** 宿主是否允许挂 Miuix 长按菜单；没有 Miuix `Scaffold` 的浮窗环境设为 false。 */
val LocalLongPressMenuEnabled = staticCompositionLocalOf { true }

class LongPressDragHandler(
    val onStart: (grabOffset: Offset) -> Boolean,
    val onDrag: (delta: Offset) -> Unit,
    val onEnd: (commit: Boolean) -> Unit,
)

/**
 * 长按 [content] 弹出 [entries] 的菜单（鼠标右键也弹），点一项就收起。手势在 Initial 阶段观察，不拦截普通点击：
 * 按住不动满长按时长才弹出菜单并接管后续指针事件；若提供 [drag]，长按弹菜单后手指不松开继续拖动则收起菜单并转入拖动。 [enabled] 为 false 时（多选模式）不拦截长按。
 */
@Composable
fun LongPressMenu(
    entries: List<MenuEntry>,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    drag: LongPressDragHandler? = null,
    content: @Composable () -> Unit,
) {
    val active = enabled && LocalLongPressMenuEnabled.current
    var expanded by remember { mutableStateOf(false) }
    val hapticState = rememberUpdatedState(LocalHapticFeedback.current)
    val dragState = rememberUpdatedState(drag)
    val onOpen =
        remember(hapticState) {
            { longPress: Boolean ->
                if (longPress) hapticState.value.performHapticFeedback(HapticFeedbackType.LongPress)
                expanded = true
            }
        }
    val onDismiss = remember { { expanded = false } }
    val nonEmpty = remember(entries) { entries.filter { it.items.isNotEmpty() } }
    val canShow = active && nonEmpty.isNotEmpty()
    if (expanded && !canShow) {
        LaunchedEffect(Unit) { expanded = false }
    }
    val moreActionsLabel = Strings.commonMoreActions()
    Box(
        modifier
            .longPressMenuGesture(
                enabled = canShow,
                onOpen = onOpen,
                onDismissForDrag = onDismiss,
                dragState = dragState,
            )
            .then(
                if (canShow) {
                    Modifier.semantics {
                        customActions =
                            listOf(
                                CustomAccessibilityAction(moreActionsLabel) {
                                    expanded = true
                                    true
                                },
                            )
                    }
                } else {
                    Modifier
                },
            ),
        propagateMinConstraints = true,
    ) {
        content()
        if (canShow) {
            AnchoredMenu(show = expanded, entries = nonEmpty, onDismiss = onDismiss)
        }
    }
}

private fun Modifier.longPressMenuGesture(
    enabled: Boolean,
    onOpen: (longPress: Boolean) -> Unit,
    onDismissForDrag: () -> Unit,
    dragState: State<LongPressDragHandler?>,
): Modifier {
    if (!enabled) return this
    return pointerInput(Unit) {
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
            if (currentEvent.buttons.isSecondaryPressed) {
                down.consume()
                onOpen(false)
                consumeUntilUp()
                return@awaitEachGesture
            }
            if (!awaitLongPress(down)) return@awaitEachGesture
            onOpen(true)
            if (dragState.value == null) {
                consumeUntilUp()
            } else {
                handlePostLongPressDrag(down.id, down.position, dragState, onDismissForDrag)
            }
        }
    }
}

/**
 * 在 Initial 阶段静默观察 [down] 是否保持按下且位移未超过 `touchSlop` 直至达到长按超时； 期间不消费事件，以便普通点击或滚动正常透传。返回 true 表示长按成立。
 */
internal suspend fun AwaitPointerEventScope.awaitLongPress(down: PointerInputChange): Boolean {
    val slop = viewConfiguration.touchSlop
    val slopSq = slop * slop
    val aborted =
        withTimeoutOrNull<Unit>(viewConfiguration.longPressTimeoutMillis) {
            while (true) {
                val changes = awaitPointerEvent(PointerEventPass.Initial).changes
                var tracked: PointerInputChange? = null
                for (i in changes.indices) {
                    val change = changes[i]
                    if (change.id == down.id) {
                        tracked = change
                        break
                    }
                }
                if (tracked == null || !tracked.pressed || tracked.isConsumed) {
                    return@withTimeoutOrNull
                }
                if ((tracked.position - down.position).getDistanceSquared() > slopSq) {
                    return@withTimeoutOrNull
                }
            }
        }
    return aborted == null
}

private suspend fun AwaitPointerEventScope.handlePostLongPressDrag(
    pointerId: PointerId,
    anchor: Offset,
    dragState: State<LongPressDragHandler?>,
    onDismissForDrag: () -> Unit,
) {
    val firstMovePos = awaitDragSlop(pointerId, anchor)
    if (firstMovePos == null) {
        consumeRemainingIfPressed()
        return
    }
    val handler = dragState.value
    if (handler == null || !handler.onStart(anchor)) {
        consumeRemainingIfPressed()
        return
    }
    onDismissForDrag()
    handler.onDrag(firstMovePos - anchor)
    runDragLoop(pointerId, handler)
    consumeRemainingIfPressed()
}

private suspend fun AwaitPointerEventScope.awaitDragSlop(
    pointerId: PointerId,
    anchor: Offset,
): Offset? {
    val slopSq = viewConfiguration.touchSlop * viewConfiguration.touchSlop
    while (true) {
        val changes = awaitPointerEvent(PointerEventPass.Initial).changes
        var tracked: PointerInputChange? = null
        var invalid = true
        for (i in changes.indices) {
            val change = changes[i]
            if (change.id == pointerId) {
                tracked = change
                invalid = change.isConsumed || !change.pressed
            }
            change.consume()
        }
        if (invalid || tracked == null) return null
        if ((tracked.position - anchor).getDistanceSquared() > slopSq) return tracked.position
    }
}

private suspend fun AwaitPointerEventScope.runDragLoop(
    pointerId: PointerId,
    handler: LongPressDragHandler,
) {
    var committed = false
    try {
        while (true) {
            val changes = awaitPointerEvent(PointerEventPass.Initial).changes
            var tracked: PointerInputChange? = null
            var canceled = true
            var delta = Offset.Zero
            for (i in changes.indices) {
                val change = changes[i]
                if (change.id == pointerId) {
                    tracked = change
                    canceled = change.isConsumed
                    if (!canceled) delta = change.positionChange()
                }
                change.consume()
            }
            if (canceled || tracked == null) return
            if (!tracked.pressed) {
                committed = true
                return
            }
            if (delta != Offset.Zero) handler.onDrag(delta)
        }
    } finally {
        handler.onEnd(committed)
    }
}

private suspend fun AwaitPointerEventScope.consumeRemainingIfPressed() {
    val changes = currentEvent.changes
    for (i in changes.indices) {
        if (changes[i].pressed) {
            consumeUntilUp()
            return
        }
    }
}

/** 消费当前手势剩余的所有指针事件，直到所有触点全部抬起。 */
internal suspend fun AwaitPointerEventScope.consumeUntilUp() {
    while (true) {
        val changes = awaitPointerEvent(PointerEventPass.Initial).changes
        var anyPressed = false
        for (i in changes.indices) {
            val change = changes[i]
            change.consume()
            if (change.pressed) anyPressed = true
        }
        if (!anyPressed) return
    }
}
