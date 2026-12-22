package com.dzshzx.zeta.ui.pane

import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.isTraversalGroup
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.NoticeBlock
import com.dzshzx.zeta.ui.components.StableList
import com.dzshzx.zeta.ui.components.StableMap
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.miuix.FilterPillRow
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.tasks.BackgroundTasksEntry
import com.dzshzx.zeta.ui.tasks.hasBackgroundTasksEntry
import top.yukonga.miuix.kmp.basic.SmallTitle

private val SessionItemPlacementSpec = ZetaMotion.spatialSnappy(IntOffset.VisibilityThreshold)

private class SeenContent {
    var content: Any? = null
}

/**
 * 列表停在最顶上时，内容一变也仍从最顶上显示，新插到上面的会话（新建的、置顶的）露出来。LazyColumn 默认按 key 盯住第一个可见项：
 * 「全部设备」下各台主机的列表先后到，后到主机里排在前面的会话插到上面后，视野仍停在旧首项上。用户往下翻过（第一个可见项不是第 0 项，或第 0 项露了一部分）时不管，照 LazyColumn
 * 的停在原来看的那一项。[content] 是眼前这份列表（分组或搜索结果），换了对象才算变；在新内容排版之前（同一帧） requestScrollToItem，看的是上次排版的位置。
 */
@Composable
internal fun KeepAtTop(listState: LazyListState, content: Any, enabled: Boolean = true) {
    val seen = remember(listState) { SeenContent() }
    SideEffect {
        val before = seen.content
        seen.content = content
        if (!enabled || before == null || before === content) return@SideEffect
        if (listState.firstVisibleItemIndex == 0 && listState.firstVisibleItemScrollOffset == 0)
            listState.requestScrollToItem(0)
    }
}

@Composable
internal fun ResetScrollOnViewChange(listState: LazyListState, viewKey: Any, skip: Boolean) {
    val skipNow by rememberUpdatedState(skip)
    var initialized by remember { mutableStateOf(false) }
    LaunchedEffect(viewKey) {
        if (!initialized) {
            initialized = true
            return@LaunchedEffect
        }
        if (!skipNow) listState.scrollToItem(0)
    }
}

@Immutable
internal data class SessionPaneListModel(
    val results: StableList<SessionSummary>,
    val hits: StableMap<String, String>,
    val searchProgress: SessionSearchProgress,
    val groups: SessionGroups,
)

@Composable
internal fun PaneListLayer(
    fadeColor: Color,
    sessionList: SessionList,
    listState: LazyListState,
    reorderDragging: Boolean,
    listPadding: PaddingValues,
    selecting: Boolean,
    searching: Boolean,
    model: SessionPaneListModel,
    rows: RowContext,
    onCancelDrag: () -> Unit,
    onOpenBackgroundTasks: () -> Unit,
    quickFilter: SessionQuickFilter = SessionQuickFilter.All,
    quickFilterCounts: SessionQuickFilterCounts = SessionQuickFilterCounts(0, 0),
    onQuickFilterChange: (SessionQuickFilter) -> Unit = {},
) {
    LazyColumn(
        modifier =
            Modifier.fillMaxSize()
                .background(fadeColor)
                .windowInsetsPadding(barSafeInsets().only(WindowInsetsSides.Start))
                .semantics { isTraversalGroup = true },
        state = listState,
        userScrollEnabled = !reorderDragging,
        contentPadding = listPadding,
    ) {
        if (!selecting && !searching) {
            item(key = "pane_background_tasks", contentType = "pane_background_tasks") {
                BackgroundTasksEntry(
                    onOpen = {
                        onCancelDrag()
                        onOpenBackgroundTasks()
                    },
                    modifier =
                        Modifier.padding(
                            start = PaneHorizontalPadding,
                            end = PaneHorizontalPadding,
                            bottom = 6.dp,
                        ),
                )
            }
            if (!model.groups.showArchived) {
                item(key = "pane_quick_filter", contentType = "pane_quick_filter") {
                    SessionQuickFilterRow(
                        selected = quickFilter,
                        counts = quickFilterCounts,
                        onSelect = { next ->
                            onCancelDrag()
                            onQuickFilterChange(next)
                        },
                    )
                }
            }
        }
        paneItems(
            searching = searching,
            results = model.results,
            hits = model.hits,
            searchProgress = model.searchProgress,
            groups = model.groups,
            problem = sessionList.problem,
            rows = rows,
        )
    }
}

@Composable
private fun SessionQuickFilterRow(
    selected: SessionQuickFilter,
    counts: SessionQuickFilterCounts,
    onSelect: (SessionQuickFilter) -> Unit,
) {
    val activeLabel =
        if (counts.active > 0) Strings.sidebarFilterActiveCount(counts.active)
        else Strings.sidebarFilterActive()
    val pendingLabel =
        if (counts.pending > 0) Strings.sidebarFilterPendingCount(counts.pending)
        else Strings.sidebarFilterPending()
    FilterPillRow(
        selected = selected.key,
        onSelect = { key -> onSelect(SessionQuickFilter.fromKey(key)) },
        edgePadding = PaneHorizontalPadding,
        modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp),
    ) {
        option(SessionQuickFilter.All.key, Strings.sidebarFilterAll())
        option(SessionQuickFilter.Active.key, activeLabel)
        if (counts.pending > 0 || selected == SessionQuickFilter.Pending) {
            option(SessionQuickFilter.Pending.key, pendingLabel)
        }
    }
}

private fun LazyListScope.paneItems(
    searching: Boolean,
    results: List<SessionSummary>,
    hits: Map<String, String>,
    searchProgress: SessionSearchProgress,
    groups: SessionGroups,
    problem: String?,
    rows: RowContext,
) {
    if (searching) searchItems(results, hits, searchProgress, rows)
    else groupItems(groups, problem, rows)
}

private fun LazyListScope.sessionGroup(
    headerKey: String,
    label: String,
    first: Boolean,
    list: List<SessionSummary>,
    rows: RowContext,
    draggable: Boolean,
    inPinnedGroup: Boolean,
) {
    if (list.isEmpty()) return
    val reorder = rows.reorderState
    item(key = headerKey, contentType = "session_section_header") {
        SectionHeader(label, first = first)
    }
    itemsIndexed(
        list,
        key = { _, it -> it.pinKey },
        contentType = { _, _ -> "session_row" },
    ) { index, session ->
        val rowDraggable = draggable && reorder.canReorder(session.pinKey)
        val dragging = rowDraggable && reorder.isHiddenInList(session.pinKey)
        val itemModifier =
            Modifier.animateItem(
                fadeInSpec = null,
                placementSpec = if (dragging) null else SessionItemPlacementSpec,
                fadeOutSpec = null,
            )
        val above =
            list.getOrNull(index - 1)?.takeIf { rowDraggable && reorder.canReorder(it.pinKey) }
        val belowItem =
            list.getOrNull(index + 1)?.takeIf { rowDraggable && reorder.canReorder(it.pinKey) }
        val moveUp =
            remember(rows.sessionList, session, above, inPinnedGroup) {
                above?.let { target ->
                    { rows.sessionList.move(session, target, inPinnedGroup, below = false) }
                }
            }
        val moveDown =
            remember(rows.sessionList, session, belowItem, inPinnedGroup) {
                belowItem?.let { target ->
                    { rows.sessionList.move(session, target, inPinnedGroup, below = true) }
                }
            }
        SessionItem(
            session = session,
            rows = rows,
            modifier = itemModifier,
            showPinMark = false,
            draggable = rowDraggable,
            inPinnedGroup = inPinnedGroup,
            moveUp = moveUp,
            moveDown = moveDown,
        )
    }
}

private fun LazyListScope.searchItems(
    results: List<SessionSummary>,
    hits: Map<String, String>,
    progress: SessionSearchProgress,
    rows: RowContext,
) {
    if (results.isEmpty()) {
        item(key = "search-empty") {
            PageMessage(
                message =
                    if (progress == SessionSearchProgress.Running) Strings.sidebarSearching()
                    else Strings.sidebarNoMatches(),
                loading = progress == SessionSearchProgress.Running,
                modifier = Modifier.fillParentMaxSize(),
            )
        }
        return
    }
    item(key = "h-search", contentType = "session_section_header") {
        SectionHeader(Strings.sidebarSearchResults(), first = true)
    }
    items(
        results,
        key = { it.pinKey },
        contentType = { "session_search_row" },
    ) {
        SessionItem(it, rows, snippet = hits[it.id])
    }
    searchFooterText(progress)?.let { text ->
        item(key = "search-more") {
            SmallNote(
                text = text,
                modifier =
                    Modifier.fillMaxWidth()
                        .padding(
                            horizontal = PaneHorizontalPadding + RowHorizontalPadding,
                            vertical = 12.dp,
                        ),
            )
        }
    }
}

private fun searchFooterText(progress: SessionSearchProgress): String? =
    when (progress) {
        SessionSearchProgress.Running -> Strings.sidebarSearchingContent()
        SessionSearchProgress.Partial -> Strings.sidebarSearchPartial()
        SessionSearchProgress.Failed -> Strings.sidebarSearchFailed()
        else -> null
    }

private fun LazyListScope.groupItems(
    groups: SessionGroups,
    problem: String?,
    rows: RowContext,
) {
    if (problem != null) {
        item(key = "problem") {
            NoticeBlock(
                text = problem,
                tone = StatusTone.Error,
                summary = Strings.sidebarTapToRetry(),
                onClick = rows.sessionList::refresh,
                modifier = Modifier.padding(horizontal = PaneHorizontalPadding, vertical = 12.dp),
            )
        }
    } else if (groups.visible.isEmpty() && !groups.showArchived) {
        item(key = "empty") {
            val hasBackgroundEntry =
                !rows.selecting && hasBackgroundTasksEntry(rows.conversations, rows.sessionList)
            val emptyModifier =
                if (hasBackgroundEntry || groups.quickFilter != SessionQuickFilter.All)
                    Modifier.fillMaxWidth().padding(top = 80.dp, bottom = 24.dp)
                else Modifier.fillParentMaxSize()
            val emptyMessage =
                if (groups.quickFilter != SessionQuickFilter.All) Strings.sidebarFilterEmpty()
                else Strings.sidebarEmpty()
            PageMessage(message = emptyMessage, modifier = emptyModifier)
        }
    }
    val draggable =
        !groups.showArchived && !rows.selecting && groups.quickFilter == SessionQuickFilter.All
    val reorder = rows.reorderState
    val pinned = if (draggable) reorder.displayPinned(groups.pinned) else groups.pinned
    val chats = if (draggable) reorder.displayChats(groups.chats) else groups.chats
    sessionGroup(
        headerKey = PinnedHeaderKey,
        label = Strings.sidebarPinned(),
        first = true,
        list = pinned,
        rows = rows,
        draggable = draggable,
        inPinnedGroup = true,
    )
    val restLabel =
        if (groups.showArchived) Strings.sidebarArchivedCount(groups.archived.size)
        else Strings.sidebarChats()
    sessionGroup(
        headerKey = ChatsHeaderKey,
        label = restLabel,
        first = pinned.isEmpty(),
        list = chats,
        rows = rows,
        draggable = draggable,
        inPinnedGroup = false,
    )
}

@Composable
private fun SectionHeader(label: String, first: Boolean) {
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .padding(
                    start = PaneHorizontalPadding + RowHorizontalPadding,
                    end = PaneHorizontalPadding + RowHorizontalPadding,
                    top = if (first) 8.dp else 20.dp,
                    bottom = 6.dp,
                ),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        SmallTitle(
            text = label,
            modifier = Modifier.weight(1f).semantics { heading() },
            insideMargin = PaddingValues(0.dp),
        )
    }
}

/** 侧栏列表（不在搜索时）里会话 [id] 那一行的位置：先跳过列表开头占位的 [leadingItems] 项，各组依次是一个组标题加组里的会话，空组不出现。没有返回 null。 */
fun revealIndex(groups: List<List<SessionSummary>>, id: String, leadingItems: Int = 0): Int? {
    var index = leadingItems
    for (group in groups) {
        if (group.isEmpty()) continue
        index++
        val at = group.indexOfFirst { it.id == id }
        if (at >= 0) return index + at
        index += group.size
    }
    return null
}
