package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Test

/** 置顶、取消置顶与取消归档进入目标分组时的即时落位规则（纯 JVM 单元测试，对齐中枢 `hub/order.go`）。 */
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
        )

    @Test
    fun unpinLiveMovesToChatsTop() {
        val list =
            listOf(
                item("p1", pinned = true, live = true),
                item("l1", live = true),
                item("e1", live = false),
            )
        val got = list.enteredGroup(key = "p1", targetPinned = false, pins = emptySet())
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
        val got = list.enteredGroup(key = "p-end", targetPinned = false, pins = emptySet())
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
        val got = list.enteredGroup(key = "p-end", targetPinned = false, pins = emptySet())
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
                key = "arch",
                targetPinned = true,
                pins = setOf("p1", "arch"),
                clearArchived = true,
            )
        assertEquals(listOf("arch", "p1", "l1"), got.map { it.id })
        assertEquals(true, got.first().pinned)
        assertEquals(false, got.first().archived)
    }
}
