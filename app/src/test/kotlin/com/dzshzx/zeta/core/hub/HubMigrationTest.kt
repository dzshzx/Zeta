package com.dzshzx.zeta.core.hub

import android.app.Application
import android.content.Context
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.AndroidHubPlatform
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.DraftFile
import com.dzshzx.zeta.core.DraftImage
import com.dzshzx.zeta.core.DraftRecord
import com.dzshzx.zeta.core.DraftRecords
import com.dzshzx.zeta.core.LinuxEnv
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SharedPrefStore
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.of
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.ui.settings.BackupFile
import com.dzshzx.zeta.ui.settings.SettingsBackup
import com.dzshzx.zeta.ui.settings.backupSnapshot
import com.dzshzx.zeta.ui.settings.restoreBackup
import com.dzshzx.zeta.ui.settings.restoreHubBackup
import java.io.File
import java.time.LocalTime
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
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
import org.robolectric.annotation.Config

/** 草稿一次性迁移、真 `zeta-hub` 偏好/排序/置顶/备份导出导入端到端验证，以及删除设备时的定时/通知规则清理测试。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubMigrationTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-migration-test")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val tempDir: File
        get() = tempDirRule.file

    private lateinit var hubDir: File
    private lateinit var assetsDir: File
    private lateinit var key: SshKey
    private val clients = mutableListOf<ZetaHubClient>()
    private val platforms = mutableListOf<AndroidHubPlatform>()

    private fun prefs(): SharedPrefStore = SharedPrefStore(app, Settings.FILE)

    @Before
    fun setUp() {
        hubDir = File(tempDir, "hub").apply { mkdirs() }
        assetsDir = fakeHubAssets(tempDir, "migration-test-stamp")
        key = SshKey.generate("zeta-migration-test")
        ScheduleStore.reload(app)
        NotifyRuleStore.reload(app)
    }

    @After
    fun tearDown() {
        platforms.forEach { runCatching { it.shutdownHub() } }
        platforms.clear()
        clients.forEach { runCatching { it.shutdown() } }
        clients.clear()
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
        hub.sessionList.setSort(SessionSort.Created)
        val pinUuid = "0a1b2c3d-0000-4000-8000-000000000001"
        assertTrue(hub.sessionList.bridge!!.importPins(listOf(pinUuid)))
        hub.platform.prompts.update { listOf(SavedPrompt("p1", "简报", "总结今日进展")) }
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
        hub.sessionList.setSort(SessionSort.Replied)
        assertTrue(hub.sessionList.bridge!!.importPins(emptyList()))
        hub.platform.prompts.update { emptyList() }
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
                "sessionSort",
                "pinnedSessions",
                "savedPrompts",
                "keepScreenOn",
            )) {
            assertTrue("导入计划应包含 $key，实际：$changedKeys", key in changedKeys)
        }
        val writes = SettingsBackup.writes(parsed, plan)
        assertTrue(restoreBackup(app, hub.settings, writes))
        assertTrue(restoreHubBackup(hub, writes))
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
        assertEquals(setOf(pinUuid), hub.sessionList.bridge!!.listPins())
        assertEquals(
            listOf("简报" to "总结今日进展"),
            hub.platform.prompts.load().map { it.name to it.text },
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
                    hubProgram = { File(tempDir, "missing-hub-bin") },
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
    fun draftsMigrationWithTextImagesAndFilesVerifiedByRealZetaHubBinary() {
        val store = prefs()
        val draftStore = SharedPrefStore(app, ComposerDrafts.PREFS)
        val oldImageDir = File(tempDir, "old-drafts").apply { mkdirs() }
        val imgBytes = byteArrayOf(1, 2, 3, 4, 5, 6, 7, 8, 9, 10)
        val imgId = "img-abcdef01"
        val missingImgId = "img-missing99"
        File(oldImageDir, imgId).writeBytes(imgBytes)

        val records =
            listOf(
                DraftRecord(
                    key = "s-draft-001",
                    text = "排查输入栏草稿\n第二行",
                    selectionStart = 2,
                    selectionEnd = 5,
                    images =
                        listOf(
                            DraftImage(imgId, "image/png", imgBytes.size.toLong()),
                            DraftImage(missingImgId, "image/jpeg", 42L),
                        ),
                    files = listOf(DraftFile("@/workspace/README.md", "README.md")),
                    at = 1_795_000_500_000L,
                ),
                DraftRecord(
                    key = ComposerDrafts.NEW,
                    text = "新对话草稿",
                    selectionStart = 5,
                    selectionEnd = 5,
                    images = emptyList(),
                    files = emptyList(),
                    at = 1_795_000_600_000L,
                ),
            )
        val encoded = DraftRecords.encode(records)
        assertTrue(draftStore.edit().putString(ComposerDrafts.KEY, encoded).commit())

        val result = HubMigration.migrateDrafts(store, draftStore, oldImageDir, hubDir)
        assertEquals(HubMigration.Result.Migrated, result)
        assertTrue(
            "迁移成功后必须写入 hubMigratedDrafts 标记",
            store.getBoolean(HubMigration.KEY_MIGRATED_DRAFTS, false),
        )

        // 旧数据与旧图片必须完好保留不删
        assertEquals(encoded, draftStore.getString(ComposerDrafts.KEY, null))
        assertTrue(File(oldImageDir, imgId).isFile)
        assertTrue(File(oldImageDir, imgId).readBytes().contentEquals(imgBytes))

        // 核对新目录文件与图片字节
        val newImage = File(File(hubDir, HubMigration.DRAFTS_IMAGE_DIR), imgId)
        assertTrue(newImage.isFile)
        assertTrue(newImage.readBytes().contentEquals(imgBytes))
        assertFalse(File(File(hubDir, HubMigration.DRAFTS_IMAGE_DIR), missingImgId).exists())

        // 启动真实 zeta-hub 二进制，经 drafts.list 与 drafts.image 核对 Go 侧可读
        val client =
            ZetaHubClient(
                    ownKey = { key },
                    keyStore = MemorySshKeyStore(),
                    initConfig = {
                        HubInitConfig(
                            dir = hubDir.path,
                            device = "Pixel-Drafts",
                            lang = "zh-Hans",
                            assetsDir = assetsDir.path,
                            timeZone = "UTC",
                            trackRunning = false,
                        )
                    },
                    program = ::hubBinary,
                )
                .also(clients::add)
        assertTrue(client.start() > 0L)

        val reply = HubComposerDecoder.decodeDraftsReply(client.call("drafts.list").jsonObject)
        assertEquals(2, reply.records.size)
        assertEquals("排查输入栏草稿", reply.previews["s-draft-001"])
        assertNull("新对话草稿不进侧栏预览", reply.previews[ComposerDrafts.NEW])

        val imageReply =
            client.call("drafts.image", buildJsonObject { put("id", imgId) }).jsonObject
        val decodedImg = ZetaHubProtocol.decodeBase64(imageReply.str("data"))
        assertTrue("zeta-hub 读回的草稿图片字节必须完全一致", decodedImg.contentEquals(imgBytes))
    }

    @Test
    fun draftsMigrationHandlesEmptyDraftsAndSetsMarker() {
        val store = prefs()
        val draftStore = SharedPrefStore(app, ComposerDrafts.PREFS)
        val oldImageDir = File(tempDir, "empty-drafts")

        val result = HubMigration.migrateDrafts(store, draftStore, oldImageDir, hubDir)
        assertEquals(HubMigration.Result.Migrated, result)
        assertTrue(store.getBoolean(HubMigration.KEY_MIGRATED_DRAFTS, false))
        assertFalse(File(hubDir, HubMigration.DRAFTS_FILE_NAME).exists())
    }

    @Test
    fun draftsMigrationIsIdempotentWhenMarkerIsAlreadySet() {
        val store = prefs()
        val draftStore = SharedPrefStore(app, ComposerDrafts.PREFS)
        val oldImageDir = File(tempDir, "idem-drafts")
        val oldRecord =
            listOf(
                DraftRecord(
                    key = "s-old",
                    text = "旧草稿",
                    selectionStart = 3,
                    selectionEnd = 3,
                    images = emptyList(),
                    files = emptyList(),
                    at = 1_795_000_000_000L,
                ),
            )
        draftStore.edit().putString(ComposerDrafts.KEY, DraftRecords.encode(oldRecord)).commit()
        store.edit().putBoolean(HubMigration.KEY_MIGRATED_DRAFTS, true).commit()

        val targetFile = File(hubDir, HubMigration.DRAFTS_FILE_NAME)
        val keptRecord =
            listOf(
                DraftRecord(
                    key = "s-new",
                    text = "新草稿",
                    selectionStart = 3,
                    selectionEnd = 3,
                    images = emptyList(),
                    files = emptyList(),
                    at = 1_795_000_100_000L,
                ),
            )
        HubJsonStore.writeAtomic(
            targetFile,
            mapOf(ComposerDrafts.KEY to HubJsonEntry.string(DraftRecords.encode(keptRecord))),
        )

        val result = HubMigration.migrateDrafts(store, draftStore, oldImageDir, hubDir)
        assertEquals(HubMigration.Result.AlreadyMigrated, result)
        val storedRaw =
            (HubJsonStore.readEntries(targetFile)[ComposerDrafts.KEY]?.value as? JsonPrimitive)
                ?.content
        assertEquals(keptRecord, DraftRecords.decode(storedRaw))
    }

    @Test
    fun draftsMigrationFailureOrVerificationMismatchDoesNotWriteMarker() {
        val store = prefs()
        val draftStore = SharedPrefStore(app, ComposerDrafts.PREFS)
        val oldImageDir = File(tempDir, "fail-drafts").apply { mkdirs() }
        val records =
            listOf(
                DraftRecord(
                    key = "s-fail",
                    text = "不能丢失的草稿",
                    selectionStart = 7,
                    selectionEnd = 7,
                    images = emptyList(),
                    files = emptyList(),
                    at = 1_795_000_200_000L,
                ),
            )
        draftStore.edit().putString(ComposerDrafts.KEY, DraftRecords.encode(records)).commit()

        // 1. 目标目录不可写
        val blockedDir = File(tempDir, "drafts-blocked").apply { writeText("blocked") }
        val writeFailed = HubMigration.migrateDrafts(store, draftStore, oldImageDir, blockedDir)
        assertTrue("不可写时应返回 Failed：$writeFailed", writeFailed is HubMigration.Result.Failed)
        assertFalse(
            "写入失败绝不能写草稿迁移标记",
            store.getBoolean(HubMigration.KEY_MIGRATED_DRAFTS, false),
        )

        // 2. 回读内容不一致
        val mismatch =
            HubMigration.migrateDrafts(
                prefs = store,
                draftPrefs = draftStore,
                oldImageDir = oldImageDir,
                hubDir = hubDir,
                writer = HubJsonStore::writeAtomic,
                reader = { file ->
                    val actual = HubJsonStore.readEntries(file)
                    if (ComposerDrafts.KEY in actual) {
                        actual[ComposerDrafts.KEY] =
                            HubJsonEntry.string("""{"version":1,"drafts":[]}""")
                    }
                    actual
                },
            )
        assertTrue("回读核对不一致时应返回 Failed：$mismatch", mismatch is HubMigration.Result.Failed)
        assertFalse(
            "核对失败绝不能写草稿迁移标记",
            store.getBoolean(HubMigration.KEY_MIGRATED_DRAFTS, false),
        )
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
