package com.dzshzx.zeta.core.hub

import android.app.Application
import android.graphics.Bitmap
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.ui.graphics.asImageBitmap
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.PathKind
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.objectList
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.optObject
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import com.dzshzx.zeta.core.str
import java.io.ByteArrayOutputStream
import java.io.File
import java.util.Base64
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
import org.robolectric.annotation.GraphicsMode

/**
 * 端到端验证 [HubComposerBridge] 与真实 `zeta-hub`（`zetaHubHost`）+ 真实 `zeta-helper` + 真实 SSH 服务：
 * - 草稿同步、切换对话保留草稿、新对话共用草稿、改号（rekey）、删会话经中枢回推清草稿与侧栏预览
 * - `drafts.save` 仅传新增图片 `data`、已落盘图片省略 `data`、保存失败不污染集合、`rekey`/`forget` 同步更新集合
 * - 常用指令经 `prompts.*` RPC 增删改排
 * - 附件上传、取消移除与远端路径校验经 `zeta-hub` RPC 执行
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [37])
class HubComposerBridgeTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-composer-bridge")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val tempDir: File
        get() = tempDirRule.file

    private lateinit var hubDir: File
    private lateinit var assetsDir: File
    private lateinit var key: SshKey
    private val clients = mutableListOf<ZetaHubClient>()
    private val bridges = mutableListOf<HubBridge>()
    private val servers = mutableListOf<TestSshServer>()
    private val hubs = mutableListOf<ConversationHub>()

    @Before
    fun setUp() {
        hubDir = File(tempDir, "hub").apply { mkdirs() }
        assetsDir = fakeHubAssets(tempDir, "composer-bridge-test")
        key = SshKey.generate("zeta-composer-bridge-test")
    }

    @After
    fun tearDown() {
        bridges.forEach { runCatching { it.close() } }
        bridges.clear()
        hubs.forEach { runCatching { it.shutdownHub() } }
        hubs.clear()
        clients.forEach { runCatching { it.shutdown() } }
        clients.clear()
        servers.forEach { runCatching { it.close() } }
        servers.clear()
    }

    private fun probeHostKey(target: String): String =
        probeHubHostKey(key, assetsDir, tempDir, target, clients::add)

    private fun startRealHubClient(dir: File): ZetaHubClient =
        realHubClient(key, assetsDir, dir, "Pixel-Composer", realHelperAssets()).also(clients::add)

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
                "remoteHosts" to HubJsonEntry.string(HubJsonStore.encodeRemoteHosts(listOf(host))),
                "backend" to HubJsonEntry.string(host.id),
                "paneAll" to HubJsonEntry.bool(true),
            ),
        )
        return ssh to host
    }

    private fun writeSessionFile(home: File, id: String, title: String) {
        val dir = File(home, ".claude/projects/-home-drafts").apply { mkdirs() }
        val lines =
            listOf(
                """{"type":"user","timestamp":"2026-11-29T01:00:00Z","cwd":"/home/drafts","message":{"role":"user","content":"$title"}}""",
                """{"type":"assistant","timestamp":"2026-11-29T02:00:00Z","message":{"role":"assistant","content":[{"type":"text","text":"好的"}]}}""",
            )
        File(dir, "$id.jsonl").writeText(lines.joinToString("\n") + "\n")
    }

    private fun testConv(
        hub: ConversationHub,
        sessionId: String? = null,
        backend: String = "local",
    ): Conversation =
        Conversation(
            hub = hub,
            sessionId = sessionId,
            title = "",
            backend = backend,
            cwd = "/tmp",
        )

    private fun sampleAttachment(id: String, color: Int): Attachment {
        val bitmap =
            Bitmap.createBitmap(16, 16, Bitmap.Config.ARGB_8888).apply { eraseColor(color) }
        val bytes =
            ByteArrayOutputStream()
                .also { bitmap.compress(Bitmap.CompressFormat.JPEG, 80, it) }
                .toByteArray()
        return Attachment(
            id = id,
            preview = bitmap.asImageBitmap(),
            mediaType = "image/jpeg",
            base64 = Base64.getEncoder().encodeToString(bytes),
        )
    }

    @Test
    fun draftsSwitchRekeyForgetAndPreviewManagedByZetaHub() {
        val hub =
            ConversationHub(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridges = false,
                )
                .also(hubs::add)
        val drafts = ComposerDrafts()
        val client = startRealHubClient(hubDir)
        assertTrue(client.start() > 0L)

        val bridge =
            HubBridge(
                    hub = hub,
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

        // 2. 切到已有会话并保存带图草稿，再修改文字后重新拉起草稿簿确认图片仍可读
        val convA = testConv(hub, sessionId = "s-comp-a")
        val draftA = drafts.of(convA)
        val imgA = sampleAttachment("img-e2e-1", 0xFF336699.toInt())
        draftA.attachments += imgA
        draftA.input.setTextAndPlaceCursorAtEnd("会话 A 的草稿内容\n第二行")
        drafts.save(draftA)
        bridge.flush()

        draftA.input.setTextAndPlaceCursorAtEnd("会话 A 修改后的文字\n第二行")
        drafts.save(draftA)
        bridge.flush()

        awaitMain(5) { drafts.preview("s-comp-a") == "会话 A 修改后的文字" }
        assertEquals("会话 A 修改后的文字\n第二行", drafts.of(convA).input.text.toString())
        assertTrue("应落盘到 hubDir/zeta_drafts.json", File(hubDir, "zeta_drafts.json").isFile)
        assertTrue("草稿图片应落盘到 hubDir/drafts/", File(File(hubDir, "drafts"), imgA.id).isFile)
        assertEquals(
            Base64.getDecoder().decode(imgA.base64).toList(),
            bridge.readDraftImage(imgA.id)?.toList(),
        )

        // 3. 改号（rekey）：草稿、磁盘图片与侧栏预览跟着改到新会话号
        drafts.rekey(convA, "s-comp-a", "s-comp-b")
        bridge.flush()
        awaitMain(5) {
            drafts.preview("s-comp-a") == null && drafts.preview("s-comp-b") == "会话 A 修改后的文字"
        }
        assertTrue("rekey 后磁盘图片应保留", File(File(hubDir, "drafts"), imgA.id).isFile)

        // 4. 显式 forget：草稿、磁盘图片与预览一起清空
        drafts.forget(listOf("s-comp-b"))
        bridge.flush()
        awaitMain(5) { drafts.preview("s-comp-b") == null }
        assertFalse("forget 后磁盘图片应清理", File(File(hubDir, "drafts"), imgA.id).exists())
    }

    @Test
    fun deletingSessionThroughHubClearsDraftAndMemoryInAndroid() {
        val (_, host) = newRemoteSetup("r-del0001")
        val sshHome = File(host.home)
        val sGone = "aaaaaaaa-1111-4111-8111-111111111111"
        val sKept = "bbbbbbbb-2222-4222-8222-222222222222"
        writeSessionFile(sshHome, sGone, "待删会话")
        writeSessionFile(sshHome, sKept, "保留会话")

        val hub =
            ConversationHub(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridges = false,
                )
                .also(hubs::add)
        val client = startRealHubClient(hubDir)
        assertTrue(client.start() > 0L)

        val bridge =
            HubBridge(hub, hub.sessionList, hub.drafts, File(tempDir, "stage-del")) { client }
                .also(bridges::add)
        bridge.bindClient(client)
        hub.sessionList.attachHubBridge(bridge)
        hub.attachDeviceBridge(bridge)
        hub.attachComposerBridge(bridge)
        bridge.flush()

        hub.sessionList.refresh()
        awaitMain(15_000L) { hub.sessionList.sessions.map { it.id }.toSet() == setOf(sGone, sKept) }

        val convGone = testConv(hub, sessionId = sGone, backend = host.id)
        val draftGone = hub.drafts.of(convGone)
        val imgGone = sampleAttachment("img-del-1", 0xFFCC4422.toInt())
        draftGone.attachments += imgGone
        draftGone.input.setTextAndPlaceCursorAtEnd("待删会话里的草稿")
        hub.drafts.save(draftGone)

        val convKept = testConv(hub, sessionId = sKept, backend = host.id)
        val draftKept = hub.drafts.of(convKept)
        draftKept.input.setTextAndPlaceCursorAtEnd("保留会话里的草稿")
        hub.drafts.save(draftKept)
        bridge.flush()
        awaitMain(5_000L) {
            hub.drafts.preview(sGone) == "待删会话里的草稿" && hub.drafts.preview(sKept) == "保留会话里的草稿"
        }
        assertTrue(File(File(hubDir, "drafts"), imgGone.id).isFile)

        // 通过 SessionList.delete 删除会话（不再在 Kotlin 调 hub.drafts.forget，完全交由中枢 gone 回调清理并回推）
        val goneSummary = hub.sessionList.sessions.first { it.id == sGone }
        hub.sessionList.delete(listOf(goneSummary))
        bridge.flush()

        awaitMain(15_000L) {
            hub.drafts.preview(sGone) == null && !File(File(hubDir, "drafts"), imgGone.id).exists()
        }
        assertEquals("保留会话里的草稿", hub.drafts.preview(sKept))
        // live 映射已清干净：重新打开该会话号返回空草稿，且旧 draft 引用再次 save 不会写回中枢
        assertTrue(
            hub.drafts.of(testConv(hub, sessionId = sGone, backend = host.id)).input.text.isEmpty(),
        )
        hub.drafts.save(draftGone)
        bridge.flush()
        val afterReply = HubComposerDecoder.decodeDraftsReply(client.call("drafts.list").jsonObject)
        assertEquals(listOf(sKept), afterReply.records.map { it.key })
    }

    /** 记录每次 drafts.save 请求并按序号脚本化返回（第 4 次 save 故意返回错误）的假中枢，用于验证已落盘图片省略 data。 */
    private fun recordingDraftsHub(logFile: File): File =
        File(tempDir, "recording-drafts-hub.sh").apply {
            writeText(
                """
                #!/bin/sh
                echo '{"type":"hello","protocol":1,"pid":'$$'}'
                saves=0
                while IFS= read -r line; do
                  id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                  case "${'$'}line" in
                    *'"method":"init"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                    *'"call":"drafts.list"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"drafts":[],"previews":{}}}' ;;
                    *'"call":"drafts.save"'*)
                      printf '%s\n' "${'$'}line" >> '${logFile.path}'
                      saves=$((saves + 1))
                      case "${'$'}saves" in
                        1) echo '{"type":"reply","id":'${'$'}id',"result":{"drafts":[{"key":"s1","text":"第一版","selection":[3,3],"images":[{"id":"img-1","type":"image/jpeg","bytes":10}],"files":[],"at":1}],"previews":{"s1":"第一版"}}}' ;;
                        2) echo '{"type":"reply","id":'${'$'}id',"result":{"drafts":[{"key":"s1","text":"改了字","selection":[3,3],"images":[{"id":"img-1","type":"image/jpeg","bytes":10}],"files":[],"at":2}],"previews":{"s1":"改了字"}}}' ;;
                        3) echo '{"type":"reply","id":'${'$'}id',"result":{"drafts":[{"key":"s1","text":"加第二张","selection":[4,4],"images":[{"id":"img-1","type":"image/jpeg","bytes":10},{"id":"img-2","type":"image/jpeg","bytes":10}],"files":[],"at":3}],"previews":{"s1":"加第二张"}}}' ;;
                        4) echo '{"type":"reply","id":'${'$'}id',"error":"simulated disk full"}' ;;
                        5) echo '{"type":"reply","id":'${'$'}id',"result":{"drafts":[{"key":"s1","text":"加第三张","selection":[4,4],"images":[{"id":"img-1","type":"image/jpeg","bytes":10},{"id":"img-2","type":"image/jpeg","bytes":10},{"id":"img-3","type":"image/jpeg","bytes":10}],"files":[],"at":5}],"previews":{"s1":"加第三张"}}}' ;;
                        6) echo '{"type":"reply","id":'${'$'}id',"result":{"drafts":[{"key":"s2","text":"改号后","selection":[3,3],"images":[{"id":"img-1","type":"image/jpeg","bytes":10},{"id":"img-2","type":"image/jpeg","bytes":10},{"id":"img-3","type":"image/jpeg","bytes":10}],"files":[],"at":6}],"previews":{"s2":"改号后"}}}' ;;
                        *) echo '{"type":"reply","id":'${'$'}id',"result":{"drafts":[{"key":"s3","text":"重新带图","selection":[4,4],"images":[{"id":"img-1","type":"image/jpeg","bytes":10}],"files":[],"at":7}],"previews":{"s3":"重新带图"}}}' ;;
                      esac ;;
                    *'"call":"drafts.rekey"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"drafts":[{"key":"s2","text":"加第三张","selection":[4,4],"images":[{"id":"img-1","type":"image/jpeg","bytes":10},{"id":"img-2","type":"image/jpeg","bytes":10},{"id":"img-3","type":"image/jpeg","bytes":10}],"files":[],"at":5}],"previews":{"s2":"加第三张"}}}' ;;
                    *'"call":"drafts.forget"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"drafts":[],"previews":{}}}' ;;
                    *'"method":"shutdown"'*) exit 0 ;;
                  esac
                done
                """
                    .trimIndent() + "\n",
            )
            setExecutable(true)
        }

    private fun parseSavedImages(logLine: String): Map<String, String?> {
        val root = Json.parseToJsonElement(logLine).jsonObject
        val params = root.optObject("params") ?: error("missing params in $logLine")
        return params.objectList("images").associate { item ->
            (item.str("id") ?: error("missing id")) to item.str("data")
        }
    }

    @Test
    fun saveDraftOmitsPersistedImageDataAndHandlesFailureRekeyForget() {
        val logFile = File(tempDir, "drafts-save-calls.log")
        val script = recordingDraftsHub(logFile)
        val hub =
            ConversationHub(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridges = false,
                )
                .also(hubs::add)
        val drafts = ComposerDrafts()
        val client =
            ZetaHubClient(
                    ownKey = { key },
                    keyStore = MemorySshKeyStore(),
                    initConfig = { HubInitConfig(dir = hubDir.path, device = "Pixel-Img") },
                    program = { script },
                )
                .also(clients::add)
        val bridge =
            HubBridge(hub, hub.sessionList, drafts, File(tempDir, "uploads-img")) { client }
                .also(bridges::add)
        drafts.attachHubBridge(bridge)
        bridge.flush()

        val conv = testConv(hub, sessionId = "s1")
        val draft = drafts.of(conv)
        val img1 = sampleAttachment("img-1", 0xFF112233.toInt())
        val img2 = sampleAttachment("img-2", 0xFF445566.toInt())
        val img3 = sampleAttachment("img-3", 0xFF778899.toInt())

        // 1. 首次存图：带 data
        draft.attachments += img1
        draft.input.setTextAndPlaceCursorAtEnd("第一版")
        drafts.save(draft)
        bridge.flush()
        awaitMain(5_000L) { drafts.preview("s1") == "第一版" }

        // 2. 二次修改文字：已有 img-1 省略 data
        draft.input.setTextAndPlaceCursorAtEnd("改了字")
        drafts.save(draft)
        bridge.flush()
        awaitMain(5_000L) { drafts.preview("s1") == "改了字" }

        // 3. 增量新增 img-2：省略 img-1 的 data，仅传 img-2 的 data
        draft.attachments += img2
        draft.input.setTextAndPlaceCursorAtEnd("加第二张")
        drafts.save(draft)
        bridge.flush()
        awaitMain(5_000L) { drafts.preview("s1") == "加第二张" }

        // 4. 新增 img-3 但本次保存失败：绝不把 img-3 误记入已落盘集合
        draft.attachments += img3
        draft.input.setTextAndPlaceCursorAtEnd("加第三张")
        drafts.save(draft)
        bridge.flush()

        // 5. 再次保存（不改文字也因上次未成功而重发）：img-1/img-2 省略 data，img-3 必须重带 data
        drafts.save(draft)
        bridge.flush()
        awaitMain(5_000L) { drafts.preview("s1") == "加第三张" }

        // 6. rekey 到 s2 后保存：三张图仍都在已落盘集合里，全部省略 data
        draft.input.setTextAndPlaceCursorAtEnd("改号后")
        drafts.rekey(conv, "s1", "s2")
        bridge.flush()
        awaitMain(5_000L) { drafts.preview("s2") == "改号后" }

        // 7. forget 清掉 s2 后，若再存同名 img-1：集合已同步清空，必须重新带上 data
        drafts.forget(listOf("s2"))
        bridge.flush()
        awaitMain(5_000L) { drafts.preview("s2") == null }
        val conv3 = testConv(hub, sessionId = "s3")
        val draft3 = drafts.of(conv3)
        draft3.attachments += img1
        draft3.input.setTextAndPlaceCursorAtEnd("重新带图")
        drafts.save(draft3)
        bridge.flush()
        awaitMain(5_000L) { drafts.preview("s3") == "重新带图" }

        val calls = logFile.readLines().map(::parseSavedImages)
        assertEquals(7, calls.size)
        assertEquals(mapOf("img-1" to img1.base64), calls[0])
        assertEquals(mapOf("img-1" to null), calls[1])
        assertEquals(mapOf("img-1" to null, "img-2" to img2.base64), calls[2])
        assertEquals(mapOf("img-1" to null, "img-2" to null, "img-3" to img3.base64), calls[3])
        assertEquals(
            "失败后重试必须仍为 img-3 带上 data",
            mapOf("img-1" to null, "img-2" to null, "img-3" to img3.base64),
            calls[4],
        )
        assertEquals(
            "rekey 后已有图全部省略 data",
            mapOf("img-1" to null, "img-2" to null, "img-3" to null),
            calls[5],
        )
        assertEquals("forget 后集合已清，再存需重新带 data", mapOf("img-1" to img1.base64), calls[6])
    }

    @Test
    fun savedPromptsCrudThroughZetaHub() {
        val hub =
            ConversationHub(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridges = false,
                )
                .also(hubs::add)
        val drafts = ComposerDrafts()
        val client = startRealHubClient(hubDir)
        assertTrue(client.start() > 0L)

        val bridge =
            HubBridge(
                    hub = hub,
                    drafts = drafts,
                    tempUploadDir = File(tempDir, "stage-prompts"),
                    clientProvider = { client },
                )
                .also(bridges::add)
        bridge.bindClient(client)

        assertTrue(bridge.loadPrompts().isEmpty())
        val seeded =
            bridge.replacePrompts(listOf(SavedPrompt("prompt-1", "旧指令", "总结本周改动"))).getOrThrow()
        assertEquals(listOf("旧指令" to "总结本周改动"), seeded.map { it.name to it.text })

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
        assertEquals("prompt-1", afterRemove[0].id)
        awaitMain(5) { bridge.observedPrompts.map { it.id } == listOf("prompt-1") }
    }

    @Test
    fun uploadRemoveAndCheckPathsRunThroughZetaHubWithoutKotlinLinuxShell() {
        val (_, host) = newRemoteSetup("r-upload01")
        val sshHome = File(host.home)
        val existingFile = File(sshHome, "notes.txt").apply { writeText("hello remote") }
        val existingDir = File(sshHome, "workspace").apply { mkdirs() }
        val missingPath = File(sshHome, "no-such-file.txt").path

        val hub =
            ConversationHub(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridges = false,
                )
                .also(hubs::add)
        val drafts = ComposerDrafts()
        val client = startRealHubClient(hubDir)
        assertTrue(client.start() > 0L)

        val bridge =
            HubBridge(
                    hub = hub,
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
                    *'"call":"state.delta"'*'"since":0'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":'${'$'}seq',"base_seq":0,"full":true,"cursor":"c-'${'$'}seq'","state":{"seq":'${'$'}seq',"foreground_conv_id":"","conversations":[]}}}' ;;
                    *'"call":"state.delta"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":'${'$'}seq',"base_seq":1,"full":false}}' ;;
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
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridges = false,
                )
                .also(hubs::add)
        val drafts = ComposerDrafts()
        val script = flakyDraftsHub()
        val client =
            ZetaHubClient(
                    ownKey = { key },
                    keyStore = MemorySshKeyStore(),
                    initConfig = { HubInitConfig(dir = hubDir.path, device = "Pixel-Retry") },
                    program = { script },
                )
                .also(clients::add)
        val bridge =
            HubBridge(hub, hub.sessionList, drafts, File(tempDir, "uploads-retry")) { client }
                .also(bridges::add)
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
