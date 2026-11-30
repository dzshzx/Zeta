package com.dzshzx.zeta.ui.settings

import android.app.Application
import android.content.Context
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.SavedPrompts
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SharedFolder
import com.dzshzx.zeta.core.SharedPrefStore
import com.dzshzx.zeta.core.hub.HubMigration
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.of
import com.dzshzx.zeta.core.schedule.RunOutcome
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.schedule.TaskRun
import com.dzshzx.zeta.core.withTestDir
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
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * SharedPreferences `zeta`
 * 里的每个键，要么进备份（[SettingsBackup.items]），要么是这台手机特有的（[SettingsBackup.machineKeys]）；
 * 归属共用中枢的备份键（[SettingsBackup.HUB_ONLY_KEYS]）不再写入 `zeta.xml`（仅 `dark` 保留冷启动首帧只读缓存）。 用真的 [Settings]
 * 和各个 store 把每个 Android 设置都写一遍，再看存储里出现了哪些键；导入时清单类的几项经各自的 store 写回（[restoreBackup]），也在这里真走一遍。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class SettingsKeysTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Before
    fun setUp() {
        // 这几个 store 是全进程一份、带缓存的：先按这次测试的（空的）存储重读
        ScheduleStore.reload(app)
        NotifyRuleStore.reload(app)
    }

    /** [Settings] 每个 setter 写一个值。新加的设置在这里给一个，测试才会写到它。 */
    private val samples: Map<String, Any?> =
        mapOf(
            "setSharedFolders" to listOf(SharedFolder("Download", "/storage/emulated/0/Download")),
            "setEnv" to
                LinuxEnvConfig(
                    "/data/local/zeta/debian/rootfs",
                    "someone",
                    5000,
                    5000,
                    "/home/someone",
                    "/workspace/claude",
                ),
            "setPhoneTools" to false,
            "setAgentDisplay" to false,
            "setMutedApps" to setOf("com.example.music=allow"),
            "setAutoReadAnswers" to true,
            "setInterfaceScale" to 0.9f,
            "setKeepScreenOn" to false,
            "setAssistantHarness" to "agy",
            "setAssistantModel" to "opus",
            "setAssistantEffort" to "high",
        )

    private val task =
        ScheduledTask(
            id = "t1",
            name = "早报",
            prompt = "汇总今天的日程",
            rule = ScheduleRule.Daily(LocalTime.of(8, 0)),
            lastRun = TaskRun(1_795_000_100_000, RunOutcome.Done, summary = "好了"),
        )

    private val rule =
        NotifyRule(
            id = "r1",
            name = "快递",
            packageName = "com.example.express",
            appLabel = "快递",
            prompt = "记下取件码：{text}",
            lastFired = 1_795_000_200_000,
            firedDay = LocalDate.of(2026, 11, 20),
            firedCount = 3,
        )

    /** 照应用里的各个入口把每个设置写一遍，返回存储里的全部键。 */
    private fun writeEverything(): Set<String> {
        val settings = Settings.of(app)
        val setters =
            Settings::class.java.declaredMethods.filter {
                it.name.startsWith("set") && it.parameterCount == 1
            }
        val unknown = setters.map { it.name }.filter { it !in samples }
        assertTrue("Settings 新加的设置在 samples 里给一个值：$unknown", unknown.isEmpty())
        for (setter in setters) setter.invoke(settings, samples[setter.name])
        // dark 由中枢推送/更新时单向写入冷启动首帧只读缓存（不经 Settings setter 暴露）
        settings.updateDarkThemeCache(true)
        AccessibilityGuard.setAutoRestore(app, false)
        // 改清单后重排闹钟，记下排过的任务（scheduleArmed）
        ScheduleStore.update(app) { listOf(task) }
        NotifyRuleStore.update(app) { listOf(rule) }
        // 只有调试工具（tools/vd prefs-set）写的：手机工具当作主屏的屏幕编号
        prefs().edit().putInt("phoneDisplay", 7).commit()
        // 同上：测试版调试应用内更新用的清单地址和信任的证书
        prefs()
            .edit()
            .putString("updateDevManifest", "http://10.0.2.2:8765/update.json")
            .putString("updateDevCert", "0".repeat(64))
            .commit()
        // 拉起中枢前的草稿一次性迁移（AndroidHubPlatform）写的完成标记
        val store = SharedPrefStore(app, Settings.FILE)
        withTestDir("settings-keys-hub") { hubDir ->
            HubMigration.migrateDrafts(
                store,
                SharedPrefStore(app, ComposerDrafts.PREFS),
                File(hubDir, "old-drafts"),
                hubDir,
            )
        }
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

    /** 导出、清空、再导入：Android 本机清单经各自的 store 写回，定时任务的闹钟按新的 id 重新登记；归属中枢的键不写入 `zeta.xml`。 */
    @Test
    fun importWritesListsThroughTheirStores() {
        ScheduleStore.update(app) { listOf(task) }
        NotifyRuleStore.update(app) { listOf(rule) }
        val settings = Settings.of(app)
        val text =
            SettingsBackup.export(
                settings.snapshot(),
                app = "test",
                exportedAt = "2026-11-20T10:00:00+08:00",
            )

        ScheduleStore.update(app) { emptyList() }
        NotifyRuleStore.update(app) { emptyList() }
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
        assertTrue(restoreBackup(app, settings, writesWithHubKey))

        assertFalse("归属中枢的常用指令不写进 zeta.xml", prefs().contains(SavedPrompts.KEY))
        assertFalse("归属中枢的自动加载网络图片不写进 zeta.xml", prefs().contains("autoLoadRemoteImages"))
        val restored = ScheduleStore.observed.single()
        assertEquals("早报", restored.name)
        assertTrue(restored.id != task.id)
        assertNull(restored.lastRun)
        assertEquals(setOf(restored.id), prefs().getStringSet("scheduleArmed", null))
        val again = NotifyRuleStore.observed.single()
        assertEquals("快递", again.name)
        assertEquals(0, again.firedCount)
        assertNull(again.lastFired)
        // 存储里的和 store 里的是同一份
        assertEquals(ScheduleStore.observed, ScheduleStore.reload(app))
        assertEquals(NotifyRuleStore.observed, NotifyRuleStore.reload(app))
    }

    /**
     * 写设置文件（[Settings.FILE]）的地方都在上面写过一遍；新加了写它的地方，在 [writeEverything] 里补上，再改这里。 文件名只在
     * [Settings.FILE] 写一次，别处不写字面的 "zeta"。
     */
    @Test
    fun everyWriterOfTheSettingsFileIsExercised() {
        val sources =
            File("src/main/kotlin")
                .walk()
                .filter { it.isFile && it.extension == "kt" }
                .associate { it.name to it.readText() }
        val opener = Regex("(getSharedPreferences|SharedPrefStore)\\((\\w+, )?(\\w+\\.)?FILE\\b")
        val writers =
            sources
                .filter { (_, text) ->
                    opener.containsMatchIn(text) ||
                        Regex(":\\s*PrefsListStore<").containsMatchIn(text)
                }
                .keys
                .toSortedSet()
        assertEquals(
            sortedSetOf(
                "AccessibilityGuard.kt",
                "NotifyRuleStore.kt",
                "PrefsListStore.kt",
                "PromptStore.kt",
                "ScheduleAlarms.kt",
                "ScheduleStore.kt",
                "SettingsOf.kt",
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
