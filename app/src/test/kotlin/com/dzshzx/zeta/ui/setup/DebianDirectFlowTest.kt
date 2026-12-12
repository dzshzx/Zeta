package com.dzshzx.zeta.ui.setup

import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.ssh.DebianDirectMigration.Outcome
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.job
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class DebianDirectFlowTest {
    private val scope = CoroutineScope(Job() + Dispatchers.Unconfined)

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

    private fun settled() = runBlocking { scope.coroutineContext.job.settle() }

    @Test
    fun readyGoesStraightThrough() {
        val flow = flow(readyOutcome)
        flow.start("host")
        settled()
        assertEquals(listOf(Probed("host", null, emptyMap())), probed)
        assertEquals(listOf(readyOutcome), ready)
        assertFalse(flow.busy)
    }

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
