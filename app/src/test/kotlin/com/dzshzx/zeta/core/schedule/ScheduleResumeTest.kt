package com.dzshzx.zeta.core.schedule

import android.app.Application
import android.content.Context
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.updateRemoteHosts
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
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
class ScheduleResumeTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private class MemoryRecords(var record: RunRecord) : RunRecords {
        override val kind = "test"
        override val fallbackName = "测试任务"

        override fun name(context: Context, id: String) = "接着原对话的任务"

        override fun update(context: Context, id: String, change: (RunRecord) -> RunRecord) {
            record = change(record)
        }
    }

    private val testHostId = "r-00000001"

    private fun readyRunner(): ScheduleRunner {
        val settings = Settings.of(app)
        val deviceSettings = DeviceSettingsStore(settings = settings)
        deviceSettings.updateRemoteHosts(
            listOf(
                RemoteHost(
                    id = testHostId,
                    customName = "测试主机",
                    target = "dzshzx@10.0.0.1",
                    home = "/home/dzshzx",
                    defaultCwd = "/workspace/claude",
                    connected = true,
                ),
            ),
        )
        deviceSettings.selectBackend(testHostId)
        val sessionList = SessionList(deviceSettings)
        val conversations =
            ConversationStore(
                deviceSettings = deviceSettings,
                sessionListProvider = { sessionList },
            )
        return ScheduleRunner(
            app = app,
            deviceSettings = deviceSettings,
            conversations = conversations,
            sessionList = sessionList,
        )
    }

    @Test
    fun unknownHostFailsInsteadOfRunningOnThePhone() {
        val runner = readyRunner()
        val records =
            MemoryRecords(RunRecord(lastRun = null, skips = 0, lastSkip = null, sessionId = null))
        val spec =
            RunSpec(
                id = "t",
                name = "工作站上的任务",
                prompt = "看一下",
                backend = "r-0000dead",
                cwd = null,
                model = null,
                permissionMode = "default",
                newSession = true,
                sessionId = null,
                hint = "",
            )
        assertNotNull(runner.start(records, spec, manual = true))
        assertEquals(RunOutcome.Failed, records.record.lastRun?.outcome)
    }

    @Test
    fun lookupFailureKeepsTheOriginalSession() {
        val runner = readyRunner()
        val records =
            MemoryRecords(
                RunRecord(lastRun = null, skips = 0, lastSkip = null, sessionId = "s-old"),
            )
        val spec =
            RunSpec(
                id = "t",
                name = "接着原对话的任务",
                prompt = "看一下",
                backend = testHostId,
                cwd = null,
                model = null,
                permissionMode = "default",
                newSession = false,
                sessionId = "s-old",
                hint = "",
            )
        assertNull("查询在后台做，这一步不报原因", runner.start(records, spec, manual = true))
        awaitMain { records.record.lastRun != null }
        val run = records.record.lastRun!!
        assertEquals("记为没有运行：$run", RunOutcome.Failed, run.outcome)
        assertTrue(run.summary, run.summary.contains("无法找到原对话"))
        assertEquals("任务仍然接着原来的会话", "s-old", records.record.sessionId)
        assertFalse("没有留下进行中的运行", runner.isRunning(records, spec.id))
    }
}
