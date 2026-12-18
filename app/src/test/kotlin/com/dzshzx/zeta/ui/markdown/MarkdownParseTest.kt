package com.dzshzx.zeta.ui.markdown

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.style.TextDecoration
import com.dzshzx.zeta.ui.components.INLINE_CODE_TAG
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class MarkdownParseTest {
    private class Case(val source: String, val expected: String)

    @Before
    fun useFakeEngine() {
        MathTypesetter.engine = fakeMathEngine("x^2", "y")
    }

    @After
    fun restoreEngine() {
        MathTypesetter.engine = RaTeXMathEngine
    }

    private fun check(cases: List<Case>, complete: Boolean = true) {
        for (case in cases) {
            assertEquals(case.source, case.expected, describe(parseBlocks(case.source, complete)))
        }
    }

    @Test
    fun blockStructure() =
        check(
            listOf(
                Case("# 一\n## 二\n三\n===\n四\n---", "标题1\"一\", 标题2\"二\", 标题1\"三\", 标题2\"四\""),
                Case("```kotlin title\nval x = 1\n```", "代码(kotlin)\"val x = 1\""),
                Case("```\na\n\nb\n```", "代码(无)\"a\n\nb\""),
                Case("```\na\n  ```", "代码(无)\"a\""),
                Case("> ```\n> a\n> ```", "引用[代码(无)\"a\"]"),
                Case("> ```\n> ```", "引用[代码(无)\"\"]"),
                Case("- ```\n  a\n  ```", "无序[-:[代码(无)\"a\"]]"),
                Case("    code\n      more", "代码(无)\"code\n  more\""),
                Case("3. a\n4. b", "有序[3:[段落\"a\"], 4:[段落\"b\"]]"),
                Case("- a\n- b", "无序[-:[段落\"a\"], -:[段落\"b\"]]"),
                Case("- a\n\n- b", "无序(松散)[-:[段落\"a\"], -:[段落\"b\"]]"),
                Case("- a\n- b\n\n后文", "无序[-:[段落\"a\"], -:[段落\"b\"]], 段落\"后文\""),
                Case("- [x] 做完\n- [ ] 没做", "无序[-[x]:[段落\"做完\"], -[ ]:[段落\"没做\"]]"),
                Case("1. [X] 有序也认", "有序[1[x]:[段落\"有序也认\"]]"),
                Case("- 外\n  - 内", "无序[-:[段落\"外\", 无序[-:[段落\"内\"]]]]"),
                Case(
                    "| a | b | c |\n|:-|:-:|-:|\n| 1 | 2 |\n| 1 | 2 | 3 | 4 |",
                    "表格 对齐[左,中,右] 表头[\"a\",\"b\",\"c\"] 行[[\"1\",\"2\",\"\"], [\"1\",\"2\",\"3\"]]",
                ),
                Case("> [!WARNING]\n> 小心", "提示(Warning)[段落\"小心\"]"),
                Case("> [!tip]\n> 提示", "提示(Tip)[段落\"提示\"]"),
                Case("> 引用\n>\n> 第二段", "引用[段落\"引用\", 段落\"第二段\"]"),
                Case("***", "分隔线"),
                Case("<div>html</div>", "段落\"<div>html</div>\""),
                Case("[文档][1]\n\n[1]: https://x", "段落\"文档\""),
                Case("```kotlin\nval x", "代码(kotlin)\"val x\""),
                Case("", "（无块）"),
            ),
        )

    @Test
    fun formulas() =
        check(
            listOf(
                Case("\$\$x^2\$\$", "公式\"x^2\""),
                Case("\\[\nx^2\n\\]", "公式\"x^2\""),
                Case("说明：\n\$\$\na=b\n\$\$", "段落\"说明：\", 公式\"a=b\""),
                Case("\$\$\n- a\n= b\n\$\$", "公式\"- a\n= b\""),
                Case("\$\$\nx", "段落\"\$\$\nx\""),
                Case("\$\$ \$\$", "段落\"\$\$ \$\$\""),
                Case("\$\$\n\$\$", "段落\"\$\$\n\$\$\""),
                Case("\$\$\na\n```\n\$\$", "段落\"\$\$\na\", 代码(无)\"\$\$\""),
                Case("> \$\$\n> a\n> \$\$", "引用[公式\"a\"]"),
                Case("- \$\$\n  a\n  \$\$", "无序[-:[公式\"a\"]]"),
                Case("面积 \$\\pi r^2\$ 平方", "段落\"面积 \$\\pi r^2\$ 平方\" 公式=[\\pi r^2]"),
                Case("紧贴中文\$x\$字", "段落\"紧贴中文\$x\$字\" 公式=[x]"),
                Case("\$4 和 \$20", "段落\"\$4 和 \$20\""),
                Case("\$4-\$20", "段落\"\$4-\$20\""),
                Case("\$4 和 \$x\$", "段落\"\$4 和 \$x\$\" 公式=[x]"),
                Case("a\$x\$b", "段落\"a\$x\$b\""),
                Case("cost\$x\$ 后", "段落\"cost\$x\$ 后\""),
                Case("\$ x\$ 和", "段落\"\$ x\$ 和\""),
                Case("\\(x\\)", "段落\"\\(x\\)\" 公式=[x]"),
                Case("前 \\(x\\) 后", "段落\"前 \\(x\\) 后\" 公式=[x]"),
                Case("行内 \$\$c\$\$ 块", "段落\"行内 \$\$c\$\$ 块\" 公式=[c]"),
                Case("[价格 \$5\$](https://x)", "段落\"价格 \$5\$\""),
                Case("`\$x\$` 后", "段落\"\u00A0\$x\$\u00A0 后\""),
                Case("看 \\(y\\) 和 \$z\$", "段落\"看 \\(y\\) 和 \$z\$\" 公式=[z]"),
                Case("转义 \\\$5 和 \$6", "段落\"转义 \$5 和 \$6\""),
            ),
        )

    @Test
    fun formulaSourceKeepsDelimiters() {
        val failed = parseBlocks("\$\$x^2\$\$").single() as MarkdownMath
        assertEquals("x^2", failed.latex)
        assertEquals("\$\$x^2\$\$", failed.source)
        assertNull("排不了的公式没有排版结果", failed.layout)

        val display = parseBlocks("\\[\nx^2\n\\]").single() as MarkdownMath
        assertEquals("\\[\nx^2\n\\]", display.source)

        val multi = parseBlocks("> \$\$\n> a\n> b\n> \$\$").single() as MarkdownQuote
        val formula = multi.blocks.single() as MarkdownMath
        assertEquals("a\nb", formula.latex)
        assertEquals("\$\$\na\nb\n\$\$", formula.source)
    }

    @Test
    fun inlineFormulaSpacingAndPlaceholder() {
        val paragraph = parseBlocks("中\$x\$文 和 \$y_1\$ end").single() as MarkdownParagraph
        val (cjk, latin) = paragraph.maths
        assertTrue(cjk.padStart && cjk.padEnd)
        assertTrue(!latin.padStart && !latin.padEnd)
        assertEquals("\$x\$", paragraph.text.text.substring(cjk.start, cjk.end))
        val placeholders =
            paragraph.text.getStringAnnotations(0, paragraph.text.length).map { it.item }
        assertTrue("行内公式挂着占位键", cjk.id in placeholders && latin.id in placeholders)
    }

    @Test
    fun inlineText() =
        check(
            listOf(
                Case("第一行\n第二行", "段落\"第一行\n第二行\""),
                Case("硬换行  \n下一行", "段落\"硬换行\n下一行\""),
                Case("反斜杠\\\n下一行", "段落\"反斜杠\n下一行\""),
                Case("> 引用\n> 续行", "引用[段落\"引用\n续行\"]"),
                Case("- 项\n  续行", "无序[-:[段落\"项\n续行\"]]"),
                Case("\\*不是强调\\* \\_", "段落\"*不是强调* _\""),
                Case(
                    "&amp; &lt;b&gt; &#123; &#x1F600; &#0; &bogus; &copy;",
                    "段落\"& <b> { \uD83D\uDE00 &#0; &bogus; ©\"",
                ),
                Case("==高亮==", "段落\"==高亮==\""),
                Case("~/a 和 ~/b", "段落\"~/a 和 ~/b\""),
                Case("价格 * 2 * 3", "段落\"价格 * 2 * 3\""),
                Case("**加粗。**接下文", "段落\"加粗。接下文\""),
                Case("~~删掉。~~后面", "段落\"删掉。后面\""),
                Case(
                    "按 <kbd>Ctrl</kbd> 和 <KBD >S</kbd>",
                    "段落\"按 \u200B\u00A0Ctrl\u00A0 和 \u200B\u00A0S\u00A0\"",
                ),
                Case("落单 <kbd> 原样", "段落\"落单 <kbd> 原样\""),
                Case("a<br>b<BR />c", "段落\"a\nb\nc\""),
                Case("第一行<br>\n第二行", "段落\"第一行\n第二行\""),
                Case("a<br> b", "段落\"a\nb\""),
                Case("&abcdefghij; &hellip;", "段落\"&abcdefghij; …\""),
                Case("<span>x</span>", "段落\"<span>x</span>\""),
                Case("`` a `b` ``", "段落\"\u00A0a `b`\u00A0\""),
                Case("[文字 **粗**](https://a.b)", "段落\"文字 粗\""),
                Case("见 <https://q.r>", "段落\"见 https://q.r\""),
                Case("![替代](a.png) ![](https://x/i.png)", "段落\"替代 https://x/i.png\""),
                Case("[文档][1]", "段落\"[文档][1]\""),
            ),
        )

    @Test
    fun blockEndInlineCodeKeepsSymmetricPadding() {
        check(
            listOf(
                Case("### 改 `README.md`", "标题3\"改 \u200B\u00A0README.md\u00A0\""),
                Case("- 正式版 `assembleDebug`", "无序[-:[段落\"正式版 \u200B\u00A0assembleDebug\u00A0\"]]"),
                Case(
                    "| 文件 |\n| --- |\n| `README.md` |",
                    "表格 对齐[左] 表头[\"文件\"] 行[[\"\u00A0README.md\u00A0\"]]",
                ),
                Case("再用 `tools/gradle` 构建", "段落\"再用 \u200B\u00A0tools/gradle\u00A0 构建\""),
            ),
        )
        val heading = parseBlocks("### 改 `README.md`").single() as MarkdownHeading
        val code =
            heading.text.getStringAnnotations(INLINE_CODE_TAG, 0, heading.text.length).single()
        assertEquals("行内代码的注解应包含两端不间断空格留白", heading.text.length, code.end)
    }

    @Test
    fun inlineStyles() {
        val style = TestInlineStyle.copy(emphasisColor = Color.Green, codeColor = Color.Blue)
        val text =
            (StreamingGfmParserSession()
                    .parse("**粗** *斜* ~~删~~ `码` **加粗。**接", true, style)
                    .document
                    .blocks
                    .single() as MarkdownParagraph)
                .text
        fun spansAt(fragment: String) =
            text.spanStyles
                .filter { text.text.indexOf(fragment) in it.start until it.end }
                .map { it.item }
        assertTrue(
            spansAt("粗").any { it.fontWeight == ZetaFontWeight.Strong && it.color == Color.Green },
        )
        assertTrue(spansAt("斜").any { it.fontStyle == FontStyle.Italic })
        assertTrue(spansAt("删").any { it.textDecoration == TextDecoration.LineThrough })
        assertTrue(spansAt("码").any { it.color == Color.Blue })
        assertTrue(text.hasStringAnnotations(INLINE_CODE_TAG, 0, text.length))
        assertTrue("宽松配对的加粗", spansAt("加粗。").any { it.fontWeight == ZetaFontWeight.Strong })
        assertTrue(spansAt("接").none { it.fontWeight == ZetaFontWeight.Strong })
    }

    @Test
    fun linksOnlyWhenAllowed() {
        fun urls(source: String): List<String> {
            val text = (parseBlocks(source).single() as MarkdownParagraph).text
            return text.getLinkAnnotations(0, text.length).map {
                (it.item as LinkAnnotation.Url).url
            }
        }
        assertEquals(listOf("https://a.b/c"), urls("[x](https://a.b/c)"))
        assertEquals(listOf("https://a.b/c"), urls("[x](<https://a.b/c>)"))
        assertEquals(emptyList<String>(), urls("[x](javascript:alert(1))"))
        assertEquals(emptyList<String>(), urls("[x](a.png)"))
        assertEquals(listOf("https://www.x.com"), urls("看 www.x.com 吧"))
        assertEquals(listOf("https://x"), urls("[文档][1]\n\n[1]: https://x"))
        assertEquals(listOf("file:///a/b.go#L1"), urls("[f](file:///a/b.go#L1)"))
    }

    @Test
    fun streamingParsesTheVirtualEnd() {
        fun same(streaming: String, complete: String) {
            val session = StreamingGfmParserSession()
            val snapshot = session.parse(streaming, false, TestInlineStyle)
            assertEquals(streaming, snapshot.originalSource)
            assertEquals(false, snapshot.isComplete)
            assertEquals(
                streaming,
                describe(parseBlocks(complete)),
                describe(snapshot.document.blocks),
            )
        }
        same("看 `foo", "看 `foo`")
        same("**粗", "**粗**")
        same("```kotlin\nval x", "```kotlin\nval x\n```")
        same("看 [文档](https://exa", "看 ")
        same("**粗 \\(*x", "**粗 \\(*x**")
        check(
            listOf(
                Case("看 `foo", "段落\"看 `foo\""),
                Case("**粗", "段落\"**粗\""),
                Case("| a | b |", "段落\"| a | b |\""),
                Case("面积 \\(x\\)", "段落\"面积 \\(x\\)\" 公式=[x]"),
            ),
        )
        check(
            listOf(
                Case("| a | b |", "（无块）"),
                Case("[文档][1]\n\n[1]: https://x", "段落\"[文档][1]\""),
            ),
            complete = false,
        )
    }

    @Test
    fun everyStreamingPrefixMatchesAFreshParseIncludingMarkupAndOffsets() {
        val samples =
            listOf(
                "第一段 ABC 中英文混排。\n\n第二段 1.2 **加粗** 与 [链接](https://example.org)",
                "连续追加普通文字 \\(a+b\\)\n\n又一段连续文字**加粗**及后续",
                "普通文字连续追加[未完成链接](https://example.org)结束",
                "文本连续追加  两个空格后换行\n---",
                "普通段落\n---\n\n引用 [文档][a]\n\n[a]: https://example.org",
                "标题\n\n```kotlin\nval x = 42\n  // 缩进\n\nval s = `value`\n```\n后续内容",
                "~~~js\n  a\r\n\t b\n~~~\n\n   ```\n    c\n   ```",
                "一段\n\n- **列表**\n- 带有 `代码` 的一行\n\n| 甲 | 乙 |\n|---|---|\n| 值 | 数 |",
                "前文\n\n\\(x + 1\\) 后面还有补充\n\n# 标题\n\n> 可见正文",
                "It's a plain line, with \"quotes\" (and 50% - ish). Next one; done. See www.example.org",
                "1. 编号\n\n1) 编号\n\na. b) 不是编号. 2. 3\n\nSee a@b.org, ok",
                "他说“好的”——然后‘停’了……再接着 - 写\n- 列表",
                "```go\ns := `raw`\nt := ``\n``\n```\n后续 `code`",
                "````md\n```kt\nval x = 1\n```\n````\n结束",
                "~~~sh\necho ~ ~~ `date`\n~~~\n结束",
            )
        val session = StreamingGfmParserSession()
        for (source in samples) {
            for (i in 1..source.length) {
                val prefix = source.take(i)
                val expected =
                    StreamingGfmParserSession().parse(prefix, false, TestInlineStyle).document
                val actual = session.parse(prefix, false, TestInlineStyle).document
                assertEquals(prefix, describe(expected.blocks), describe(actual.blocks))
                assertEquals(prefix, expected.findSegments(), actual.findSegments())
                assertEquals(
                    prefix,
                    expected.blocks.filterIsInstance<MarkdownTextBlock>().map { it.text },
                    actual.blocks.filterIsInstance<MarkdownTextBlock>().map { it.text },
                )
            }
            val finished = session.parse(source, true, TestInlineStyle)
            assertEquals(describe(parseBlocks(source)), describe(finished.document.blocks))
        }
    }

    @Test
    fun addingARealNewlineBeforeTheVirtualFenceReusesTheBlock() {
        val parser = StreamingGfmParserSession()
        val code = "```kt\nval x = 1"
        val first = parser.parse(code, false, TestInlineStyle)
        val next = parser.parse("$code\n", false, TestInlineStyle)
        assertSame(first.document.blocks.single(), next.document.blocks.single())
        assertEquals("$code\n", next.originalSource)
    }

    @Test
    fun unchangedBlocksAreReusedUntilTheStyleChanges() {
        val session = StreamingGfmParserSession()
        val first = session.parse("第一段\n\n第二", false, TestInlineStyle).document.blocks
        val second = session.parse("第一段\n\n第二段写完了", false, TestInlineStyle).document.blocks
        assertSame(first[0], second[0])
        assertNotSame(first[1], second[1])
        assertEquals("段落\"第一段\", 段落\"第二段写完了\"", describe(second))
        val red = session.parse("第一段\n\n第二段写完了", false, TestInlineStyle.copy(linkColor = Color.Red))
        assertNotSame(second[0], red.document.blocks[0])
    }

    @Test
    fun offsetsAreSourcePositionsInDrawingOrder() {
        val source = "# 标题\n\n段落\n\n- 项\n\n| a |\n|---|\n| 1 |"
        val segments =
            StreamingGfmParserSession().parse(source, true, TestInlineStyle).document.findSegments()
        assertEquals(listOf("标题", "段落", "项", "a", "1"), segments.map { it.second })
        val offsets = segments.map { it.first }
        assertEquals(offsets.sorted(), offsets)
        assertEquals(source.indexOf("段落"), offsets[1])
        val again =
            StreamingGfmParserSession().parse(source, true, TestInlineStyle).document.findSegments()
        assertEquals(segments, again)
    }

    @Test
    fun parsingDoesNotTouchTheStaticCache() {
        val source = "只解析、不进缓存的一段话 ${System.nanoTime()}"
        StreamingGfmParserSession().parse(source, true, TestInlineStyle)
        assertNull(staticMarkdownDocumentCache.get(source, TestInlineStyle))
        parseStaticDocument(source, TestInlineStyle)
        assertTrue(staticMarkdownDocumentCache.get(source, TestInlineStyle) != null)
    }

    @Test
    fun deepNestingDoesNotOverflow() {
        val sources =
            listOf(
                "> ".repeat(DEEP_MATRIX) + "x",
                "- ".repeat(DEEP_MATRIX) + "x",
                "1. ".repeat(DEEP_MATRIX) + "x",
                (0 until DEEP_LINES).joinToString("\n") { ">".repeat(it + 1) + " 第 $it 层" },
            )
        for (source in sources) {
            for (complete in listOf(true, false)) {
                val blocks = parseBlocks(source, complete)
                assertTrue(source.take(20), blocks.isNotEmpty())
                assertTrue(source.take(20), nesting(blocks) <= MAX_DOCUMENT_NESTING)
            }
        }
        val stackGuard = "> ".repeat(DEEP_STACK_GUARD) + "x"
        val guardedBlocks = parseBlocks(stackGuard)
        assertTrue(stackGuard.take(20), guardedBlocks.isNotEmpty())
        assertTrue(stackGuard.take(20), nesting(guardedBlocks) <= MAX_DOCUMENT_NESTING)
    }

    private fun nesting(blocks: List<MarkdownBlock>): Int =
        blocks.maxOfOrNull { block ->
            when (block) {
                is MarkdownQuote -> 1 + nesting(block.blocks)
                is MarkdownAlert -> 1 + nesting(block.blocks)
                is MarkdownList -> 1 + (block.items.maxOfOrNull { nesting(it.blocks) } ?: 0)
                else -> 0
            }
        } ?: 0

    @Test
    fun gfmAutolinkBoundariesAndNestedLinks() {
        fun paragraph(source: String, style: MarkdownInlineStyle = TestInlineStyle) =
            (StreamingGfmParserSession().parse(source, true, style).document.blocks.single()
                    as MarkdownParagraph)
                .text

        fun linkPairs(text: AnnotatedString): List<Pair<String, String>> =
            text.getLinkAnnotations(0, text.length).map {
                text.text.substring(it.start, it.end) to (it.item as LinkAnnotation.Url).url
            }

        // 反引号加粗网址紧跟中文括号：应按行内代码 + 加粗渲染，不能被自动链接吞掉反引号、星号与后文
        val list =
            parseBlocks(
                    "1. 在你本机浏览器里直连打开 **`https://test.ustc.edu.cn/`**（确保该域名在代理里走直连，或临时关掉系统代理）手动点一下「开始」即可；",
                )
                .single() as MarkdownList
        val itemText = (list.items.single().blocks.single() as MarkdownParagraph).text
        assertEquals(emptyList<Pair<String, String>>(), linkPairs(itemText))
        assertTrue("不应露出字面 ** 或反引号", "**" !in itemText.text && "`" !in itemText.text)
        val urlStart = itemText.text.indexOf("https://test.ustc.edu.cn/")
        assertTrue(urlStart >= 0)
        assertTrue(
            "反引号内网址应带行内代码注解",
            itemText.getStringAnnotations(INLINE_CODE_TAG, urlStart, urlStart + 5).isNotEmpty(),
        )
        assertTrue(
            "外层加粗应生效",
            itemText.spanStyles.any {
                urlStart in it.start until it.end && it.item.fontWeight == ZetaFontWeight.Strong
            },
        )

        // 裸网址紧跟加粗/删除线/中文标点/未配对括号/实体尾巴：只链接网址本身
        val boldUrl = paragraph("打开 **https://test.ustc.edu.cn/**（确保直连）")
        assertEquals(
            listOf("https://test.ustc.edu.cn/" to "https://test.ustc.edu.cn/"),
            linkPairs(boldUrl),
        )
        assertTrue("**" !in boldUrl.text && boldUrl.text.endsWith("（确保直连）"))

        val strikeUrl = paragraph("打开 ~~https://test.ustc.edu.cn/~~，继续")
        assertEquals(
            listOf("https://test.ustc.edu.cn/" to "https://test.ustc.edu.cn/"),
            linkPairs(strikeUrl),
        )
        assertTrue("~~" !in strikeUrl.text && strikeUrl.text.endsWith("，继续"))

        assertEquals(
            listOf("https://test.ustc.edu.cn/" to "https://test.ustc.edu.cn/"),
            linkPairs(paragraph("打开（https://test.ustc.edu.cn/）")),
        )
        assertEquals(
            listOf("https://a.com/x_(1)" to "https://a.com/x_(1)"),
            linkPairs(paragraph("看 (https://a.com/x_(1))。")),
        )
        assertEquals(
            listOf("https://a.com/x" to "https://a.com/x"),
            linkPairs(paragraph("看 https://a.com/x&amp;。")),
        )
        assertEquals(
            listOf("www.x.com" to "https://www.x.com"),
            linkPairs(paragraph("看 www.x.com，结束")),
        )
        assertEquals(
            listOf("https://a.com/?k[0]=1" to "https://a.com/?k[0]=1"),
            linkPairs(paragraph("看 https://a.com/?k[0]=1（说明）")),
        )

        // 显式链接内的网址不应再嵌套自动链接
        val nested = paragraph("看 [https://a.com/?k[0]=1](https://b.com)（说明）")
        assertEquals(listOf("https://a.com/?k[0]=1" to "https://b.com"), linkPairs(nested))
        assertTrue(nested.text.endsWith("（说明）"))

        // 链接内的行内代码与加粗不应以 emphasisColor/codeColor 压掉链接蓝色
        val colored = TestInlineStyle.copy(emphasisColor = Color.Green, codeColor = Color.Red)
        val styledLink =
            paragraph("看 [`https://a.com`](https://b.com) 和 [**粗链接**](https://c.com)（说明）", colored)
        assertEquals(
            listOf("\u200B\u00A0https://a.com\u00A0" to "https://b.com", "粗链接" to "https://c.com"),
            linkPairs(styledLink),
        )
        assertTrue(
            "链接内行内代码不应强制使用 codeColor",
            styledLink.spanStyles.none { it.item.color == Color.Red },
        )
        assertTrue(
            "链接内加粗不应强制使用 emphasisColor",
            styledLink.spanStyles.none { it.item.color == Color.Green },
        )

        // 外层加粗包裹链接（含 pairMarkers 宽松配对）：链接本身保持粗体且不被 emphasisColor 压掉蓝色，
        // 同一加粗块里的非链接文字仍保留 emphasisColor
        for (src in
            listOf(
                "**[a](https://u)**",
                "**[a](https://u)**，后文",
                "**https://a.com/**",
                "**https://a.com/**，后文",
                "**[`a`](https://u)**",
                "**[<kbd>Ctrl</kbd>](https://u)**",
            )) {
            val p = paragraph(src, colored)
            val linkRange = p.getLinkAnnotations(0, p.length).single()
            assertTrue(
                "$src 链接应保持 Strong 字重",
                p.spanStyles.any {
                    it.start <= linkRange.start &&
                        it.end >= linkRange.end &&
                        it.item.fontWeight == ZetaFontWeight.Strong
                },
            )
            assertTrue(
                "$src 链接区间不应被 emphasisColor 覆盖",
                p.spanStyles.none {
                    it.item.color == Color.Green &&
                        it.start < linkRange.end &&
                        it.end > linkRange.start
                },
            )
            assertTrue(
                "$src 链接内代码不应强制使用 codeColor",
                p.spanStyles.none {
                    it.item.color == Color.Red &&
                        it.start < linkRange.end &&
                        it.end > linkRange.start
                },
            )
        }
        val mixedBold = paragraph("**[a](https://u) 外面加粗**", colored)
        val mixedLink = mixedBold.getLinkAnnotations(0, mixedBold.length).single()
        val outsideAt = mixedBold.text.indexOf("外面加粗")
        assertTrue(
            "外层加粗的非链接部分仍应有 emphasisColor",
            mixedBold.spanStyles.any {
                outsideAt in it.start until it.end && it.item.color == Color.Green
            },
        )
        assertTrue(
            "外层加粗的链接部分不应有 emphasisColor",
            mixedBold.spanStyles.none {
                it.item.color == Color.Green && it.start < mixedLink.end && it.end > mixedLink.start
            },
        )

        // 外层链接被 safeLinkUrl 拒绝时，内层自动链接不应泄漏，且非链接样式正常生效
        for (src in
            listOf(
                "[看 https://inner.com](javascript:alert(1))",
                "[看 https://inner.com](doc.md)",
                "[看 www.inner.com](doc.md)",
            )) {
            assertEquals(src, emptyList<Pair<String, String>>(), linkPairs(paragraph(src, colored)))
        }
        val rejectedBold = paragraph("[**粗**](doc.md)", colored)
        assertEquals(emptyList<Pair<String, String>>(), linkPairs(rejectedBold))
        assertTrue(
            "被拒绝链接内的加粗仍应使用 emphasisColor",
            rejectedBold.spanStyles.any { it.item.color == Color.Green },
        )

        // 非法主机 / 单标签 www. / 不放行协议不应变成超链接
        for (src in
            listOf(
                "看 www. 结束",
                "看 www.x 结束",
                "看 www.123 结束",
                "看 www.中文 结束",
                "看 www.a_b 结束",
                "看 https://. 结束",
                "看 https://?q=1 结束",
                "看 https:///a 结束",
                "看 https://.a 结束",
                "看 ftp://a.b 结束",
            )) {
            assertEquals(src, emptyList<Pair<String, String>>(), linkPairs(paragraph(src)))
        }

        // 含数字/字符引用实体尾巴、实体解码一致性、emoji/NBSP/全角空格/维基百科破折号、代理对上界
        assertEquals(
            listOf("https://a.b/x" to "https://a.b/x"),
            linkPairs(paragraph("看 https://a.b/x&sup2;（说明）")),
        )
        assertEquals(
            listOf("https://a.b/x" to "https://a.b/x"),
            linkPairs(paragraph("看 https://a.b/x&frac12;（说明）")),
        )
        assertEquals(
            listOf("https://a.b/x" to "https://a.b/x"),
            linkPairs(paragraph("看 https://a.b/x&#123;。")),
        )
        assertEquals(
            listOf("https://a.com/?a=1&b=2" to "https://a.com/?a=1&b=2"),
            linkPairs(paragraph("看 https://a.com/?a=1&amp;b=2 吧")),
        )
        assertEquals(
            listOf("https://a.com/?a=1&b=2" to "https://a.com/?a=1&b=2"),
            linkPairs(paragraph("看 <https://a.com/?a=1&amp;b=2> 吧")),
        )
        assertEquals(
            listOf("https://a.b/😀" to "https://a.b/😀"),
            linkPairs(paragraph("看 https://a.b/😀（说明）")),
        )
        assertEquals(
            listOf(
                "https://zh.wikipedia.org/wiki/人工智能—概述" to "https://zh.wikipedia.org/wiki/人工智能—概述",
            ),
            linkPairs(paragraph("看 https://zh.wikipedia.org/wiki/人工智能—概述（AI）")),
        )
        assertEquals(
            listOf("https://a.b/x" to "https://a.b/x"),
            linkPairs(paragraph("看 https://a.b/x\u00A0后文")),
        )
        assertEquals(
            listOf("https://a.b/x" to "https://a.b/x"),
            linkPairs(paragraph("看 https://a.b/x\u3000后文")),
        )
        assertEquals(
            "截断在代理对高代理处不应越界读取 end 之后字符",
            13,
            trimGfmAutolinkEnd("https://a.b/\uD804\uDC47", 0, 13),
        )
    }

    @Test
    fun paddedCellsKeepDistinctKeysInWideTables() {
        val columns = 200
        val header = (1..columns).joinToString(" | ", "| ", " |") { "h$it" }
        val separator = (1..columns).joinToString("|", "|", "|") { "---" }
        val source = "$header\n$separator\n|a\n|b\n|c"
        val table = parseBlocks(source).single() as MarkdownTable
        val keys = (table.header + table.rows.flatten()).map { it.start }
        assertEquals(keys.size, keys.toSet().size)
        assertEquals(columns * 4, keys.size)
    }

    private fun streamed(source: String, complete: Boolean = false) =
        StreamingGfmParserSession().parse(source, complete, TestInlineStyle).document.blocks

    @Test
    fun mathNextToImageIsTypeset() {
        for (complete in listOf(true, false)) {
            val blocks = streamed("![a](/x/a.png)\n其中 \\(a^2\\) 是平方", complete)
            assertTrue(blocks.first() is MarkdownImageBlock)
            val paragraph = blocks.last() as MarkdownParagraph
            assertEquals(1, paragraph.maths.size)
            assertEquals("![a](/x/a.png)\n".length, paragraph.start)
        }
    }

    @Test
    fun unfinishedEmbedMarkerIsHiddenWhileStreaming() {
        fun text(source: String) = streamed(source).joinToString { (it as MarkdownTextBlock).text }
        assertEquals("看这个", text("看这个\n\n<agent-embed src=\"/x/a.ht"))
        assertEquals("看这个", text("看这个\n\n\uE200visualize\uE202{\"path\":"))
        assertTrue("<agent-embed" in text("写法是 `<agent-embed src"))
        assertTrue("后文" in text("<agent-embed src=\"/x/a.html\">\n\n后文"))
    }

    @Test
    fun openFenceInsideListStaysOneBlock() {
        val session = StreamingGfmParserSession()
        fun item(source: String, complete: Boolean): List<MarkdownBlock> {
            val blocks = session.parse(source, complete, TestInlineStyle).document.blocks
            assertEquals(source, 1, blocks.size)
            return (blocks.single() as MarkdownList).items.single().blocks
        }
        val open = item("- 说明\n\n  ```kotlin\n  val a = 1", false).last() as MarkdownCodeBlock
        assertEquals("val a = 1", open.code)
        assertFalse(open.closed)
        val closed =
            item("- 说明\n\n  ```kotlin\n  val a = 1\n  ```", true).last() as MarkdownCodeBlock
        assertTrue(closed.closed)
    }

    private companion object {
        const val DEEP_MATRIX = 64
        const val DEEP_STACK_GUARD = 1000
        const val DEEP_LINES = 300

        const val MAX_DOCUMENT_NESTING = 16
    }
}
