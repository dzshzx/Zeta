package com.dzshzx.zeta.ui.markdown

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ThinkingTailWindowTest {
    private fun sliceThinkingTail(text: String): String = ThinkingTailWindow().slice(text)

    @Test
    fun shortTextReturnsOriginalVerbatim() {
        val shortLines = (1..16).joinToString("\n") { "第 $it 行思考" }
        assertTrue(shortLines.length <= 1_600)
        assertEquals(shortLines, sliceThinkingTail(shortLines))

        val exactLimit = "a".repeat(1_600)
        assertEquals(exactLimit, sliceThinkingTail(exactLimit))
    }

    @Test
    fun prefersBlankLineInFirstHalfOfWindow() {
        val text = buildString {
            repeat(20) { i -> append("前文 $i\n") }
            // 20..35 共 16 行窗口，前半段包含空行 24
            repeat(4) { i -> append("段落甲 ${i + 20}\n") }
            append("\n")
            repeat(11) { i ->
                append("段落乙 ${i + 25}")
                if (i < 10) append('\n')
            }
        }
        val tail = sliceThinkingTail(text)
        assertTrue("应从窗口前半段空行之后开始，实际：\n$tail", tail.startsWith("段落乙 25\n"))
        assertTrue(tail.endsWith("段落乙 35"))
        assertFalse(tail.contains("段落甲 20"))
    }

    @Test
    fun repairsUnclosedBacktickAndTildeAndQuotedFences() {
        val backtick = buildString {
            append("前言\n")
            append("   ```kotlin\n")
            repeat(30) { i -> append("val x$i = $i\n") }
            append("```")
        }
        val backtickTail = sliceThinkingTail(backtick)
        assertTrue(
            "应保留缩进与语言补回围栏开行，实际：\n$backtickTail",
            backtickTail.startsWith("   ```kotlin\n"),
        )
        assertTrue(backtickTail.endsWith("```"))

        val tilde = buildString {
            append("前言\n")
            append("~~~~python\n")
            repeat(30) { i -> append("print($i)\n") }
            append("~~~~")
        }
        val tildeTail = sliceThinkingTail(tilde)
        assertTrue("应补回波浪线围栏开行，实际：\n$tildeTail", tildeTail.startsWith("~~~~python\n"))

        val quoted = buildString {
            append("> 前言\n")
            append("> ```rust\n")
            repeat(30) { i -> append("> let v$i = $i;\n") }
            append("> ```")
        }
        val quotedTail = sliceThinkingTail(quoted)
        assertTrue("引用内围栏应补回引用前缀与开行，实际：\n$quotedTail", quotedTail.startsWith("> ```rust\n"))
        assertTrue(quotedTail.endsWith("> ```"))
    }

    @Test
    fun downgradesMermaidAndCarouselFencesBothAtHeadAndInsideWindow() {
        val cutInsideMermaid = buildString {
            append("开头\n")
            append("```Mermaid\n")
            repeat(30) { i -> append("A$i --> B$i\n") }
            append("```")
        }
        val insideMermaidTail = sliceThinkingTail(cutInsideMermaid)
        assertTrue(
            "截点在 mermaid 内应补回无语言纯围栏，实际：\n$insideMermaidTail",
            insideMermaidTail.startsWith("```\n"),
        )
        assertFalse(insideMermaidTail.contains("Mermaid", ignoreCase = true))

        val mermaidInsideWindow = buildString {
            repeat(25) { i -> append("前置说明 $i\n") }
            append("```mermaid\n")
            append("graph TD\nA --> B\n")
            append("```\n")
            append("收尾说明")
        }
        val innerMermaidTail = sliceThinkingTail(mermaidInsideWindow)
        assertFalse(
            "窗口内打开并闭合的 mermaid 围栏应降级语言标头，实际：\n$innerMermaidTail",
            innerMermaidTail.contains("mermaid", ignoreCase = true),
        )
        assertTrue(innerMermaidTail.contains("```\ngraph TD\nA --> B\n```"))

        val carouselNested = buildString {
            repeat(25) { i -> append("前置说明 $i\n") }
            append("````CAROUSEL\n")
            append("slide 1\n")
            append("```kotlin\nval a = 1\n```\n")
            append("````\n")
            append("总结")
        }
        val carouselTail = sliceThinkingTail(carouselNested)
        assertFalse(
            "窗口内嵌套 carousel 围栏应降级语言标头，实际：\n$carouselTail",
            carouselTail.contains("carousel", ignoreCase = true),
        )
        assertTrue(carouselTail.contains("````\nslide 1\n"))
        assertTrue(carouselTail.contains("```kotlin\nval a = 1\n```"))
    }

    @Test
    fun backtracksMathBlocksWithinLimitAndFallsBackWhenOversized() {
        val smallDollar = buildString {
            repeat(20) { i -> append("说明行 $i\n") }
            append("$$\n")
            repeat(12) { i -> append("a_$i = b_$i\n") }
            append("$$\n")
            repeat(5) { i ->
                append("后续行 $i")
                if (i < 4) append('\n')
            }
        }
        val dollarTail = sliceThinkingTail(smallDollar)
        assertTrue("安全上限内的 $$ 块应回溯到开定界符，实际：\n$dollarTail", dollarTail.startsWith("$$\na_0 = b_0"))

        val smallBracket = buildString {
            repeat(20) { i -> append("说明行 $i\n") }
            append("\\[\n")
            repeat(12) { i -> append("x_$i = y_$i\n") }
            append("\\]\n")
            repeat(5) { i ->
                append("后续行 $i")
                if (i < 4) append('\n')
            }
        }
        val bracketTail = sliceThinkingTail(smallBracket)
        assertTrue(
            "安全上限内的 \\[ 块应回溯到开定界符，实际：\n$bracketTail",
            bracketTail.startsWith("\\[\nx_0 = y_0"),
        )

        val hugeDollar = buildString {
            append("前缀\n$$\n")
            repeat(40) { i -> append("term_$i + term_${i + 1}\n") }
            append("$$")
        }
        val hugeTail = sliceThinkingTail(hugeDollar)
        assertFalse("超限公式不应输出残缺开定界符", hugeTail.contains("$$"))
        assertTrue("超限公式应保留纯文本尾部", hugeTail.contains("term_39 + term_40"))

        val hugeDollarThenProse = buildString {
            append("前缀\n$$\n")
            repeat(40) { i -> append("term_$i + term_${i + 1}\n") }
            append("$$\n结论甲\n结论乙")
        }
        val hugeAfterTail = sliceThinkingTail(hugeDollarThenProse)
        assertEquals("结论甲\n结论乙", hugeAfterTail)
    }

    @Test
    fun singleLongLineTruncatesSafelyWithoutSplittingSurrogatePair() {
        val longEmoji = "😀".repeat(1_200)
        val tail = sliceThinkingTail(longEmoji)
        assertTrue("超长单行应截断到 <= 1400 字符，实际 ${tail.length}", tail.length <= 1_400)
        assertFalse("首字符不能是孤立低代理码元", Character.isLowSurrogate(tail.first()))
        assertFalse("末字符不能是孤立高代理码元", Character.isHighSurrogate(tail.last()))
        assertEquals(0, tail.length % 2)
        assertTrue(longEmoji.endsWith(tail))
    }

    @Test
    fun incrementalAppendMatchesStatelessAndResetsOnMutationOrShrink() {
        val window = ThinkingTailWindow()
        val builder = StringBuilder()
        val lines = buildList {
            repeat(12) { i -> add("第 $i 行普通思考\n") }
            add("```kotlin\n")
            repeat(15) { i -> add("val item$i = $i\n") }
            add("```\n")
            add("$$\n")
            repeat(5) { i -> add("f($i) = $i\n") }
            add("$$\n")
            repeat(10) { i -> add("末尾分析 $i\n") }
        }
        for (chunk in lines) {
            builder.append(chunk)
            val current = builder.toString()
            assertEquals(sliceThinkingTail(current), window.slice(current))
        }

        // 缩短回短文本并重置
        val shortText = "重新开始思考"
        assertEquals(shortText, window.slice(shortText))

        // 替换为另一段等长以上的长文本（中间状态不同）
        val replaced = buildString {
            append("新的开头\n```mermaid\n")
            repeat(30) { i -> append("N$i --> M$i\n") }
            append("```\n结束")
        }
        assertEquals(sliceThinkingTail(replaced), window.slice(replaced))

        // 原地修改中间字符（长度更长但抽样指纹变更）
        val mutated = "替换头部的文本!" + replaced.substring(4)
        assertEquals(sliceThinkingTail(mutated), window.slice(mutated))
    }

    @Test
    fun longTailLineCheckpointHandlesAppendsMidLineNewlineMutationAndShortSwitch() {
        val window = ThinkingTailWindow()
        val prefix = "a\n".repeat(16)
        // 先触发长单行检查点（>= 256 字符）并增量追加，再在中段原地插入换行且保持首尾 16 字符不变
        val step1 = prefix + "x".repeat(300)
        assertEquals(sliceThinkingTail(step1), window.slice(step1))
        val step2 = step1 + "y".repeat(200)
        assertEquals(sliceThinkingTail(step2), window.slice(step2))
        val midMutated =
            prefix + "x".repeat(16) + "z\n".repeat(134) + "x".repeat(16) + "y".repeat(200)
        assertEquals(sliceThinkingTail(midMutated), window.slice(midMutated))

        // 从「短长度多行」切到「更长但单行」的短文本应清空旧状态，随后再切长文本结果须与无状态一致
        val w2 = ThinkingTailWindow()
        val multiShort = "a\n".repeat(16) + "x".repeat(100)
        assertEquals(sliceThinkingTail(multiShort), w2.slice(multiShort))
        val longerSingleShort = "b".repeat(400)
        assertEquals(longerSingleShort, w2.slice(longerSingleShort))
        val nextLong = "c\n".repeat(20) + "tail"
        assertEquals(sliceThinkingTail(nextLong), w2.slice(nextLong))
    }

    @Test
    fun mathCloseSkipsFencedDollarsQuotedFenceStopsOnUnquotedLineAndCrlfFallbackHasNoStrayCr() {
        // 块公式内嵌围栏里的 $$ 不应被当成公式闭定界符（使截点落在围栏前两行）
        val mathWithFence = buildString {
            append("$$\n")
            repeat(25) { i -> append("line_$i = $i\n") }
            append("```kotlin\n")
            append("val s = \"\$\$\"\n")
            append("```\n")
            repeat(10) { i -> append("after_$i = $i\n") }
        }
        val mathTail = sliceThinkingTail(mathWithFence)
        assertFalse(
            "不应把围栏内 $$ 误判闭合后补出空 kotlin 围栏：\n$mathTail",
            mathTail.startsWith("```kotlin\n```"),
        )
        assertTrue(mathTail.contains("line_24 = 24"))
        assertTrue(mathTail.contains("after_9 = 9"))

        // 引用块内围栏遇到无 `>` 的非空正文行即终止，不再为后续正文补 `> ```kotlin`
        val quotedBroken = buildString {
            append("> ```kotlin\n")
            append("> val x = 1\n")
            repeat(22) { i -> append("正常思考第 $i 行\n") }
        }
        val quoteTail = sliceThinkingTail(quotedBroken)
        assertFalse("脱离引用块后不应再补引用围栏：\n$quoteTail", quoteTail.startsWith("> ```"))
        assertTrue(quoteTail.contains("正常思考第 21 行"))

        // CRLF 块公式回退剥离孤立 $$ 行后不残留尾随 \r
        val crlfMath = buildString {
            append("$$\r\n")
            repeat(30) { i -> append("expr_$i = $i\r\n") }
            append("$$\r\n")
        }
        val crlfTail = sliceThinkingTail(crlfMath)
        assertFalse("剥离 CRLF 闭定界符后不应残留尾随 \\r", crlfTail.endsWith('\r'))
        assertTrue(crlfTail.contains("expr_29 = 29"))
    }
}
