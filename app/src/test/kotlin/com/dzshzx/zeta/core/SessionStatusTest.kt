package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.SessionStatus.Activity
import com.dzshzx.zeta.core.conv.SessionActivity
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.ui.pane.deletable
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 会话列表里各会话的状态：忙闲与新回答标记均由中枢推送；未读和闲置不算进行中，不阻塞删除。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class SessionStatusTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun parked(hub: ConversationHub, id: String) =
        Conversation(hub, "/workspace/claude", sessionId = id, title = "", historyFile = null)
            .also(hub::park)

    private fun summary(id: String) =
        SessionSummary(id, "/home/u/.claude/projects/-w/$id.jsonl", "/workspace/claude", "", "", 0)

    @Test
    fun projectsHubActivityAndActiveState() {
        val hub = Fixtures.readyHub(app)
        hub.sessionList.activityReceived(
            "local",
            mapOf(
                "s-wait" to SessionActivity(Activity.Waiting, tasks = 2),
                "s-ans" to SessionActivity(Activity.Answering, tasks = 1),
                "s-bg" to SessionActivity(Activity.Background, tasks = 3),
                "s-unread" to SessionActivity(Activity.Unread),
                "s-idle" to SessionActivity(Activity.Idle),
            ),
        )
        assertEquals(SessionStatus(Activity.Waiting, tasks = 2), hub.sessionStatus("s-wait"))
        assertEquals(SessionStatus(Activity.Answering, tasks = 1), hub.sessionStatus("s-ans"))
        assertEquals(SessionStatus(Activity.Background, tasks = 3), hub.sessionStatus("s-bg"))
        assertEquals(SessionStatus(Activity.Unread), hub.sessionStatus("s-unread"))
        assertEquals(SessionStatus(Activity.Idle), hub.sessionStatus("s-idle"))
        assertNull(hub.sessionStatus("s-none"))

        assertTrue(hub.isActive("s-wait"))
        assertTrue(hub.isActive("s-ans"))
        assertTrue(hub.isActive("s-bg"))
        assertFalse("未读不算进行中", hub.isActive("s-unread"))
        assertFalse("闲置不算进行中", hub.isActive("s-idle"))
        assertFalse(hub.isActive("s-none"))

        val removable =
            deletable(
                listOf("s-wait", "s-ans", "s-bg", "s-unread", "s-idle", "s-none").map(::summary),
                hub::isActive,
            )
        assertEquals(listOf("s-unread", "s-idle", "s-none"), removable.map { it.id })
    }

    @Test
    fun unreadClearsWhenHubUpdatesActivity() {
        val hub = Fixtures.readyHub(app)
        hub.sessionList.activityReceived("local", mapOf("s-a" to SessionActivity(Activity.Unread)))
        assertEquals(SessionStatus(Activity.Unread), hub.sessionStatus("s-a"))
        assertFalse(hub.isActive("s-a"))

        hub.sessionList.activityReceived("local", mapOf("s-a" to SessionActivity(Activity.Idle)))
        assertEquals(SessionStatus(Activity.Idle), hub.sessionStatus("s-a"))

        hub.sessionList.activityReceived("local", emptyMap())
        assertNull(hub.sessionStatus("s-a"))
    }

    @Test
    fun localTurnFinishedDoesNotFabricateUnread() {
        val hub = Fixtures.readyHub(app)
        val chat = parked(hub, "s-bg")
        hub.onTurnFinished(chat)
        assertNull("不再在 ConversationHub 本地记录新回答", hub.sessionStatus("s-bg"))

        hub.sessionChanged(chat, "s-bg", "s-new")
        assertNull(hub.sessionStatus("s-new"))
    }

    @Test
    fun onlyHubActivityCounts() {
        // 忙闲只看中枢推送：本地对话状态不单独生成会话角标
        val hub = Fixtures.readyHub(app)
        val chat = parked(hub, "s-both")
        chat.core { it.copy(busy = true) }
        assertNull(hub.sessionStatus("s-both"))
        hub.sessionList.activityReceived(
            "local",
            mapOf("s-both" to SessionActivity(Activity.Background, tasks = 3)),
        )
        val status = hub.sessionStatus("s-both")
        assertEquals(Activity.Background, status?.activity)
        assertEquals(3, status?.tasks)
    }
}
