package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.SessionStatus.Activity
import com.dzshzx.zeta.core.conv.SessionActivity
import com.dzshzx.zeta.ui.pane.deletable
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 会话列表里各会话的状态：忙闲与新回答标记均由中枢推送；未读和闲置不算进行中，不阻塞删除。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SessionStatusTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun pair(): Pair<SessionList, ConversationStore> {
        val deviceSettings =
            DeviceSettingsStore(settings = Settings.of(app), isLocalDebianReady = { true })
        val sessionList = SessionList(deviceSettings = deviceSettings)
        val conversations =
            ConversationStore(
                deviceSettings = deviceSettings,
                sessionListProvider = { sessionList },
            )
        return sessionList to conversations
    }

    private fun parked(store: ConversationStore, id: String) =
        Conversation(store, "/workspace/claude", sessionId = id, title = "").also(store::park)

    private fun summary(id: String) =
        SessionSummary(id, "/home/u/.claude/projects/-w/$id.jsonl", "/workspace/claude", "", "", 0)

    @Test
    fun projectsHubActivityAndActiveState() {
        val (sessionList, _) = pair()
        sessionList.activityReceived(
            "local",
            mapOf(
                "s-wait" to SessionActivity(Activity.Waiting, tasks = 2),
                "s-ans" to SessionActivity(Activity.Answering, tasks = 1),
                "s-bg" to SessionActivity(Activity.Background, tasks = 3),
                "s-unread" to SessionActivity(Activity.Unread),
                "s-idle" to SessionActivity(Activity.Idle),
            ),
        )
        assertEquals(
            SessionStatus(Activity.Waiting, tasks = 2),
            sessionList.sessionStatus("s-wait"),
        )
        assertEquals(
            SessionStatus(Activity.Answering, tasks = 1),
            sessionList.sessionStatus("s-ans"),
        )
        assertEquals(
            SessionStatus(Activity.Background, tasks = 3),
            sessionList.sessionStatus("s-bg"),
        )
        assertEquals(SessionStatus(Activity.Unread), sessionList.sessionStatus("s-unread"))
        assertEquals(SessionStatus(Activity.Idle), sessionList.sessionStatus("s-idle"))
        assertNull(sessionList.sessionStatus("s-none"))

        assertTrue(sessionList.isActive("s-wait"))
        assertTrue(sessionList.isActive("s-ans"))
        assertTrue(sessionList.isActive("s-bg"))
        assertFalse("未读不算进行中", sessionList.isActive("s-unread"))
        assertFalse("闲置不算进行中", sessionList.isActive("s-idle"))
        assertFalse(sessionList.isActive("s-none"))

        val removable =
            deletable(
                listOf("s-wait", "s-ans", "s-bg", "s-unread", "s-idle", "s-none").map(::summary),
                sessionList::isActive,
            )
        assertEquals(listOf("s-unread", "s-idle", "s-none"), removable.map { it.id })
    }

    @Test
    fun unreadClearsWhenHubUpdatesActivity() {
        val (sessionList, _) = pair()
        sessionList.activityReceived("local", mapOf("s-a" to SessionActivity(Activity.Unread)))
        assertEquals(SessionStatus(Activity.Unread), sessionList.sessionStatus("s-a"))
        assertFalse(sessionList.isActive("s-a"))

        sessionList.activityReceived("local", mapOf("s-a" to SessionActivity(Activity.Idle)))
        assertEquals(SessionStatus(Activity.Idle), sessionList.sessionStatus("s-a"))

        sessionList.activityReceived("local", emptyMap())
        assertNull(sessionList.sessionStatus("s-a"))
    }

    @Test
    fun localTurnFinishedDoesNotFabricateUnread() {
        val (sessionList, conversations) = pair()
        val chat = parked(conversations, "s-bg")
        conversations.onTurnFinished(chat)
        assertNull("不再在本地记录新回答", sessionList.sessionStatus("s-bg"))

        conversations.sessionChanged(chat, "s-bg", "s-new")
        assertNull(sessionList.sessionStatus("s-new"))
    }

    @Test
    fun onlyHubActivityCounts() {
        // 忙闲只看中枢推送：本地对话状态不单独生成会话角标
        val (sessionList, conversations) = pair()
        val chat = parked(conversations, "s-both")
        chat.core { it.copy(busy = true) }
        assertNull(sessionList.sessionStatus("s-both"))
        sessionList.activityReceived(
            "local",
            mapOf("s-both" to SessionActivity(Activity.Background, tasks = 3)),
        )
        val status = sessionList.sessionStatus("s-both")
        assertEquals(Activity.Background, status?.activity)
        assertEquals(3, status?.tasks)
    }
}
