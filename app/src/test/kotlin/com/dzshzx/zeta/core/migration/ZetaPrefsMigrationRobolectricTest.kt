package com.dzshzx.zeta.core.migration

import android.Manifest
import android.app.AlarmManager
import android.app.Application
import android.content.Context
import android.content.Intent
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.ZetaApp
import com.dzshzx.zeta.core.AgentService
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ScreenLock
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.DeviceWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.RunOutcome
import com.dzshzx.zeta.core.schedule.ScheduleAlarms
import com.dzshzx.zeta.core.schedule.ScheduleReceiver
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.testRuntime
import com.dzshzx.zeta.core.useHost
import com.dzshzx.zeta.i18n.UiLanguage
import java.io.File
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowAlarmManager

/**
 * 模拟真实冷启动的 `ZetaApp` 子类：在 `super.onCreate()`（也是首次加载 `SharedPreferences` 之前） 先把遗留 v1 `zeta.xml`
 * 写入磁盘，验证 `ZetaApp.onCreate()` 同步完成早期迁移，先于 `ScheduleReceiver` 生效。
 */
class ColdStartV1MigrationApp : ZetaApp() {
    override fun onCreate() {
        ZetaRuntime.setForTest(null)
        AgentService.forgetState()
        ScreenLock.resetForTest()
        ScheduleStore.invalidateCache()
        NotifyRuleStore.invalidateCache()

        val prefsDir = File(dataDir, "shared_prefs").apply { mkdirs() }
        val prefsFile = File(prefsDir, "${Settings.FILE}.xml")
        val v1TasksJson =
            """[{"id":"legacy-claude-1","name":"旧Claude早报","prompt":"旧指令","rule":{"kind":"daily","time":"08:00"},"enabled":true,"newSession":true,"created":1767225600000,"backend":"r-00000001"},{"id":"active-agy-1","name":"AGY巡检","prompt":"巡检一次","rule":{"kind":"daily","time":"09:00"},"enabled":true,"harness":"agy","newSession":true,"created":1767225600000,"backend":"r-00000001"}]"""
        prefsFile.writeBytes(
            SharedPrefsXmlCodec.encode(
                linkedMapOf(
                    "keepScreenOn" to PrefValue.BoolVal(false),
                    "scheduledTasks" to PrefValue.Str(v1TasksJson),
                ),
            ),
        )
        super.onCreate()
        UiLanguage.current = UiLanguage.SOURCE
    }
}

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37], application = ColdStartV1MigrationApp::class)
class ZetaPrefsMigrationRobolectricTest {
    private val app: Application = ApplicationProvider.getApplicationContext()
    private val runtimes = mutableListOf<ZetaRuntime>()

    private val alarms
        get() = shadowOf(app.getSystemService(AlarmManager::class.java)).scheduledAlarms

    @Before
    fun setUp() {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        ZetaRuntime.setForTest(null)
        ScheduleAlarms.clearFiredForTest()
        ShadowAlarmManager.reset()
    }

    @After
    fun tearDown() {
        runtimes.forEach {
            try {
                it.host.shutdown()
            } catch (_: Throwable) {}
        }
        runtimes.clear()
        ZetaRuntime.setForTest(null)
        ScheduleAlarms.clearFiredForTest()
        ShadowAlarmManager.reset()
        ScheduleStore.invalidateCache()
        NotifyRuleStore.invalidateCache()
    }

    @Test
    fun zetaAppOnCreateMigratesV1XmlBeforeScheduleReceiverColdStartBlocksLegacyClaudeAlarm() {
        assertTrue(app is ZetaApp)
        val prefsDir = File(app.dataDir, "shared_prefs")
        val prefsFile = File(prefsDir, "${Settings.FILE}.xml")

        // 1) 验证 ZetaApp.onCreate() 已在进程冷启动最早期同步将磁盘升级为 v2 并留下不可变 .pre-v2.bak
        val diskEntries = SharedPrefsXmlCodec.parse(prefsFile.readBytes())
        assertEquals(PrefValue.IntVal(2), diskEntries[ZetaPrefsMigration.KEY_SCHEMA_VERSION])
        assertTrue(File(prefsDir, "${Settings.FILE}.xml${ZetaPrefsMigration.BACKUP_SUFFIX}").isFile)

        // 在 ZetaRuntime 创建之前，直接核验 SharedPreferences 与 ScheduleStore 已拿到迁移后的 v2 状态
        assertNull("旧 Claude 任务不得进入活跃 ScheduleStore", ScheduleStore.find(app, "legacy-claude-1"))
        val preLegacyTask = ScheduleStore.archivedTasks(app).single { it.id == "legacy-claude-1" }
        assertEquals("claude", preLegacyTask.harness)
        assertFalse("旧 Claude 任务必须禁用", preLegacyTask.enabled)
        assertTrue("旧 Claude 任务必须归档", preLegacyTask.archived)
        val preAgyTask = ScheduleStore.find(app, "active-agy-1")!!
        assertEquals(Harnesses.AGY, preAgyTask.harness)
        assertTrue("AGY 任务应保持启用", preAgyTask.enabled)

        val transport =
            InMemoryHubTransport()
                .setSnapshot(
                    StateWire(
                        seq = 1L,
                        devices =
                            listOf(
                                DeviceWire(
                                    id = "r-00000001",
                                    name = "工作站",
                                    target = "me@dev-box",
                                    home = "/home/user",
                                    defaultCwd = "/home/user/workspace",
                                ),
                            ),
                    ),
                )
                .apply {
                    onCall("bg.open_and_send") { params ->
                        val cwd = (params["cwd"] as? JsonPrimitive)?.content.orEmpty()
                        val harness = (params["harness"] as? JsonPrimitive)?.content.orEmpty()
                        buildJsonObject {
                            put("conv_id", "c-sched-$harness")
                            put("backend", "r-00000001")
                            put("session_id", "")
                            put("key", "k-sched-$harness")
                            put("cwd", cwd)
                            put("harness", harness)
                            put("busy", true)
                        }
                    }
                }
        val runtime =
            testRuntime(app, transport = transport, registerProcess = true).also(runtimes::add)
        runtime.deviceSettings.useHost()

        // 2) 旧 Claude 定时任务到点广播：已被早期迁移禁用归档，彻底阻断执行且不重排闹钟
        val legacyFireIntent =
            Intent(ScheduleAlarms.ACTION_FIRE)
                .putExtra(ScheduleAlarms.EXTRA_TASK, "legacy-claude-1")
                .putExtra(ScheduleAlarms.EXTRA_AT, System.currentTimeMillis())
        ScheduleReceiver().onReceive(app, legacyFireIntent)
        shadowOf(Looper.getMainLooper()).idle()

        assertNull("旧 Claude 任务不得进入活跃 ScheduleStore", ScheduleStore.find(app, "legacy-claude-1"))
        val legacyTask = ScheduleStore.archivedTasks(app).single { it.id == "legacy-claude-1" }
        assertEquals("claude", legacyTask.harness)
        assertFalse("旧 Claude 任务必须禁用", legacyTask.enabled)
        assertTrue("旧 Claude 任务必须归档", legacyTask.archived)
        assertTrue(
            "旧 Claude 任务不得触发任何 bg.open_and_send",
            transport.calls("bg.open_and_send").isEmpty(),
        )
        assertTrue("旧 Claude 任务不得被重排闹钟", alarms.isEmpty())

        // 3) 同文件中的 AGY 定时任务照常触发
        val agyFireIntent =
            Intent(ScheduleAlarms.ACTION_FIRE)
                .putExtra(ScheduleAlarms.EXTRA_TASK, "active-agy-1")
                .putExtra(ScheduleAlarms.EXTRA_AT, System.currentTimeMillis())
        ScheduleReceiver().onReceive(app, agyFireIntent)
        val agyCall = transport.awaitCall("bg.open_and_send")
        runtime.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()

        assertEquals(Harnesses.AGY, (agyCall.params["harness"] as? JsonPrimitive)?.content)
        val agyTask = ScheduleStore.find(app, "active-agy-1")!!
        assertNotNull(agyTask.lastRun)
        assertEquals(RunOutcome.Running, agyTask.lastRun?.outcome)
        assertEquals(1, alarms.size)

        // 4) Android SharedPreferences 读回所有迁移字段一致
        val prefs = app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE)
        assertEquals(2, prefs.getInt(ZetaPrefsMigration.KEY_SCHEMA_VERSION, -1))
        assertFalse(prefs.getBoolean("keepScreenOn", true))
    }
}
