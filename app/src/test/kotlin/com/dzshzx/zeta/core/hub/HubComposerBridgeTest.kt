package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.ImageBitmapConfig
import androidx.compose.ui.graphics.colorspace.ColorSpace
import androidx.compose.ui.graphics.colorspace.ColorSpaces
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
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import java.io.File
import java.util.Base64
import kotlinx.serialization.json.jsonObject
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
class HubComposerBridgeTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-composer-bridge")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val tempDir: File
        get() = tempDirRule.file

    private val hubDir: File by lazy { File(tempDir, "hub").apply { mkdirs() } }
    private val assetsDir: File by lazy { fakeHubAssets(tempDir, "composer-bridge-test") }
    private val key: SshKey by lazy { SshKey.generate("zeta-composer-bridge-test") }
    private val clients = mutableListOf<ZetaHubClient>()
    private val bridges = mutableListOf<HubBridge>()
    private val servers = mutableListOf<TestSshServer>()

    @After
    fun tearDown() {
        bridges.forEach { runCatching { it.close() } }
        bridges.clear()
        clients.forEach { runCatching { it.shutdown() } }
        clients.clear()
        servers.forEach { runCatching { it.close() } }
        servers.clear()
    }

    private fun startRealHubClient(dir: File): ZetaHubClient =
        realHubClient(key, assetsDir, dir, "Pixel-Composer", realHelperAssets()).also(clients::add)

    private fun newRemoteSetup(hostId: String = "r-comp0001"): Pair<TestSshServer, RemoteHost> {
        val sshHome = File(tempDir, "ssh-home-$hostId").apply { mkdirs() }
        val ssh = TestSshServer(key, sshHome).also(servers::add)
        val target = "zeta-test@127.0.0.1:${ssh.target.port}"
        val host =
            RemoteHost(
                id = hostId,
                customName = "草稿测试主机",
                target = target,
                home = sshHome.path,
                defaultCwd = sshHome.path,
                hostKey = ssh.hostKey,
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
        val dir = File(home, ".codex/sessions/2026/12/05").apply { mkdirs() }
        val lines =
            listOf(
                """{"ordinal":1,"timestamp":"2026-11-29T01:00:00.000Z","type":"session_meta","payload":{"id":"$id","session_id":"$id","cwd":"/home/drafts","timestamp":"2026-11-29T01:00:00.000Z","cli_version":"0.174.0"}}""",
                """{"ordinal":2,"timestamp":"2026-11-29T01:00:01.000Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"$title"}]}}""",
                """{"ordinal":3,"timestamp":"2026-11-29T02:00:00.000Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"好的"}]}}""",
            )
        File(dir, "rollout-2026-11-29T01-00-00-$id.jsonl")
            .writeText(lines.joinToString("\n") + "\n")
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

    private fun stubImageBitmap(): ImageBitmap =
        object : ImageBitmap {
            override val width: Int = 16
            override val height: Int = 16
            override val config: ImageBitmapConfig = ImageBitmapConfig.Argb8888
            override val colorSpace: ColorSpace = ColorSpaces.Srgb
            override val hasAlpha: Boolean = false

            override fun readPixels(
                buffer: IntArray,
                startX: Int,
                startY: Int,
                width: Int,
                height: Int,
                bufferOffset: Int,
                stride: Int,
            ) = Unit

            override fun prepareToDraw() = Unit
        }

    private fun sampleAttachment(id: String, color: Int): Attachment {
        val bytes = "draft-image-$id-${color.toUInt().toString(16)}".toByteArray(Charsets.UTF_8)
        return Attachment(
            id = id,
            preview = stubImageBitmap(),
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

        val newConv1 = testConv(store)
        val newDraft1 = drafts.of(newConv1)
        newDraft1.input.setTextAndPlaceCursorAtEnd("还没发出的新对话草稿")
        drafts.save(newDraft1)
        bridge.flush()

        val newConv2 = testConv(store)
        assertEquals("还没发出的新对话草稿", drafts.of(newConv2).input.text.toString())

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

        awaitMain(5_000L) { drafts.preview("s-comp-a") == "会话 A 修改后的文字" }
        assertEquals("会话 A 修改后的文字\n第二行", drafts.of(convA).input.text.toString())
        assertTrue("应落盘到 hubDir/zeta_drafts.json", File(hubDir, "zeta_drafts.json").isFile)
        assertTrue("草稿图片应落盘到 hubDir/drafts/", File(File(hubDir, "drafts"), imgA.id).isFile)
        assertEquals(
            Base64.getDecoder().decode(imgA.base64).toList(),
            bridge.composer.readDraftImage(imgA.id)?.toList(),
        )

        drafts.rekey(convA, "s-comp-a", "s-comp-b")
        bridge.flush()
        awaitMain(5_000L) {
            drafts.preview("s-comp-a") == null && drafts.preview("s-comp-b") == "会话 A 修改后的文字"
        }
        assertTrue("rekey 后磁盘图片应保留", File(File(hubDir, "drafts"), imgA.id).isFile)

        drafts.forget(listOf("s-comp-b"))
        bridge.flush()
        awaitMain(5_000L) { drafts.preview("s-comp-b") == null }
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

        val goneSummary = sessionList.sessions.first { it.id == sGone }
        sessionList.delete(listOf(goneSummary))
        bridge.flush()

        awaitMain(15_000L) {
            drafts.preview(sGone) == null && !File(File(hubDir, "drafts"), imgGone.id).exists()
        }
        assertEquals("保留会话里的草稿", drafts.preview(sKept))
        assertTrue(
            drafts.of(testConv(store, sessionId = sGone, backend = host.id)).input.text.isEmpty(),
        )
        drafts.save(draftGone)
        bridge.flush()
        val afterReply = HubComposerDecoder.decodeDraftsReply(client.call("drafts.list").jsonObject)
        assertEquals(listOf(sKept), afterReply.records.map { it.key })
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
        awaitMain(5_000L) { bridge.composer.observedPrompts.map { it.id } == listOf("prompt-1") }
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

        val kinds =
            bridge.composer.checkPaths(
                host.id,
                listOf(existingFile.path, existingDir.path, missingPath),
            )
        assertEquals(listOf(PathKind.File, PathKind.Folder, PathKind.Missing), kinds)

        val payload = "来自 Android 输入栏的附件内容".toByteArray(Charsets.UTF_8)
        val copied =
            bridge.composer.uploadFile(host.id, "report.txt", 1024L * 1024L) {
                payload.inputStream()
            }
        assertFalse(copied.tooLarge)
        val remotePath = checkNotNull(copied.path) { "经 zeta-hub 上传应返回远端路径" }
        assertTrue("远端上传的文件应真实存在", File(remotePath).isFile)
        assertTrue("远端文件内容必须一致", File(remotePath).readBytes().contentEquals(payload))

        val tooBig =
            bridge.composer.uploadFile(host.id, "big.bin", 4L) { ByteArray(10).inputStream() }
        assertTrue(tooBig.tooLarge)
        assertNull(tooBig.path)

        bridge.composer.removeUpload(host.id, remotePath)
        assertFalse("移除后远端文件应被删掉", File(remotePath).exists())

        val bytesPath =
            bridge.composer.uploadBytes(host.id, "note.md", "# 摘要".toByteArray(Charsets.UTF_8))
        assertNotNull(bytesPath)
        assertEquals("# 摘要", File(bytesPath!!).readText(Charsets.UTF_8))

        val stagedVideo =
            File(tempDir, "screen-20261217-120000.mp4").apply {
                writeBytes("fake-mp4-content".toByteArray(Charsets.UTF_8))
            }
        val stagedResult =
            bridge.composer.uploadStagedFile(host.id, stagedVideo, limit = 1024L * 1024L)
        assertTrue(stagedResult is HubComposerOps.StagedUploadResult.Uploaded)
        val uploadedVideoPath = (stagedResult as HubComposerOps.StagedUploadResult.Uploaded).path
        assertTrue("直接上传的暂存文件应送达远端", File(uploadedVideoPath).isFile)
        assertEquals(
            "fake-mp4-content",
            File(uploadedVideoPath).readText(Charsets.UTF_8),
        )
        assertTrue("uploadStagedFile 本身不代删调用方暂存文件", stagedVideo.isFile)

        assertEquals(
            HubComposerOps.StagedUploadResult.TooLarge,
            bridge.composer.uploadStagedFile(host.id, stagedVideo, limit = 4L),
        )
        assertTrue(
            bridge.composer.uploadStagedFile(host.id, File(tempDir, "missing.mp4"))
                is HubComposerOps.StagedUploadResult.Failed,
        )
    }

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
        val suggested =
            bridge.composer.suggestSlash(
                convId = null,
                text = "😀 /co",
                caretUtf16 = 6,
                allowSettings = true,
                harness = Harnesses.AGY,
                fallbackCommands = cmds,
            )
        assertTrue(suggested.typing)
        assertEquals('/', suggested.trigger)
        assertEquals(listOf("compact", "config", "recompact"), suggested.commands.map { it.name })

        val oob =
            bridge.composer.suggestSlash(
                convId = null,
                text = "/c",
                caretUtf16 = 3,
                allowSettings = true,
                harness = Harnesses.AGY,
                fallbackCommands = cmds,
            )
        assertFalse(oob.typing)
        assertTrue(oob.commands.isEmpty())

        val done =
            bridge.composer.completeSlash(
                convId = null,
                text = "😀 /co",
                caretUtf16 = 6,
                name = "compact",
                harness = Harnesses.AGY,
            )
        assertEquals(HubComposerOps.SlashCompleted("😀 /compact ", 12), done)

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
            bridge.composer.resolveSettingsCommand(null, "/permissions", false, Harnesses.AGY),
        )
        assertEquals(
            "",
            bridge.composer.resolveSettingsCommand(null, "/permissions", false, Harnesses.CODEX),
        )
        assertEquals(
            "",
            bridge.composer.resolveSettingsCommand(null, "/config", true, Harnesses.AGY),
        )
        assertEquals(
            "config",
            bridge.composer.resolveSettingsCommand(null, " /config ", false, Harnesses.CODEX),
        )
    }
}
