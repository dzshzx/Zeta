package com.dzshzx.zeta.ui.pane

import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.core.spring
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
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
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.NoticeBlock
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.BlurInteractionTracker
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.invalidateBackdropOnLayoutChange
import com.dzshzx.zeta.ui.components.miuix.pageBlurSource
import com.dzshzx.zeta.ui.components.miuix.rememberLazyListBlurFrozen
import com.dzshzx.zeta.ui.tasks.BackgroundTasksEntry
import com.dzshzx.zeta.ui.tasks.hasBackgroundTasksEntry
import top.yukonga.miuix.kmp.basic.SmallTitle

private val SessionItemPlacementSpec =
    spring(
        stiffness = Spring.StiffnessMediumLow,
        visibilityThreshold = IntOffset.VisibilityThreshold,
    )

/** [KeepAtTop] 上次见到的列表内容；只在排版前比一下，不用触发重组。 */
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

/** 切换侧栏列表视角时将列表滚回顶部；首次进入与存储页定位会话期间跳过。 */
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

/** 侧栏列表静止冻结键：任一展示数据或选择态变化立即解冻，保证侧栏玻璃顶/底栏采到最新画面。 */
private data class PaneListBlurKey(
    val selecting: Boolean,
    val searching: Boolean,
    val selectedIds: Set<String>,
    val currentSessionId: String?,
    val flash: String?,
    val pins: Set<String>,
    val groups: SessionGroups,
    val results: List<SessionSummary>,
    val hits: Map<String, String>,
    val searchProgress: SessionSearchProgress,
    val problem: String?,
)

/** 侧栏底层列表区域：先挂 pageBlurSource 再铺底色，确保侧栏底板一并录入侧栏玻璃背景，并在列表静止后冻结离屏重录。 */
@Composable
internal fun PaneListLayer(
    activeBackdrop: PageLayerBackdrop?,
    interaction: BlurInteractionTracker,
    fadeColor: Color,
    sessionList: SessionList,
    listState: LazyListState,
    reorderDragging: Boolean,
    listPadding: PaddingValues,
    selecting: Boolean,
    searching: Boolean,
    results: List<SessionSummary>,
    hits: Map<String, String>,
    searchProgress: SessionSearchProgress,
    groups: SessionGroups,
    rows: RowContext,
    onCancelDrag: () -> Unit,
    onOpenBackgroundTasks: () -> Unit,
) {
    val blurFrozen =
        rememberLazyListBlurFrozen(
            backdrop = activeBackdrop,
            listState = listState,
            interaction = interaction,
            blocked = { reorderDragging },
            extraKey = {
                PaneListBlurKey(
                    selecting = selecting,
                    searching = searching,
                    selectedIds = rows.selected,
                    currentSessionId = rows.currentSessionId,
                    flash = rows.flash,
                    pins = rows.pins,
                    groups = groups,
                    results = results,
                    hits = hits,
                    searchProgress = searchProgress,
                    problem = sessionList.problem,
                )
            },
        )
    Box(
        Modifier.fillMaxSize()
            .pageBlurSource(activeBackdrop, frozen = blurFrozen)
            .background(fadeColor),
    ) {
        LazyColumn(
            modifier =
                Modifier.fillMaxSize()
                    .invalidateBackdropOnLayoutChange(activeBackdrop, listState)
                    .windowInsetsPadding(barSafeInsets().only(WindowInsetsSides.Start)),
            state = listState,
            userScrollEnabled = !reorderDragging,
            contentPadding = listPadding,
        ) {
            if (!selecting && !searching) {
                item(key = "pane_background_tasks") {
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
            }
            paneItems(
                searching = searching,
                results = results,
                hits = hits,
                searchProgress = searchProgress,
                groups = groups,
                problem = sessionList.problem,
                rows = rows,
            )
        }
    }
}

/** 侧栏列表的内容：搜索时是结果，平时是分组。 */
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

/** 一组会话：标题一行，下面各个会话；空的不列。[draggable] 决定各行是否允许长按直接拖动排序。 */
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
    item(key = headerKey) { SectionHeader(label, first = first) }
    itemsIndexed(list, key = { _, it -> it.pinKey }) { index, session ->
        val rowDraggable = draggable && reorder.canReorder(session.pinKey)
        val dragging = rowDraggable && reorder.isDragging(session.pinKey)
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

/** 搜索时的列表：结果（带内容里找到的片段），内容还在搜或没搜全时末尾说明。 */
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
    item(key = "h-search") { SectionHeader(Strings.sidebarSearchResults(), first = true) }
    items(results, key = { it.pinKey }) { SessionItem(it, rows, snippet = hits[it.id]) }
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

/** 平时的列表：固定分「置顶 / 对话」两组（看归档时为「已归档」），常态直接长按拖动排序，支持拖进/拖出置顶。 */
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
            val hasBackgroundEntry = !rows.selecting && hasBackgroundTasksEntry(rows.conversations)
            val emptyModifier =
                if (hasBackgroundEntry) Modifier.fillMaxWidth().padding(top = 80.dp, bottom = 24.dp)
                else Modifier.fillParentMaxSize()
            PageMessage(message = Strings.sidebarEmpty(), modifier = emptyModifier)
        }
    }
    val draggable = !groups.showArchived && !rows.selecting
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

/** 分组标题。 */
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
            modifier = Modifier.weight(1f),
            insideMargin = PaddingValues(0.dp),
        )
    }
}
