package com.dzshzx.zeta.core

import android.app.Application
import android.content.Context
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.hub.HubAccountsPatch
import com.dzshzx.zeta.shots.Fixtures
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 在用中转时没有订阅额度：「是不是订阅」只看核心给的 relay（quota.snapshot 推送、quota.usage 的结果，账号页换好后的 accounts.list），
 * 仅保存在各台设备内存里的 [QuotaService.relay] 中。是中转时不显示额度，也不向中枢要额度；换回账号恢复；中枢推来空快照时清掉旧快照。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class RelayQuotaTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val remote = Fixtures.workstation.id

    private fun hub(): ConversationHub =
        Fixtures.readyHub(app).also { it.updateRemoteHosts(listOf(Fixtures.workstation)) }

    private fun snapshot() =
        Json.parseToJsonElement(
            """{"windows":[{"kind":"session","group":"session","used":0.42,"severity":"normal","label":"5 小时"}],
            "subscription":"max","updatedAt":"2026-11-18T07:00:00Z"}""",
        ) as JsonObject

    @Test
    fun relayFromTheCoreHidesQuotaPerHostAndAccountComesBack() {
        val hub = hub()
        val local = hub.quota(Backends.LOCAL)
        val far = hub.quota(remote)
        local.received(snapshot(), "")
        far.received(snapshot(), "")
        assertTrue(local.subscribed)

        // 核心推来在用中转：内存里的额度清掉，另一台不受影响
        local.received(null, "gw")
        assertEquals("gw", local.relay)
        assertFalse(local.subscribed)
        assertNull(local.snapshot)
        assertTrue(far.subscribed)
        assertNotNull(far.snapshot)
        // 不在本地存盘：重开应用后不带旧的中转或额度快照
        val reopened = hub()
        assertNull(reopened.quota(Backends.LOCAL).relay)
        assertNull(reopened.quota(Backends.LOCAL).snapshot)
        assertNull(reopened.quota(remote).snapshot)
        assertTrue(app.getSharedPreferences("quota", Context.MODE_PRIVATE).all.isEmpty())

        // 在用中转时推来的额度也不收（核心不会这么推，这里固定只看 relay）
        local.received(snapshot(), "gw")
        assertNull(local.snapshot)

        // 换回账号：relay 为空串，额度照常
        local.received(snapshot(), "")
        assertTrue(local.subscribed)
        assertNull(local.relay)
        assertEquals("max", local.snapshot?.subscription)
    }

    /** 中枢推来空快照时清掉内存里的旧快照，不留上一账号或退出前的旧数，也不写本机缓存。 */
    @Test
    fun applyHubPatchClearsInMemorySnapshotWhenNull() {
        val hub = hub()
        val quota = hub.quota(Backends.LOCAL)
        val snap = Quota.fromCore(snapshot())!!

        quota.applyHubPatch(
            HubAccountsPatch(
                loaded = true,
                state = null,
                working = null,
                problem = null,
                loginUrl = null,
                loginNotice = null,
                relay = null,
                quotaSnapshot = snap,
                quotaRefreshing = false,
                quotaError = null,
            ),
        )
        assertEquals("max", quota.snapshot?.subscription)
        assertNull(hub().quota(Backends.LOCAL).snapshot)
        assertTrue(app.getSharedPreferences("quota", Context.MODE_PRIVATE).all.isEmpty())

        quota.applyHubPatch(
            HubAccountsPatch(
                loaded = true,
                state = null,
                working = null,
                problem = null,
                loginUrl = null,
                loginNotice = null,
                relay = null,
                quotaSnapshot = null,
                quotaRefreshing = true,
                quotaError = "refreshing",
            ),
        )
        assertNull(quota.snapshot)
        assertTrue(quota.refreshing)
        assertEquals("refreshing", quota.error)
    }

    /** 中枢说在用的登录已失效：额度服务记下；登录恢复、换号、换到中转时不再算数。 */
    @Test
    fun loginEndedFollowsHubAndClears() {
        val quota = hub().quota(Backends.LOCAL)
        fun patch(ended: Boolean, relay: String? = null) =
            HubAccountsPatch(
                loaded = true,
                state = null,
                working = null,
                problem = null,
                loginUrl = null,
                loginNotice = null,
                relay = relay,
                quotaSnapshot = null,
                quotaRefreshing = false,
                quotaError = null,
                quotaLoginEnded = ended,
            )

        quota.applyHubPatch(patch(ended = true))
        assertTrue(quota.loginEnded)
        quota.applyHubPatch(patch(ended = false))
        assertFalse(quota.loginEnded)

        quota.applyHubPatch(patch(ended = true))
        quota.forget()
        assertFalse(quota.loginEnded)

        quota.applyHubPatch(patch(ended = true))
        quota.applyHubPatch(patch(ended = false, relay = "deepseek"))
        assertFalse(quota.loginEnded)
    }

    /** 刷新：订阅账号时会经中枢桥接去问额度；在用中转时一步也不做。 */
    @Test
    fun refreshAsksNothingWhileOnARelay() {
        val hub = hub()
        val bridge = FakeAccountsBridge()
        hub.attachAccountsBridge(bridge)
        val quota = hub.quota(Backends.LOCAL)
        try {
            quota.noteRelay("gw")
            quota.refresh(force = true)
            assertEquals("在用中转时不该去问额度", 0, bridge.refreshQuotaCalls)
            assertNull(quota.error)

            quota.noteRelay(null)
            quota.refresh(force = true)
            assertEquals("换回账号后该去问额度", 1, bridge.refreshQuotaCalls)
        } finally {
            quota.close()
        }
    }
}
