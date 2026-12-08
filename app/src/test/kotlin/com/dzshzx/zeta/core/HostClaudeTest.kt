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
import com.dzshzx.zeta.shots.Fixtures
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

/** 自动压缩、压缩时机、自动标题、定时任务、通知触发各台设备各是各的；删掉一台，它名下的一起删。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HostClaudeTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val remote = Fixtures.workstation.id

    private fun newRuntime(): ZetaRuntime {
        Settings.of(app).env = Fixtures.env
        return testRuntime(
                app,
                transport = InMemoryHubTransport(),
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
            .also {
                it.platform.environment.setup = SetupState.Ready
                it.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
            }
    }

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

    /** 各台设备的本地 Claude 选项（自动压缩、压缩时机、自动标题）按设备独立维护，互不影响。 */
    @Test
    fun perHostClaudeLocalSettingsAreIsolated() {
        testDeviceHarness(app).use { h ->
            h.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
            h.deviceSettings.setLocalClaude(
                Backends.LOCAL,
                autoCompact = false,
                compactPercent = 70,
                autoTitle = false,
            )
            assertFalse(h.deviceSettings.claudeLocal(Backends.LOCAL).autoCompact)
            assertEquals(70, h.deviceSettings.claudeLocal(Backends.LOCAL).compactPercent)
            assertFalse(h.deviceSettings.claudeLocal(Backends.LOCAL).autoTitle)

            h.deviceSettings.setLocalClaude(
                remote,
                autoCompact = true,
                clearCompactPercent = true,
                autoTitle = true,
            )
            assertTrue(h.deviceSettings.claudeLocal(remote).autoCompact)
            assertNull(h.deviceSettings.claudeLocal(remote).compactPercent)
            assertTrue(h.deviceSettings.claudeLocal(remote).autoTitle)
            assertFalse(h.deviceSettings.claudeLocal(Backends.LOCAL).autoCompact)
            assertEquals(70, h.deviceSettings.claudeLocal(Backends.LOCAL).compactPercent)
            assertFalse(h.deviceSettings.claudeLocal(Backends.LOCAL).autoTitle)

            h.deviceSettings.setLocalClaude(Backends.LOCAL, autoCompact = true)
            h.deviceSettings.setLocalClaude(remote, autoCompact = false)
            assertTrue(h.deviceSettings.claudeLocal(Backends.LOCAL).autoCompact)
            assertFalse(h.deviceSettings.claudeLocal(remote).autoCompact)
        }
    }

    @Test
    fun removingAHostDropsWhatBelongsToIt() {
        val runtime = newRuntime()
        try {
            runtime.deviceSettings.setLocalClaude(remote, autoTitle = false)
            runtime.deviceSettings.setDefaultHarness(remote, Harnesses.AGY)
            ScheduleStore.update(app) {
                listOf(task("phone", Backends.LOCAL), task("station", remote))
            }
            NotifyRuleStore.update(app) {
                listOf(rule("phone", Backends.LOCAL), rule("station", remote))
            }
            runtime.deviceSettings.updateRemoteHosts(emptyList())
            assertTrue(runtime.deviceSettings.claudeLocal(remote).autoTitle)
            assertEquals(Harnesses.CLAUDE, runtime.deviceSettings.defaultHarness(remote))
            assertEquals(listOf("phone"), ScheduleStore.load(app).map { it.id })
            assertEquals(listOf("phone"), NotifyRuleStore.load(app).map { it.id })
        } finally {
            runtime.host.shutdown()
        }
    }
}
