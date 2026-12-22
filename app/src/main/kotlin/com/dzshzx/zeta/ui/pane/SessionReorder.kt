package com.dzshzx.zeta.ui.pane

import androidx.compose.animation.core.Animatable
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyListItemInfo
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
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
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.currentMotionScale
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.solidFloatSurface
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch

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

internal data class SettlingSession(
    val session: SessionSummary,
    val startTopY: Float,
    val targetKey: String,
)

@Stable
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

    /** 松手后正在播放物理弹簧落位动画的会话；未落位或已结束时为 null。 */
    var settling by mutableStateOf<SettlingSession?>(null)
        private set

    /** 正在拖动的会话唯一键（[SessionSummary.pinKey]），没在拖时为 null。 */
    val draggingKey: String?
        get() = draggingSession?.pinKey

    var pointerYInPane by mutableFloatStateOf(0f)
        private set

    private var grabOffsetY by mutableFloatStateOf(0f)

    val floatingTopY: Float
        get() = pointerYInPane - grabOffsetY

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

    val hasPendingPlacement: Boolean
        get() = placementDirty

    fun canReorder(pinKey: String): Boolean = pinKey !in excludedKeys

    /** 渲染「置顶」组时使用的列表：拖动中返回实时预览（保留尾部的不可重排定位项），常态原样返回 [source]。 */
    fun displayPinned(source: List<SessionSummary>): List<SessionSummary> =
        if (draggingSession == null) source
        else if (farPinned.isEmpty()) previewPinned else previewPinned + farPinned

    /** 渲染「对话」组时使用的列表：拖动中返回实时预览（保留尾部的不可重排定位项），常态原样返回 [source]。 */
    fun displayChats(source: List<SessionSummary>): List<SessionSummary> =
        if (draggingSession == null) source
        else if (farChats.isEmpty()) previewChats else previewChats + farChats

    fun isDragging(sessionKey: String): Boolean = draggingKey == sessionKey

    /** 拖动中或松手落位动画期间底层槽位保持隐藏，防止浮层与原行双影。 */
    fun isHiddenInList(sessionKey: String): Boolean =
        draggingKey == sessionKey || settling?.targetKey == sessionKey

    fun targetTopY(targetKey: String): Float? {
        val info = listState.layoutInfo
        val item = info.visibleItemsInfo.firstOrNull { it.key == targetKey } ?: return null
        return (info.beforeContentPadding + item.offset).toFloat()
    }

    fun finishSettling(expected: SettlingSession? = null) {
        if (expected == null || settling === expected) settling = null
    }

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
        settling = null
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

    fun dragBy(deltaY: Float, sessionKey: String) {
        if (draggingKey == null || sessionKey != draggingKey) return
        pointerYInPane += deltaY
        updatePlacement()
    }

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

    fun finish(sessionKey: String) {
        if (draggingKey != sessionKey) return
        if (placementDirty) updatePlacement()
        val active = draggingSession ?: return
        val startY = floatingTopY
        val wasPinned = originalPinned
        val wasIndex = originalIndex
        val finalPinned = currentInPinned
        val finalIndex = currentIndex
        val finalGroup = if (finalPinned) previewPinned else previewChats
        val nextSettling = SettlingSession(active, startY, active.pinKey)
        cancel(clearSettling = false)
        settling = nextSettling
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

    fun cancel() {
        cancel(clearSettling = true)
    }

    private fun cancel(clearSettling: Boolean) {
        draggingSession = null
        if (clearSettling) settling = null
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
            val targetIndex =
                if (hit.index > currentIndex) {
                    if (contentY >= mid) hit.index else hit.index - 1
                } else {
                    if (contentY <= mid) hit.index else hit.index + 1
                }
            if (targetIndex == currentIndex) return
            moveActiveTo(targetPinned = hit.pinned, targetIndex = targetIndex)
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

@Composable
internal fun DraggedSessionOverlay(
    state: SessionReorderState,
    minTopPx: Int,
    currentSessionId: String?,
    statusOf: (String) -> SessionStatus?,
    drafts: ComposerDrafts,
) {
    val dragging = state.draggingSession
    val settling = if (dragging == null) state.settling else null
    val session = dragging ?: settling?.session ?: return
    val headerReservePx = with(LocalDensity.current) { 36.dp.roundToPx() }
    val highlighted = session.id == currentSessionId
    val draft = rowDraft(drafts, session.id, currentSessionId)
    val initialSettleY =
        if (settling != null) {
            val reserve = if (state.atTop) headerReservePx else 0
            maxOf(settling.startTopY, (minTopPx + reserve).toFloat())
        } else {
            0f
        }
    val settleTopY = remember(settling) { Animatable(initialSettleY) }
    val settleScale = remember(settling) { Animatable(DragOverlayScale) }
    LaunchedEffect(settling) {
        val active = settling ?: return@LaunchedEffect
        try {
            if (currentMotionScale() <= 0f) return@LaunchedEffect
            // 等一帧让 onMove 后的列表完成排版，再读取精确槽位纵坐标。
            withFrameNanos {}
            val targetY = state.targetTopY(active.targetKey) ?: return@LaunchedEffect
            coroutineScope {
                launch { settleTopY.animateTo(targetY, ZetaMotion.SpatialSnappy) }
                launch { settleScale.animateTo(1f, ZetaMotion.SpatialSnappy) }
            }
        } finally {
            state.finishSettling(active)
        }
    }
    Box(
        modifier =
            Modifier.fillMaxWidth()
                .windowInsetsPadding(barSafeInsets().only(WindowInsetsSides.Start))
                .offset {
                    val y =
                        if (dragging != null) {
                            val reserve = if (state.atTop) headerReservePx else 0
                            maxOf(state.floatingTopY.roundToInt(), minTopPx + reserve)
                        } else {
                            settleTopY.value.roundToInt()
                        }
                    IntOffset(0, y)
                }
                .padding(horizontal = PaneHorizontalPadding, vertical = SessionRowVerticalMargin)
                .graphicsLayer {
                    val scale = if (dragging != null) DragOverlayScale else settleScale.value
                    scaleX = scale
                    scaleY = scale
                },
    ) {
        SessionRowSurface(
            surfaceModifier = Modifier.solidFloatSurface(cornerRadius = RowCardCorner),
        ) {
            SessionRowContent(
                session = session,
                highlighted = highlighted,
                status = statusOf(session.id),
                draft = draft,
                showPin = false,
                snippet = null,
                highlight = "",
            )
        }
    }
}
