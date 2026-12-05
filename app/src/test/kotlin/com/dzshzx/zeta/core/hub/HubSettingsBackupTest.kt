package com.dzshzx.zeta.core.hub

import android.app.Application
import android.content.Context
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.AndroidHubPlatform
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.LinuxEnv
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.PathKind
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.SavedPrompts
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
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
    private val platforms = mutableListOf<AndroidHubPlatform>()

    @Before
    fun setUp() {
        key = SshKey.generate("zeta-settings-backup-test")
        ScheduleStore.reload(app)
        NotifyRuleStore.reload(app)
    }

    @After
    fun tearDown() {
        platforms.forEach { runCatching { it.shutdownHub() } }
        platforms.clear()
    }

    @Test
    fun hubPrefsSortAndBackupRoundTripThroughRealZetaHubWithoutWritingHubKeysToZetaXml() {
        val platform =
            AndroidHubPlatform(
                    app = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    hubProgram = ::hubBinary,
                )
                .also(platforms::add)
        val hub = ConversationHub(platform)
        hub.settings.env =
            LinuxEnvConfig(LinuxEnv.OWN_ROOTFS, "zeta", 1000, 1000, "/home/zeta", "/home/zeta")
        assertTrue(platform.zetaHub.start() > 0L)

        // 1. 修改归属中枢的设置与排序：落盘进 files/hub/zeta.json，不写进 zeta.xml（dark 除外，仅单向首帧缓存）
        hub.setDarkTheme(true)
        hub.setAutoLoadRemoteImages(true)
        hub.setAutoUpdateCheck(false)
        hub.setUpdateCheckedAt(1_795_000_300_000L)
        hub.setUpdateNotified(905)
        hub.setLocalClaude(
            Backends.LOCAL,
            autoCompact = false,
            compactPercent = 70,
            autoTitle = false,
        )
        hub.setDefaultHarness(Backends.LOCAL, Harnesses.AGY)
        hub.sessionList.setSort(SessionSort.Created)
        val pinUuid = "0a1b2c3d-0000-4000-8000-000000000001"
        assertTrue(hub.sessionList.bridge!!.importPins(listOf(pinUuid)))
        hub.prompts.replace(listOf(SavedPrompt("p1", "简报", "总结今日进展"))).getOrThrow()
        hub.settings.keepScreenOn = false
        platform.flushHubSync()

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
                backupSnapshot(hub),
                app = "0.8.0-test",
                exportedAt = "2026-11-30T10:00:00+08:00",
            )
        val parsed = SettingsBackup.parse(exported) as BackupFile.Valid
        assertTrue("导出快照校验不应有跳过项：${parsed.skipped}", parsed.skipped.isEmpty())

        hub.setDarkTheme(null)
        hub.setAutoLoadRemoteImages(false)
        hub.setAutoUpdateCheck(true)
        hub.setLocalClaude(
            Backends.LOCAL,
            autoCompact = true,
            clearCompactPercent = true,
            autoTitle = true,
        )
        hub.setDefaultHarness(Backends.LOCAL, Harnesses.CLAUDE)
        hub.sessionList.setSort(SessionSort.Replied)
        assertTrue(hub.sessionList.bridge!!.importPins(emptyList()))
        hub.prompts.replace(emptyList()).getOrThrow()
        hub.settings.keepScreenOn = true
        platform.flushHubSync()
        assertNull("清空 dark 后冷启动首帧缓存也应清除", hub.settings.darkThemeCache)

        val plan = SettingsBackup.plan(parsed, backupSnapshot(hub))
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
        assertEquals(BackupWrite.Done, writeBackup(app, hub, writes).status)
        hub.applyImportedHubState(writes)

        val prefsAfter = hub.configBridge!!.readPrefs()!!
        assertEquals(true, prefsAfter.dark)
        assertEquals(true, hub.settings.darkThemeCache)
        assertTrue(prefsAfter.autoLoadRemoteImages)
        assertFalse(prefsAfter.autoUpdateCheck)
        assertEquals(SessionSort.Created, prefsAfter.sessionSort)
        val claudeAfter = hub.configBridge!!.readLocalClaude(Backends.LOCAL)!!
        assertFalse(claudeAfter.autoCompact)
        assertEquals(70, claudeAfter.compactPercent)
        assertFalse(claudeAfter.autoTitle)
        assertEquals(Harnesses.AGY, hub.defaultHarness(Backends.LOCAL))
        assertEquals(setOf(pinUuid), hub.sessionList.bridge!!.listPins())
        assertEquals(
            listOf("简报" to "总结今日进展"),
            hub.prompts.load().map { it.name to it.text },
        )
        assertFalse(hub.settings.keepScreenOn)

        // 再比对一次应无任何差异，且 zeta.xml 仍不含任何仅存中枢的键
        val secondPlan = SettingsBackup.plan(parsed, backupSnapshot(hub))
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

        val platform =
            AndroidHubPlatform(
                    app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridges = false,
                )
                .also(platforms::add)
        val hub = ConversationHub(platform)
        // 离线启动时无远程设备，残留定时任务与通知规则均被清理
        assertEquals(listOf("t-local"), ScheduleStore.load(app).map { it.id })
        assertEquals(listOf("n-local"), NotifyRuleStore.load(app).map { it.id })

        // 加上在用设备并写入规则，删除该设备时即刻清理其定时任务与通知规则
        hub.updateRemoteHosts(listOf(aliveRemote))
        ScheduleStore.update(app) {
            listOf(sampleTask("t-local", Backends.LOCAL), sampleTask("t-alive", aliveRemote.id))
        }
        NotifyRuleStore.update(app) {
            listOf(sampleRule("n-local", Backends.LOCAL), sampleRule("n-alive", aliveRemote.id))
        }
        hub.updateRemoteHosts(emptyList())
        assertEquals(listOf("t-local"), ScheduleStore.load(app).map { it.id })
        assertEquals(listOf("n-local"), NotifyRuleStore.load(app).map { it.id })
    }

    @Test
    fun cwdProblemChecksViaComposerBridgeWithoutMutatingDefaultCwd() {
        val platform =
            AndroidHubPlatform(
                    app = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    hubProgram = { File(tempDir, "missing-hub-bin") },
                )
                .also(platforms::add)
        val hub = ConversationHub(platform)
        val calls = mutableListOf<Pair<String, List<String>>>()
        var reply: List<PathKind> = listOf(PathKind.Folder)
        val fakeComposer =
            FakeComposerBridge(hub.drafts) { backend, paths ->
                calls += backend to paths
                reply
            }
        hub.attachComposerBridge(fakeComposer)

        // 1. 尚未配置本机 Linux 环境时直接返回提示，不调中枢
        hub.settings.env = null
        assertEquals(Strings.settingsBackupCwdNoEnv(), cwdProblem(hub, "/workspace/demo"))
        assertTrue(calls.isEmpty())

        // 2. 与当前默认工作目录相同时提前返回 null，不调中枢
        hub.settings.env =
            LinuxEnvConfig(LinuxEnv.OWN_ROOTFS, "zeta", 1000, 1000, "/home/zeta", "/workspace")
        assertNull(cwdProblem(hub, "/workspace"))
        assertTrue(calls.isEmpty())

        // 3. 不同目录经 composerBridge.checkPaths 校验，绝不覆盖已保存的默认工作目录
        reply = listOf(PathKind.Folder)
        assertNull(cwdProblem(hub, "/workspace/proj"))
        assertEquals(listOf(Backends.LOCAL to listOf("/workspace/proj")), calls)
        assertEquals("/workspace", hub.defaultCwd(Backends.LOCAL))

        reply = listOf(PathKind.Missing)
        assertEquals(Strings.settingsBackupCwdMissing(), cwdProblem(hub, "/workspace/missing"))
        reply = listOf(PathKind.File)
        assertEquals(Strings.settingsBackupCwdIsFile(), cwdProblem(hub, "/workspace/file.txt"))
        reply = listOf(PathKind.Denied)
        assertEquals(Strings.settingsBackupCwdDenied(), cwdProblem(hub, "/root/secret"))
        reply = listOf(PathKind.Unknown)
        assertEquals(Strings.settingsBackupCwdUnknown(), cwdProblem(hub, "/workspace/err"))
        reply = emptyList()
        assertEquals(Strings.settingsBackupCwdUnknown(), cwdProblem(hub, "/workspace/empty"))

        // 4. 桥接为空时返回 Unknown 提示
        hub.detachComposerBridge()
        assertEquals(Strings.settingsBackupCwdUnknown(), cwdProblem(hub, "/workspace/other"))
    }

    @Test
    fun importWithoutHubBridgesFailsBeforeTouchingLocalSettings() {
        val platform =
            AndroidHubPlatform(
                    app = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridges = false,
                )
                .also(platforms::add)
        val hub = ConversationHub(platform)
        ScheduleStore.update(app) { listOf(sampleTask("t-keep", Backends.LOCAL)) }
        val keep = hub.settings.keepScreenOn
        val writes = mapOf("dark" to true, "keepScreenOn" to !keep, ScheduleStore.key to "[]")
        assertEquals(BackupWrite.HubNotReady, writeBackup(app, hub, writes).status)
        assertEquals(keep, hub.settings.keepScreenOn)
        assertEquals(listOf("t-keep"), ScheduleStore.load(app).map { it.id })
    }

    @Test
    fun importWhenHubCannotStartLeavesLocalSettingsAlone() {
        val platform =
            AndroidHubPlatform(
                    app = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    hubProgram = { File(tempDir, "missing-hub-bin") },
                )
                .also(platforms::add)
        val hub = ConversationHub(platform)
        val keep = hub.settings.keepScreenOn
        val writes = mapOf("autoUpdateCheck" to false, "keepScreenOn" to !keep)
        assertEquals(BackupWrite.HubFailed, writeBackup(app, hub, writes).status)
        assertEquals(keep, hub.settings.keepScreenOn)
    }

    @Test
    fun failedPromptReplaceFailsImport() {
        val platform =
            AndroidHubPlatform(
                    app = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridges = false,
                )
                .also(platforms::add)
        val hub = ConversationHub(platform)
        val composer = FakeComposerBridge(hub.drafts).apply { failReplace = true }
        hub.attachComposerBridge(composer)
        val keep = hub.settings.keepScreenOn
        val prompts = listOf(SavedPrompt("p1", "简报", "总结今日进展"))
        val writes =
            mapOf(SavedPrompts.KEY to SavedPrompts.encode(prompts), "keepScreenOn" to !keep)
        assertEquals(BackupWrite.HubFailed, writeBackup(app, hub, writes).status)
        assertEquals(keep, hub.settings.keepScreenOn)
        assertTrue(composer.observedPrompts.isEmpty())

        composer.failReplace = false
        assertEquals(BackupWrite.Done, writeBackup(app, hub, writes).status)
        assertEquals(!keep, hub.settings.keepScreenOn)
        assertEquals(listOf("p1"), composer.observedPrompts.map { it.id })
    }

    @Test
    fun hubStepsWrittenBeforeAFailureShowUpInMemory() {
        val platform =
            AndroidHubPlatform(
                    app = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    hubProgram = ::hubBinary,
                )
                .also(platforms::add)
        val hub = ConversationHub(platform)
        hub.settings.env =
            LinuxEnvConfig(LinuxEnv.OWN_ROOTFS, "zeta", 1000, 1000, "/home/zeta", "/workspace")
        assertTrue(platform.zetaHub.start() > 0L)
        hub.setAutoUpdateCheck(true)
        hub.setLocalClaude(Backends.LOCAL, autoCompact = true)
        hub.sessionList.setSort(SessionSort.Replied)
        platform.flushHubSync()
        // 偏好、本机 Claude 配置、会话排序依次经真 zeta-hub 写成，常用指令那步没写成，工作目录那步没走到
        hub.attachComposerBridge(FakeComposerBridge(hub.drafts).apply { failReplace = true })
        val cwd = hub.defaultCwd(Backends.LOCAL)
        val keep = hub.settings.keepScreenOn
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

        assertEquals(BackupWrite.HubFailed, runBlocking { applyBackup(app, hub, writes) })

        // 中枢里前几步已是新值，内存跟上；没写成的和没走到的留着原值
        assertFalse(hub.configBridge!!.readPrefs()!!.autoUpdateCheck)
        assertFalse(hub.autoUpdateCheck)
        assertFalse(hub.configBridge!!.readLocalClaude(Backends.LOCAL)!!.autoCompact)
        assertFalse(hub.claudeLocal(Backends.LOCAL).autoCompact)
        assertEquals(SessionSort.Created, hub.configBridge!!.readPrefs()!!.sessionSort)
        assertEquals(SessionSort.Created, hub.sessionList.sort)
        assertEquals(cwd, hub.defaultCwd(Backends.LOCAL))
        assertEquals(keep, hub.settings.keepScreenOn)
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
