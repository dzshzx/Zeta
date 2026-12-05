package com.dzshzx.zeta.core.schedule

import android.Manifest
import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.environment
import com.dzshzx.zeta.core.scheduleRunner
import com.dzshzx.zeta.shots.Fixtures
import java.time.Instant
import java.time.LocalTime
import java.time.ZoneId
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 闹钟把被杀的 Zeta 拉起来（冷进程、没有界面）：这时还没人查过 Linux 环境（只有界面起来时才查），到点的定时任务原先立刻以「尚未配置 Linux 环境，
 * 请前往设置检查」失败。现在先查环境，查完再跑：就绪就照常开对话，没 root 之类的照样记成失败、不一直挂着。原先只在设备脚本 overlays-cold.sh（现为 devicetest 的
 * OverlaysColdTest）里暴露出来。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class ColdStartScheduleTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Before
    fun setUp() {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        ScheduleStore.update(app) { emptyList() }
    }

    /** 冷进程里的 hub：存着环境设置，但这个进程还没查过；查环境那一步换成直接给 [result]。 */
    private fun coldHub(result: SetupState): Pair<ConversationHub, FakeCore> {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        hub.environment.setup = SetupState.Checking
        hub.environment.detect = { result }
        return hub to core
    }

    private fun fire(runner: ScheduleRunner, id: String) {
        val rule = ScheduleRule.Daily(LocalTime.of(3, 0))
        ScheduleStore.update(app) {
            it + ScheduledTask(id, "冷启动 $id", "看一下", rule, backend = Backends.LOCAL)
        }
        val planned = Schedules.nextTrigger(rule, Instant.now(), ZoneId.systemDefault())!!
        runner.fire(id, planned.toEpochMilli())
    }

    private fun lastRun(id: String) = ScheduleStore.find(app, id)!!.lastRun

    @Test
    fun alarmBeforeTheEnvironmentIsCheckedStillRuns() {
        val (hub, core) = coldHub(SetupState.Ready)
        val runner = hub.scheduleRunner
        fire(runner, "cold")
        assertNull("还没查完环境：不先记失败", lastRun("cold"))
        assertTrue("等着查环境期间算在跑，同一个任务不再起一次", runner.isRunning("cold"))

        awaitMain(10_000) { core.calls.any { it.method == "conv.send" } }
        assertEquals(RunOutcome.Running, lastRun("cold")!!.outcome)
    }

    @Test
    fun alarmWhenTheCheckFindsNoRootFailsWithTheReason() {
        val (hub, _) = coldHub(SetupState.NoRoot)
        val runner = hub.scheduleRunner
        fire(runner, "noroot")
        awaitMain(10_000) { lastRun("noroot") != null }
        assertEquals(RunOutcome.Failed, lastRun("noroot")!!.outcome)
        assertFalse(runner.isRunning("noroot"))
    }
}
