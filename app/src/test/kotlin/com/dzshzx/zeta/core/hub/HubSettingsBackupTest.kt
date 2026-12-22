package com.dzshzx.zeta.core.hub

import android.app.Application
import android.content.Context
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.SavedPromptStore
import com.dzshzx.zeta.core.SavedPrompts
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.updateRemoteHosts
import com.dzshzx.zeta.ui.settings.BackupFile
import com.dzshzx.zeta.ui.settings.BackupWrite
import com.dzshzx.zeta.ui.settings.HUB_STEP_KEYS
import com.dzshzx.zeta.ui.settings.SettingsBackup
import com.dzshzx.zeta.ui.settings.applyBackup
import com.dzshzx.zeta.ui.settings.backupSnapshot
import com.dzshzx.zeta.ui.settings.writeBackup
import java.io.File
import java.time.LocalTime
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubSettingsBackupTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-settings-backup-test")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val tempDir: File
        get() = tempDirRule.file

    private lateinit var key: SshKey
    private val runtimes = mutableListOf<ZetaRuntime>()
    private val bridges = mutableListOf<HubBridge>()
    private val transports = mutableListOf<InMemoryHubTransport>()
    private val clients = mutableListOf<ZetaHubClient>()

    @Before
    fun setUp() {
        key = SshKey.generate("zeta-settings-backup-test")
    }

    @After
    fun tearDown() {
        bridges.forEach { runCatching { it.close() } }
        bridges.clear()
        runtimes.forEach { runCatching { it.host.shutdown() } }
        runtimes.clear()
        transports.forEach { runCatching { it.shutdown() } }
        transports.clear()
        clients.forEach { runCatching { it.shutdown() } }
        clients.clear()
    }

    private fun snapshotOf(runtime: ZetaRuntime): Map<String, Any?> =
        backupSnapshot(
            runtime.settings,
            runtime.deviceSettings,
            runtime.sessionList,
            runtime.prompts,
            runtime.host.hubBridge,
        )

    private fun intercepting(
        delegate: HubTransport,
        beforeCall: (String, JsonObject) -> Unit,
    ): HubTransport =
        object : HubTransport by delegate {
            override fun call(
                method: String,
                params: JsonObject,
                timeoutMs: Long,
                onResult: ((JsonElement) -> Unit)?,
            ): JsonElement {
                beforeCall(method, params)
                return delegate.call(method, params, timeoutMs, onResult)
            }
        }

    @Test
    fun hubPrefsSortAndBackupRoundTripThroughRealZetaHubWithoutWritingHubKeysToZetaXml() {
        val hubDir = File(tempDir, "hub-roundtrip").apply { mkdirs() }
        val assetsDir = fakeHubAssets(tempDir, "roundtrip-backup")
        val realClient = realHubClient(key, assetsDir, hubDir, "Pixel-Backup").also(clients::add)
        val runtime =
            ZetaRuntime(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridge = true,
                    startAndroidServices = false,
                    transportOverride = realClient,
                )
                .also(runtimes::add)
        val deviceSettings = runtime.deviceSettings
        assertTrue(realClient.start() > 0L)

        deviceSettings.setDarkTheme(true)
        deviceSettings.setAutoLoadRemoteImages(true)
        deviceSettings.setWrapLines(false)
        runtime.settings.autoUpdateCheck = false
        runtime.settings.updateCheckedAt = 1_795_000_300_000L
        runtime.settings.updateNotified = 905
        val pinUuid = "r-1/0a1b2c3d-0000-4000-8000-000000000001"
        assertTrue(runtime.bridge.sessions.importPins(listOf(pinUuid)))
        runtime.prompts.replace(listOf(SavedPrompt("p1", "简报", "总结今日进展"))).getOrThrow()
        runtime.settings.keepScreenOn = false
        runtime.host.flushSync()

        val xmlAll = app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE).all
        assertEquals(true, xmlAll["dark"])
        for (hubOnly in SettingsBackup.HUB_ONLY_KEYS) {
            assertFalse("$hubOnly 不应写入 zeta.xml", hubOnly in xmlAll)
        }
        assertEquals(false, xmlAll["autoUpdateCheck"])
        assertEquals(1_795_000_300_000L, xmlAll["updateCheckedAt"])
        assertEquals(905, xmlAll["updateNotified"])

        val exported =
            SettingsBackup.export(
                snapshotOf(runtime),
                app = "0.8.0-test",
                exportedAt = "2026-11-30T10:00:00+08:00",
            )
        val parsed = SettingsBackup.parse(exported) as BackupFile.Valid
        assertTrue("导出快照校验不应有跳过项：${parsed.skipped}", parsed.skipped.isEmpty())

        deviceSettings.setDarkTheme(null)
        deviceSettings.setAutoLoadRemoteImages(false)
        deviceSettings.setWrapLines(true)
        runtime.settings.autoUpdateCheck = true
        assertTrue(runtime.bridge.sessions.importPins(emptyList()))
        runtime.prompts.replace(emptyList()).getOrThrow()
        runtime.settings.keepScreenOn = true
        runtime.host.flushSync()
        assertNull("清空 dark 后冷启动首帧种子也应清除", runtime.settings.readDarkThemeSeed())

        val plan = SettingsBackup.plan(parsed, snapshotOf(runtime))
        val changedKeys = plan.changes.map { it.key }.toSet()
        for (key in
            listOf(
                "dark",
                "autoLoadRemoteImages",
                "wrapLines",
                "autoUpdateCheck",
                "pinnedSessions",
                "savedPrompts",
                "keepScreenOn",
            )) {
            assertTrue("导入计划应包含 $key，实际：$changedKeys", key in changedKeys)
        }
        val writes = SettingsBackup.writes(parsed, plan)
        val result =
            writeBackup(app, runtime.settings, runtime.prompts, runtime.host.hubBridge, writes)
        assertEquals(BackupWrite.Done, result.status)
        deviceSettings.applyImported(result.imported)

        val prefsAfter = runtime.bridge.config.readPrefs()!!
        assertEquals(true, prefsAfter.dark)
        assertEquals(true, runtime.settings.readDarkThemeSeed())
        assertTrue(prefsAfter.autoLoadRemoteImages)
        assertFalse(prefsAfter.wrapLines)
        assertFalse(runtime.settings.autoUpdateCheck)
        assertEquals(setOf(pinUuid), runtime.bridge.sessions.listPins())
        assertEquals(
            listOf("简报" to "总结今日进展"),
            runtime.prompts.load().map { it.name to it.text },
        )
        assertFalse(runtime.settings.keepScreenOn)

        val secondPlan = SettingsBackup.plan(parsed, snapshotOf(runtime))
        assertTrue("导入后再次比对不应再有变更：${secondPlan.changes}", secondPlan.changes.isEmpty())
        val xmlAfter = app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE).all
        for (hubOnly in SettingsBackup.HUB_ONLY_KEYS) {
            assertFalse("导入后 $hubOnly 仍不应写入 zeta.xml", hubOnly in xmlAfter)
        }
    }

    @Test
    fun startupCleansStaleSchedulesAndNotifyRulesForDeletedDevices() {
        val aliveRemote =
            RemoteHost(
                id = "r-alive001",
                customName = "在用主机",
                target = "alive-box",
                home = "/home/alive",
                defaultCwd = "/home/alive",
            )
        val ghostId = "r-ghost999"

        val preSchedules = ScheduleStore()
        val preNotifyRules = NotifyRuleStore()
        preSchedules.update(app) {
            listOf(
                sampleTask("t-alive", aliveRemote.id),
                sampleTask("t-ghost", ghostId),
            )
        }
        preNotifyRules.update(app) {
            listOf(
                sampleRule("n-alive", aliveRemote.id),
                sampleRule("n-ghost", ghostId),
            )
        }
        assertEquals(2, preSchedules.load(app).size)
        assertEquals(2, preNotifyRules.load(app).size)

        val runtime =
            ZetaRuntime(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridge = false,
                    startAndroidServices = false,
                )
                .also(runtimes::add)
        assertTrue(runtime.schedules.load(app).isEmpty())
        assertTrue(runtime.notifyRules.load(app).isEmpty())

        runtime.deviceSettings.updateRemoteHosts(listOf(aliveRemote))
        runtime.schedules.update(app) {
            listOf(sampleTask("t-alive", aliveRemote.id), sampleTask("t-ghost", ghostId))
        }
        runtime.notifyRules.update(app) {
            listOf(sampleRule("n-alive", aliveRemote.id), sampleRule("n-ghost", ghostId))
        }
        runtime.deviceSettings.updateRemoteHosts(emptyList())
        assertTrue(runtime.schedules.load(app).isEmpty())
        assertTrue(runtime.notifyRules.load(app).isEmpty())
    }

    @Test
    fun importWithoutHubBridgesFailsBeforeTouchingLocalSettings() {
        val runtime =
            ZetaRuntime(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridge = false,
                    startAndroidServices = false,
                )
                .also(runtimes::add)
        runtime.schedules.update(app) { listOf(sampleTask("t-keep", "r-keep")) }
        val keep = runtime.settings.keepScreenOn
        val writes = mapOf("dark" to true, "keepScreenOn" to !keep, runtime.schedules.key to "[]")
        assertEquals(
            BackupWrite.HubNotReady,
            writeBackup(
                    app,
                    runtime.settings,
                    runtime.prompts,
                    runtime.host.hubBridge,
                    writes,
                    runtime.schedules,
                    runtime.notifyRules,
                )
                .status,
        )
        assertEquals(keep, runtime.settings.keepScreenOn)
        assertEquals(listOf("t-keep"), runtime.schedules.load(app).map { it.id })
    }

    @Test
    fun importWhenHubCannotStartLeavesLocalSettingsAlone() {
        val runtime =
            ZetaRuntime(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridge = true,
                    startAndroidServices = false,
                    transportOverride = null,
                    hubProgram = { File(tempDir, "missing-hub-bin") },
                )
                .also(runtimes::add)
        val keep = runtime.settings.keepScreenOn
        val writes = mapOf("autoLoadRemoteImages" to true, "keepScreenOn" to !keep)
        assertEquals(
            BackupWrite.HubFailed,
            writeBackup(app, runtime.settings, runtime.prompts, runtime.host.hubBridge, writes)
                .status,
        )
        assertEquals(keep, runtime.settings.keepScreenOn)
    }

    @Test
    fun failedPromptReplaceFailsImport() {
        var failReplace = true
        val transport =
            InMemoryHubTransport()
                .apply {
                    onCall("prompts.replace") { params ->
                        if (failReplace) throw HubException("prompt replace failed")
                        params
                    }
                }
                .also(transports::add)
        val settings = Settings.of(app)
        val bridge = HubBridge { transport }.also(bridges::add)
        val promptStore = SavedPromptStore { bridge }
        val keep = settings.keepScreenOn
        val prompts = listOf(SavedPrompt("p1", "简报", "总结今日进展"))
        val writes =
            mapOf(SavedPrompts.KEY to SavedPrompts.encode(prompts), "keepScreenOn" to !keep)
        assertEquals(
            BackupWrite.HubFailed,
            writeBackup(app, settings, promptStore, bridge, writes).status,
        )
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(keep, settings.keepScreenOn)
        assertTrue(bridge.composer.observedPrompts.isEmpty())

        failReplace = false
        assertEquals(
            BackupWrite.Done,
            writeBackup(app, settings, promptStore, bridge, writes).status,
        )
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(!keep, settings.keepScreenOn)
        assertEquals(listOf("p1"), bridge.composer.observedPrompts.map { it.id })
    }

    @Test
    fun hubStepsWrittenBeforeAFailureShowUpInMemory() {
        val hubDir = File(tempDir, "hub-partial").apply { mkdirs() }
        val assetsDir = fakeHubAssets(tempDir, "partial-backup")
        val realClient = realHubClient(key, assetsDir, hubDir, "Pixel-Backup").also(clients::add)
        var failPromptsReplace = false
        val failingPromptsTransport =
            intercepting(realClient) { method, _ ->
                if (method == "prompts.replace" && failPromptsReplace) {
                    throw HubException("simulated prompt replace failure")
                }
            }
        val runtime =
            ZetaRuntime(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridge = true,
                    startAndroidServices = false,
                    transportOverride = failingPromptsTransport,
                )
                .also(runtimes::add)
        val deviceSettings = runtime.deviceSettings
        assertTrue(realClient.start() > 0L)
        runtime.settings.autoUpdateCheck = true
        deviceSettings.setAutoLoadRemoteImages(false)
        runtime.host.flushSync()
        failPromptsReplace = true
        val keep = runtime.settings.keepScreenOn
        val prompts = listOf(SavedPrompt("p1", "简报", "总结今日进展"))
        val writes =
            mapOf(
                "autoLoadRemoteImages" to true,
                SavedPrompts.KEY to SavedPrompts.encode(prompts),
                "keepScreenOn" to !keep,
            )

        assertEquals(
            BackupWrite.HubFailed,
            runBlocking {
                applyBackup(
                    app,
                    runtime.settings,
                    deviceSettings,
                    runtime.conversations,
                    runtime.prompts,
                    runtime.host.hubBridge,
                    writes,
                )
            },
        )

        assertTrue(runtime.bridge.config.readPrefs()!!.autoLoadRemoteImages)
        assertTrue(deviceSettings.autoLoadRemoteImages)
        assertEquals(keep, runtime.settings.keepScreenOn)
    }

    @Test
    fun everyHubKeyHasAWriteStep() {
        assertEquals(SettingsBackup.HUB_KEYS, HUB_STEP_KEYS)
    }

    private fun sampleTask(id: String, backend: String) =
        ScheduledTask(
            id = id,
            name = id,
            prompt = "run",
            rule = ScheduleRule.Daily(LocalTime.of(8, 0)),
            backend = backend,
        )

    private fun sampleRule(id: String, backend: String) =
        NotifyRule(
            id = id,
            name = id,
            packageName = "com.example.app",
            appLabel = "示例",
            prompt = "handle",
            backend = backend,
        )
}
