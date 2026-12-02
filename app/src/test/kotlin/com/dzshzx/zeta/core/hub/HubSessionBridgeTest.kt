package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.AndroidHubPlatform
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.LinuxEnv
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.TestDeps
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import com.dzshzx.zeta.core.waitUntil
import java.io.File
import java.time.LocalTime
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 端到端验证 [HubSessionBridge] 与真实 `zeta-hub`（`zetaHubHost`）+ 真实 `zeta-helper` + 真实 SSH 服务：
 * - `state.snapshot` / `state.delta` 投射到 `SessionList`（多设备、`pinned`、排序、搜索、`problem`、活动状态）
 * - 会话列表写操作与查询 RPC（`list`、`sort`、`pin`、`rename`、`archive`、`delete`、`end`、`search`、`search.clear`）
 * - `SessionList` 由 Go 中枢 `zeta-hub` 统一维护订阅连接并推送增量状态
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubSessionBridgeTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-session-bridge")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val tempDir: File
        get() = tempDirRule.file

    private lateinit var hubDir: File
    private lateinit var assetsDir: File
    private lateinit var key: SshKey
    private val clients = mutableListOf<ZetaHubClient>()
    private val bridges = mutableListOf<HubSessionBridge>()
    private val servers = mutableListOf<TestSshServer>()
    private val platforms = mutableListOf<AndroidHubPlatform>()

    @Before
    fun setUp() {
        hubDir = File(tempDir, "hub").apply { mkdirs() }
        assetsDir = fakeHubAssets(tempDir, "session-bridge-test")
        key = SshKey.generate("zeta-session-bridge-test")
    }

    @After
    fun tearDown() {
        bridges.forEach { runCatching { it.close() } }
        bridges.clear()
        platforms.forEach { runCatching { it.shutdownHub() } }
        platforms.clear()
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

    private fun probeHostKey(target: String): String =
        probeHubHostKey(key, assetsDir, tempDir, target, clients::add)

    private fun startRealHubClient(dir: File): ZetaHubClient =
        realHubClient(key, assetsDir, dir, "Pixel-Bridge", realHelperAssets()).also(clients::add)

    private fun newOfflineHub(): ConversationHub {
        val platform =
            AndroidHubPlatform(
                    app = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    // 跳过自动挂桥，由测试用例显式挂载受控桥接
                    attachHubBridges = false,
                )
                .also(platforms::add)
        return ConversationHub(platform)
    }

    /** 会话列表的增量格式不对（`sessions` 不是数组）：不当成空列表照上去，请中枢整份重发。 */
    @Test
    fun undecodableSessionDeltaRequestsFullSnapshot() {
        val script =
            File(tempDir, "bad-sessions-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo '{"type":"hello","protocol":1,"pid":'$$'}'
                    while IFS= read -r line; do
                      id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"push_bad"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                          echo '{"type":"changed","seq":2}' ;;
                        *'"call":"state.delta"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"seq":2,"base_seq":1,"sessions":{}}}' ;;
                        *'"call":"state.snapshot"'*)
                          echo x >> "${'$'}0.snap"
                          echo '{"type":"reply","id":'${'$'}id',"result":{"seq":1,"sessions":[]}}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }
        val snapshotAsked = File(tempDir, "bad-sessions-hub.sh.snap")
        val client =
            ZetaHubClient(
                    ownKey = { key },
                    keyStore = MemorySshKeyStore(),
                    initConfig = {
                        HubInitConfig(
                            dir = hubDir.path,
                            device = "Pixel-Bad-Delta",
                            lang = "zh-Hans",
                            assetsDir = assetsDir.path,
                            timeZone = "UTC",
                            trackRunning = false,
                        )
                    },
                    exitApp = {},
                    program = { script },
                )
                .also(clients::add)
        val hub = newOfflineHub()
        val bridge = HubSessionBridge(hub, hub.sessionList) { client }.also(bridges::add)
        bridge.bindClient(client)
        fun snapshots() = if (snapshotAsked.exists()) snapshotAsked.readLines().size else 0
        client.start()
        // 挂上时先拉一次初始整份
        assertTrue(waitUntil(10) { snapshots() == 1 })
        client.call("push_bad")
        assertTrue("解不出来的增量应请中枢整份重发", waitUntil(10) { snapshots() == 2 })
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
                hostKey = probeHostKey(target1),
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
                hostKey = probeHostKey(target2),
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

        // 预写入 hubDir/zeta.json（两台健康设备，默认选中 host1）
        HubJsonStore.writeAtomic(
            HubJsonStore.fileIn(hubDir),
            mapOf(
                "remoteHosts" to
                    HubJsonEntry.string(HubJsonStore.encodeRemoteHosts(listOf(host1, host2))),
                "backend" to HubJsonEntry.string(host1.id),
                "paneAll" to HubJsonEntry.bool(false),
            ),
        )

        val hub = newOfflineHub()

        val client = startRealHubClient(hubDir)
        val bridge = HubSessionBridge(hub, hub.sessionList) { client }.also(bridges::add)
        hub.sessionList.attachHubBridge(bridge)
        hub.attachDeviceBridge(bridge)
        assertNotNull(hub.sessionList.bridge)

        // 1. 首次刷新：拉到 host1 的两条会话并投影全部远程设备
        hub.sessionList.refresh()
        awaitMain {
            hub.devicesSynced &&
                hub.remoteHosts.map { it.id } == listOf(host1.id, host2.id) &&
                hub.sessionList.sessions.map { it.id }.toSet() == setOf(s1, s2)
        }
        assertEquals(SessionSort.Replied, hub.sessionList.sort)
        assertEquals(listOf(s1, s2), hub.sessionList.sessions.map { it.id })

        // 2. 切全部设备：多设备会话汇聚到 SessionList
        hub.selectAllHosts()
        awaitMain { hub.sessionList.sessions.map { it.id }.toSet() == setOf(s1, s2, s3) }

        // 3. 切排序 Created：s2（created=04:00）排在 s1（created=01:00）之前
        hub.sessionList.setSort(SessionSort.Created)
        awaitMain {
            hub.sessionList.sort == SessionSort.Created &&
                hub.sessionList.sessions.indexOfFirst { it.id == s2 } <
                    hub.sessionList.sessions.indexOfFirst { it.id == s1 }
        }

        // 4. 置顶 RPC：pin 同步到远端核心并投射 pinnedKeys 与 SessionSummary.pinned
        val s2Summary = hub.sessionList.sessions.first { it.id == s2 }
        hub.sessionList.togglePin(s2Summary)
        awaitMain {
            s2Summary.pinKey in hub.sessionList.pinnedKeys &&
                hub.sessionList.sessions.firstOrNull { it.id == s2 }?.pinned == true
        }

        // 5. 重命名 RPC
        hub.sessionList.rename(s2Summary, "缓存已核对")
        awaitMain { hub.sessionList.sessions.firstOrNull { it.id == s2 }?.title == "缓存已核对" }

        // 6. 全文搜索 RPC（含正文命中片段）与 search.clear 恢复
        hub.sessionList.search("quantum-zebra-42")
        awaitMain {
            hub.sessionList.searching &&
                hub.sessionList.searchProgress == SessionSearchProgress.Done &&
                hub.sessionList.searchResults.map { it.id } == listOf(s1) &&
                hub.sessionList.searchSnippets[s1]?.contains("quantum-zebra-42") == true
        }
        hub.sessionList.clearSearch()
        awaitMain {
            !hub.sessionList.searching &&
                hub.sessionList.searchProgress == SessionSearchProgress.Idle &&
                hub.sessionList.sessions.map { it.id }.toSet() == setOf(s1, s2, s3)
        }

        // 7. 归档与取消归档 RPC
        val s3Summary = hub.sessionList.sessions.first { it.id == s3 }
        hub.sessionList.archive(s3Summary, true)
        awaitMain { hub.sessionList.sessions.firstOrNull { it.id == s3 }?.archived == true }
        hub.sessionList.archive(hub.sessionList.sessions.first { it.id == s3 }, false)
        awaitMain { hub.sessionList.sessions.firstOrNull { it.id == s3 }?.archived == false }

        // 8. 切回单设备 listOnly(host1)
        hub.listOnly(host1.id)
        awaitMain { hub.sessionList.sessions.map { it.id }.toSet() == setOf(s1, s2) }

        // 9. 批量删除 RPC：同时删掉 s1 与 s2，确认列表清空且远端记录文件被真正删除
        val file1 = File(home1, ".claude/projects/-home-one/$s1.jsonl")
        val file2 = File(home1, ".claude/projects/-home-one/$s2.jsonl")
        hub.sessionList.delete(hub.sessionList.sessions.filter { it.id == s1 || it.id == s2 })
        bridge.flush()
        awaitMain { hub.sessionList.sessions.isEmpty() && !file1.exists() && !file2.exists() }
        assertFalse(file1.exists())
        assertFalse(file2.exists())

        // 11. 经 device.add 添加不可达设备（只装了 Antigravity）：默认工具照中枢按探测结果定的记，problem 投射到 SessionList.problem
        val badProbe =
            RemoteHosts.Probe.Ok(
                home = badHost.home,
                claude = "",
                system = "Linux x86_64",
                hostKey = badHost.hostKey,
                agy = "1.5.18",
            )
        val addedBad =
            hub.addRemoteHost(badHost.target, RemoteHost.Via.Direct, badProbe).getOrThrow()
        assertEquals(Harnesses.AGY, addedBad.defaultHarness)
        hub.onRemoteHostAdded(addedBad)
        assertEquals(Harnesses.AGY, hub.defaultHarness(addedBad.host.id))
        hub.sessionList.listOnly(addedBad.host.id)
        awaitMain { !hub.sessionList.problem.isNullOrBlank() }
        assertNotNull(hub.sessionList.problem)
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
        val platform =
            AndroidHubPlatform(
                    app = app,
                    keyFactory = { key },
                    keyStore = keyStore,
                    hubProgram = ::hubBinary,
                )
                .also(platforms::add)
        val hub = ConversationHub(platform)
        hub.settings.env =
            LinuxEnvConfig(LinuxEnv.OWN_ROOTFS, "zeta", 1000, 1000, "/home/zeta", "/home/zeta")
        assertTrue(platform.zetaHub.start() > 0L)

        // 1. 经 probe.via → add(token) 添加远程直连设备（不写 zeta.xml 的 remoteHosts）
        val probed = hub.probeRemote(target, RemoteHost.Via.Direct) as RemoteHosts.Probe.Ok
        assertNotNull("probe.via 应返回 token", probed.token)
        val added =
            hub.addRemoteHost(target, RemoteHost.Via.Direct, probed)
                .getOrThrow()
                .also(hub::onRemoteHostAdded)
                .host
        awaitMain { hub.remoteHost(added.id)?.target == target }
        assertNull("设备变动不应写回 zeta.xml 的 remoteHosts", hub.settings.snapshot()["remoteHosts"])

        // 2. 改名、改默认目录、开关连接、信任新指纹、切换登录密钥与删密钥清引用
        hub.rename(added.id, "工作站甲")
        hub.setDefaultCwd(added.id, "${remoteHome.path}/work")
        hub.rename(Backends.LOCAL, "我的测试机")
        hub.setDefaultCwd(Backends.LOCAL, "/home/zeta/proj")
        platform.flushHubSync()
        awaitMain {
            hub.backendName(added.id) == "工作站甲" &&
                hub.defaultCwd(added.id) == "${remoteHome.path}/work" &&
                hub.backendName(Backends.LOCAL) == "我的测试机" &&
                hub.defaultCwd(Backends.LOCAL) == "/home/zeta/proj"
        }

        // 清空本机自定义名应回退到平台真实设备名
        hub.rename(Backends.LOCAL, "")
        platform.flushHubSync()
        awaitMain {
            hub.customName(Backends.LOCAL) == null &&
                hub.backendName(Backends.LOCAL) == platform.deviceName
        }

        val tmpKey = File(tempDir, "imp_ed25519")
        assertEquals(
            0,
            ProcessBuilder("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", tmpKey.path)
                .start()
                .waitFor(),
        )
        val parsedKey =
            platform.zetaHub.parseKey(tmpKey.readText())
                as com.dzshzx.zeta.core.ssh.KeyParseResult.Ok
        val savedKey =
            keyStore.save(
                "工作密钥",
                parsedKey.pem,
                parsedKey.publicKey,
                parsedKey.fingerprint,
                parsedKey.algorithm,
            )
        hub.setHostKey(added.id, savedKey.id)
        platform.flushHubSync()
        awaitMain { hub.remoteHost(added.id)?.key == savedKey.id }

        hub.deleteImportedKey(savedKey.id)
        platform.flushHubSync()
        awaitMain { hub.remoteHost(added.id)?.key == null }

        hub.setConnected(added.id, false)
        platform.flushHubSync()
        awaitMain { hub.remoteHost(added.id)?.connected == false }
        hub.setConnected(added.id, true)
        platform.flushHubSync()
        awaitMain { hub.remoteHost(added.id)?.connected == true }

        // 3. device.check 正常探测并返回结果
        val check = hub.checkRemoteHost(added.id)
        assertTrue("device.check 应成功：$check", check is DeviceCheckResult.Ok)

        // 4. device.trust_hostkey 写入新主机公钥并同步投影
        val newHostKey = RemoteHosts.encodeKey(SshKey.generate("new-host").blob)
        hub.trustHostKey(added.id, newHostKey)
        platform.flushHubSync()
        awaitMain { hub.remoteHost(added.id)?.hostKey == newHostKey }

        // 5. device.setvia 切换连法为经 Debian
        val viaResult =
            hub.changeViaRemote(added.id, RemoteHost.Via.Debian, "deb-alias", null, null)
        assertTrue("device.setvia 应成功：$viaResult", viaResult.isSuccess)
        hub.applyViaChanged(added.id, RemoteHost.Via.Debian, "deb-alias", null, null)
        awaitMain {
            val h = hub.remoteHost(added.id)
            h?.via == RemoteHost.Via.Debian && h.target == "deb-alias" && h.hostKey == null
        }

        // 6. 删除设备时同步清理定时任务与通知规则，并回退到 local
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
        hub.selectBackend(added.id)
        hub.removeRemoteHost(added.id)
        platform.flushHubSync()
        awaitMain { hub.remoteHost(added.id) == null && hub.backend == Backends.LOCAL }
        assertNull(hub.remoteHost(added.id))
        assertEquals(listOf("t-local"), ScheduleStore.load(app).map { it.id })
        assertEquals(listOf("n-local"), NotifyRuleStore.load(app).map { it.id })
    }

    @Test
    fun activityProjectionDrivesSessionStatusUnreadAndEndBatch() {
        val hub = newOfflineHub()
        val recorded = mutableListOf<String>()
        val fakeBridge =
            object : SessionHubBridge {
                override fun refresh() {
                    recorded += "refresh"
                }

                override fun setAway(away: Boolean) {
                    recorded += "away:$away"
                }

                override fun listOnly(backend: String) {
                    recorded += "list:$backend"
                }

                override fun listAll() {
                    recorded += "list:all"
                }

                override fun setSort(sort: SessionSort) {
                    recorded += "sort:${sort.key}"
                }

                override fun setSortSync(sort: SessionSort): Boolean = true

                override fun move(session: SessionRef, target: SessionRef, below: Boolean) {
                    recorded +=
                        "move:${session.backend}/${session.id}->${target.backend}/${target.id}:$below"
                }

                override fun togglePin(backend: String, id: String) {
                    recorded += "pin:$backend/$id"
                }

                override fun listPins(): Set<String> = emptySet()

                override fun importPins(pins: Collection<String>): Boolean = true

                override fun rename(backend: String, id: String, title: String) {
                    recorded += "rename:$backend/$id:$title"
                }

                override fun archive(sessions: List<SessionRef>, archived: Boolean) {
                    recorded += "archive:$archived:${sessions.size}"
                }

                override fun delete(sessions: List<SessionRef>) {
                    recorded += "delete:${sessions.size}"
                }

                override fun end(sessions: List<SessionRef>) {
                    recorded += "end:${sessions.joinToString(",") { "${it.backend}/${it.id}" }}"
                }

                override fun search(query: String) {
                    recorded += "search:$query"
                }

                override fun clearSearch() {
                    recorded += "search.clear"
                }

                override fun close() = Unit
            }
        hub.sessionList.attachHubBridge(fakeBridge)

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
                          "file": "/home/me/s-wait.jsonl", "updated": 1000, "today": true,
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
                        "sort": "created",
                        "searching": false,
                        "search": "",
                        "background": [
                          {
                            "backend": "r-2", "id": "s-bg", "title": "远端后台",
                            "activity": "answering", "tasks": 1, "harness": "claude"
                          }
                        ],
                        "alerts": [
                          {
                            "backend": "r-1", "id": "s-alert-only", "title": "仅提醒",
                            "kind": "finished"
                          }
                        ],
                        "failed": ""
                      }
                    }
                    """
                        .trimIndent(),
                )
                .jsonObject

        hub.sessionList.applyHubPatch(HubSessionDecoder.decodeSnapshot(snapshotJson))

        assertEquals(SessionStatus.Activity.Unread, HubSessionDecoder.decodeActivity("unread"))
        assertEquals(SessionSort.Created, hub.sessionList.sort)
        assertEquals(setOf("r-1/s-wait"), hub.sessionList.pinnedKeys)
        // 先后和「今天」照中枢推来的
        assertEquals(listOf("s-wait", "s-unread"), hub.sessionList.sessions.map { it.id })
        assertEquals(listOf(true, false), hub.sessionList.sessions.map { it.today })
        assertEquals(
            SessionStatus(SessionStatus.Activity.Waiting, tasks = 2),
            hub.sessionStatus("s-wait"),
        )
        assertTrue(hub.isActive("s-wait"))
        assertEquals(SessionStatus(SessionStatus.Activity.Unread), hub.sessionStatus("s-unread"))
        assertFalse("未读但已闲置的会话不应阻塞删除", hub.isActive("s-unread"))
        assertNull("side.alerts 不再单独制造本地未读状态", hub.sessionStatus("s-alert-only"))
        assertEquals(
            SessionStatus(SessionStatus.Activity.Answering, tasks = 1),
            hub.sessionStatus("s-bg"),
        )

        // 后续增量将 unread 改为 idle 或 "" 时，状态应立即更新/清除
        val deltaToIdle =
            Json.parseToJsonElement(
                    """
                    {
                      "sessions": [
                        {
                          "backend": "r-1", "id": "s-unread", "harness": "agy",
                          "title": "未读回复", "place": "proj", "cwd": "/home/me/proj",
                          "file": "/home/me/s-unread.jsonl", "updated": 800,
                          "pinned": false, "external": true, "ended": false, "archived": false,
                          "activity": "idle", "tasks": 0, "snippet": "", "draft": ""
                        }
                      ]
                    }
                    """
                        .trimIndent(),
                )
                .jsonObject
        hub.sessionList.applyHubPatch(
            HubSessionDecoder.decodeDelta(
                HubDelta(seq = 8, baseSeq = 7, full = false, state = null, raw = deltaToIdle),
            ),
        )
        assertEquals(SessionStatus(SessionStatus.Activity.Idle), hub.sessionStatus("s-unread"))
        assertFalse(hub.isActive("s-unread"))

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
        hub.sessionList.applyHubPatch(
            HubSessionDecoder.decodeDelta(
                HubDelta(seq = 9, baseSeq = 8, full = false, state = null, raw = deltaToQuiet),
            ),
        )
        assertNull("增量清成空串后应立即清除未读/闲置状态", hub.sessionStatus("s-unread"))
        assertFalse(hub.isActive("s-unread"))

        // 搜索状态下，增量清除命中的未读会话也应立即生效，同时保留未命中的会话状态
        val searchingWithUnread =
            Json.parseToJsonElement(
                    """
                    {
                      "side": {
                        "sort": "created",
                        "searching": true,
                        "search": "done",
                        "background": [],
                        "alerts": [],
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
        hub.sessionList.applyHubPatch(
            HubSessionDecoder.decodeDelta(
                HubDelta(
                    seq = 10,
                    baseSeq = 9,
                    full = false,
                    state = null,
                    raw = searchingWithUnread,
                ),
            ),
        )
        assertEquals(SessionStatus(SessionStatus.Activity.Unread), hub.sessionStatus("s-unread"))
        hub.sessionList.applyHubPatch(
            HubSessionDecoder.decodeDelta(
                HubDelta(seq = 11, baseSeq = 10, full = false, state = null, raw = deltaToQuiet),
            ),
        )
        assertNull("搜索结果里增量清除未读也应立即生效", hub.sessionStatus("s-unread"))

        // 验证 endSessions 批量走单次 end RPC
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
        hub.endSessions(list)
        assertEquals(listOf("end:r-1/s-live1,r-2/s-ext"), recorded)
    }

    @Test
    fun configHostsCallsLocalConfigHostsThroughRealZetaHub() {
        val hub = newOfflineHub()
        val client = startRealHubClient(hubDir)
        val bridge = HubSessionBridge(hub, hub.sessionList) { client }.also(bridges::add)
        hub.attachDeviceBridge(bridge)

        // 未配置本机 Debian 时，经中枢 local.config_hosts 返回未就绪错误而非空列表
        val result = bridge.configHosts()
        assertTrue("未配本机环境应返回失败：$result", result.isFailure)
        val msg = result.exceptionOrNull()?.message.orEmpty()
        assertTrue("失败原因应可读：$msg", msg.isNotBlank())
    }
}
