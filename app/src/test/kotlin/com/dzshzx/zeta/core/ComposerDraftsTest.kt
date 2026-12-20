package com.dzshzx.zeta.core

import android.app.Application
import android.graphics.Bitmap
import android.os.Looper
import android.util.Base64
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.text.TextRange
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.ComposerCheckPathsParamsWire
import com.dzshzx.zeta.core.hub.wire.ComposerCheckPathsReplyWire
import com.dzshzx.zeta.core.hub.wire.DraftFileWire
import com.dzshzx.zeta.core.hub.wire.DraftForgetParamsWire
import com.dzshzx.zeta.core.hub.wire.DraftImageReplyWire
import com.dzshzx.zeta.core.hub.wire.DraftImageWire
import com.dzshzx.zeta.core.hub.wire.DraftRecordWire
import com.dzshzx.zeta.core.hub.wire.DraftRekeyParamsWire
import com.dzshzx.zeta.core.hub.wire.DraftSaveParamsWire
import com.dzshzx.zeta.core.hub.wire.DraftsReplyWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.OptionalField
import com.dzshzx.zeta.core.hub.wire.SideWire
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.ui.Fixtures
import java.io.ByteArrayOutputStream
import java.util.UUID
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [37])
class ComposerDraftsTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val cwd = Fixtures.workstation.defaultCwd

    private class DraftBackend {
        private val lock = Any()
        private val records = LinkedHashMap<String, DraftRecordWire>()
        val images = LinkedHashMap<String, ByteArray>()

        @Volatile var failNextSaveAfterApply: Boolean = false

        fun stored(): List<DraftRecordWire> = synchronized(lock) { records.values.toList() }

        fun install(transport: InMemoryHubTransport) {
            transport.onCall("drafts.list") { replyJson() }
            transport.onCall("drafts.save") { params -> handleSave(params) }
            transport.onCall("drafts.rekey") { params -> handleRekey(params) }
            transport.onCall("drafts.forget") { params -> handleForget(params) }
            transport.onCall("drafts.image") { params -> handleImage(params) }
            transport.onCall("composer.check_paths") { params -> handleCheckPaths(params) }
        }

        fun forget(keys: Collection<String>) =
            synchronized(lock) {
                keys.forEach(records::remove)
                pruneOrphanImages()
            }

        private fun handleSave(params: JsonObject): JsonObject {
            val req = HubWireJson.decode(DraftSaveParamsWire.serializer(), params, "drafts.save")
            synchronized(lock) {
                val empty = req.text.isBlank() && req.images.isEmpty() && req.files.isEmpty()
                if (empty) {
                    records.remove(req.key)
                } else {
                    saveImages(req)
                    records[req.key] = toRecordWire(req)
                }
                pruneOrphanImages()
            }
            if (failNextSaveAfterApply) {
                failNextSaveAfterApply = false
                throw HubException("simulated timeout")
            }
            return replyJson()
        }

        private fun saveImages(req: DraftSaveParamsWire) {
            for (img in req.images) {
                val data = img.data?.takeIf { it.isNotEmpty() } ?: continue
                images[img.id] = HubWireJson.decodeBase64(data)
            }
        }

        private fun toRecordWire(req: DraftSaveParamsWire) =
            DraftRecordWire(
                key = req.key,
                text = req.text,
                selection = req.selection,
                images = req.images.map { DraftImageWire(it.id, it.type, it.bytes) },
                files = req.files.map { DraftFileWire(it.entry, it.label) },
                at = req.at ?: System.currentTimeMillis(),
            )

        private fun handleRekey(params: JsonObject): JsonObject {
            val req = HubWireJson.decode(DraftRekeyParamsWire.serializer(), params, "drafts.rekey")
            synchronized(lock) {
                val moved = records.remove(req.from)
                if (moved != null) records[req.to] = moved.copy(key = req.to)
            }
            return replyJson()
        }

        private fun handleForget(params: JsonObject): JsonObject {
            val req =
                HubWireJson.decode(DraftForgetParamsWire.serializer(), params, "drafts.forget")
            forget(req.keys)
            return replyJson()
        }

        private fun handleImage(params: JsonObject): JsonObject {
            val id = params.str("id").orEmpty()
            val bytes = synchronized(lock) { images[id] }
            val encoded = bytes?.let(HubWireJson::encodeBase64).orEmpty()
            return HubWireJson.encodeObject(
                DraftImageReplyWire.serializer(),
                DraftImageReplyWire(encoded),
            )
        }

        private fun handleCheckPaths(params: JsonObject): JsonObject {
            val req =
                HubWireJson.decode(
                    ComposerCheckPathsParamsWire.serializer(),
                    params,
                    "composer.check_paths",
                )
            return HubWireJson.encodeObject(
                ComposerCheckPathsReplyWire.serializer(),
                ComposerCheckPathsReplyWire(List(req.paths.size) { "unknown" }),
            )
        }

        private fun pruneOrphanImages() {
            val referenced =
                records.values.flatMapTo(HashSet()) { r -> r.images.orEmpty().map { it.id } }
            images.keys.retainAll(referenced)
        }

        private fun previewOf(record: DraftRecordWire): String {
            val line = record.text.lineSequence().map { it.trim() }.firstOrNull { it.isNotEmpty() }
            if (line != null) return line
            val imgs = record.images.orEmpty().size
            if (imgs > 0) return "$imgs 张图片"
            return record.files.orEmpty().firstOrNull()?.label.orEmpty()
        }

        private fun replyJson(): JsonObject =
            synchronized(lock) {
                val previews = LinkedHashMap<String, String>()
                for (record in records.values) {
                    if (record.key == ComposerDrafts.NEW) continue
                    val line = previewOf(record)
                    if (line.isNotEmpty()) previews[record.key] = line
                }
                HubWireJson.encodeObject(
                    DraftsReplyWire.serializer(),
                    DraftsReplyWire(drafts = records.values.toList(), previews = previews),
                )
            }
    }

    private class Harness(
        val drafts: ComposerDrafts,
        val conversations: ConversationStore,
        val sessionList: SessionList,
        val bridge: HubBridge,
        val transport: InMemoryHubTransport,
        val backend: DraftBackend,
    ) : AutoCloseable {
        fun session(id: String, cwd: String) = Conversation(conversations, cwd, id, "会话 $id")

        fun flush() {
            bridge.flush()
            shadowOf(Looper.getMainLooper()).idle()
        }

        override fun close() {
            bridge.close()
            transport.shutdown()
        }
    }

    private fun harness(
        backend: DraftBackend = DraftBackend(),
        attachBridge: Boolean = true,
        configureTransport: (InMemoryHubTransport) -> Unit = {},
    ): Harness {
        val settings = Settings.of(app)
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        backend.install(transport)
        configureTransport(transport)
        val drafts = ComposerDrafts()
        lateinit var bridge: HubBridge
        val deviceSettings =
            DeviceSettingsStore(
                settings = settings,
                bridgeProvider = { bridge },
            )
        lateinit var conversations: ConversationStore
        val sessionList =
            SessionList(
                deviceSettings = deviceSettings,
                currentSessionId = { conversations.current.sessionId },
                onStartNew = { conversations.startNew() },
                onCloseSessions = { conversations.closeSessions(it) },
            )
        conversations =
            ConversationStore(
                deviceSettings = deviceSettings,
                bridgeProvider = { if (attachBridge) bridge else null },
                sessionListProvider = { sessionList },
                draftsProvider = { drafts },
            )
        bridge =
            HubBridge(
                deviceSettings = deviceSettings,
                conversations = conversations,
                sessionList = sessionList,
                drafts = drafts,
            ) {
                transport
            }
        bridge.bindClient(transport)
        deviceSettings.useHost(Fixtures.workstation)
        if (attachBridge) {
            sessionList.attachHubBridge(bridge)
            drafts.attachHubBridge(bridge)
        }
        return Harness(drafts, conversations, sessionList, bridge, transport, backend)
    }

    private fun ComposerDraft.type(text: String) = input.setTextAndPlaceCursorAtEnd(text)

    private fun Conversation.receiveSessionId(id: String) = core { it.copy(session = id) }

    @Test
    fun eachConversationKeepsItsOwn() {
        harness().use { h ->
            h.flush()
            val a = h.drafts.of(h.session("s-a", cwd))
            val b = h.drafts.of(h.session("s-b", cwd))
            assertNotSame(a, b)
            a.type("给甲的")
            a.uploads +=
                FileUpload("u1", "报告.pdf").also {
                    it.path = "/home/dzshzx/.cache/zeta/files/ab12/报告.pdf"
                }
            h.drafts.save(a)
            b.type("给乙的")
            h.drafts.save(b)
            h.flush()
            assertSame(a, h.drafts.of(h.session("s-a", cwd)))
            assertEquals("给甲的", h.drafts.of(h.session("s-a", cwd)).input.text.toString())
            assertEquals("给乙的", h.drafts.of(h.session("s-b", cwd)).input.text.toString())
            assertEquals("给甲的", h.drafts.preview("s-a"))
            assertEquals(setOf("s-a", "s-b"), h.backend.stored().map { it.key }.toSet())
        }
    }

    @Test
    fun newConversationsShareOneDraftUntilStarted() {
        harness().use { h ->
            h.flush()
            val fresh = h.drafts.of(h.conversations.current)
            fresh.type("还没想好怎么问")
            h.drafts.save(fresh)
            h.flush()
            h.conversations.park(h.session("s-other", cwd))
            h.conversations.openConversation("s-other")
            assertTrue(h.drafts.of(h.conversations.current).input.text.isEmpty())
            h.conversations.startNew()
            assertSame(fresh, h.drafts.of(h.conversations.current))
            assertEquals(listOf(ComposerDrafts.NEW), h.backend.stored().map { it.key })
            assertNull(h.drafts.preview(ComposerDrafts.NEW))
        }
    }

    @Test
    fun newConversationDraftFollowsItsSessionId() {
        harness().use { h ->
            h.flush()
            val started = h.conversations.current
            val draft = h.drafts.of(started)
            started.coreItems(listOf(UserItem("u1", "第一条")))
            draft.type("接着想问")
            h.drafts.save(draft)
            h.flush()
            assertTrue("还没有会话号的不存盘", h.backend.stored().isEmpty())
            started.receiveSessionId("s-new")
            h.flush()
            assertEquals(listOf("s-new"), h.backend.stored().map { it.key })
            assertEquals("接着想问", h.drafts.preview("s-new"))
            assertSame(draft, h.drafts.of(h.session("s-new", cwd)))
            h.conversations.startNew()
            val next = h.drafts.of(h.conversations.current)
            assertNotSame(draft, next)
            assertTrue(next.input.text.isEmpty())
        }
    }

    @Test
    fun sessionIdBeforeFirstMessageTakesTheNewDraft() {
        harness().use { h ->
            h.flush()
            val conversation = h.conversations.current
            val draft = h.drafts.of(conversation)
            draft.type("/compact")
            h.drafts.save(draft)
            h.flush()
            conversation.receiveSessionId("s-early")
            h.flush()
            assertEquals(listOf("s-early"), h.backend.stored().map { it.key })
            assertSame(draft, h.drafts.of(conversation))
            h.conversations.startNew()
            assertNotSame(draft, h.drafts.of(h.conversations.current))
        }
    }

    @Test
    fun clearOnSessionChangeMovesDraft() {
        harness().use { h ->
            h.flush()
            val conversation = h.session("s-old", cwd)
            val draft = h.drafts.of(conversation)
            draft.type("清空上下文以后接着问")
            h.drafts.save(draft)
            h.flush()
            conversation.receiveSessionId("s-cleared")
            h.flush()
            assertEquals(listOf("s-cleared"), h.backend.stored().map { it.key })
            assertNull(h.drafts.preview("s-old"))
            assertSame(draft, h.drafts.of(h.session("s-cleared", cwd)))
        }
    }

    @Test
    fun imageFilesSendTheirDownscaledCopyWithTheOriginal() {
        val draft = ComposerDraft()
        val shot = jpeg(0xFFFF0000.toInt())
        val copy = jpeg(0xFF0000FF.toInt())
        val pending = jpeg(0xFF00FF00.toInt())
        draft.attachments += shot
        draft.uploads += FileUpload("u1", "a.txt").also { it.path = "/tmp/a.txt" }
        draft.uploads +=
            FileUpload("u2", "IMG_1.jpg").also {
                it.path = "/tmp/IMG_1.jpg"
                it.inline = copy
            }
        draft.uploads += FileUpload("u3", "IMG_2.jpg").also { it.inline = pending }
        val sent = draft.outgoingImages()
        assertEquals(listOf(shot.base64, copy.base64), sent.map { it.base64 })
        assertEquals(listOf(null, "/tmp/IMG_1.jpg"), sent.map { it.original })
        assertEquals(listOf("/tmp/a.txt", "/tmp/IMG_1.jpg"), draft.outgoingFiles())
    }

    @Test
    fun puttingBackHangsDownscaledCopiesOnTheirFiles() {
        val draft = ComposerDraft()
        val shot = jpeg(0xFFFF0000.toInt())
        val copy = jpeg(0xFF0000FF.toInt()).withOriginal("/tmp/IMG_1.jpg")
        val stray = jpeg(0xFF00FF00.toInt()).withOriginal("/tmp/gone.jpg")
        for (path in listOf("/tmp/a.txt", "/tmp/IMG_1.jpg")) {
            draft.uploads += FileUpload(path, path).also { it.path = path }
        }
        assertEquals(listOf(shot, stray), draft.putBackImages(listOf(copy, shot, stray)))
        assertSame(copy, draft.uploads[1].inline)
        assertNull(draft.uploads[0].inline)
    }

    @Test
    fun savingEmptyDraftClearsIt() {
        harness().use { h ->
            h.flush()
            val draft = h.drafts.of(h.session("s-a", cwd))
            draft.type("发出去就没了")
            draft.uploads += FileUpload("u1", "a.txt").also { it.path = "/tmp/a.txt" }
            h.drafts.save(draft)
            h.flush()
            assertEquals(1, h.backend.stored().size)
            draft.type("")
            draft.uploads.clear()
            h.drafts.save(draft)
            h.flush()
            assertTrue(h.backend.stored().isEmpty())
            assertNull(h.drafts.preview("s-a"))
        }
    }

    @Test
    fun aFreshDraftKeepsItsFilesWhileItsHostIsUnknown() {
        harness().use { h ->
            h.flush()
            fun blank(backend: String) =
                Conversation(h.conversations, cwd, sessionId = null, title = "", backend = backend)
            val draft = h.drafts.of(blank(""))
            draft.uploads += FileUpload("u1", "a.txt").also { it.path = "/tmp/a.txt" }
            assertSame(draft, h.drafts.of(blank("r-a")))
            h.flush()
            assertEquals("设备清单到了，定下主机不算换主机", 1, draft.uploads.size)
            h.drafts.of(blank(""))
            h.drafts.of(blank("r-a"))
            assertEquals(1, draft.uploads.size)
            h.drafts.of(blank(""))
            h.drafts.of(blank("r-b"))
            assertTrue("真换了主机，原来那台上的路径没用了", draft.uploads.isEmpty())
        }
    }

    @Test
    fun uploadsStillCopyingAreNotStored() {
        harness().use { h ->
            h.flush()
            val draft = h.drafts.of(h.session("s-a", cwd))
            val upload = FileUpload("u1", "大文件.zip")
            draft.uploads += upload
            h.drafts.save(draft)
            h.flush()
            assertTrue(h.backend.stored().isEmpty())
            upload.path = "/home/dzshzx/.cache/zeta/files/cd34/大文件.zip"
            h.drafts.save(draft)
            h.flush()
            assertEquals(
                listOf(DraftFileWire(upload.path!!, "大文件.zip")),
                h.backend.stored().single().files,
            )
        }
    }

    @Test
    fun sessionDeleteWaitsForHubConfirmationBeforeForgettingDraft() {
        harness().use { h ->
            h.flush()
            val draft = h.drafts.of(h.session("s-gone", cwd))
            draft.type("这个会话要删了")
            h.drafts.save(draft)
            h.drafts.of(h.session("s-kept", cwd)).also { it.type("留着") }.let(h.drafts::save)
            h.flush()

            h.sessionList.delete(
                listOf(
                    SessionSummary(
                        "s-gone",
                        "/home/dzshzx/.codex/sessions/2026/12/05/s-gone.jsonl",
                        cwd,
                        "要删的",
                        "",
                        0,
                    ),
                ),
            )
            h.flush()
            assertEquals("这个会话要删了", h.drafts.preview("s-gone"))
            assertEquals(setOf("s-gone", "s-kept"), h.backend.stored().map { it.key }.toSet())

            h.backend.forget(listOf("s-gone"))
            h.transport.pushDelta(
                StateDeltaWire(
                    seq = h.transport.nextSeq(),
                    baseSeq = h.transport.stateSeq - 1,
                    side = OptionalField.Present(SideWire(draftsForgotten = listOf("s-gone"))),
                ),
            )
            h.flush()
            assertNull(h.drafts.preview("s-gone"))
            assertEquals(listOf("s-kept"), h.backend.stored().map { it.key })
            assertTrue(h.drafts.of(h.session("s-gone", cwd)).input.text.isEmpty())
            h.drafts.save(draft)
            h.flush()
            assertEquals(listOf("s-kept"), h.backend.stored().map { it.key })
        }
    }

    @Test
    fun restoredAfterRestart() {
        val backend = DraftBackend()
        harness(backend).use { before ->
            before.flush()
            val session = before.drafts.of(before.session("s-a", cwd))
            session.input.edit {
                replace(0, length, "第一行\n第二行")
                selection = TextRange(2, 5)
            }
            session.uploads +=
                FileUpload("u1", "报告.pdf (1.2 MB)").also {
                    it.path = "/home/dzshzx/.cache/zeta/files/ab12/报告.pdf"
                }
            session.uploads +=
                FileUpload("u2", "docs").also { it.path = "@/workspace/claude/zeta/docs/" }
            before.drafts.save(session)
            val fresh = before.drafts.of(before.conversations.current)
            fresh.type("新对话里写了一半")
            before.drafts.save(fresh)
            before.flush()
        }

        harness(backend).use { after ->
            after.flush()
            assertEquals("第一行", after.drafts.preview("s-a"))
            val restored = after.drafts.of(after.session("s-a", cwd))
            assertEquals("第一行\n第二行", restored.input.text.toString())
            assertEquals(TextRange(2, 5), restored.input.selection)
            awaitMain { true }
            assertEquals(listOf("报告.pdf (1.2 MB)", "docs"), restored.uploads.map { it.name })
            assertEquals(
                listOf(
                    "/home/dzshzx/.cache/zeta/files/ab12/报告.pdf",
                    "@/workspace/claude/zeta/docs/",
                ),
                restored.uploads.map { it.path },
            )
            assertEquals(
                "新对话里写了一半",
                after.drafts.of(after.conversations.current).input.text.toString(),
            )
        }
    }

    @Test
    fun imagesSurviveRestartAndMissingOnesAreDropped() {
        val backend = DraftBackend()
        val kept = jpeg(0xFF3A6EA5.toInt())
        val lost = jpeg(0xFFE0A030.toInt())
        harness(backend).use { before ->
            before.flush()
            val draft = before.drafts.of(before.session("s-img", cwd))
            draft.attachments += kept
            draft.attachments += lost
            before.drafts.save(draft)
            before.flush()
            assertTrue(kept.id in backend.images && lost.id in backend.images)
            assertEquals(
                Base64.decode(kept.base64, Base64.NO_WRAP).toList(),
                backend.images[kept.id]!!.toList(),
            )
            backend.images.remove(lost.id)
        }

        harness(backend).use { after ->
            after.flush()
            assertEquals("2 张图片", after.drafts.preview("s-img"))
            val restored = after.drafts.of(after.session("s-img", cwd))
            awaitMain {
                restored.attachments.isNotEmpty() &&
                    backend.stored().single().images.orEmpty().size == 1
            }
            after.flush()
            assertEquals(listOf(kept.id), restored.attachments.map { it.id })
            assertEquals(kept.base64, restored.attachments.single().base64)
            assertEquals("1 张图片", after.drafts.preview("s-img"))
        }
    }

    @Test
    fun imageFilesOfClearedDraftsAreDeleted() {
        harness().use { h ->
            h.flush()
            val draft = h.drafts.of(h.session("s-img", cwd))
            val image = jpeg(0xFF3A6EA5.toInt())
            draft.attachments += image
            h.drafts.save(draft)
            h.flush()
            assertTrue(image.id in h.backend.images)
            draft.attachments.clear()
            h.drafts.save(draft)
            h.flush()
            assertFalse(image.id in h.backend.images)
        }
    }

    @Test
    fun applyHubDraftsHydratesPreAllocatedEmptyDraftsInPlace() {
        harness(attachBridge = false).use { h ->
            val fresh = h.drafts.of(h.conversations.current)
            val open = h.drafts.of(h.session("s-open", cwd))
            assertTrue(fresh.isEmpty())
            assertTrue(open.isEmpty())

            h.drafts.applyHubDrafts(
                list =
                    listOf(
                        DraftRecord(
                            key = ComposerDrafts.NEW,
                            text = "中枢里的新对话草稿",
                            selectionStart = 2,
                            selectionEnd = 5,
                            images = emptyList(),
                            files = listOf(DraftFile("@/workspace/docs/", "docs")),
                            at = 200L,
                        ),
                        DraftRecord(
                            key = "s-open",
                            text = "中枢里的会话草稿",
                            selectionStart = 1,
                            selectionEnd = 4,
                            images = emptyList(),
                            files = emptyList(),
                            at = 100L,
                        ),
                    ),
                hubPreviews = mapOf("s-open" to "中枢里的会话草稿"),
            )

            assertSame(fresh, h.drafts.of(h.conversations.current))
            assertEquals("中枢里的新对话草稿", fresh.input.text.toString())
            assertEquals(TextRange(2, 5), fresh.input.selection)
            assertEquals(listOf("@/workspace/docs/"), fresh.uploads.map { it.path })

            assertSame(open, h.drafts.of(h.session("s-open", cwd)))
            assertEquals("中枢里的会话草稿", open.input.text.toString())
            assertEquals(TextRange(1, 4), open.input.selection)
            assertEquals("中枢里的会话草稿", h.drafts.preview("s-open"))
        }
    }

    @Test
    fun applyHubDraftsDoesNotOverwriteUserEdits() {
        harness(attachBridge = false).use { h ->
            val fresh = h.drafts.of(h.conversations.current)
            val open = h.drafts.of(h.session("s-edited", cwd))
            fresh.type("用户刚打的新字")
            open.type("用户刚打的会话字")

            h.drafts.applyHubDrafts(
                list =
                    listOf(
                        DraftRecord(
                            key = ComposerDrafts.NEW,
                            text = "中枢旧草稿",
                            selectionStart = 0,
                            selectionEnd = 0,
                            images = emptyList(),
                            files = emptyList(),
                            at = 200L,
                        ),
                        DraftRecord(
                            key = "s-edited",
                            text = "中枢旧会话草稿",
                            selectionStart = 0,
                            selectionEnd = 0,
                            images = emptyList(),
                            files = emptyList(),
                            at = 100L,
                        ),
                    ),
                hubPreviews = mapOf("s-edited" to "中枢旧会话草稿"),
            )

            assertEquals("用户刚打的新字", fresh.input.text.toString())
            assertEquals("用户刚打的会话字", open.input.text.toString())
        }
    }

    @Test
    fun replyForOneDraftKeepsAnotherInFlightDraftUnsynced() {
        harness().use { h ->
            h.flush()
            val a = h.drafts.of(h.session("s-a", cwd))
            val b = h.drafts.of(h.session("s-b", cwd))
            a.type("给甲的")
            h.drafts.save(a)
            h.flush()
            h.backend.failNextSaveAfterApply = true
            b.type("给乙的")
            h.drafts.save(b)
            h.flush()
            assertEquals(setOf("s-a", "s-b"), h.backend.stored().map { it.key }.toSet())
            b.type("")
            h.drafts.save(b)
            h.flush()
            assertEquals(listOf("s-a"), h.backend.stored().map { it.key })
        }
    }

    @Test
    fun lateDraftListDoesNotRefillDraftClearedBySending() {
        val releaseList = CountDownLatch(1)
        val listStarted = CountDownLatch(1)
        val reply =
            HubWireJson.encodeObject(
                DraftsReplyWire.serializer(),
                DraftsReplyWire(
                    drafts =
                        listOf(
                            DraftRecordWire("s-sent", "中枢里的旧草稿", listOf(0, 0), at = 100L),
                            DraftRecordWire("s-untouched", "没动过的草稿", listOf(0, 0), at = 100L),
                        ),
                    previews = emptyMap(),
                ),
            )
        harness(
                configureTransport = { transport ->
                    transport.onCall("drafts.list") {
                        listStarted.countDown()
                        releaseList.await(5, TimeUnit.SECONDS)
                        reply
                    }
                },
            )
            .use { h ->
                try {
                    assertTrue(listStarted.await(5, TimeUnit.SECONDS))
                    val sent = h.drafts.of(h.session("s-sent", cwd))
                    val untouched = h.drafts.of(h.session("s-untouched", cwd))
                    sent.type("刚发出的话")
                    sent.type("")
                    h.drafts.save(sent, cleared = true)
                    h.drafts.save(untouched)
                    releaseList.countDown()
                    h.flush()
                    assertEquals(1, h.transport.calls("drafts.save").size)
                    assertEquals(
                        "s-sent",
                        h.transport.calls("drafts.save").single().params.str("key"),
                    )
                    assertTrue(sent.input.text.isEmpty())
                    assertEquals("没动过的草稿", untouched.input.text.toString())
                } finally {
                    releaseList.countDown()
                }
            }
    }

    private fun jpeg(color: Int): Attachment {
        val bitmap =
            Bitmap.createBitmap(40, 30, Bitmap.Config.ARGB_8888).apply { eraseColor(color) }
        val bytes =
            ByteArrayOutputStream()
                .also { bitmap.compress(Bitmap.CompressFormat.JPEG, 85, it) }
                .toByteArray()
        return Attachment(
            UUID.randomUUID().toString(),
            bitmap.asImageBitmap(),
            "image/jpeg",
            Base64.encodeToString(bytes, Base64.NO_WRAP),
        )
    }
}
