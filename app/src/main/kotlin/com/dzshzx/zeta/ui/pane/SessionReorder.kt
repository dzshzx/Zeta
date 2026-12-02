package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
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
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.conversationPaneContainerColor
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.TopBarTextButton
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import kotlin.math.abs
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 侧栏手动排序的「调整顺序」模式：顶栏换成标题和「完成」，每行行尾换成拖动手柄。
// 按住手柄即可在同组（「置顶」或「对话」）内拖动调整位置，靠近列表顶/底边缘时在组内自动滚屏，松手提交一次 move。

private val EdgeScrollZone = 56.dp
private const val EdgeScrollMaxPxPerFrame = 18f

/** 调整顺序模式的顶部栏：标题和右侧「完成」。 */
@Composable
internal fun ReorderHeader(onDone: () -> Unit) {
    Row(
        modifier = Modifier.fillMaxWidth().height(56.dp).padding(start = 20.dp, end = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = Strings.sidebarReorder(),
            style = MiuixTheme.textStyles.title4.copy(fontWeight = FontWeight.SemiBold),
            color = MiuixTheme.colorScheme.onBackground,
            maxLines = 1,
            modifier = Modifier.weight(1f),
        )
        TopBarTextButton(text = Strings.commonDone(), onClick = onDone)
    }
}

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

    /** 仅当 [sessionKey] 正被拖着时清理状态（手柄离开组合被取消协程时兜底，防止状态锁死）。 */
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
private fun reorderRowLook(dragging: Boolean): ReorderRowLook {
    val surface = MiuixTheme.colorScheme.surface
    return if (dragging) ReorderRowLook(6.dp, 1f, surface, surface)
    else ReorderRowLook(0.dp, 0f, Color.Transparent, conversationPaneContainerColor())
}

/** 调整顺序模式下的行容器：封装浮起视觉、延迟读取的 `translationY`（拖动每帧不触发重组）、触感反馈与行尾拖动手柄；调用方经 [content] 渲染行主体内容。 */
@Composable
internal fun ReorderableRowFrame(
    state: SessionReorderState,
    groupKey: String,
    group: List<SessionSummary>,
    sessionKey: String,
    canDrag: Boolean,
    horizontalMargin: Dp,
    startPadding: Dp,
    modifier: Modifier = Modifier,
    content: @Composable RowScope.(dragging: Boolean, ringColor: Color) -> Unit,
) {
    val dragging = state.isDragging(sessionKey)
    val look = reorderRowLook(dragging)
    val shape = remember { SquircleShape(16.dp) }
    val haptic = LocalHapticFeedback.current
    Box(
        modifier =
            modifier
                .fillMaxWidth()
                .zIndex(look.zIndex)
                .graphicsLayer { translationY = if (dragging) state.dragOffsetY else 0f }
                .padding(horizontal = horizontalMargin, vertical = 1.5.dp),
    ) {
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .heightIn(min = 44.dp)
                    .shadow(look.elevation, shape)
                    .clip(shape)
                    .background(look.background)
                    .padding(
                        start = startPadding,
                        end = if (canDrag) 4.dp else startPadding,
                        top = 10.dp,
                        bottom = 10.dp,
                    ),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            content(dragging, look.ringColor)
            if (canDrag) {
                ReorderHandle(
                    active = dragging,
                    dragKey = sessionKey,
                    onStart = {
                        haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                        state.start(groupKey, group, sessionKey)
                    },
                    onDrag = state::dragBy,
                    onEnd = state::finish,
                    onCancel = state::cancel,
                    onDisposed = { state.cancelIfDragging(sessionKey) },
                )
            }
        }
    }
}

/** 行尾的拖动手柄：按住后无论手指略微横偏还是纯竖滑都由手柄接管纵向拖动，避免被外层侧栏横滑抢走；离开组合时通过 finally 兜底清理拖动状态。 */
@Composable
private fun ReorderHandle(
    active: Boolean,
    dragKey: Any,
    onStart: () -> Unit,
    onDrag: (Float) -> Unit,
    onEnd: () -> Unit,
    onCancel: () -> Unit,
    onDisposed: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val startNow by rememberUpdatedState(onStart)
    val dragNow by rememberUpdatedState(onDrag)
    val endNow by rememberUpdatedState(onEnd)
    val cancelNow by rememberUpdatedState(onCancel)
    val disposedNow by rememberUpdatedState(onDisposed)
    Box(
        modifier =
            Modifier.size(width = 40.dp, height = 44.dp).pointerInput(dragKey) {
                try {
                    detectDragGestures(
                        onDragStart = { startNow() },
                        onDragEnd = { endNow() },
                        onDragCancel = { cancelNow() },
                        onDrag = { change, dragAmount ->
                            change.consume()
                            dragNow(dragAmount.y)
                        },
                    )
                } finally {
                    disposedNow()
                }
            },
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            imageVector = ZetaIcons.DragHandle,
            contentDescription = Strings.sidebarReorderHandle(),
            modifier = Modifier.size(18.dp),
            tint = if (active) colors.primary else colors.onSurfaceVariantSummary,
        )
    }
}
