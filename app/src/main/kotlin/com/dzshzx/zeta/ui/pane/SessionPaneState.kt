package com.dzshzx.zeta.ui.pane

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.conv.SessionActivity

internal enum class SessionQuickFilter(val key: String) {
    All(""),
    Active("active"),
    Pending("pending");

    companion object {
        fun fromKey(key: String): SessionQuickFilter = entries.firstOrNull { it.key == key } ?: All
    }
}

internal fun isSessionActive(status: SessionStatus?): Boolean =
    status != null && SessionActivity(status.activity, status.tasks).active

internal fun isSessionPendingApproval(status: SessionStatus?): Boolean =
    status?.activity == SessionStatus.Activity.Waiting

@Immutable
internal data class SessionQuickFilterCounts(
    val active: Int,
    val pending: Int,
)

internal fun countSessionsForQuickFilter(
    sessions: List<SessionSummary>,
    statusOf: (String) -> SessionStatus?,
): SessionQuickFilterCounts {
    var active = 0
    var pending = 0
    for (session in sessions) {
        if (session.archived) continue
        val st = statusOf(session.id)
        if (isSessionActive(st)) active++
        if (isSessionPendingApproval(st)) pending++
    }
    return SessionQuickFilterCounts(active = active, pending = pending)
}

internal fun filterSessionsByQuickFilter(
    sessions: List<SessionSummary>,
    filter: SessionQuickFilter,
    statusOf: (String) -> SessionStatus?,
): List<SessionSummary> =
    when (filter) {
        SessionQuickFilter.All -> sessions
        SessionQuickFilter.Active -> sessions.filter { isSessionActive(statusOf(it.id)) }
        SessionQuickFilter.Pending -> sessions.filter { isSessionPendingApproval(statusOf(it.id)) }
    }

@Immutable
internal sealed interface SessionPaneMode {
    data object Browse : SessionPaneMode

    data class Selecting(val selectedIds: Set<String>) : SessionPaneMode
}

@Immutable
internal sealed interface SessionPaneDialog {
    data object None : SessionPaneDialog

    data class Confirm(val prompt: ConfirmPrompt) : SessionPaneDialog

    /** 单条删除：正在进行或外部打开时只提示，否则二次确认。 */
    data class Delete(val prompt: DeletePrompt) : SessionPaneDialog

    /** 多选批量删除确认：[removable] 为可删项，[skipped] 为正在进行而被跳过的数量。 */
    data class BatchDelete(val removable: List<SessionSummary>, val skipped: Int) :
        SessionPaneDialog

    /** 重命名输入框：[session] 为目标会话，[draft] 为当前编辑草稿。 */
    data class Rename(val session: SessionSummary, val draft: String) : SessionPaneDialog
}

@Immutable
internal data class SessionPaneFlowState(
    val mode: SessionPaneMode = SessionPaneMode.Browse,
    val dialog: SessionPaneDialog = SessionPaneDialog.None,
    val showArchived: Boolean = false,
    val quickFilter: SessionQuickFilter = SessionQuickFilter.All,
    val searchExpanded: Boolean = false,
    val farRevealed: List<SessionSummary> = emptyList(),
    val actionEpoch: Long = 0L,
) {
    val selecting: Boolean
        get() = mode is SessionPaneMode.Selecting

    val selectedIds: Set<String>
        get() = (mode as? SessionPaneMode.Selecting)?.selectedIds.orEmpty()

    /** 仅在侧栏露出且处于常规浏览态时允许搜索框展开；上层覆盖页打开时保持原展开态，避免输入框被清空。 */
    fun canExpandSearch(revealed: Boolean): Boolean =
        searchExpanded && revealed && mode == SessionPaneMode.Browse

    fun openConfirm(prompt: ConfirmPrompt): SessionPaneFlowState =
        copy(dialog = SessionPaneDialog.Confirm(prompt))

    fun openConfirmIfCurrent(epoch: Long, prompt: ConfirmPrompt): SessionPaneFlowState =
        if (actionEpoch == epoch) openConfirm(prompt) else this

    fun openDelete(prompt: DeletePrompt): SessionPaneFlowState =
        copy(dialog = SessionPaneDialog.Delete(prompt))

    fun openBatchDelete(removable: List<SessionSummary>, skipped: Int): SessionPaneFlowState =
        copy(dialog = SessionPaneDialog.BatchDelete(removable, skipped))

    fun openRename(session: SessionSummary): SessionPaneFlowState =
        copy(
            dialog =
                SessionPaneDialog.Rename(
                    session = session,
                    draft = session.title.ifBlank { session.shownPreview.clipChars(40) },
                ),
        )

    fun updateRenameDraft(draft: String): SessionPaneFlowState {
        val current = dialog as? SessionPaneDialog.Rename ?: return this
        return copy(dialog = current.copy(draft = draft))
    }

    fun dismissDialog(): SessionPaneFlowState =
        if (dialog == SessionPaneDialog.None) this else copy(dialog = SessionPaneDialog.None)

    fun finishDialogAndExitSelection(): SessionPaneFlowState =
        copy(
            dialog = SessionPaneDialog.None,
            mode = if (mode is SessionPaneMode.Selecting) SessionPaneMode.Browse else mode,
            actionEpoch = actionEpoch + 1,
        )

    fun enterSelection(sessionId: String): SessionPaneFlowState =
        copy(
            mode = SessionPaneMode.Selecting(setOf(sessionId)),
            dialog = SessionPaneDialog.None,
            actionEpoch = actionEpoch + 1,
        )

    fun toggleSelected(sessionId: String): SessionPaneFlowState {
        val current = mode as? SessionPaneMode.Selecting ?: return this
        return copy(mode = SessionPaneMode.Selecting(current.selectedIds.toggled(sessionId)))
    }

    fun toggleSelectAll(scope: List<SessionSummary>): SessionPaneFlowState {
        val current = mode as? SessionPaneMode.Selecting ?: return this
        return copy(mode = SessionPaneMode.Selecting(toggleAll(current.selectedIds, scope)))
    }

    fun exitSelection(): SessionPaneFlowState =
        if (mode is SessionPaneMode.Selecting) {
            copy(mode = SessionPaneMode.Browse, actionEpoch = actionEpoch + 1)
        } else {
            this
        }

    fun exitSelectionIfCurrent(epoch: Long): SessionPaneFlowState =
        if (actionEpoch == epoch) exitSelection() else this

    fun setSearchExpanded(expanded: Boolean): SessionPaneFlowState =
        if (searchExpanded == expanded) this else copy(searchExpanded = expanded)

    fun collapseSearch(): SessionPaneFlowState =
        if (!searchExpanded) this else copy(searchExpanded = false)

    fun setShowArchived(show: Boolean): SessionPaneFlowState =
        if (showArchived == show) this
        else
            copy(
                showArchived = show,
                quickFilter = if (show) SessionQuickFilter.All else quickFilter,
            )

    fun setQuickFilter(filter: SessionQuickFilter): SessionPaneFlowState =
        if (quickFilter == filter) this else copy(quickFilter = filter)

    fun resetArchivedIfEmpty(archivedEmpty: Boolean): SessionPaneFlowState =
        if (showArchived && archivedEmpty) copy(showArchived = false) else this

    fun addFarRevealed(session: SessionSummary): SessionPaneFlowState =
        copy(farRevealed = farRevealed + session)

    fun dropFarRevealed(removed: Collection<SessionSummary>): SessionPaneFlowState =
        copy(farRevealed = removeFarSessions(farRevealed, removed))

    fun onHostChanged(): SessionPaneFlowState =
        copy(
            mode = SessionPaneMode.Browse,
            dialog = SessionPaneDialog.None,
            showArchived = false,
            quickFilter = SessionQuickFilter.All,
            farRevealed = emptyList(),
            actionEpoch = actionEpoch + 1,
        )

    /** 侧栏收起时退出多选、关闭残留弹窗与远端定位项；仅在搜索词为空时收起搜索框，保留非空搜索结果。 */
    fun onPaneHidden(queryEmpty: Boolean): SessionPaneFlowState =
        copy(
            mode = SessionPaneMode.Browse,
            dialog = SessionPaneDialog.None,
            farRevealed = emptyList(),
            searchExpanded = if (queryEmpty) false else searchExpanded,
            actionEpoch = actionEpoch + 1,
        )

    fun onRevealTarget(archived: Boolean): SessionPaneFlowState =
        copy(
            mode = SessionPaneMode.Browse,
            dialog = SessionPaneDialog.None,
            showArchived = archived,
            quickFilter = SessionQuickFilter.All,
            searchExpanded = false,
            actionEpoch = actionEpoch + 1,
        )

    fun onOpenSession(): SessionPaneFlowState =
        copy(dialog = SessionPaneDialog.None, searchExpanded = false, actionEpoch = actionEpoch + 1)
}

@Immutable
internal class SessionGroups(
    archivedList: List<SessionSummary>,
    activeList: List<SessionSummary>,
    pins: Set<String>,
    val showArchived: Boolean,
    val quickFilter: SessionQuickFilter = SessionQuickFilter.All,
    statusOf: ((String) -> SessionStatus?)? = null,
    filteredVisible: List<SessionSummary>? = null,
) {
    constructor(
        all: List<SessionSummary>,
        pins: Set<String>,
        showArchived: Boolean,
        quickFilter: SessionQuickFilter = SessionQuickFilter.All,
        statusOf: ((String) -> SessionStatus?)? = null,
        filteredVisible: List<SessionSummary>? = null,
    ) : this(
        partitioned = all.partition { it.archived },
        pins = pins,
        showArchived = showArchived,
        quickFilter = quickFilter,
        statusOf = statusOf,
        filteredVisible = filteredVisible,
    )

    private constructor(
        partitioned: Pair<List<SessionSummary>, List<SessionSummary>>,
        pins: Set<String>,
        showArchived: Boolean,
        quickFilter: SessionQuickFilter,
        statusOf: ((String) -> SessionStatus?)?,
        filteredVisible: List<SessionSummary>?,
    ) : this(
        archivedList = partitioned.first,
        activeList = partitioned.second,
        pins = pins,
        showArchived = showArchived,
        quickFilter = quickFilter,
        statusOf = statusOf,
        filteredVisible = filteredVisible,
    )

    val archived: List<SessionSummary> = archivedList
    val visible: List<SessionSummary>
    val pinned: List<SessionSummary>
    val chats: List<SessionSummary>

    init {
        val base = if (showArchived) archivedList else activeList
        visible =
            when {
                showArchived || quickFilter == SessionQuickFilter.All -> base
                filteredVisible != null -> filteredVisible
                statusOf != null -> filterSessionsByQuickFilter(base, quickFilter, statusOf)
                else -> base
            }
        if (showArchived) {
            pinned = emptyList()
            chats = visible
        } else {
            val (pinnedList, chatsList) = visible.partition { it.pinKey in pins }
            pinned = pinnedList
            chats = chatsList
        }
    }

    val listed: List<List<SessionSummary>>
        get() = listOf(pinned, chats)
}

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

internal fun removeFarSessions(
    far: List<SessionSummary>,
    removed: Collection<SessionSummary>,
): List<SessionSummary> {
    if (far.isEmpty() || removed.isEmpty()) return far
    val keys = removed.mapTo(HashSet(removed.size)) { it.pinKey }
    return far.filterNot { it.pinKey in keys }
}

private fun <T> Set<T>.toggled(value: T): Set<T> = if (value in this) this - value else this + value
