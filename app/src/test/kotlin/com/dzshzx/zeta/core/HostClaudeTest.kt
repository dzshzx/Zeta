package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.shots.Fixtures
import java.time.LocalTime
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 自动压缩、压缩时机、自动标题、定时任务、通知触发各台设备各是各的；删掉一台，它名下的一起删。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HostClaudeTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val remote = Fixtures.workstation.id

    private fun hub(): ConversationHub =
        Fixtures.readyHub(app).also { it.updateRemoteHosts(listOf(Fixtures.workstation)) }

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
        val hub = hub()
        hub.setLocalClaude(
            Backends.LOCAL,
            autoCompact = false,
            compactPercent = 70,
            autoTitle = false,
        )
        assertFalse(hub.claudeLocal(Backends.LOCAL).autoCompact)
        assertEquals(70, hub.claudeLocal(Backends.LOCAL).compactPercent)
        assertFalse(hub.claudeLocal(Backends.LOCAL).autoTitle)

        hub.setLocalClaude(remote, autoCompact = true, clearCompactPercent = true, autoTitle = true)
        assertTrue(hub.claudeLocal(remote).autoCompact)
        assertNull(hub.claudeLocal(remote).compactPercent)
        assertTrue(hub.claudeLocal(remote).autoTitle)
        assertFalse(hub.claudeLocal(Backends.LOCAL).autoCompact)
        assertEquals(70, hub.claudeLocal(Backends.LOCAL).compactPercent)
        assertFalse(hub.claudeLocal(Backends.LOCAL).autoTitle)

        hub.setLocalClaude(Backends.LOCAL, autoCompact = true)
        hub.setLocalClaude(remote, autoCompact = false)
        assertTrue(hub.claudeLocal(Backends.LOCAL).autoCompact)
        assertFalse(hub.claudeLocal(remote).autoCompact)
    }

    @Test
    fun removingAHostDropsWhatBelongsToIt() {
        val hub = hub()
        hub.setLocalClaude(remote, autoTitle = false)
        hub.setDefaultHarness(remote, Harnesses.AGY)
        ScheduleStore.update(app) { listOf(task("phone", Backends.LOCAL), task("station", remote)) }
        NotifyRuleStore.update(app) {
            listOf(rule("phone", Backends.LOCAL), rule("station", remote))
        }
        hub.updateRemoteHosts(emptyList())
        assertTrue(hub.claudeLocal(remote).autoTitle)
        assertEquals(Harnesses.CLAUDE, hub.defaultHarness(remote))
        assertEquals(listOf("phone"), ScheduleStore.load(app).map { it.id })
        assertEquals(listOf("phone"), NotifyRuleStore.load(app).map { it.id })
    }
}
