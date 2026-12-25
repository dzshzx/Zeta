package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.ui.Fixtures
import java.time.LocalTime
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HostHarnessTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val hostA = Fixtures.workstation
    private val hostB = Fixtures.vps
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
    fun perHostHarnessLocalSettingsAreIsolated() {
        testDeviceHarness(app).use { h ->
            h.deviceSettings.updateRemoteHosts(listOf(hostA, hostB))
            h.deviceSettings.setLocalHarness(
                backendA,
                autoTitle = false,
                nextSuggestion = false,
            )
            assertFalse(h.deviceSettings.harnessLocal(backendA).autoTitle)
            assertFalse(h.deviceSettings.harnessLocal(backendA).nextSuggestion)

            h.deviceSettings.setLocalHarness(
                backendB,
                autoTitle = true,
                nextSuggestion = true,
            )
            assertTrue(h.deviceSettings.harnessLocal(backendB).autoTitle)
            assertTrue(h.deviceSettings.harnessLocal(backendB).nextSuggestion)
            assertFalse(h.deviceSettings.harnessLocal(backendA).autoTitle)
            assertFalse(h.deviceSettings.harnessLocal(backendA).nextSuggestion)

            h.deviceSettings.setLocalHarness(backendA, autoTitle = true, nextSuggestion = true)
            h.deviceSettings.setLocalHarness(backendB, autoTitle = false, nextSuggestion = false)
            assertTrue(h.deviceSettings.harnessLocal(backendA).autoTitle)
            assertTrue(h.deviceSettings.harnessLocal(backendA).nextSuggestion)
            assertFalse(h.deviceSettings.harnessLocal(backendB).autoTitle)
            assertFalse(h.deviceSettings.harnessLocal(backendB).nextSuggestion)
        }
    }

    @Test
    fun removingAHostDropsWhatBelongsToIt() {
        val runtime = newRuntime()
        try {
            runtime.deviceSettings.setLocalHarness(
                backendB,
                autoTitle = false,
                nextSuggestion = false,
            )
            runtime.deviceSettings.setDefaultHarness(backendB, Harnesses.CODEX)
            runtime.schedules.update(app) {
                listOf(task("a", backendA), task("b", backendB))
            }
            runtime.notifyRules.update(app) {
                listOf(rule("a", backendA), rule("b", backendB))
            }
            runtime.deviceSettings.updateRemoteHosts(listOf(hostA))
            assertTrue(runtime.deviceSettings.harnessLocal(backendB).autoTitle)
            assertTrue(runtime.deviceSettings.harnessLocal(backendB).nextSuggestion)
            assertEquals(Harnesses.DEFAULT, runtime.deviceSettings.defaultHarness(backendB))
            assertEquals(listOf("a"), runtime.schedules.load(app).map { it.id })
            assertEquals(listOf("a"), runtime.notifyRules.load(app).map { it.id })
        } finally {
            runtime.host.shutdown()
        }
    }
}
