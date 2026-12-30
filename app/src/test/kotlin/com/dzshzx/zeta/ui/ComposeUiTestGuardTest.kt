package com.dzshzx.zeta.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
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
    fun waitForIdleAndAdvanceUiSucceedAfterSetContent() {
        compose.setContent { Box(Modifier.size(1.dp)) }
        compose.waitForIdle()
        compose.runOnIdle {}
        advanceUi(16)
    }
}
