package com.dzshzx.zeta.core

import android.app.Application
import android.content.Context
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubAccountsPatch
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 在用中转时没有订阅额度：「是不是订阅」只看中枢给的 relay，仅保存在各台设备内存里的 [QuotaService.relay] 中。是中转时不显示额度，
 * 也不向中枢要额度；换回账号恢复；中枢说不显示额度时清掉旧的。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class RelayQuotaTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val remote = Fixtures.workstation.id

    private class Harness(
        val accounts: AccountsStore,
        val bridge: HubBridge,
        val transport: InMemoryHubTransport,
    ) : AutoCloseable {
        fun flush() {
            bridge.flush()
            shadowOf(Looper.getMainLooper()).idle()
        }

        override fun close() {
            bridge.close()
            transport.shutdown()
        }
    }

    private fun harness(): Harness {
        val transport = InMemoryHubTransport()
        val deviceSettings =
            DeviceSettingsStore(settings = Settings.of(app), isLocalDebianReady = { true }).also {
                it.updateRemoteHosts(listOf(Fixtures.workstation))
            }
        lateinit var bridge: HubBridge
        val accounts = AccountsStore(deviceSettings = deviceSettings, bridgeProvider = { bridge })
        bridge =
            HubBridge(
                deviceSettings = deviceSettings,
                accounts = accounts,
                isForeground = { true },
            ) {
                transport
            }
        bridge.bindClient(transport)
        return Harness(accounts, bridge, transport)
    }

    private fun view(
        plan: String = "Max",
        loginEnded: Boolean = false,
        refreshing: Boolean = false,
    ) =
        QuotaView(
            plan = plan,
            loginEnded = loginEnded,
            windows = listOf(QuotaWindow("5 小时", "42%", 0.42, QuotaSeverity.Normal)),
            footnote = "刚刚更新",
            refreshing = refreshing,
        )

    private fun patch(quota: QuotaView?, relay: String? = null) =
        HubAccountsPatch(
            loaded = true,
            state = null,
            working = null,
            problem = null,
            loginUrl = null,
            loginNotice = null,
            relay = relay,
            quota = quota,
        )

    @Test
    fun relayFromTheHubHidesQuotaPerHostAndAccountComesBack() {
        harness().use { h ->
            val local = h.accounts.quota(Backends.LOCAL)
            val far = h.accounts.quota(remote)
            assertSame(far, h.accounts.quota(remote))
            assertNotSame(local, far)
            assertNotSame(h.accounts.accounts(Backends.LOCAL), h.accounts.accounts(remote))
            local.received(view(plan = "Max"), "")
            far.received(view(plan = "Team"), "")
            assertTrue(local.subscribed)
            assertEquals("Max", local.view?.plan)
            assertEquals("Team", far.view?.plan)

            // 中枢说在用中转：内存里的额度清掉，另一台不受影响
            local.received(null, "gw")
            assertEquals("gw", local.relay)
            assertFalse(local.subscribed)
            assertNull(local.view)
            assertTrue(far.subscribed)
            assertNotNull(far.view)
            // 不在本地存盘：重开应用后不带旧的中转或额度
            harness().use { reopened ->
                assertNull(reopened.accounts.quota(Backends.LOCAL).relay)
                assertNull(reopened.accounts.quota(Backends.LOCAL).view)
                assertNull(reopened.accounts.quota(remote).view)
            }
            assertTrue(app.getSharedPreferences("quota", Context.MODE_PRIVATE).all.isEmpty())

            // 在用中转时推来的额度也不收（中枢不会这么推，这里固定只看 relay）
            local.received(view(), "gw")
            assertNull(local.view)

            // 换回账号：relay 为空串，额度照常
            local.received(view(plan = "Max"), "")
            assertTrue(local.subscribed)
            assertNull(local.relay)
            assertEquals("Max", local.view?.plan)

            // 一台换号或清理时只清本台，另一台保留；中枢说不显示额度时也清掉内存里的旧值
            far.forget()
            assertNull(far.view)
            assertEquals("Max", local.view?.plan)
            local.received(null)
            assertNull(local.view)
        }
    }

    /** 中枢说不显示额度时清掉内存里的旧额度，不留上一账号或退出前的旧数；刷新中跟着中枢说的。 */
    @Test
    fun applyHubPatchFollowsTheHubView() {
        harness().use { h ->
            val quota = h.accounts.quota(Backends.LOCAL)
            quota.applyHubPatch(patch(view(refreshing = true)))
            assertEquals("Max", quota.view?.plan)
            assertTrue(quota.refreshing)

            quota.applyHubPatch(patch(null))
            assertNull(quota.view)
            assertFalse(quota.refreshing)
        }
    }

    /** 中枢说在用的登录已失效：额度那里只说中枢写好的一句；登录恢复、换号、换到中转时不再算数。 */
    @Test
    fun loginEndedFollowsHubAndClears() {
        harness().use { h ->
            val quota = h.accounts.quota(Backends.LOCAL)
            val ended = QuotaView(loginEnded = true, footnote = "登录已失效")

            quota.applyHubPatch(patch(ended))
            assertTrue(quota.loginEnded)
            assertEquals("登录已失效", quota.unavailableNote)
            quota.applyHubPatch(patch(view()))
            assertFalse(quota.loginEnded)
            assertNull(quota.unavailableNote)

            quota.applyHubPatch(patch(ended))
            quota.forget()
            assertFalse(quota.loginEnded)

            quota.applyHubPatch(patch(ended))
            quota.applyHubPatch(patch(ended, relay = "deepseek"))
            assertFalse(quota.loginEnded)
        }
    }

    /** 刷新、重读：订阅账号时会经中枢桥接去做；在用中转时一步也不做。 */
    @Test
    fun refreshAsksNothingWhileOnARelay() {
        harness().use { h ->
            val quota = h.accounts.quota(Backends.LOCAL)
            try {
                quota.noteRelay("gw")
                quota.refresh(force = true)
                quota.reread()
                h.flush()
                assertEquals("在用中转时不该去问额度", 0, h.transport.calls("accounts.refresh").size)
                assertEquals("在用中转时不该重读额度", 0, h.transport.calls("accounts").size)

                quota.noteRelay(null)
                quota.refresh(force = true)
                h.flush()
                assertEquals("换回账号后该去问额度", 1, h.transport.calls("accounts.refresh").size)
                val readsBeforeReread = h.transport.calls("accounts").size
                quota.reread()
                h.flush()
                assertEquals(
                    "换回账号后该重读额度",
                    readsBeforeReread + 1,
                    h.transport.calls("accounts").size,
                )
            } finally {
                quota.close()
            }
        }
    }
}
