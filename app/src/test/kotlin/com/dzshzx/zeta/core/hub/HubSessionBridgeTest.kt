package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.LinuxEnv
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.TestDeps
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.objectList
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.ssh.KeyParseResult
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import com.dzshzx.zeta.core.str
import java.io.File
import java.time.LocalTime
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubSessionBridgeTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-session-bridge")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val tempDir: File
        get() = tempDirRule.file

    private val hubDir: File by lazy { File(tempDir, "hub").apply { mkdirs() } }
    private val assetsDir: File by lazy { fakeHubAssets(tempDir, "session-bridge-test") }
    private val key: SshKey by lazy { SshKey.generate("zeta-session-bridge-test") }
    private val clients = mutableListOf<ZetaHubClient>()
    private val transports = mutableListOf<InMemoryHubTransport>()
    private val bridges = mutableListOf<HubBridge>()
    private val servers = mutableListOf<TestSshServer>()
    private val runtimes = mutableListOf<ZetaRuntime>()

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
        servers.forEach { runCatching { it.close() } }
        servers.clear()
    }

    private fun writeSessionFile(
        home: File,
        projectSlug: String,
        id: String,
        cwd: String,
        userText: String,
        assistantText: String,
        createdIso: String,
        repliedIso: String,
    ) {
        val dir = File(home, ".claude/projects/$projectSlug").apply { mkdirs() }
        val lines =
            listOf(
                """{"type":"user","sessionId":"$id","cwd":"$cwd","timestamp":"$createdIso","message":{"role":"user","content":"$userText"}}""",
                """{"type":"assistant","sessionId":"$id","cwd":"$cwd","timestamp":"$repliedIso","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"$assistantText"}]}}""",
            )
        File(dir, "$id.jsonl").writeText(lines.joinToString("\n") + "\n")
    }

    private fun startRealHubClient(dir: File): ZetaHubClient =
        realHubClient(key, assetsDir, dir, "Pixel-Bridge", realHelperAssets()).also(clients::add)

    @Test
    fun undecodableSessionDeltaRequestsFullSnapshot() {
        val transport = InMemoryHubTransport().also(transports::add)
        lateinit var bridge: HubBridge
        val deviceSettings = DeviceSettingsStore(Settings.of(app), bridgeProvider = { bridge })
        val sessionList = SessionList(deviceSettings)
        bridge =
            HubBridge(deviceSettings = deviceSettings, sessionList = sessionList) { transport }
                .also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())
        bridge.flush()
        assertEquals(1, transport.snapshotRequests)

        val badRaw = buildJsonObject {
            put("seq", 2L)
            put("base_seq", 1L)
            put("sessions", JsonObject(emptyMap()))
        }
        transport.pushDelta(HubDelta(seq = 2L, baseSeq = 1L, full = false, raw = badRaw))
        assertEquals("解不出来的增量应请中枢整份重发", 2, transport.snapshotRequests)
    }

    @Test
    fun realZetaHubDrivesMultiDeviceListOpsSearchAndProblem() {
        val home1 = File(tempDir, "home-1").apply { mkdirs() }
        val home2 = File(tempDir, "home-2").apply { mkdirs() }
        val s1 = "11111111-1111-4111-8111-111111111111"
        val s2 = "22222222-2222-4222-8222-222222222222"
        val s3 = "33333333-3333-4333-8333-333333333333"
        writeSessionFile(
            home = home1,
            projectSlug = "-home-one",
            id = s1,
            cwd = "/home/one/alpha",
            userText = "整理发布清单",
            assistantText = "包含关键令牌 quantum-zebra-42 的总结",
            createdIso = "2026-11-29T01:00:00Z",
            repliedIso = "2026-11-29T05:00:00Z",
        )
        writeSessionFile(
            home = home1,
            projectSlug = "-home-one",
            id = s2,
            cwd = "/home/one/beta",
            userText = "排查构建缓存",
            assistantText = "缓存配置正常",
            createdIso = "2026-11-29T04:00:00Z",
            repliedIso = "2026-11-29T04:10:00Z",
        )
        writeSessionFile(
            home = home2,
            projectSlug = "-home-two",
            id = s3,
            cwd = "/home/two/gamma",
            userText = "监控磁盘空间",
            assistantText = "第二台设备的回复",
            createdIso = "2026-11-29T03:00:00Z",
            repliedIso = "2026-11-29T03:30:00Z",
        )

        val srv1 = TestSshServer(key, home1).also(servers::add)
        val srv2 = TestSshServer(key, home2).also(servers::add)
        val target1 = "zeta-test@127.0.0.1:${srv1.target.port}"
        val target2 = "zeta-test@127.0.0.1:${srv2.target.port}"
        val host1 =
            RemoteHost(
                id = "r-srv00001",
                customName = "设备甲",
                target = target1,
                home = home1.path,
                defaultCwd = home1.path,
                via = RemoteHost.Via.Direct,
                hostKey = srv1.hostKey,
                connected = true,
            )
        val host2 =
            RemoteHost(
                id = "r-srv00002",
                customName = "设备乙",
                target = target2,
                home = home2.path,
                defaultCwd = home2.path,
                via = RemoteHost.Via.Direct,
                hostKey = srv2.hostKey,
                connected = true,
            )
        val badHost =
            RemoteHost(
                id = "r-srv00003",
                customName = "不可达机",
                target = "zeta-test@127.0.0.1:1",
                home = "/home/bad",
                defaultCwd = "/home/bad",
                via = RemoteHost.Via.Direct,
                hostKey = host1.hostKey,
                connected = true,
            )

        HubJsonStore.writeAtomic(
            HubJsonStore.fileIn(hubDir),
            mapOf(
                "remoteHosts" to
                    HubJsonEntry.string(HubJsonStore.encodeRemoteHosts(listOf(host1, host2))),
                "backend" to HubJsonEntry.string(host1.id),
                "paneAll" to HubJsonEntry.bool(false),
            ),
        )

        val client = startRealHubClient(hubDir)
        lateinit var bridge: HubBridge
        lateinit var sessionList: SessionList
        val deviceSettings =
            DeviceSettingsStore(
                settings = Settings.of(app),
                bridgeProvider = { bridge },
                onRelistBackend = { sessionList.listOnly(it) },
                onListAllSessions = { sessionList.listAll() },
            )
        sessionList = SessionList(deviceSettings)
        bridge =
            HubBridge(deviceSettings = deviceSettings, sessionList = sessionList) { client }
                .also(bridges::add)
        sessionList.attachHubBridge(bridge)
        assertNotNull(sessionList.bridge)

        sessionList.refresh()
        awaitMain {
            deviceSettings.devicesSynced &&
                deviceSettings.remoteHosts.map { it.id } == listOf(host1.id, host2.id) &&
                sessionList.sessions.map { it.id }.toSet() == setOf(s1, s2)
        }

        deviceSettings.selectAllHosts()
        awaitMain { sessionList.sessions.map { it.id }.toSet() == setOf(s1, s2, s3) }

        val s2Summary = sessionList.sessions.first { it.id == s2 }
        sessionList.togglePin(s2Summary)
        awaitMain {
            s2Summary.pinKey in sessionList.pinnedKeys &&
                sessionList.sessions.firstOrNull { it.id == s2 }?.pinned == true
        }

        sessionList.rename(s2Summary, "缓存已核对")
        awaitMain { sessionList.sessions.firstOrNull { it.id == s2 }?.title == "缓存已核对" }

        sessionList.search("quantum-zebra-42")
        awaitMain {
            sessionList.searching &&
                sessionList.searchProgress == SessionSearchProgress.Done &&
                sessionList.searchResults.map { it.id } == listOf(s1) &&
                sessionList.searchSnippets[s1]?.contains("quantum-zebra-42") == true
        }
        sessionList.clearSearch()
        awaitMain {
            !sessionList.searching &&
                sessionList.searchProgress == SessionSearchProgress.Idle &&
                sessionList.sessions.map { it.id }.toSet() == setOf(s1, s2, s3)
        }

        val s3Summary = sessionList.sessions.first { it.id == s3 }
        sessionList.archive(s3Summary, true)
        awaitMain { sessionList.sessions.firstOrNull { it.id == s3 }?.archived == true }

        deviceSettings.listOnly(host1.id)
        awaitMain { sessionList.sessions.map { it.id }.toSet() == setOf(s1, s2) }

        sessionList.delete(sessionList.sessions.filter { it.id == s1 || it.id == s2 })
        bridge.flush()
        awaitMain { sessionList.sessions.isEmpty() }

        val badProbe =
            RemoteHosts.Probe.Ok(
                home = badHost.home,
                claude = "",
                system = "Linux x86_64",
                hostKey = badHost.hostKey,
                agy = "1.5.18",
            )
        val addedBad =
            deviceSettings
                .addRemoteHost(badHost.target, RemoteHost.Via.Direct, badProbe)
                .getOrThrow()
        assertEquals(Harnesses.AGY, addedBad.defaultHarness)
        deviceSettings.onRemoteHostAdded(addedBad)
        assertEquals(Harnesses.AGY, deviceSettings.defaultHarness(addedBad.host.id))
        sessionList.listOnly(addedBad.host.id)
        awaitMain { !sessionList.problem.isNullOrBlank() }
        assertNotNull(sessionList.problem)
    }

    @Test
    fun realZetaHubDrivesDeviceSingleOpMutationsAndLocalPersistence() {
        TestDeps.requireSshKeygen()
        ScheduleStore.reload(app)
        NotifyRuleStore.reload(app)
        val remoteHome = File(tempDir, "dev-home").apply { mkdirs() }
        File(remoteHome, ".local/bin").mkdirs()
        File(remoteHome, ".local/bin/claude").apply {
            writeText("#!/bin/sh\necho '2.1.0 (Claude Code)'\n")
            setExecutable(true)
        }
        val srv = TestSshServer(key, remoteHome).also(servers::add)
        val target = "zeta-test@127.0.0.1:${srv.target.port}"
        val keyStore = MemorySshKeyStore()
        val runtime =
            ZetaRuntime(
                    context = app,
                    keyFactory = { key },
                    keyStore = keyStore,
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

        val probed = runtime.host.ssh.probe(target, RemoteHost.Via.Direct) as RemoteHosts.Probe.Ok
        assertNotNull("probe.via 应返回 token", probed.token)
        val added =
            deviceSettings
                .addRemoteHost(target, RemoteHost.Via.Direct, probed)
                .getOrThrow()
                .also(deviceSettings::onRemoteHostAdded)
                .host
        awaitMain { deviceSettings.remoteHost(added.id)?.target == target }
        assertNull("设备变动不应写回 zeta.xml 的 remoteHosts", runtime.settings.snapshot()["remoteHosts"])

        deviceSettings.rename(added.id, "工作站甲")
        deviceSettings.setDefaultCwd(added.id, "${remoteHome.path}/work")
        deviceSettings.rename(Backends.LOCAL, "我的测试机")
        deviceSettings.setDefaultCwd(Backends.LOCAL, "/home/zeta/proj")
        runtime.host.flushSync()
        awaitMain {
            deviceSettings.backendName(added.id) == "工作站甲" &&
                deviceSettings.defaultCwd(added.id) == "${remoteHome.path}/work" &&
                deviceSettings.backendName(Backends.LOCAL) == "我的测试机" &&
                deviceSettings.defaultCwd(Backends.LOCAL) == "/home/zeta/proj"
        }

        deviceSettings.rename(Backends.LOCAL, "")
        runtime.host.flushSync()
        awaitMain {
            deviceSettings.customName(Backends.LOCAL) == null &&
                deviceSettings.backendName(Backends.LOCAL) == runtime.host.deviceName
        }

        val tmpKey = File(tempDir, "imp_ed25519")
        assertEquals(
            0,
            ProcessBuilder("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", tmpKey.path)
                .start()
                .waitFor(),
        )
        val parsedKey = runtime.host.zetaHub.parseKey(tmpKey.readText()) as KeyParseResult.Ok
        val savedKey =
            keyStore.save(
                "工作密钥",
                parsedKey.pem,
                parsedKey.publicKey,
                parsedKey.fingerprint,
                parsedKey.algorithm,
            )
        deviceSettings.setHostKey(added.id, savedKey.id)
        runtime.host.flushSync()
        awaitMain { deviceSettings.remoteHost(added.id)?.key == savedKey.id }

        deviceSettings.deleteImportedKey(savedKey.id)
        runtime.host.flushSync()
        awaitMain { deviceSettings.remoteHost(added.id)?.key == null }

        deviceSettings.setConnected(added.id, false)
        runtime.host.flushSync()
        awaitMain { deviceSettings.remoteHost(added.id)?.connected == false }
        deviceSettings.setConnected(added.id, true)
        runtime.host.flushSync()
        awaitMain { deviceSettings.remoteHost(added.id)?.connected == true }

        val check = deviceSettings.checkRemoteHost(added.id)
        assertTrue("device.check 应成功：$check", check is DeviceCheckResult.Ok)

        val newHostKey = RemoteHosts.encodeKey(SshKey.generate("new-host").blob)
        deviceSettings.trustHostKey(added.id, newHostKey)
        runtime.host.flushSync()
        awaitMain { deviceSettings.remoteHost(added.id)?.hostKey == newHostKey }

        val viaResult =
            deviceSettings.changeViaRemote(added.id, RemoteHost.Via.Debian, "deb-alias", null, null)
        assertTrue("device.setvia 应成功：$viaResult", viaResult.isSuccess)
        deviceSettings.applyViaChanged(added.id, RemoteHost.Via.Debian, "deb-alias", null, null)
        awaitMain {
            val h = deviceSettings.remoteHost(added.id)
            h?.via == RemoteHost.Via.Debian && h.target == "deb-alias" && h.hostKey == null
        }

        ScheduleStore.update(app) {
            listOf(
                ScheduledTask(
                    "t-local",
                    "本地",
                    "hi",
                    ScheduleRule.Daily(LocalTime.of(9, 0)),
                    backend = Backends.LOCAL,
                ),
                ScheduledTask(
                    "t-remote",
                    "远端",
                    "hi",
                    ScheduleRule.Daily(LocalTime.of(9, 0)),
                    backend = added.id,
                ),
            )
        }
        NotifyRuleStore.update(app) {
            listOf(
                NotifyRule(
                    id = "n-local",
                    name = "本地",
                    packageName = "pkg.a",
                    appLabel = "A",
                    prompt = "p",
                    backend = Backends.LOCAL,
                ),
                NotifyRule(
                    id = "n-remote",
                    name = "远端",
                    packageName = "pkg.b",
                    appLabel = "B",
                    prompt = "p",
                    backend = added.id,
                ),
            )
        }
        deviceSettings.selectBackend(added.id)
        deviceSettings.removeRemoteHost(added.id)
        runtime.host.flushSync()
        awaitMain {
            deviceSettings.remoteHost(added.id) == null && deviceSettings.backend == Backends.LOCAL
        }
        assertNull(deviceSettings.remoteHost(added.id))
        assertEquals(listOf("t-local"), ScheduleStore.load(app).map { it.id })
        assertEquals(listOf("n-local"), NotifyRuleStore.load(app).map { it.id })
    }

    @Test
    fun activityProjectionDrivesSessionStatusUnreadAndEndBatch() {
        val transport = InMemoryHubTransport().also(transports::add)
        lateinit var bridge: HubBridge
        val deviceSettings = DeviceSettingsStore(Settings.of(app), bridgeProvider = { bridge })
        val sessionList = SessionList(deviceSettings)
        val conversations =
            ConversationStore(
                deviceSettings = deviceSettings,
                bridgeProvider = { bridge },
                sessionListProvider = { sessionList },
            )
        bridge =
            HubBridge(
                    deviceSettings = deviceSettings,
                    conversations = conversations,
                    sessionList = sessionList,
                ) {
                    transport
                }
                .also(bridges::add)
        sessionList.attachHubBridge(bridge)

        val snapshotJson =
            Json.parseToJsonElement(
                    """
                    {
                      "seq": 7,
                      "backend": "r-1",
                      "listed": "",
                      "problem": "",
                      "sessions": [
                        {
                          "backend": "r-1", "id": "s-wait", "harness": "claude",
                          "title": "等确认", "place": "proj", "cwd": "/home/me/proj",
                          "file": "/home/me/s-wait.jsonl", "updated": 1000,
                          "pinned": true, "external": false, "ended": false, "archived": false,
                          "activity": "waiting", "tasks": 2, "snippet": "", "draft": ""
                        },
                        {
                          "backend": "r-1", "id": "s-unread", "harness": "agy",
                          "title": "未读回复", "place": "proj", "cwd": "/home/me/proj",
                          "file": "/home/me/s-unread.jsonl", "updated": 800,
                          "pinned": false, "external": true, "ended": false, "archived": false,
                          "activity": "unread", "tasks": 0, "snippet": "", "draft": ""
                        }
                      ],
                      "side": {
                        "searching": false,
                        "search": "",
                        "background": [
                          {
                            "backend": "r-2", "id": "s-bg", "title": "远端后台",
                            "activity": "answering", "tasks": 1, "harness": "claude"
                          }
                        ],
                        "failed": ""
                      }
                    }
                    """
                        .trimIndent(),
                )
                .jsonObject

        sessionList.applyHubPatch(HubSessionDecoder.decodeSnapshot(snapshotJson))

        assertEquals(SessionStatus.Activity.Unread, HubSessionDecoder.decodeActivity("unread"))
        assertEquals(setOf("r-1/s-wait"), sessionList.pinnedKeys)
        assertEquals(listOf("s-wait", "s-unread"), sessionList.sessions.map { it.id })
        assertEquals(
            SessionStatus(SessionStatus.Activity.Waiting, tasks = 2),
            sessionList.sessionStatus("s-wait"),
        )
        assertEquals(
            SessionStatus(SessionStatus.Activity.Unread),
            sessionList.sessionStatus("s-unread"),
        )
        assertEquals(
            SessionStatus(SessionStatus.Activity.Answering, tasks = 1),
            sessionList.sessionStatus("s-bg"),
        )

        val deltaToQuiet =
            Json.parseToJsonElement(
                    """
                    {
                      "sessions": [
                        {
                          "backend": "r-1", "id": "s-unread", "harness": "agy",
                          "title": "未读回复", "place": "proj", "cwd": "/home/me/proj",
                          "file": "/home/me/s-unread.jsonl", "updated": 800,
                          "pinned": false, "external": true, "ended": false, "archived": false,
                          "activity": "", "tasks": 0, "snippet": "", "draft": ""
                        }
                      ]
                    }
                    """
                        .trimIndent(),
                )
                .jsonObject
        sessionList.applyHubPatch(
            HubSessionDecoder.decodeDelta(
                HubDelta(seq = 8, baseSeq = 7, full = false, state = null, raw = deltaToQuiet),
            ),
        )
        assertNull("增量清成空串后应立即清除未读/闲置状态", sessionList.sessionStatus("s-unread"))

        val searchingWithUnread =
            Json.parseToJsonElement(
                    """
                    {
                      "side": {
                        "searching": true,
                        "search": "done",
                        "background": [],
                        "failed": ""
                      },
                      "sessions": [
                        {
                          "backend": "r-1", "id": "s-unread", "harness": "agy",
                          "title": "未读回复", "place": "proj", "cwd": "/home/me/proj",
                          "file": "/home/me/s-unread.jsonl", "updated": 800,
                          "pinned": false, "external": false, "ended": false, "archived": false,
                          "activity": "unread", "tasks": 0, "snippet": "", "draft": ""
                        }
                      ]
                    }
                    """
                        .trimIndent(),
                )
                .jsonObject
        sessionList.applyHubPatch(
            HubSessionDecoder.decodeDelta(
                HubDelta(
                    seq = 9,
                    baseSeq = 8,
                    full = false,
                    state = null,
                    raw = searchingWithUnread,
                ),
            ),
        )
        assertEquals(
            SessionStatus(SessionStatus.Activity.Unread),
            sessionList.sessionStatus("s-unread"),
        )
        sessionList.applyHubPatch(
            HubSessionDecoder.decodeDelta(
                HubDelta(seq = 10, baseSeq = 9, full = false, state = null, raw = deltaToQuiet),
            ),
        )
        assertNull("搜索结果里增量清除未读也应立即生效", sessionList.sessionStatus("s-unread"))

        val list =
            listOf(
                SessionSummary("s-live1", "", "/w", "一", "", 0, backend = "r-1", live = true),
                SessionSummary(
                    "s-ext",
                    "",
                    "/w",
                    "二",
                    "",
                    0,
                    backend = "r-2",
                    external = true,
                    live = true,
                ),
            )
        sessionList.end(list)
        bridge.flush()
        val endCall = transport.calls("end").single()
        val refs =
            endCall.params.objectList("sessions").map { "${it.str("backend")}/${it.str("id")}" }
        assertEquals(listOf("r-1/s-live1", "r-2/s-ext"), refs)
    }

    @Test
    fun configHostsCallsLocalConfigHostsThroughRealZetaHub() {
        val client = startRealHubClient(hubDir)
        val bridge = HubBridge { client }.also(bridges::add)

        val result = bridge.sessions.configHosts()
        assertTrue("未配本机环境应返回失败：$result", result.isFailure)
        val msg = result.exceptionOrNull()?.message.orEmpty()
        assertTrue("失败原因应可读：$msg", msg.isNotBlank())
    }

    @Test
    fun needsDebianUsesHubDevicesPatchWithLocalFallback() {
        val deviceSettings = DeviceSettingsStore(Settings.of(app))
        assertTrue(deviceSettings.needsDebian(Backends.LOCAL))
        assertFalse(deviceSettings.needsDebian("dev-direct"))
        assertFalse(deviceSettings.needsDebian("dev-debian"))

        deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = true,
                remoteHosts =
                    listOf(
                        RemoteHost(
                            id = "dev-direct",
                            customName = "直连",
                            target = "u@direct",
                            home = "/home/u",
                            defaultCwd = "/home/u",
                            via = RemoteHost.Via.Direct,
                        ),
                        RemoteHost(
                            id = "dev-debian",
                            customName = "经 Debian",
                            target = "deb-alias",
                            home = "/home/u",
                            defaultCwd = "/home/u",
                            via = RemoteHost.Via.Debian,
                        ),
                    ),
                hasLocalDevice = true,
                needsDebianByBackend =
                    mapOf(
                        Backends.LOCAL to true,
                        "dev-direct" to false,
                        "dev-debian" to true,
                    ),
            ),
        )
        assertTrue(deviceSettings.needsDebian(Backends.LOCAL))
        assertFalse(deviceSettings.needsDebian("dev-direct"))
        assertTrue(deviceSettings.needsDebian("dev-debian"))
        assertFalse(deviceSettings.needsDebian("dev-unknown"))
    }
}
