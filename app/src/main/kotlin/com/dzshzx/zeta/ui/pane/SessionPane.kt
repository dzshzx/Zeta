package com.dzshzx.zeta.ui.pane

import android.content.Context
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.PlatformCoordinator
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.copySessionLinkAction
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalDrafts
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSessionList
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.PageBlurHost
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.paneBaseColor
import com.dzshzx.zeta.ui.components.miuix.rememberPageBackdrop
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.withContext

/** 侧栏的外沿线：设备入口、卡片、搜索框的左缘，新对话、设置两个图标和卡片的右缘，都离侧栏边这么远。 */
internal val PaneHorizontalPadding = 16.dp

/**
 * 侧栏：设备切换 + 新对话；“置顶 / 今天 / 更早”分组的历史会话；底部搜索框、归档入口和设置。 搜索时列表换成结果：标题当场比对，对话内容交给助手在 Debian 里边找边出。
 * 长按菜单里的“选择”进入多选（见 SessionSelection.kt），[revealed] 是侧栏是否正露在外面，收起时退出多选。
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun SessionPane(
    width: Dp,
    sessions: List<SessionSummary>,
    currentSessionId: String?,
    revealed: Boolean,
    statusOf: (String) -> SessionStatus?,
    onNewChat: () -> Unit,
    onOpen: (SessionSummary) -> Unit,
    onDelete: (SessionSummary) -> Unit,
    onRename: (SessionSummary, String) -> Unit,
    onArchive: (SessionSummary, Boolean) -> Unit,
    onOpenSettings: () -> Unit,
    /** 打开后台任务面板（全部对话的）。 */
    onOpenBackgroundTasks: () -> Unit = {},
    /** 上层没有盖着别的页面时才允许侧栏拦截返回键。 */
    backHandlerEnabled: Boolean = true,
    modifier: Modifier = Modifier,
) {
    val deviceSettings = LocalDeviceSettings.current
    val conversations = LocalConversations.current
    val sessionList = LocalSessionList.current
    val drafts = LocalDrafts.current
    val platform = LocalPlatform.current
    val context = LocalContext.current
    val focusManager = LocalFocusManager.current

    var flow by remember { mutableStateOf(SessionPaneFlowState()) }
    // 搜索统一交由 zeta-hub 的 search / search.clear 检索
    var query by rememberSaveable { mutableStateOf("") }
    val listState = rememberLazyListState()
    val reorderState = rememberSessionReorderState(listState, sessionList::move)

    val exitSelection: () -> Unit = { flow = flow.exitSelection() }
    val exitReorder: () -> Unit = {
        reorderState.cancel()
        flow = flow.exitReorder()
    }
    val dropFar: (Collection<SessionSummary>) -> Unit = { flow = flow.dropFarRevealed(it) }
    val exporter = rememberSessionExporter(onSavedMany = exitSelection)
    val pins = sessionList.pinnedKeys

    LaunchedEffect(deviceSettings.backend, deviceSettings.allHosts) {
        reorderState.cancel()
        flow = flow.onHostChanged()
    }

    val needle = query.trim()
    val searching = needle.isNotEmpty()
    val paneSearch = rememberPaneSearch(sessionList, needle)
    val results = paneSearch.results

    // 先后照中枢推来的；调整顺序时不带只在本地定位的 farRevealed，免得对不在中枢列表里的会话发 move
    val sort = sessionList.sort
    val all =
        remember(
            sessions,
            flow.farRevealed,
            flow.reordering,
            deviceSettings.backend,
            deviceSettings.allHosts,
        ) {
            withFarSessions(
                sessions,
                if (flow.reordering) emptyList() else flow.farRevealed,
                deviceSettings.backend,
                deviceSettings.allHosts,
            )
        }
    val actions =
        paneRowActions(
            context = context,
            focusManager = focusManager,
            conversations = conversations,
            sessionList = sessionList,
            exporter = exporter,
            onOpen = onOpen,
            onArchive = onArchive,
            onClearQuery = { query = "" },
            onDropFar = dropFar,
            onUpdateFlow = { transform -> flow = transform(flow) },
        )
    val groups =
        remember(all, pins, flow.showArchived, sort) {
            SessionGroups(all, pins, flow.showArchived, sort)
        }
    ResetArchivedWhenEmpty(
        showArchived = flow.showArchived,
        archivedEmpty = groups.archived.isEmpty(),
        onReset = { flow = flow.resetArchivedIfEmpty(archivedEmpty = true) },
    )
    // 多选：全选管的是眼前这份列表（搜索结果、归档或主列表）；选中的按列表里的顺序取，已经不在的不算
    val selectable = if (searching) results else groups.visible
    val chosen =
        remember(selectable, flow.selectedIds) { chosenSessions(selectable, flow.selectedIds) }

    // 存储页请侧栏定位一个会话（见 SessionReveal）：侧栏露出来以后切到它所在的列表，滚过去，高亮一会儿
    KeepAtTop(listState, if (searching) results else groups, enabled = !flow.reordering)
    val revealState =
        rememberRevealEffect(
            revealed = revealed,
            all = all,
            listedGroups = groups.listed,
            problem = sessionList.problem,
            deviceSettings = deviceSettings,
            sessionList = sessionList,
            platform = platform,
            listState = listState,
            reorderState = reorderState,
            onClearQuery = { query = "" },
            onUpdateFlow = { transform -> flow = transform(flow) },
        )
    ResetScrollOnViewChange(
        listState = listState,
        viewKey =
            listOf(
                searching,
                needle,
                flow.showArchived,
                deviceSettings.backend,
                deviceSettings.allHosts,
                sort,
            ),
        skip = revealState.revealing,
    )

    val rows =
        RowContext(
            currentSessionId = currentSessionId,
            flash = revealState.flash,
            statusOf = statusOf,
            drafts = drafts,
            sessionList = sessionList,
            conversations = conversations,
            pins = pins,
            highlight = needle,
            mode = flow.mode,
            reorderState = reorderState,
            actions = actions,
        )

    val paneBackdrop = rememberPageBackdrop()
    val density = LocalDensity.current
    var headerHeightPx by remember { mutableIntStateOf(0) }
    var footerHeightPx by remember { mutableIntStateOf(0) }
    val listPadding =
        remember(density) {
            PaneDynamicPadding(
                density = density,
                topExtra = 2.dp,
                bottomExtra = 16.dp,
                topPx = { headerHeightPx },
                bottomPx = { footerHeightPx },
            )
        }
    val fadeColor = paneBaseColor()
    val effectiveSearchExpanded = flow.canExpandSearch(revealed)

    Box(modifier = modifier.width(width).fillMaxSize()) {
        PaneListLayer(
            activeBackdrop = paneBackdrop.takeIf { revealed },
            fadeColor = fadeColor,
            deviceSettings = deviceSettings,
            sessionList = sessionList,
            listState = listState,
            reorderDragging = reorderState.draggingKey != null,
            listPadding = listPadding,
            selecting = flow.selecting,
            searching = searching,
            results = results,
            hits = paneSearch.hits,
            searchProgress = paneSearch.progress,
            groups = groups,
            rows = rows,
            onExitReorder = exitReorder,
            onOpenBackgroundTasks = onOpenBackgroundTasks,
            onSort = { nextSort ->
                flow = applyPaneSort(flow, nextSort, sessionList, reorderState)
            },
            onToggleReorder = {
                flow =
                    togglePaneReorder(
                        flow = flow,
                        queryBlank = query.isBlank(),
                        focusManager = focusManager,
                        reorderState = reorderState,
                        onClearQuery = { query = "" },
                    )
            },
        )
        val topScrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }
        PageBlurHost(paneBackdrop) {
            PaneTopOverlay(
                backdrop = paneBackdrop,
                blurEnabled = revealed,
                scrolled = topScrolled,
                surface = fadeColor,
                onHeightChanged = { headerHeightPx = it },
            ) {
                PaneHeaderBar(
                    selecting = flow.selecting,
                    onExitReorder = exitReorder,
                    chosenCount = chosen.size,
                    allSelected = allSelected(flow.selectedIds, selectable),
                    canSelectAll = selectable.isNotEmpty(),
                    onToggleAll = { flow = flow.toggleSelectAll(selectable) },
                    onExitSelection = exitSelection,
                    onNewChat = {
                        exitReorder()
                        onNewChat()
                    },
                )
            }
            PaneBottomOverlay(
                backdrop = paneBackdrop,
                blurEnabled = revealed,
                surface = fadeColor,
                onHeightChanged = { footerHeightPx = it },
            ) {
                PaneFooter(
                    selecting = flow.selecting,
                    chosen = chosen,
                    conversations = conversations,
                    sessionList = sessionList,
                    platform = platform,
                    exporter = exporter,
                    query = query,
                    searchExpanded = effectiveSearchExpanded,
                    searching = searching,
                    showArchived = flow.showArchived,
                    archivedCount = groups.archived.size,
                    onQueryChange = { query = it },
                    onSearchExpandedChange = { flow = flow.setSearchExpanded(it) },
                    onShowArchived = { show ->
                        flow = applyShowArchived(flow, show, reorderState)
                    },
                    onOpenSettings = {
                        exitReorder()
                        onOpenSettings()
                    },
                    onConfirm = { flow = flow.openConfirm(it) },
                    onBatchDelete = { skipped, removable ->
                        flow = flow.openBatchDelete(removable, skipped)
                    },
                    onDropFar = dropFar,
                    onExitSelection = exitSelection,
                )
            }
        }
    }

    DismissEmptySearchOnImeHide(
        active = effectiveSearchExpanded && backHandlerEnabled,
        queryEmpty = query.isEmpty(),
        onDismiss = {
            focusManager.clearFocus()
            flow = flow.collapseSearch()
        },
    )

    // 注册在多选/调序与弹窗之前，保证返回顺序：弹窗/菜单 -> 多选/调序 -> 退出搜索 -> 关闭侧栏
    SearchBackHandler(
        revealed = revealed,
        backHandlerEnabled = backHandlerEnabled,
        mode = flow.mode,
        active = query.isNotEmpty() || flow.searchExpanded,
        onExitSearch = {
            query = ""
            flow = flow.collapseSearch()
        },
    )
    PaneModeEffects(
        revealed = revealed,
        backHandlerEnabled = backHandlerEnabled,
        mode = flow.mode,
        canKeepReorder = groups.canReorder && !searching && !flow.selecting,
        pinned = groups.pinned,
        chats = groups.earlier,
        reorderState = reorderState,
        onPaneHidden = {
            reorderState.cancel()
            flow = flow.onPaneHidden(queryEmpty = query.isEmpty())
        },
        onExitMode = {
            reorderState.cancel()
            flow = flow.exitActiveMode()
        },
        onExitReorder = exitReorder,
    )
    SessionPaneDialogs(
        dialog = flow.dialog,
        sessionList = sessionList,
        platform = platform,
        onDeleteSession = onDelete,
        onRenameSession = onRename,
        onRenameDraftChange = { flow = flow.updateRenameDraft(it) },
        onDropFar = dropFar,
        onFinishAndExitSelection = { flow = flow.finishDialogAndExitSelection() },
        onDismiss = { flow = flow.dismissDialog() },
    )
}

/** 构造单行会话的操作集合，把归档判定与流转更新集中收口。 */
private fun paneRowActions(
    context: Context,
    focusManager: FocusManager,
    conversations: ConversationStore,
    sessionList: SessionList,
    exporter: SessionExporter,
    onOpen: (SessionSummary) -> Unit,
    onArchive: (SessionSummary, Boolean) -> Unit,
    onClearQuery: () -> Unit,
    onDropFar: (Collection<SessionSummary>) -> Unit,
    onUpdateFlow: ((SessionPaneFlowState) -> SessionPaneFlowState) -> Unit,
): RowActions =
    RowActions(
        open = { session ->
            focusManager.clearFocus()
            onOpen(session)
            onClearQuery()
            onUpdateFlow { it.onOpenSession() }
        },
        select = { session ->
            focusManager.clearFocus()
            onUpdateFlow { it.enterSelection(session.id) }
        },
        toggle = { session -> onUpdateFlow { it.toggleSelected(session.id) } },
        togglePin = sessionList::togglePin,
        rename = { session -> onUpdateFlow { it.openRename(session) } },
        copyLink = { session -> copySessionLinkAction(context, session.sessionLink)?.invoke() },
        export = exporter.save,
        share = exporter.share,
        archive = { session ->
            val prompt =
                askArchive(conversations, sessionList, listOf(session), !session.archived) {
                    onDropFar(listOf(session))
                }
            if (prompt != null) {
                onUpdateFlow { it.openConfirm(prompt) }
            } else {
                onArchive(session, !session.archived)
                onDropFar(listOf(session))
            }
        },
        end = { session ->
            val prompt = askEnd(conversations, sessionList, listOf(session))
            onUpdateFlow { it.openConfirm(prompt) }
        },
        delete = { session ->
            val prompt = deletePrompt(session, sessionList::isActive)
            onUpdateFlow { it.openDelete(prompt) }
        },
    )

/** 切换侧栏原地调序态：已在调序时取消拖动并退出，否则清理焦点与空白搜索词后开启。 */
private fun togglePaneReorder(
    flow: SessionPaneFlowState,
    queryBlank: Boolean,
    focusManager: FocusManager,
    reorderState: SessionReorderState,
    onClearQuery: () -> Unit,
): SessionPaneFlowState {
    if (flow.reordering) {
        reorderState.cancel()
        return flow.exitReorder()
    }
    focusManager.clearFocus()
    if (queryBlank) onClearQuery()
    return flow.enterReorder(queryBlank = queryBlank)
}

/** 切换排序方式：切离手动排序时同步取消拖动并退出调序态，避免首帧错用调序行容器。 */
private fun applyPaneSort(
    flow: SessionPaneFlowState,
    sort: SessionSort,
    sessionList: SessionList,
    reorderState: SessionReorderState,
): SessionPaneFlowState {
    if (sort != SessionSort.Manual) reorderState.cancel()
    sessionList.setSort(sort)
    return flow.onSortChanged(sort)
}

/** 切换归档视图：进入归档时同步取消拖动并退出调序态。 */
private fun applyShowArchived(
    flow: SessionPaneFlowState,
    show: Boolean,
    reorderState: SessionReorderState,
): SessionPaneFlowState {
    if (show) reorderState.cancel()
    return flow.setShowArchived(show)
}

/** 存储页定位会话时的瞬态高亮与滚动状态。 */
private class RevealUiState(val flash: String?, val revealing: Boolean)

/** 响应存储页发来的定位请求：切到目标会话所在列表，滚动到对应行并短暂高亮。 */
@Composable
private fun rememberRevealEffect(
    revealed: Boolean,
    all: List<SessionSummary>,
    listedGroups: List<List<SessionSummary>>,
    problem: String?,
    deviceSettings: DeviceSettingsStore,
    sessionList: SessionList,
    platform: PlatformCoordinator,
    listState: LazyListState,
    reorderState: SessionReorderState,
    onClearQuery: () -> Unit,
    onUpdateFlow: ((SessionPaneFlowState) -> SessionPaneFlowState) -> Unit,
): RevealUiState {
    var flash by remember { mutableStateOf<String?>(null) }
    var revealing by remember { mutableStateOf(false) }
    val allNow by rememberUpdatedState(all)
    val groupsNow by rememberUpdatedState(listedGroups)
    val problemNow by rememberUpdatedState(problem)
    RevealRequests(revealed) { id ->
        val target =
            findRevealTarget(id, deviceSettings, sessionList, platform, allNow) { fetched ->
                onUpdateFlow { it.addFarRevealed(fetched) }
            } ?: return@RevealRequests
        revealing = true
        onClearQuery()
        reorderState.cancel()
        onUpdateFlow { it.onRevealTarget(archived = target.archived) }
        flash = id
        try {
            // 等列表按新的分组排好再滚
            withFrameNanos {}
            withFrameNanos {}
            val leadingItems = 1 + if (problemNow != null) 1 else 0
            revealIndex(groupsNow, id, leadingItems)?.let { listState.animateScrollToItem(it) }
            revealing = false
            delay(1800)
        } finally {
            revealing = false
            flash = null
        }
    }
    return RevealUiState(flash = flash, revealing = revealing)
}

/** 归档列表变空时退出归档视图。 */
@Composable
private fun ResetArchivedWhenEmpty(
    showArchived: Boolean,
    archivedEmpty: Boolean,
    onReset: () -> Unit,
) {
    LaunchedEffect(showArchived, archivedEmpty) {
        if (showArchived && archivedEmpty) onReset()
    }
}

/** 侧栏搜索视图状态：命中会话列表、正文片段与进度。 */
private class PaneSearchView(
    val results: List<SessionSummary>,
    val hits: Map<String, String>,
    val progress: SessionSearchProgress,
)

/** 将侧栏搜索词转发给 `zeta-hub` 的 `search` / `search.clear`。 */
@Composable
private fun rememberPaneSearch(sessionList: SessionList, needle: String): PaneSearchView {
    LaunchedEffect(needle) {
        if (needle.isEmpty()) sessionList.clearSearch() else sessionList.search(needle)
    }
    return PaneSearchView(
        results = sessionList.searchResults,
        hits = sessionList.searchSnippets,
        progress = sessionList.searchProgress,
    )
}

/** 存储页要定位的会话：列表里有就用它，没有就到主机上单独取（取来的交给 [onFetched]）；找不到时提示一声，返回 null。 */
private suspend fun findRevealTarget(
    id: String,
    deviceSettings: DeviceSettingsStore,
    sessionList: SessionList,
    platform: PlatformCoordinator,
    known: List<SessionSummary>,
    onFetched: (SessionSummary) -> Unit,
): SessionSummary? {
    known
        .firstOrNull { it.id == id }
        ?.let {
            return it
        }
    val backend = deviceSettings.backend
    val found = withContext(Dispatchers.IO) { sessionList.find(listOf(id), backend) }
    if (found == null) {
        val who =
            if (backend == Backends.LOCAL) Strings.sidebarLookupLinux()
            else Strings.sidebarLookupDevice(deviceSettings.backendName(backend))
        platform.toast(Strings.sidebarLookupNoResponse(who), long = true)
        return null
    }
    val target = found.firstOrNull()
    if (target == null) {
        platform.toast(Strings.sidebarLookupEmpty())
        return null
    }
    onFetched(target)
    return target
}

/** 多选与调整顺序模式的退出边界：侧栏收起、按返回键、不再满足条件，或后台推送改变拖动组成员时自动收口。 */
@Composable
private fun PaneModeEffects(
    revealed: Boolean,
    backHandlerEnabled: Boolean,
    mode: SessionPaneMode,
    canKeepReorder: Boolean,
    pinned: List<SessionSummary>,
    chats: List<SessionSummary>,
    reorderState: SessionReorderState,
    onPaneHidden: () -> Unit,
    onExitMode: () -> Unit,
    onExitReorder: () -> Unit,
) {
    val reordering = mode is SessionPaneMode.Reordering
    LaunchedEffect(revealed) { if (!revealed) onPaneHidden() }
    LaunchedEffect(canKeepReorder, reordering) {
        if (reordering && !canKeepReorder) onExitReorder()
    }
    LaunchedEffect(pinned, chats, reordering) {
        if (!reordering) return@LaunchedEffect
        reorderState.syncGroupMembers("pinned", pinned)
        reorderState.syncGroupMembers("chats", chats)
    }
    BackHandler(
        enabled = mode != SessionPaneMode.Browse && revealed && backHandlerEnabled,
        onBack = onExitMode,
    )
}

/** 侧栏首行顶栏：多选头或常态顶栏（固定 56dp，与聊天页顶栏对齐）。 */
@Composable
private fun PaneHeaderBar(
    selecting: Boolean,
    onExitReorder: () -> Unit,
    chosenCount: Int,
    allSelected: Boolean,
    canSelectAll: Boolean,
    onToggleAll: () -> Unit,
    onExitSelection: () -> Unit,
    onNewChat: () -> Unit,
) {
    if (selecting) {
        SelectionHeader(
            count = chosenCount,
            allSelected = allSelected,
            canSelectAll = canSelectAll,
            onToggleAll = onToggleAll,
            onExit = onExitSelection,
        )
    } else {
        PaneTopHeader(onExitReorder, onNewChat)
    }
}

/** 侧栏顶上：左侧设备切换胶囊，右侧新对话键，单行与聊天页顶栏等高。 */
@Composable
private fun PaneTopHeader(onExitReorder: () -> Unit, onNewChat: () -> Unit) {
    Row(
        modifier =
            Modifier.fillMaxWidth().height(56.dp).padding(horizontal = PaneHorizontalPadding),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
            HostSwitcher(forList = true, glass = true, onSelected = onExitReorder)
        }
        Spacer(Modifier.width(8.dp))
        IconActionButton(
            icon = ZetaIcons.NewChat,
            contentDescription = Strings.sidebarNewConversation(),
            glass = true,
            onClick = onNewChat,
        )
    }
}

/** 搜索态的返回拦截：清空搜索词并收起搜索态、焦点与键盘。 */
@Composable
private fun SearchBackHandler(
    revealed: Boolean,
    backHandlerEnabled: Boolean,
    mode: SessionPaneMode,
    active: Boolean,
    onExitSearch: () -> Unit,
) {
    val focusManager = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    BackHandler(
        enabled = revealed && backHandlerEnabled && mode == SessionPaneMode.Browse && active,
    ) {
        onExitSearch()
        focusManager.clearFocus()
        keyboard?.hide()
    }
}

/** 侧栏底部区域：多选操作栏或搜索/归档/设置底栏。 */
@Composable
private fun PaneFooter(
    selecting: Boolean,
    chosen: List<SessionSummary>,
    conversations: ConversationStore,
    sessionList: SessionList,
    platform: PlatformCoordinator,
    exporter: SessionExporter,
    query: String,
    searchExpanded: Boolean,
    searching: Boolean,
    showArchived: Boolean,
    archivedCount: Int,
    onQueryChange: (String) -> Unit,
    onSearchExpandedChange: (Boolean) -> Unit,
    onShowArchived: (Boolean) -> Unit,
    onOpenSettings: () -> Unit,
    onConfirm: (ConfirmPrompt) -> Unit,
    onBatchDelete: (skipped: Int, removable: List<SessionSummary>) -> Unit,
    onDropFar: (Collection<SessionSummary>) -> Unit,
    onExitSelection: () -> Unit,
) {
    if (selecting) {
        val archive = archiveAction(chosen)
        SelectionActions(
            count = chosen.size,
            archive = archive,
            onArchive = {
                val changing = chosen.filter { it.archived != archive }
                askArchive(conversations, sessionList, changing, archive) { onDropFar(changing) }
                    ?.let(onConfirm)
                    ?: run {
                        sessionList.archive(changing, archive)
                        onDropFar(changing)
                        onExitSelection()
                    }
            },
            onExport = { exporter.saveAll(chosen) },
            onEnd =
                endable(chosen)
                    .takeIf { it.isNotEmpty() }
                    ?.let { live -> { onConfirm(askEnd(conversations, sessionList, live)) } },
            onDelete = {
                askBatchDelete(chosen, sessionList, platform) { removable ->
                    onBatchDelete(chosen.size - removable.size, removable)
                }
            },
            modifier = Modifier.fillMaxWidth(),
        )
    } else {
        PaneBottomBar(
            query = query,
            searchExpanded = searchExpanded,
            onQueryChange = onQueryChange,
            onSearchExpandedChange = onSearchExpandedChange,
            searching = searching,
            showArchived = showArchived,
            archivedCount = archivedCount,
            onShowArchived = onShowArchived,
            onOpenSettings = onOpenSettings,
        )
    }
}

/** 延迟到列表测量阶段读取顶底栏像素高度，避免 onSizeChanged 引发整块 SessionPane 重组。 */
@Stable
private class PaneDynamicPadding(
    private val density: Density,
    private val topExtra: Dp,
    private val bottomExtra: Dp,
    private val topPx: () -> Int,
    private val bottomPx: () -> Int,
) : PaddingValues {
    override fun calculateLeftPadding(layoutDirection: LayoutDirection) = 0.dp

    override fun calculateTopPadding() = with(density) { topPx().toDp() } + topExtra

    override fun calculateRightPadding(layoutDirection: LayoutDirection) = 0.dp

    override fun calculateBottomPadding() = with(density) { bottomPx().toDp() } + bottomExtra
}

/** 侧栏露着时（[revealed]）接存储页发来的定位请求（见 SessionReveal），一个个交给 [onReveal]。 */
@Composable
private fun RevealRequests(revealed: Boolean, onReveal: suspend (String) -> Unit) {
    val reveal by rememberUpdatedState(onReveal)
    LaunchedEffect(revealed) {
        if (!revealed) return@LaunchedEffect
        snapshotFlow { SessionReveal.request }
            .filterNotNull()
            .collectLatest { id ->
                SessionReveal.request = null
                reveal(id)
            }
    }
}
