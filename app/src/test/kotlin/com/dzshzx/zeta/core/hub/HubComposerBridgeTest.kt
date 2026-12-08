package com.dzshzx.zeta.core.hub

import android.app.Application
import android.graphics.Bitmap
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.ui.graphics.asImageBitmap
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PathKind
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.objectList
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import com.dzshzx.zeta.core.str
import java.io.ByteArrayOutputStream
import java.io.File
import java.util.Base64
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.JsonObject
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
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * 端到端验证 [HubComposerOps] 与真实 `zeta-hub`（`zetaHubHost`）+ 真实 `zeta-helper` + 真实 SSH 服务，及经
 * [InMemoryHubTransport] 确定性验证草稿同步细节：
 * - 草稿同步、切换对话保留草稿、新对话共用草稿、改号（rekey）、删会话经中枢回推清草稿与侧栏预览
 * - `drafts.save` 仅传新增图片 `data`、已保存图片省略 `data`、保存失败不污染集合、`rekey`/`forget` 同步更新集合
 * - 常用指令经 `prompts.*` RPC 增删改排
 * - 附件上传、取消移除与远端路径校验经 `zeta-hub` RPC 执行
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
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
    private val transports = mutableListOf<InMemoryHubTransport>()
    private val bridges = mutableListOf<HubBridge>()
    private val servers = mutableListOf<TestSshServer>()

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
        transports.forEach { runCatching { it.shutdown() } }
        transports.clear()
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

    private fun newConvStore(): ConversationStore =
        ConversationStore(DeviceSettingsStore(Settings.of(app)))

    private fun testConv(
        store: ConversationStore,
        sessionId: String? = null,
        backend: String = "local",
    ): Conversation =
        Conversation(
            store = store,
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
        val store = newConvStore()
        val drafts = ComposerDrafts()
        val client = startRealHubClient(hubDir)
        assertTrue(client.start() > 0L)

        val bridge =
            HubBridge(
                    drafts = drafts,
                    tempUploadDir = File(tempDir, "stage"),
                    clientProvider = { client },
                )
                .also(bridges::add)
        bridge.bindClient(client)
        drafts.attachHubBridge(bridge)
        bridge.flush()

        // 1. 新对话共用草稿
        val newConv1 = testConv(store)
        val newDraft1 = drafts.of(newConv1)
        newDraft1.input.setTextAndPlaceCursorAtEnd("还没发出的新对话草稿")
        drafts.save(newDraft1)
        bridge.flush()

        val newConv2 = testConv(store)
        assertEquals("还没发出的新对话草稿", drafts.of(newConv2).input.text.toString())

        // 2. 切到已有会话并保存带图草稿，再修改文字后重新拉起草稿簿确认图片仍可读
        val convA = testConv(store, sessionId = "s-comp-a")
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
            bridge.composer.readDraftImage(imgA.id)?.toList(),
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

        val client = startRealHubClient(hubDir)
        assertTrue(client.start() > 0L)

        lateinit var bridge: HubBridge
        val deviceSettings = DeviceSettingsStore(Settings.of(app), bridgeProvider = { bridge })
        val sessionList = SessionList(deviceSettings)
        val drafts = ComposerDrafts()
        val store = ConversationStore(deviceSettings, bridgeProvider = { bridge })
        bridge =
            HubBridge(
                    deviceSettings = deviceSettings,
                    sessionList = sessionList,
                    drafts = drafts,
                    tempUploadDir = File(tempDir, "stage-del"),
                ) {
                    client
                }
                .also(bridges::add)
        bridge.bindClient(client)
        sessionList.attachHubBridge(bridge)
        drafts.attachHubBridge(bridge)
        bridge.flush()

        sessionList.refresh()
        awaitMain(15_000L) { sessionList.sessions.map { it.id }.toSet() == setOf(sGone, sKept) }

        val convGone = testConv(store, sessionId = sGone, backend = host.id)
        val draftGone = drafts.of(convGone)
        val imgGone = sampleAttachment("img-del-1", 0xFFCC4422.toInt())
        draftGone.attachments += imgGone
        draftGone.input.setTextAndPlaceCursorAtEnd("待删会话里的草稿")
        drafts.save(draftGone)

        val convKept = testConv(store, sessionId = sKept, backend = host.id)
        val draftKept = drafts.of(convKept)
        draftKept.input.setTextAndPlaceCursorAtEnd("保留会话里的草稿")
        drafts.save(draftKept)
        bridge.flush()
        awaitMain(5_000L) {
            drafts.preview(sGone) == "待删会话里的草稿" && drafts.preview(sKept) == "保留会话里的草稿"
        }
        assertTrue(File(File(hubDir, "drafts"), imgGone.id).isFile)

        // 通过 SessionList.delete 删除会话（不再在 Kotlin 调 drafts.forget，完全交由中枢 gone 回调清理并回推）
        val goneSummary = sessionList.sessions.first { it.id == sGone }
        sessionList.delete(listOf(goneSummary))
        bridge.flush()

        awaitMain(15_000L) {
            drafts.preview(sGone) == null && !File(File(hubDir, "drafts"), imgGone.id).exists()
        }
        assertEquals("保留会话里的草稿", drafts.preview(sKept))
        // live 映射已清干净：重新打开该会话号返回空草稿，且旧 draft 引用再次 save 不会写回中枢
        assertTrue(
            drafts.of(testConv(store, sessionId = sGone, backend = host.id)).input.text.isEmpty(),
        )
        drafts.save(draftGone)
        bridge.flush()
        val afterReply = HubComposerDecoder.decodeDraftsReply(client.call("drafts.list").jsonObject)
        assertEquals(listOf(sKept), afterReply.records.map { it.key })
    }

    private fun parseSavedImages(params: JsonObject): Map<String, String?> =
        params.objectList("images").associate { item ->
            (item.str("id") ?: error("missing id")) to item.str("data")
        }

    private fun scriptedDraftSaveReply(attempt: Int): JsonObject =
        when (attempt) {
            1 ->
                ZetaHubProtocol.parseObject(
                    """{"drafts":[{"key":"s1","text":"第一版","selection":[3,3],"images":[{"id":"img-1","type":"image/jpeg","bytes":10}],"files":[],"at":1}],"previews":{"s1":"第一版"}}""",
                )
            2 ->
                ZetaHubProtocol.parseObject(
                    """{"drafts":[{"key":"s1","text":"改了字","selection":[3,3],"images":[{"id":"img-1","type":"image/jpeg","bytes":10}],"files":[],"at":2}],"previews":{"s1":"改了字"}}""",
                )
            3 ->
                ZetaHubProtocol.parseObject(
                    """{"drafts":[{"key":"s1","text":"加第二张","selection":[4,4],"images":[{"id":"img-1","type":"image/jpeg","bytes":10},{"id":"img-2","type":"image/jpeg","bytes":10}],"files":[],"at":3}],"previews":{"s1":"加第二张"}}""",
                )
            4 -> throw HubException("simulated disk full")
            5 ->
                ZetaHubProtocol.parseObject(
                    """{"drafts":[{"key":"s1","text":"加第三张","selection":[4,4],"images":[{"id":"img-1","type":"image/jpeg","bytes":10},{"id":"img-2","type":"image/jpeg","bytes":10},{"id":"img-3","type":"image/jpeg","bytes":10}],"files":[],"at":5}],"previews":{"s1":"加第三张"}}""",
                )
            6 ->
                ZetaHubProtocol.parseObject(
                    """{"drafts":[{"key":"s2","text":"改号后","selection":[3,3],"images":[{"id":"img-1","type":"image/jpeg","bytes":10},{"id":"img-2","type":"image/jpeg","bytes":10},{"id":"img-3","type":"image/jpeg","bytes":10}],"files":[],"at":6}],"previews":{"s2":"改号后"}}""",
                )
            else ->
                ZetaHubProtocol.parseObject(
                    """{"drafts":[{"key":"s3","text":"重新带图","selection":[4,4],"images":[{"id":"img-1","type":"image/jpeg","bytes":10}],"files":[],"at":7}],"previews":{"s3":"重新带图"}}""",
                )
        }

    @Test
    fun saveDraftOmitsPersistedImageDataAndHandlesFailureRekeyForget() {
        val saves = AtomicInteger(0)
        val transport =
            InMemoryHubTransport()
                .apply {
                    onCall("drafts.list") {
                        ZetaHubProtocol.parseObject("""{"drafts":[],"previews":{}}""")
                    }
                    onCall("drafts.save") { scriptedDraftSaveReply(saves.incrementAndGet()) }
                    onCall("drafts.rekey") {
                        ZetaHubProtocol.parseObject(
                            """{"drafts":[{"key":"s2","text":"加第三张","selection":[4,4],"images":[{"id":"img-1","type":"image/jpeg","bytes":10},{"id":"img-2","type":"image/jpeg","bytes":10},{"id":"img-3","type":"image/jpeg","bytes":10}],"files":[],"at":5}],"previews":{"s2":"加第三张"}}""",
                        )
                    }
                    onCall("drafts.forget") {
                        ZetaHubProtocol.parseObject("""{"drafts":[],"previews":{}}""")
                    }
                }
                .also(transports::add)
        val store = newConvStore()
        val drafts = ComposerDrafts()
        val bridge =
            HubBridge(drafts = drafts, tempUploadDir = File(tempDir, "uploads-img")) { transport }
                .also(bridges::add)
        drafts.attachHubBridge(bridge)
        bridge.flush()

        val conv = testConv(store, sessionId = "s1")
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

        // 4. 新增 img-3 但本次保存失败：绝不把 img-3 误记入已保存集合
        draft.attachments += img3
        draft.input.setTextAndPlaceCursorAtEnd("加第三张")
        drafts.save(draft)
        bridge.flush()

        // 5. 再次保存（不改文字也因上次未成功而重发）：img-1/img-2 省略 data，img-3 必须重带 data
        drafts.save(draft)
        bridge.flush()
        awaitMain(5_000L) { drafts.preview("s1") == "加第三张" }

        // 6. rekey 到 s2 后保存：三张图仍都在已保存集合里，全部省略 data
        draft.input.setTextAndPlaceCursorAtEnd("改号后")
        drafts.rekey(conv, "s1", "s2")
        bridge.flush()
        awaitMain(5_000L) { drafts.preview("s2") == "改号后" }

        // 7. forget 清掉 s2 后，若再存同名 img-1：集合已同步清空，必须重新带上 data
        drafts.forget(listOf("s2"))
        bridge.flush()
        awaitMain(5_000L) { drafts.preview("s2") == null }
        val conv3 = testConv(store, sessionId = "s3")
        val draft3 = drafts.of(conv3)
        draft3.attachments += img1
        draft3.input.setTextAndPlaceCursorAtEnd("重新带图")
        drafts.save(draft3)
        bridge.flush()
        awaitMain(5_000L) { drafts.preview("s3") == "重新带图" }

        val calls = transport.calls("drafts.save").map { parseSavedImages(it.params) }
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
        val drafts = ComposerDrafts()
        val client = startRealHubClient(hubDir)
        assertTrue(client.start() > 0L)

        val bridge =
            HubBridge(
                    drafts = drafts,
                    tempUploadDir = File(tempDir, "stage-prompts"),
                    clientProvider = { client },
                )
                .also(bridges::add)
        bridge.bindClient(client)

        assertTrue(bridge.composer.loadPrompts().isEmpty())
        val seeded =
            bridge.composer
                .replacePrompts(listOf(SavedPrompt("prompt-1", "旧指令", "总结本周改动")))
                .getOrThrow()
        assertEquals(listOf("旧指令" to "总结本周改动"), seeded.map { it.name to it.text })

        // 新增、修改、排序、删除均走 prompts.* RPC
        val afterAdd = bridge.composer.addPrompt("巡检", "检查服务健康状态").getOrThrow()
        assertEquals(2, afterAdd.size)
        assertEquals("巡检", afterAdd[0].name)

        val addedId = afterAdd[0].id
        val afterEdit = bridge.composer.updatePrompt(addedId, "深度巡检", "检查服务与磁盘状态").getOrThrow()
        assertEquals("深度巡检", afterEdit.first { it.id == addedId }.name)

        val afterMove = bridge.composer.movePrompt(addedId, +1)
        assertEquals(addedId, afterMove[1].id)

        val afterRemove = bridge.composer.removePrompt(addedId)
        assertEquals(1, afterRemove.size)
        assertEquals("prompt-1", afterRemove[0].id)
        awaitMain(5) { bridge.composer.observedPrompts.map { it.id } == listOf("prompt-1") }
    }

    @Test
    fun uploadRemoveAndCheckPathsRunThroughZetaHubWithoutKotlinLinuxShell() {
        val (_, host) = newRemoteSetup("r-upload01")
        val sshHome = File(host.home)
        val existingFile = File(sshHome, "notes.txt").apply { writeText("hello remote") }
        val existingDir = File(sshHome, "workspace").apply { mkdirs() }
        val missingPath = File(sshHome, "no-such-file.txt").path

        val drafts = ComposerDrafts()
        val client = startRealHubClient(hubDir)
        assertTrue(client.start() > 0L)

        val bridge =
            HubBridge(
                    drafts = drafts,
                    tempUploadDir = File(tempDir, "stage-upload"),
                    clientProvider = { client },
                )
                .also(bridges::add)
        bridge.bindClient(client)

        // 1. 路径校验走 composer.check_paths RPC
        val kinds =
            bridge.composer.checkPaths(
                host.id,
                listOf(existingFile.path, existingDir.path, missingPath),
            )
        assertEquals(listOf(PathKind.File, PathKind.Folder, PathKind.Missing), kinds)

        // 2. 流式文件上传走 composer.upload RPC
        val payload = "来自 Android 输入栏的附件内容".toByteArray(Charsets.UTF_8)
        val copied =
            bridge.composer.uploadFile(host.id, "report.txt", 1024L * 1024L) {
                payload.inputStream()
            }
        assertFalse(copied.tooLarge)
        val remotePath = checkNotNull(copied.path) { "经 zeta-hub 上传应返回远端路径" }
        assertTrue("远端上传的文件应真实存在", File(remotePath).isFile)
        assertTrue("远端文件内容必须一致", File(remotePath).readBytes().contentEquals(payload))

        // 3. 超限文件直接拦截返回 tooLarge
        val tooBig =
            bridge.composer.uploadFile(host.id, "big.bin", 4L) { ByteArray(10).inputStream() }
        assertTrue(tooBig.tooLarge)
        assertNull(tooBig.path)

        // 4. 移除已上传附件走 composer.remove_upload RPC
        bridge.composer.removeUpload(host.id, remotePath)
        assertFalse("移除后远端文件应被删掉", File(remotePath).exists())

        // 5. 字节附件上传走 composer.upload RPC
        val bytesPath =
            bridge.composer.uploadBytes(host.id, "note.md", "# 摘要".toByteArray(Charsets.UTF_8))
        assertNotNull(bytesPath)
        assertEquals("# 摘要", File(bytesPath!!).readText(Charsets.UTF_8))
    }

    /** 开头读草稿簿没成（挂上桥、子进程起来时读的都没成）：之后中枢一有变化就再读，直到读成，不是这次运行里再也不同步。 */
    @Test
    fun draftsSyncRetriesAfterFirstListFails() {
        val listCalls = AtomicInteger(0)
        val transport =
            InMemoryHubTransport()
                .apply {
                    onCall("drafts.list") {
                        if (listCalls.incrementAndGet() <= 2) {
                            throw HubException("busy")
                        }
                        ZetaHubProtocol.parseObject("""{"drafts":[],"previews":{"s1":"留着的草稿"}}""")
                    }
                }
                .also(transports::add)
        val drafts = ComposerDrafts()
        val bridge =
            HubBridge(drafts = drafts, tempUploadDir = File(tempDir, "uploads-retry")) { transport }
                .also(bridges::add)
        bridge.bindClient(transport)
        val failures = { DiagLog.entries().count { it.message.contains("zeta-hub 草稿操作失败") } }
        val before = failures()
        drafts.attachHubBridge(bridge)
        awaitMain(10_000L) { failures() > before }
        assertNull(drafts.preview("s1"))

        // 前两次读都答出错：第一次变化时再读仍没成，第二次变化时读成
        transport.pushDelta(StateDeltaWire(seq = transport.nextSeq(), baseSeq = 1L, full = false))
        awaitMain(10_000L) { failures() >= before + 2 }
        transport.pushDelta(StateDeltaWire(seq = transport.nextSeq(), baseSeq = 2L, full = false))
        awaitMain(10_000L) { drafts.preview("s1") == "留着的草稿" }
    }

    /** 斜杠命令词法、UTF-16 代理对光标补全、排序与设置命令判定均由真实 `zeta-hub` 完成。 */
    @Test
    fun slashSuggestCompleteAndSettingsCommandThroughZetaHub() {
        val client = startRealHubClient(hubDir)
        assertTrue(client.start() > 0L)
        val bridge =
            HubBridge(
                    tempUploadDir = File(tempDir, "stage-slash"),
                    clientProvider = { client },
                )
                .also(bridges::add)
        bridge.bindClient(client)

        val cmds =
            listOf(
                SlashCommand("recompact", "包含匹配", ""),
                SlashCommand("compact", "前缀匹配", "<说明>"),
                SlashCommand("grill-me", "技能", "", kind = "skill"),
            )
        // 前缀匹配优先于包含匹配，Claude 下追加 /config
        val suggested =
            bridge.composer.suggestSlash(
                convId = null,
                text = "😀 /co",
                caretUtf16 = 6,
                allowSettings = true,
                harness = Harnesses.CLAUDE,
                fallbackCommands = cmds,
            )
        assertTrue(suggested.typing)
        assertEquals('/', suggested.trigger)
        assertEquals(listOf("compact", "config", "recompact"), suggested.commands.map { it.name })

        // 越界 UTF-16 光标不提示
        val oob =
            bridge.composer.suggestSlash(
                convId = null,
                text = "/c",
                caretUtf16 = 3,
                allowSettings = true,
                harness = Harnesses.CLAUDE,
                fallbackCommands = cmds,
            )
        assertFalse(oob.typing)
        assertTrue(oob.commands.isEmpty())

        // 含 emoji 代理对的 UTF-16 光标补全
        val done =
            bridge.composer.completeSlash(
                convId = null,
                text = "😀 /co",
                caretUtf16 = 6,
                name = "compact",
                harness = Harnesses.CLAUDE,
            )
        assertEquals(HubComposerOps.SlashCompleted("😀 /compact ", 12), done)

        // Codex 下 $ 仅提示 skill 且不拦截 /permissions
        val dollar =
            bridge.composer.suggestSlash(
                convId = null,
                text = "\$gr",
                caretUtf16 = 3,
                allowSettings = true,
                harness = Harnesses.CODEX,
                fallbackCommands = cmds,
            )
        assertTrue(dollar.typing)
        assertEquals('$', dollar.trigger)
        assertEquals(listOf("grill-me"), dollar.commands.map { it.name })

        assertEquals(
            "permissions",
            bridge.composer.resolveSettingsCommand(null, "/permissions", false, Harnesses.CLAUDE),
        )
        assertEquals(
            "",
            bridge.composer.resolveSettingsCommand(null, "/permissions", false, Harnesses.CODEX),
        )
        assertEquals(
            "",
            bridge.composer.resolveSettingsCommand(null, "/config", true, Harnesses.CLAUDE),
        )
        assertEquals(
            "config",
            bridge.composer.resolveSettingsCommand(null, " /config ", false, Harnesses.CODEX),
        )
    }
}
