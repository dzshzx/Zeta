package com.dzshzx.zeta.core.hub

import android.app.Application
import android.content.Context
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.HubImportedSettings
import com.dzshzx.zeta.core.LinuxEnv
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.SavedPromptStore
import com.dzshzx.zeta.core.SavedPrompts
import com.dzshzx.zeta.core.SessionSort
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
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.settings.BackupFile
import com.dzshzx.zeta.ui.settings.BackupWrite
import com.dzshzx.zeta.ui.settings.HUB_STEP_KEYS
import com.dzshzx.zeta.ui.settings.SettingsBackup
import com.dzshzx.zeta.ui.settings.applyBackup
import com.dzshzx.zeta.ui.settings.backupSnapshot
import com.dzshzx.zeta.ui.settings.cwdProblem
import com.dzshzx.zeta.ui.settings.writeBackup
import java.io.File
import java.time.LocalTime
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** 真 `zeta-hub` 偏好/排序/置顶/备份导出导入端到端验证，以及删除设备时的定时/通知规则清理测试。 */
@RunWith(RobolectricTestRunner::class)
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
        ScheduleStore.reload(app)
        NotifyRuleStore.reload(app)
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

    @Test
    fun hubPrefsSortAndBackupRoundTripThroughRealZetaHubWithoutWritingHubKeysToZetaXml() {
        val runtime =
            ZetaRuntime(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridge = true,
                    startAndroidServices = false,
                    transportOverride = null,
                    hubProgram = ::hubBinary,
                )
                .also(runtimes::add)
        val deviceSettings = runtime.deviceSettings
        runtime.settings.env =
            LinuxEnvConfig(LinuxEnv.OWN_ROOTFS, "zeta", 1000, 1000, "/home/zeta", "/home/zeta")
        assertTrue(runtime.host.zetaHub.start() > 0L)

        // 1. 修改归属中枢的设置与排序：落盘进 files/hub/zeta.json，不写进 zeta.xml（dark 除外，仅单向首帧缓存）
        deviceSettings.setDarkTheme(true)
        deviceSettings.setAutoLoadRemoteImages(true)
        deviceSettings.setAutoUpdateCheck(false)
        deviceSettings.setUpdateCheckedAt(1_795_000_300_000L)
        deviceSettings.setUpdateNotified(905)
        deviceSettings.setLocalClaude(
            Backends.LOCAL,
            autoCompact = false,
            compactPercent = 70,
            autoTitle = false,
        )
        deviceSettings.setDefaultHarness(Backends.LOCAL, Harnesses.AGY)
        runtime.sessionList.setSort(SessionSort.Created)
        val pinUuid = "0a1b2c3d-0000-4000-8000-000000000001"
        assertTrue(runtime.bridge.sessions.importPins(listOf(pinUuid)))
        runtime.prompts.replace(listOf(SavedPrompt("p1", "简报", "总结今日进展"))).getOrThrow()
        runtime.settings.keepScreenOn = false
        runtime.host.flushSync()

        val xmlAll = app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE).all
        assertEquals(true, xmlAll["dark"])
        for (hubOnly in SettingsBackup.HUB_ONLY_KEYS) {
            assertFalse("$hubOnly 不应写入 zeta.xml", hubOnly in xmlAll)
        }
        assertFalse("updateCheckedAt 不应写入 zeta.xml", "updateCheckedAt" in xmlAll)
        assertFalse("updateNotified 不应写入 zeta.xml", "updateNotified" in xmlAll)

        // 2. 导出备份（合并 zeta.xml 与中枢实时状态），清空/翻转后再导入，核对两处完全还原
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
        deviceSettings.setAutoUpdateCheck(true)
        deviceSettings.setLocalClaude(
            Backends.LOCAL,
            autoCompact = true,
            clearCompactPercent = true,
            autoTitle = true,
        )
        deviceSettings.setDefaultHarness(Backends.LOCAL, Harnesses.CLAUDE)
        runtime.sessionList.setSort(SessionSort.Replied)
        assertTrue(runtime.bridge.sessions.importPins(emptyList()))
        runtime.prompts.replace(emptyList()).getOrThrow()
        runtime.settings.keepScreenOn = true
        runtime.host.flushSync()
        assertNull("清空 dark 后冷启动首帧缓存也应清除", runtime.settings.darkThemeCache)

        val plan = SettingsBackup.plan(parsed, snapshotOf(runtime))
        val changedKeys = plan.changes.map { it.key }.toSet()
        for (key in
            listOf(
                "dark",
                "autoLoadRemoteImages",
                "autoUpdateCheck",
                "autoCompact",
                "autoCompactPercent",
                "autoTitle",
                "defaultHarness",
                "sessionSort",
                "pinnedSessions",
                "savedPrompts",
                "keepScreenOn",
            )) {
            assertTrue("导入计划应包含 $key，实际：$changedKeys", key in changedKeys)
        }
        val writes = SettingsBackup.writes(parsed, plan)
        assertEquals(
            BackupWrite.Done,
            writeBackup(app, runtime.settings, runtime.prompts, runtime.host.hubBridge, writes)
                .status,
        )
        deviceSettings.applyImported(HubImportedSettings.fromWrites(writes))

        val prefsAfter = runtime.bridge.config.readPrefs()!!
        assertEquals(true, prefsAfter.dark)
        assertEquals(true, runtime.settings.darkThemeCache)
        assertTrue(prefsAfter.autoLoadRemoteImages)
        assertFalse(prefsAfter.autoUpdateCheck)
        assertEquals(SessionSort.Created, prefsAfter.sessionSort)
        val claudeAfter = runtime.bridge.config.readLocalClaude(Backends.LOCAL)!!
        assertFalse(claudeAfter.autoCompact)
        assertEquals(70, claudeAfter.compactPercent)
        assertFalse(claudeAfter.autoTitle)
        assertEquals(Harnesses.AGY, deviceSettings.defaultHarness(Backends.LOCAL))
        assertEquals(setOf(pinUuid), runtime.bridge.sessions.listPins())
        assertEquals(
            listOf("简报" to "总结今日进展"),
            runtime.prompts.load().map { it.name to it.text },
        )
        assertFalse(runtime.settings.keepScreenOn)

        // 再比对一次应无任何差异，且 zeta.xml 仍不含任何仅存中枢的键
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
                via = RemoteHost.Via.Debian,
            )
        val ghostId = "r-ghost999"

        val settings = Settings.of(app)
        settings.env =
            LinuxEnvConfig(LinuxEnv.OWN_ROOTFS, "zeta", 1000, 1000, "/home/zeta", "/workspace")
        ScheduleStore.update(app) {
            listOf(
                sampleTask("t-local", Backends.LOCAL),
                sampleTask("t-alive", aliveRemote.id),
                sampleTask("t-ghost", ghostId),
            )
        }
        NotifyRuleStore.update(app) {
            listOf(
                sampleRule("n-local", Backends.LOCAL),
                sampleRule("n-alive", aliveRemote.id),
                sampleRule("n-ghost", ghostId),
            )
        }
        assertEquals(3, ScheduleStore.load(app).size)
        assertEquals(3, NotifyRuleStore.load(app).size)

        val runtime =
            ZetaRuntime(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridge = false,
                    startAndroidServices = false,
                )
                .also(runtimes::add)
        // 离线启动时无远程设备，残留定时任务与通知规则均被清理
        assertEquals(listOf("t-local"), ScheduleStore.load(app).map { it.id })
        assertEquals(listOf("n-local"), NotifyRuleStore.load(app).map { it.id })

        // 加上在用设备并写入规则，删除该设备时即刻清理其定时任务与通知规则
        runtime.deviceSettings.updateRemoteHosts(listOf(aliveRemote))
        ScheduleStore.update(app) {
            listOf(sampleTask("t-local", Backends.LOCAL), sampleTask("t-alive", aliveRemote.id))
        }
        NotifyRuleStore.update(app) {
            listOf(sampleRule("n-local", Backends.LOCAL), sampleRule("n-alive", aliveRemote.id))
        }
        runtime.deviceSettings.updateRemoteHosts(emptyList())
        assertEquals(listOf("t-local"), ScheduleStore.load(app).map { it.id })
        assertEquals(listOf("n-local"), NotifyRuleStore.load(app).map { it.id })
    }

    @Test
    fun cwdProblemChecksViaComposerBridgeWithoutMutatingDefaultCwd() {
        val calls = mutableListOf<Pair<String, List<String>>>()
        var replyKinds: List<String> = listOf("folder")
        val transport =
            InMemoryHubTransport()
                .apply {
                    onCall("composer.check_paths") { params ->
                        val backend = params["backend"]!!.jsonPrimitive.content
                        val paths = params["paths"]!!.jsonArray.map { it.jsonPrimitive.content }
                        calls += backend to paths
                        buildJsonObject {
                            put("kinds", JsonArray(replyKinds.map(::JsonPrimitive)))
                        }
                    }
                }
                .also(transports::add)
        val settings = Settings.of(app)
        lateinit var bridge: HubBridge
        val deviceSettings = DeviceSettingsStore(settings = settings, bridgeProvider = { bridge })
        bridge = HubBridge(deviceSettings = deviceSettings) { transport }.also(bridges::add)

        // 1. 尚未配置本机 Linux 环境时直接返回提示，不调中枢
        settings.env = null
        assertEquals(
            Strings.settingsBackupCwdNoEnv(),
            cwdProblem(settings, deviceSettings, bridge, "/workspace/demo"),
        )
        assertTrue(calls.isEmpty())

        // 2. 与当前默认工作目录相同时提前返回 null，不调中枢
        settings.env =
            LinuxEnvConfig(LinuxEnv.OWN_ROOTFS, "zeta", 1000, 1000, "/home/zeta", "/workspace")
        assertNull(cwdProblem(settings, deviceSettings, bridge, "/workspace"))
        assertTrue(calls.isEmpty())

        // 3. 不同目录经 composer.check_paths 校验，绝不覆盖已保存的默认工作目录
        replyKinds = listOf("folder")
        assertNull(cwdProblem(settings, deviceSettings, bridge, "/workspace/proj"))
        assertEquals(listOf(Backends.LOCAL to listOf("/workspace/proj")), calls)
        assertEquals("/workspace", deviceSettings.defaultCwd(Backends.LOCAL))

        replyKinds = listOf("missing")
        assertEquals(
            Strings.settingsBackupCwdMissing(),
            cwdProblem(settings, deviceSettings, bridge, "/workspace/missing"),
        )
        replyKinds = listOf("file")
        assertEquals(
            Strings.settingsBackupCwdIsFile(),
            cwdProblem(settings, deviceSettings, bridge, "/workspace/file.txt"),
        )
        replyKinds = listOf("denied")
        assertEquals(
            Strings.settingsBackupCwdDenied(),
            cwdProblem(settings, deviceSettings, bridge, "/root/secret"),
        )
        replyKinds = listOf("unknown")
        assertEquals(
            Strings.settingsBackupCwdUnknown(),
            cwdProblem(settings, deviceSettings, bridge, "/workspace/err"),
        )
        replyKinds = emptyList()
        assertEquals(
            Strings.settingsBackupCwdUnknown(),
            cwdProblem(settings, deviceSettings, bridge, "/workspace/empty"),
        )

        // 4. 桥接为空时返回 Unknown 提示
        assertEquals(
            Strings.settingsBackupCwdUnknown(),
            cwdProblem(settings, deviceSettings, null, "/workspace/other"),
        )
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
        ScheduleStore.update(app) { listOf(sampleTask("t-keep", Backends.LOCAL)) }
        val keep = runtime.settings.keepScreenOn
        val writes = mapOf("dark" to true, "keepScreenOn" to !keep, ScheduleStore.key to "[]")
        assertEquals(
            BackupWrite.HubNotReady,
            writeBackup(app, runtime.settings, runtime.prompts, runtime.host.hubBridge, writes)
                .status,
        )
        assertEquals(keep, runtime.settings.keepScreenOn)
        assertEquals(listOf("t-keep"), ScheduleStore.load(app).map { it.id })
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
        val writes = mapOf("autoUpdateCheck" to false, "keepScreenOn" to !keep)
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
            object : HubTransport by realClient {
                override fun call(
                    method: String,
                    params: JsonObject,
                    timeoutMs: Long,
                    onResult: ((JsonElement) -> Unit)?,
                ): JsonElement {
                    if (method == "prompts.replace" && failPromptsReplace) {
                        throw HubException("simulated prompt replace failure")
                    }
                    return realClient.call(method, params, timeoutMs, onResult)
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
        runtime.settings.env =
            LinuxEnvConfig(LinuxEnv.OWN_ROOTFS, "zeta", 1000, 1000, "/home/zeta", "/workspace")
        assertTrue(realClient.start() > 0L)
        deviceSettings.setAutoUpdateCheck(true)
        deviceSettings.setLocalClaude(Backends.LOCAL, autoCompact = true)
        runtime.sessionList.setSort(SessionSort.Replied)
        runtime.host.flushSync()
        // 偏好、本机 Claude 配置、会话排序依次经真 zeta-hub 写成，常用指令那步没写成，工作目录那步没走到
        failPromptsReplace = true
        val cwd = deviceSettings.defaultCwd(Backends.LOCAL)
        val keep = runtime.settings.keepScreenOn
        val prompts = listOf(SavedPrompt("p1", "简报", "总结今日进展"))
        val writes =
            mapOf(
                "autoUpdateCheck" to false,
                "autoCompact" to false,
                "sessionSort" to SessionSort.Created.key,
                SavedPrompts.KEY to SavedPrompts.encode(prompts),
                "cwd" to "/workspace/other",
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

        // 中枢里前几步已是新值，内存跟上；没写成的和没走到的留着原值
        assertFalse(runtime.bridge.config.readPrefs()!!.autoUpdateCheck)
        assertFalse(deviceSettings.autoUpdateCheck)
        assertFalse(runtime.bridge.config.readLocalClaude(Backends.LOCAL)!!.autoCompact)
        assertFalse(deviceSettings.claudeLocal(Backends.LOCAL).autoCompact)
        assertEquals(SessionSort.Created, runtime.bridge.config.readPrefs()!!.sessionSort)
        assertEquals(SessionSort.Created, runtime.sessionList.sort)
        assertEquals(cwd, deviceSettings.defaultCwd(Backends.LOCAL))
        assertEquals(keep, runtime.settings.keepScreenOn)
    }

    @Test
    fun everyHubKeyHasAWriteStep() {
        // 写中枢的各步只认自己管到的项：中枢的项没有对应的一步时，导入会悄悄不写它
        assertEquals(SettingsBackup.HUB_KEYS + "cwd", HUB_STEP_KEYS)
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
