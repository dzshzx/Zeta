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
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSessionList
import com.dzshzx.zeta.ui.components.StableList
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.TopBarHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.paneBaseColor
import com.dzshzx.zeta.ui.components.toStableList
import com.dzshzx.zeta.ui.components.toStableMap
import com.dzshzx.zeta.ui.components.whileStarted
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.withContext

internal val PaneHorizontalPadding = TopBarHorizontalPadding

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
    onOpenBackgroundTasks: () -> Unit = {},
    backHandlerEnabled: Boolean = true,
    modifier: Modifier = Modifier,
    active: Boolean = revealed,
) {
    var everActive by rememberSaveable { mutableStateOf(active) }
    if (active) everActive = true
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
    var query by rememberSaveable { mutableStateOf("") }
    val listState = rememberLazyListState()
    val reorderState = rememberSessionReorderState(listState, sessionList::move)

    val exitSelection: () -> Unit = { flow = flow.exitSelection() }
    val cancelDrag: () -> Unit = reorderState::cancel
    val dropFar: (Collection<SessionSummary>) -> Unit = { flow = flow.dropFarRevealed(it) }
    val exporter = rememberSessionExporter(onSavedMany = exitSelection)
    val pins = whileStarted { sessionList.pinnedKeys }
    val problem = whileStarted { sessionList.problem }

    LaunchedEffect(deviceSettings.backend, deviceSettings.allHosts) {
        reorderState.cancel()
        flow = flow.onHostChanged()
    }

    val needle = query.trim()
    val searching = needle.isNotEmpty()
    val paneSearch = rememberPaneSearch(sessionList, needle)
    val results = paneSearch.results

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
    val (archivedSessions, activeSessions) = remember(all) { all.partition { it.archived } }
    val latestStatusOf by rememberUpdatedState(statusOf)
    val showQuickFilters = !flow.showArchived && !flow.selecting && !searching
    val quickFilterCountsState =
        remember(activeSessions, showQuickFilters) {
            derivedStateOf {
                if (!showQuickFilters) {
                    SessionQuickFilterCounts(0, 0)
                } else {
                    countSessionsForQuickFilter(activeSessions, latestStatusOf)
                }
            }
        }
    val quickFilterCounts = quickFilterCountsState.value
    val needQuickFilter = !flow.showArchived && flow.quickFilter != SessionQuickFilter.All
    val filteredVisibleState =
        remember(activeSessions, flow.quickFilter, needQuickFilter) {
            derivedStateOf {
                if (needQuickFilter) {
                    filterSessionsByQuickFilter(
                        activeSessions,
                        flow.quickFilter,
                        latestStatusOf,
                    )
                } else {
                    null
                }
            }
        }
    val filteredVisible = filteredVisibleState.value
    val groups =
        remember(
            archivedSessions,
            activeSessions,
            filteredVisible,
            pins,
            flow.showArchived,
            flow.quickFilter,
        ) {
            SessionGroups(
                archivedList = archivedSessions,
                activeList = activeSessions,
                pins = pins,
                showArchived = flow.showArchived,
                quickFilter = flow.quickFilter,
                filteredVisible = filteredVisible,
            )
        }
    ResetArchivedWhenEmpty(
        showArchived = flow.showArchived,
        archivedEmpty = groups.archived.isEmpty(),
        onReset = { flow = flow.resetArchivedIfEmpty(archivedEmpty = true) },
    )
    val selectable = if (searching) results else groups.visible
    val chosen =
        remember(selectable, flow.selectedIds) {
            chosenSessions(selectable, flow.selectedIds).toStableList()
        }
    val listModel =
        remember(results, paneSearch.hits, paneSearch.progress, groups) {
            SessionPaneListModel(
                results = results.toStableList(),
                hits = paneSearch.hits.toStableMap(),
                searchProgress = paneSearch.progress,
                groups = groups,
            )
        }

    KeepAtTop(
        listState,
        if (searching) results else groups,
        enabled = reorderState.draggingKey == null && reorderState.settling == null,
    )
    val revealState =
        rememberRevealEffect(
            revealed = revealed,
            all = all,
            listedGroups = groups.listed,
            problem = problem,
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
                flow.quickFilter,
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

    val fadeColor = paneBaseColor()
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
        Box(modifier = modifier.width(width).fillMaxSize()) {
            PaneListLayer(
                fadeColor = fadeColor,
                sessionList = sessionList,
                listState = listState,
                reorderDragging = reorderState.draggingKey != null,
                listPadding = listPadding,
                selecting = flow.selecting,
                searching = searching,
                model = listModel,
                rows = rows,
                onCancelDrag = cancelDrag,
                onOpenBackgroundTasks = onOpenBackgroundTasks,
                quickFilter = flow.quickFilter,
                quickFilterCounts = quickFilterCounts,
                onQuickFilterChange = { flow = flow.setQuickFilter(it) },
            )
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

    DismissEmptySearchOnImeHide(
        active = effectiveSearchExpanded && backHandlerEnabled,
        queryEmpty = query.isEmpty(),
        onDismiss = {
            focusManager.clearFocus()
            flow = flow.collapseSearch()
        },
    )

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

private class RevealUiState(val flash: String?, val revealing: Boolean)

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
    RevealRequests(revealed, sessionList) { id ->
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
            withFrameNanos {}
            withFrameNanos {}
            val leadingItems =
                1 + (if (!target.archived) 1 else 0) + (if (problemNow != null) 1 else 0)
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

private class PaneSearchView(
    val results: List<SessionSummary>,
    val hits: Map<String, String>,
    val progress: SessionSearchProgress,
)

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
        val who = Strings.sidebarLookupDevice(deviceSettings.backendName(backend))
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

@Composable
private fun PaneTopHeader(onCancelDrag: () -> Unit, onNewChat: () -> Unit) {
    PaneTopBarRow {
        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
            HostSwitcher(forList = true, elevated = true, onSelected = onCancelDrag)
        }
        Spacer(Modifier.width(8.dp))
        IconActionButton(
            icon = MiuixSymbolIcons.NewMessage,
            contentDescription = Strings.sidebarNewConversation(),
            elevated = true,
            onClick = onNewChat,
        )
    }
}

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

@Composable
private fun PaneFooter(
    selecting: Boolean,
    actionEpoch: Long,
    chosen: StableList<SessionSummary>,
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

@Composable
private fun RevealRequests(
    revealed: Boolean,
    sessionList: SessionList,
    onReveal: suspend (String) -> Unit,
) {
    val reveal by rememberUpdatedState(onReveal)
    LaunchedEffect(revealed, sessionList) {
        if (!revealed) return@LaunchedEffect
        sessionList.revealRequests.filterNotNull().collectLatest { id ->
            sessionList.consumeReveal(id)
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
