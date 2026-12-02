package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.hub.FakeSessionBridge
import com.dzshzx.zeta.core.hub.SessionRef
import com.dzshzx.zeta.shots.Fixtures
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 侧栏的三种排法（[SessionSort]）：时间与手动 rank 的解析、排序、以及手动拖动时的乐观 rank 计算与桥接调用。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class SessionSortTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun parsed(fields: String) =
        sessionSummaryOf(
            Json.parseToJsonElement("""{"id":"s1","file":"/f/s1.jsonl",$fields}""").jsonObject,
            Backends.LOCAL,
        )!!

    private fun session(
        id: String,
        updated: Long,
        created: Long,
        replied: Long,
        rank: Double = created.toDouble(),
    ) =
        SessionSummary(
            id,
            "/p/$id.jsonl",
            "/w",
            id,
            "",
            updated,
            created = created,
            replied = replied,
            rank = rank,
        )

    @Test
    fun timesAndRankAreReadFromTheItem() {
        val s = parsed(""""updated":300,"created":100,"replied":200,"rank":500.5""")
        assertEquals(300L, s.updated)
        assertEquals(100L, s.created)
        assertEquals(200L, s.replied)
        assertEquals(500.5, s.rank, 0.001)

        // 显式 rank=0.0 是合法排序值，不可回退为 created
        val zeroRank = parsed(""""updated":300,"created":100,"replied":200,"rank":0""")
        assertEquals(0.0, zeroRank.rank, 0.001)
    }

    @Test
    fun storedKeysMapBackAndUnknownIsTheDefault() {
        assertEquals(SessionSort.Replied, SessionSort.Default)
        assertEquals(SessionSort.Created, SessionSort.of("created"))
        assertEquals(SessionSort.Replied, SessionSort.of("replied"))
        assertEquals(SessionSort.Manual, SessionSort.of("manual"))
        assertEquals(SessionSort.Replied, SessionSort.of(null))
        assertEquals(SessionSort.Replied, SessionSort.of("rank"))
    }

    /** a 发起得最早、最近才回答、手动 rank 居中；b 工具结果刚写过但回答早、rank 最高；c 最晚发起、rank 最低。 */
    private val a = session("a", updated = 50, created = 10, replied = 40, rank = 200.0)
    private val b = session("b", updated = 90, created = 20, replied = 25, rank = 300.0)
    private val c = session("c", updated = 30, created = 30, replied = 30, rank = 100.0)

    @Test
    fun orderFollowsTheChosenSortMode() {
        val list = listOf(b, c, a)
        assertEquals(listOf("a", "c", "b"), SessionSort.Replied.ordered(list).map { it.id })
        assertEquals(listOf("c", "b", "a"), SessionSort.Created.ordered(list).map { it.id })
        assertEquals(listOf("b", "a", "c"), SessionSort.Manual.ordered(list).map { it.id })
    }

    @Test
    fun optimisticMovedRanksCalculatesTopMiddleBottomAndDenseFallback() {
        val group = listOf(b, a, c) // ranks: 300, 200, 100
        assertEquals(1300.0, optimisticMovedRanks(group, 2, 0)[Backends.LOCAL to "c"]!!, 0.001)
        assertEquals(-900.0, optimisticMovedRanks(group, 0, 2)[Backends.LOCAL to "b"]!!, 0.001)
        assertEquals(250.0, optimisticMovedRanks(group, 2, 1)[Backends.LOCAL to "c"]!!, 0.001)

        // 浮点相等时整组均匀重排，确保顺序严格递减
        val dense =
            listOf(
                session("d1", 1, 1, 1, rank = 10.0),
                session("d2", 1, 1, 1, rank = 10.0),
                session("d3", 1, 1, 1, rank = 10.0),
            )
        val spread = optimisticMovedRanks(dense, 2, 1)
        val after =
            SessionSort.Manual.ordered(
                dense.map { s -> s.copy(rank = spread[s.backend to s.id] ?: s.rank) },
            )
        assertEquals(listOf("d1", "d3", "d2"), after.map { it.id })
    }

    @Test
    fun sessionListMoveUpdatesOptimisticOrderAndCallsBridge() {
        val hub = Fixtures.readyHub(app)
        val movedCalls = mutableListOf<Triple<SessionRef, SessionRef, Boolean>>()
        val bridge =
            object : FakeSessionBridge(hub.sessionList) {
                override fun move(session: SessionRef, target: SessionRef, below: Boolean) {
                    movedCalls += Triple(session, target, below)
                }
            }
        hub.sessionList.attachHubBridge(bridge)
        hub.sessionList.listed(listOf(b, a, c))
        hub.sessionList.setSort(SessionSort.Manual)

        val group = SessionSort.Manual.ordered(hub.sessionList.sessions)
        hub.sessionList.move(group, fromIndex = 2, toIndex = 0)
        assertEquals(
            listOf("c", "b", "a"),
            SessionSort.Manual.ordered(hub.sessionList.sessions).map { it.id },
        )
        assertEquals(1, movedCalls.size)
        assertEquals(SessionRef(Backends.LOCAL, "c"), movedCalls[0].first)
        assertEquals(SessionRef(Backends.LOCAL, "b"), movedCalls[0].second)
        assertEquals(false, movedCalls[0].third)

        val nextGroup = SessionSort.Manual.ordered(hub.sessionList.sessions)
        hub.sessionList.move(nextGroup, fromIndex = 0, toIndex = 2)
        assertEquals(
            listOf("b", "a", "c"),
            SessionSort.Manual.ordered(hub.sessionList.sessions).map { it.id },
        )
        assertTrue(movedCalls[1].third)
    }

    @Test
    fun setSortUpdatesProjectionWithoutWritingZetaXml() {
        val hub = Fixtures.readyHub(app)
        assertEquals(SessionSort.Replied, hub.sessionList.sort)
        hub.sessionList.setSort(SessionSort.Created)
        assertEquals(SessionSort.Created, hub.sessionList.sort)
        assertEquals(null, hub.settings.snapshot()["sessionSort"])
    }
}
