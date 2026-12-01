package com.dzshzx.zeta.core

import android.app.Application
import android.graphics.Bitmap
import android.util.Base64
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.text.TextRange
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.hub.FakeComposerBridge
import com.dzshzx.zeta.core.hub.FakeDraftStore
import com.dzshzx.zeta.shots.Fixtures
import java.io.ByteArrayOutputStream
import java.util.UUID
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * 输入栏草稿按对话保管（[ComposerDrafts]）：换对话、新对话拿到会话号、发出后清空、中枢删会话回推清理、Zeta 重开后经中枢恢复。 使用轻量内存
 * [FakeComposerBridge] 替代真实子进程；“重开”是在同一份内存 [FakeDraftStore] 上再建一个 hub。
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [37])
class ComposerDraftsTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val cwd = Fixtures.env.defaultCwd

    private fun ConversationHub.session(id: String) =
        Conversation(this, cwd, id, "会话 $id", historyFile = null)

    private fun ComposerDraft.type(text: String) = input.setTextAndPlaceCursorAtEnd(text)

    /** 核心报来了会话号（conv.state 的 session）。 */
    private fun Conversation.receiveSessionId(id: String) = core { it.copy(session = id) }

    private fun hubWithStore(
        store: FakeDraftStore = FakeDraftStore(),
    ): Pair<ConversationHub, FakeDraftStore> {
        val hub = Fixtures.readyHub(app)
        hub.attachComposerBridge(FakeComposerBridge(hub.drafts, store))
        return hub to store
    }

    @Test
    fun eachConversationKeepsItsOwn() {
        val (hub, store) = hubWithStore()
        val a = hub.drafts.of(hub.session("s-a"))
        val b = hub.drafts.of(hub.session("s-b"))
        assertNotSame(a, b)
        a.type("给甲的")
        a.uploads +=
            FileUpload("u1", "报告.pdf").also {
                it.path = "/home/dzshzx/.cache/zeta/files/ab12/报告.pdf"
            }
        hub.drafts.save(a)
        b.type("给乙的")
        hub.drafts.save(b)
        // 切走以后对话对象收掉了，重新打开是新建的对象：按会话号找回同一份
        assertSame(a, hub.drafts.of(hub.session("s-a")))
        assertEquals("给甲的", hub.drafts.of(hub.session("s-a")).input.text.toString())
        assertEquals("给乙的", hub.drafts.of(hub.session("s-b")).input.text.toString())
        assertEquals("给甲的", hub.drafts.preview("s-a"))
        assertEquals(setOf("s-a", "s-b"), store.stored().map { it.key }.toSet())
    }

    @Test
    fun newConversationsShareOneDraftUntilStarted() {
        val (hub, store) = hubWithStore()
        val fresh = hub.drafts.of(hub.current)
        fresh.type("还没想好怎么问")
        hub.drafts.save(fresh)
        // 切去别的会话再点“新对话”：没发出的字还在
        hub.park(hub.session("s-other"))
        hub.openConversation("s-other")
        assertTrue(hub.drafts.of(hub.current).input.text.isEmpty())
        hub.startNew()
        assertSame(fresh, hub.drafts.of(hub.current))
        assertEquals(listOf(ComposerDrafts.NEW), store.stored().map { it.key })
        // 新对话不进侧栏
        assertNull(hub.drafts.preview(ComposerDrafts.NEW))
    }

    @Test
    fun newConversationDraftFollowsItsSessionId() {
        val (hub, store) = hubWithStore()
        val started = hub.current
        val draft = hub.drafts.of(started)
        // 第一条发出去了（输入框清空），回答期间又写了半句；然后 Claude Code 报来了会话号
        started.coreItems(listOf(UserItem("u1", "第一条")))
        draft.type("接着想问")
        hub.drafts.save(draft)
        assertTrue("还没有会话号的不存盘", store.stored().isEmpty())
        started.receiveSessionId("s-new")
        assertEquals(listOf("s-new"), store.stored().map { it.key })
        assertEquals("接着想问", hub.drafts.preview("s-new"))
        assertSame(draft, hub.drafts.of(hub.session("s-new")))
        // 下一个新对话从空的开始
        hub.startNew()
        val next = hub.drafts.of(hub.current)
        assertNotSame(draft, next)
        assertTrue(next.input.text.isEmpty())
    }

    @Test
    fun sessionIdBeforeFirstMessageTakesTheNewDraft() {
        val (hub, store) = hubWithStore()
        val conversation = hub.current
        val draft = hub.drafts.of(conversation)
        draft.type("/compact")
        hub.drafts.save(draft)
        // 打斜杠命令时提前起了进程，会话号先到
        conversation.receiveSessionId("s-early")
        assertEquals(listOf("s-early"), store.stored().map { it.key })
        assertSame(draft, hub.drafts.of(conversation))
        hub.startNew()
        assertNotSame(draft, hub.drafts.of(hub.current))
    }

    @Test
    fun clearOnSessionChangeMovesDraft() {
        val (hub, store) = hubWithStore()
        val conversation = hub.session("s-old")
        val draft = hub.drafts.of(conversation)
        draft.type("清空上下文以后接着问")
        hub.drafts.save(draft)
        // /clear 换了新会话：草稿跟着这个对话走
        conversation.receiveSessionId("s-cleared")
        assertEquals(listOf("s-cleared"), store.stored().map { it.key })
        assertNull(hub.drafts.preview("s-old"))
        assertSame(draft, hub.drafts.of(hub.session("s-cleared")))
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
        // 还在复制的原图：缩小图也先不发（附件行里还没有它）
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
        // 文件已经不在输入栏里的：当单独的图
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
        val (hub, store) = hubWithStore()
        val draft = hub.drafts.of(hub.session("s-a"))
        draft.type("发出去就没了")
        draft.uploads += FileUpload("u1", "a.txt").also { it.path = "/tmp/a.txt" }
        hub.drafts.save(draft)
        assertEquals(1, store.stored().size)
        // 输入栏发送：先清空输入框和附件，再存
        draft.type("")
        draft.uploads.clear()
        hub.drafts.save(draft)
        assertTrue(store.stored().isEmpty())
        assertNull(hub.drafts.preview("s-a"))
    }

    @Test
    fun uploadsStillCopyingAreNotStored() {
        val (hub, store) = hubWithStore()
        val draft = hub.drafts.of(hub.session("s-a"))
        val upload = FileUpload("u1", "大文件.zip")
        draft.uploads += upload
        hub.drafts.save(draft)
        assertTrue(store.stored().isEmpty())
        upload.path = "/home/dzshzx/.cache/zeta/files/cd34/大文件.zip"
        hub.drafts.save(draft)
        assertEquals(listOf(DraftFile(upload.path!!, "大文件.zip")), store.stored().single().files)
    }

    @Test
    fun sessionDeleteWaitsForHubConfirmationBeforeForgettingDraft() {
        val (hub, store) = hubWithStore()
        val draft = hub.drafts.of(hub.session("s-gone"))
        draft.type("这个会话要删了")
        hub.drafts.save(draft)
        hub.drafts.of(hub.session("s-kept")).also { it.type("留着") }.let(hub.drafts::save)

        // SessionList.delete 不再本地直接忘掉草稿，待中枢确认删除后回推清理
        hub.sessionList.delete(
            listOf(
                SessionSummary(
                    "s-gone",
                    "/home/dzshzx/.claude/projects/-w/s-gone.jsonl",
                    cwd,
                    "要删的",
                    "",
                    0,
                ),
            ),
        )
        assertEquals("这个会话要删了", hub.drafts.preview("s-gone"))
        assertEquals(setOf("s-gone", "s-kept"), store.stored().map { it.key }.toSet())

        // 中枢确认删除并经 gone 回调清草稿后回推 drafts_forgotten：本机内存预览、索引与 live 同步清干净
        store.forget(listOf("s-gone"))
        hub.drafts.forgetLocally(listOf("s-gone"))
        assertNull(hub.drafts.preview("s-gone"))
        assertEquals(listOf("s-kept"), store.stored().map { it.key })
        assertTrue(hub.drafts.of(hub.session("s-gone")).input.text.isEmpty())
        // 界面离开时再存一次已经删掉的那份：不会写回去
        hub.drafts.save(draft)
        assertEquals(listOf("s-kept"), store.stored().map { it.key })
    }

    @Test
    fun restoredAfterRestart() {
        val store = FakeDraftStore()
        val (before, _) = hubWithStore(store)
        val session = before.drafts.of(before.session("s-a"))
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
        val fresh = before.drafts.of(before.current)
        fresh.type("新对话里写了一半")
        before.drafts.save(fresh)

        // Zeta 被杀后重开：新的 hub 接上同一份中枢草稿库
        val (after, _) = hubWithStore(store)
        assertEquals("第一行", after.drafts.preview("s-a"))
        val restored = after.drafts.of(after.session("s-a"))
        assertEquals("第一行\n第二行", restored.input.text.toString())
        assertEquals(TextRange(2, 5), restored.input.selection)
        // 查不了文件在不在（PathKind.Unknown）时照原样留着
        awaitMain { true }
        assertEquals(listOf("报告.pdf (1.2 MB)", "docs"), restored.uploads.map { it.name })
        assertEquals(
            listOf("/home/dzshzx/.cache/zeta/files/ab12/报告.pdf", "@/workspace/claude/zeta/docs/"),
            restored.uploads.map { it.path },
        )
        assertEquals("新对话里写了一半", after.drafts.of(after.current).input.text.toString())
    }

    @Test
    fun imagesSurviveRestartAndMissingOnesAreDropped() {
        val store = FakeDraftStore()
        val (before, _) = hubWithStore(store)
        val draft = before.drafts.of(before.session("s-img"))
        val kept = jpeg(0xFF3A6EA5.toInt())
        val lost = jpeg(0xFFE0A030.toInt())
        draft.attachments += kept
        draft.attachments += lost
        before.drafts.save(draft)
        assertTrue(kept.id in store.images && lost.id in store.images)
        assertEquals(
            Base64.decode(kept.base64, Base64.NO_WRAP).toList(),
            store.images[kept.id]!!.toList(),
        )
        // 模拟磁盘上其中一张图片丢失
        store.images.remove(lost.id)

        val (after, _) = hubWithStore(store)
        assertEquals("2 张图片", after.drafts.preview("s-img"))
        val restored = after.drafts.of(after.session("s-img"))
        awaitMain { restored.attachments.isNotEmpty() && store.stored().single().images.size == 1 }
        assertEquals(listOf(kept.id), restored.attachments.map { it.id })
        assertEquals(kept.base64, restored.attachments.single().base64)
        assertEquals("1 张图片", after.drafts.preview("s-img"))
    }

    @Test
    fun imageFilesOfClearedDraftsAreDeleted() {
        val (hub, store) = hubWithStore()
        val draft = hub.drafts.of(hub.session("s-img"))
        val image = jpeg(0xFF3A6EA5.toInt())
        draft.attachments += image
        hub.drafts.save(draft)
        assertTrue(image.id in store.images)
        draft.attachments.clear()
        hub.drafts.save(draft)
        assertFalse(image.id in store.images)
    }

    @Test
    fun applyHubDraftsHydratesPreAllocatedEmptyDraftsInPlace() {
        val hub = Fixtures.readyHub(app)
        // 冷启动首帧：界面在中枢 drafts.list 返回前先分配了空的 fresh 与 live 草稿
        val fresh = hub.drafts.of(hub.current)
        val open = hub.drafts.of(hub.session("s-open"))
        assertTrue(fresh.isEmpty())
        assertTrue(open.isEmpty())

        hub.drafts.applyHubDrafts(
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

        assertSame(fresh, hub.drafts.of(hub.current))
        assertEquals("中枢里的新对话草稿", fresh.input.text.toString())
        assertEquals(TextRange(2, 5), fresh.input.selection)
        assertEquals(listOf("@/workspace/docs/"), fresh.uploads.map { it.path })

        assertSame(open, hub.drafts.of(hub.session("s-open")))
        assertEquals("中枢里的会话草稿", open.input.text.toString())
        assertEquals(TextRange(1, 4), open.input.selection)
        assertEquals("中枢里的会话草稿", hub.drafts.preview("s-open"))
    }

    @Test
    fun applyHubDraftsDoesNotOverwriteUserEdits() {
        val hub = Fixtures.readyHub(app)
        val fresh = hub.drafts.of(hub.current)
        val open = hub.drafts.of(hub.session("s-edited"))
        fresh.type("用户刚打的新字")
        open.type("用户刚打的会话字")

        hub.drafts.applyHubDrafts(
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

    @Test
    fun replyForOneDraftKeepsAnotherInFlightDraftUnsynced() {
        val hub = Fixtures.readyHub(app)
        val store = FakeDraftStore()
        val bridge = FakeComposerBridge(hub.drafts, store).apply { deferWrites = true }
        hub.attachComposerBridge(bridge)
        val a = hub.drafts.of(hub.session("s-a"))
        val b = hub.drafts.of(hub.session("s-b"))
        a.type("给甲的")
        hub.drafts.save(a)
        b.type("给乙的")
        hub.drafts.save(b)
        // 甲的回包先到（那时中枢还没有乙）；乙这边超时当作失败，其实中枢已经存下了
        bridge.completeNextWrite()
        bridge.failNextWrite(applied = true)
        assertEquals(setOf("s-a", "s-b"), store.stored().map { it.key }.toSet())
        // 清空乙：乙的写入没确认过，要发一次删除，中枢里那份不留
        b.type("")
        hub.drafts.save(b)
        bridge.completeAllWrites()
        assertEquals(listOf("s-a"), store.stored().map { it.key })
    }

    @Test
    fun lateDraftListDoesNotRefillDraftClearedBySending() {
        val hub = Fixtures.readyHub(app)
        val bridge = FakeComposerBridge(hub.drafts).apply { deferWrites = true }
        hub.attachComposerBridge(bridge)
        // 冷启动：中枢 drafts.list 还没回来（下面再手动推），输入栏先拿到空的草稿
        val sent = hub.drafts.of(hub.session("s-sent"))
        val untouched = hub.drafts.of(hub.session("s-untouched"))
        sent.type("刚发出的话")
        sent.type("")
        hub.drafts.save(sent, cleared = true)
        // 本机还没读到中枢那份也发一次删除
        assertEquals(1, bridge.pendingWriteCount)
        // 只是离开、没动过的那份照常回填
        hub.drafts.save(untouched)
        fun record(key: String, text: String) =
            DraftRecord(key, text, 0, 0, emptyList(), emptyList(), at = 100L)
        hub.drafts.applyHubDrafts(
            list = listOf(record("s-sent", "中枢里的旧草稿"), record("s-untouched", "没动过的草稿")),
            hubPreviews = emptyMap(),
        )
        assertTrue(sent.input.text.isEmpty())
        assertEquals("没动过的草稿", untouched.input.text.toString())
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
