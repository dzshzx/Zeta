package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.ui.ComposeUiTest
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.experimental.categories.Category

@Category(RobolectricTests::class)
class WhileStartedTest : ComposeUiTest() {
    @Test
    fun followsOnlyWhileTheScreenIsStarted() {
        val owner = TestOwner()
        var source by mutableStateOf(1)
        var seen = 0
        var compositions = 0
        compose.setContent {
            CompositionLocalProvider(LocalLifecycleOwner provides owner) {
                seen = whileStarted { source }
                SideEffect { compositions++ }
            }
        }
        compose.runOnUiThread { source = 2 }
        compose.waitForIdle()
        assertEquals("看得见时跟着变", 2, seen)

        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        compose.waitForIdle()
        val before = compositions
        compose.runOnUiThread { source = 3 }
        compose.waitForIdle()
        assertEquals("看不见时停在最后一份", 2, seen)
        assertEquals("看不见时值变了也不重组", before, compositions)

        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.RESUMED }
        compose.waitForIdle()
        assertEquals("回到前台补上最新的", 3, seen)
    }

    @Test
    fun watchWhileStartedPairsStartStopAndUsesLatestCallbacks() {
        val owner = TestOwner()
        var filter by mutableStateOf("all")
        var visible by mutableStateOf(true)
        val events = mutableListOf<String>()
        compose.setContent {
            CompositionLocalProvider(LocalLifecycleOwner provides owner) {
                if (visible) {
                    WatchWhileStarted(
                        "conv-1",
                        onStart = { events += "start:$filter" },
                        onStop = { events += "stop:$filter" },
                    )
                }
            }
        }
        compose.waitForIdle()
        assertEquals(listOf("start:all"), events)

        compose.runOnUiThread { filter = "worker-a" }
        compose.waitForIdle()
        assertEquals(listOf("start:all"), events)

        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        compose.waitForIdle()
        assertEquals(listOf("start:all", "stop:worker-a"), events)

        compose.runOnUiThread {
            filter = "worker-b"
            owner.registry.currentState = Lifecycle.State.RESUMED
        }
        compose.waitForIdle()
        assertEquals(listOf("start:all", "stop:worker-a", "start:worker-b"), events)

        compose.runOnUiThread { visible = false }
        compose.waitForIdle()
        assertEquals(
            listOf("start:all", "stop:worker-a", "start:worker-b", "stop:worker-b"),
            events,
        )
    }

    @Test
    fun watchWhileStartedStopsOldKeyAndSkipsDuplicateStopWhenDisposedStopped() {
        val owner = TestOwner()
        var targetKey by mutableStateOf("k1")
        var visible by mutableStateOf(true)
        val events = mutableListOf<String>()
        compose.setContent {
            CompositionLocalProvider(LocalLifecycleOwner provides owner) {
                if (visible) {
                    val key = targetKey
                    WatchWhileStarted(
                        key,
                        onStart = { events += "start:$key" },
                        onStop = { events += "stop:$key" },
                    )
                }
            }
        }
        compose.waitForIdle()
        assertEquals(listOf("start:k1"), events)

        compose.runOnUiThread { targetKey = "k2" }
        compose.waitForIdle()
        assertEquals(listOf("start:k1", "stop:k1", "start:k2"), events)

        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        compose.waitForIdle()
        assertEquals(listOf("start:k1", "stop:k1", "start:k2", "stop:k2"), events)

        compose.runOnUiThread { visible = false }
        compose.waitForIdle()
        assertEquals(listOf("start:k1", "stop:k1", "start:k2", "stop:k2"), events)
    }

    private class TestOwner : LifecycleOwner {
        val registry: LifecycleRegistry =
            LifecycleRegistry.createUnsafe(this).apply { currentState = Lifecycle.State.RESUMED }
        override val lifecycle: Lifecycle
            get() = registry
    }
}
