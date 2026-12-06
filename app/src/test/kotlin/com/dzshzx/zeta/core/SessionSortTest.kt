package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.SessionMoveParamsWire
import com.dzshzx.zeta.core.hub.wire.SessionRefWire
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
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
        val transport = InMemoryHubTransport()
        val settings = Settings.of(app)
        val deviceSettings = DeviceSettingsStore(settings = settings, isLocalDebianReady = { true })
        val sessionList = SessionList(deviceSettings = deviceSettings)
        val bridge =
            HubBridge(deviceSettings = deviceSettings, sessionList = sessionList) { transport }
        bridge.bindClient(transport)
        bridge.start()
        bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        sessionList.attachHubBridge(bridge)
        try {
            // 中枢推来的已经排好；置顶的 p 不提前，夹在中间
            val b = session("b")
            val p = session("p")
            val a = session("a")
            val c = session("c")
            sessionList.listed(listOf(b, p, a, c))
            sessionList.setSort(SessionSort.Manual)

            sessionList.move(listOf(b, a, c), fromIndex = 2, toIndex = 0)
            bridge.flush()
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(listOf("c", "b", "p", "a"), sessionList.sessions.map { it.id })
            val firstMove =
                HubWireJson.decode(
                    SessionMoveParamsWire.serializer(),
                    transport.calls("move").single().params,
                    "move",
                )
            assertEquals(
                SessionMoveParamsWire(
                    Backends.LOCAL,
                    "c",
                    SessionRefWire(Backends.LOCAL, "b"),
                    false,
                ),
                firstMove,
            )

            sessionList.move(listOf(c, b, a), fromIndex = 0, toIndex = 2)
            bridge.flush()
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(listOf("b", "p", "a", "c"), sessionList.sessions.map { it.id })
            val secondMove =
                HubWireJson.decode(
                    SessionMoveParamsWire.serializer(),
                    transport.calls("move").last().params,
                    "move",
                )
            assertEquals(
                SessionMoveParamsWire(
                    Backends.LOCAL,
                    "c",
                    SessionRefWire(Backends.LOCAL, "a"),
                    true,
                ),
                secondMove,
            )
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }

    @Test
    fun setSortUpdatesProjectionWithoutWritingZetaXml() {
        val settings = Settings.of(app)
        val deviceSettings = DeviceSettingsStore(settings = settings, isLocalDebianReady = { true })
        val sessionList = SessionList(deviceSettings = deviceSettings)
        assertEquals(SessionSort.Replied, sessionList.sort)
        sessionList.setSort(SessionSort.Created)
        assertEquals(SessionSort.Created, sessionList.sort)
        assertEquals(null, settings.snapshot()["sessionSort"])
    }
}
