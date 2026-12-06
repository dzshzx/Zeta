package com.dzshzx.zeta.ui.pane

import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.SessionSummary
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** 侧栏密封流转态（[SessionPaneFlowState]、[SessionPaneMode]、[SessionPaneDialog]）的纯 JVM 状态转移单测。 */
class SessionPaneStateTest {
    private fun session(
        id: String,
        title: String = "标题-$id",
        preview: String = "",
        archived: Boolean = false,
        today: Boolean = false,
    ) =
        SessionSummary(
            id = id,
            file = "/home/u/.claude/projects/-w/$id.jsonl",
            cwd = "/w",
            title = title,
            preview = preview,
            updated = 0L,
            archived = archived,
            today = today,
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
        // 再次关闭保持同一引用，不触发多余拷贝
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
    fun selectionAndReorderModesAreMutuallyExclusive() {
        var state = SessionPaneFlowState().openConfirm(prompt).enterSelection("a")
        assertEquals(SessionPaneDialog.None, state.dialog)
        assertTrue(state.selecting)
        assertFalse(state.reordering)
        assertEquals(setOf("a"), state.selectedIds)

        state = state.toggleSelected("b")
        assertEquals(setOf("a", "b"), state.selectedIds)
        state = state.toggleSelected("a")
        assertEquals(setOf("b"), state.selectedIds)

        state = state.toggleSelectAll(listOf(a, b))
        assertEquals(setOf("a", "b"), state.selectedIds)
        state = state.toggleSelectAll(listOf(a, b))
        assertEquals(emptySet<String>(), state.selectedIds)

        // 从多选切换到调序：自动清除多选集合、残留弹窗、远端定位项与空搜索展开态
        state =
            state
                .toggleSelected("a")
                .addFarRevealed(c)
                .setSearchExpanded(true)
                .openConfirm(prompt)
                .enterReorder(queryBlank = true)
        assertEquals(SessionPaneMode.Reordering, state.mode)
        assertTrue(state.reordering)
        assertFalse(state.selecting)
        assertEquals(emptySet<String>(), state.selectedIds)
        assertEquals(SessionPaneDialog.None, state.dialog)
        assertEquals(emptyList<SessionSummary>(), state.farRevealed)
        assertFalse(state.searchExpanded)

        // 调序态下忽略多选操作，并可通过 toggleReorder / exitActiveMode 退回常态
        assertSame(state, state.toggleSelected("a"))
        assertSame(state, state.toggleSelectAll(listOf(a, b)))
        val exited = state.toggleReorder(queryBlank = true)
        assertEquals(SessionPaneMode.Browse, exited.mode)
        assertEquals(SessionPaneMode.Reordering, exited.toggleReorder(queryBlank = false).mode)
        assertEquals(
            SessionPaneMode.Browse,
            SessionPaneFlowState().enterSelection("a").exitActiveMode().mode,
        )
    }

    @Test
    fun searchExpansionIsBlockedWhileHiddenSelectingOrReordering() {
        val expanded = SessionPaneFlowState().setSearchExpanded(true)
        assertTrue(expanded.canExpandSearch(revealed = true))
        assertFalse(expanded.canExpandSearch(revealed = false))
        assertFalse(expanded.enterSelection("a").canExpandSearch(revealed = true))
        assertFalse(expanded.enterReorder(queryBlank = false).canExpandSearch(revealed = true))

        // 退出多选后原搜索展开态自动恢复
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

        // 切换主机：清模式、清弹窗、退归档、清远端定位项
        val afterHost = busy.onHostChanged()
        assertEquals(SessionPaneMode.Browse, afterHost.mode)
        assertEquals(SessionPaneDialog.None, afterHost.dialog)
        assertFalse(afterHost.showArchived)
        assertEquals(emptyList<SessionSummary>(), afterHost.farRevealed)

        // 侧栏收起且搜索词非空：保留 searchExpanded，但清理模式、弹窗与远端定位项
        val hiddenWithQuery = busy.onPaneHidden(queryEmpty = false)
        assertEquals(SessionPaneMode.Browse, hiddenWithQuery.mode)
        assertEquals(SessionPaneDialog.None, hiddenWithQuery.dialog)
        assertEquals(emptyList<SessionSummary>(), hiddenWithQuery.farRevealed)
        assertTrue(hiddenWithQuery.searchExpanded)

        // 侧栏收起且搜索词为空：连同搜索展开态一起收起
        val hiddenEmpty = busy.onPaneHidden(queryEmpty = true)
        assertFalse(hiddenEmpty.searchExpanded)

        // 存储页定位归档会话：重置模式与搜索、关闭弹窗并切至归档视角
        val afterReveal = busy.onRevealTarget(archived = true)
        assertEquals(SessionPaneMode.Browse, afterReveal.mode)
        assertEquals(SessionPaneDialog.None, afterReveal.dialog)
        assertTrue(afterReveal.showArchived)
        assertFalse(afterReveal.searchExpanded)
    }

    @Test
    fun sortAndArchiveTransitionsExitReorderWithoutDisturbingSelection() {
        val reordering = SessionPaneFlowState().enterReorder(queryBlank = true)
        assertEquals(SessionPaneMode.Reordering, reordering.onSortChanged(SessionSort.Manual).mode)
        assertEquals(SessionPaneMode.Browse, reordering.onSortChanged(SessionSort.Replied).mode)

        val archived = reordering.setShowArchived(true)
        assertTrue(archived.showArchived)
        assertEquals(SessionPaneMode.Browse, archived.mode)
        assertFalse(archived.resetArchivedIfEmpty(archivedEmpty = true).showArchived)

        // 多选态切排序不退出多选
        val selecting = SessionPaneFlowState().enterSelection("a")
        assertSame(selecting, selecting.onSortChanged(SessionSort.Created))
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
}
