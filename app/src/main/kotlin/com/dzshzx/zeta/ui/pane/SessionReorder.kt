package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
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
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.conversationPaneContainerColor
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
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
    private var groupBaseLazyIndex = -1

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

    /** 开始拖动 [groupKey] 组中的 [sessionKey]（已有手指在拖时忽略，防止多指并发覆盖）。 */
    fun start(groupKey: String, group: List<SessionSummary>, sessionKey: String) {
        if (draggingKey != null) return
        val index = group.indexOfFirst { it.pinKey == sessionKey }
        if (group.size < 2 || index < 0) return
        val visibleItem = listState.layoutInfo.visibleItemsInfo.firstOrNull { it.key == sessionKey }
        draggingGroup = groupKey
        draggingKey = sessionKey
        originalGroup = group
        groupKeys = group.mapTo(HashSet(group.size)) { it.pinKey }
        previewGroup = group
        startIndex = index
        currentIndex = index
        groupBaseLazyIndex = visibleItem?.let { it.index - index } ?: -1
        dragOffsetY = 0f
    }

    /** 拖动中累加垂直位移 [deltaY]（像素），并在越过同组相邻项中点时实时换位；等待上一轮换位完成排版前不重复换位。 */
    fun dragBy(deltaY: Float) {
        val activeKey = draggingKey ?: return
        dragOffsetY += deltaY
        val visible = listState.layoutInfo.visibleItemsInfo
        val currentInfo = visible.firstOrNull { it.key == activeKey } ?: return
        if (groupBaseLazyIndex >= 0 && currentInfo.index != groupBaseLazyIndex + currentIndex) {
            return
        }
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

    /** 松手提交移动并清零拖动状态。 */
    fun finish() {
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

    /** 放弃本次拖动，恢复原位。 */
    fun cancel() {
        draggingGroup = null
        draggingKey = null
        originalGroup = emptyList()
        groupKeys = emptySet()
        previewGroup = emptyList()
        startIndex = -1
        currentIndex = -1
        groupBaseLazyIndex = -1
        dragOffsetY = 0f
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
        // 槽位移动后把相同的像素位移从 dragOffsetY 里扣掉，保持卡片紧贴手指不跳动
        dragOffsetY -= offsetShiftPx
    }
}

/** 找出被拖行按 [dragOffsetY] 移到新中心后落入的同组另一项；没越过任何项时返回 null。 */
internal fun findSwapTarget(
    visible: List<LazyListItemInfo>,
    current: LazyListItemInfo,
    dragOffsetY: Float,
    groupKeys: Set<String>,
): LazyListItemInfo? {
    val draggedCenter = current.offset + dragOffsetY + current.size / 2f
    return visible.firstOrNull { other ->
        other.key != current.key &&
            other.key in groupKeys &&
            draggedCenter >= other.offset &&
            draggedCenter <= other.offset + other.size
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
        dragging -> ReorderRowLook(6.dp, 1f, colors.surface, colors.surface)
        selected -> ReorderRowLook(0.dp, 0f, colors.surfaceContainer, colors.surfaceContainer)
        else -> ReorderRowLook(0.dp, 0f, Color.Transparent, conversationPaneContainerColor())
    }
}

/** 调序态下的行容器：外观与常态会话行一致，可拖动分组内的整行支持短长按浮起拖动，拖动每帧只改 graphicsLayer 偏移和缩放，不触发重组。 */
@Composable
internal fun ReorderableRowFrame(
    state: SessionReorderState,
    groupKey: String,
    group: List<SessionSummary>,
    sessionKey: String,
    canDrag: Boolean,
    selected: Boolean,
    horizontalMargin: Dp,
    horizontalPadding: Dp,
    modifier: Modifier = Modifier,
    content: @Composable RowScope.(dragging: Boolean, ringColor: Color) -> Unit,
) {
    val dragging = state.isDragging(sessionKey)
    val look = reorderRowLook(dragging, selected)
    val shape = remember { SquircleShape(16.dp) }
    val haptic = LocalHapticFeedback.current
    val startNow by rememberUpdatedState {
        haptic.performHapticFeedback(HapticFeedbackType.LongPress)
        state.start(groupKey, group, sessionKey)
    }
    val dragNow by rememberUpdatedState(state::dragBy)
    val endNow by rememberUpdatedState(state::finish)
    val cancelNow by rememberUpdatedState(state::cancel)
    val disposedNow by rememberUpdatedState { state.cancelIfDragging(sessionKey) }
    val rowHint = Strings.sidebarReorderRow()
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
                .padding(horizontal = horizontalMargin, vertical = 1.5.dp),
    ) {
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .heightIn(min = 44.dp)
                    .shadow(look.elevation, shape)
                    .clip(shape)
                    .background(look.background)
                    .semantics { if (canDrag) stateDescription = rowHint }
                    .reorderRowDrag(
                        enabled = canDrag,
                        dragKey = sessionKey,
                        onStart = { startNow() },
                        onDrag = { dragNow(it) },
                        onEnd = { endNow() },
                        onCancel = { cancelNow() },
                        onDisposed = { disposedNow() },
                    )
                    .padding(horizontal = horizontalPadding, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            content(dragging, look.ringColor)
        }
    }
}

/** 整行短长按拖动修饰符：静止按住满 [ReorderHoldMillis] 后接管手势并消费移动事件，之前滑动则放手给列表滚动或侧栏收起。 */
private fun Modifier.reorderRowDrag(
    enabled: Boolean,
    dragKey: Any,
    onStart: () -> Unit,
    onDrag: (Float) -> Unit,
    onEnd: () -> Unit,
    onCancel: () -> Unit,
    onDisposed: () -> Unit,
): Modifier {
    if (!enabled) return this
    return pointerInput(dragKey) {
        try {
            awaitEachGesture {
                val down = awaitFirstDown(requireUnconsumed = false)
                if (!awaitReorderHold(down)) return@awaitEachGesture
                onStart()
                trackReorderDrag(down.id, onDrag, onEnd, onCancel)
            }
        } finally {
            onDisposed()
        }
    }
}

/** 等待按住满 [ReorderHoldMillis]；期间松手、多指触控、已被消费或位移超过触摸阈值即放弃本次拖动。 */
private suspend fun AwaitPointerEventScope.awaitReorderHold(down: PointerInputChange): Boolean {
    val slop = viewConfiguration.touchSlop
    val aborted =
        withTimeoutOrNull(ReorderHoldMillis) {
            while (true) {
                val event = awaitPointerEvent(PointerEventPass.Main)
                val change = event.changes.firstOrNull { it.id == down.id }
                val moved = change != null && (change.position - down.position).getDistance() > slop
                val invalid =
                    change == null ||
                        !change.pressed ||
                        change.isConsumed ||
                        event.changes.count { it.pressed } > 1 ||
                        moved
                if (invalid) return@withTimeoutOrNull true
            }
        }
    return aborted == null
}

/** 浮起后的持续拖动追踪：消费全部位移避免外层列表滚动或侧栏横滑抢走手势，松手提交、取消回位。 */
private suspend fun AwaitPointerEventScope.trackReorderDrag(
    pointerId: PointerId,
    onDrag: (Float) -> Unit,
    onEnd: () -> Unit,
    onCancel: () -> Unit,
) {
    try {
        while (true) {
            val event = awaitPointerEvent(PointerEventPass.Main)
            val change = event.changes.firstOrNull { it.id == pointerId }
            if (change == null || !change.pressed) {
                change?.consume()
                onEnd()
                return
            }
            if (change.positionChanged()) {
                val deltaY = change.positionChange().y
                change.consume()
                if (deltaY != 0f) onDrag(deltaY)
            }
        }
    } catch (e: CancellationException) {
        onCancel()
        throw e
    }
}
