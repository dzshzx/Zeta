package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.hub.FakeDeviceBridge
import com.dzshzx.zeta.core.hub.HubCallRejected
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.shots.Fixtures
import java.util.concurrent.CopyOnWriteArrayList
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** v0.7.30 及更早版本存在 `zeta.xml` 的本机自定义名迁进中枢（[LegacyLocalName]）。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class LegacyLocalNameTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun prefsWith(name: String?): PrefStore =
        SharedPrefStore(app, "legacy-name-test").also {
            it.edit()
                .apply {
                    if (name == null) remove(LegacyLocalName.KEY)
                    else putString(LegacyLocalName.KEY, name)
                }
                .commit()
        }

    @Test
    fun legacyNameMovesIntoHubAndKeyIsDropped() {
        val prefs = prefsWith(" 我的手机 ")
        val renamed = mutableListOf<String>()
        val outcome =
            LegacyLocalName.migrate(prefs, hubName = null) {
                renamed += it
                Result.success(Unit)
            }
        assertEquals(LegacyLocalName.Outcome.Moved, outcome)
        assertEquals(listOf("我的手机"), renamed)
        assertFalse(prefs.contains(LegacyLocalName.KEY))
    }

    @Test
    fun hubNameWinsAndKeyIsDropped() {
        val prefs = prefsWith("旧名字")
        val outcome =
            LegacyLocalName.migrate(prefs, hubName = "升级后起的名") {
                error("中枢已有名字时不该改名")
            }
        assertEquals(LegacyLocalName.Outcome.HubHasName, outcome)
        assertFalse(prefs.contains(LegacyLocalName.KEY))
    }

    @Test
    fun unreachableHubKeepsKeyForNextStart() {
        val prefs = prefsWith("我的手机")
        val outcome =
            LegacyLocalName.migrate(prefs, hubName = null) {
                Result.failure(HubException("zeta-hub unavailable"))
            }
        assertEquals(LegacyLocalName.Outcome.Retry, outcome)
        assertTrue(prefs.contains(LegacyLocalName.KEY))
    }

    @Test
    fun rejectedNameIsDroppedSoItIsNotRetriedForever() {
        val prefs = prefsWith("和电脑重名")
        val outcome =
            LegacyLocalName.migrate(prefs, hubName = null) {
                Result.failure(HubCallRejected("A device named “和电脑重名” already exists"))
            }
        assertEquals(LegacyLocalName.Outcome.Rejected, outcome)
        assertFalse(prefs.contains(LegacyLocalName.KEY))
    }

    @Test
    fun firstDeviceSnapshotRunsMigrationOnce() {
        val hub = Fixtures.readyHub(app)
        val prefs = SharedPrefStore(app, Settings.FILE)
        prefs.edit().putString(LegacyLocalName.KEY, "我的手机").commit()
        val renamed = CopyOnWriteArrayList<Pair<String, String>>()
        hub.attachDeviceBridge(
            object : FakeDeviceBridge() {
                override fun renameDeviceSync(id: String, name: String): Result<Unit> {
                    renamed += id to name
                    return Result.success(Unit)
                }
            },
        )
        val snapshot =
            HubDevicesPatch(full = true, remoteHosts = emptyList(), localNameUpdated = true)
        hub.applyHubDevices(snapshot)
        assertTrue(waitUntil(10) { !prefs.contains(LegacyLocalName.KEY) })
        assertEquals(listOf(Backends.LOCAL to "我的手机"), renamed.toList())
        // 同一进程里再来一份快照不再迁
        prefs.edit().putString(LegacyLocalName.KEY, "又一个").commit()
        hub.applyHubDevices(snapshot)
        joinThreadsNamed("zeta-legacy-local-name")
        assertEquals(1, renamed.size)
        prefs.edit().remove(LegacyLocalName.KEY).commit()
    }

    @Test
    fun nothingToMigrateWithoutKey() {
        val prefs = prefsWith(null)
        val outcome = LegacyLocalName.migrate(prefs, hubName = null) { error("不该改名") }
        assertEquals(LegacyLocalName.Outcome.None, outcome)
    }
}
