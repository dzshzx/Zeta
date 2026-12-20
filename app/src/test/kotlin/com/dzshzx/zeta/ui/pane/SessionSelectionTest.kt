package com.dzshzx.zeta.ui.pane

import com.dzshzx.zeta.core.SessionSummary
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class SessionSelectionTest {
    private fun session(id: String, archived: Boolean = false, external: Boolean = false) =
        SessionSummary(
            id,
            "/home/u/.codex/sessions/2026/12/05/$id.jsonl",
            "/w",
            "t-$id",
            "",
            0L,
            external = external,
            archived = archived,
        )

    private val a = session("a")
    private val b = session("b")
    private val c = session("c", archived = true)

    @Test
    fun selectAllTogglesOnlyTheVisibleList() {
        val all = toggleAll(setOf("c"), listOf(a, b))
        assertEquals(setOf("a", "b", "c"), all)
        assertTrue(allSelected(all, listOf(a, b)))
        assertEquals(setOf("c"), toggleAll(all, listOf(a, b)))
        assertFalse(allSelected(emptySet(), emptyList()))
        assertEquals(setOf("a", "b"), toggleAll(setOf("a"), listOf(a, b)))
    }

    @Test
    fun archiveButtonUnarchivesOnlyWhenAllAreArchived() {
        assertTrue(archiveAction(listOf(a, c)))
        assertFalse(archiveAction(listOf(c)))
        assertTrue(archiveAction(emptyList()))
    }

    @Test
    fun activeAndExternalSessionsAreNotDeleted() {
        val external = session("d", external = true)
        val removable = deletable(listOf(a, b, c, external)) { it == "b" }
        assertEquals(listOf(a, c), removable)
    }

    @Test
    fun deletePromptIsFixedWhenOpened() {
        var running = true
        val blocked = deletePrompt(a) { running && it == "a" }
        assertEquals(DeletePrompt.Blocked(a), blocked)
        running = false
        assertNull(confirmedDeletion(blocked) { running && it == "a" })
        assertTrue(deletePrompt(session("d", external = true)) { false } is DeletePrompt.Blocked)
    }

    @Test
    fun confirmedDeletionRechecksActivity() {
        val prompt = deletePrompt(a) { false }
        assertEquals(DeletePrompt.Confirm(a), prompt)
        assertEquals(a, confirmedDeletion(prompt) { false })
        assertNull(confirmedDeletion(prompt) { it == "a" })
        assertNull(confirmedDeletion(null) { false })
    }

    @Test
    fun exportsAreJoinedWithRules() {
        val text =
            combineExports(
                listOf(
                    ExportedMarkdown("一", "# 一\n\n## 用户\n\nhi\n", "Zeta-一.md"),
                    ExportedMarkdown("二", "# 二\n", "Zeta-二.md"),
                ),
            )
        assertEquals("# 一\n\n## 用户\n\nhi\n\n---\n\n# 二\n", text)
    }

    @Test
    fun batchFileNameCountsSessions() {
        assertTrue(Regex("Zeta-3个对话-\\d{8}-\\d{4}\\.md").matches(exportFileName("3个对话", now = 0L)))
        assertTrue(
            Regex("Zeta-设置-\\d{8}-\\d{4}\\.json")
                .matches(exportFileName("设置", now = 0L, extension = "json")),
        )
    }

    @Test
    fun endableFiltersOutEndedSessions() {
        val ended = session("d").copy(live = false)
        val shared = session("e").copy(live = true, external = true, canEnd = false)
        assertEquals(listOf(a, b), endable(listOf(a, ended, shared, b)))
    }

    @Test
    fun chosenSessionsFiltersOnlyCurrentScope() {
        val older = session("older-1")
        assertEquals(
            listOf(older),
            chosenSessions(scope = listOf(a, older), selected = setOf(older.id, c.id)),
        )
        assertEquals(
            listOf(a),
            chosenSessions(scope = listOf(a, b), selected = setOf(a.id, c.id, older.id)),
        )
    }
}
