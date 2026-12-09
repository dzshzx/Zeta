package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import java.time.Duration
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
class ConversationStoreRetireTest {

    @Test
    fun backgroundingIdleCurrentDoesNotLeave() {
        val app = ApplicationProvider.getApplicationContext<Application>()
        val runtime = testRuntime(app)
        try {
            val store = runtime.conversations
            val current = store.current
            current.core { it.copy(session = "s-cur", busy = false) }
            store.foreground = true
            store.foreground = false

            shadowOf(Looper.getMainLooper())
                .idleFor(Duration.ofMillis(ConversationStore.RETIRE_DELAY_MS + 1_000L))

            assertTrue(store.current === current)
            assertTrue(current in store.liveConversations)
        } finally {
            runtime.host.shutdown()
        }
    }

    @Test
    fun parkedConversationRetainedByOverlayOrWatchLiveIsNotRetired() {
        val app = ApplicationProvider.getApplicationContext<Application>()
        var retained: Conversation? = null
        val alerts =
            object : TurnEvents {
                override fun watchChanged() = Unit

                override fun turnEnding(conversation: Conversation, text: String) = Unit

                override fun turnFinished(
                    conversation: Conversation,
                    stopped: Boolean,
                    text: String,
                    preview: String,
                    answer: String,
                ) = Unit

                override fun pendingChanged(conversation: Conversation) = Unit

                override fun isRetainedByOverlay(conversation: Conversation): Boolean =
                    conversation === retained
            }
        val runtime = testRuntime(app, turnEvents = alerts)
        try {
            val store = runtime.conversations
            val first = store.current
            first.core { it.copy(session = "s-parked", busy = true) }
            // 切走当前对话使其进入 parked
            store.startNew()
            assertTrue(first in store.parkedConversations)

            // 模拟被胶囊/结果卡片保留：变闲后到点不回收
            retained = first
            first.core { it.copy(busy = false) }
            store.onTurnFinished(first)
            shadowOf(Looper.getMainLooper())
                .idleFor(Duration.ofMillis(ConversationStore.RETIRE_DELAY_MS + 1_000L))
            assertTrue(first in store.parkedConversations)

            // 解除悬浮层保留但开启 watchLive：同样不回收
            retained = null
            first.watchLive(true)
            store.onPendingChanged(first)
            shadowOf(Looper.getMainLooper())
                .idleFor(Duration.ofMillis(ConversationStore.RETIRE_DELAY_MS + 1_000L))
            assertTrue(first in store.parkedConversations)

            // 关闭 watchLive 并经 onPendingChanged 触发回收：到点后自动移出 parked
            first.watchLive(false)
            store.onPendingChanged(first)
            shadowOf(Looper.getMainLooper())
                .idleFor(Duration.ofMillis(ConversationStore.RETIRE_DELAY_MS + 1_000L))
            assertFalse(first in store.parkedConversations)
        } finally {
            runtime.host.shutdown()
        }
    }
}
