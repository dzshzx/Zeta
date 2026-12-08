package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.systemBars
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyListItemInfo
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
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.ui.components.miuix.CardSurfaceShape
import com.dzshzx.zeta.ui.components.miuix.glassFloatSurface
import kotlin.math.abs
import kotlin.math.roundToInt

// 侧栏全局手动排序拖动状态与视觉：
// 长按弹出菜单后，手指不松开直接上下拖动即收起菜单并浮起完整一行的液态玻璃卡片，原槽位留空、其余会话实时平滑让位；
// 跨过「置顶 / 对话」分界线时直接实时滑入目标组（原本无置顶时拖到「对话」标题上方即自动现出「置顶」组），所见即所得。

internal const val PinnedHeaderKey = "h-pinned"
internal const val ChatsHeaderKey = "h-chats"

private val EdgeScrollZone = 56.dp
private const val EdgeScrollMaxPxPerFrame = 18f
private const val DragOverlayScale = 1.02f

private data class SessionHit(
    val item: LazyListItemInfo,
    val pinned: Boolean,
    val index: Int,
)

/** 侧栏全局手动排序拖动状态：维护「置顶」与「对话」两组的实时让位预览，支持同组调序与跨组拖进/拖出置顶，并排除仅存于本地的远端定位会话。 */
internal class SessionReorderState(
    private val listState: LazyListState,
    private val onMove:
        (
            session: SessionSummary,
            target: SessionSummary?,
            targetPinned: Boolean,
            below: Boolean,
        ) -> Unit,
) {
    /** 正在拖动的会话；未在拖动时为 null。 */
    var draggingSession by mutableStateOf<SessionSummary?>(null)
        private set

    /** 正在拖动的会话唯一键（[SessionSummary.pinKey]），没在拖时为 null。 */
    val draggingKey: String?
        get() = draggingSession?.pinKey

    /** 手指当前在侧栏容器里的纵坐标（像素）。 */
    var pointerYInPane by mutableFloatStateOf(0f)
        private set

    /** 按下点相对被拖行顶部的纵向偏移（像素），让液态玻璃浮卡稳贴手指不跳动。 */
    private var grabOffsetY by mutableFloatStateOf(0f)

    /** 完整一行液态玻璃浮卡顶部相对侧栏容器顶部的纵坐标（像素）。 */
    val floatingTopY: Float
        get() = pointerYInPane - grabOffsetY

    /** 列表是否停在最顶部（供浮卡上边界夹紧时给首个分组标题留白）。 */
    val atTop: Boolean
        get() = !listState.canScrollBackward

    private var originalPinned = false
    private var originalIndex = -1
    private var currentInPinned = false
    private var currentIndex = -1
    private var allKeys: Set<String> = emptySet()
    private var excludedKeys by mutableStateOf<Set<String>>(emptySet())
    private var previewKeys: List<String> = emptyList()
    private var pinnedIndex: Map<String, Int> = emptyMap()
    private var chatsIndex: Map<String, Int> = emptyMap()
    private var placementDirty = false
    private var previewPinned by mutableStateOf<List<SessionSummary>>(emptyList())
    private var previewChats by mutableStateOf<List<SessionSummary>>(emptyList())
    private var sourcePinned: List<SessionSummary> = emptyList()
    private var sourceChats: List<SessionSummary> = emptyList()
    private var farPinned: List<SessionSummary> = emptyList()
    private var farChats: List<SessionSummary> = emptyList()

    /** 上次手指移动时列表排版尚未跟上实时预览，需在下一帧排版落稳后补算落位。 */
    val hasPendingPlacement: Boolean
        get() = placementDirty

    /** [pinKey] 是否属于中枢主列表、允许参与拖动和无障碍调序（仅存于本地定位的会话返回 false）。 */
    fun canReorder(pinKey: String): Boolean = pinKey !in excludedKeys

    /** 渲染「置顶」组时使用的列表：拖动中返回实时预览（保留尾部的不可重排定位项），常态原样返回 [source]。 */
    fun displayPinned(source: List<SessionSummary>): List<SessionSummary> =
        if (draggingSession == null) source
        else if (farPinned.isEmpty()) previewPinned else previewPinned + farPinned

    /** 渲染「对话」组时使用的列表：拖动中返回实时预览（保留尾部的不可重排定位项），常态原样返回 [source]。 */
    fun displayChats(source: List<SessionSummary>): List<SessionSummary> =
        if (draggingSession == null) source
        else if (farChats.isEmpty()) previewChats else previewChats + farChats

    /** [sessionKey] 是否正被手指拖着（原槽位隐身留空，由顶层液态玻璃卡片承载视觉）。 */
    fun isDragging(sessionKey: String): Boolean = draggingKey == sessionKey

    /** 同步当前置顶组、对话组与仅存于本地的远端定位键集合；拖动中可排序成员集合发生外部变化时取消拖动，避免拿着陈旧快照提交。 */
    fun syncGroups(
        pinned: List<SessionSummary>,
        chats: List<SessionSummary>,
        farKeys: Set<String> = emptySet(),
    ) {
        excludedKeys = farKeys
        val (farP, reorderPinned) =
            if (farKeys.isEmpty()) emptyList<SessionSummary>() to pinned
            else pinned.partition { it.pinKey in farKeys }
        val (farC, reorderChats) =
            if (farKeys.isEmpty()) emptyList<SessionSummary>() to chats
            else chats.partition { it.pinKey in farKeys }
        sourcePinned = reorderPinned
        sourceChats = reorderChats
        farPinned = farP
        farChats = farC
        if (draggingSession == null) return
        val total = reorderPinned.size + reorderChats.size
        val sameMembers =
            total == allKeys.size &&
                reorderPinned.all { it.pinKey in allKeys } &&
                reorderChats.all { it.pinKey in allKeys }
        if (!sameMembers) cancel()
    }

    /** 开始拖动 [session]；[grabY] 是按下点相对该行顶部的纵坐标（像素）。 */
    fun start(session: SessionSummary, pinned: Boolean, grabY: Float): Boolean {
        if (draggingSession != null) return false
        val group = if (pinned) sourcePinned else sourceChats
        val index = group.indexOfFirst { it.pinKey == session.pinKey }
        if (index < 0) return false
        val info = listState.layoutInfo
        val item = info.visibleItemsInfo.firstOrNull { it.key == session.pinKey } ?: return false
        draggingSession = session
        originalPinned = pinned
        originalIndex = index
        currentInPinned = pinned
        currentIndex = index
        previewPinned = sourcePinned
        previewChats = sourceChats
        allKeys =
            HashSet<String>(sourcePinned.size + sourceChats.size).apply {
                sourcePinned.forEach { add(it.pinKey) }
                sourceChats.forEach { add(it.pinKey) }
            }
        rebuildPreviewMeta()
        grabOffsetY = grabY.coerceIn(0f, item.size.toFloat())
        pointerYInPane = info.beforeContentPadding + item.offset + grabOffsetY
        return true
    }

    /** 拖动过程中更新垂直位移 [deltaY]，并在手指跨过邻项中线或分组边界时实时让位。 */
    fun dragBy(deltaY: Float, sessionKey: String) {
        if (draggingKey == null || sessionKey != draggingKey) return
        pointerYInPane += deltaY
        updatePlacement()
    }

    /** 根据当前手指位置与可见项排版实时更新槽位。 */
    fun updatePlacement() {
        val active = draggingSession ?: return
        val info = listState.layoutInfo
        val visible = info.visibleItemsInfo
        if (!layoutMatchesPreview(visible)) {
            placementDirty = true
            return
        }
        placementDirty = false
        val contentY = pointerYInPane - info.beforeContentPadding
        when {
            !currentInPinned && shouldPinAbove(visible, contentY) ->
                moveActiveTo(targetPinned = true, targetIndex = previewPinned.size)
            currentInPinned && shouldUnpinBelow(visible, contentY) ->
                moveActiveTo(targetPinned = false, targetIndex = 0)
            else ->
                findHitSession(visible, contentY, active.pinKey)?.let { placeOnHit(it, contentY) }
        }
    }

    /** 靠近视口顶/底边界时的自动滚动速度（像素/帧）。 */
    fun edgeScrollStep(edgeZonePx: Float): Float {
        if (draggingSession == null) return 0f
        val info = listState.layoutInfo
        val contentY = pointerYInPane - info.beforeContentPadding
        val contentStart = info.viewportStartOffset + info.beforeContentPadding
        val contentEnd = info.viewportEndOffset - info.afterContentPadding
        val topGap = contentStart + edgeZonePx - contentY
        val bottomGap = contentY - (contentEnd - edgeZonePx)
        return when {
            topGap > 0f && listState.canScrollBackward ->
                -((topGap / edgeZonePx).coerceIn(0f, 1f) * EdgeScrollMaxPxPerFrame)
            bottomGap > 0f && listState.canScrollForward ->
                (bottomGap / edgeZonePx).coerceIn(0f, 1f) * EdgeScrollMaxPxPerFrame
            else -> 0f
        }
    }

    /** 松手提交当前实时落位并清零拖动状态。 */
    fun finish(sessionKey: String) {
        if (draggingKey != sessionKey) return
        if (placementDirty) updatePlacement()
        val active = draggingSession ?: return
        val wasPinned = originalPinned
        val wasIndex = originalIndex
        val finalPinned = currentInPinned
        val finalIndex = currentIndex
        val finalGroup = if (finalPinned) previewPinned else previewChats
        cancel()
        if (finalPinned == wasPinned && finalIndex == wasIndex) return
        val others = finalGroup.filterNot { it.pinKey == active.pinKey }
        when {
            others.isEmpty() -> onMove(active, null, finalPinned, false)
            finalIndex <= 0 -> onMove(active, others.first(), finalPinned, false)
            else -> {
                val anchor = others[(finalIndex - 1).coerceIn(0, others.lastIndex)]
                onMove(active, anchor, finalPinned, true)
            }
        }
    }

    /** 放弃本次拖动，恢复原位。 */
    fun cancel() {
        draggingSession = null
        originalPinned = false
        originalIndex = -1
        currentInPinned = false
        currentIndex = -1
        allKeys = emptySet()
        previewKeys = emptyList()
        pinnedIndex = emptyMap()
        chatsIndex = emptyMap()
        placementDirty = false
        previewPinned = emptyList()
        previewChats = emptyList()
        pointerYInPane = 0f
        grabOffsetY = 0f
    }

    fun cancelIfDragging(sessionKey: String) {
        if (draggingKey == sessionKey) cancel()
    }

    private fun shouldPinAbove(visible: List<LazyListItemInfo>, contentY: Float): Boolean {
        val chatsHeader = visible.firstOrNull { it.key == ChatsHeaderKey } ?: return false
        val threshold = if (previewPinned.isEmpty()) 0.75f else 0.45f
        return contentY < chatsHeader.offset + chatsHeader.size * threshold
    }

    private fun shouldUnpinBelow(visible: List<LazyListItemInfo>, contentY: Float): Boolean {
        if (previewChats.isNotEmpty() || farChats.isNotEmpty()) {
            val chatsHeader = visible.firstOrNull { it.key == ChatsHeaderKey } ?: return false
            return contentY > chatsHeader.offset + chatsHeader.size * 0.75f
        }
        val lastKey = previewPinned.lastOrNull()?.pinKey ?: return false
        val lastItem = visible.firstOrNull { it.key == lastKey } ?: return false
        return contentY > lastItem.offset + lastItem.size * 1.15f
    }

    private fun placeOnHit(hit: SessionHit, contentY: Float) {
        val mid = hit.item.offset + hit.item.size / 2f
        if (hit.pinned == currentInPinned) {
            val movingDown = hit.index > currentIndex
            if (movingDown && contentY < mid) return
            if (!movingDown && contentY > mid) return
            moveActiveTo(targetPinned = hit.pinned, targetIndex = hit.index)
        } else {
            val insertAt = if (contentY >= mid) hit.index + 1 else hit.index
            moveActiveTo(targetPinned = hit.pinned, targetIndex = insertAt)
        }
    }

    private fun groupOf(pinned: Boolean): List<SessionSummary> =
        if (pinned) previewPinned else previewChats

    private fun setGroup(pinned: Boolean, value: List<SessionSummary>) {
        if (pinned) previewPinned = value else previewChats = value
    }

    private fun moveActiveTo(targetPinned: Boolean, targetIndex: Int) {
        val active = draggingSession ?: return
        val dst = groupOf(targetPinned).toMutableList()
        if (currentInPinned == targetPinned) {
            removeActive(dst, active.pinKey)
        } else {
            val src = groupOf(currentInPinned).toMutableList()
            removeActive(src, active.pinKey)
            setGroup(currentInPinned, src)
        }
        val clamped = targetIndex.coerceIn(0, dst.size)
        dst.add(clamped, active)
        setGroup(targetPinned, dst)
        currentInPinned = targetPinned
        currentIndex = clamped
        rebuildPreviewMeta()
        // 锁定滚动锚点，阻止 LazyColumn 追随首项 key 跳滚
        listState.requestScrollToItem(
            listState.firstVisibleItemIndex,
            listState.firstVisibleItemScrollOffset,
        )
    }

    private fun removeActive(group: MutableList<SessionSummary>, activeKey: String) {
        if (currentIndex in group.indices && group[currentIndex].pinKey == activeKey) {
            group.removeAt(currentIndex)
        } else {
            group.removeAll { it.pinKey == activeKey }
        }
    }

    private fun rebuildPreviewMeta() {
        val keys = ArrayList<String>(previewPinned.size + previewChats.size + 2)
        val pinMap = HashMap<String, Int>(previewPinned.size)
        if (previewPinned.isNotEmpty() || farPinned.isNotEmpty()) {
            keys += PinnedHeaderKey
            previewPinned.forEachIndexed { idx, s ->
                keys += s.pinKey
                pinMap[s.pinKey] = idx
            }
        }
        val chatMap = HashMap<String, Int>(previewChats.size)
        if (previewChats.isNotEmpty() || farChats.isNotEmpty()) {
            keys += ChatsHeaderKey
            previewChats.forEachIndexed { idx, s ->
                keys += s.pinKey
                chatMap[s.pinKey] = idx
            }
        }
        previewKeys = keys
        pinnedIndex = pinMap
        chatsIndex = chatMap
    }

    private fun lookupHit(item: LazyListItemInfo): SessionHit? {
        val key = item.key as? String ?: return null
        pinnedIndex[key]?.let {
            return SessionHit(item, pinned = true, index = it)
        }
        chatsIndex[key]?.let {
            return SessionHit(item, pinned = false, index = it)
        }
        return null
    }

    private fun findHitSession(
        visible: List<LazyListItemInfo>,
        contentY: Float,
        activeKey: String,
    ): SessionHit? {
        var first: SessionHit? = null
        var last: SessionHit? = null
        for (item in visible) {
            val hit = lookupHit(item) ?: continue
            if (first == null) first = hit
            last = hit
            val hitBounds = contentY >= item.offset && contentY <= item.offset + item.size
            if (item.key != activeKey && hitBounds) return hit
        }
        return boundaryFallback(first, last, contentY, activeKey)
    }

    private fun boundaryFallback(
        first: SessionHit?,
        last: SessionHit?,
        contentY: Float,
        activeKey: String,
    ): SessionHit? =
        when {
            first != null && first.item.key != activeKey && contentY < first.item.offset -> first
            last != null &&
                last.item.key != activeKey &&
                contentY > last.item.offset + last.item.size -> last
            else -> null
        }

    private fun layoutMatchesPreview(visible: List<LazyListItemInfo>): Boolean {
        var cursor = -1
        for (item in visible) {
            val key = item.key as? String ?: continue
            if (key !in allKeys && key != PinnedHeaderKey && key != ChatsHeaderKey) continue
            if (cursor < 0) {
                cursor = previewKeys.indexOf(key)
                if (cursor < 0) return false
            } else if (cursor >= previewKeys.size || previewKeys[cursor] != key) {
                return false
            }
            cursor++
        }
        return cursor >= 0
    }
}

/** 记住 [SessionReorderState]，并在拖动手指靠近视口边缘时按帧自动滚动列表并更新实时让位。 */
@Composable
internal fun rememberSessionReorderState(
    listState: LazyListState,
    onMove:
        (
            session: SessionSummary,
            target: SessionSummary?,
            targetPinned: Boolean,
            below: Boolean,
        ) -> Unit,
): SessionReorderState {
    val latestMove by rememberUpdatedState(onMove)
    val state =
        remember(listState) {
            SessionReorderState(listState) { session, target, targetPinned, below ->
                latestMove(session, target, targetPinned, below)
            }
        }
    val edgeZonePx = with(LocalDensity.current) { EdgeScrollZone.toPx() }
    LaunchedEffect(state.draggingKey) {
        while (state.draggingKey != null) {
            withFrameNanos {}
            val step = state.edgeScrollStep(edgeZonePx)
            if (abs(step) > 0.5f) {
                val consumed = listState.scrollBy(step)
                if (abs(consumed) > 0.5f) state.updatePlacement()
            } else if (state.hasPendingPlacement) {
                state.updatePlacement()
            }
        }
    }
    return state
}

/**
 * 拖动中跟随手指的完整一行液态玻璃浮卡：位于 `PageBlurHost(paneBackdrop)` 内（`pageBlurSource` 之外），直接采样侧栏列表做真实毛玻璃透射，
 * 深浅模式与顶底栏、玻璃菜单材质统一。位置读取推迟到 `.offset` 布局阶段，避免每像素拖动触发浮卡重组。
 */
@Composable
internal fun DraggedSessionOverlay(
    state: SessionReorderState,
    minTopPx: Int,
    currentSessionId: String?,
    statusOf: (String) -> SessionStatus?,
    drafts: ComposerDrafts,
) {
    val session = state.draggingSession ?: return
    val headerReservePx = with(LocalDensity.current) { 36.dp.roundToPx() }
    val highlighted = session.id == currentSessionId
    val draft = rowDraft(drafts, session.id, currentSessionId)
    Box(
        modifier =
            Modifier.fillMaxWidth()
                .windowInsetsPadding(
                    WindowInsets.displayCutout
                        .union(WindowInsets.systemBars)
                        .only(WindowInsetsSides.Start),
                )
                .offset {
                    val reserve = if (state.atTop) headerReservePx else 0
                    IntOffset(0, maxOf(state.floatingTopY.roundToInt(), minTopPx + reserve))
                }
                .padding(horizontal = PaneHorizontalPadding, vertical = SessionRowVerticalMargin)
                .graphicsLayer {
                    scaleX = DragOverlayScale
                    scaleY = DragOverlayScale
                },
    ) {
        SessionRowSurface(
            surfaceModifier =
                Modifier.glassFloatSurface(
                    shape = RowGlassShape,
                    fallbackShape = CardSurfaceShape,
                ),
        ) {
            SessionRowContent(
                session = session,
                highlighted = highlighted,
                status = statusOf(session.id),
                draft = draft,
                showPin = false,
                snippet = null,
                highlight = "",
                ringColor = rowRingColor(filled = true),
            )
        }
    }
}
