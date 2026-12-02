package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.hub.FakeSessionBridge
import com.dzshzx.zeta.core.hub.SessionRef
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 侧栏的三种排法（[SessionSort]）：存的值，以及手动拖动时本地先挪位置、经中枢 `move` 改位置（新位置由中枢算）。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class SessionSortTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun session(id: String, backend: String = Backends.LOCAL) =
        SessionSummary(id, "/p/$id.jsonl", "/w", id, "", 1, backend = backend)

    @Test
    fun storedKeysMapBackAndUnknownIsTheDefault() {
        assertEquals(SessionSort.Replied, SessionSort.Default)
        assertEquals(SessionSort.Created, SessionSort.of("created"))
        assertEquals(SessionSort.Replied, SessionSort.of("replied"))
        assertEquals(SessionSort.Manual, SessionSort.of("manual"))
        assertEquals(SessionSort.Replied, SessionSort.of(null))
        assertEquals(SessionSort.Replied, SessionSort.of("rank"))
    }

    @Test
    fun movedNextToPlacesAboveOrBelowTheTarget() {
        val list = listOf(session("a"), session("b"), session("c"), session("d", backend = "r1"))
        fun ids(next: List<SessionSummary>) = next.joinToString(" ") { it.id }
        assertEquals("c a b d", ids(list.movedNextTo("c", "a", below = false)))
        assertEquals("b c a d", ids(list.movedNextTo("a", "c", below = true)))
        assertEquals("a b c d", ids(list.movedNextTo("r1/d", "c", below = true)))
        assertEquals("a b c d", ids(list.movedNextTo("x", "a", below = false)))
    }

    @Test
    fun sessionListMoveReordersLocallyAndCallsBridge() {
        val hub = Fixtures.readyHub(app)
        val movedCalls = mutableListOf<Triple<SessionRef, SessionRef, Boolean>>()
        val bridge =
            object : FakeSessionBridge(hub.sessionList) {
                override fun move(session: SessionRef, target: SessionRef, below: Boolean) {
                    movedCalls += Triple(session, target, below)
                }
            }
        hub.sessionList.attachHubBridge(bridge)
        // 中枢推来的已经排好；置顶的 p 不提前，夹在中间
        val b = session("b")
        val p = session("p")
        val a = session("a")
        val c = session("c")
        hub.sessionList.listed(listOf(b, p, a, c))
        hub.sessionList.setSort(SessionSort.Manual)

        hub.sessionList.move(listOf(b, a, c), fromIndex = 2, toIndex = 0)
        assertEquals(listOf("c", "b", "p", "a"), hub.sessionList.sessions.map { it.id })
        assertEquals(
            Triple(SessionRef(Backends.LOCAL, "c"), SessionRef(Backends.LOCAL, "b"), false),
            movedCalls.single(),
        )

        hub.sessionList.move(listOf(c, b, a), fromIndex = 0, toIndex = 2)
        assertEquals(listOf("b", "p", "a", "c"), hub.sessionList.sessions.map { it.id })
        assertEquals(
            Triple(SessionRef(Backends.LOCAL, "c"), SessionRef(Backends.LOCAL, "a"), true),
            movedCalls.last(),
        )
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
