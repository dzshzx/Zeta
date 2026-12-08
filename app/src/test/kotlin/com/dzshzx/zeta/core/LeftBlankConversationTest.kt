package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 被换走的空白新对话不再去中枢打开自己。
 *
 * 聊天页在空白对话显示出来后才叫它去打开，晚一拍执行。冷启动按会话号查到要打开的会话、当前对话换成它以后，被换走的那个再发 `new`，
 * 中枢会把它当成聊天窗格里的对话，刚打开的会话被顶掉，界面一直在载入。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class LeftBlankConversationTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun aBlankConversationLeftBeforeItOpenedStaysClosed() {
        Settings.of(app).env = Fixtures.env
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        runtime.platform.environment.setup = SetupState.Ready
        try {
            val blank = runtime.conversations.current
            val session =
                SessionSummary(
                    "s-1",
                    "/home/u/.claude/projects/-w/s-1.jsonl",
                    "/home/u/w",
                    "会话",
                    "",
                    0L,
                )
            runtime.conversations.open(session)
            runtime.host.flushSync()
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals("s-1", runtime.conversations.current.sessionId)

            // 聊天页为那个空白对话排好的「去打开」这时才执行
            transport.clearCalls()
            blank.ensureOpened()
            runtime.host.flushSync()
            shadowOf(Looper.getMainLooper()).idle()
            assertTrue(transport.calls("new").isEmpty())

            // 还是当前对话的空白对话照常去开
            runtime.conversations.startNew()
            runtime.host.flushSync()
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(1, transport.calls("new").size)
            assertNotNull(runtime.bridge.convIdOf(runtime.conversations.current))
        } finally {
            runtime.host.shutdown()
        }
    }
}
