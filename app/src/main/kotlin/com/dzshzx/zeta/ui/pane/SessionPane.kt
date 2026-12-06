package com.dzshzx.zeta.ui.pane

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.wrapContentWidth
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.compositionLocalOf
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.copySessionLinkAction
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.LocalHub
import com.dzshzx.zeta.ui.components.NoticeBlock
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.GlassPillGroupHeight
import com.dzshzx.zeta.ui.components.miuix.GlassSearchField
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LongPressMenu
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.PageBlurHost
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.clearGlassCapsule
import com.dzshzx.zeta.ui.components.miuix.currentGlassBackdrop
import com.dzshzx.zeta.ui.components.miuix.pageBlurSource
import com.dzshzx.zeta.ui.components.miuix.paneBaseColor
import com.dzshzx.zeta.ui.components.miuix.paneFieldColor
import com.dzshzx.zeta.ui.components.miuix.rememberPageBackdrop
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.tasks.BackgroundTasksEntry
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Checkbox
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.SmallTitle
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 侧栏的外沿线：设备入口、卡片、搜索框的左缘，新对话、设置两个图标和卡片的右缘，都离侧栏边这么远。 */
internal val PaneHorizontalPadding = 16.dp

// 行内文字离卡片边 16dp，和 Miuix 卡片里的内容同一个缩进；分组标题因此离侧栏边 32dp，和 SmallTitle 默认一致
private val RowHorizontalPadding = 16.dp
internal val SessionRowVerticalMargin = 1.5.dp
private val SessionItemPlacementSpec =
    spring(
        stiffness = Spring.StiffnessMediumLow,
        visibilityThreshold = IntOffset.VisibilityThreshold,
    )

/** 一行会话长按菜单里的各项操作；[toggle] 是多选时点一行。 */
private class RowActions(
    val open: (SessionSummary) -> Unit,
    val select: (SessionSummary) -> Unit,
    val toggle: (SessionSummary) -> Unit,
    val togglePin: (SessionSummary) -> Unit,
    val rename: (SessionSummary) -> Unit,
    val copyLink: (SessionSummary) -> Unit,
    val export: (SessionSummary) -> Unit,
    val share: (SessionSummary) -> Unit,
    val archive: (SessionSummary) -> Unit,
    val end: (SessionSummary) -> Unit,
    val delete: (SessionSummary) -> Unit,
)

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
    // 置顶、内容搜索、导出、“等你确认”都要用到应用级的单例，直接取，不再从外面一样样传进来
    val hub = LocalHub.current
    val context = LocalContext.current
    val focusManager = LocalFocusManager.current
    var deleting by remember { mutableStateOf<DeletePrompt?>(null) }
    var confirming by remember { mutableStateOf<ConfirmPrompt?>(null) }
    var renaming by remember { mutableStateOf<SessionSummary?>(null) }
    var renameDraft by remember { mutableStateOf("") }

    // 多选与调整顺序模式互斥；返回键、侧栏收起或切离支持条件时自动退出
    var selecting by remember { mutableStateOf(false) }
    var selected by remember { mutableStateOf<Set<String>>(emptySet()) }
    var reordering by remember { mutableStateOf(false) }
    val listState = rememberLazyListState()
    val reorderState = rememberSessionReorderState(listState, hub.sessionList::move)
    val exitSelection: () -> Unit = {
        selecting = false
        selected = emptySet()
    }
    val exitReorder: () -> Unit = {
        reorderState.cancel()
        reordering = false
    }
    var batchDeleting by remember { mutableStateOf<List<SessionSummary>?>(null) }
    var batchSkipped by remember { mutableStateOf(0) }

    val exporter = rememberSessionExporter(hub, onSavedMany = exitSelection)

    val pins = hub.sessionList.pinnedKeys
    // 存储页要定位的会话不在最近 100 个里时，也单独取来放进列表
    var farRevealed by remember { mutableStateOf<List<SessionSummary>>(emptyList()) }
    val dropFar: (Collection<SessionSummary>) -> Unit = { removed ->
        farRevealed = removeFarSessions(farRevealed, removed)
    }
    LaunchedEffect(hub.backend, hub.allHosts) { farRevealed = emptyList() }
    val toggleReorder: () -> Unit = {
        reordering =
            togglePaneReorder(
                reordering = reordering,
                onExit = exitReorder,
                onEnter = {
                    focusManager.clearFocus()
                    farRevealed = emptyList()
                },
            )
    }
    // 先后照中枢推来的；调整顺序时不带只在本地定位的 farRevealed，免得对不在中枢列表里的会话发 move
    val sort = hub.sessionList.sort
    val all =
        remember(sessions, farRevealed, reordering, hub.backend, hub.allHosts) {
            withFarSessions(
                sessions,
                if (reordering) emptyList() else farRevealed,
                hub.backend,
                hub.allHosts,
            )
        }

    // 搜索统一交由 zeta-hub 的 search / search.clear 检索
    var query by rememberSaveable { mutableStateOf("") }
    var searchExpanded by remember { mutableStateOf(false) }
    val needle = query.trim()
    val searching = needle.isNotEmpty()
    val paneSearch = rememberPaneSearch(hub, needle)
    val results = paneSearch.results

    val actions =
        RowActions(
            open = { session ->
                focusManager.clearFocus()
                onOpen(session)
                query = ""
                searchExpanded = false
            },
            select = { session ->
                focusManager.clearFocus()
                selected = setOf(session.id)
                selecting = true
            },
            toggle = { session -> selected = selected.toggled(session.id) },
            togglePin = hub.sessionList::togglePin,
            rename = { session ->
                renameDraft = session.title.ifBlank { session.shownPreview.clipChars(40) }
                renaming = session
            },
            copyLink = { session ->
                copySessionLinkAction(context, session.sessionLink)?.invoke()
            },
            export = exporter.save,
            share = exporter.share,
            archive = { session ->
                askArchive(hub, listOf(session), !session.archived) { dropFar(listOf(session)) }
                    ?.let { confirming = it }
                    ?: run {
                        onArchive(session, !session.archived)
                        dropFar(listOf(session))
                    }
            },
            end = { session -> confirming = askEnd(hub, listOf(session)) },
            delete = { session -> deleting = deletePrompt(session, hub::isActive) },
        )
    // 归档的会话收在底部的入口里，点进去单独看
    var showArchived by remember { mutableStateOf(false) }
    val groups =
        remember(all, pins, showArchived, sort) {
            SessionGroups(all, pins, showArchived, sort)
        }
    if (groups.archived.isEmpty()) showArchived = false
    // 多选：全选管的是眼前这份列表（搜索结果、归档或主列表）；选中的按列表里的顺序取，已经不在的不算
    val selectable = if (searching) results else groups.visible
    val chosen =
        remember(all, results, searching, selected) {
            chosenSessions(all, results, searching, selected)
        }

    // 存储页请侧栏定位一个会话（见 SessionReveal）：侧栏露出来以后切到它所在的列表，滚过去，高亮一会儿
    KeepAtTop(listState, if (searching) results else groups, enabled = !reordering)
    var flash by remember { mutableStateOf<String?>(null) }
    var revealing by remember { mutableStateOf(false) }
    ResetScrollOnViewChange(
        listState = listState,
        viewKey = listOf(searching, needle, showArchived, hub.backend, hub.allHosts, sort),
        skip = revealing,
    )
    val allNow by rememberUpdatedState(all)
    val groupsNow by rememberUpdatedState(groups.listed)
    val problemNow by rememberUpdatedState(hub.sessionList.problem)
    RevealRequests(revealed) { id ->
        val target =
            findRevealTarget(id, hub, allNow) { farRevealed = farRevealed + it }
                ?: return@RevealRequests
        revealing = true
        query = ""
        searchExpanded = false
        exitSelection()
        exitReorder()
        showArchived = target.archived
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

    val rows =
        RowContext(
            currentSessionId = currentSessionId,
            flash = flash,
            statusOf = statusOf,
            hub = hub,
            pins = pins,
            highlight = needle,
            selecting = selecting,
            selected = selected,
            reordering = reordering,
            reorderState = reorderState,
            actions = actions,
        )

    val paneBackdrop = rememberPageBackdrop()
    val activeBackdrop = paneBackdrop.takeIf { revealed }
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
    val effectiveSearchExpanded =
        canExpandSearch(searchExpanded, revealed, backHandlerEnabled, selecting, reordering)
    Box(modifier = modifier.width(width).fillMaxSize()) {
        PaneListLayer(
            activeBackdrop = activeBackdrop,
            fadeColor = fadeColor,
            hub = hub,
            listState = listState,
            reorderDragging = reorderState.draggingKey != null,
            listPadding = listPadding,
            selecting = selecting,
            searching = searching,
            results = results,
            hits = paneSearch.hits,
            searchProgress = paneSearch.progress,
            groups = groups,
            rows = rows,
            onExitReorder = exitReorder,
            onOpenBackgroundTasks = onOpenBackgroundTasks,
            onSort = { applyPaneSort(hub, it, exitReorder) },
            onToggleReorder = toggleReorder,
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
                    selecting = selecting,
                    hub = hub,
                    onExitReorder = exitReorder,
                    chosenCount = chosen.size,
                    allSelected = allSelected(selected, selectable),
                    canSelectAll = selectable.isNotEmpty(),
                    onToggleAll = { selected = toggleAll(selected, selectable) },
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
                    selecting = selecting,
                    chosen = chosen,
                    hub = hub,
                    exporter = exporter,
                    query = query,
                    searchExpanded = effectiveSearchExpanded,
                    searching = searching,
                    showArchived = showArchived,
                    archivedCount = groups.archived.size,
                    onQueryChange = { query = it },
                    onSearchExpandedChange = { searchExpanded = it },
                    onShowArchived = { showArchived = applyShowArchived(it, exitReorder) },
                    onOpenSettings = {
                        exitReorder()
                        onOpenSettings()
                    },
                    onConfirm = { confirming = it },
                    onBatchDelete = { skipped, removable ->
                        batchSkipped = skipped
                        batchDeleting = removable
                    },
                    onDropFar = dropFar,
                    onExitSelection = exitSelection,
                )
            }
        }
    }

    DismissEmptySearchOnImeHide(
        active = effectiveSearchExpanded,
        queryEmpty = query.isEmpty(),
        onDismiss = {
            focusManager.clearFocus()
            searchExpanded = false
        },
    )

    // 注册在 SearchBar 之后、多选/调序与弹窗之前，保证返回顺序：弹窗/菜单 -> 多选/调序 -> 退出搜索 -> 关闭侧栏
    SearchBackHandler(
        revealed = revealed,
        backHandlerEnabled = backHandlerEnabled,
        selecting = selecting,
        reordering = reordering,
        active = query.isNotEmpty() || searchExpanded,
        onExitSearch = {
            query = ""
            searchExpanded = false
        },
    )
    PaneModeEffects(
        revealed = revealed,
        selecting = selecting,
        reordering = reordering,
        canKeepReorder = groups.canReorder && !searching && !selecting,
        queryEmpty = query.isEmpty(),
        pinned = groups.pinned,
        chats = groups.earlier,
        reorderState = reorderState,
        onExitSelection = exitSelection,
        onExitReorder = exitReorder,
        onCollapseEmptySearch = { searchExpanded = false },
        onClearFarRevealed = { farRevealed = emptyList() },
    )

    ConfirmPromptDialog(
        prompt = confirming,
        onConfirmed = exitSelection, // 多选里结束、归档的做完退出多选；不在多选时什么也不变
        onDismiss = { confirming = null },
    )
    DeleteDialogs(
        deleting = deleting,
        onDelete = { prompt ->
            confirmDelete(prompt, hub) { target ->
                onDelete(target)
                dropFar(listOf(target))
            }
        },
        onDismiss = { deleting = null },
    )
    BatchDeleteDialog(
        batch = batchDeleting,
        skipped = batchSkipped,
        onConfirm = {
            // 确认框开着时才开始进行的也不删：删除会结束它的对话进程
            batchDeleting?.let {
                val targets = deletable(it, hub::isActive)
                hub.sessionList.delete(targets)
                dropFar(targets)
            }
            batchDeleting = null
            exitSelection()
        },
        onDismiss = { batchDeleting = null },
    )
    TextInputDialog(
        show = renaming != null,
        title = Strings.sidebarRename(),
        value = renameDraft,
        onValueChange = { renameDraft = it },
        label = Strings.sidebarRenameLabel(),
        confirmText = Strings.sidebarRenameConfirm(),
        confirmEnabled = renameDraft.isNotBlank(),
        onConfirm = {
            renaming?.let { onRename(it, renameDraft) }
            renaming = null
        },
        onDismissRequest = { renaming = null },
    )
}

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
private fun KeepAtTop(listState: LazyListState, content: Any, enabled: Boolean = true) {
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
private fun ResetScrollOnViewChange(listState: LazyListState, viewKey: Any, skip: Boolean) {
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

/** 在就去掉，不在就加上。 */
private fun <T> Set<T>.toggled(value: T): Set<T> = if (value in this) this - value else this + value

/** 切换侧栏原地调序态：已在调序时收口退出，否则清理输入焦点与远端定位项后开启。 */
private fun togglePaneReorder(
    reordering: Boolean,
    onExit: () -> Unit,
    onEnter: () -> Unit,
): Boolean {
    if (reordering) {
        onExit()
        return false
    }
    onEnter()
    return true
}

/** 切换排序方式：切离手动排序时同步退出调序态，避免首帧错用调序行容器。 */
private fun applyPaneSort(hub: ConversationHub, sort: SessionSort, exitReorder: () -> Unit) {
    if (sort != SessionSort.Manual) exitReorder()
    hub.sessionList.setSort(sort)
}

/** 切换归档视图：进入归档时同步退出调序态。 */
private fun applyShowArchived(show: Boolean, exitReorder: () -> Unit): Boolean {
    if (show) exitReorder()
    return show
}

/** 中枢推来的列表加上单独取来的 [far]（过滤非当前主机且已在列表里的不重复）：它们不在最近的 100 个里，接在最后。 */
internal fun withFarSessions(
    sessions: List<SessionSummary>,
    far: List<SessionSummary>,
    backend: String,
    allHosts: Boolean,
): List<SessionSummary> {
    val scoped = if (allHosts) far else far.filter { it.backend == backend }
    val extra =
        scoped
            .distinctBy { it.pinKey }
            .filter { extra -> sessions.none { it.pinKey == extra.pinKey } }
    return sessions + extra
}

/** 从单独取来的定位会话列表中剔除已被删除或归档的项。 */
private fun removeFarSessions(
    far: List<SessionSummary>,
    removed: Collection<SessionSummary>,
): List<SessionSummary> {
    if (far.isEmpty() || removed.isEmpty()) return far
    val keys = removed.mapTo(HashSet(removed.size)) { it.pinKey }
    return far.filterNot { it.pinKey in keys }
}

/** 侧栏搜索视图状态：命中会话列表、正文片段与进度。 */
private class PaneSearchView(
    val results: List<SessionSummary>,
    val hits: Map<String, String>,
    val progress: SessionSearchProgress,
)

/** 将侧栏搜索词转发给 `zeta-hub` 的 `search` / `search.clear`。 */
@Composable
private fun rememberPaneSearch(hub: ConversationHub, needle: String): PaneSearchView {
    LaunchedEffect(needle) {
        if (needle.isEmpty()) hub.sessionList.clearSearch() else hub.sessionList.search(needle)
    }
    return PaneSearchView(
        results = hub.sessionList.searchResults,
        hits = hub.sessionList.searchSnippets,
        progress = hub.sessionList.searchProgress,
    )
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

/** 侧栏眼前这份列表的分组：按时间排序时分「置顶 / 今天 / 更早」，手动排序时分「置顶 / 对话」，看归档时只有「已归档」一组。 [archived] 是全部归档的会话，底部的入口看它。 */
private class SessionGroups(
    all: List<SessionSummary>,
    pins: Set<String>,
    val showArchived: Boolean,
    val sort: SessionSort,
) {
    val archived = all.filter { it.archived }
    val visible = all.filter { it.archived == showArchived }
    val manual = !showArchived && sort == SessionSort.Manual
    // 置顶只在主列表里单独成组
    val pinned = if (showArchived) emptyList() else visible.filter { it.pinKey in pins }
    private val unpinned = if (pinned.isEmpty()) visible else visible - pinned.toSet()
    // 归不归「今天」由中枢按所选的时间算好（[SessionSummary.today]）
    val today = if (showArchived || manual) emptyList() else unpinned.filter { it.today }
    val earlier = if (showArchived || manual) unpinned else unpinned.filterNot { it.today }

    /** 手动排序且至少有一组包含两条及以上会话时，可以进入调整顺序模式。 */
    val canReorder: Boolean
        get() = manual && (pinned.size >= 2 || earlier.size >= 2)

    /** 列表里自上而下的几组，定位会话时按它算位置。 */
    val listed: List<List<SessionSummary>>
        get() = listOf(pinned, today, earlier)
}

/** 存储页要定位的会话：列表里有就用它，没有就到主机上单独取（取来的交给 [onFetched]）；找不到时提示一声，返回 null。 */
private suspend fun findRevealTarget(
    id: String,
    hub: ConversationHub,
    known: List<SessionSummary>,
    onFetched: (SessionSummary) -> Unit,
): SessionSummary? {
    known
        .firstOrNull { it.id == id }
        ?.let {
            return it
        }
    val backend = hub.backend
    val found = withContext(Dispatchers.IO) { hub.sessionList.find(listOf(id), backend) }
    if (found == null) {
        val who =
            if (backend == Backends.LOCAL) Strings.sidebarLookupLinux()
            else Strings.sidebarLookupDevice(hub.backendName(backend))
        hub.toast(Strings.sidebarLookupNoResponse(who), long = true)
        return null
    }
    val target = found.firstOrNull()
    if (target == null) {
        hub.toast(Strings.sidebarLookupEmpty())
        return null
    }
    onFetched(target)
    return target
}

/** 画一行会话要的：正看着哪个、哪个在闪、谁在跑、置顶、搜索词、多选/调整顺序状态和各项操作。 */
private class RowContext(
    val currentSessionId: String?,
    val flash: String?,
    val statusOf: (String) -> SessionStatus?,
    val hub: ConversationHub,
    val pins: Set<String>,
    val highlight: String,
    val selecting: Boolean,
    val selected: Set<String>,
    val reordering: Boolean,
    val reorderState: SessionReorderState,
    val actions: RowActions,
)

/** 非当前对话的草稿预览（正看着的对话草稿就在输入框里，不标）。 */
private fun rowDraft(rows: RowContext, session: SessionSummary): String? =
    if (session.id != rows.currentSessionId) rows.hub.drafts.preview(session.id) else null

@Composable
private fun SessionItem(
    session: SessionSummary,
    rows: RowContext,
    modifier: Modifier = Modifier,
    snippet: String? = null,
) {
    val current = session.id == rows.currentSessionId
    SessionRow(
        session = session,
        selected = current || session.id == rows.flash,
        status = rowStatus(rows.statusOf(session.id), current),
        draft = rowDraft(rows, session),
        pinned = session.pinKey in rows.pins,
        snippet = snippet,
        highlight = rows.highlight,
        selecting = rows.selecting,
        checked = session.id in rows.selected,
        actions = rows.actions,
        modifier = modifier,
    )
}

/** 一组会话：标题一行，下面各个会话；空的不列。列表的第一组（[first]）标题右边放 [sortButton]。 */
private fun LazyListScope.sessionGroup(
    key: String,
    label: String,
    first: Boolean,
    list: List<SessionSummary>,
    rows: RowContext,
    reordering: Boolean,
    sortButton: @Composable () -> Unit,
) {
    if (list.isEmpty()) return
    item(key = "h-$key") {
        SectionHeader(label, first = first, trailing = sortButton.takeIf { first })
    }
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
            ) { isDragging, ringColor ->
                SessionRowContent(
                    session = session,
                    selected = selected || isDragging,
                    status = rowStatus(rows.statusOf(session.id), current),
                    draft = rowDraft(rows, session),
                    showPin = session.pinKey in rows.pins,
                    snippet = null,
                    highlight = "",
                    ringColor = ringColor,
                )
            }
        } else {
            SessionItem(session, rows, modifier = itemModifier)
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

/** 平时的列表：列不出来时的说明，或「置顶 / 今天 / 更早」（手动排序时「置顶 / 对话」，看归档时「已归档」）几组；第一组的标题右边是排序控件。 */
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
                onClick = rows.hub.sessionList::refresh,
                modifier = Modifier.padding(horizontal = PaneHorizontalPadding, vertical = 12.dp),
            )
        }
    } else if (groups.visible.isEmpty() && !groups.showArchived) {
        item(key = "empty") {
            PageMessage(message = Strings.sidebarEmpty(), modifier = Modifier.fillParentMaxSize())
        }
    }
    val pinned = groups.pinned
    val today = groups.today
    val canReorderRows = rows.reordering && groups.manual
    sessionGroup(
        "pinned",
        Strings.sidebarPinned(),
        first = true,
        list = pinned,
        rows = rows,
        reordering = canReorderRows,
        sortButton = sortButton,
    )
    sessionGroup(
        "today",
        Strings.sidebarToday(),
        first = pinned.isEmpty(),
        list = today,
        rows = rows,
        reordering = canReorderRows,
        sortButton = sortButton,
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
        sortButton = sortButton,
    )
}

/** 多选与调整顺序模式的退出边界：侧栏收起、按返回键、不再满足条件，或后台推送改变拖动组成员时自动收口。 */
@Composable
private fun PaneModeEffects(
    revealed: Boolean,
    selecting: Boolean,
    reordering: Boolean,
    canKeepReorder: Boolean,
    queryEmpty: Boolean,
    pinned: List<SessionSummary>,
    chats: List<SessionSummary>,
    reorderState: SessionReorderState,
    onExitSelection: () -> Unit,
    onExitReorder: () -> Unit,
    onCollapseEmptySearch: () -> Unit,
    onClearFarRevealed: () -> Unit,
) {
    LaunchedEffect(revealed) {
        if (!revealed) {
            onExitSelection()
            onExitReorder()
            if (queryEmpty) onCollapseEmptySearch()
            onClearFarRevealed()
        }
    }
    LaunchedEffect(canKeepReorder, reordering) {
        if (reordering && !canKeepReorder) onExitReorder()
    }
    LaunchedEffect(pinned, chats, reordering) {
        if (!reordering) return@LaunchedEffect
        reorderState.syncGroupMembers("pinned", pinned)
        reorderState.syncGroupMembers("chats", chats)
    }
    BackHandler(enabled = selecting && revealed, onBack = onExitSelection)
    BackHandler(enabled = reordering && revealed, onBack = onExitReorder)
}

/** 侧栏底层列表区域：先挂 pageBlurSource 再铺 paneBaseColor，确保深色底板一并录入侧栏玻璃背景。 */
@Composable
private fun PaneListLayer(
    activeBackdrop: com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop?,
    fadeColor: Color,
    hub: ConversationHub,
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
    Box(Modifier.fillMaxSize().pageBlurSource(activeBackdrop).background(fadeColor)) {
        CompositionLocalProvider(LocalHostName provides rowHostName(hub)) {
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
                            hub,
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
                    problem = hub.sessionList.problem,
                    rows = rows,
                    onSort = onSort,
                    onToggleReorder = onToggleReorder,
                )
            }
        }
    }
}

/** 侧栏首行顶栏：多选头或常态顶栏（固定 56dp，与聊天页顶栏对齐）。 */
@Composable
private fun PaneHeaderBar(
    selecting: Boolean,
    hub: ConversationHub,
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
        PaneTopHeader(hub, onExitReorder, onNewChat)
    }
}

/** 侧栏顶上：左侧设备切换胶囊，右侧新对话键，单行与聊天页顶栏等高。 */
@Composable
private fun PaneTopHeader(
    hub: ConversationHub,
    onExitReorder: () -> Unit,
    onNewChat: () -> Unit,
) {
    Row(
        modifier =
            Modifier.fillMaxWidth().height(56.dp).padding(horizontal = PaneHorizontalPadding),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
            HostSwitcher(hub = hub, forList = true, glass = true, onSelected = onExitReorder)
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

/** 仅在侧栏露出、无上层覆盖页且未处于多选/调序态时，才允许搜索框保持展开，避免底层 SearchBar 拦截返回键。 */
private fun canExpandSearch(
    expanded: Boolean,
    revealed: Boolean,
    backHandlerEnabled: Boolean,
    selecting: Boolean,
    reordering: Boolean,
): Boolean = expanded && revealed && backHandlerEnabled && !selecting && !reordering

/** 搜索态的返回拦截：清空搜索词并收起搜索态、焦点与键盘。 */
@Composable
private fun SearchBackHandler(
    revealed: Boolean,
    backHandlerEnabled: Boolean,
    selecting: Boolean,
    reordering: Boolean,
    active: Boolean,
    onExitSearch: () -> Unit,
) {
    val focusManager = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    BackHandler(
        enabled = revealed && backHandlerEnabled && !selecting && !reordering && active,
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
    hub: ConversationHub,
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
                askArchive(hub, changing, archive) { onDropFar(changing) }?.let(onConfirm)
                    ?: run {
                        hub.sessionList.archive(changing, archive)
                        onDropFar(changing)
                        onExitSelection()
                    }
            },
            onExport = { exporter.saveAll(chosen) },
            onEnd =
                endable(chosen)
                    .takeIf { it.isNotEmpty() }
                    ?.let { live -> { onConfirm(askEnd(hub, live)) } },
            onDelete = {
                askBatchDelete(chosen, hub) { removable ->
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
@androidx.compose.runtime.Stable
private class PaneDynamicPadding(
    private val density: androidx.compose.ui.unit.Density,
    private val topExtra: Dp,
    private val bottomExtra: Dp,
    private val topPx: () -> Int,
    private val bottomPx: () -> Int,
) : PaddingValues {
    override fun calculateLeftPadding(layoutDirection: androidx.compose.ui.unit.LayoutDirection) =
        0.dp

    override fun calculateTopPadding() = with(density) { topPx().toDp() } + topExtra

    override fun calculateRightPadding(layoutDirection: androidx.compose.ui.unit.LayoutDirection) =
        0.dp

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

/** 侧栏底栏右侧变形胶囊内相邻图标的间距，与 `GlassActionPillGroup` 一致。 */
private val PaneBottomActionGap = 4.dp

/** 底栏右侧变形胶囊的宽度过渡时长（ms），单调无过冲，与图标错峰切换对齐。 */
private const val PaneBottomActionWidthAnimMs = 200

/** 底栏右侧图标切换的错峰淡出/淡入时长（ms）：旧图标先淡出后再淡入新图标，避免两套图标重叠。 */
private const val PaneBottomActionFadeOutMs = 80
private const val PaneBottomActionFadeInMs = 120

/** 侧栏底部：搜索框与右侧统一的单块液态玻璃操作胶囊（搜索展开时为关闭，常态为归档+设置或单设置）。 */
@Composable
private fun PaneBottomBar(
    query: String,
    searchExpanded: Boolean,
    onQueryChange: (String) -> Unit,
    onSearchExpandedChange: (Boolean) -> Unit,
    searching: Boolean,
    showArchived: Boolean,
    archivedCount: Int,
    onShowArchived: (Boolean) -> Unit,
    onOpenSettings: () -> Unit,
) {
    val focusManager = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    val hasArchiveAction = !searching && (showArchived || archivedCount > 0)
    Row(
        modifier =
            Modifier.fillMaxWidth().padding(horizontal = PaneHorizontalPadding, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        SearchCapsule(
            query = query,
            expanded = searchExpanded,
            onQueryChange = onQueryChange,
            onExpandedChange = onSearchExpandedChange,
            modifier = Modifier.weight(1f),
        )
        Spacer(Modifier.width(8.dp))
        PaneBottomActionPill(
            searchExpanded = searchExpanded,
            hasArchiveAction = hasArchiveAction,
            showArchived = showArchived,
            archivedCount = archivedCount,
            onCancelSearch = {
                onSearchExpandedChange(false)
                onQueryChange("")
                focusManager.clearFocus()
                keyboard?.hide()
            },
            onShowArchived = onShowArchived,
            onOpenSettings = onOpenSettings,
        )
    }
}

/** 侧栏底栏右侧统一玻璃胶囊：在单钮（关闭或仅设置）与双钮（归档+设置）之间沿单块液态玻璃平滑变形， 避免与 `SearchBar` 内置退出动画叠加导致三钮并排、阴影裁剪或双层玻璃叠影。 */
@Composable
private fun PaneBottomActionPill(
    searchExpanded: Boolean,
    hasArchiveAction: Boolean,
    showArchived: Boolean,
    archivedCount: Int,
    onCancelSearch: () -> Unit,
    onShowArchived: (Boolean) -> Unit,
    onOpenSettings: () -> Unit,
) {
    val backdrop = currentGlassBackdrop()
    val endInset = (GlassPillGroupHeight - IconButtonSize.Large.box) / 2
    val targetWidth =
        if (!searchExpanded && hasArchiveAction) {
            GlassPillGroupHeight + IconButtonSize.Large.box + PaneBottomActionGap
        } else {
            GlassPillGroupHeight
        }
    val pillWidth by
        animateDpAsState(
            targetValue = targetWidth,
            animationSpec =
                tween(durationMillis = PaneBottomActionWidthAnimMs, easing = FastOutSlowInEasing),
            label = "paneBottomActionWidth",
        )
    Box(
        modifier =
            Modifier.width(pillWidth)
                .height(GlassPillGroupHeight)
                .clearGlassCapsule(backdrop)
                .pointerInput(Unit) { detectTapGestures {} },
        contentAlignment = Alignment.CenterEnd,
    ) {
        Box(
            modifier = Modifier.fillMaxSize().clip(CircleShape),
            contentAlignment = Alignment.CenterEnd,
        ) {
            AnimatedContent(
                targetState = searchExpanded,
                transitionSpec = {
                    fadeIn(
                        animationSpec =
                            tween(
                                durationMillis = PaneBottomActionFadeInMs,
                                delayMillis = PaneBottomActionFadeOutMs,
                            ),
                    ) togetherWith
                        fadeOut(
                            animationSpec = tween(durationMillis = PaneBottomActionFadeOutMs),
                        ) using
                        SizeTransform(clip = false)
                },
                contentAlignment = Alignment.CenterEnd,
                label = "paneBottomActionIcons",
            ) { expanded ->
                if (expanded) {
                    Box(
                        modifier = Modifier.padding(horizontal = endInset),
                        contentAlignment = Alignment.Center,
                    ) {
                        FlatIconButton(
                            icon = MiuixSymbolIcons.Close1,
                            contentDescription = Strings.commonCancel(),
                            size = IconButtonSize.Large,
                            onClick = onCancelSearch,
                        )
                    }
                } else {
                    Row(
                        modifier =
                            Modifier.wrapContentWidth(align = Alignment.End, unbounded = true)
                                .padding(horizontal = endInset),
                        horizontalArrangement = Arrangement.spacedBy(PaneBottomActionGap),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        if (hasArchiveAction) {
                            ArchiveToggle(showArchived, archivedCount, onShowArchived)
                        }
                        FlatIconButton(
                            icon = MiuixSymbolIcons.Settings,
                            contentDescription = Strings.sidebarSettings(),
                            size = IconButtonSize.Large,
                            onClick = onOpenSettings,
                        )
                    }
                }
            }
        }
    }
}

/** 看归档时是返回全部对话的键，有归档的会话时是进归档的键，都没有时不显示。 */
@Composable
private fun ArchiveToggle(
    showArchived: Boolean,
    archivedCount: Int,
    onShowArchived: (Boolean) -> Unit,
) {
    when {
        showArchived -> {
            FlatIconButton(
                icon = MiuixSymbolIcons.ChevronBackward,
                contentDescription = Strings.sidebarBackToAll(),
                size = IconButtonSize.Large,
                onClick = { onShowArchived(false) },
            )
        }
        archivedCount > 0 -> {
            FlatIconButton(
                icon = ZetaIcons.Archive,
                contentDescription = Strings.sidebarArchivedCount(archivedCount),
                size = IconButtonSize.Large,
                onClick = { onShowArchived(true) },
            )
        }
    }
}

/** 多选里点“删除”：正在进行的不删，剩下的交给 [onConfirm] 去确认；一个都删不了时只提示。 */
private fun askBatchDelete(
    chosen: List<SessionSummary>,
    hub: ConversationHub,
    onConfirm: (List<SessionSummary>) -> Unit,
) {
    val removable = deletable(chosen, hub::isActive)
    if (removable.isEmpty()) {
        hub.toast(Strings.sidebarAllRunning())
    } else {
        onConfirm(removable)
    }
}

/** 确认删除单个对话：确认框开着时它开始进行了就不删，提示一声。 */
private fun confirmDelete(
    prompt: DeletePrompt?,
    hub: ConversationHub,
    onDelete: (SessionSummary) -> Unit,
) {
    val target = confirmedDeletion(prompt, hub::isActive)
    if (target != null) onDelete(target)
    else if (prompt != null) hub.toast(Strings.sidebarRunningNotDeleted())
}

/**
 * 单条删除和批量删除同一个规矩：正在进行的、别处的 Claude Code 开着的，都不删。
 * 只提示还是确认删除在打开时定下（DeletePrompt），框开着时对话结束了也不会把“知道了”换成“删除”。 对话框是 Miuix 的 Overlay
 * 组件，由外层推移容器（ConversationSidePaneScaffold）里的 Scaffold 盖满整个屏幕显示。
 */
@Composable
private fun DeleteDialogs(
    deleting: DeletePrompt?,
    onDelete: (DeletePrompt?) -> Unit,
    onDismiss: () -> Unit,
) {
    val lastDeleting = rememberRetained(deleting)
    val deletingName =
        lastDeleting?.session?.let { it.title.ifBlank { it.shownPreview }.clipLine(60) }
    NoticeDialog(
        show = deleting is DeletePrompt.Blocked,
        title = Strings.sidebarDeleteBlocked(),
        summary = deletingName?.let { Strings.sidebarDeleteBlockedSummary(it) },
        closeText = Strings.sidebarGotIt(),
        onDismissRequest = onDismiss,
    )
    ConfirmDialog(
        show = deleting is DeletePrompt.Confirm,
        title = Strings.sidebarDeleteConfirm(),
        summary = deletingName?.let { Strings.sidebarDeleteSummary(it) },
        confirmText = Strings.sidebarDelete(),
        destructive = true,
        onConfirm = {
            onDelete(deleting)
            onDismiss()
        },
        onDismissRequest = onDismiss,
    )
}

/** 侧栏里结束 [sessions]：先问（[endPrompt]），确认后结束（[ConversationHub.endSessions]）。 */
private fun askEnd(hub: ConversationHub, sessions: List<SessionSummary>): ConfirmPrompt =
    endPrompt(sessions, hub::isActive) { hub.endSessions(sessions) }

/** 侧栏里归档 [sessions]：其中有还在运行的先问（[archivePrompt]），确认后结束它们再归档；不用问时是 null。 */
private fun askArchive(
    hub: ConversationHub,
    sessions: List<SessionSummary>,
    archive: Boolean,
    onDone: () -> Unit = {},
): ConfirmPrompt? =
    archivePrompt(sessions, archive, hub::isActive) { running ->
        hub.endSessions(running)
        hub.sessionList.archive(sessions, true)
        onDone()
    }

/** 先问再做的确认框（ConfirmDialog，同聊天页顶栏的结束对话）：字在打开时定下（[ConfirmPrompt]），确认后做它的事，再调 [onConfirmed]。 */
@Composable
private fun ConfirmPromptDialog(
    prompt: ConfirmPrompt?,
    onConfirmed: () -> Unit,
    onDismiss: () -> Unit,
) {
    val last = rememberRetained(prompt)
    ConfirmDialog(
        show = prompt != null,
        title = last?.title,
        summary = last?.summary,
        confirmText = last?.confirmText.orEmpty(),
        destructive = true,
        onConfirm = {
            prompt?.action?.invoke()
            onConfirmed()
            onDismiss()
        },
        onDismissRequest = onDismiss,
    )
}

/** 批量删除的确认框；[skipped] 个正在进行的不删，注明。 */
@Composable
private fun BatchDeleteDialog(
    batch: List<SessionSummary>?,
    skipped: Int,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    val lastBatch = rememberRetained(batch)
    ConfirmDialog(
        show = batch != null,
        title = Strings.sidebarDeleteMany(lastBatch?.size ?: 0),
        summary =
            Strings.sidebarDeleteManySummary() +
                if (skipped > 0) "\n" + Strings.sidebarDeleteManySkipped(skipped) else "",
        confirmText = Strings.sidebarDelete(),
        destructive = true,
        onConfirm = onConfirm,
        onDismissRequest = onDismiss,
    )
}

/** 底部的搜索框：搜索胶囊，自带搜索图标和清空键；右侧关闭钮由 `PaneBottomActionPill` 统一承载。键盘上的“搜索”只收起键盘，结果随打字出来。 */
@Composable
private fun SearchCapsule(
    query: String,
    expanded: Boolean,
    onQueryChange: (String) -> Unit,
    onExpandedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
    val focusManager = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    GlassSearchField(
        query = query,
        onQueryChange = onQueryChange,
        expanded = expanded,
        onExpandedChange = onExpandedChange,
        modifier = modifier,
        label = Strings.sidebarSearch(),
        onSearch = {
            keyboard?.hide()
            focusManager.clearFocus()
        },
        color = paneFieldColor(),
        glass = true,
        insideMargin = DpSize.Zero,
        showOutsideCancel = false,
    )
}

/** 分组标题；[trailing]（排序按钮）靠右、和标题文字大致同一条中线，图标右边对齐会话行的文字，不撑高这一行。 */
@Composable
private fun SectionHeader(
    label: String,
    first: Boolean,
    trailing: (@Composable () -> Unit)? = null,
) {
    Box(Modifier.fillMaxWidth()) {
        SmallTitle(
            text = label,
            modifier = Modifier.fillMaxWidth(),
            insideMargin =
                PaddingValues(
                    start = PaneHorizontalPadding + RowHorizontalPadding,
                    end = PaneHorizontalPadding + RowHorizontalPadding,
                    top = if (first) 8.dp else 20.dp,
                    bottom = 6.dp,
                ),
        )
        if (trailing != null) {
            // 按钮比图标每边多出一圈，往外让出这一圈，图标的边才落在会话行文字的缩进上
            val inset = SortButtonSize.inset
            Box(
                Modifier.align(Alignment.BottomEnd)
                    .padding(end = PaneHorizontalPadding + RowHorizontalPadding - inset),
            ) {
                trailing()
            }
        }
    }
}

/** 把 [text] 里所有的 [needle]（不分大小写）标成 [color]。 */
private fun highlighted(text: String, needle: String, color: Color): AnnotatedString =
    buildAnnotatedString {
        append(text)
        if (needle.isEmpty()) return@buildAnnotatedString
        var from = 0
        while (true) {
            val at = text.indexOf(needle, from, ignoreCase = true)
            if (at < 0) break
            addStyle(
                SpanStyle(color = color, fontWeight = FontWeight.Medium),
                at,
                at + needle.length,
            )
            from = at + needle.length
        }
    }

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun SessionRow(
    session: SessionSummary,
    selected: Boolean,
    status: SessionStatus?,
    /** 没发出的草稿开头的一行；没有草稿时为 null。 */
    draft: String?,
    pinned: Boolean,
    snippet: String?,
    highlight: String,
    selecting: Boolean,
    checked: Boolean,
    actions: RowActions,
    modifier: Modifier = Modifier,
) {
    val haptic = LocalHapticFeedback.current
    // 菜单项的点击读最新的那组操作（RowActions 每次重组都是新的，不拿它当记忆的键）
    val currentActions by rememberUpdatedState(actions)
    val menu = remember(session, pinned) { sessionMenu(session, pinned) { currentActions } }
    val selectedBg = selectedRowBackground()
    Box(
        modifier =
            modifier
                .fillMaxWidth()
                .padding(horizontal = PaneHorizontalPadding, vertical = SessionRowVerticalMargin),
    ) {
        // 长按弹出菜单；多选时长按改成勾选这一行，不弹菜单
        LongPressMenu(entries = menu, enabled = !selecting) {
            SessionRowSurface(
                background = if (selected) selectedBg else Color.Transparent,
                modifier =
                    Modifier.combinedClickable(
                        interactionSource = remember { MutableInteractionSource() },
                        indication = LocalIndication.current,
                        onClick = { rowClick(session, selecting, actions) },
                        onLongClick =
                            if (selecting) {
                                {
                                    haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                    actions.toggle(session)
                                }
                            } else {
                                null
                            },
                    ),
            ) {
                SessionRowContent(
                    session = session,
                    selected = selected,
                    status = status,
                    draft = draft,
                    showPin = pinned && !selecting,
                    snippet = snippet,
                    highlight = highlight,
                )
                if (selecting) {
                    Spacer(Modifier.width(10.dp))
                    // 只显示勾选状态，点哪里都由整行处理
                    Checkbox(state = ToggleableState(checked), onClick = null)
                }
            }
        }
    }
}

/** 选中会话行的主色淡底。 */
@Composable
private fun selectedRowBackground(): Color {
    val colors = MiuixTheme.colorScheme
    return colors.primary.copy(alpha = if (colors.isDark) 0.18f else 0.10f)
}

/** 会话行共用的外壳：统一圆角卡片表面、最小高度与内边距；常态行与调序行共用同一套几何样式。 */
@Composable
internal fun SessionRowSurface(
    background: Color,
    modifier: Modifier = Modifier,
    elevation: Dp = 0.dp,
    content: @Composable RowScope.() -> Unit,
) {
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .heightIn(min = 44.dp)
                .cardSurface(background)
                .then(modifier)
                .padding(horizontal = RowHorizontalPadding, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        content = content,
    )
}

/** 会话行的共用内容：工具图标（含活态点）、标题副标题与行尾状态/置顶标记。 */
@Composable
private fun RowScope.SessionRowContent(
    session: SessionSummary,
    selected: Boolean,
    status: SessionStatus?,
    draft: String?,
    showPin: Boolean,
    snippet: String?,
    highlight: String,
    ringColor: Color =
        if (selected) selectedRowBackground().compositeOver(paneBaseColor()) else paneBaseColor(),
) {
    SessionHarnessMark(
        harness = session.harness,
        live = session.live,
        selected = selected,
        ringColor = ringColor,
    )
    Spacer(Modifier.width(10.dp))
    SessionRowText(session, selected, draft, snippet, highlight)
    SessionRowMark(status, showPin)
}

/** 点一行：多选时勾选，否则打开。 */
private fun rowClick(session: SessionSummary, selecting: Boolean, actions: RowActions) {
    if (selecting) actions.toggle(session) else actions.open(session)
}

/** 一行会话的长按菜单：第一组置顶、选择、结束（运行中）、归档；分隔线下为「更多」二级菜单（重命名、复制链接、导出、分享，以及分隔线下的删除）。 */
private fun sessionMenu(
    session: SessionSummary,
    pinned: Boolean,
    actions: () -> RowActions,
): List<MenuEntry> {
    val moreEntries =
        listOf(
            MenuEntry(
                items =
                    listOfNotNull(
                        MenuItem(
                            Strings.sidebarRename(),
                            MiuixSymbolIcons.Rename,
                            { actions().rename(session) },
                        ),
                        MenuItem(
                                Strings.sidebarCopyLink(),
                                MiuixSymbolIcons.Link,
                                { actions().copyLink(session) },
                            )
                            .takeIf { session.sessionLink.isNotEmpty() },
                        MenuItem(
                            Strings.sidebarExport(),
                            MiuixSymbolIcons.Download,
                            { actions().export(session) },
                        ),
                        MenuItem(
                            Strings.sidebarShare(),
                            MiuixSymbolIcons.Share,
                            { actions().share(session) },
                        ),
                    ),
            ),
            MenuEntry(
                items =
                    listOf(
                        MenuItem(
                            Strings.sidebarDelete(),
                            MiuixSymbolIcons.Delete,
                            { actions().delete(session) },
                            alert = true,
                        ),
                    ),
            ),
        )
    return listOf(
        MenuEntry(
            items =
                listOfNotNull(
                    MenuItem(
                        if (pinned) Strings.sidebarUnpin() else Strings.sidebarPin(),
                        if (pinned) MiuixSymbolIcons.Unpin else MiuixSymbolIcons.Pin,
                        { actions().togglePin(session) },
                    ),
                    MenuItem(
                        Strings.sidebarSelect(),
                        MiuixSymbolIcons.MultiSelect,
                        { actions().select(session) },
                    ),
                    MenuItem(Strings.sidebarEnd(), ZetaIcons.Exit, { actions().end(session) })
                        .takeIf { session.live },
                    MenuItem(
                        if (session.archived) Strings.sidebarUnarchive()
                        else Strings.sidebarArchive(),
                        if (session.archived) ZetaIcons.Unarchive else ZetaIcons.Archive,
                        { actions().archive(session) },
                    ),
                ),
        ),
        MenuEntry(
            items =
                listOf(
                    MenuItem(
                        text = Strings.componentsMore(),
                        icon = MiuixSymbolIcons.More,
                        children = moreEntries,
                    ),
                ),
        ),
    )
}

/** 一行的文字：标题（搜索词标出来），下面一行说明。 */
@Composable
private fun RowScope.SessionRowText(
    session: SessionSummary,
    selected: Boolean,
    draft: String?,
    snippet: String?,
    highlight: String,
) {
    val colors = MiuixTheme.colorScheme
    val title = session.title.ifBlank { session.shownPreview }.ifBlank { Strings.sidebarUntitled() }
    // 已结束（没有活着的进程）只由行首图标变灰、没有活态点来表示；字照常，已结束的对话照样能点开、接着聊
    Column(
        modifier =
            Modifier.weight(1f).semantics {
                if (!session.live) stateDescription = Strings.sidebarEnded()
            },
    ) {
        Text(
            text =
                if (highlight.isEmpty()) AnnotatedString(title)
                else highlighted(title, highlight, colors.primary),
            style =
                MiuixTheme.textStyles.body1.copy(
                    fontWeight = if (selected) FontWeight.Medium else FontWeight.Normal,
                ),
            color = if (selected) colors.primary else colors.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        SessionSubtitle(session, draft, snippet, highlight)
    }
}

private fun harnessIcon(harness: String): ImageVector =
    when (Harnesses.normalize(harness)) {
        Harnesses.AGY -> ZetaIcons.HarnessAgy
        Harnesses.CODEX -> ZetaIcons.HarnessCodex
        else -> ZetaIcons.HarnessClaude
    }

/** 行首固定宽度的工具图标：各工具对等标出，活跃会话右下角带绿色活态点。 */
@Composable
private fun SessionHarnessMark(
    harness: String,
    live: Boolean,
    selected: Boolean,
    ringColor: Color,
) {
    val colors = MiuixTheme.colorScheme
    val iconTint =
        when {
            !live -> colors.onSurfaceVariantActions
            selected -> colors.primary
            else -> colors.onBackground.copy(alpha = 0.8f)
        }
    Box(modifier = Modifier.size(22.dp), contentAlignment = Alignment.Center) {
        Icon(
            imageVector = harnessIcon(harness),
            contentDescription = Harnesses.title(harness),
            modifier = Modifier.size(18.dp),
            tint = iconTint,
        )
        if (live) {
            Box(
                modifier =
                    Modifier.align(Alignment.BottomEnd)
                        .size(8.dp)
                        .background(ringColor, CircleShape)
                        .padding(1.25.dp)
                        .background(statusColor(StatusTone.Success), CircleShape),
            )
        }
    }
}

/** 标题下面的一行：搜到的片段、没发出的草稿，或者工作目录。 */
@Composable
private fun SessionSubtitle(
    session: SessionSummary,
    draft: String?,
    snippet: String?,
    highlight: String,
) {
    val colors = MiuixTheme.colorScheme
    val subtitleStyle = MiuixTheme.textStyles.footnote2
    val subtitleColor = colors.onSurfaceVariantSummary
    when {
        snippet != null ->
            Text(
                text = highlighted(snippet, highlight, colors.primary),
                style = subtitleStyle,
                color = subtitleColor,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        // 有没发出的草稿：照常见聊天应用，红字的「[草稿]」后面接草稿的开头
        draft != null ->
            Text(
                text =
                    buildAnnotatedString {
                        withStyle(SpanStyle(color = colors.error)) {
                            append(Strings.sidebarDraft() + " ")
                        }
                        append(draft)
                    },
                style = subtitleStyle,
                color = subtitleColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        else ->
            Text(
                text =
                    sessionPlace(
                        session,
                        highlight,
                        LocalHostName.current?.invoke(session.backend),
                    ),
                style = subtitleStyle,
                color = subtitleColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
    }
}

/** 列着全部设备时各行要注明的设备名（主机 → 名字）；只列一台时是 null，不注明。 */
private val LocalHostName = compositionLocalOf<((String) -> String)?> { null }

private fun rowHostName(hub: ConversationHub): ((String) -> String)? =
    if (hub.allHosts) hub::backendName else null

/** 工作目录的最后一级，列着全部设备时前面是所在设备的名字 [host]；别处在运行、（搜索时）已归档的注明。 */
private fun sessionPlace(session: SessionSummary, highlight: String, host: String?): String =
    (host?.let { "$it · " } ?: "") +
        session.cwd.trimEnd('/').substringAfterLast('/').ifBlank { "/" } +
        (if (session.external) " · " + Strings.sidebarRunningElsewhere() else "") +
        (if (highlight.isNotEmpty() && session.archived) " · " + Strings.sidebarArchivedMark()
        else "")

/** 正看着的对话，确认面板就在眼前，不标“等你确认”，照在回答的标。 */
private fun rowStatus(status: SessionStatus?, current: Boolean): SessionStatus? =
    if (current && status?.activity == SessionStatus.Activity.Waiting) {
        status.copy(activity = SessionStatus.Activity.Answering)
    } else {
        status
    }

/** 行尾的记号：会话的状态（[SessionStatusLabel]），没有状态时（不在多选的话）是置顶的图钉。 */
@Composable
private fun SessionRowMark(status: SessionStatus?, showPin: Boolean) {
    when {
        status != null -> {
            Spacer(Modifier.width(8.dp))
            SessionStatusLabel(status)
        }
        showPin -> {
            Spacer(Modifier.width(6.dp))
            Icon(
                imageVector = MiuixSymbolIcons.Pin,
                contentDescription = Strings.sidebarPinnedMark(),
                modifier = Modifier.size(16.dp),
                tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            )
        }
    }
}
