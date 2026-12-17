package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Test

class SessionGroupEntryOrderTest {
    private fun item(
        id: String,
        pinned: Boolean = false,
        live: Boolean = true,
        archived: Boolean = false,
    ) =
        SessionSummary(
            id = id,
            file = "/f/$id.jsonl",
            cwd = "/w",
            title = id,
            preview = "",
            updated = 0,
            pinned = pinned,
            live = live,
            archived = archived,
            backend = "r-1",
        )

    @Test
    fun unpinLiveMovesToChatsTop() {
        val list =
            listOf(
                item("p1", pinned = true, live = true),
                item("l1", live = true),
                item("e1", live = false),
            )
        val got = list.enteredGroup(key = "r-1/p1", targetPinned = false, pins = emptySet())
        assertEquals(listOf("p1", "l1", "e1"), got.map { it.id })
        assertEquals(false, got.first().pinned)
    }

    @Test
    fun unpinEndedMovesBelowLastLiveChat() {
        val list =
            listOf(
                item("p-end", pinned = true, live = false),
                item("l1", live = true),
                item("l2", live = true),
                item("e1", live = false),
                item("e2", live = false),
            )
        val got = list.enteredGroup(key = "r-1/p-end", targetPinned = false, pins = emptySet())
        assertEquals(listOf("l1", "l2", "p-end", "e1", "e2"), got.map { it.id })
    }

    @Test
    fun unpinEndedMovesToTopWhenNoLiveChats() {
        val list =
            listOf(
                item("p-end", pinned = true, live = false),
                item("e1", live = false),
                item("e2", live = false),
            )
        val got = list.enteredGroup(key = "r-1/p-end", targetPinned = false, pins = emptySet())
        assertEquals(listOf("p-end", "e1", "e2"), got.map { it.id })
    }

    @Test
    fun pinOldSessionMovesToPinnedTopAndUnarchives() {
        val list =
            listOf(
                item("p1", pinned = true),
                item("l1", live = true),
                item("arch", archived = true, live = false),
            )
        val got =
            list.enteredGroup(
                key = "r-1/arch",
                targetPinned = true,
                pins = setOf("r-1/p1", "r-1/arch"),
                clearArchived = true,
            )
        assertEquals(listOf("arch", "p1", "l1"), got.map { it.id })
        assertEquals(true, got.first().pinned)
        assertEquals(false, got.first().archived)
    }
}
