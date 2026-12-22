package com.dzshzx.zeta.ui.pane

import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

class SessionPaneStateTest {
    private fun session(
        id: String,
        title: String = "标题-$id",
        preview: String = "",
        archived: Boolean = false,
    ) =
        SessionSummary(
            id = id,
            file = "/home/u/.codex/sessions/2026/12/05/$id.jsonl",
            cwd = "/w",
            title = title,
            preview = preview,
            updated = 0L,
            archived = archived,
        )

    private val a = session("a")
    private val b = session("b")
    private val c = session("c", archived = true)
    private val prompt = ConfirmPrompt("结束对话？", "说明", "结束") {}

    @Test
    fun dialogsAreMutuallyExclusiveAndReplacePrevious() {
        var state = SessionPaneFlowState()
        assertEquals(SessionPaneDialog.None, state.dialog)

        state = state.openConfirm(prompt)
        assertEquals(SessionPaneDialog.Confirm(prompt), state.dialog)

        val deletePrompt = DeletePrompt.Confirm(a)
        state = state.openDelete(deletePrompt)
        assertEquals(SessionPaneDialog.Delete(deletePrompt), state.dialog)

        state = state.openBatchDelete(listOf(a, b), skipped = 1)
        assertEquals(SessionPaneDialog.BatchDelete(listOf(a, b), skipped = 1), state.dialog)

        state = state.openRename(a)
        assertEquals(SessionPaneDialog.Rename(a, "标题-a"), state.dialog)

        state = state.dismissDialog()
        assertEquals(SessionPaneDialog.None, state.dialog)
        assertSame(state, state.dismissDialog())
    }

    @Test
    fun renameInitializesDraftFromTitleOrClippedPreviewAndUpdatesOnlyWhenOpen() {
        val longPreview = "一".repeat(50)
        val untitled = session("u", title = "", preview = longPreview)

        var state = SessionPaneFlowState().openRename(untitled)
        assertEquals(SessionPaneDialog.Rename(untitled, "一".repeat(40)), state.dialog)

        state = state.updateRenameDraft("新名字")
        assertEquals(SessionPaneDialog.Rename(untitled, "新名字"), state.dialog)

        val dismissed = state.dismissDialog()
        assertSame(dismissed, dismissed.updateRenameDraft("不应生效"))
        assertEquals(SessionPaneDialog.None, dismissed.dialog)
    }

    @Test
    fun finishDialogExitsSelectionOnlyWhenSelecting() {
        val selectingState =
            SessionPaneFlowState().enterSelection("a").openBatchDelete(listOf(a), skipped = 0)
        val afterSelecting = selectingState.finishDialogAndExitSelection()
        assertEquals(SessionPaneDialog.None, afterSelecting.dialog)
        assertEquals(SessionPaneMode.Browse, afterSelecting.mode)
        assertEquals(emptySet<String>(), afterSelecting.selectedIds)

        val browseState = SessionPaneFlowState().openConfirm(prompt)
        val afterBrowse = browseState.finishDialogAndExitSelection()
        assertEquals(SessionPaneDialog.None, afterBrowse.dialog)
        assertEquals(SessionPaneMode.Browse, afterBrowse.mode)
    }

    @Test
    fun selectionModeTogglesAndExitsCleanly() {
        var state = SessionPaneFlowState().openConfirm(prompt).enterSelection("a")
        assertEquals(SessionPaneDialog.None, state.dialog)
        assertTrue(state.selecting)
        assertEquals(setOf("a"), state.selectedIds)

        state = state.toggleSelected("b")
        assertEquals(setOf("a", "b"), state.selectedIds)
        state = state.toggleSelected("a")
        assertEquals(setOf("b"), state.selectedIds)

        state = state.toggleSelectAll(listOf(a, b))
        assertEquals(setOf("a", "b"), state.selectedIds)
        state = state.toggleSelectAll(listOf(a, b))
        assertEquals(emptySet<String>(), state.selectedIds)
        assertEquals(SessionPaneMode.Browse, state.exitSelection().mode)
    }

    @Test
    fun searchExpansionIsBlockedWhileHiddenOrSelecting() {
        val expanded = SessionPaneFlowState().setSearchExpanded(true)
        assertTrue(expanded.canExpandSearch(revealed = true))
        assertFalse(expanded.canExpandSearch(revealed = false))
        assertFalse(expanded.enterSelection("a").canExpandSearch(revealed = true))

        assertTrue(expanded.enterSelection("a").exitSelection().canExpandSearch(revealed = true))
    }

    @Test
    fun hostChangeAndPaneHideAndRevealCleanUpTransientState() {
        val busy =
            SessionPaneFlowState()
                .setSearchExpanded(true)
                .setShowArchived(true)
                .addFarRevealed(c)
                .enterSelection("a")
                .openConfirm(prompt)

        val afterHost = busy.onHostChanged()
        assertEquals(SessionPaneMode.Browse, afterHost.mode)
        assertEquals(SessionPaneDialog.None, afterHost.dialog)
        assertFalse(afterHost.showArchived)
        assertEquals(emptyList<SessionSummary>(), afterHost.farRevealed)

        val hiddenWithQuery = busy.onPaneHidden(queryEmpty = false)
        assertEquals(SessionPaneMode.Browse, hiddenWithQuery.mode)
        assertEquals(SessionPaneDialog.None, hiddenWithQuery.dialog)
        assertEquals(emptyList<SessionSummary>(), hiddenWithQuery.farRevealed)
        assertTrue(hiddenWithQuery.searchExpanded)

        val hiddenEmpty = busy.onPaneHidden(queryEmpty = true)
        assertFalse(hiddenEmpty.searchExpanded)

        val afterReveal = busy.onRevealTarget(archived = true)
        assertEquals(SessionPaneMode.Browse, afterReveal.mode)
        assertEquals(SessionPaneDialog.None, afterReveal.dialog)
        assertTrue(afterReveal.showArchived)
        assertFalse(afterReveal.searchExpanded)
    }

    @Test
    fun archiveTransitionsResetWhenEmptyWithoutDisturbingSelection() {
        val archived = SessionPaneFlowState().setShowArchived(true)
        assertTrue(archived.showArchived)
        assertFalse(archived.resetArchivedIfEmpty(archivedEmpty = true).showArchived)

        val selecting = SessionPaneFlowState().enterSelection("a")
        assertTrue(selecting.setShowArchived(true).selecting)
    }

    @Test
    fun openSessionAndFarRevealedDropUpdateStateCleanly() {
        val state =
            SessionPaneFlowState()
                .setSearchExpanded(true)
                .openRename(a)
                .addFarRevealed(a)
                .addFarRevealed(b)

        val opened = state.onOpenSession()
        assertEquals(SessionPaneDialog.None, opened.dialog)
        assertFalse(opened.searchExpanded)

        val dropped = opened.dropFarRevealed(listOf(a))
        assertEquals(listOf(b), dropped.farRevealed)
    }

    @Test
    fun staleAsyncCallbacksAreIgnoredAfterContextOrSelectionChange() {
        val selecting = SessionPaneFlowState().enterSelection("a")
        val epoch = selecting.actionEpoch

        assertEquals(
            SessionPaneDialog.Confirm(prompt),
            selecting.openConfirmIfCurrent(epoch, prompt).dialog,
        )
        assertFalse(selecting.exitSelectionIfCurrent(epoch).selecting)

        val afterHost = selecting.onHostChanged()
        assertEquals(SessionPaneDialog.None, afterHost.openConfirmIfCurrent(epoch, prompt).dialog)

        val afterHide = selecting.onPaneHidden(queryEmpty = true)
        assertEquals(SessionPaneDialog.None, afterHide.openConfirmIfCurrent(epoch, prompt).dialog)

        val reselected = selecting.exitSelection().enterSelection("b")
        assertEquals(SessionPaneDialog.None, reselected.openConfirmIfCurrent(epoch, prompt).dialog)
        assertTrue(reselected.exitSelectionIfCurrent(epoch).selecting)
    }

    @Test
    fun quickFilterCountsFiltersAndResetsOnContextChanges() {
        val idle = session("idle")
        val statuses =
            mapOf(
                "a" to SessionStatus(SessionStatus.Activity.Answering),
                "b" to SessionStatus(SessionStatus.Activity.Waiting),
                "idle" to SessionStatus(SessionStatus.Activity.Idle),
            )
        val statusOf: (String) -> SessionStatus? = { statuses[it] }
        val all = listOf(a, b, idle)

        val counts = countSessionsForQuickFilter(all, statusOf)
        assertEquals(2, counts.active)
        assertEquals(1, counts.pending)

        assertEquals(
            listOf(a, b),
            filterSessionsByQuickFilter(all, SessionQuickFilter.Active, statusOf),
        )
        assertEquals(
            listOf(b),
            filterSessionsByQuickFilter(all, SessionQuickFilter.Pending, statusOf),
        )
        assertEquals(all, filterSessionsByQuickFilter(all, SessionQuickFilter.All, statusOf))

        val filteredGroups =
            SessionGroups(
                all = all,
                pins = emptySet(),
                showArchived = false,
                quickFilter = SessionQuickFilter.Pending,
                statusOf = statusOf,
            )
        assertEquals(listOf(b), filteredGroups.visible)

        val state = SessionPaneFlowState().setQuickFilter(SessionQuickFilter.Pending)
        assertEquals(SessionQuickFilter.Pending, state.quickFilter)
        assertEquals(SessionQuickFilter.All, state.setShowArchived(true).quickFilter)
        assertEquals(SessionQuickFilter.All, state.onHostChanged().quickFilter)
        assertEquals(SessionQuickFilter.All, state.onRevealTarget(archived = false).quickFilter)
    }
}
