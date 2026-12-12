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
            store.startNew()
            assertTrue(first in store.parkedConversations)

            retained = first
            first.core { it.copy(busy = false) }
            store.onTurnFinished(first)
            shadowOf(Looper.getMainLooper())
                .idleFor(Duration.ofMillis(ConversationStore.RETIRE_DELAY_MS + 1_000L))
            assertTrue(first in store.parkedConversations)

            retained = null
            first.watchLive(true)
            store.onPendingChanged(first)
            shadowOf(Looper.getMainLooper())
                .idleFor(Duration.ofMillis(ConversationStore.RETIRE_DELAY_MS + 1_000L))
            assertTrue(first in store.parkedConversations)

            first.watchLive(false)
            shadowOf(Looper.getMainLooper())
                .idleFor(Duration.ofMillis(ConversationStore.RETIRE_DELAY_MS + 1_000L))
            assertFalse(first in store.parkedConversations)
        } finally {
            runtime.host.shutdown()
        }
    }
}
