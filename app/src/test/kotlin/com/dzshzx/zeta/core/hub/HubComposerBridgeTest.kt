package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.ImageBitmapConfig
import androidx.compose.ui.graphics.colorspace.ColorSpace
import androidx.compose.ui.graphics.colorspace.ColorSpaces
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.ssh.SshKey
import java.io.File
import java.util.Base64
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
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

    @After
    fun tearDown() {
        bridges.forEach { runCatching { it.close() } }
        bridges.clear()
        clients.forEach { runCatching { it.shutdown() } }
        clients.clear()
    }

    private fun startRealHubClient(dir: File): ZetaHubClient =
        realHubClient(key, assetsDir, dir, "Pixel-Composer", realHelperAssets()).also(clients::add)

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
}
