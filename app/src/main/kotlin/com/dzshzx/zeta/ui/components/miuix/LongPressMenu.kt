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

// 长按手势照 COUI 2 的 OverlayContextMenu.kt（Apache-2.0，Copyright 2026 compose-coui-ui
// contributors，https://github.com/suqi8/coui）。
// Miuix 没有长按菜单；Zeta 的改动：菜单换成 AnchoredMenu（从内容的边上弹出，不从手指按下的地方）。

/** 宿主是否允许挂 Miuix 长按菜单；没有 Miuix `Scaffold` 的浮窗环境设为 false。 */
val LocalLongPressMenuEnabled = staticCompositionLocalOf { true }

/** 长按弹出菜单后，手指不松开继续滑动时无缝接管拖动的回调。 */
class LongPressDragHandler(
    /** 返回 true 表示接管本次拖动并立即收起菜单；[grabOffset] 是按下点相对本元素的坐标（像素）。 */
    val onStart: (grabOffset: Offset) -> Boolean,
    /** 拖动中每帧的位移增量（像素）。 */
    val onDrag: (delta: Offset) -> Unit,
    /** 拖动结束：[commit] 为 true 表示正常松手提交，false 表示手势被取消。 */
    val onEnd: (commit: Boolean) -> Unit,
)

/**
 * 长按 [content] 弹出 [entries] 的菜单（鼠标右键也弹），点一项就收起。手势在 Initial 阶段看，不吃掉普通的点按：内容自己的点击照常，按住不动满长按时长才弹菜单，
 * 这时整串触摸都归菜单，内容不会再收到点击。提供 [drag] 时，长按弹菜单后若手指不松开继续拖动，立即收起菜单并转入拖动。[enabled] 为 false 时（多选模式）不拦长按。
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
    // 手势处理活得比重组久，经 State 读这些并固定回调引用，避免每次重组分配闭包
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
            .contextMenuGesture(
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

private fun Modifier.contextMenuGesture(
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
                trackLongPressOrDrag(down.id, down.position, dragState, onDismissForDrag)
            }
        }
    }
}

/** 等待长按超时：期间手指未抬起、未被消费且未移出触摸容差则返回 true。 */
internal suspend fun AwaitPointerEventScope.awaitLongPress(down: PointerInputChange): Boolean =
    withTimeoutOrNull(viewConfiguration.longPressTimeoutMillis) {
        val slop = viewConfiguration.touchSlop
        var ended = false
        while (!ended) {
            val event = awaitPointerEvent(PointerEventPass.Initial)
            val change = event.changes.firstOrNull { it.id == down.id }
            ended =
                change == null ||
                    !change.pressed ||
                    change.isConsumed ||
                    (change.position - down.position).getDistance() > slop
        }
        true
    } == null

private suspend fun AwaitPointerEventScope.trackLongPressOrDrag(
    pointerId: PointerId,
    downPos: Offset,
    dragState: State<LongPressDragHandler?>,
    onDismissForDrag: () -> Unit,
) {
    val startPos = awaitDragStart(pointerId, downPos) ?: return
    val drag = dragState.value
    if (drag == null || !drag.onStart(downPos)) {
        consumeUntilUp()
        return
    }
    onDismissForDrag()
    val initialDelta = startPos - downPos
    if (initialDelta != Offset.Zero) drag.onDrag(initialDelta)
    trackDrag(pointerId, drag)
}

/** 长按菜单弹出后等待手指继续移动超过触摸容差；若直接松手或被取消则返回 null。 */
private suspend fun AwaitPointerEventScope.awaitDragStart(
    pointerId: PointerId,
    downPos: Offset,
): Offset? {
    val slop = viewConfiguration.touchSlop
    while (true) {
        val event = awaitPointerEvent(PointerEventPass.Initial)
        val change = event.changes.firstOrNull { it.id == pointerId }
        val canceled = change == null || change.isConsumed || !change.pressed
        val pos = change?.position
        event.changes.forEach { it.consume() }
        if (canceled || pos == null) return null
        if ((pos - downPos).getDistance() > slop) return pos
    }
}

/** 拖动开始后持续追踪位移增量，松手时提交，取消或协程中断时回滚。 */
private suspend fun AwaitPointerEventScope.trackDrag(
    pointerId: PointerId,
    drag: LongPressDragHandler,
) {
    var committed = false
    try {
        while (true) {
            val event = awaitPointerEvent(PointerEventPass.Initial)
            val change = event.changes.firstOrNull { it.id == pointerId }
            val canceled = change == null || change.isConsumed
            val delta = change?.positionChange() ?: Offset.Zero
            event.changes.forEach { it.consume() }
            if (canceled) return
            if (!change.pressed) {
                committed = true
                return
            }
            if (delta != Offset.Zero) drag.onDrag(delta)
        }
    } finally {
        drag.onEnd(committed)
    }
}

internal suspend fun AwaitPointerEventScope.consumeUntilUp() {
    while (true) {
        val event = awaitPointerEvent(PointerEventPass.Initial)
        event.changes.forEach { it.consume() }
        if (event.changes.none { it.pressed }) break
    }
}
