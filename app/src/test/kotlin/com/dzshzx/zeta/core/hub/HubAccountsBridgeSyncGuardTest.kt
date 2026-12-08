package com.dzshzx.zeta.core.hub

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.AccountsStore
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.awaitMain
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

/**
 * 验证 [HubAccountsOps] 的前后台门控与显式 `accounts_changed` 过滤：
 * - 前台下，仅含 `chat` / `sessions` / `background` 或无载荷（如 `last_activity` 被剥离）的无关增量不会触发 `accounts` RPC；
 * - 携带 `accounts_changed: true`（无论单独还是与 `chat` 合并）或 `devices` 的增量立刻同步；
 * - 退后台时跳过全部被动同步（含仅经 `AccountService.refresh` 加入、未建 `QuotaService` 的目标），回前台再补同步。
 */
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
        transport = InMemoryHubTransport(initialSeq = 1L)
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

        // 连续到达对话、会话列表与无载荷（如 last_activity 剥离）增量：不触发任何 accounts RPC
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

        // 中枢显式标记 accounts_changed -> 立刻同步
        currentEmail = "b@example.com"
        emitDelta("""{"accounts_changed":true}""")
        drainAll()
        assertTrue("accounts_changed 增量应触发 accounts RPC", accountsCallCount() > beforeStreaming)
        awaitMain(5_000L) {
            accounts.accounts(Backends.LOCAL).state?.current?.email == "b@example.com"
        }

        // devices 增量 -> 立刻同步
        val beforeDevices = accountsCallCount()
        emitDelta("""{"devices":[]}""")
        drainAll()
        assertTrue("devices 增量应触发 accounts RPC", accountsCallCount() > beforeDevices)
    }

    @Test
    fun foregroundCoalescedAccountsAndChatDeltaSyncsImmediately() {
        setForeground(true)
        refreshLocalAccountAndWait()
        drainAll()

        // 账号/被动额度刷新与对话流式更新在同一增量合并：accounts_changed=true 立即触发同步，无需定时器
        currentEmail = "b@example.com"
        val beforeCoalesced = accountsCallCount()
        emitDelta("""{"conversations":[{"conv_id":"c1","busy":true}],"accounts_changed":true}""")
        drainAll()
        assertTrue(
            "合并的 accounts_changed+conversations 增量应立即拉取 accounts",
            accountsCallCount() > beforeCoalesced,
        )
        awaitMain(5_000L) {
            accounts.accounts(Backends.LOCAL).state?.current?.email == "b@example.com"
        }

        // 后续纯对话增量不再触发 accounts RPC
        val afterSynced = accountsCallCount()
        emitDelta("""{"conversations":[{"conv_id":"c1","busy":true}]}""")
        emitDelta("""{"conversations":[{"conv_id":"c1","busy":true}]}""")
        advanceAndFlush(3_000L)
        assertEquals("后续纯对话增量不应触发 accounts RPC", afterSynced, accountsCallCount())
    }

    @Test
    fun backgroundBlocksNonQuotaWatchedTargetsUntilForeground() {
        setForeground(true)
        // 只调 AccountService.refresh，不创建 QuotaService
        refreshLocalAccountAndWait()
        drainAll()

        setForeground(false)
        val afterBackground = accountsCallCount()

        // 退后台后即使收到 accounts_changed 或 devices 增量，也不触发任何 accounts RPC
        currentEmail = "after-bg@example.com"
        emitDelta("""{"accounts_changed":true}""")
        emitDelta("""{"devices":[]}""")
        advanceAndFlush(3_000L)
        assertEquals(
            "退后台后不得对未建 QuotaService 的 watched 目标继续拉 accounts RPC",
            afterBackground,
            accountsCallCount(),
        )

        // 回到前台立刻对 watched 补同步
        setForeground(true)
        drainAll()
        assertTrue("回到前台应对 watched 补同步", accountsCallCount() > afterBackground)
        awaitMain(5_000L) {
            accounts.accounts(Backends.LOCAL).state?.current?.email == "after-bg@example.com"
        }
    }

    @Test
    fun coldBackgroundRefreshCompletesWithoutStartingPassiveBackgroundSync() {
        // 冷启动默认在后台（foreground == false）
        assertEquals(false, foreground)
        refreshLocalAccountAndWait()
        drainAll()

        val afterRefresh = accountsCallCount()
        emitDelta("""{"accounts_changed":true}""")
        emitDelta("""{"devices":[]}""")
        advanceAndFlush(3_000L)
        assertEquals("冷启动后台态不应被动同步 accounts RPC", afterRefresh, accountsCallCount())
    }

    private fun setForeground(value: Boolean) {
        foreground = value
        accounts.onForegroundChanged(value)
    }

    private fun refreshLocalAccountAndWait() {
        val done = AtomicBoolean(false)
        accounts.accounts(Backends.LOCAL).refresh { done.set(true) }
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
