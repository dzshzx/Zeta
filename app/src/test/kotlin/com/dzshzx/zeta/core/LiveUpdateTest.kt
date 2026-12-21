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
                title = "修复登录页崩溃",
                step = Step("运行 ls", StepKind.TOOL),
                startedAt = 42,
            )
        assertEquals("s1", status.key)
        assertEquals("修复登录页崩溃", status.title)
        assertEquals("运行 ls", status.text)
        assertEquals("执行中", status.short)
        assertEquals(42L, status.startedAt)

        val multi =
            LiveUpdate.status(
                key = "s1",
                title = "修复登录页崩溃",
                step = Step("运行 ls", StepKind.TOOL),
                startedAt = 42,
                runningCount = 3,
            )
        assertEquals("修复登录页崩溃 · 共 3 个进行中", multi.title)
        assertEquals("运行 ls", multi.text)

        val longMulti =
            LiveUpdate.status(
                key = "s2",
                title = "这是一段超过十六个字的很长很长的对话标题测试",
                step = Step("运行 ls", StepKind.TOOL),
                startedAt = 42,
                runningCount = 2,
            )
        assertTrue(longMulti.title.endsWith(" · 共 2 个进行中"))
        assertTrue(longMulti.title.startsWith("这是一段超过十六个字的很长很长…"))
    }

    @Test
    fun resolveRunTitlePrefersScheduleThenConversationTitleAndSafeTruncates() {
        assertEquals(
            "每日早报",
            LiveUpdate.resolveRunTitle(
                title = "随便问问",
                scheduleName = "每日早报",
            ),
        )
        assertEquals(
            "排查构建超时",
            LiveUpdate.resolveRunTitle(
                title = "排查构建超时",
                scheduleName = null,
            ),
        )
        assertEquals(
            "新对话",
            LiveUpdate.resolveRunTitle(
                title = "   ",
                scheduleName = null,
            ),
        )

        val longEmoji = "🚀".repeat(30)
        val truncated = LiveUpdate.safeTruncate(longEmoji, LiveUpdate.MAX_TITLE_CHARS)
        assertEquals(LiveUpdate.MAX_TITLE_CHARS, truncated.codePointCount(0, truncated.length))
        assertTrue(truncated.endsWith("…"))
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
