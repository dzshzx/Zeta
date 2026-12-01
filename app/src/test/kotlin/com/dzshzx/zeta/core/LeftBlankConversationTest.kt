package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.hub.ConversationHubBridge
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 被换走的空白新对话不再去中枢打开自己。
 *
 * 聊天页在空白对话显示出来后才叫它去打开，晚一拍执行。冷启动按会话号查到要打开的会话、当前对话换成它以后，被换走的那个再发 `new`，
 * 中枢会把它当成聊天窗格里的对话，刚打开的会话被顶掉，界面一直在载入。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class LeftBlankConversationTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    /** 记下哪些对话发了 `new`。 */
    private class Recorder : ConversationHubBridge by FakeCore() {
        val started = mutableListOf<Conversation>()

        override fun startNew(
            conversation: Conversation,
            backend: String,
            cwd: String,
            harness: String,
            onFailed: () -> Unit,
        ) {
            started += conversation
        }
    }

    @Test
    fun aBlankConversationLeftBeforeItOpenedStaysClosed() {
        val hub = Fixtures.readyHub(app)
        val bridge = Recorder()
        hub.attachConversationBridge(bridge)
        val blank = hub.current
        val session =
            SessionSummary(
                "s-1",
                "/home/u/.claude/projects/-w/s-1.jsonl",
                "/home/u/w",
                "会话",
                "",
                0L,
            )
        hub.open(session)
        assertEquals("s-1", hub.current.sessionId)

        // 聊天页为那个空白对话排好的「去打开」这时才执行
        blank.ensureOpened()
        assertEquals(emptyList<Conversation>(), bridge.started)

        // 还是当前对话的空白对话照常去开
        hub.startNew()
        assertSame(hub.current, bridge.started.single())
    }
}
