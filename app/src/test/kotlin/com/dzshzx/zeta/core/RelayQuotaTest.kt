package com.dzshzx.zeta.core

import android.app.Application
import android.content.Context
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubAccountsPatch
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.ui.Fixtures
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

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class RelayQuotaTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val hostA = RemoteHost("r-alpha", "Alpha", "me@127.0.0.1:22", "/home/a", "/home/a")
    private val backendA = hostA.id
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
            DeviceSettingsStore(settings = Settings.of(app)).also {
                it.updateRemoteHosts(listOf(hostA, Fixtures.workstation))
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
            val local = h.accounts.quota(backendA)
            val far = h.accounts.quota(remote)
            assertSame(far, h.accounts.quota(remote))
            assertNotSame(local, far)
            assertNotSame(h.accounts.accounts(backendA), h.accounts.accounts(remote))
            local.received(view(plan = "Max"), "")
            far.received(view(plan = "Team"), "")
            assertTrue(local.subscribed)
            assertEquals("Max", local.view?.plan)
            assertEquals("Team", far.view?.plan)

            local.received(null, "gw")
            assertEquals("gw", local.relay)
            assertFalse(local.subscribed)
            assertNull(local.view)
            assertTrue(far.subscribed)
            assertNotNull(far.view)
            harness().use { reopened ->
                assertNull(reopened.accounts.quota(backendA).relay)
                assertNull(reopened.accounts.quota(backendA).view)
                assertNull(reopened.accounts.quota(remote).view)
            }
            assertTrue(app.getSharedPreferences("quota", Context.MODE_PRIVATE).all.isEmpty())

            local.received(view(), "gw")
            assertNull(local.view)

            local.received(view(plan = "Max"), "")
            assertTrue(local.subscribed)
            assertNull(local.relay)
            assertEquals("Max", local.view?.plan)

            far.forget()
            assertNull(far.view)
            assertEquals("Max", local.view?.plan)
            local.received(null)
            assertNull(local.view)
        }
    }

    @Test
    fun applyHubPatchFollowsTheHubView() {
        harness().use { h ->
            val quota = h.accounts.quota(backendA)
            quota.applyHubPatch(patch(view(refreshing = true)))
            assertEquals("Max", quota.view?.plan)
            assertTrue(quota.refreshing)

            quota.applyHubPatch(patch(null))
            assertNull(quota.view)
            assertFalse(quota.refreshing)
        }
    }

    @Test
    fun loginEndedFollowsHubAndClears() {
        harness().use { h ->
            val quota = h.accounts.quota(backendA)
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

    @Test
    fun refreshAsksNothingWhileOnARelay() {
        harness().use { h ->
            val quota = h.accounts.quota(backendA)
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
