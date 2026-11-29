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
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.LinuxEnv
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.PromptStore
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SharedPrefStore
import com.dzshzx.zeta.core.TestHelper
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.int
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.str
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.of
import com.dzshzx.zeta.core.removeTestDir
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import com.dzshzx.zeta.core.waitUntil
import com.dzshzx.zeta.ui.settings.restoreBackup
import java.io.File
import java.nio.file.Files
import java.time.LocalTime
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 设备清单与设置迁移、真 `zeta-hub` 二进制端到端读盘验证、运行期与备份恢复同步、以及启动兜底清理测试。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubMigrationTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private lateinit var tempDir: File
    private lateinit var hubDir: File
    private lateinit var assetsDir: File
    private lateinit var key: SshKey
    private val clients = mutableListOf<ZetaHubClient>()
    private val platforms = mutableListOf<AndroidHubPlatform>()

    private fun hubBinary(): File =
        File(
            checkNotNull(System.getProperty("zeta.programs.zeta-hub")) {
                "测试任务没有传 zeta.programs.zeta-hub（见 app/build.gradle.kts）"
            },
        )

    private fun prefs(): SharedPrefStore = SharedPrefStore(app, Settings.FILE)

    @Before
    fun setUp() {
        tempDir = Files.createTempDirectory("zeta-hub-migration-test").toFile()
        hubDir = File(tempDir, "hub").apply { mkdirs() }
        assetsDir =
            HubAssets.extract(
                targetDir = File(tempDir, HubAssets.DIR_NAME),
                stamp = "migration-test-stamp",
                openAsset = { name -> "#!/bin/sh\necho $name\n".toByteArray().inputStream() },
            )
        key = SshKey.generate("zeta-migration-test")
        PromptStore.reload(app)
        ScheduleStore.reload(app)
        NotifyRuleStore.reload(app)
    }

    @After
    fun tearDown() {
        platforms.forEach { runCatching { it.shutdownHub() } }
        platforms.clear()
        clients.forEach { runCatching { it.shutdown() } }
        clients.clear()
        removeTestDir(tempDir)
    }

    private fun newDirectHost(
        id: String,
        customName: String?,
        target: String,
        home: String,
        cwd: String,
        hostname: String? = null,
        connected: Boolean = true,
        keyId: String? = null,
    ): RemoteHost =
        RemoteHost(
            id = id,
            customName = customName,
            target = target,
            home = home,
            defaultCwd = cwd,
            via = RemoteHost.Via.Direct,
            hostKey = RemoteHosts.encodeKey(SshKey.generate().blob),
            hostname = hostname,
            connected = connected,
            key = keyId,
        )

    @Test
    fun fullMigrationVerifiedByRealZetaHubBinary() {
        val directAlive =
            newDirectHost(
                id = "r-11111111",
                customName = "工作站",
                target = "me@10.0.0.1:2222",
                home = "/home/me",
                cwd = "/home/me/work",
                hostname = "ws-01",
                connected = true,
                keyId = "k-work",
            )
        val directOff =
            newDirectHost(
                id = "r-22222222",
                customName = null,
                target = "ops@10.0.0.2",
                home = "/home/ops",
                cwd = "/home/ops",
                hostname = "ops-box",
                connected = false,
                keyId = "zeta",
            )
        val debianHost =
            RemoteHost(
                id = "r-33333333",
                customName = "内网机",
                target = "deb-alias",
                home = "/home/deb",
                defaultCwd = "/home/deb/proj",
                via = RemoteHost.Via.Debian,
                connected = true,
            )
        val hosts = listOf(directAlive, directOff, debianHost)

        // 预置旧 zeta.xml 数据（包含应迁出的设置与应留在本机的 Android 独有设置）
        val store = prefs()
        assertTrue(
            store
                .edit()
                .putString("remoteHosts", RemoteHosts.encode(hosts))
                .putString("backend", directAlive.id)
                .putBoolean("paneAll", true)
                .putString("sessionSort", SessionSort.Created.key)
                .putBoolean("dark", true)
                .putBoolean("autoLoadRemoteImages", true)
                .putBoolean("autoUpdateCheck", false)
                .putLong("updateCheckedAt", 1_795_000_300_000L)
                .putInt("updateNotified", 905)
                .putBoolean("autoCompact", false)
                .putInt("autoCompactPercent", 60)
                .putBoolean("autoTitle", false)
                .putStringSet(
                    "remoteClaude",
                    setOf(
                        "${directAlive.id}/harness=agy",
                        "${directAlive.id}/autoCompact=false",
                        "${directAlive.id}/autoCompactPercent=70",
                        "${directAlive.id}/autoTitle=false",
                        "harness=agy",
                    ),
                )
                .putString("localName", "我的手机")
                .putBoolean("keepScreenOn", false)
                .putBoolean("phoneTools", false)
                .commit(),
        )

        // 预置 hubDir/zeta.json 中一个已有键，验证合并写入保留原键
        val targetFile = HubJsonStore.fileIn(hubDir)
        HubJsonStore.writeAtomic(
            targetFile,
            mapOf("desktopTranslucent" to HubJsonEntry.bool(false)),
        )

        val result = HubMigration.migrateSettings(store, hubDir)
        assertEquals(HubMigration.Result.Migrated, result)
        assertTrue("迁移成功后必须写入完成标记", store.getBoolean(HubMigration.KEY_MIGRATED_SETTINGS, false))

        // 验证旧 zeta.xml 数据原样保留不删
        assertEquals(directAlive.id, store.getString("backend", null))
        assertTrue(store.getBoolean("paneAll", false))
        assertEquals(SessionSort.Created.key, store.getString("sessionSort", null))
        assertTrue(store.getBoolean("dark", false))
        assertEquals(60, store.getInt("autoCompactPercent", 0))
        assertNotNull(store.getString("remoteHosts", null))

        // 验证 zeta.json 原始条目格式与类型标记严格对齐 hub/settings/store.go
        val entries = HubJsonStore.readEntries(targetFile)
        assertEquals(HubJsonEntry.bool(false), entries["desktopTranslucent"])
        assertEquals(HubJsonEntry.bool(true), entries["dark"])
        assertEquals(HubJsonEntry.bool(true), entries["autoLoadRemoteImages"])
        assertEquals(HubJsonEntry.bool(false), entries["autoUpdateCheck"])
        assertEquals(HubJsonEntry.long(1_795_000_300_000L), entries["updateCheckedAt"])
        assertEquals(HubJsonEntry.int(905), entries["updateNotified"])
        assertEquals(HubJsonEntry.string("created"), entries["desktopSessionSort"])
        assertNull("Android 独有设置 localName 不应迁入 zeta.json", entries["localName"])
        assertNull("Android 独有设置 keepScreenOn 不应迁入 zeta.json", entries["keepScreenOn"])
        assertNull("Android 独有设置 phoneTools 不应迁入 zeta.json", entries["phoneTools"])

        // 启动真实 zeta-hub 二进制读取迁移后的 hubDir，逐项验证 devices / state / prefs / claudecfg.local
        val client =
            ZetaHubClient(
                    ownKey = { key },
                    keyStore = MemorySshKeyStore(),
                    initConfig = {
                        HubInitConfig(
                            dir = hubDir.path,
                            device = "Pixel-Migration",
                            lang = "zh-Hans",
                            assetsDir = assetsDir.path,
                            localEnv =
                                LocalEnvSpec(
                                    rootfs = LinuxEnv.OWN_ROOTFS,
                                    user = "zeta",
                                    uid = 1000,
                                    gid = 1000,
                                    home = "/home/zeta",
                                    defaultCwd = "/workspace",
                                    displayName = "我的手机",
                                ),
                            timeZone = "Asia/Shanghai",
                            trackRunning = false,
                        )
                    },
                    autoRestart = false,
                    program = ::hubBinary,
                )
                .also(clients::add)
        assertTrue(client.start() > 0L)

        val devices = client.call("devices").jsonArray.map { it.jsonObject }
        assertEquals(
            listOf(Backends.LOCAL, directAlive.id, directOff.id, debianHost.id),
            devices.map { it.str("id") },
        )
        val localInfo = devices[0]
        assertEquals("我的手机", localInfo.str("name"))
        assertEquals(Harnesses.AGY, localInfo.str("default_harness"))

        val aliveInfo = devices[1]
        assertEquals("工作站", aliveInfo.str("custom_name"))
        assertEquals("工作站", aliveInfo.str("name"))
        assertEquals(directAlive.target, aliveInfo.str("target"))
        assertEquals(directAlive.home, aliveInfo.str("home"))
        assertEquals(directAlive.defaultCwd, aliveInfo.str("default_cwd"))
        assertEquals("direct", aliveInfo.str("via"))
        assertEquals("ws-01", aliveInfo.str("hostname"))
        assertEquals(directAlive.fingerprint, aliveInfo.str("fingerprint"))
        assertFalse(aliveInfo.flag("off"))
        assertEquals(Harnesses.AGY, aliveInfo.str("default_harness"))

        val offInfo = devices[2]
        assertEquals("", offInfo.str("custom_name"))
        assertEquals("ops-box", offInfo.str("name"))
        assertEquals("ops-box", offInfo.str("hostname"))
        assertTrue("connected=false 应映射为 off=true", offInfo.flag("off"))
        assertEquals(Harnesses.CLAUDE, offInfo.str("default_harness"))

        val debInfo = devices[3]
        assertEquals("内网机", debInfo.str("custom_name"))
        assertEquals("deb-alias", debInfo.str("target"))
        assertEquals("/home/deb/proj", debInfo.str("default_cwd"))
        assertEquals("debian", debInfo.str("via"))
        assertFalse(debInfo.flag("off"))
        assertEquals(Harnesses.CLAUDE, debInfo.str("default_harness"))

        val state = client.call("state").jsonObject
        assertEquals(directAlive.id, state.str("backend"))
        assertEquals("paneAll=true 时 listed 应为空串表示全部设备", "", state.str("listed"))
        assertEquals("created", state["side"]!!.jsonObject.str("sort"))
        assertEquals(4, state["devices"]!!.jsonArray.size)

        val hubPrefs = client.call("prefs").jsonObject
        assertTrue(hubPrefs.flag("auto_load_remote_images"))

        val localClaude =
            client
                .call("claudecfg.local", buildJsonObject { put("backend", Backends.LOCAL) })
                .jsonObject
        assertFalse(localClaude.flag("autoCompact"))
        assertEquals(60, localClaude.int("compactPercent"))
        assertFalse(localClaude.flag("autoTitle"))

        val remoteClaude =
            client
                .call("claudecfg.local", buildJsonObject { put("backend", directAlive.id) })
                .jsonObject
        assertFalse(remoteClaude.flag("autoCompact"))
        assertEquals(70, remoteClaude.int("compactPercent"))
        assertFalse(remoteClaude.flag("autoTitle"))
    }

    @Test
    fun migrationIsIdempotentWhenMarkerIsAlreadySet() {
        val store = prefs()
        store
            .edit()
            .putString("backend", "r-old")
            .putBoolean(HubMigration.KEY_MIGRATED_SETTINGS, true)
            .commit()
        val targetFile = HubJsonStore.fileIn(hubDir)
        HubJsonStore.writeAtomic(targetFile, mapOf("backend" to HubJsonEntry.string("r-new")))

        val result = HubMigration.migrateSettings(store, hubDir)
        assertEquals(HubMigration.Result.AlreadyMigrated, result)
        assertEquals(
            HubJsonEntry.string("r-new"),
            HubJsonStore.readEntries(targetFile)["backend"],
        )
    }

    @Test
    fun migrationFailureOrVerificationMismatchDoesNotWriteMarker() {
        val store = prefs()
        store.edit().putString("backend", "r-11111111").putBoolean("paneAll", true).commit()

        // 1. 目标目录位置被普通文件占用，无法写入
        val blockedDir = File(tempDir, "not-a-dir").apply { writeText("blocked") }
        val writeFailed = HubMigration.migrateSettings(store, blockedDir)
        assertTrue("不可写时应返回 Failed：$writeFailed", writeFailed is HubMigration.Result.Failed)
        assertFalse(
            "写入失败绝不能写完成标记",
            store.getBoolean(HubMigration.KEY_MIGRATED_SETTINGS, false),
        )

        // 2. 写后回读内容不匹配时拒绝写标记
        val mismatchResult =
            HubMigration.migrateSettings(
                prefs = store,
                hubDir = hubDir,
                writer = HubJsonStore::writeAtomic,
                reader = { file ->
                    val actual = HubJsonStore.readEntries(file)
                    if ("backend" in actual) {
                        actual["backend"] = HubJsonEntry.string("r-corrupted")
                    }
                    actual
                },
            )
        assertTrue(
            "回读核对不一致时应返回 Failed：$mismatchResult",
            mismatchResult is HubMigration.Result.Failed,
        )
        assertFalse(
            "核对失败绝不能写完成标记",
            store.getBoolean(HubMigration.KEY_MIGRATED_SETTINGS, false),
        )
    }

    @Test
    fun runtimeSyncAndBackupRestoreKeepRunningZetaHubAndDiskAligned() {
        val platform =
            AndroidHubPlatform(
                    app = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    hubProgram = ::hubBinary,
                )
                .also(platforms::add)
        val hub = ConversationHub(platform)
        assertTrue(
            "平台启动后应已自动迁移",
            app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE)
                .getBoolean(HubMigration.KEY_MIGRATED_SETTINGS, false),
        )

        // 启动真实 zeta-hub，随后通过 Settings / ConversationHub 改设置和设备清单
        val client = platform.zetaHub
        assertTrue(client.start() > 0L)

        val remote =
            newDirectHost(
                id = "r-44444444",
                customName = "开发机",
                target = "dev@10.0.0.4",
                home = "/home/dev",
                cwd = "/home/dev/app",
                hostname = "dev-4",
            )
        hub.updateRemoteHosts(listOf(remote))
        hub.settings.backend = remote.id
        hub.settings.paneAll = true
        hub.settings.sessionSort = SessionSort.Created
        hub.settings.darkTheme = true
        hub.settings.autoLoadRemoteImages = true
        hub.settings.setDefaultHarness(remote.id, Harnesses.AGY)
        platform.flushHubSync()

        val devices = client.call("devices").jsonArray.map { it.jsonObject }
        assertEquals(listOf(remote.id), devices.map { it.str("id") })
        assertEquals(Harnesses.AGY, devices.single().str("default_harness"))

        val state = client.call("state").jsonObject
        assertEquals(remote.id, state.str("backend"))
        assertEquals("", state.str("listed"))
        assertEquals("created", state["side"]!!.jsonObject.str("sort"))
        assertTrue(client.call("prefs").jsonObject.flag("auto_load_remote_images"))

        // 模拟导入备份恢复设置（含置顶会话）：应同步更新运行中的 zeta-hub 与磁盘 hubDir/zeta.json
        assertTrue(
            restoreBackup(
                app,
                hub.settings,
                mapOf(
                    "dark" to null,
                    "autoLoadRemoteImages" to false,
                    "sessionSort" to SessionSort.Replied.key,
                    "autoCompact" to false,
                    "autoCompactPercent" to 80,
                    "pinnedSessions" to setOf("local-restored", "${remote.id}/remote-restored"),
                ),
            ),
        )
        platform.flushHubSync()

        assertFalse(client.call("prefs").jsonObject.flag("auto_load_remote_images"))
        assertEquals("replied", client.call("state").jsonObject["side"]!!.jsonObject.str("sort"))

        val disk = HubJsonStore.readEntries(HubJsonStore.fileIn(platform.hubDir))
        assertNull("恢复为跟随系统后 zeta.json 应删除 dark 键", disk["dark"])
        assertEquals(HubJsonEntry.bool(false), disk["autoLoadRemoteImages"])
        assertEquals(HubJsonEntry.string("replied"), disk["desktopSessionSort"])
        assertEquals(
            HubJsonEntry.stringSet(listOf("local-restored", "${remote.id}/remote-restored")),
            disk[HubMigration.KEY_PINNED_SESSIONS],
        )
        val remoteClaudeValues =
            disk["remoteClaude"]!!.value.jsonArray.map { (it as JsonPrimitive).content }
        assertTrue("local/autoCompact=false" in remoteClaudeValues)
        assertTrue("local/autoCompactPercent=80" in remoteClaudeValues)
        assertTrue("${remote.id}/defaultHarness=agy" in remoteClaudeValues)
    }

    @Test
    fun mixedPinsMigrationVerifiedByRealZetaHubBinary() {
        val remoteHome = File(tempDir, "remote-pin-home").apply { mkdirs() }
        val projectDir = File(remoteHome, ".claude/projects/-home-pin").apply { mkdirs() }
        val remotePinnedId = "11111111-1111-4111-8111-111111111111"
        val remotePlainId = "22222222-2222-4222-8222-222222222222"
        val localPinnedId = "33333333-3333-4333-8333-333333333333"
        val otherRemotePinnedId = "44444444-4444-4444-8444-444444444444"
        File(projectDir, "$remotePinnedId.jsonl")
            .writeText(
                """{"type":"user","sessionId":"$remotePinnedId","cwd":"/home/pin","timestamp":"2026-11-29T06:00:00Z","message":{"role":"user","content":"remote pinned"}}""" +
                    "\n",
            )
        File(projectDir, "$remotePlainId.jsonl")
            .writeText(
                """{"type":"user","sessionId":"$remotePlainId","cwd":"/home/pin","timestamp":"2026-11-29T06:01:00Z","message":{"role":"user","content":"remote plain"}}""" +
                    "\n",
            )

        val sshServer = TestSshServer(key, remoteHome)
        try {
            // 先拿真实 SSH 主机公钥
            val probeClient =
                ZetaHubClient(
                        ownKey = { key },
                        keyStore = MemorySshKeyStore(),
                        initConfig = {
                            HubInitConfig(
                                dir = File(tempDir, "probe-hub").apply { mkdirs() }.path,
                                device = "Pixel-Probe",
                                lang = "zh-Hans",
                                assetsDir = assetsDir.path,
                                timeZone = "UTC",
                                trackRunning = false,
                            )
                        },
                        autoRestart = false,
                        program = ::hubBinary,
                    )
                    .also(clients::add)
            val remoteTarget = "zeta-test@127.0.0.1:${sshServer.target.port}"
            val firstProbe =
                probeClient.probeCandidates(
                    target = remoteTarget,
                    command = "echo ok",
                    linuxName = "zeta-test",
                    timeZone = "UTC",
                    trustedHostKeys = emptyList(),
                )
            val hostKey = checkNotNull(firstProbe.hostKey)
            probeClient.shutdown()

            val host1 =
                RemoteHost(
                    id = "r-pin00001",
                    customName = "工作站一",
                    target = remoteTarget,
                    home = remoteHome.path,
                    defaultCwd = remoteHome.path,
                    via = RemoteHost.Via.Direct,
                    hostKey = hostKey,
                    connected = true,
                )
            val host2 =
                newDirectHost(
                    id = "r-pin00002",
                    customName = "工作站二",
                    target = "ops@127.0.0.1:1",
                    home = "/home/ops",
                    cwd = "/home/ops",
                    connected = false,
                )

            val rawPins =
                setOf(
                    " $localPinnedId ",
                    localPinnedId,
                    "",
                    "${host1.id}/$remotePinnedId",
                    "${host2.id}/$otherRemotePinnedId",
                )
            val store = prefs()
            assertTrue(
                store
                    .edit()
                    .putString("remoteHosts", RemoteHosts.encode(listOf(host1, host2)))
                    .putString("backend", host1.id)
                    .putBoolean("paneAll", false)
                    .putStringSet(HubMigration.KEY_PINNED_SESSIONS, rawPins)
                    .commit(),
            )

            // 预置无关键，验证迁置顶时保留其余所有键
            val targetFile = HubJsonStore.fileIn(hubDir)
            HubJsonStore.writeAtomic(
                targetFile,
                mapOf("desktopTranslucent" to HubJsonEntry.bool(false)),
            )

            assertEquals(HubMigration.Result.Migrated, HubMigration.migrateSettings(store, hubDir))
            assertEquals(HubMigration.Result.Migrated, HubMigration.migratePins(store, hubDir))
            assertTrue(
                "置顶迁移完成后必须写 hubMigratedPins 标记",
                store.getBoolean(HubMigration.KEY_MIGRATED_PINS, false),
            )
            // 旧 zeta.xml 中的 pinnedSessions 原样保留不删
            assertEquals(rawPins, store.getStringSet(HubMigration.KEY_PINNED_SESSIONS, null))

            val entries = HubJsonStore.readEntries(targetFile)
            assertEquals(HubJsonEntry.bool(false), entries["desktopTranslucent"])
            assertEquals(
                HubJsonEntry.stringSet(
                    listOf(
                        localPinnedId,
                        "${host1.id}/$remotePinnedId",
                        "${host2.id}/$otherRemotePinnedId",
                    ),
                ),
                entries[HubMigration.KEY_PINNED_SESSIONS],
            )

            // 启动真实 zeta-hub（携带真实 zeta-helper 资产）连接 host1：
            // 1) host1 的 remotePinnedId 必须呈现 pinned=true，remotePlainId 为 pinned=false
            // 2) host1 迁移完后从 zeta.json 仅删掉 host1/remotePinnedId，保留 localPinnedId 与 host2 的置顶，
            //    证明 hub/pins.go 不会把远程前缀置顶误归到 local
            val helperBin = TestHelper.binary
            val client =
                ZetaHubClient(
                        ownKey = { key },
                        keyStore = MemorySshKeyStore(),
                        initConfig = {
                            HubInitConfig(
                                dir = hubDir.path,
                                device = "Pixel-Pin-E2E",
                                lang = "zh-Hans",
                                assetsDir = assetsDir.path,
                                assetFiles =
                                    mapOf(
                                        "zeta-helper/linux-amd64" to helperBin.path,
                                        "zeta-helper/linux-arm64" to helperBin.path,
                                    ),
                                localEnv =
                                    LocalEnvSpec(
                                        rootfs = LinuxEnv.OWN_ROOTFS,
                                        user = "zeta",
                                        uid = 1000,
                                        gid = 1000,
                                        home = "/home/zeta",
                                        defaultCwd = "/workspace",
                                    ),
                                timeZone = "UTC",
                                trackRunning = false,
                            )
                        },
                        autoRestart = false,
                        program = ::hubBinary,
                    )
                    .also(clients::add)
            assertTrue(client.start() > 0L)

            assertTrue(
                "真 zeta-hub 应拉到 host1 会话并将迁移置顶标为 pinned=true",
                waitUntil(20) {
                    val sessions =
                        client.call("state").jsonObject["sessions"]!!.jsonArray.map {
                            it.jsonObject
                        }
                    val pinnedRow = sessions.firstOrNull { it.str("id") == remotePinnedId }
                    val plainRow = sessions.firstOrNull { it.str("id") == remotePlainId }
                    pinnedRow?.flag("pinned") == true && plainRow?.flag("pinned") == false
                },
            )
            // 等待 host1 迁往核心完成后检查 zeta.json：host1 的已移除，local 与 host2 的仍完好保留
            assertTrue(
                "host1 迁完置顶后应仅移除 host1 键，保留 local 与 host2 键",
                waitUntil(15) {
                    val remaining =
                        HubJsonStore.readEntries(targetFile)[HubMigration.KEY_PINNED_SESSIONS]
                            ?.value
                            ?.jsonArray
                            ?.map { (it as JsonPrimitive).content }
                            .orEmpty()
                    remaining == listOf(localPinnedId, "${host2.id}/$otherRemotePinnedId")
                },
            )
            client.shutdown()
        } finally {
            sshServer.close()
        }
    }

    @Test
    fun pinsMigrationIsIdempotentWhenMarkerIsAlreadySet() {
        val store = prefs()
        store
            .edit()
            .putStringSet(HubMigration.KEY_PINNED_SESSIONS, setOf("old-pin"))
            .putBoolean(HubMigration.KEY_MIGRATED_PINS, true)
            .commit()
        val targetFile = HubJsonStore.fileIn(hubDir)
        HubJsonStore.writeAtomic(
            targetFile,
            mapOf(HubMigration.KEY_PINNED_SESSIONS to HubJsonEntry.stringSet(listOf("kept-pin"))),
        )

        val result = HubMigration.migratePins(store, hubDir)
        assertEquals(HubMigration.Result.AlreadyMigrated, result)
        assertEquals(
            HubJsonEntry.stringSet(listOf("kept-pin")),
            HubJsonStore.readEntries(targetFile)[HubMigration.KEY_PINNED_SESSIONS],
        )
    }

    @Test
    fun pinsMigrationFailureOrVerificationMismatchDoesNotWriteMarker() {
        val store = prefs()
        store.edit().putStringSet(HubMigration.KEY_PINNED_SESSIONS, setOf("s1", "r-1/s2")).commit()

        val blockedDir = File(tempDir, "pins-not-a-dir").apply { writeText("blocked") }
        val writeFailed = HubMigration.migratePins(store, blockedDir)
        assertTrue("不可写时应返回 Failed：$writeFailed", writeFailed is HubMigration.Result.Failed)
        assertFalse(
            "写入失败绝不能写置顶迁移完成标记",
            store.getBoolean(HubMigration.KEY_MIGRATED_PINS, false),
        )

        val mismatch =
            HubMigration.migratePins(
                prefs = store,
                hubDir = hubDir,
                writer = HubJsonStore::writeAtomic,
                reader = { file ->
                    val actual = HubJsonStore.readEntries(file)
                    if (HubMigration.KEY_PINNED_SESSIONS in actual) {
                        actual[HubMigration.KEY_PINNED_SESSIONS] =
                            HubJsonEntry.stringSet(listOf("corrupted"))
                    }
                    actual
                },
            )
        assertTrue("回读核对不一致时应返回 Failed：$mismatch", mismatch is HubMigration.Result.Failed)
        assertFalse(
            "核对失败绝不能写置顶迁移完成标记",
            store.getBoolean(HubMigration.KEY_MIGRATED_PINS, false),
        )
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

        // 预先写入设备和包含幽灵设备残留的定时任务与通知规则
        val settings = Settings.of(app)
        settings.remoteHosts = listOf(aliveRemote)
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

        // 启动 ConversationHub：自动兜底清理指向 r-ghost 的残留规则，保留 local 与在用设备
        val platform =
            AndroidHubPlatform(app, keyFactory = { key }, keyStore = MemorySshKeyStore())
                .also(platforms::add)
        val hub = ConversationHub(platform)

        assertEquals(listOf("t-local", "t-alive"), ScheduleStore.load(app).map { it.id })
        assertEquals(listOf("n-local", "n-alive"), NotifyRuleStore.load(app).map { it.id })

        // 删除在用远程设备时即刻清理该设备的定时任务与通知规则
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
                    autoRestart = false,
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
