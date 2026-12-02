package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListItemInfo
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.TopBarTextButton
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import kotlin.math.abs
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 侧栏手动排序的「调整顺序」模式：顶栏换成标题和「完成」，每行行尾换成拖动手柄。
// 按住手柄即可在同组（「置顶」或「对话」）内拖动调整位置，靠近列表顶/底边缘时自动滚屏，松手提交一次 move。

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

/** 侧栏组内拖动排序状态：拖动期间在本地维护该组的预览顺序并紧贴手指偏移，松手后通过 [onCommit] 提交最终位移（只在同组内有效）。 */
internal class SessionReorderState(
    private val listState: LazyListState,
    private val onCommit: (group: List<SessionSummary>, fromIndex: Int, toIndex: Int) -> Unit,
) {
    /** 正在拖动的分组标识（`"pinned"` 或 `"chats"`），没在拖时为 null。 */
    var draggingGroup by mutableStateOf<String?>(null)
        private set

    /** 正在拖动的会话号，没在拖时为 null。 */
    var draggingId by mutableStateOf<String?>(null)
        private set

    /** 被拖动行相对其当前槽位的垂直像素偏移。 */
    var dragOffsetY by mutableFloatStateOf(0f)
        private set

    private var originalGroup: List<SessionSummary> = emptyList()
    private var previewGroup by mutableStateOf<List<SessionSummary>>(emptyList())
    private var startIndex by mutableIntStateOf(-1)
    private var currentIndex by mutableIntStateOf(-1)

    /** 渲染分组 [groupKey] 时使用的列表：若正在拖动该组则返回实时预览序，否则原样返回 [source]。 */
    fun displayList(groupKey: String, source: List<SessionSummary>): List<SessionSummary> =
        if (draggingGroup == groupKey && draggingId != null) previewGroup else source

    /** [sessionId] 是否正被手指拖着。 */
    fun isDragging(sessionId: String): Boolean = draggingId == sessionId

    /** 开始拖动 [groupKey] 组中的 [sessionId]。 */
    fun start(groupKey: String, group: List<SessionSummary>, sessionId: String) {
        val index = group.indexOfFirst { it.id == sessionId }
        if (group.size < 2 || index < 0) return
        draggingGroup = groupKey
        draggingId = sessionId
        originalGroup = group
        previewGroup = group
        startIndex = index
        currentIndex = index
        dragOffsetY = 0f
    }

    /** 拖动中累加垂直位移 [deltaY]（像素），并在越过同组相邻项中点时实时换位。 */
    fun dragBy(deltaY: Float) {
        val activeId = draggingId ?: return
        dragOffsetY += deltaY
        val visible = listState.layoutInfo.visibleItemsInfo
        val currentInfo = visible.firstOrNull { it.key == activeId } ?: return
        val groupIds = previewGroup.mapTo(HashSet()) { it.id }
        val target = findSwapTarget(visible, currentInfo, dragOffsetY, groupIds) ?: return
        val targetIndex = previewGroup.indexOfFirst { it.id == target.key }
        if (targetIndex < 0 || targetIndex == currentIndex) return
        swapPreview(currentIndex, targetIndex, target.offset - currentInfo.offset)
    }

    /** 靠近视口顶/底边界时的自动滚动速度（像素/帧）；不靠近边界或没在拖时返回 0。 */
    fun edgeScrollStep(edgeZonePx: Float): Float {
        val activeId = draggingId ?: return 0f
        val info = listState.layoutInfo
        val item = info.visibleItemsInfo.firstOrNull { it.key == activeId } ?: return 0f
        val draggedTop = item.offset + dragOffsetY
        val draggedBottom = draggedTop + item.size
        val topGap = info.viewportStartOffset + edgeZonePx - draggedTop
        val bottomGap = draggedBottom - (info.viewportEndOffset - edgeZonePx)
        return when {
            topGap > 0f && listState.canScrollBackward ->
                -((topGap / edgeZonePx).coerceIn(0f, 1f) * EdgeScrollMaxPxPerFrame)
            bottomGap > 0f && listState.canScrollForward ->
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

    /** 放弃本次拖动，恢复原位。 */
    fun cancel() {
        draggingGroup = null
        draggingId = null
        originalGroup = emptyList()
        previewGroup = emptyList()
        startIndex = -1
        currentIndex = -1
        dragOffsetY = 0f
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
    groupIds: Set<String>,
): LazyListItemInfo? {
    val draggedCenter = current.offset + dragOffsetY + current.size / 2f
    return visible.firstOrNull { other ->
        other.key != current.key &&
            other.key in groupIds &&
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
    LaunchedEffect(state.draggingId) {
        if (state.draggingId == null) return@LaunchedEffect
        while (state.draggingId != null) {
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

/** 行尾的拖动手柄：按住后无论手指略微横偏还是纯竖滑都由手柄接管纵向拖动，避免被外层侧栏横滑抢走。 */
@Composable
internal fun ReorderHandle(
    active: Boolean,
    dragKey: Any,
    onStart: () -> Unit,
    onDrag: (Float) -> Unit,
    onEnd: () -> Unit,
    onCancel: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val startNow by rememberUpdatedState(onStart)
    val dragNow by rememberUpdatedState(onDrag)
    val endNow by rememberUpdatedState(onEnd)
    val cancelNow by rememberUpdatedState(onCancel)
    Box(
        modifier =
            Modifier.size(width = 40.dp, height = 44.dp).pointerInput(dragKey) {
                detectDragGestures(
                    onDragStart = { startNow() },
                    onDragEnd = { endNow() },
                    onDragCancel = { cancelNow() },
                    onDrag = { change, dragAmount ->
                        change.consume()
                        dragNow(dragAmount.y)
                    },
                )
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
