package com.dzshzx.zeta.core.schedule

import android.app.Application
import android.content.Context
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.awaitMain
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

/** 接着原对话的后台运行：先按会话号查原来的会话。查询没跑成（无可用中枢桥或远端无响应） 不等于会话被删了：这次记为没有运行，任务仍然接着原来的会话，不另开新对话。 */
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

    private fun readyRunner(): ScheduleRunner {
        val settings = Settings.of(app)
        settings.env =
            LinuxEnvConfig(
                rootfs = "/data/local/zeta/debian/rootfs",
                user = "dzshzx",
                uid = 5000,
                gid = 5000,
                home = "/home/dzshzx",
                defaultCwd = "/workspace/claude",
            )
        val deviceSettings = DeviceSettingsStore(settings = settings, isLocalDebianReady = { true })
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

    /** 任务所在的设备已经不在清单里：不落到手机上跑，直接报原因。 */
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
                backend = Backends.LOCAL,
                cwd = null,
                model = null,
                permissionMode = "default",
                newSession = false,
                sessionId = "s-old",
                hint = "",
            )
        assertNull("查询在后台做，这一步不报原因", runner.start(records, spec, manual = true))
        // 查询在后台线程上做，结果投回主线程
        awaitMain { records.record.lastRun != null }
        val run = records.record.lastRun!!
        assertEquals("记为没有运行：$run", RunOutcome.Failed, run.outcome)
        assertTrue(run.summary, run.summary.contains("无法找到原对话"))
        assertEquals("任务仍然接着原来的会话", "s-old", records.record.sessionId)
        assertFalse("没有留下进行中的运行", runner.isRunning(records, spec.id))
    }
}
