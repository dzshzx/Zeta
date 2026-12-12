package com.dzshzx.zeta.ui.pane

import androidx.compose.runtime.Composable
import com.dzshzx.zeta.core.PlatformCoordinator
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.rememberRetained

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
