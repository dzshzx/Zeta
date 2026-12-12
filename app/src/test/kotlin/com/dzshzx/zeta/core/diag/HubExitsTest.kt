package com.dzshzx.zeta.core.diag

import com.dzshzx.zeta.core.withTestDir
import java.io.File
import java.time.ZoneOffset
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class HubExitsTest {
    private fun exit(code: Int?, byZeta: Boolean = false, stderr: String = "", at: Long = 1L) =
        HubExit(
            at = at,
            pid = 42L,
            uptimeMs = 1_500L,
            exitCode = code,
            killedByZeta = byZeta,
            started = true,
            reason = "",
            stderr = stderr,
        )

    @Test
    fun exitKindsTellSignalPanicErrorAndCleanApart() {
        assertEquals(HubExitKind.Signal, exit(137).kind)
        assertEquals(9, exit(137).signal)
        assertEquals(15, exit(143).signal)
        assertNull(exit(2).signal)
        assertEquals(HubExitKind.GoPanic, exit(2, stderr = "x\npanic: boom\ngoroutine 1").kind)
        assertEquals(
            HubExitKind.GoPanic,
            exit(2, stderr = "fatal error: concurrent map writes").kind,
        )
        assertEquals(HubExitKind.GoPanic, exit(134, stderr = "panic: boom").kind)
        assertEquals(HubExitKind.Signal, exit(137, stderr = "panic: boom").kind)
        assertEquals(HubExitKind.Error, exit(1, stderr = "zeta-hub: read stdin: EOF").kind)
        assertEquals(HubExitKind.Clean, exit(0).kind)
        assertEquals(HubExitKind.KilledByZeta, exit(143, byZeta = true).kind)
        assertEquals(HubExitKind.Unknown, exit(null).kind)
        assertEquals("被信号 9（SIGKILL）结束", HubExits.cause(exit(137)))
    }

    @Test
    fun stderrExcerptKeepsWholePanicBlockOrTheTail() {
        val noise = (1..100).map { "log line $it" }
        val stack = listOf("panic: boom", "", "goroutine 1 [running]:", "main.main()", "\t/a.go:3")
        val withPanic = HubExits.stderrExcerpt(noise + stack)
        assertEquals(stack.joinToString("\n"), withPanic)
        assertEquals("panic: boom", HubExits.reason(noise + stack, "\t/a.go:3"))

        val tail = HubExits.stderrExcerpt(noise + listOf("", ""))
        assertEquals((61..100).joinToString("\n") { "log line $it" }, tail)
        assertEquals("log line 100", HubExits.reason(noise, "log line 100"))

        val huge = HubExits.stderrExcerpt(listOf("x".repeat(HubExits.MAX_CHARS + 10)))
        assertTrue(huge.startsWith("…\n"))
        assertTrue(huge.length <= HubExits.MAX_CHARS + 2)
    }

    @Test
    fun durationIsShortAndReadable() {
        assertEquals("800毫秒", HubExits.duration(800))
        assertEquals("59秒", HubExits.duration(59_999))
        assertEquals("3分12秒", HubExits.duration(192_000))
        assertEquals("2时3分", HubExits.duration((2 * 3600 + 3 * 60) * 1000L))
        assertEquals("1天2时", HubExits.duration((86400 + 2 * 3600) * 1000L))
    }

    @Test
    fun countsSurviveAReopenAndOnlyRecentAreKept() {
        withTestDir("hub-exits") { dir ->
            val file = File(dir, "diag/hub-exits.json")
            val log = HubExitLog(file)
            repeat(HubExitLog.KEEP + 5) { log.record(exit(137, at = 1_000L + it)) }
            assertEquals(1, log.failed(exit(1, at = 1_100L)))
            val reopened = HubExitLog(file)
            val state = reopened.snapshot()
            assertEquals(HubExitLog.KEEP + 6, state.exits)
            assertEquals(1, state.failures)
            assertEquals(1_000L, state.since)
            assertEquals(HubExitLog.KEEP, state.recent.size)
            assertEquals(1_006L, state.recent.first().at)
            assertEquals(HubExitLog.KEEP + 7, reopened.record(exit(2, at = 9_999L)))
            assertEquals(2, reopened.failed(exit(1, at = 10_000L)))
            reopened.stable()
            assertEquals(0, HubExitLog(file).snapshot().failures)
            assertFalse(File(dir, "diag/hub-exits.json.tmp").exists())
        }
    }

    @Test
    fun attachReadsTheFileWrittenBefore() {
        withTestDir("hub-exits") { dir ->
            val file = File(dir, "hub-exits.json")
            HubExitLog(file).record(exit(137))
            val shared = HubExitLog()
            assertEquals(0, shared.snapshot().exits)
            shared.attach(file)
            assertEquals(1, shared.snapshot().exits)
            assertEquals(2, shared.record(exit(0)))
        }
    }

    @Test
    fun exportTextListsNewestFirstWithCounts() {
        val state =
            HubExitState(
                exits = 2,
                failures = 1,
                since = 0L,
                recent =
                    listOf(
                        exit(137, at = 0L),
                        exit(2, stderr = "panic: boom", at = 60_000L).copy(reason = "panic: boom"),
                    ),
            )
        val text = HubExits.exportText(state, ZoneOffset.UTC)
        assertTrue(text, text.contains("累计退出：2 次"))
        assertTrue(text, text.contains("连续启动失败：1 次"))
        val panic = text.indexOf("== 1970-01-01 00:01:00 · Go 崩溃（退出码 2）")
        val killed = text.indexOf("== 1970-01-01 00:00:00 · 被信号 9（SIGKILL）结束")
        assertTrue(text, panic in 0 until killed)
    }

    @Test
    fun startsGiveTheObservationWindowEvenWithoutExits() {
        val log = HubExitLog()
        assertNull(log.running())
        assertEquals(1, log.started(pid = 42L, at = 1_000L))
        assertEquals(HubRun(42L, 1_000L), log.running())
        val text =
            HubExits.exportText(log.snapshot(), ZoneOffset.UTC, log.running(), now = 3_601_000L)
        assertTrue(text, text.contains("累计启动：1 次"))
        assertTrue(text, text.contains("累计退出：0 次"))
        assertTrue(text, text.contains("自 1970-01-01 00:00:01 起（到导出时 1时0分）"))
        assertTrue(text, text.contains("现在：pid 42，已运行 1时0分"))

        log.record(exit(137, at = 4_000_000L))
        assertNull(log.running())
        assertTrue(HubExits.exportText(log.snapshot(), ZoneOffset.UTC).contains("现在：没在运行"))
        assertEquals(2, log.started(pid = 43L, at = 5_000_000L))
        val kept = HubExitLog.decode(HubExitLog.encode(log.snapshot()))
        assertEquals(2, kept.starts)
        assertEquals(1, kept.exits)
        assertEquals(1_000L, kept.since)
    }
}
