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
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.objectList
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.str
import java.io.File
import java.util.Base64
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.JsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 经 [InMemoryHubTransport] 确定性验证 [HubComposerOps] 的草稿同步细节（不启用 `@GraphicsMode(NATIVE)`）：
 * - `drafts.save` 仅传新增图片 `data`、已保存图片省略 `data`、保存失败不污染集合、`rekey`/`forget` 同步更新集合
 * - 初始读取失败后在中枢后续状态变化时重试同步
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubComposerInMemoryBridgeTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-composer-mem-bridge")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val tempDir: File
        get() = tempDirRule.file

    private val transports = mutableListOf<InMemoryHubTransport>()
    private val bridges = mutableListOf<HubBridge>()

    @After
    fun tearDown() {
        bridges.forEach { runCatching { it.close() } }
        bridges.clear()
        transports.forEach { runCatching { it.shutdown() } }
        transports.clear()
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
            override val width: Int = 1
            override val height: Int = 1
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

    private fun sampleAttachment(id: String): Attachment =
        Attachment(
            id = id,
            preview = stubImageBitmap(),
            mediaType = "image/jpeg",
            base64 = Base64.getEncoder().encodeToString(id.toByteArray(Charsets.UTF_8)),
        )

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
        val img1 = sampleAttachment("img-1")
        val img2 = sampleAttachment("img-2")
        val img3 = sampleAttachment("img-3")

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
}
