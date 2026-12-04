package com.dzshzx.zeta.ui.pane

import com.dzshzx.zeta.core.SessionSummary
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class SessionRevealTest {
    private fun s(id: String, backend: String = "local") =
        SessionSummary(id, "/p/$id.jsonl", "/w", id, id, 0, backend = backend)

    @Test
    fun indexCountsHeadersOfNonEmptyGroups() {
        val pinned = listOf(s("p1"))
        val today = emptyList<SessionSummary>()
        val earlier = listOf(s("e1"), s("e2"))
        // 置顶标题、p1、更早标题、e1、e2
        assertEquals(1, revealIndex(listOf(pinned, today, earlier), "p1"))
        assertEquals(4, revealIndex(listOf(pinned, today, earlier), "e2"))
        assertEquals(2, revealIndex(listOf(today, today, earlier), "e2"))
        assertNull(revealIndex(listOf(pinned, today, earlier), "x"))
    }

    @Test
    fun indexAccountsForLeadingProblemItem() {
        val pinned = listOf(s("p1"))
        val earlier = listOf(s("e1"), s("e2"))
        // 开头有 problem 占位 1 项：problem、置顶标题、p1、更早标题、e1、e2
        assertEquals(2, revealIndex(listOf(pinned, emptyList(), earlier), "p1", leadingItems = 1))
        assertEquals(5, revealIndex(listOf(pinned, emptyList(), earlier), "e2", leadingItems = 1))
    }

    @Test
    fun withFarSessionsFiltersOtherBackendsUnlessAllHosts() {
        val current = listOf(s("a", backend = "local"))
        val far =
            listOf(s("a", backend = "local"), s("b", backend = "local"), s("c", backend = "r1"))
        assertEquals(
            listOf("a", "b"),
            withFarSessions(current, far, backend = "local", allHosts = false).map { it.id },
        )
        assertEquals(
            listOf("a", "b", "c"),
            withFarSessions(current, far, backend = "local", allHosts = true).map { it.id },
        )
    }
}
