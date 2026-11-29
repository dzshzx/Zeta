package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.AndroidHubPlatform
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.PathKind
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.SharedPrefStore
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.removeTestDir
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import java.io.File
import java.nio.file.Files
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 端到端验证 [HubComposerBridge] 与真实 `zeta-hub`（`zetaHubHost`）+ 真实 `zeta-helper` + 真实 SSH 服务：
 * - 草稿同步、切换对话保留草稿、新对话共用草稿、改号（rekey）、删会话清草稿与侧栏预览，且不再写旧 `zeta_drafts`
 * - 常用指令经 `prompts.*` RPC 增删改排，且首次为空时兼容迁入本机旧常用指令
 * - 附件上传、取消移除与远端路径校验经 `zeta-hub` RPC 执行，不走 Kotlin `LinuxShell`
 * - `zeta-hub` 被 `kill -9` 重启后，经 `onRecovered` 自动恢复草稿与侧栏预览
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubComposerBridgeTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private lateinit var tempDir: File
    private lateinit var hubDir: File
    private lateinit var assetsDir: File
    private lateinit var key: SshKey
    private val clients = mutableListOf<ZetaHubClient>()
    private val bridges = mutableListOf<HubComposerBridge>()
    private val servers = mutableListOf<TestSshServer>()
    private val platforms = mutableListOf<AndroidHubPlatform>()

    @Before
    fun setUp() {
        tempDir = Files.createTempDirectory("zeta-hub-composer-bridge").toFile()
        hubDir = File(tempDir, "hub").apply { mkdirs() }
        assetsDir = fakeHubAssets(tempDir, "composer-bridge-test")
        key = SshKey.generate("zeta-composer-bridge-test")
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
        removeTestDir(tempDir)
    }

    private fun probeHostKey(target: String): String =
        probeHubHostKey(key, assetsDir, tempDir, target, clients::add)

    private fun startRealHubClient(dir: File, autoRestart: Boolean = true): ZetaHubClient =
        realHubClient(key, assetsDir, dir, "Pixel-Composer", realHelperAssets(), autoRestart)
            .also(clients::add)

    private fun newRemoteSetup(hostId: String = "r-comp0001"): Pair<TestSshServer, RemoteHost> {
        val sshHome = File(tempDir, "ssh-home-$hostId").apply { mkdirs() }
        val ssh = TestSshServer(key, sshHome).also(servers::add)
        val target = "zeta-test@127.0.0.1:${ssh.target.port}"
        val hostKey = probeHostKey(target)
        val host =
            RemoteHost(
                id = hostId,
                customName = "草稿测试主机",
                target = target,
                home = sshHome.path,
                defaultCwd = sshHome.path,
                via = RemoteHost.Via.Direct,
                hostKey = hostKey,
                connected = true,
            )
        HubJsonStore.writeAtomic(
            HubJsonStore.fileIn(hubDir),
            mapOf(
                "remoteHosts" to HubJsonEntry.string(RemoteHosts.encode(listOf(host))),
                "backend" to HubJsonEntry.string(host.id),
                "paneAll" to HubJsonEntry.bool(true),
            ),
        )
        return ssh to host
    }

    private fun testConv(hub: ConversationHub, sessionId: String? = null): Conversation =
        Conversation(
            hub = hub,
            sessionId = sessionId,
            title = "",
            historyFile = null,
            backend = "local",
            cwd = "/tmp",
        )

    @Test
    fun draftsSwitchRekeyForgetAndPreviewManagedByZetaHubWithoutWritingOldPrefs() {
        val platform =
            AndroidHubPlatform(app, keyFactory = { key }, keyStore = MemorySshKeyStore())
                .also(platforms::add)
        val hub = ConversationHub(platform)
        val oldPrefs = SharedPrefStore(app, "legacy_drafts_untouched")
        val shellCalls = AtomicInteger(0)
        val drafts =
            ComposerDrafts(
                prefs = oldPrefs,
                imageDir = File(tempDir, "legacy-img-dir"),
                settings = hub.settings,
                shellFor = {
                    shellCalls.incrementAndGet()
                    null
                },
            )
        val client = startRealHubClient(hubDir, autoRestart = false)
        assertTrue(client.start() > 0L)

        val bridge =
            HubComposerBridge(
                    drafts = drafts,
                    tempUploadDir = File(tempDir, "stage"),
                    clientProvider = { client },
                )
                .also(bridges::add)
        bridge.bindClient(client)
        drafts.attachHubBridge(bridge)
        bridge.flush()

        // 1. 新对话共用草稿
        val newConv1 = testConv(hub)
        val newDraft1 = drafts.of(newConv1)
        newDraft1.input.setTextAndPlaceCursorAtEnd("还没发出的新对话草稿")
        drafts.save(newDraft1)
        bridge.flush()

        val newConv2 = testConv(hub)
        assertEquals("还没发出的新对话草稿", drafts.of(newConv2).input.text.toString())

        // 2. 切到已有会话并保存草稿，再切回确认草稿保留且侧栏有预览
        val convA = testConv(hub, sessionId = "s-comp-a")
        val draftA = drafts.of(convA)
        draftA.input.setTextAndPlaceCursorAtEnd("会话 A 的草稿内容\n第二行")
        drafts.save(draftA)
        bridge.flush()

        awaitMain(5) { drafts.preview("s-comp-a") == "会话 A 的草稿内容" }
        assertEquals("会话 A 的草稿内容\n第二行", drafts.of(convA).input.text.toString())
        assertNull("走 zeta-hub 时不应写入旧 zeta_drafts", oldPrefs.getString(ComposerDrafts.KEY, null))
        assertTrue(
            "应落盘到 hubDir/zeta_drafts.json",
            File(hubDir, HubMigration.DRAFTS_FILE_NAME).isFile,
        )

        // 3. 改号（rekey）：草稿与侧栏预览跟着改到新会话号
        drafts.rekey(convA, "s-comp-a", "s-comp-b")
        bridge.flush()
        awaitMain(5) {
            drafts.preview("s-comp-a") == null && drafts.preview("s-comp-b") == "会话 A 的草稿内容"
        }

        // 4. 删会话（forget）：草稿与预览一起清空
        drafts.forget(listOf("s-comp-b"))
        bridge.flush()
        awaitMain(5) { drafts.preview("s-comp-b") == null }
        assertEquals("不应触发旧 Kotlin LinuxShell", 0, shellCalls.get())
    }

    @Test
    fun savedPromptsCrudAndLegacyMigrationThroughZetaHub() {
        val platform =
            AndroidHubPlatform(app, keyFactory = { key }, keyStore = MemorySshKeyStore())
                .also(platforms::add)
        val hub = ConversationHub(platform)
        val drafts =
            ComposerDrafts(
                prefs = SharedPrefStore(app, "unused_drafts_prompts"),
                imageDir = File(tempDir, "unused-img"),
                settings = hub.settings,
                shellFor = { null },
            )
        val client = startRealHubClient(hubDir, autoRestart = false)
        assertTrue(client.start() > 0L)

        val legacy = listOf(SavedPrompt("legacy-1", "旧指令", "总结本周改动"))
        val bridge =
            HubComposerBridge(
                    drafts = drafts,
                    tempUploadDir = File(tempDir, "stage-prompts"),
                    legacyPromptLoader = { legacy },
                    clientProvider = { client },
                )
                .also(bridges::add)
        bridge.bindClient(client)

        // 首次加载时中枢为空，自动迁入旧常用指令
        val initial = bridge.loadPrompts()
        assertEquals(listOf("旧指令" to "总结本周改动"), initial.map { it.name to it.text })

        // 新增、修改、排序、删除均走 prompts.* RPC
        val afterAdd = bridge.addPrompt("巡检", "检查服务健康状态").getOrThrow()
        assertEquals(2, afterAdd.size)
        assertEquals("巡检", afterAdd[0].name)

        val addedId = afterAdd[0].id
        val afterEdit = bridge.updatePrompt(addedId, "深度巡检", "检查服务与磁盘状态").getOrThrow()
        assertEquals("深度巡检", afterEdit.first { it.id == addedId }.name)

        val afterMove = bridge.movePrompt(addedId, +1)
        assertEquals(addedId, afterMove[1].id)

        val afterRemove = bridge.removePrompt(addedId)
        assertEquals(1, afterRemove.size)
        assertEquals("legacy-1", afterRemove[0].id)
        awaitMain(5) { bridge.observedPrompts.map { it.id } == listOf("legacy-1") }
    }

    @Test
    fun uploadRemoveAndCheckPathsRunThroughZetaHubWithoutKotlinLinuxShell() {
        val (_, host) = newRemoteSetup("r-upload01")
        val sshHome = File(host.home)
        val existingFile = File(sshHome, "notes.txt").apply { writeText("hello remote") }
        val existingDir = File(sshHome, "workspace").apply { mkdirs() }
        val missingPath = File(sshHome, "no-such-file.txt").path

        val platform =
            AndroidHubPlatform(app, keyFactory = { key }, keyStore = MemorySshKeyStore())
                .also(platforms::add)
        val hub = ConversationHub(platform)
        val shellCalls = AtomicInteger(0)
        val drafts =
            ComposerDrafts(
                prefs = SharedPrefStore(app, "unused_drafts_upload"),
                imageDir = File(tempDir, "unused-img-upload"),
                settings = hub.settings,
                shellFor = {
                    shellCalls.incrementAndGet()
                    null
                },
            )
        val client = startRealHubClient(hubDir, autoRestart = false)
        assertTrue(client.start() > 0L)

        val bridge =
            HubComposerBridge(
                    drafts = drafts,
                    tempUploadDir = File(tempDir, "stage-upload"),
                    clientProvider = { client },
                )
                .also(bridges::add)
        bridge.bindClient(client)

        // 1. 路径校验走 composer.check_paths RPC
        val kinds =
            bridge.checkPaths(host.id, listOf(existingFile.path, existingDir.path, missingPath))
        assertEquals(listOf(PathKind.File, PathKind.Folder, PathKind.Missing), kinds)

        // 2. 流式文件上传走 composer.upload RPC
        val payload = "来自 Android 输入栏的附件内容".toByteArray(Charsets.UTF_8)
        val copied =
            bridge.uploadFile(host.id, "report.txt", 1024L * 1024L) { payload.inputStream() }
        assertFalse(copied.tooLarge)
        val remotePath = checkNotNull(copied.path) { "经 zeta-hub 上传应返回远端路径" }
        assertTrue("远端上传的文件应真实存在", File(remotePath).isFile)
        assertTrue("远端文件内容必须一致", File(remotePath).readBytes().contentEquals(payload))

        // 3. 超限文件直接拦截返回 tooLarge
        val tooBig = bridge.uploadFile(host.id, "big.bin", 4L) { ByteArray(10).inputStream() }
        assertTrue(tooBig.tooLarge)
        assertNull(tooBig.path)

        // 4. 移除已上传附件走 composer.remove_upload RPC
        bridge.removeUpload(host.id, remotePath)
        assertFalse("移除后远端文件应被删掉", File(remotePath).exists())

        // 5. 字节附件上传走 composer.upload RPC
        val bytesPath = bridge.uploadBytes(host.id, "note.md", "# 摘要".toByteArray(Charsets.UTF_8))
        assertNotNull(bytesPath)
        assertEquals("# 摘要", File(bytesPath!!).readText(Charsets.UTF_8))

        assertEquals("全流程绝不走 Kotlin LinuxShell", 0, shellCalls.get())
    }

    @Test
    fun kill9RestartsZetaHubAndRecoversDraftsAutomatically() {
        val platform =
            AndroidHubPlatform(app, keyFactory = { key }, keyStore = MemorySshKeyStore())
                .also(platforms::add)
        val hub = ConversationHub(platform)
        val drafts =
            ComposerDrafts(
                prefs = SharedPrefStore(app, "unused_drafts_recover"),
                imageDir = File(tempDir, "unused-img-recover"),
                settings = hub.settings,
                shellFor = { null },
            )
        val client = startRealHubClient(hubDir, autoRestart = true)
        val firstPid = client.start()
        assertTrue(firstPid > 0L)

        val recoveredLatch = CountDownLatch(1)
        client.addObserver(
            object : ZetaHubClient.ChildObserver {
                override fun onRecovered(
                    pid: Long,
                    restartCount: Int,
                    snapshot: kotlinx.serialization.json.JsonObject,
                ) {
                    recoveredLatch.countDown()
                }
            },
        )

        val bridge =
            HubComposerBridge(
                    drafts = drafts,
                    tempUploadDir = File(tempDir, "stage-recover"),
                    clientProvider = { client },
                )
                .also(bridges::add)
        bridge.bindClient(client)
        drafts.attachHubBridge(bridge)
        bridge.flush()

        val conv = testConv(hub, sessionId = "s-recover-01")
        val draft = drafts.of(conv)
        draft.input.setTextAndPlaceCursorAtEnd("进程崩溃后必须还在的草稿")
        drafts.save(draft)
        bridge.flush()
        awaitMain(5) { drafts.preview("s-recover-01") == "进程崩溃后必须还在的草稿" }

        // 清空本地预览缓存以验证恢复确实来自重启后的 zeta-hub
        drafts.applyHubPreviews(emptyMap())
        assertNull(drafts.preview("s-recover-01"))

        // 向真实 zeta-hub 子进程发送 SIGKILL (kill -9)
        val killExit = ProcessBuilder("kill", "-9", firstPid.toString()).start().waitFor()
        assertEquals(0, killExit)
        assertTrue("zeta-hub 应在 kill -9 后自动重启恢复", recoveredLatch.await(15, TimeUnit.SECONDS))
        val newPid = checkNotNull(client.currentPid())
        assertNotEquals("重启后的 PID 应不同", firstPid, newPid)

        awaitMain(10) { drafts.preview("s-recover-01") == "进程崩溃后必须还在的草稿" }
    }

    /** 前两次 drafts.list 答出错、之后答一份草稿预览的假中枢；`push` 答完再推一次 changed，state.delta 答一份空增量。 */
    private fun flakyDraftsHub(): File =
        File(tempDir, "flaky-drafts-hub.sh").apply {
            writeText(
                """
                #!/bin/sh
                echo '{"type":"hello","protocol":1,"pid":'$$'}'
                lists=0
                seq=1
                while IFS= read -r line; do
                  id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                  case "${'$'}line" in
                    *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                    *'"call":"drafts.list"'*)
                      lists=$((lists + 1))
                      if [ "${'$'}lists" -le 2 ]; then
                        echo '{"type":"reply","id":'${'$'}id',"error":"busy"}'
                      else
                        echo '{"type":"reply","id":'${'$'}id',"result":{"drafts":[],"previews":{"s1":"留着的草稿"}}}'
                      fi ;;
                    *'"call":"push"'*)
                      seq=$((seq + 1))
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                      echo '{"type":"changed","seq":'${'$'}seq'}' ;;
                    *'"call":"state.delta"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":'${'$'}seq',"base_seq":1,"full":false}}' ;;
                    *'"call":"state.snapshot"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":'${'$'}seq'}}' ;;
                    *'"method":"shutdown"'*) exit 0 ;;
                  esac
                done
                """
                    .trimIndent() + "\n",
            )
            setExecutable(true)
        }

    /** 开头读草稿簿没成（挂上桥、子进程起来时读的都没成）：之后中枢一有变化就再读，直到读成，不是这次运行里再也不同步。 */
    @Test
    fun draftsSyncRetriesAfterFirstListFails() {
        val hub =
            ConversationHub(
                AndroidHubPlatform(app, keyFactory = { key }, keyStore = MemorySshKeyStore())
                    .also(platforms::add),
            )
        val drafts =
            ComposerDrafts(
                prefs = SharedPrefStore(app, "drafts_retry"),
                imageDir = File(tempDir, "retry-img"),
                settings = hub.settings,
                shellFor = { null },
            )
        val script = flakyDraftsHub()
        val client =
            ZetaHubClient(
                    ownKey = { key },
                    keyStore = MemorySshKeyStore(),
                    initConfig = { HubInitConfig(dir = hubDir.path, device = "Pixel-Retry") },
                    autoRestart = false,
                    program = { script },
                )
                .also(clients::add)
        val bridge =
            HubComposerBridge(drafts, File(tempDir, "uploads-retry")) { client }.also(bridges::add)
        val failures = { DiagLog.entries().count { it.message.contains("zeta-hub 草稿操作失败") } }
        val before = failures()
        drafts.attachHubBridge(bridge)
        awaitMain(10_000L) { failures() > before }
        assertNull(drafts.preview("s1"))

        // 前两次读都答出错：第一次变化时再读仍没成，第二次变化时读成
        client.call("push")
        awaitMain(10_000L) { failures() >= before + 2 }
        client.call("push")
        awaitMain(10_000L) { drafts.preview("s1") == "留着的草稿" }
    }
}
