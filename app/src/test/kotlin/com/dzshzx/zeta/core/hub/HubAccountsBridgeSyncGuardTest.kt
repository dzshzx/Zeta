package com.dzshzx.zeta.core.hub

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.AccountsStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.updateRemoteHosts
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubAccountsBridgeSyncGuardTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private lateinit var transport: InMemoryHubTransport
    private lateinit var accounts: AccountsStore
    private lateinit var bridge: HubBridge
    @Volatile private var foreground = false
    @Volatile private var currentEmail = "a@example.com"

    @Before
    fun setUp() {
        foreground = false
        currentEmail = "a@example.com"
        transport =
            InMemoryHubTransport(initialSeq = 1L)
                .setSnapshot(
                    com.dzshzx.zeta.core.hub.wire.StateWire(
                        seq = 1L,
                        backend = "r-1",
                        devices =
                            listOf(
                                com.dzshzx.zeta.core.hub.wire.DeviceWire(
                                    id = "r-1",
                                    customName = "工作站",
                                    target = "me@dev-box",
                                    home = "/home/u",
                                    defaultCwd = "/home/u",
                                ),
                            ),
                    ),
                )
        transport.onCall("accounts") { settledAccountsReply(currentEmail) }
        val deviceSettings =
            DeviceSettingsStore(settings = Settings.of(app), bridgeProvider = { bridge })
        accounts = AccountsStore(deviceSettings = deviceSettings, bridgeProvider = { bridge })
        bridge =
            HubBridge(
                deviceSettings = deviceSettings,
                accounts = accounts,
                isForeground = { foreground },
            ) {
                transport
            }
        bridge.bindClient(transport)
        deviceSettings.updateRemoteHosts(
            listOf(
                com.dzshzx.zeta.core.RemoteHost(
                    "r-1",
                    "工作站",
                    "me@dev-box",
                    "/home/u",
                    "/home/u",
                ),
            ),
        )
    }

    @After
    fun tearDown() {
        runCatching { bridge.close() }
        runCatching { transport.shutdown() }
    }

    @Test
    fun foregroundSkipsUnrelatedStreamingDeltasAndSyncsAccountDeltas() {
        setForeground(true)
        refreshLocalAccountAndWait()
        drainAll()

        val beforeStreaming = accountsCallCount()
        emitDelta("""{"conversations":[{"conv_id":"c1","busy":true}]}""")
        emitDelta("""{"sessions":[]}""")
        emitDelta("""{"conversations":[{"conv_id":"c2","busy":true}]}""")
        emitDelta("{}")
        advanceAndFlush(3_000L)
        assertEquals(
            "前台下无关或空载荷增量不应触发 accounts RPC",
            beforeStreaming,
            accountsCallCount(),
        )

        currentEmail = "b@example.com"
        emitDelta("""{"accounts_changed":true}""")
        drainAll()
        assertTrue("accounts_changed 增量应触发 accounts RPC", accountsCallCount() > beforeStreaming)
        awaitMain(5_000L) {
            accounts.accounts("r-1").state?.current?.email == "b@example.com"
        }

        val beforeDevices = accountsCallCount()
        emitDelta("""{"devices":[{"id":"r-1","target":"me@dev-box","home":"/home/u"}]}""")
        drainAll()
        assertTrue("devices 增量应触发 accounts RPC", accountsCallCount() > beforeDevices)
    }

    @Test
    fun foregroundCoalescedAccountsAndChatDeltaSyncsImmediately() {
        setForeground(true)
        refreshLocalAccountAndWait()
        drainAll()

        currentEmail = "b@example.com"
        val beforeCoalesced = accountsCallCount()
        emitDelta("""{"conversations":[{"conv_id":"c1","busy":true}],"accounts_changed":true}""")
        drainAll()
        assertTrue(
            "合并的 accounts_changed+conversations 增量应立即拉取 accounts",
            accountsCallCount() > beforeCoalesced,
        )
        awaitMain(5_000L) {
            accounts.accounts("r-1").state?.current?.email == "b@example.com"
        }

        val afterSynced = accountsCallCount()
        emitDelta("""{"conversations":[{"conv_id":"c1","busy":true}]}""")
        emitDelta("""{"conversations":[{"conv_id":"c1","busy":true}]}""")
        advanceAndFlush(3_000L)
        assertEquals("后续纯对话增量不应触发 accounts RPC", afterSynced, accountsCallCount())
    }

    @Test
    fun backgroundBlocksNonQuotaWatchedTargetsUntilForeground() {
        setForeground(true)
        refreshLocalAccountAndWait()
        drainAll()

        setForeground(false)
        val afterBackground = accountsCallCount()

        currentEmail = "after-bg@example.com"
        emitDelta("""{"accounts_changed":true}""")
        emitDelta("""{"devices":[{"id":"r-1","target":"me@dev-box","home":"/home/u"}]}""")
        advanceAndFlush(3_000L)
        assertEquals(
            "退后台后不得对未建 QuotaService 的 watched 目标继续拉 accounts RPC",
            afterBackground,
            accountsCallCount(),
        )

        setForeground(true)
        drainAll()
        assertTrue("回到前台应对 watched 补同步", accountsCallCount() > afterBackground)
        awaitMain(5_000L) {
            accounts.accounts("r-1").state?.current?.email == "after-bg@example.com"
        }
    }

    @Test
    fun coldBackgroundRefreshCompletesWithoutStartingPassiveBackgroundSync() {
        assertEquals(false, foreground)
        refreshLocalAccountAndWait()
        drainAll()

        val afterRefresh = accountsCallCount()
        emitDelta("""{"accounts_changed":true}""")
        emitDelta("""{"devices":[{"id":"r-1","target":"me@dev-box","home":"/home/u"}]}""")
        advanceAndFlush(3_000L)
        assertEquals("冷启动后台态不应被动同步 accounts RPC", afterRefresh, accountsCallCount())
    }

    private fun setForeground(value: Boolean) {
        foreground = value
        accounts.onForegroundChanged(value)
    }

    private fun refreshLocalAccountAndWait() {
        val done = AtomicBoolean(false)
        accounts.accounts("r-1").refresh { done.set(true) }
        awaitMain(5_000L) { done.get() }
    }

    private fun emitDelta(extraFieldsJson: String) {
        val seq = transport.nextSeq()
        val extra = ZetaHubProtocol.parseObject(extraFieldsJson)
        val raw = buildJsonObject {
            put("seq", seq)
            put("base_seq", seq - 1L)
            put("full", false)
            for ((k, v) in extra) put(k, v)
        }
        transport.pushDelta(raw)
    }

    private fun drainAll() {
        bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
    }

    private fun advanceAndFlush(ms: Long) {
        bridge.flush()
        shadowOf(Looper.getMainLooper()).idleFor(ms, TimeUnit.MILLISECONDS)
        bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
    }

    private fun accountsCallCount(): Int = transport.calls("accounts").size

    private fun settledAccountsReply(email: String): JsonObject =
        ZetaHubProtocol.parseObject(
            """{"loaded":true,"reading":false,"working":"","problem":"","relay":"","accounts":[{"name":"claude","email":"$email","subscription":"max","current":true}],"relays":[]}""",
        )
}
