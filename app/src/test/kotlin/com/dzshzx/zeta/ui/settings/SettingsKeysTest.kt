package com.dzshzx.zeta.ui.settings

import android.app.Application
import android.content.Context
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.SavedPrompts
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.migration.ZetaPrefsMigration
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.RunOutcome
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.schedule.TaskRun
import com.dzshzx.zeta.phone.AccessibilityGuard
import java.io.File
import java.time.LocalDate
import java.time.LocalTime
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SettingsKeysTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private lateinit var schedules: ScheduleStore
    private lateinit var notifyRules: NotifyRuleStore

    @Before
    fun setUp() {
        schedules = ScheduleStore()
        notifyRules = NotifyRuleStore()
        schedules.reload(app)
        notifyRules.reload(app)
    }

    private val samples: Map<String, Any?> =
        mapOf(
            "setPhoneTools" to false,
            "setPhoneKeepAliveCharging" to true,
            "setPhoneKeepAliveWifi" to true,
            "setAgentDisplay" to false,
            "setBrowserDesktop" to false,
            "setCapsuleSpot" to "1.0,0.4,true",
            "setMutedApps" to setOf("com.example.music=allow"),
            "setAutoReadAnswers" to true,
            "setTurnTopReading" to true,
            "setInterfaceScale" to 0.9f,
            "setKeepScreenOn" to false,
            "setAssistantBackend" to "r-00000001",
            "setAssistantHarness" to "agy",
            "setAssistantModel" to "opus",
            "setAssistantEffort" to "high",
            "setAutoUpdateCheck" to false,
            "setUpdateCheckedAt" to 1_795_000_000_000L,
            "setUpdateNotified" to 900,
        )

    private val task =
        ScheduledTask(
            id = "t1",
            name = "早报",
            prompt = "汇总今天的日程",
            rule = ScheduleRule.Daily(LocalTime.of(8, 0)),
            backend = "r-00000001",
            lastRun = TaskRun(1_795_000_100_000, RunOutcome.Done, summary = "好了"),
        )

    private val rule =
        NotifyRule(
            id = "r1",
            name = "快递",
            packageName = "com.example.express",
            appLabel = "快递",
            prompt = "记下取件码：{text}",
            backend = "r-00000001",
            lastFired = 1_795_000_200_000,
            firedDay = LocalDate.of(2026, 11, 20),
            firedCount = 3,
        )

    private fun writeEverything(): Set<String> {
        val settings = Settings.of(app)
        val setters =
            Settings::class.java.declaredMethods.filter {
                it.name.startsWith("set") && it.parameterCount == 1
            }
        val unknown = setters.map { it.name }.filter { it !in samples }
        assertTrue("Settings 新加的设置在 samples 里给一个值：$unknown", unknown.isEmpty())
        for (setter in setters) setter.invoke(settings, samples[setter.name])
        settings.writeDarkThemeSeed(true)
        AccessibilityGuard.setAutoRestore(app, false)
        schedules.update(app) { listOf(task) }
        notifyRules.update(app) { listOf(rule) }
        prefs().edit().putInt("phoneDisplay", 7).commit()
        prefs()
            .edit()
            .putInt(ZetaPrefsMigration.KEY_SCHEMA_VERSION, ZetaPrefsMigration.SCHEMA_VERSION_V2)
            .putString("updateDevManifest", "http://10.0.2.2:8765/update.json")
            .putString("updateDevCert", "0".repeat(64))
            .commit()
        return prefs().all.keys
    }

    private fun prefs() = app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE)

    @Test
    fun everyStoredKeyIsBackedUpOrMachineSpecific() {
        val stored = writeEverything()
        val itemKeys = SettingsBackup.items.map { it.key }.toSet()
        assertTrue(
            "中枢备份键必须登记在 SettingsBackup.items 里",
            SettingsBackup.HUB_KEYS.all { it in itemKeys },
        )
        assertEquals(
            "仅存中枢的键不该再写入 zeta.xml",
            emptySet<String>(),
            stored.intersect(SettingsBackup.HUB_ONLY_KEYS),
        )
        val covered = (itemKeys - SettingsBackup.HUB_ONLY_KEYS) + SettingsBackup.machineKeys.keys
        assertEquals("既不进备份、也不在本机键表里的键", emptySet<String>(), stored - covered)
        assertEquals("两张表里写不出来的键（去掉了的设置要从表里删掉）", emptySet<String>(), covered - stored)
    }

    @Test
    fun importWritesListsThroughTheirStores() {
        schedules.update(app) { listOf(task) }
        notifyRules.update(app) { listOf(rule) }
        val settings = Settings.of(app)
        val text =
            SettingsBackup.export(
                settings.snapshot(),
                app = "test",
                exportedAt = "2026-11-20T10:00:00+08:00",
            )

        schedules.update(app) { emptyList() }
        notifyRules.update(app) { emptyList() }
        assertEquals(emptySet<String>(), prefs().getStringSet("scheduleArmed", null))

        val backup = SettingsBackup.parse(text) as BackupFile.Valid
        val plan = SettingsBackup.plan(backup, settings.snapshot())
        assertEquals(
            setOf("scheduledTasks", "notifyRules"),
            plan.changes.map { it.key }.toSet(),
        )
        val writesWithHubKey =
            SettingsBackup.writes(backup, plan) +
                mapOf(
                    SavedPrompts.KEY to """[{"id":"p1","name":"简报","text":"汇总今天的日程"}]""",
                    "autoLoadRemoteImages" to true,
                )
        assertTrue(restoreBackup(app, settings, writesWithHubKey, schedules, notifyRules))

        assertFalse("归属中枢的常用指令不写进 zeta.xml", prefs().contains(SavedPrompts.KEY))
        assertFalse("归属中枢的自动加载网络图片不写进 zeta.xml", prefs().contains("autoLoadRemoteImages"))
        val restored = schedules.observed.single()
        assertEquals("早报", restored.name)
        assertTrue(restored.id != task.id)
        assertNull(restored.lastRun)
        assertEquals(setOf(restored.id), prefs().getStringSet("scheduleArmed", null))
        val again = notifyRules.observed.single()
        assertEquals("快递", again.name)
        assertEquals(0, again.firedCount)
        assertNull(again.lastFired)
        assertEquals(schedules.observed, schedules.reload(app))
        assertEquals(notifyRules.observed, notifyRules.reload(app))
    }

    @Test
    fun everyWriterOfTheSettingsFileIsExercised() {
        val sources =
            File("src/main/kotlin")
                .walk()
                .filter { it.isFile && it.extension == "kt" }
                .associate { it.name to it.readText() }
        val opener = Regex("getSharedPreferences\\((\\w+, )?(\\w+\\.)?FILE\\b")
        val writers =
            sources
                .filter { (_, text) ->
                    opener.containsMatchIn(text) ||
                        Regex(":\\s*(?:Archived)?PrefsListStore<").containsMatchIn(text)
                }
                .keys
                .toSortedSet()
        assertEquals(
            sortedSetOf(
                "AccessibilityGuard.kt",
                "NotifyRuleStore.kt",
                "PrefsListStore.kt",
                "ScheduleAlarms.kt",
                "ScheduleStore.kt",
                "Settings.kt",
            ),
            writers,
        )
        assertEquals(
            "直接写了设置文件名的",
            emptyList<String>(),
            sources.filter { (_, text) -> "getSharedPreferences(\"zeta\"" in text }.keys.toList(),
        )
    }
}
