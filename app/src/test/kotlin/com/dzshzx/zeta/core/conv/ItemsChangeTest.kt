package com.dzshzx.zeta.core.conv

import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import kotlin.random.Random
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test

class ItemsChangeTest {
    private fun append(at: Int, id: String, step: String = "") =
        ItemsChange(false, at, 0, emptyList(), append = ItemAppend(id, step, "x"))

    @Test
    fun textAppendsPreserveEmptyAndSplitSurrogateChunks() {
        var items: List<ChatItem> = listOf(AnswerItem("a", "", true))
        for (part in listOf("", "a", "中文", "\uD83D", "\uDE00", "", "e\u0301")) {
            val change = ItemsChange(false, 0, 0, emptyList(), ItemAppend("a", text = part))
            items = checkNotNull(change.applyTo(items))
        }
        assertEquals("a中文😀e\u0301", (items.single() as AnswerItem).text)
    }

    @Test
    fun consecutiveAppendsShareTheOriginalHistoryWithoutChaining() {
        val history = List(512) { UserItem("u$it", "问题") }
        val original = history + AnswerItem("a", "", streaming = true)
        val change = append(history.size, "a")
        val first = checkNotNull(change.applyTo(original))
        var current = first
        repeat(2_000) { current = checkNotNull(change.applyTo(current)) }

        assertEquals(history.size, current.singleChangeFrom(original))
        assertEquals(history.size, current.singleChangeFrom(first))
        assertEquals(-1, current.singleChangeFrom(original.toList()))
        assertSame(original.first(), current.first())
        assertEquals("", (original.last() as AnswerItem).text)
        assertEquals("x", (first.last() as AnswerItem).text)
        assertEquals("x".repeat(2_001), (current.last() as AnswerItem).text)
        assertNotEquals(current, first)
        assertEquals(first, change.applyTo(original))
    }

    @Test
    fun alternatingPositionsAndSplicesMatchFlatSnapshots() {
        val random = Random(426)
        val original =
            List<ChatItem>(32) {
                if (it % 2 == 0) AnswerItem("a$it", "", true) else ThoughtItem("t$it", "", true)
            }
        val left = checkNotNull(append(0, "a0").applyTo(original))
        val right = checkNotNull(append(1, "t1").applyTo(original))
        assertEquals(-1, left.singleChangeFrom(right))
        assertNotEquals(left, right)

        var items = original
        val expected = original.toMutableList()
        repeat(250) {
            val at = random.nextInt(items.size)
            val old = expected[at]
            val before = items
            items = checkNotNull(append(at, old.id).applyTo(items))
            expected[at] =
                when (old) {
                    is AnswerItem -> old.copy(text = old.text + "x")
                    is ThoughtItem -> old.copy(text = old.text + "x")
                    else -> error("意料外的条目")
                }
            assertEquals(old, before[at])
            assertEquals(expected, items)
            assertEquals(items, expected)
            assertEquals(expected.hashCode(), items.hashCode())
        }
        val user = UserItem("u", "插入")
        val splice = ItemsChange(false, 4, 2, listOf(user))
        assertEquals(expected.take(4) + user + expected.drop(6), splice.applyTo(items))
        assertNull(append(0, "错误的标识").applyTo(items))
        assertNull(append(items.size, "a0").applyTo(items))
    }

    @Test
    fun thinkingAndSingleStepPatchesShareButBatchPatchesKeepTheirOrder() {
        val steps = List(20) { ThinkingStep("s$it", "", running = true, seconds = null) }
        val work = WorkItem("w", steps)
        val original = listOf(work)
        val first = checkNotNull(append(0, "w", "s9").applyTo(original))
        val next = checkNotNull(append(0, "w", "s9").applyTo(first))
        val thinking = (next.single() as WorkItem).steps
        assertEquals(9, thinking.singleChangeFrom(steps))
        assertEquals("xx", (thinking[9] as ThinkingStep).text)
        assertEquals("", steps[9].text)
        assertNull(append(0, "w", "缺失").applyTo(next))

        fun patch(sp: StepPatch) = ItemsChange(false, 0, 0, emptyList(), stepPatch = sp)
        val done = steps[9].copy(text = "最终", running = false, seconds = 1)
        val update = StepPatchUpdate(9, done)
        val finished = checkNotNull(patch(StepPatch("w", listOf(update))).applyTo(next))
        val finishedSteps = (finished.single() as WorkItem).steps
        assertEquals(0, finished.singleChangeFrom(first))
        assertEquals(9, finishedSteps.singleChangeFrom(thinking))
        assertSame(done, finishedSteps[9])

        val more = ThinkingStep("s20", "新步骤", running = true, seconds = null)
        val batch = StepPatch("w", listOf(StepPatchUpdate(9, steps[9]), update), listOf(more))
        val result = checkNotNull(patch(batch).applyTo(finished))
        assertEquals(finishedSteps + more, (result.single() as WorkItem).steps)
        assertNull(patch(batch.copy(id = "错误的工作组")).applyTo(next))
        assertNull(
            patch(batch.copy(updates = listOf(update.copy(index = steps.size)))).applyTo(next),
        )
    }
}
