package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Test

/** 中枢没推条目的对话一轮答完时补最终回答（[withFinalAnswer]）：只换推来的、还在出字的那段，出完字的回答不换。 */
class FinalAnswerTest {
    private fun answers(items: List<ChatItem>) =
        items.filterIsInstance<AnswerItem>().map { it.text to it.streaming }

    @Test
    fun streamingPartIsCompletedInPlace() {
        val items = listOf(AnswerItem("a1", "第一", streaming = true))
        val next = withFinalAnswer(items, "第一轮回答")
        assertEquals(listOf("第一轮回答" to false), answers(next))
        assertEquals("a1", next.single().id)
    }

    @Test
    fun finishedAnswerOfThePreviousTurnIsKeptWhenTheNextStartsWithIt() {
        val items = listOf(AnswerItem("a1", "好的。", streaming = false))
        val next = withFinalAnswer(items, "好的。已经改完了。")
        assertEquals(listOf("好的。" to false, "好的。已经改完了。" to false), answers(next))
    }

    @Test
    fun streamingPartOfAnotherSegmentIsSettledAndTheAnswerAppended() {
        val items = listOf(AnswerItem("a1", "我先看看文", streaming = true))
        val next = withFinalAnswer(items, "改完了。")
        assertEquals(listOf("我先看看文" to false, "改完了。" to false), answers(next))
    }

    @Test
    fun sameFinishedAnswerIsNotAddedTwice() {
        val pushed = listOf(AnswerItem("a1", "第一轮回答", streaming = false))
        assertSame(pushed, withFinalAnswer(pushed, "第一轮回答"))
        val added = withFinalAnswer(emptyList(), "第一轮回答")
        assertSame(added, withFinalAnswer(added, "第一轮回答"))
    }

    @Test
    fun eachTurnsAnswerIsAppendedAfterTheLast() {
        val first = withFinalAnswer(listOf(UserItem("u1", "一")), "第一轮回答")
        val second = withFinalAnswer(first, "第一轮回答，再加一句")
        assertEquals(listOf("第一轮回答" to false, "第一轮回答，再加一句" to false), answers(second))
    }
}
