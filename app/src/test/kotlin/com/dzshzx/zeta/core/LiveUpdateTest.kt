package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class LiveUpdateTest {
    private fun live(
        key: String = "a",
        text: String = "正在思考",
        kind: StepKind = StepKind.THINKING,
    ) = LiveStatus(key, "对话", text, kind, startedAt = 100L)

    @Test
    fun statusText() {
        val status =
            LiveUpdate.status(
                key = "s1",
                modelLabel = "Claude Sonnet 4.5",
                harness = Harnesses.CLAUDE,
                step = Step("运行 ls", StepKind.TOOL),
                startedAt = 42,
            )
        assertEquals("s1", status.key)
        assertEquals("Claude Sonnet 4.5", status.title)
        assertEquals("运行 ls", status.text)
        assertEquals("执行中", status.short)
        assertEquals(42L, status.startedAt)

        val multi =
            LiveUpdate.status(
                key = "s1",
                modelLabel = "Claude Sonnet 4.5",
                step = Step("运行 ls", StepKind.TOOL),
                startedAt = 42,
                runningCount = 3,
            )
        assertEquals("3 个任务运行中", multi.title)
        assertEquals("运行 ls", multi.text)
    }

    @Test
    fun resolveRunTitleFollowsFourTierHierarchyAndSafeTruncates() {
        assertEquals(
            "每日早报",
            LiveUpdate.resolveRunTitle(
                scheduleName = "每日早报",
                modelLabel = "Claude Sonnet 4.5",
                harness = Harnesses.CLAUDE,
            ),
        )
        assertEquals(
            "Opus 4.6",
            LiveUpdate.resolveRunTitle(
                scheduleName = null,
                modelLabel = "Opus 4.6",
                harness = Harnesses.CLAUDE,
            ),
        )
        assertEquals(
            "Claude",
            LiveUpdate.resolveRunTitle(
                scheduleName = null,
                modelLabel = "",
                harness = Harnesses.CLAUDE,
            ),
        )
        assertEquals(
            "Zeta",
            LiveUpdate.resolveRunTitle(
                scheduleName = null,
                modelLabel = "",
                harness = "",
            ),
        )

        val longEmoji = "🚀".repeat(30)
        val truncated = LiveUpdate.safeTruncate(longEmoji, LiveUpdate.MAX_TITLE_CHARS)
        assertEquals(LiveUpdate.MAX_TITLE_CHARS, truncated.codePointCount(0, truncated.length))
        assertTrue(truncated.endsWith("…"))

        assertEquals(
            "claude-sonnet-4-5",
            LiveUpdate.compactModelLabel("", reportedModel = "claude-sonnet-4-5-20250929"),
        )
        assertEquals("", LiveUpdate.compactModelLabel("default", reportedModel = "default"))
    }

    @Test
    fun shortTextsFitTheChip() {
        for (kind in StepKind.entries) assertTrue(
            kind.name,
            kind.short.isNotBlank() && kind.short.length <= 3,
        )
        assertEquals("待确认", StepKind.CONFIRMING.short)
        assertEquals("操作中", StepKind.PHONE.short)
    }

    @Test
    fun onlyStepChangesAreMinor() {
        val base = live()
        assertTrue(LiveUpdate.minorChange(base, live(text = "运行 ls", kind = StepKind.TOOL)))
        assertFalse(LiveUpdate.minorChange(base, live(key = "b")))
        assertFalse(LiveUpdate.minorChange(base, base.copy(startedAt = 200L)))
        assertFalse(LiveUpdate.minorChange(base, live(text = "需要你确认", kind = StepKind.CONFIRMING)))
        assertFalse(LiveUpdate.minorChange(live(text = "已暂停", kind = StepKind.PAUSED), base))
    }

    @Test
    fun throttleHoldsMinorChangesAndSendsLatest() {
        val throttle =
            Throttle<String>(intervalMs = 2_000) { old, new -> old.first() == new.first() }
        assertEquals("a1", throttle.offer("a1", now = 0))
        assertNull(throttle.offer("a1", now = 100))
        assertNull(throttle.dueIn(100))
        assertNull(throttle.offer("a2", now = 500))
        assertNull(throttle.offer("a3", now = 900))
        assertEquals(1_100L, throttle.dueIn(900))
        assertNull(throttle.poll(now = 1_999))
        assertEquals("a3", throttle.poll(now = 2_000))
        assertEquals("a3", throttle.published)
        assertNull(throttle.poll(now = 3_000))
        assertEquals("a4", throttle.offer("a4", now = 4_000))
    }

    @Test
    fun throttlePassesUrgentChangesAndDropsSuperseded() {
        val throttle =
            Throttle<String>(intervalMs = 2_000) { old, new -> old.first() == new.first() }
        throttle.offer("a1", now = 0)
        assertNull(throttle.offer("a2", now = 100))
        assertEquals("b1", throttle.offer("b1", now = 200))
        assertNull(throttle.dueIn(200))
        assertNull(throttle.poll(now = 5_000))
        assertNull(throttle.offer("b2", now = 300))
        assertNull(throttle.offer("b1", now = 400))
        assertNull(throttle.poll(now = 5_000))
    }
}
