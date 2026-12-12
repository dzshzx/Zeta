package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.i18n.UiLanguage
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config

/** [SessionList]：列表在界面上马上变，开着的对话跟着改名、删除时先收掉。读写会话记录要 root，这里不验。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SessionListTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun pair(): Pair<SessionList, ConversationStore> {
        val deviceSettings =
            DeviceSettingsStore(settings = Settings.of(app), isLocalDebianReady = { true })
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
                sessionListProvider = { sessionList },
            )
        return sessionList to conversations
    }

    private fun summary(id: String, title: String = "会话 $id") =
        SessionSummary(
            id,
            "/home/dzshzx/.claude/projects/-w/$id.jsonl",
            "/workspace/claude",
            title,
            "",
            0,
        )

    /** 会话项的 live：核心说进程没了（false）才算已结束；核心没给这一项（比它旧）时当作还在运行，不把整个列表灰掉。 */
    @Test
    fun liveDefaultsToRunning() {
        fun parsed(extra: String) =
            sessionSummaryOf(
                Json.parseToJsonElement("""{"id":"s1","file":"/f/s1.jsonl"$extra}""").jsonObject,
                Backends.LOCAL,
            )!!
        assertFalse(parsed(""","live":false""").live)
        assertTrue(parsed(""","live":true""").live)
        assertTrue(parsed("").live)
    }

    /** 第一句话只有图时预览是核心写的，带种类码，按界面语言出字；用户原话照原样。 */
    @Test
    fun imageOnlyPreviewIsSaidInTheUiLanguage() {
        val o =
            Json.parseToJsonElement(
                    """{"id":"s1","file":"/f/s1.jsonl","preview":"[图片]","preview_code":"previewImage"}""",
                )
                .jsonObject
        val image = sessionSummaryOf(o, Backends.LOCAL)!!
        assertEquals("[图片]", image.shownPreview)
        UiLanguage.current = UiLanguage.ENGLISH
        try {
            assertEquals("[Image]", image.shownPreview)
            assertEquals("你好", image.copy(preview = "你好", previewCode = "").shownPreview)
        } finally {
            UiLanguage.current = UiLanguage.SOURCE
        }
    }

    /** 自动起的标题先记着：在它写进会话记录之前读到的列表用记着的，读到写进去的以后就不再替它补。 */
    @Test
    fun freshTitleSurvivesAStaleList() {
        val (list, _) = pair()
        list.listed(listOf(summary("a", "你好")))
        list.titled(Backends.LOCAL, "a", "起好的标题")
        assertEquals("起好的标题", list.sessions.single().title)
        list.listed(listOf(summary("a", "你好")))
        assertEquals("起好的标题", list.sessions.single().title)
        list.listed(listOf(summary("a", "起好的标题")))
        // 列表里已经是新标题了，以后用户在别处改名也照读到的显示
        list.listed(listOf(summary("a", "用户改的")))
        assertEquals("用户改的", list.sessions.single().title)
    }

    /** 答完一轮只重读那一个会话：换掉同一会话的旧项、新会话加进来；刚起好的标题照样替它补。 */
    @Test
    fun mergedReplacesOnlyTheReadSessions() {
        val (list, _) = pair()
        list.listed(
            listOf(
                summary("b").copy(updated = 20),
                summary("a", "你好").copy(updated = 10),
            ),
        )
        list.titled(Backends.LOCAL, "a", "起好的标题")
        list.merged(listOf(summary("a", "你好").copy(preview = "新的一轮", updated = 30)))
        assertEquals(listOf("a", "b"), list.sessions.map { it.id }.sorted())
        assertEquals("新的一轮", list.sessions.first { it.id == "a" }.preview)
        assertEquals("起好的标题", list.sessions.first { it.id == "a" }.title)
        list.merged(listOf(summary("c").copy(updated = 25)))
        assertEquals(listOf("a", "b", "c"), list.sessions.map { it.id }.sorted())
    }

    @Test
    fun pendingTitleIsScopedToDeviceAndYieldsToAnotherRename() {
        val (list, _) = pair()
        val local = summary("a", "原题")
        val remote = local.copy(backend = "remote")
        list.listed(listOf(local, remote))
        list.titled("remote", "a", "新题")
        assertEquals(listOf("原题", "新题"), list.sessions.map { it.title })
        list.listed(listOf(local, remote))
        assertEquals(listOf("原题", "新题"), list.sessions.map { it.title })
        list.merged(listOf(remote.copy(title = "外部改名")))
        assertEquals(listOf("外部改名", "原题"), list.sessions.map { it.title })
        list.titled("remote", "a", "临时标题")
        list.clear()
        list.listed(listOf(remote))
        assertEquals("原题", list.sessions.single().title)
    }

    @Test
    fun renameShowsInTheListAtOnce() {
        val (list, conversations) = pair()
        list.listed(listOf(summary("a"), summary("b")))
        conversations.open(list.sessions.first())
        list.rename(list.sessions.first(), "  新的   名字 ")
        assertEquals(listOf("新的 名字", "会话 b"), list.sessions.map { it.title })
    }

    @Test
    fun archiveOnlyFlagsTheChosen() {
        val (list, _) = pair()
        list.listed(listOf(summary("a"), summary("b"), summary("c")))
        list.archive(list.sessions.take(2), true)
        assertEquals(listOf(true, true, false), list.sessions.map { it.archived })
        list.archive(list.sessions.first(), false)
        assertEquals(listOf(false, true, false), list.sessions.map { it.archived })
    }

    /** 删除：从列表去掉，开着的对话换成空的新对话，置顶标记一并去掉。 */
    @Test
    fun deleteClosesTheOpenConversation() {
        val (list, conversations) = pair()
        list.listed(listOf(summary("a"), summary("b")))
        list.replacePinnedKeys(setOf("a", "b"))
        conversations.open(list.sessions.first())
        val opened = conversations.current
        list.delete(list.sessions.first().copy(backend = "other"))
        assertTrue(opened === conversations.current)
        list.delete(list.sessions.first())
        assertEquals(listOf("b"), list.sessions.map { it.id })
        assertEquals(setOf("b"), list.pinnedKeys)
        assertNotSame(opened, conversations.current)
        assertTrue(conversations.current.sessionId == null && conversations.current.items.isEmpty())
    }

    @Test
    fun openConversationLinkRequiresFoundSession() {
        val (list, conversations) = pair()
        val exist = summary("11112222-aaaa-bbbb-cccc-1234567890ab", "旧会话")
        list.listed(listOf(exist))

        var missingCount = 0
        var openedCount = 0
        conversations.openConversationLink(
            backend = Backends.LOCAL,
            sessionId = "deadbeef-aaaa-bbbb-cccc-1234567890ab",
            onOpened = { openedCount++ },
            onMissing = { missingCount++ },
        )
        val deadline = System.nanoTime() + 2_000_000_000L
        while (missingCount == 0 && System.nanoTime() < deadline) {
            Shadows.shadowOf(Looper.getMainLooper()).idle()
            Thread.sleep(5)
        }
        assertEquals(0, openedCount)
        assertEquals(1, missingCount)
        assertEquals(null, conversations.current.sessionId)

        conversations.openConversationLink(
            backend = Backends.LOCAL,
            sessionId = exist.id,
            onOpened = { openedCount++ },
            onMissing = { missingCount++ },
        )
        assertEquals(1, openedCount)
        assertEquals(1, missingCount)
        assertEquals(exist.id, conversations.current.sessionId)
    }
}
