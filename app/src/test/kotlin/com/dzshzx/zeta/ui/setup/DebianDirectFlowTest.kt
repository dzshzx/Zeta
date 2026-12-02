package com.dzshzx.zeta.ui.setup

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.ssh.DebianDirectMigration.Outcome
import com.dzshzx.zeta.shots.Fixtures
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.job
import kotlinx.coroutines.joinAll
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 从 Debian 的 SSH 配置建立直连：探测、确认主机指纹、输入口令一步步往下走，每一步带上前面确认过的指纹和输入过的口令； 取消时这些都丢掉；走不通时按调用方给不给改走 Debian
 * 的退路，问一句或说一声。探测换成假的。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class DebianDirectFlowTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val scope = CoroutineScope(Job() + Dispatchers.Unconfined)

    /** 一次探测收到的：目标、确认过的主机公钥、口令。 */
    private data class Probed(
        val target: String,
        val accept: String?,
        val secrets: Map<String, String>,
    )

    private val probed = java.util.Collections.synchronizedList(mutableListOf<Probed>())
    private val ready = mutableListOf<Outcome.Ready>()
    private val fallbacks = mutableListOf<String>()
    private val notices = mutableListOf<String>()

    private val readyOutcome =
        Outcome.Ready(
            "root@host",
            RemoteHosts.Probe.Ok(home = "/root", claude = "", system = ""),
            keyId = null,
        )
    private val trust =
        Outcome.ConfirmTrust("root@host", "KEY", mismatch = false, knownFingerprints = emptyList())
    private val passphrase = Outcome.NeedsPassphrase("k1", "id_ed25519")

    private fun flow(
        vararg outcomes: Outcome,
        fallback: Boolean = true,
        gate: CountDownLatch? = null,
    ): DebianDirectFlow {
        val queue = ArrayDeque(outcomes.toList())
        return DebianDirectFlow(
            hub = Fixtures.readyHub(app),
            scope = scope,
            allowDebianFallback = fallback,
            onReady = { ready += it },
            onFallbackDebian = { fallbacks += it },
            onNotice = { title, _ -> notices += title },
            probe = { target, accept, secrets ->
                probed += Probed(target, accept, secrets.toMap())
                gate?.await(5, TimeUnit.SECONDS)
                queue.removeFirst()
            },
        )
    }

    /** 等这次探测和它之后的处理都做完（探测在 IO 线程上）。 */
    private fun settled() = runBlocking { scope.coroutineContext.job.children.toList().joinAll() }

    @Test
    fun readyGoesStraightThrough() {
        val flow = flow(readyOutcome)
        flow.start("host")
        settled()
        assertEquals(listOf(Probed("host", null, emptyMap())), probed)
        assertEquals(listOf(readyOutcome), ready)
        assertFalse(flow.busy)
    }

    /** 确认指纹后再探测时带上它；再要口令时，口令和确认过的指纹一起带上；输入框随即清空。 */
    @Test
    fun eachStepCarriesWhatWasConfirmedBefore() {
        val flow = flow(trust, passphrase, readyOutcome)
        flow.start("host")
        settled()
        assertEquals(trust, flow.trustConfirm)

        flow.confirmTrust()
        settled()
        assertNull(flow.trustConfirm)
        assertEquals(passphrase, flow.passphrasePrompt)

        flow.passphraseDraft = "secret"
        flow.submitPassphrase()
        settled()
        assertEquals(
            listOf(
                Probed("host", null, emptyMap()),
                Probed("host", "KEY", emptyMap()),
                Probed("host", "KEY", mapOf("k1" to "secret")),
            ),
            probed,
        )
        assertEquals("", flow.passphraseDraft)
        assertEquals(listOf(readyOutcome), ready)
    }

    /** 不信任这个指纹：不再探测，之后点确认也没有反应；放弃输入口令时输入框清空。 */
    @Test
    fun dismissingStopsTheFlow() {
        val flow = flow(passphrase, trust)
        flow.start("host")
        settled()
        flow.passphraseDraft = "typed"
        flow.dismissPassphrase()
        assertNull(flow.passphrasePrompt)
        assertEquals("", flow.passphraseDraft)

        flow.start("host")
        settled()
        flow.dismissTrust()
        flow.confirmTrust()
        settled()
        assertEquals(2, probed.size)
        assertNull(flow.trustConfirm)
        assertTrue(ready.isEmpty())
    }

    /** 探测还没回来时再点开始不会再探一次。 */
    @Test
    fun startWhileProbingIsIgnored() {
        val gate = CountDownLatch(1)
        val flow = flow(readyOutcome, gate = gate)
        flow.start("host")
        assertTrue(flow.busy)
        flow.start("other")
        gate.countDown()
        settled()
        assertEquals(listOf("host"), probed.map { it.target })
        assertFalse(flow.busy)
    }

    /** 走不通（要跳板机，或连不上）：给了退路时问要不要改走 Debian，确认后交回目标；没给退路时只说一声。 */
    @Test
    fun deadEndsOfferTheDebianFallbackOrANotice() {
        val asking = flow(Outcome.UnsupportedProxy("ProxyJump bastion"), Outcome.Failed("超时"))
        asking.start("host")
        settled()
        assertEquals("host", asking.fallbackPrompt?.targetOrAlias)
        asking.confirmFallbackDebian()
        assertEquals(listOf("host"), fallbacks)
        assertNull(asking.fallbackPrompt)

        asking.start("host")
        settled()
        assertEquals("host", asking.fallbackPrompt?.targetOrAlias)
        asking.dismissFallbackDebian()
        assertEquals("放弃了就不改走 Debian", listOf("host"), fallbacks)

        val telling =
            flow(
                Outcome.UnsupportedProxy("ProxyJump bastion"),
                Outcome.Failed("超时"),
                fallback = false,
            )
        telling.start("host")
        settled()
        telling.start("host")
        settled()
        assertNull(telling.fallbackPrompt)
        assertEquals(2, notices.size)
        assertEquals(listOf("host"), fallbacks)
    }
}
