package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.ui.Fixtures
import java.time.LocalTime
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HostClaudeTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val hostA = Fixtures.workstation
    private val hostB = RemoteHost("r-second", "VPS", "me@127.0.0.1:2222", "/root", "/root")
    private val backendA = hostA.id
    private val backendB = hostB.id

    private fun newRuntime(): ZetaRuntime =
        testRuntime(
                app,
                transport = InMemoryHubTransport(),
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
            .also { it.deviceSettings.updateRemoteHosts(listOf(hostA, hostB)) }

    private fun task(id: String, backend: String) =
        ScheduledTask(
            id = id,
            name = id,
            prompt = "hi",
            rule = ScheduleRule.Daily(LocalTime.of(7, 5)),
            backend = backend,
        )

    private fun rule(id: String, backend: String) =
        NotifyRule(
            id = id,
            name = id,
            packageName = "com.example",
            appLabel = "例子",
            prompt = "hi",
            backend = backend,
        )

    @Test
    fun perHostClaudeLocalSettingsAreIsolated() {
        testDeviceHarness(app).use { h ->
            h.deviceSettings.updateRemoteHosts(listOf(hostA, hostB))
            h.deviceSettings.setLocalClaude(
                backendA,
                autoCompact = false,
                compactPercent = 70,
                autoTitle = false,
            )
            assertFalse(h.deviceSettings.claudeLocal(backendA).autoCompact)
            assertEquals(70, h.deviceSettings.claudeLocal(backendA).compactPercent)
            assertFalse(h.deviceSettings.claudeLocal(backendA).autoTitle)

            h.deviceSettings.setLocalClaude(
                backendB,
                autoCompact = true,
                clearCompactPercent = true,
                autoTitle = true,
            )
            assertTrue(h.deviceSettings.claudeLocal(backendB).autoCompact)
            assertNull(h.deviceSettings.claudeLocal(backendB).compactPercent)
            assertTrue(h.deviceSettings.claudeLocal(backendB).autoTitle)
            assertFalse(h.deviceSettings.claudeLocal(backendA).autoCompact)
            assertEquals(70, h.deviceSettings.claudeLocal(backendA).compactPercent)
            assertFalse(h.deviceSettings.claudeLocal(backendA).autoTitle)

            h.deviceSettings.setLocalClaude(backendA, autoCompact = true)
            h.deviceSettings.setLocalClaude(backendB, autoCompact = false)
            assertTrue(h.deviceSettings.claudeLocal(backendA).autoCompact)
            assertFalse(h.deviceSettings.claudeLocal(backendB).autoCompact)
        }
    }

    @Test
    fun removingAHostDropsWhatBelongsToIt() {
        val runtime = newRuntime()
        try {
            runtime.deviceSettings.setLocalClaude(backendB, autoTitle = false)
            runtime.deviceSettings.setDefaultHarness(backendB, Harnesses.AGY)
            ScheduleStore.update(app) {
                listOf(task("a", backendA), task("b", backendB))
            }
            NotifyRuleStore.update(app) {
                listOf(rule("a", backendA), rule("b", backendB))
            }
            runtime.deviceSettings.updateRemoteHosts(listOf(hostA))
            assertTrue(runtime.deviceSettings.claudeLocal(backendB).autoTitle)
            assertEquals(Harnesses.CLAUDE, runtime.deviceSettings.defaultHarness(backendB))
            assertEquals(listOf("a"), ScheduleStore.load(app).map { it.id })
            assertEquals(listOf("a"), NotifyRuleStore.load(app).map { it.id })
        } finally {
            runtime.host.shutdown()
        }
    }
}
