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
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalClearTextSelection
import com.dzshzx.zeta.ui.components.LocalSelectionLongPressBlocker
import kotlin.math.abs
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
    val nonEmpty = remember(entries) { entries.filter { it.items.isNotEmpty() } }
    val canShow = active && nonEmpty.isNotEmpty()
    LongPressMenuHost(
        canShow = canShow,
        resolveEntries = { nonEmpty },
        modifier = modifier,
        drag = drag,
        content = content,
    )
}

/** 延迟构造菜单项的 [LongPressMenu]：未长按打开前不调用 [entries]，不挂载弹层；若求值后为空则安全忽略。 */
@Composable
fun LongPressMenu(
    entries: () -> List<MenuEntry>,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    drag: LongPressDragHandler? = null,
    content: @Composable () -> Unit,
) {
    val canShow = enabled && LocalLongPressMenuEnabled.current
    val latestEntries by rememberUpdatedState(entries)
    LongPressMenuHost(
        canShow = canShow,
        resolveEntries = { latestEntries().filter { it.items.isNotEmpty() } },
        modifier = modifier,
        drag = drag,
        content = content,
    )
}

@Composable
private fun LongPressMenuHost(
    canShow: Boolean,
    resolveEntries: () -> List<MenuEntry>,
    modifier: Modifier = Modifier,
    drag: LongPressDragHandler? = null,
    content: @Composable () -> Unit,
) {
    var expanded by remember { mutableStateOf(false) }
    var menuMounted by remember { mutableStateOf(false) }
    var resolvedEntries by remember { mutableStateOf<List<MenuEntry>>(emptyList()) }
    val hapticState = rememberUpdatedState(LocalHapticFeedback.current)
    val clearSelectionState = rememberUpdatedState(LocalClearTextSelection.current)
    val selectionBlockerState = rememberUpdatedState(LocalSelectionLongPressBlocker.current)
    val latestResolve = rememberUpdatedState(resolveEntries)
    val dragState = rememberUpdatedState(drag)
    val tryOpen =
        remember(hapticState, clearSelectionState, selectionBlockerState, latestResolve) {
            { pointerId: Long?, longPress: Boolean ->
                val items = latestResolve.value()
                if (items.isEmpty()) {
                    false
                } else {
                    if (longPress && pointerId != null) {
                        selectionBlockerState.value?.block(pointerId)
                    }
                    clearSelectionState.value?.invoke()
                    if (longPress) {
                        hapticState.value.performHapticFeedback(HapticFeedbackType.LongPress)
                    }
                    resolvedEntries = items
                    menuMounted = true
                    expanded = true
                    true
                }
            }
        }
    val onOpen =
        remember(tryOpen) {
            { pointerId: Long, longPress: Boolean ->
                tryOpen(pointerId, longPress)
                Unit
            }
        }
    val onDismiss = remember { { expanded = false } }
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
                                    tryOpen(null, false)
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
        if (menuMounted) {
            anchoredMenu(
                show = expanded,
                entries = resolvedEntries,
                onDismiss = onDismiss,
                alignEnd = false,
                onDismissFinished = {
                    menuMounted = false
                    resolvedEntries = emptyList()
                },
                animateInitialOpen = true,
            )
        }
    }
}

private fun Modifier.longPressMenuGesture(
    enabled: Boolean,
    onOpen: (pointerId: Long, longPress: Boolean) -> Unit,
    onDismissForDrag: () -> Unit,
    dragState: State<LongPressDragHandler?>,
): Modifier {
    if (!enabled) return this
    return pointerInput(Unit) {
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
            if (currentEvent.buttons.isSecondaryPressed) {
                down.consume()
                onOpen(down.id.value, false)
                consumeUntilUp()
                return@awaitEachGesture
            }
            if (!awaitLongPress(down)) return@awaitEachGesture
            onOpen(down.id.value, true)
            if (dragState.value == null) {
                consumeUntilUp()
            } else {
                handlePostLongPressDrag(down.id, down.position, dragState, onDismissForDrag)
            }
        }
    }
}

internal const val LongPressMicroJitterGuardDelayMs = 120L

internal const val LongPressMicroJitterStartFraction = 0.75f

internal const val LongPressMicroJitterRadiusMultiplier = 1.35f

internal enum class LongPressMoveDecision {
    Continue,
    ConsumeMicroJitter,
    Abort,
}

/**
 * 判定长按等待期内的手指位移：
 * - 按下初期（`< LongPressMicroJitterGuardDelayMs`）按常规 `touchSlop` 放行，确保立即横滑开抽屉与纵向滚动零延迟；
 * - 稳住蓄力进入长按保护期后，纵向超 `touchSlop` 立即放行垂直滚动；
 * - 极小位移（`< 0.75×touchSlop`）不消费，保证慢速点击在子控件 `Final` 阶段不被误取消；
 * - 当水平微抖逼近 `touchSlop`（`[0.75×, 1.35×]`）时消费该水平抖动，阻断外层抽屉劫持长按（P1-07）。
 */
internal fun classifyLongPressMove(
    elapsedMs: Long,
    totalDx: Float,
    totalDy: Float,
    stepDx: Float,
    stepDy: Float,
    touchSlop: Float,
): LongPressMoveDecision {
    val distSq = totalDx * totalDx + totalDy * totalDy
    val slopSq = touchSlop * touchSlop
    if (elapsedMs < LongPressMicroJitterGuardDelayMs) {
        return if (distSq > slopSq) LongPressMoveDecision.Abort else LongPressMoveDecision.Continue
    }
    if (abs(totalDy) > touchSlop) return LongPressMoveDecision.Abort
    val guardSlop = touchSlop * LongPressMicroJitterRadiusMultiplier
    if (distSq > guardSlop * guardSlop) return LongPressMoveDecision.Abort
    val nearSlop = abs(totalDx) >= touchSlop * LongPressMicroJitterStartFraction
    return if (nearSlop && abs(stepDx) > 0f && abs(stepDx) >= abs(stepDy)) {
        LongPressMoveDecision.ConsumeMicroJitter
    } else {
        LongPressMoveDecision.Continue
    }
}

/**
 * 在 Initial 阶段静默观察 [down] 是否保持按下直至达到长按超时；蓄力保护期内若出现轻微水平手抖， 在 Main
 * 阶段（晚于子按钮/链接、早于外层抽屉）消费该水平微抖，防止外层抽屉劫持长按且不破坏普通点击与纵向滚动。返回 true 表示长按成立。
 */
internal suspend fun AwaitPointerEventScope.awaitLongPress(down: PointerInputChange): Boolean {
    val slop = viewConfiguration.touchSlop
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
                val total = tracked.position - down.position
                val step = tracked.position - tracked.previousPosition
                when (
                    classifyLongPressMove(
                        elapsedMs = (tracked.uptimeMillis - down.uptimeMillis).coerceAtLeast(0L),
                        totalDx = total.x,
                        totalDy = total.y,
                        stepDx = step.x,
                        stepDy = step.y,
                        touchSlop = slop,
                    )
                ) {
                    LongPressMoveDecision.Abort -> return@withTimeoutOrNull
                    LongPressMoveDecision.Continue -> Unit
                    LongPressMoveDecision.ConsumeMicroJitter -> {
                        val mainChanges = awaitPointerEvent(PointerEventPass.Main).changes
                        for (i in mainChanges.indices) {
                            val mainChange = mainChanges[i]
                            if (mainChange.id == down.id && !mainChange.isConsumed) {
                                mainChange.consume()
                                break
                            }
                        }
                    }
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
    try {
        val firstMovePos = awaitDragSlop(pointerId, anchor) ?: return
        val handler = dragState.value ?: return
        if (!handler.onStart(anchor)) return
        onDismissForDrag()
        handler.onDrag(firstMovePos - anchor)
        runDragLoop(pointerId, handler)
    } finally {
        consumeRemainingIfPressed()
    }
}

private suspend fun AwaitPointerEventScope.awaitUnconsumedAndConsumeAll(
    pointerId: PointerId,
): PointerInputChange? {
    val changes = awaitPointerEvent(PointerEventPass.Initial).changes
    var tracked: PointerInputChange? = null
    for (i in changes.indices) {
        val change = changes[i]
        if (change.id == pointerId && !change.isConsumed) {
            tracked = change
        }
        change.consume()
    }
    return tracked
}

private suspend fun AwaitPointerEventScope.awaitDragSlop(
    pointerId: PointerId,
    anchor: Offset,
): Offset? {
    val slopSq = viewConfiguration.touchSlop * viewConfiguration.touchSlop
    while (true) {
        val tracked = awaitUnconsumedAndConsumeAll(pointerId) ?: return null
        if (!tracked.pressed) return null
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
            val tracked = awaitUnconsumedAndConsumeAll(pointerId) ?: return
            if (!tracked.pressed) {
                committed = true
                return
            }
            val delta = tracked.position - tracked.previousPosition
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
