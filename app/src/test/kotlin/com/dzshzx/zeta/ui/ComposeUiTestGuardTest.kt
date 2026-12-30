package com.dzshzx.zeta.ui

import android.view.ViewGroup
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class ComposeUiTestGuardTest : ComposeUiTest() {
    @Test
    fun waitForIdleBeforeSetContentFailsFast() {
        val startMs = System.nanoTime() / 1_000_000L
        val error = assertThrows(IllegalStateException::class.java) { compose.waitForIdle() }
        val elapsedMs = System.nanoTime() / 1_000_000L - startMs
        assertTrue(error.message.orEmpty().contains("无已注册的活跃 Compose 根"))
        assertTrue("预期 500ms 内快速失败，实际 ${elapsedMs}ms", elapsedMs < 500)
    }

    @Test
    fun advanceUiBeforeSetContentFailsFast() {
        val startMs = System.nanoTime() / 1_000_000L
        val error = assertThrows(IllegalStateException::class.java) { advanceUi(16) }
        val elapsedMs = System.nanoTime() / 1_000_000L - startMs
        assertTrue(error.message.orEmpty().contains("无已注册的活跃 Compose 根"))
        assertTrue("预期 500ms 内快速失败，实际 ${elapsedMs}ms", elapsedMs < 500)
    }

    @Test
    fun runOnIdleBeforeSetContentFailsFast() {
        val startMs = System.nanoTime() / 1_000_000L
        val error = assertThrows(IllegalStateException::class.java) { compose.runOnIdle {} }
        val elapsedMs = System.nanoTime() / 1_000_000L - startMs
        assertTrue(error.message.orEmpty().contains("无已注册的活跃 Compose 根"))
        assertTrue("预期 500ms 内快速失败，实际 ${elapsedMs}ms", elapsedMs < 500)
    }

    @Test
    fun awaitIdleBeforeSetContentFailsFast() {
        val startMs = System.nanoTime() / 1_000_000L
        val error =
            assertThrows(IllegalStateException::class.java) { runBlocking { compose.awaitIdle() } }
        val elapsedMs = System.nanoTime() / 1_000_000L - startMs
        assertTrue(error.message.orEmpty().contains("无已注册的活跃 Compose 根"))
        assertTrue("预期 500ms 内快速失败，实际 ${elapsedMs}ms", elapsedMs < 500)
    }

    @Test
    fun advanceUiSkipsTrailingWaitWhenRootDetachesMidAdvance() {
        var detached = false
        compose.mainClock.autoAdvance = false
        compose.setContent {
            DisposableEffect(Unit) { onDispose { detached = true } }
            LaunchedEffect(Unit) {
                delay(16)
                compose.activity.findViewById<ViewGroup>(android.R.id.content).removeAllViews()
            }
            Box(Modifier.size(1.dp))
        }
        compose.waitForIdle()

        val startMs = System.nanoTime() / 1_000_000L
        advanceUi(60)
        val elapsedMs = System.nanoTime() / 1_000_000L - startMs

        assertTrue("预期 Compose 根在 advanceUi 途中已卸下", detached)
        assertTrue("预期根卸下后跳过尾部等待并在 500ms 内返回，实际 ${elapsedMs}ms", elapsedMs < 500)
        assertThrows(IllegalStateException::class.java) { compose.waitForIdle() }
    }

    @Test
    fun waitForIdleAndAdvanceUiSucceedAfterSetContent() {
        compose.setContent { Box(Modifier.size(1.dp)) }
        compose.waitForIdle()
        runBlocking { compose.awaitIdle() }
        compose.runOnIdle {}
        advanceUi(16)
    }
}
