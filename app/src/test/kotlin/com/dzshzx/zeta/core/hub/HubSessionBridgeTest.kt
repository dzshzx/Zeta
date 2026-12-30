package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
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
import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.encodeKey
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.objectList
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.ssh.KeyParseResult
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import com.dzshzx.zeta.core.str
import java.io.File
import java.time.LocalTime
import kotlinx.coroutines.runBlocking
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
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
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
        val dir = File(home, ".codex/sessions/2026/12/05").apply { mkdirs() }
        val safeTs = createdIso.replace(":", "-").substringBefore(".")
        val lines =
            listOf(
                """{"ordinal":1,"timestamp":"$createdIso","type":"session_meta","payload":{"id":"$id","session_id":"$id","cwd":"$cwd","timestamp":"$createdIso","cli_version":"0.174.0"}}""",
                """{"ordinal":2,"timestamp":"$createdIso","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"$userText"}]}}""",
                """{"ordinal":3,"timestamp":"$repliedIso","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"$assistantText"}]}}""",
            )
        File(dir, "rollout-$safeTs-$id.jsonl").writeText(lines.joinToString("\n") + "\n")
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
                hostKey = srv2.hostKey,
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

        srv2.close()
        deviceSettings.listOnly(host2.id)
        awaitMain { !sessionList.problem.isNullOrBlank() }
        assertNotNull(sessionList.problem)
    }

    @Test
    fun realZetaHubDrivesDeviceSingleOpMutationsAndLocalPersistence() {
        TestDeps.requireSshKeygen()
        val remoteHome = File(tempDir, "dev-home").apply { mkdirs() }
        File(remoteHome, ".local/bin").mkdirs()
        File(remoteHome, ".local/bin/agy").apply {
            writeText("#!/bin/sh\necho '1.5.28'\n")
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
        assertTrue(runtime.host.zetaHub.start() > 0L)

        val fetched =
            runBlocking { runtime.host.ssh.fetchHostKey(target) } as RemoteHosts.HostKeyFetch.Ok
        val probed =
            runtime.host.ssh.probe(target, expectedHostKey = fetched.info.hostKey)
                as RemoteHosts.Probe.Ok
        val added =
            deviceSettings
                .addRemoteHost(probed.token)
                .getOrThrow()
                .also(deviceSettings::onRemoteHostAdded)
                .host
        awaitMain { deviceSettings.remoteHost(added.id)?.target == target }
        assertNull("设备变动不应写回 zeta.xml 的 remoteHosts", runtime.settings.snapshot()["remoteHosts"])

        deviceSettings.rename(added.id, "工作站甲")
        deviceSettings.setDefaultCwd(added.id, "${remoteHome.path}/work")
        runtime.host.flushSync()
        awaitMain {
            deviceSettings.backendName(added.id) == "工作站甲" &&
                deviceSettings.defaultCwd(added.id) == "${remoteHome.path}/work"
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

        val newHostKey = encodeKey(SshKey.generate("new-host").blob)
        deviceSettings.trustHostKey(added.id, newHostKey)
        runtime.host.flushSync()
        awaitMain { deviceSettings.remoteHost(added.id)?.hostKey == newHostKey }

        runtime.schedules.update(app) {
            listOf(
                ScheduledTask(
                    "t-keep",
                    "其他主机",
                    "hi",
                    ScheduleRule.Daily(LocalTime.of(9, 0)),
                    backend = "r-keep",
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
        runtime.notifyRules.update(app) {
            listOf(
                NotifyRule(
                    id = "n-keep",
                    name = "其他主机",
                    packageName = "pkg.a",
                    appLabel = "A",
                    prompt = "p",
                    backend = "r-keep",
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
            deviceSettings.remoteHost(added.id) == null && deviceSettings.backend == ""
        }
        assertNull(deviceSettings.remoteHost(added.id))
        assertEquals(emptyList<String>(), runtime.schedules.load(app).map { it.id })
        assertEquals(emptyList<String>(), runtime.notifyRules.load(app).map { it.id })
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
                          "backend": "r-1", "id": "s-wait", "harness": "codex",
                          "title": "等确认", "place": "proj", "cwd": "/home/me/proj",
                          "file": "/home/me/s-wait.jsonl", "updated": 1000,
                          "pinned": true, "external": false, "can_end": true, "ended": false, "archived": false,
                          "activity": "waiting", "tasks": 2, "snippet": "", "draft": ""
                        },
                        {
                          "backend": "r-1", "id": "s-unread", "harness": "agy",
                          "title": "未读回复", "place": "proj", "cwd": "/home/me/proj",
                          "file": "/home/me/s-unread.jsonl", "updated": 800,
                          "pinned": false, "external": true, "can_end": true, "ended": false, "archived": false,
                          "activity": "unread", "tasks": 0, "snippet": "", "draft": ""
                        }
                      ],
                      "side": {
                        "searching": false,
                        "search": "",
                        "background": [
                          {
                            "backend": "r-2", "id": "s-bg", "title": "远端后台",
                            "activity": "answering", "tasks": 1, "harness": "codex"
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
                          "pinned": false, "external": true, "can_end": true, "ended": false, "archived": false,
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
                          "pinned": false, "external": false, "can_end": true, "ended": false, "archived": false,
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
    fun lookupSingleBackendReturnsProjectedFoundNotFoundAndFailed() {
        val transport =
            InMemoryHubTransport().onCall("sessions.lookup") { params ->
                val ids = params.arr("ids").orEmpty().map { it.toString().trim('"') }
                if ("s-boom" in ids) throw IllegalStateException("host offline")
                val items = buildList {
                    if ("s-shared" in ids) {
                        add(
                            """{"backend":"r-1","id":"s-shared","harness":"codex","file":"/home/u/s.jsonl","cwd":"/w","title":"共享","external":true,"can_end":false,"ended":false}""",
                        )
                    }
                    if ("s-live" in ids) {
                        add(
                            """{"backend":"r-1","id":"s-live","harness":"codex","file":"/home/u/l.jsonl","cwd":"/w","title":"活跃","external":false,"can_end":true,"ended":false}""",
                        )
                    }
                }
                Json.parseToJsonElement("""{"sessions":[${items.joinToString(",")}]}""")
            }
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

        val batch = sessionList.find(listOf("s-shared", "s-missing", "s-live"), "r-1")!!
        assertEquals(listOf("s-shared", "s-live"), batch.map { it.id })
        assertTrue(batch[0].live)
        assertFalse(batch[0].canEnd)
        assertTrue(batch[1].live)
        assertTrue(batch[1].canEnd)

        assertEquals(emptyList<SessionSummary>(), sessionList.find(listOf("s-missing"), "r-1"))
        assertNull(sessionList.find(listOf("s-boom"), "r-1"))
    }

    @Test
    fun setReadingAtBottomSendsReadingBottomRpcWithoutResyncOnError() {
        val reported = mutableListOf<Boolean?>()
        var failNext = false
        val transport =
            InMemoryHubTransport().also(transports::add).onCall("session.reading_bottom") { params
                ->
                reported += params.bool("at_bottom")
                if (failNext) throw HubException("boom")
                Json.parseToJsonElement("""{"ok":true}""")
            }
        lateinit var bridge: HubBridge
        val deviceSettings = DeviceSettingsStore(Settings.of(app), bridgeProvider = { bridge })
        val sessionList = SessionList(deviceSettings)
        bridge =
            HubBridge(deviceSettings = deviceSettings, sessionList = sessionList) { transport }
                .also(bridges::add)
        sessionList.attachHubBridge(bridge)
        bridge.bindClient(transport)
        assertTrue(bridge.start())
        bridge.flush()
        val snapshotsBefore = transport.snapshotRequests

        sessionList.setReadingAtBottom(false)
        sessionList.setReadingAtBottom(true)
        bridge.flush()
        assertEquals(listOf(false, true), reported)
        assertEquals(snapshotsBefore, transport.snapshotRequests)

        failNext = true
        sessionList.setReadingAtBottom(false)
        bridge.flush()
        assertEquals(listOf(false, true, false), reported)
        assertEquals(
            "session.reading_bottom 失败不应触发全量重同步",
            snapshotsBefore,
            transport.snapshotRequests,
        )
    }

    @Test
    fun setWindowFocusedSendsWindowFocusedRpcWithoutResyncOnError() {
        val reported = mutableListOf<Boolean?>()
        var failNext = false
        val transport =
            InMemoryHubTransport().also(transports::add).onCall("session.window_focused") { params
                ->
                reported += params.bool("focused")
                if (failNext) throw HubException("boom")
                Json.parseToJsonElement("""{"ok":true}""")
            }
        lateinit var bridge: HubBridge
        val deviceSettings = DeviceSettingsStore(Settings.of(app), bridgeProvider = { bridge })
        val sessionList = SessionList(deviceSettings)
        bridge =
            HubBridge(deviceSettings = deviceSettings, sessionList = sessionList) { transport }
                .also(bridges::add)
        sessionList.attachHubBridge(bridge)
        bridge.bindClient(transport)
        assertTrue(bridge.start())
        bridge.flush()
        val snapshotsBefore = transport.snapshotRequests

        sessionList.setWindowFocused(false)
        sessionList.setWindowFocused(true)
        bridge.flush()
        assertEquals(listOf(false, true), reported)
        assertEquals(snapshotsBefore, transport.snapshotRequests)

        failNext = true
        sessionList.setWindowFocused(false)
        bridge.flush()
        assertEquals(listOf(false, true, false), reported)
        assertEquals(
            "session.window_focused 失败不应触发全量重同步",
            snapshotsBefore,
            transport.snapshotRequests,
        )
    }
}
