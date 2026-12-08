package com.dzshzx.zeta.ui.pane

import androidx.compose.runtime.Composable
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.HandoffCard
import com.dzshzx.zeta.core.PlatformCoordinator
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.rememberRetained

/**
 * 侧栏全部互斥弹窗的统一宿主：由单一 [SessionPaneDialog] 驱动结束/归档确认、单条删除、批量删除与重命名输入框。 各类对话框都是 Miuix 的 Overlay
 * 组件，在关闭动画期间通过 [rememberRetained] 保持文案稳定。
 */
@Composable
internal fun SessionPaneDialogs(
    dialog: SessionPaneDialog,
    sessionList: SessionList,
    platform: PlatformCoordinator,
    onDeleteSession: (SessionSummary) -> Unit,
    onRenameSession: (SessionSummary, String) -> Unit,
    onRenameDraftChange: (String) -> Unit,
    onDropFar: (Collection<SessionSummary>) -> Unit,
    onFinishAndExitSelection: () -> Unit,
    onDismiss: () -> Unit,
) {
    ConfirmPromptDialog(
        prompt = (dialog as? SessionPaneDialog.Confirm)?.prompt,
        onConfirmed = onFinishAndExitSelection,
        onDismiss = onDismiss,
    )
    DeleteDialogs(
        deleting = (dialog as? SessionPaneDialog.Delete)?.prompt,
        onDelete = { prompt ->
            confirmDelete(prompt, sessionList, platform) { target ->
                onDeleteSession(target)
                onDropFar(listOf(target))
            }
        },
        onDismiss = onDismiss,
    )
    BatchDeleteDialog(
        batch = dialog as? SessionPaneDialog.BatchDelete,
        onConfirm = { removable ->
            // 确认框开着时才开始进行的也不删：删除会结束它的对话进程
            val targets = deletable(removable, sessionList::isActive)
            sessionList.delete(targets)
            onDropFar(targets)
            onFinishAndExitSelection()
        },
        onDismiss = onDismiss,
    )
    RenameDialog(
        rename = dialog as? SessionPaneDialog.Rename,
        onDraftChange = onRenameDraftChange,
        onConfirm = { session, draft ->
            onRenameSession(session, draft)
            onDismiss()
        },
        onDismiss = onDismiss,
    )
}

/** 侧栏里结束 [sessions]：存在进行中或外部占用时弹出确认框，全为空闲时直接结束并调 [onDone]。 */
internal fun requestEndSessions(
    conversations: ConversationStore,
    sessionList: SessionList,
    sessions: List<SessionSummary>,
    onConfirm: (ConfirmPrompt) -> Unit,
    onDone: () -> Unit = {},
) {
    val prompt =
        endPrompt(sessions, sessionList::isActive, handoffFor(conversations, sessions)) {
            conversations.endSessions(sessions)
        }
    if (prompt != null) {
        onConfirm(prompt)
    } else {
        conversations.endSessions(sessions)
        onDone()
    }
}

/** 侧栏里归档或取消归档 [sessions]：归档且存在进行中或外部占用时弹出确认框，其余直接结束空闲运行进程并执行归档。 */
internal fun requestArchiveSessions(
    conversations: ConversationStore,
    sessionList: SessionList,
    sessions: List<SessionSummary>,
    archive: Boolean,
    onConfirm: (ConfirmPrompt) -> Unit,
    onApply: () -> Unit,
) {
    val live = if (archive) endable(sessions) else emptyList()
    val prompt =
        archivePrompt(sessions, archive, sessionList::isActive, handoffFor(conversations, live)) {
            running ->
            conversations.endSessions(running, releaseCurrent = true)
            onApply()
        }
    if (prompt != null) {
        onConfirm(prompt)
    } else {
        if (live.isNotEmpty()) conversations.endSessions(live, releaseCurrent = true)
        onApply()
    }
}

/** 单条目标正是前台正开着的外部会话时，复用它已查到的 [HandoffCard] 以展示具体占用位置。 */
private fun handoffFor(
    conversations: ConversationStore,
    targets: List<SessionSummary>,
): HandoffCard? {
    val one = targets.singleOrNull() ?: return null
    val cur = conversations.current
    return cur.handoffCard?.takeIf { cur.sessionId == one.id && cur.backend == one.backend }
}

/** 多选里点“删除”：正在进行的不删，剩下的交给 [onConfirm] 去确认；一个都删不了时只提示。 */
internal fun askBatchDelete(
    chosen: List<SessionSummary>,
    sessionList: SessionList,
    platform: PlatformCoordinator,
    onConfirm: (List<SessionSummary>) -> Unit,
) {
    val removable = deletable(chosen, sessionList::isActive)
    if (removable.isEmpty()) {
        platform.toast(Strings.sidebarAllRunning())
    } else {
        onConfirm(removable)
    }
}

/** 确认删除单个对话：确认框开着时它开始进行了就不删，提示一声。 */
private fun confirmDelete(
    prompt: DeletePrompt?,
    sessionList: SessionList,
    platform: PlatformCoordinator,
    onDelete: (SessionSummary) -> Unit,
) {
    val target = confirmedDeletion(prompt, sessionList::isActive)
    if (target != null) onDelete(target)
    else if (prompt != null) platform.toast(Strings.sidebarRunningNotDeleted())
}

/**
 * 单条删除和批量删除同一个规矩：正在进行的、别处的 Claude Code 开着的，都不删。
 * 只提示还是确认删除在打开时定下（DeletePrompt），框开着时对话结束了也不会把“知道了”换成“删除”。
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

/** 先问再做的确认框（同聊天页顶栏的结束对话）：字在打开时定下（[ConfirmPrompt]），确认后做它的事，再调 [onConfirmed]。 */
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
        },
        onDismissRequest = onDismiss,
    )
}

/** 批量删除的确认框；正在进行而被跳过的数量一并注明。 */
@Composable
private fun BatchDeleteDialog(
    batch: SessionPaneDialog.BatchDelete?,
    onConfirm: (List<SessionSummary>) -> Unit,
    onDismiss: () -> Unit,
) {
    val lastBatch = rememberRetained(batch)
    val skipped = lastBatch?.skipped ?: 0
    ConfirmDialog(
        show = batch != null,
        title = Strings.sidebarDeleteMany(lastBatch?.removable?.size ?: 0),
        summary =
            Strings.sidebarDeleteManySummary() +
                if (skipped > 0) "\n" + Strings.sidebarDeleteManySkipped(skipped) else "",
        confirmText = Strings.sidebarDelete(),
        destructive = true,
        onConfirm = { batch?.let { onConfirm(it.removable) } },
        onDismissRequest = onDismiss,
    )
}

/** 会话重命名输入框；关闭动画期间保留上次草稿文本，避免界面闪烁空白。 */
@Composable
private fun RenameDialog(
    rename: SessionPaneDialog.Rename?,
    onDraftChange: (String) -> Unit,
    onConfirm: (SessionSummary, String) -> Unit,
    onDismiss: () -> Unit,
) {
    val last = rememberRetained(rename)
    val draft = rename?.draft ?: last?.draft.orEmpty()
    TextInputDialog(
        show = rename != null,
        title = Strings.sidebarRename(),
        value = draft,
        onValueChange = onDraftChange,
        label = Strings.sidebarRenameLabel(),
        confirmText = Strings.sidebarRenameConfirm(),
        confirmEnabled = draft.isNotBlank(),
        onConfirm = { rename?.let { onConfirm(it.session, it.draft) } },
        onDismissRequest = onDismiss,
    )
}
