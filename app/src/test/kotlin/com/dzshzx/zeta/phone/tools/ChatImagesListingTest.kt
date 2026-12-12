package com.dzshzx.zeta.phone.tools

import kotlin.random.Random
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ChatImagesListingTest {
    private val slack = ChatImages.SLACK_MS

    private class Cache(val dirs: Map<String, Long>, val files: List<Triple<Long, Long, String>>) {
        val asked = mutableListOf<Int>()

        fun pass(want: Int, max: Int, start: Long? = null, end: Long? = null): ChatImages.Listing {
            asked += want
            fun inWindow(t: Long) = (start == null || t >= start) && (end == null || t < end)
            val all = files.filter { inWindow(it.first) }.sortedByDescending { it.first }
            if (want == 0) return ChatImages.Listing(all.take(max), null)
            val ranked =
                dirs.entries
                    .filter { start == null || it.value >= start - ChatImages.SLACK_MS }
                    .sortedByDescending { it.value }
            val chosen = HashSet<String>()
            var older = 0
            var next: Long? = null
            for ((dir, time) in ranked) {
                if ((end != null && time >= end) || ++older <= want) chosen += dir
                else {
                    next = time
                    break
                }
            }
            if (chosen.size > ChatImages.MAX_DIRS) return ChatImages.Listing(all.take(max), null)
            return ChatImages.Listing(
                all.filter { it.third.substringBeforeLast('/') in chosen }.take(max),
                next,
            )
        }

        fun full(max: Int, start: Long? = null, end: Long? = null) =
            pass(0, max, start, end).lines.also { asked.removeAt(asked.lastIndex) }
    }

    private fun steady(count: Int, perDir: Int): Cache {
        val files =
            (0 until count * perDir).map { i ->
                Triple(1_000_000L + i * 10_000L, 100L, "/c/d${i % count}/f$i")
            }
        return Cache(
            files
                .groupBy { it.third.substringBeforeLast('/') }
                .mapValues { (_, f) -> f.maxOf { it.first } },
            files,
        )
    }

    @Test
    fun usuallyOnePassOverTheNewestDirectories() {
        val cache = steady(5_000, 3)
        val got = ChatImages.newest(63) { cache.pass(it, 63) }
        assertEquals(cache.full(63), got)
        assertEquals(listOf(126), cache.asked)
    }

    @Test
    fun doublesWhenRecentDirectoriesHoldOnlyOldFiles() {
        val base = steady(5_000, 3)
        val now = base.files.maxOf { it.first } + 3_600_000
        val touched = base.dirs.keys.take(500).associateWith { now }
        val cache =
            Cache(
                base.dirs + touched,
                base.files.filter {
                    it.first < 1_000_000L + 10_000L * 5_000 ||
                        it.third.substringBeforeLast('/') !in touched
                },
            )
        val got = ChatImages.newest(63) { cache.pass(it, 63) }
        assertEquals(cache.full(63), got)
        assertEquals(listOf(126, 252, 504, 1_008), cache.asked)
    }

    @Test
    fun stopsOnlyWhenTheLastWantedFileBeatsUnlistedDirectoriesByTheSlack() {
        fun listing(last: Long, next: Long?) =
            ChatImages.Listing(listOf(Triple(last + 5, 1L, "/a/1"), Triple(last, 1L, "/a/2")), next)
        assertTrue(listing(1_000_000 + slack + 1, 1_000_000).covers(2))
        assertFalse(listing(1_000_000 + slack, 1_000_000).covers(2))
        assertFalse(listing(9_000_000, 1_000_000).covers(3))
        assertTrue(listing(0, null).covers(3))
    }

    @Test
    fun fewerFilesThanWantedListsEveryDirectory() {
        val cache = steady(40, 1)
        val got = ChatImages.newest(63) { cache.pass(it, 63) }
        assertEquals(cache.full(63), got)
        assertEquals(40, got!!.size)
        assertEquals(listOf(126), cache.asked)
    }

    @Test
    fun givesUpOnDirectoriesAndScansEverythingPastTheLimit() {
        val base = steady(20_000, 1)
        val now = base.files.maxOf { it.first } + 3_600_000
        val touched = base.dirs.keys.take(3_500).associateWith { now }
        val cache = Cache(base.dirs + touched, base.files)
        val got = ChatImages.newest(1_500) { cache.pass(it, 1_500) }
        assertEquals(cache.full(1_500), got)
        assertEquals(listOf(3_000, 0), cache.asked)
        cache.asked.clear()
        ChatImages.newest(3_000) { cache.pass(it, 3_000) }
        assertEquals(listOf(0), cache.asked)
    }

    @Test
    fun tooManyDirectoriesAfterTheWindowMeansAFullScan() {
        val cache = steady(10_000, 1)
        val got = ChatImages.newest(63) { cache.pass(it, 63, start = 0, end = 1_000_000L) }
        assertEquals(emptyList<Triple<Long, Long, String>>(), got)
        assertEquals(listOf(126), cache.asked)
    }

    @Test
    fun directoriesChangedAfterTheWindowAreAlwaysIncluded() {
        val cache = steady(5_000, 3)
        val end = 1_000_000L + 10_000L * 14_000
        val got = ChatImages.newest(21) { cache.pass(it, 21, end = end) }
        assertEquals(cache.full(21, end = end), got)
        assertEquals(listOf(64), cache.asked)
    }

    @Test
    fun missingCacheIsNull() {
        assertNull(ChatImages.newest(63) { null })
    }

    @Test
    fun matchesTheFullScanOnRandomCaches() {
        val random = Random(17)
        repeat(200) { round ->
            val dirCount = random.nextInt(1, 3_000)
            val files = ArrayList<Triple<Long, Long, String>>()
            val dirTime = HashMap<String, Long>()
            repeat(random.nextInt(1, 8_000)) { i ->
                val dir = "/r/d${random.nextInt(dirCount)}"
                val created = random.nextLong(0, 1_000_000_000L)
                files += Triple(created + random.nextLong(0, 1_000), 1L, "$dir/f$i")
                dirTime[dir] = maxOf(dirTime[dir] ?: 0, created)
            }
            repeat(random.nextInt(0, 300)) {
                val dir = "/r/d${random.nextInt(dirCount)}"
                dirTime[dir] =
                    maxOf(dirTime[dir] ?: 0, random.nextLong(900_000_000L, 1_000_000_000L))
            }
            val max = random.nextInt(1, 200)
            val start = if (random.nextBoolean()) random.nextLong(0, 1_000_000_000L) else null
            val end =
                if (random.nextBoolean()) random.nextLong(start ?: 0, 1_000_000_001L) else null
            val cache = Cache(dirTime, files)
            val got = ChatImages.newest(max) { cache.pass(it, max, start, end) }
            assertEquals("第 $round 次", cache.full(max, start, end), got)
            assertTrue(cache.asked.toString(), cache.asked.size <= 8)
        }
    }
}
