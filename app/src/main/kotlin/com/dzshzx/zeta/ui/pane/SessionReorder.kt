package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListItemInfo
import androidx.compose.foundation.lazy.LazyListLayoutInfo
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.AwaitPointerEventScope
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerId
import androidx.compose.ui.input.pointer.PointerInputChange
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.onLongClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.paneBaseColor
import com.dzshzx.zeta.ui.components.miuix.paneCardColor
import kotlin.coroutines.cancellation.CancellationException
import kotlin.math.abs
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 侧栏手动排序的原地调序态：页面顶部、底部与分组标题保持不变，行尾也不显示拖动手柄。
// 进入调序态后，短长按任意可拖动会话行即可浮起并在同组（「置顶」或「对话」）内拖动换位，
// 轻滑依然正常滚动列表；拖动靠近列表顶/底边缘时在组内自动滚屏，松手提交一次 move。

private val EdgeScrollZone = 56.dp
private const val EdgeScrollMaxPxPerFrame = 18f
private const val DragRowScale = 1.02f

/** 调序态下按住整行触发浮起拖动的时长（短于系统默认长按，手感干脆且不干扰正常滚列表）。 */
internal const val ReorderHoldMillis = 250L

/**
 * 侧栏组内拖动排序状态：使用跨主机唯一键（[SessionSummary.pinKey]）标识会话，拖动期间在本地维护该组的预览顺序并紧贴手指偏移，松手后通过 [onCommit]
 * 提交最终位移（只在同组内有效）。
 */
internal class SessionReorderState(
    private val listState: LazyListState,
    private val onCommit: (group: List<SessionSummary>, fromIndex: Int, toIndex: Int) -> Unit,
) {
    /** 正在拖动的分组标识（`"pinned"` 或 `"chats"`），没在拖时为 null。 */
    var draggingGroup by mutableStateOf<String?>(null)
        private set

    /** 正在拖动的会话唯一键（[SessionSummary.pinKey]），没在拖时为 null。 */
    var draggingKey by mutableStateOf<String?>(null)
        private set

    /** 被拖动行相对其当前槽位的垂直像素偏移。 */
    var dragOffsetY by mutableFloatStateOf(0f)
        private set

    private var originalGroup: List<SessionSummary> = emptyList()
    private var groupKeys: Set<String> = emptySet()
    private var previewGroup by mutableStateOf<List<SessionSummary>>(emptyList())
    private var startIndex = -1
    private var currentIndex = -1

    /** 渲染分组 [groupKey] 时使用的列表：若正在拖动该组则返回实时预览序，否则原样返回 [source]。 */
    fun displayList(groupKey: String, source: List<SessionSummary>): List<SessionSummary> =
        if (draggingGroup == groupKey && draggingKey != null) previewGroup else source

    /** [sessionKey] 是否正被手指拖着。 */
    fun isDragging(sessionKey: String): Boolean = draggingKey == sessionKey

    /** 后台推送改变正在拖动分组的成员集合时取消本次拖动，避免拿着陈旧快照提交。 */
    fun syncGroupMembers(groupKey: String, source: List<SessionSummary>) {
        if (draggingGroup != groupKey || draggingKey == null) return
        val sameMembers = source.size == groupKeys.size && source.all { it.pinKey in groupKeys }
        if (!sameMembers) cancel()
    }

    /** 开始拖动 [groupKey] 组中的 [sessionKey]；已有手指在拖或条件不满足时返回 false，防止多指并发劫持。 */
    fun start(groupKey: String, group: List<SessionSummary>, sessionKey: String): Boolean {
        if (draggingKey != null) return false
        val index = group.indexOfFirst { it.pinKey == sessionKey }
        if (group.size < 2 || index < 0) return false
        draggingGroup = groupKey
        draggingKey = sessionKey
        originalGroup = group
        groupKeys = group.mapTo(HashSet(group.size)) { it.pinKey }
        previewGroup = group
        startIndex = index
        currentIndex = index
        dragOffsetY = 0f
        return true
    }

    /** 拖动中累加垂直位移 [deltaY]（像素），并在越过同组相邻项中点时实时换位；等待上一轮换位完成排版前不重复换位。 */
    fun dragBy(deltaY: Float, sessionKey: String? = draggingKey) {
        val activeKey = draggingKey ?: return
        if (sessionKey != activeKey) return
        dragOffsetY += deltaY
        val visible = listState.layoutInfo.visibleItemsInfo
        val currentInfo = visible.firstOrNull { it.key == activeKey } ?: return
        if (!layoutMatchesPreview(visible)) return
        val target = findSwapTarget(visible, currentInfo, dragOffsetY, groupKeys) ?: return
        val targetIndex = previewGroup.indexOfFirst { it.pinKey == target.key }
        if (targetIndex < 0 || targetIndex == currentIndex) return
        swapPreview(currentIndex, targetIndex, target.offset - currentInfo.offset)
    }

    /** 靠近视口顶/底边界时的自动滚动速度（像素/帧），受当前分组边界限制，避免滚进另一组或把拖动项滚出视口。 */
    fun edgeScrollStep(edgeZonePx: Float): Float {
        val activeKey = draggingKey ?: return 0f
        if (previewGroup.isEmpty()) return 0f
        val info = listState.layoutInfo
        val item = info.visibleItemsInfo.firstOrNull { it.key == activeKey } ?: return 0f
        val draggedTop = item.offset + dragOffsetY
        val draggedBottom = draggedTop + item.size
        val topGap = info.viewportStartOffset + edgeZonePx - draggedTop
        val bottomGap = draggedBottom - (info.viewportEndOffset - edgeZonePx)
        return when {
            topGap > 0f && canScrollGroupBackward(info) ->
                -((topGap / edgeZonePx).coerceIn(0f, 1f) * EdgeScrollMaxPxPerFrame)
            bottomGap > 0f && canScrollGroupForward(info) ->
                (bottomGap / edgeZonePx).coerceIn(0f, 1f) * EdgeScrollMaxPxPerFrame
            else -> 0f
        }
    }

    /** 仅当 [sessionKey] 是当前拖动项时提交移动并清零拖动状态。 */
    fun finish(sessionKey: String) {
        if (draggingKey != sessionKey) return
        val group = originalGroup
        val from = startIndex
        val to = currentIndex
        cancel()
        if (from >= 0 && to >= 0 && from != to) {
            onCommit(group, from, to)
        }
    }

    /** 仅当 [sessionKey] 正被拖着时清理状态（行离开组合被取消协程时兜底，防止状态锁死）。 */
    fun cancelIfDragging(sessionKey: String) {
        if (draggingKey == sessionKey) cancel()
    }

    /** 一步把 [group] 中的 [sessionKey] 移动 [delta] 格（-1 上移，+1 下移），供读屏等无障碍操作使用。 */
    fun moveStep(group: List<SessionSummary>, sessionKey: String, delta: Int): Boolean {
        if (draggingKey != null) return false
        val from = group.indexOfFirst { it.pinKey == sessionKey }
        val to = from + delta
        if (from < 0 || to !in group.indices) return false
        onCommit(group, from, to)
        return true
    }

    /** 放弃本次拖动，恢复原位。 */
    fun cancel() {
        draggingGroup = null
        draggingKey = null
        originalGroup = emptyList()
        groupKeys = emptySet()
        previewGroup = emptyList()
        startIndex = -1
        currentIndex = -1
        dragOffsetY = 0f
    }

    private fun layoutMatchesPreview(visible: List<LazyListItemInfo>): Boolean {
        var expected = -1
        for (item in visible) {
            if (item.key !in groupKeys) continue
            if (expected < 0) {
                expected = previewGroup.indexOfFirst { it.pinKey == item.key }
                if (expected < 0) return false
            } else if (expected >= previewGroup.size || previewGroup[expected].pinKey != item.key) {
                return false
            }
            expected++
        }
        return expected >= 0
    }

    private fun canScrollGroupBackward(info: LazyListLayoutInfo): Boolean {
        if (!listState.canScrollBackward) return false
        val firstKey = previewGroup.first().pinKey
        val firstItem = info.visibleItemsInfo.firstOrNull { it.key == firstKey } ?: return true
        return firstItem.offset < info.viewportStartOffset
    }

    private fun canScrollGroupForward(info: LazyListLayoutInfo): Boolean {
        if (!listState.canScrollForward) return false
        val lastKey = previewGroup.last().pinKey
        val lastItem = info.visibleItemsInfo.firstOrNull { it.key == lastKey } ?: return true
        return lastItem.offset + lastItem.size > info.viewportEndOffset
    }

    private fun swapPreview(from: Int, to: Int, offsetShiftPx: Int) {
        val next = previewGroup.toMutableList()
        val moving = next.removeAt(from)
        next.add(to, moving)
        previewGroup = next
        currentIndex = to
        // 锁定当前滚动索引，阻止 LazyColumn 追随首可见项的 key 跳滚把拖动行挤出视口
        listState.requestScrollToItem(
            listState.firstVisibleItemIndex,
            listState.firstVisibleItemScrollOffset,
        )
        // 槽位移动后把相同的像素位移从 dragOffsetY 里扣掉，保持卡片紧贴手指不跳动
        dragOffsetY -= offsetShiftPx
    }
}

/** 找出被拖行按 [dragOffsetY] 移到新中心后落入的同组另一项；拖出同组可见边界时退化命中对应边界项，避免边缘滚屏把拖动行滚出视口。 */
internal fun findSwapTarget(
    visible: List<LazyListItemInfo>,
    current: LazyListItemInfo,
    dragOffsetY: Float,
    groupKeys: Set<String>,
): LazyListItemInfo? {
    val draggedCenter = current.offset + dragOffsetY + current.size / 2f
    var firstInGroup: LazyListItemInfo? = null
    var lastInGroup: LazyListItemInfo? = null
    for (item in visible) {
        if (item.key !in groupKeys) continue
        if (firstInGroup == null) firstInGroup = item
        lastInGroup = item
        if (
            item.key != current.key &&
                draggedCenter in item.offset.toFloat()..(item.offset + item.size).toFloat()
        ) {
            return item
        }
    }
    return when {
        dragOffsetY > 0f &&
            lastInGroup != null &&
            lastInGroup.key != current.key &&
            draggedCenter > lastInGroup.offset + lastInGroup.size -> lastInGroup
        dragOffsetY < 0f &&
            firstInGroup != null &&
            firstInGroup.key != current.key &&
            draggedCenter < firstInGroup.offset -> firstInGroup
        else -> null
    }
}

/** 记住 [SessionReorderState]，并在拖动行靠近视口边缘时按帧平滑滚动列表。 */
@Composable
internal fun rememberSessionReorderState(
    listState: LazyListState,
    onCommit: (group: List<SessionSummary>, fromIndex: Int, toIndex: Int) -> Unit,
): SessionReorderState {
    val latestCommit by rememberUpdatedState(onCommit)
    val state =
        remember(listState) {
            SessionReorderState(listState) { group, from, to -> latestCommit(group, from, to) }
        }
    val edgeZonePx = with(LocalDensity.current) { EdgeScrollZone.toPx() }
    LaunchedEffect(state.draggingKey) {
        if (state.draggingKey == null) return@LaunchedEffect
        while (state.draggingKey != null) {
            withFrameNanos {}
            val step = state.edgeScrollStep(edgeZonePx)
            if (abs(step) > 0.5f) {
                val consumed = listState.scrollBy(step)
                if (abs(consumed) > 0.5f) state.dragBy(consumed)
            }
        }
    }
    return state
}

private class ReorderRowLook(
    val elevation: Dp,
    val zIndex: Float,
    val background: Color,
    val ringColor: Color,
)

@Composable
private fun reorderRowLook(dragging: Boolean, selected: Boolean): ReorderRowLook {
    val colors = MiuixTheme.colorScheme
    return when {
        dragging -> ReorderRowLook(6.dp, 1f, paneBaseColor(), paneBaseColor())
        selected -> ReorderRowLook(0.dp, 0f, paneCardColor(), paneCardColor())
        else -> ReorderRowLook(0.dp, 0f, Color.Transparent, paneBaseColor())
    }
}

/** 调序态下的行容器：复用常态 [SessionRowSurface]，可拖动分组内的整行支持短长按浮起拖动，拖动每帧只改 graphicsLayer 偏移和缩放，不触发重组。 */
@Composable
internal fun ReorderableRowFrame(
    state: SessionReorderState,
    groupKey: String,
    group: List<SessionSummary>,
    sessionKey: String,
    canDrag: Boolean,
    selected: Boolean,
    modifier: Modifier = Modifier,
    content: @Composable RowScope.(dragging: Boolean, ringColor: Color) -> Unit,
) {
    val dragging = state.isDragging(sessionKey)
    val look = reorderRowLook(dragging, selected)
    val haptic = LocalHapticFeedback.current
    val startNow by rememberUpdatedState {
        val started = state.start(groupKey, group, sessionKey)
        if (started) haptic.performHapticFeedback(HapticFeedbackType.LongPress)
        started
    }
    val latestGroup by rememberUpdatedState(group)
    val rowHint = Strings.sidebarReorderRow()
    val moveUpLabel = Strings.sidebarMoveUp()
    val moveDownLabel = Strings.sidebarMoveDown()
    Box(
        modifier =
            modifier
                .fillMaxWidth()
                .zIndex(look.zIndex)
                .graphicsLayer {
                    translationY = if (dragging) state.dragOffsetY else 0f
                    val scale = if (dragging) DragRowScale else 1f
                    scaleX = scale
                    scaleY = scale
                }
                .padding(horizontal = PaneHorizontalPadding, vertical = SessionRowVerticalMargin),
    ) {
        SessionRowSurface(
            background = look.background,
            elevation = look.elevation,
            modifier =
                Modifier.reorderRowSemantics(
                        canDrag = canDrag,
                        rowHint = rowHint,
                        state = state,
                        group = latestGroup,
                        sessionKey = sessionKey,
                        moveUpLabel = moveUpLabel,
                        moveDownLabel = moveDownLabel,
                    )
                    .reorderRowDrag(
                        enabled = canDrag,
                        state = state,
                        sessionKey = sessionKey,
                        onStart = { startNow() },
                    ),
        ) {
            content(dragging, look.ringColor)
        }
    }
}

private fun Modifier.reorderRowSemantics(
    canDrag: Boolean,
    rowHint: String,
    state: SessionReorderState,
    group: List<SessionSummary>,
    sessionKey: String,
    moveUpLabel: String,
    moveDownLabel: String,
): Modifier {
    val actions =
        if (canDrag) {
            reorderCustomActions(state, group, sessionKey, moveUpLabel, moveDownLabel)
        } else {
            emptyList()
        }
    return semantics(mergeDescendants = true) {
        if (canDrag) {
            onLongClick(label = rowHint, action = null)
            if (actions.isNotEmpty()) customActions = actions
        }
    }
}

private fun reorderCustomActions(
    state: SessionReorderState,
    group: List<SessionSummary>,
    sessionKey: String,
    moveUpLabel: String,
    moveDownLabel: String,
): List<CustomAccessibilityAction> {
    val index = group.indexOfFirst { it.pinKey == sessionKey }
    if (index < 0 || group.size < 2) return emptyList()
    return buildList(2) {
        if (index > 0) {
            add(CustomAccessibilityAction(moveUpLabel) { state.moveStep(group, sessionKey, -1) })
        }
        if (index < group.lastIndex) {
            add(CustomAccessibilityAction(moveDownLabel) { state.moveStep(group, sessionKey, 1) })
        }
    }
}

/** 整行短长按拖动修饰符：静止按住满 [ReorderHoldMillis] 且成功拿到拖动权后接管手势并消费移动事件，之前滑动则放手给列表滚动或侧栏收起。 */
private fun Modifier.reorderRowDrag(
    enabled: Boolean,
    state: SessionReorderState,
    sessionKey: String,
    onStart: () -> Boolean,
): Modifier {
    if (!enabled) return this
    return pointerInput(state, sessionKey) {
        try {
            awaitEachGesture {
                val down = awaitFirstDown(requireUnconsumed = false)
                if (!awaitReorderHold(down, state)) return@awaitEachGesture
                if (!onStart()) return@awaitEachGesture
                trackReorderDrag(down.id, sessionKey, state)
            }
        } finally {
            state.cancelIfDragging(sessionKey)
        }
    }
}

/** 等待按住满 [ReorderHoldMillis]；期间松手、已有别的行在拖、多指触控、已被消费或位移超过触摸阈值即放弃本次拖动。 */
private suspend fun AwaitPointerEventScope.awaitReorderHold(
    down: PointerInputChange,
    state: SessionReorderState,
): Boolean {
    if (state.draggingKey != null) return false
    val slop = viewConfiguration.touchSlop
    val aborted =
        withTimeoutOrNull(ReorderHoldMillis) {
            while (true) {
                val event = awaitPointerEvent(PointerEventPass.Main)
                val change = event.changes.firstOrNull { it.id == down.id }
                val moved = change != null && (change.position - down.position).getDistance() > slop
                val invalid =
                    state.draggingKey != null ||
                        change == null ||
                        !change.pressed ||
                        change.isConsumed ||
                        event.changes.count { it.pressed } > 1 ||
                        moved
                if (invalid) return@withTimeoutOrNull true
            }
        }
    return aborted == null && state.draggingKey == null
}

/** 浮起后的持续拖动追踪：消费全部位移与其他指针事件避免外层列表滚动或第二指干扰，正常抬起提交、取消回位。 */
private suspend fun AwaitPointerEventScope.trackReorderDrag(
    pointerId: PointerId,
    sessionKey: String,
    state: SessionReorderState,
) {
    try {
        while (true) {
            val event = awaitPointerEvent(PointerEventPass.Main)
            consumeOtherPointers(event.changes, pointerId)
            val change = event.changes.firstOrNull { it.id == pointerId }
            if (change == null || change.isConsumed) {
                state.cancelIfDragging(sessionKey)
                return
            }
            if (!change.pressed) {
                change.consume()
                state.finish(sessionKey)
                return
            }
            if (change.positionChanged()) {
                val deltaY = change.positionChange().y
                change.consume()
                if (deltaY != 0f) state.dragBy(deltaY, sessionKey)
            }
        }
    } catch (e: CancellationException) {
        state.cancelIfDragging(sessionKey)
        throw e
    }
}

private fun consumeOtherPointers(changes: List<PointerInputChange>, pointerId: PointerId) {
    for (other in changes) {
        if (other.id != pointerId) other.consume()
    }
}
