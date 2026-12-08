package com.dzshzx.zeta.ui.pane

import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.clipChars

/** 侧栏列表互斥交互模式：常规浏览与多选批量操作在编译期互斥，多选集合只存在于多选态内。 */
internal sealed interface SessionPaneMode {
    data object Browse : SessionPaneMode

    data class Selecting(val selectedIds: Set<String>) : SessionPaneMode
}

/** 侧栏互斥弹窗流转态：同一时刻最多打开一个弹窗，编译期避免多弹窗同时为真。 */
internal sealed interface SessionPaneDialog {
    data object None : SessionPaneDialog

    /** 结束对话或归档运行中对话前的二次确认。 */
    data class Confirm(val prompt: ConfirmPrompt) : SessionPaneDialog

    /** 单条删除：正在进行或外部打开时只提示，否则二次确认。 */
    data class Delete(val prompt: DeletePrompt) : SessionPaneDialog

    /** 多选批量删除确认：[removable] 为可删项，[skipped] 为正在进行而被跳过的数量。 */
    data class BatchDelete(val removable: List<SessionSummary>, val skipped: Int) :
        SessionPaneDialog

    /** 重命名输入框：[session] 为目标会话，[draft] 为当前编辑草稿。 */
    data class Rename(val session: SessionSummary, val draft: String) : SessionPaneDialog
}

/**
 * 侧栏交互流转状态：统一管理互斥交互模式、互斥弹窗，以及与模式协同清理的归档视角、搜索展开态与远端定位会话。 搜索词本身由侧栏组件以 `rememberSaveable`
 * 持久化，此处只处理流转规则与清理边界。
 */
internal data class SessionPaneFlowState(
    val mode: SessionPaneMode = SessionPaneMode.Browse,
    val dialog: SessionPaneDialog = SessionPaneDialog.None,
    val showArchived: Boolean = false,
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

    /** 确认弹窗动作完成后关闭弹窗，并在处于多选态时同步退出多选。 */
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

    /** 切换归档视图。 */
    fun setShowArchived(show: Boolean): SessionPaneFlowState =
        if (showArchived == show) this else copy(showArchived = show)

    fun resetArchivedIfEmpty(archivedEmpty: Boolean): SessionPaneFlowState =
        if (showArchived && archivedEmpty) copy(showArchived = false) else this

    fun addFarRevealed(session: SessionSummary): SessionPaneFlowState =
        copy(farRevealed = farRevealed + session)

    fun dropFarRevealed(removed: Collection<SessionSummary>): SessionPaneFlowState =
        copy(farRevealed = removeFarSessions(farRevealed, removed))

    /** 切换主机或全部设备范围时，清空依赖当前列表上下文的模式、弹窗、归档视角与远端定位项。 */
    fun onHostChanged(): SessionPaneFlowState =
        copy(
            mode = SessionPaneMode.Browse,
            dialog = SessionPaneDialog.None,
            showArchived = false,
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

    /** 存储页定位指定会话时重置模式、弹窗与搜索态，并切至目标会话所属的归档/主列表视角。 */
    fun onRevealTarget(archived: Boolean): SessionPaneFlowState =
        copy(
            mode = SessionPaneMode.Browse,
            dialog = SessionPaneDialog.None,
            showArchived = archived,
            searchExpanded = false,
            actionEpoch = actionEpoch + 1,
        )

    fun onOpenSession(): SessionPaneFlowState =
        copy(dialog = SessionPaneDialog.None, searchExpanded = false, actionEpoch = actionEpoch + 1)
}

/** 侧栏眼前这份列表的分组：固定分「置顶 / 对话」两组，看归档时只有「已归档」一组。[archived] 是全部归档的会话，底部的入口看它。 */
internal class SessionGroups(
    all: List<SessionSummary>,
    pins: Set<String>,
    val showArchived: Boolean,
) {
    val archived: List<SessionSummary>
    val visible: List<SessionSummary>
    val pinned: List<SessionSummary>
    val chats: List<SessionSummary>

    init {
        val (archivedList, activeList) = all.partition { it.archived }
        archived = archivedList
        visible = if (showArchived) archivedList else activeList
        if (showArchived) {
            pinned = emptyList()
            chats = visible
        } else {
            val (pinnedList, chatsList) = visible.partition { it.pinKey in pins }
            pinned = pinnedList
            chats = chatsList
        }
    }

    /** 列表里自上而下的几组，定位会话时按它算位置。 */
    val listed: List<List<SessionSummary>>
        get() = listOf(pinned, chats)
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
internal fun removeFarSessions(
    far: List<SessionSummary>,
    removed: Collection<SessionSummary>,
): List<SessionSummary> {
    if (far.isEmpty() || removed.isEmpty()) return far
    val keys = removed.mapTo(HashSet(removed.size)) { it.pinKey }
    return far.filterNot { it.pinKey in keys }
}

/** 在就去掉，不在就加上。 */
private fun <T> Set<T>.toggled(value: T): Set<T> = if (value in this) this - value else this + value
