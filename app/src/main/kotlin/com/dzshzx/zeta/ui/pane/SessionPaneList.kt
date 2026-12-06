package com.dzshzx.zeta.ui.pane

import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.core.spring
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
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
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.NoticeBlock
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.pageBlurSource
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
 * 列表停在最顶上时，内容一变也仍从最顶上显示，新插到上面的会话（今天的、置顶的）露出来。LazyColumn 默认按 key 盯住第一个可见项：
 * 「全部设备」下各台主机的列表先后到，先到的那台只有较早的会话时第一项是「更早」，另一台今天的会话插到它上面后，视野还钉在「更早」上。 用户往下翻过（第一个可见项不是第 0 项，或第 0
 * 项露了一部分）时不管，照 LazyColumn 的停在原来看的那一项。[content] 是眼前这份列表
 * （分组或搜索结果），换了对象才算变；在新内容排版之前（同一帧）requestScrollToItem，看的是上次排版的位置。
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

/** 侧栏底层列表区域：先挂 pageBlurSource，底色由里面的 [RowGlassHost] 铺，确保深色底板一并录入侧栏玻璃背景。 */
@Composable
internal fun PaneListLayer(
    activeBackdrop: PageLayerBackdrop?,
    fadeColor: Color,
    deviceSettings: DeviceSettingsStore,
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
    onExitReorder: () -> Unit,
    onOpenBackgroundTasks: () -> Unit,
    onSort: (SessionSort) -> Unit,
    onToggleReorder: () -> Unit,
) {
    Box(Modifier.fillMaxSize().pageBlurSource(activeBackdrop)) {
        RowGlassHost(enabled = activeBackdrop != null, base = fadeColor) {
            CompositionLocalProvider(LocalHostName provides rowHostName(deviceSettings)) {
                LazyColumn(
                    modifier =
                        Modifier.fillMaxSize()
                            .windowInsetsPadding(
                                WindowInsets.safeDrawing.only(WindowInsetsSides.Start),
                            ),
                    state = listState,
                    userScrollEnabled = !reorderDragging,
                    contentPadding = listPadding,
                ) {
                    if (!selecting && !searching) {
                        item(key = "pane_background_tasks") {
                            BackgroundTasksEntry(
                                onOpen = {
                                    onExitReorder()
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
                        onSort = onSort,
                        onToggleReorder = onToggleReorder,
                    )
                }
            }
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
    onSort: (SessionSort) -> Unit,
    onToggleReorder: () -> Unit,
) {
    if (searching) searchItems(results, hits, searchProgress, rows)
    else groupItems(groups, problem, rows, onSort, onToggleReorder)
}

/** 一组会话：标题一行，下面各个会话；空的不列。由 [trailing] 决定标题右边是否挂排序控件，[showPinMark] 决定行尾是否显示置顶图钉。 */
private fun LazyListScope.sessionGroup(
    key: String,
    label: String,
    first: Boolean,
    list: List<SessionSummary>,
    rows: RowContext,
    reordering: Boolean,
    trailing: (@Composable () -> Unit)? = null,
    showPinMark: Boolean = true,
) {
    if (list.isEmpty()) return
    item(key = "h-$key") { SectionHeader(label, first = first, trailing = trailing) }
    val displayed = if (reordering) rows.reorderState.displayList(key, list) else list
    val canDrag = list.size >= 2
    items(displayed, key = { it.pinKey }) { session ->
        val dragging = reordering && rows.reorderState.isDragging(session.pinKey)
        val itemModifier =
            Modifier.animateItem(
                fadeInSpec = null,
                placementSpec = if (dragging) null else SessionItemPlacementSpec,
                fadeOutSpec = null,
            )
        if (reordering) {
            val current = session.id == rows.currentSessionId
            val selected = current || session.id == rows.flash
            ReorderableRowFrame(
                state = rows.reorderState,
                groupKey = key,
                group = list,
                sessionKey = session.pinKey,
                canDrag = canDrag,
                selected = selected,
                modifier = itemModifier,
            ) { ringColor ->
                SessionRowContent(
                    session = session,
                    highlighted = selected,
                    status = rows.statusOf(session.id),
                    draft = rowDraft(rows, session),
                    showPin = showPinMark && session.pinKey in rows.pins,
                    snippet = null,
                    highlight = "",
                    ringColor = ringColor,
                )
            }
        } else {
            SessionItem(session, rows, modifier = itemModifier, showPinMark = showPinMark)
        }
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

/** 平时的列表：列不出来时的说明，或「置顶 / 今天 / 更早」（手动排序时「置顶 / 对话」，看归档时「已归档」）几组；非置顶首组的标题右边是排序控件，仅置顶非空时兜底挂在置顶组。 */
private fun LazyListScope.groupItems(
    groups: SessionGroups,
    problem: String?,
    rows: RowContext,
    onSort: (SessionSort) -> Unit,
    onToggleReorder: () -> Unit,
) {
    val sortButton: @Composable () -> Unit = {
        SessionSortButton(
            sort = groups.sort,
            onSort = onSort,
            canReorder = groups.canReorder && !rows.selecting,
            reordering = rows.reordering,
            onToggleReorder = onToggleReorder,
        )
    }
    if (problem != null) {
        item(key = "problem") {
            // 列不出来是一句出错提醒（和别处页面上的出错同一个样子），点它重读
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
    val pinned = groups.pinned
    val today = groups.today
    val canReorderRows = rows.reordering && groups.manual
    val hasUnpinned = today.isNotEmpty() || groups.earlier.isNotEmpty()
    sessionGroup(
        "pinned",
        Strings.sidebarPinned(),
        first = true,
        list = pinned,
        rows = rows,
        reordering = canReorderRows,
        trailing = sortButton.takeIf { !hasUnpinned },
        showPinMark = false,
    )
    sessionGroup(
        "today",
        Strings.sidebarToday(),
        first = pinned.isEmpty(),
        list = today,
        rows = rows,
        reordering = canReorderRows,
        trailing = sortButton,
    )
    val restKey = if (groups.manual) "chats" else "earlier"
    val restLabel =
        when {
            groups.showArchived -> Strings.sidebarArchivedCount(groups.archived.size)
            groups.manual -> Strings.sidebarChats()
            else -> Strings.sidebarEarlier()
        }
    sessionGroup(
        restKey,
        restLabel,
        first = pinned.isEmpty() && today.isEmpty(),
        list = groups.earlier,
        rows = rows,
        reordering = canReorderRows,
        trailing = sortButton.takeIf { today.isEmpty() },
    )
}

/** 分组标题；[trailing]（排序按钮）靠右与标题文字垂直居中对齐，图标右缘对齐会话行文字缩进。 */
@Composable
private fun SectionHeader(
    label: String,
    first: Boolean,
    trailing: (@Composable () -> Unit)? = null,
) {
    // 按钮比图标每边多出一圈，往外让出这一圈，图标的边才落在会话行文字的缩进上
    val endPadding =
        if (trailing != null) PaneHorizontalPadding + RowHorizontalPadding - SortButtonSize.inset
        else PaneHorizontalPadding + RowHorizontalPadding
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .padding(
                    start = PaneHorizontalPadding + RowHorizontalPadding,
                    end = endPadding,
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
        if (trailing != null) {
            Spacer(Modifier.width(8.dp))
            trailing()
        }
    }
}
