package com.dzshzx.zeta.ui.pane

import android.content.Context
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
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
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.PlatformCoordinator
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.copySessionLinkAction
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.DynamicInsetPadding
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalDrafts
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSessionList
import com.dzshzx.zeta.ui.components.miuix.BlurInteractionTracker
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LocalPageBackdrop
import com.dzshzx.zeta.ui.components.miuix.PageBlurHost
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.paneBaseColor
import com.dzshzx.zeta.ui.components.miuix.rememberPageBackdrop
import com.dzshzx.zeta.ui.components.miuix.trackBlurInteraction
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults

/** 侧栏的外沿线：设备入口、卡片、搜索框与顶底栏圆钮统一对齐全应用顶栏水平边距（12dp），分组标题由此落在 12+16=28dp。 */
internal val PaneHorizontalPadding = GlassTopAppBarDefaults.HorizontalPadding

/**
 * 侧栏：设备切换 + 新对话；“置顶 / 对话”两组手动排序的历史会话；底部搜索框、归档入口和设置。搜索时列表换成结果：标题当场比对，对话内容交给助手在 Debian 里边找边出。
 * 长按菜单里的“选择”进入多选（见 SessionSelection.kt），长按后不松手上下拖动即可排序或拖进/拖出置顶，[revealed] 是侧栏是否正露在外面，收起时退出多选。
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
    onOpenSettings: () -> Unit,
    /** 打开后台任务面板（全部对话的）。 */
    onOpenBackgroundTasks: () -> Unit = {},
    /** 上层没有盖着别的页面时才允许侧栏拦截返回键。 */
    backHandlerEnabled: Boolean = true,
    modifier: Modifier = Modifier,
) {
    // 抽屉首次拖出或打开前延迟构建会话列表与顶底栏等重子树，同时保持外层占位供布局读取
    var everActive by rememberSaveable { mutableStateOf(revealed) }
    if (revealed || !LocalPageOccluded.current) everActive = true
    if (!everActive) {
        Box(modifier.width(width).fillMaxSize())
        return
    }
    SessionPaneBody(
        width = width,
        sessions = sessions,
        currentSessionId = currentSessionId,
        revealed = revealed,
        statusOf = statusOf,
        onNewChat = onNewChat,
        onOpen = onOpen,
        onDelete = onDelete,
        onRename = onRename,
        onOpenSettings = onOpenSettings,
        onOpenBackgroundTasks = onOpenBackgroundTasks,
        backHandlerEnabled = backHandlerEnabled,
        modifier = modifier,
    )
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun SessionPaneBody(
    width: Dp,
    sessions: List<SessionSummary>,
    currentSessionId: String?,
    revealed: Boolean,
    statusOf: (String) -> SessionStatus?,
    onNewChat: () -> Unit,
    onOpen: (SessionSummary) -> Unit,
    onDelete: (SessionSummary) -> Unit,
    onRename: (SessionSummary, String) -> Unit,
    onOpenSettings: () -> Unit,
    onOpenBackgroundTasks: () -> Unit,
    backHandlerEnabled: Boolean,
    modifier: Modifier,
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
    val cancelDrag: () -> Unit = reorderState::cancel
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

    // 先后照中枢推来的；加上存储页单独定位的 farRevealed
    val all =
        remember(
            sessions,
            flow.farRevealed,
            deviceSettings.backend,
            deviceSettings.allHosts,
        ) {
            withFarSessions(
                sessions,
                flow.farRevealed,
                deviceSettings.backend,
                deviceSettings.allHosts,
            )
        }
    val farKeys =
        remember(all, sessions.size) {
            if (all.size <= sessions.size) emptySet()
            else all.subList(sessions.size, all.size).mapTo(HashSet()) { it.pinKey }
        }
    val latestOnOpen by rememberUpdatedState(onOpen)
    val actions =
        remember(context, focusManager, sessionList, exporter, dropFar) {
            paneRowActions(
                context = context,
                focusManager = focusManager,
                sessionList = sessionList,
                exporter = exporter,
                onOpen = { latestOnOpen(it) },
                onClearQuery = { query = "" },
                onDropFar = dropFar,
                currentEpoch = { flow.actionEpoch },
                onUpdateFlow = { transform -> flow = transform(flow) },
            )
        }
    val groups =
        remember(all, pins, flow.showArchived) {
            SessionGroups(all, pins, flow.showArchived)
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
    KeepAtTop(
        listState,
        if (searching) results else groups,
        enabled = reorderState.draggingKey == null,
    )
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

    val parentBackdrop = LocalPageBackdrop.current as? PageLayerBackdrop
    val fadeColor = paneBaseColor()
    val paneBackdrop = rememberPageBackdrop(parent = parentBackdrop, backgroundColor = fadeColor)
    val interaction = remember { BlurInteractionTracker() }
    val density = LocalDensity.current
    var headerHeightPx by remember { mutableIntStateOf(0) }
    var footerHeightPx by remember { mutableIntStateOf(0) }
    val listPadding =
        remember(density) {
            DynamicInsetPadding(
                density = density,
                topExtra = 2.dp,
                bottomExtra = 16.dp,
                topPx = { headerHeightPx },
                bottomPx = { footerHeightPx },
            )
        }
    val effectiveSearchExpanded = flow.canExpandSearch(revealed)
    val topScrolled = remember(listState) { derivedStateOf { listState.canScrollBackward } }
    val isTopScrolled = remember(topScrolled) { { topScrolled.value } }

    CompositionLocalProvider(LocalHostName provides rowHostName(deviceSettings)) {
        Box(modifier = modifier.width(width).fillMaxSize().trackBlurInteraction(interaction)) {
            PaneListLayer(
                activeBackdrop = paneBackdrop.takeIf { revealed },
                interaction = interaction,
                fadeColor = fadeColor,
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
                onCancelDrag = cancelDrag,
                onOpenBackgroundTasks = onOpenBackgroundTasks,
            )
            PageBlurHost(paneBackdrop.takeIf { revealed }) {
                PaneTopOverlay(
                    isScrolled = isTopScrolled,
                    surface = fadeColor,
                    onHeightChanged = { headerHeightPx = it },
                ) {
                    PaneHeaderBar(
                        selecting = flow.selecting,
                        onCancelDrag = cancelDrag,
                        chosenCount = chosen.size,
                        allSelected = allSelected(flow.selectedIds, selectable),
                        canSelectAll = selectable.isNotEmpty(),
                        onToggleAll = { flow = flow.toggleSelectAll(selectable) },
                        onExitSelection = exitSelection,
                        onNewChat = {
                            cancelDrag()
                            onNewChat()
                        },
                    )
                }
                PaneBottomOverlay(
                    surface = fadeColor,
                    onHeightChanged = { footerHeightPx = it },
                ) {
                    PaneFooter(
                        selecting = flow.selecting,
                        actionEpoch = flow.actionEpoch,
                        chosen = chosen,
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
                            if (show) reorderState.cancel()
                            flow = flow.setShowArchived(show)
                        },
                        onOpenSettings = {
                            cancelDrag()
                            onOpenSettings()
                        },
                        onConfirm = { epoch, prompt ->
                            flow = flow.openConfirmIfCurrent(epoch, prompt)
                        },
                        onBatchDelete = { skipped, removable ->
                            flow = flow.openBatchDelete(removable, skipped)
                        },
                        onDropFar = dropFar,
                        onExitSelection = { epoch -> flow = flow.exitSelectionIfCurrent(epoch) },
                    )
                }
                DraggedSessionOverlay(
                    state = reorderState,
                    minTopPx = headerHeightPx,
                    currentSessionId = currentSessionId,
                    statusOf = statusOf,
                    drafts = drafts,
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

    // 注册在多选与弹窗之前，保证返回顺序：弹窗/菜单 -> 多选 -> 退出搜索 -> 关闭侧栏
    SearchBackHandler(
        revealed = revealed,
        backHandlerEnabled = backHandlerEnabled,
        selecting = flow.selecting,
        active = query.isNotEmpty() || flow.searchExpanded,
        onExitSearch = {
            query = ""
            flow = flow.collapseSearch()
        },
    )
    PaneModeEffects(
        revealed = revealed,
        backHandlerEnabled = backHandlerEnabled,
        selecting = flow.selecting,
        pinned = groups.pinned,
        chats = groups.chats,
        farKeys = farKeys,
        reorderState = reorderState,
        onPaneHidden = {
            reorderState.cancel()
            flow = flow.onPaneHidden(queryEmpty = query.isEmpty())
        },
        onExitSelection = {
            reorderState.cancel()
            flow = flow.exitSelection()
        },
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

/** 构造单行会话的操作集合，把归档与结束请求统一交给中枢协议处理。 */
private fun paneRowActions(
    context: Context,
    focusManager: FocusManager,
    sessionList: SessionList,
    exporter: SessionExporter,
    onOpen: (SessionSummary) -> Unit,
    onClearQuery: () -> Unit,
    onDropFar: (Collection<SessionSummary>) -> Unit,
    currentEpoch: () -> Long,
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
            val epoch = currentEpoch()
            val targets = listOf(session)
            requestArchiveSessions(
                sessionList = sessionList,
                targets = targets,
                archived = !session.archived,
                onConfirm = { prompt ->
                    onUpdateFlow { it.openConfirmIfCurrent(epoch, prompt) }
                },
                onDropFar = { onDropFar(targets) },
            )
        },
        end = { session ->
            val epoch = currentEpoch()
            requestEndSessions(
                sessionList = sessionList,
                targets = listOf(session),
                onConfirm = { prompt ->
                    onUpdateFlow { it.openConfirmIfCurrent(epoch, prompt) }
                },
            )
        },
        delete = { session ->
            val prompt = deletePrompt(session, sessionList::isActive)
            onUpdateFlow { it.openDelete(prompt) }
        },
    )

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

/** 多选与拖动状态的退出边界：侧栏收起、按返回键，或后台推送改变拖动组成员时自动退出。 */
@Composable
private fun PaneModeEffects(
    revealed: Boolean,
    backHandlerEnabled: Boolean,
    selecting: Boolean,
    pinned: List<SessionSummary>,
    chats: List<SessionSummary>,
    farKeys: Set<String>,
    reorderState: SessionReorderState,
    onPaneHidden: () -> Unit,
    onExitSelection: () -> Unit,
) {
    LaunchedEffect(revealed) { if (!revealed) onPaneHidden() }
    LaunchedEffect(pinned, chats, farKeys) { reorderState.syncGroups(pinned, chats, farKeys) }
    BackHandler(
        enabled = selecting && revealed && backHandlerEnabled,
        onBack = onExitSelection,
    )
}

/** 侧栏首行顶栏：多选头或常态顶栏（主行 52dp + 底留白 4dp，与聊天页 [PageTopBar] 同轴等高）。 */
@Composable
private fun PaneHeaderBar(
    selecting: Boolean,
    onCancelDrag: () -> Unit,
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
        PaneTopHeader(onCancelDrag, onNewChat)
    }
}

/** 侧栏顶上：左侧设备切换胶囊，右侧新对话键，行壳由 [PaneTopBarRow] 统一对齐聊天页顶栏。 */
@Composable
private fun PaneTopHeader(onCancelDrag: () -> Unit, onNewChat: () -> Unit) {
    PaneTopBarRow {
        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
            HostSwitcher(forList = true, glass = true, onSelected = onCancelDrag)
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
    selecting: Boolean,
    active: Boolean,
    onExitSearch: () -> Unit,
) {
    val focusManager = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    BackHandler(
        enabled = revealed && backHandlerEnabled && !selecting && active,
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
    actionEpoch: Long,
    chosen: List<SessionSummary>,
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
    onConfirm: (Long, ConfirmPrompt) -> Unit,
    onBatchDelete: (skipped: Int, removable: List<SessionSummary>) -> Unit,
    onDropFar: (Collection<SessionSummary>) -> Unit,
    onExitSelection: (Long) -> Unit,
) {
    if (selecting) {
        val archive = archiveAction(chosen)
        SelectionActions(
            count = chosen.size,
            archive = archive,
            onArchive = {
                val epoch = actionEpoch
                val changing = chosen.filter { it.archived != archive }
                requestArchiveSessions(
                    sessionList = sessionList,
                    targets = changing,
                    archived = archive,
                    onConfirm = { prompt -> onConfirm(epoch, prompt) },
                    onDropFar = { onDropFar(changing) },
                    onDone = { onExitSelection(epoch) },
                )
            },
            onExport = { exporter.saveAll(chosen) },
            onEnd =
                endable(chosen)
                    .takeIf { it.isNotEmpty() }
                    ?.let { live ->
                        {
                            val epoch = actionEpoch
                            requestEndSessions(
                                sessionList = sessionList,
                                targets = live,
                                onConfirm = { prompt -> onConfirm(epoch, prompt) },
                                onDone = { onExitSelection(epoch) },
                            )
                        }
                    },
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

private fun requestArchiveSessions(
    sessionList: SessionList,
    targets: List<SessionSummary>,
    archived: Boolean,
    onConfirm: (ConfirmPrompt) -> Unit,
    onDropFar: () -> Unit,
    onDone: () -> Unit = {},
) {
    sessionList.archive(
        summaries = targets,
        archived = archived,
        confirmed = false,
        onConfirm = { cf ->
            onConfirm(
                ConfirmPrompt(cf.title, cf.summary, cf.button) {
                    sessionList.archive(targets, archived, confirmed = true, onDone = onDropFar)
                },
            )
        },
        onDone = {
            onDropFar()
            onDone()
        },
    )
}

private fun requestEndSessions(
    sessionList: SessionList,
    targets: List<SessionSummary>,
    onConfirm: (ConfirmPrompt) -> Unit,
    onDone: () -> Unit = {},
) {
    sessionList.end(
        summaries = targets,
        confirmed = false,
        onConfirm = { cf ->
            onConfirm(
                ConfirmPrompt(cf.title, cf.summary, cf.button) {
                    sessionList.end(targets, confirmed = true)
                },
            )
        },
        onDone = onDone,
    )
}
