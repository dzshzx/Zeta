package com.dzshzx.zeta.phone

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 全应用的后台屏幕满了时腾哪几块（[ScreenRoom.toFree]）：对话的和外部客户端的一起算，忙着的不腾，用户正看着的最后腾，其余最久没用的先腾。 */
class ScreenRoomTest {
    private class Owner(val name: String, val lastUse: Long, val busy: Boolean = false)

    private fun free(others: List<Owner>, watching: Owner? = null, max: Int = 3) =
        ScreenRoom.toFree(others, max, { it.busy }, watching, { it.lastUse }).map { it.name }

    @Test
    fun belowTheLimitNothingIsFreed() {
        assertTrue(free(listOf(Owner("a", 1), Owner("b", 2))).isEmpty())
        assertTrue(free(emptyList()).isEmpty())
    }

    @Test
    fun atTheLimitTheLeastRecentlyUsedGoes() {
        assertEquals(listOf("b"), free(listOf(Owner("a", 30), Owner("b", 10), Owner("c", 20))))
        // 已经超了（比如上次都在忙）：一次腾到加上新的这块不超
        assertEquals(
            listOf("b", "c"),
            free(listOf(Owner("a", 30), Owner("b", 10), Owner("c", 20), Owner("d", 40))),
        )
    }

    @Test
    fun busyOnesAreKept() {
        assertEquals(
            listOf("c"),
            free(listOf(Owner("a", 30), Owner("b", 10, busy = true), Owner("c", 20))),
        )
        assertTrue(
            "都在忙就照样建、不腾",
            free(listOf(Owner("a", 1, true), Owner("b", 2, true), Owner("c", 3, true))).isEmpty(),
        )
    }

    @Test
    fun theOneTheUserWatchesGoesLast() {
        val watched = Owner("b", 10)
        assertEquals(listOf("c"), free(listOf(Owner("a", 30), watched, Owner("c", 20)), watched))
        assertEquals(
            "只剩它可腾时也腾",
            listOf("b"),
            free(listOf(Owner("a", 30, true), watched, Owner("c", 20, true)), watched),
        )
    }
}
