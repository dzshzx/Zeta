package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.ui.markdown.StreamingGfmParserSession
import com.dzshzx.zeta.ui.markdown.TestInlineStyle
import com.dzshzx.zeta.ui.markdown.findOccurrences
import com.dzshzx.zeta.ui.markdown.findSegments
import com.dzshzx.zeta.ui.markdown.staticMarkdownDocumentCache
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

class ChatFindTest {
    @Test
    fun occurrencesIgnoreCaseAndDoNotOverlap() {
        assertEquals(listOf(0..4, 6..10, 12..16), findOccurrences("Hello hello HELLO", "hello"))
        assertEquals(listOf(0..1, 2..3), findOccurrences("aaaaa", "aa"))
        assertEquals(listOf(1..1, 2..2), findOccurrences("今天天气", "天"))
        assertEquals(emptyList<IntRange>(), findOccurrences("abc", ""))
        assertEquals(emptyList<IntRange>(), findOccurrences("ab", "abc"))
    }

    @Test
    fun matchesFollowSegmentOrder() {
        val segments =
            listOf(
                FindSegment("u1", 0, "查一下 Zeta 的日志"),
                FindSegment("a1", 0, "zeta 的日志在这里"),
                FindSegment("a1", 12, "没有别的 ZETA"),
            )
        assertEquals(
            listOf(FindMatch("u1", 0, 4, 8), FindMatch("a1", 0, 0, 4), FindMatch("a1", 12, 5, 9)),
            ChatFind.matches(segments, ChatFind.normalize("  zeta ")),
        )
        assertEquals(emptyList<FindMatch>(), ChatFind.matches(segments, ""))
    }

    @Test
    fun stepWrapsAround() {
        assertEquals(0, ChatFind.step(2, 3, 1))
        assertEquals(2, ChatFind.step(0, 3, -1))
        assertEquals(1, ChatFind.step(0, 3, 1))
        assertEquals(-1, ChatFind.step(0, 0, 1))
    }

    @Test
    fun reselectKeepsPlace() {
        val order = mapOf("u1" to 0, "a1" to 1, "u2" to 2, "a2" to 3)
        val matches =
            listOf(FindMatch("u1", 0, 0, 2), FindMatch("a1", 5, 3, 5), FindMatch("a2", 0, 1, 3))
        assertEquals(2, ChatFind.reselect(null, matches, order))
        assertEquals(1, ChatFind.reselect(FindMatch("a1", 5, 3, 5), matches, order))
        val longer = listOf(FindMatch("u1", 0, 0, 3), FindMatch("a1", 5, 3, 6))
        assertEquals(1, ChatFind.reselect(FindMatch("a1", 5, 3, 5), longer, order))
        assertEquals(2, ChatFind.reselect(FindMatch("u2", 0, 0, 2), matches, order))
        assertEquals(1, ChatFind.reselect(FindMatch("a2", 0, 9, 11), longer, order))
        assertEquals(2, ChatFind.reselect(FindMatch("gone", 0, 0, 2), matches, order))
        assertEquals(-1, ChatFind.reselect(FindMatch("u1", 0, 0, 2), emptyList(), order))
    }

    @Test
    fun stateMovesAndCountsJumps() {
        val state = ChatFindState()
        val order = mapOf("u1" to 0, "a1" to 1)
        val matches = listOf(FindMatch("u1", 0, 0, 2), FindMatch("a1", 0, 3, 5))
        state.update("ab", matches, order)
        assertEquals(1, state.index)
        assertEquals(1, state.jumps)
        assertTrue(state.isCurrent("a1", 0, 3))
        state.update("ab", matches + FindMatch("a1", 9, 0, 2), order)
        assertEquals(1, state.index)
        assertEquals(1, state.jumps)
        state.next()
        assertEquals(2, state.index)
        state.next()
        assertEquals(0, state.index)
        state.previous()
        assertEquals(2, state.index)
        assertEquals(4, state.jumps)
        state.close()
        assertEquals(-1, state.index)
        assertEquals("", state.query)
    }

    @Test
    fun markdownSegmentsAreRenderedText() {
        val source =
            "# 标题\n\n**粗体** 和 [链接](https://example.com/zeta) 文字\n\n- 第一项\n- 第二项\n\n> 引用 zeta\n\n```\ncode zeta\n```\n\n| a | b |\n|---|---|\n| 1 | zeta |\n"
        val document =
            StreamingGfmParserSession()
                .parse(source, isComplete = true, style = TestInlineStyle)
                .document
        val texts = document.findSegments().map { it.second }
        assertEquals(
            listOf("标题", "粗体 和 链接 文字", "第一项", "第二项", "引用 zeta", "code zeta", "a", "b", "1", "zeta"),
            texts,
        )
        val offsets = document.findSegments().map { it.first }
        assertEquals(offsets.size, offsets.toSet().size)
        assertEquals(
            3,
            ChatFind.matches(
                    document.findSegments().map { FindSegment("a", it.first, it.second) },
                    "zeta",
                )
                .size,
        )
    }

    @Test
    fun findCrossesInlineCodeBoundaries() {
        val document =
            StreamingGfmParserSession()
                .parse(
                    "调用 `foo` 方法，配置：`key`=`val`，段首如下：\n\n`head` 结尾与 `a`·`b`",
                    isComplete = true,
                    style = TestInlineStyle,
                )
                .document
        val segments = document.findSegments().map { FindSegment("a", it.first, it.second) }
        assertEquals(
            listOf("调用 foo 方法，配置：key=val，段首如下：", "head 结尾与 a·b"),
            segments.map { it.text },
        )
        for (query in listOf("调用 foo", "foo 方法", "配置：key=val", "head 结尾", "a·b")) {
            val matches = ChatFind.matches(segments, query)
            assertEquals("跨行内代码查找 $query 应命中 1 次", 1, matches.size)
        }
    }

    @Test
    fun aPrependedPageKeepsTheCurrentMatch() {
        val state = ChatFindState()
        val order = mapOf("u1" to 0, "a1" to 1)
        val matches = listOf(FindMatch("u1", 0, 0, 2), FindMatch("a1", 0, 3, 5))
        state.update("ab", matches, order)
        assertEquals(1, state.index)
        assertEquals(1, state.jumps)
        val longerOrder = mapOf("p-u" to 0, "p-a" to 1, "u1" to 2, "a1" to 3)
        state.update(
            "ab",
            listOf(FindMatch("p-a", 0, 0, 2), FindMatch("p-a", 0, 7, 9)) + matches,
            longerOrder,
        )
        assertEquals(3, state.index)
        assertEquals(FindMatch("a1", 0, 3, 5), state.current)
        assertEquals(1, state.jumps)
        state.previous()
        state.previous()
        assertEquals(FindMatch("p-a", 0, 7, 9), state.current)
    }

    @Test
    fun answerSegmentsAreKeptPerMessage() {
        val segments = FindSegments(TestInlineStyle)
        val answer = AnswerItem("a1", "**粗体** findme 段落", streaming = false)
        val items =
            listOf(
                UserItem("u1", "问 findme"),
                answer,
                AnswerItem("a2", "还在写 findme", streaming = true),
            )
        val first = segments.of(items)
        assertEquals(listOf("u1", "a1"), first.map { it.itemId })
        assertEquals("粗体 findme 段落", first[1].text)
        assertNull(staticMarkdownDocumentCache.get(answer.text, TestInlineStyle))
        assertSame(first[1], segments.of(items)[1])
        val edited = listOf(items[0], answer.copy(text = "换了 findme"))
        assertEquals("换了 findme", segments.of(edited)[1].text)
    }

    @Test
    fun userSegmentsAreChunkedAndCachedPerMessage() {
        val segments = FindSegments(TestInlineStyle)
        val longText = (1..24).joinToString("\n") { i -> "第 $i 行提问内容 item_$i" }
        val user = UserItem("u-long", longText)
        val first = segments.of(listOf(user))
        assertTrue("长提问应拆成多段查找", first.size >= 2)
        assertEquals(0, first.first().block)
        assertTrue(first.last().block > 0)
        val second = segments.of(listOf(user))
        assertSame("原文未变时应命中 UserItem 分段缓存", first[0], second[0])
        val edited = segments.of(listOf(user.copy(text = "改短了")))
        assertEquals(1, edited.size)
        assertEquals("改短了", edited.single().text)
    }
}
