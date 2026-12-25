package com.dzshzx.zeta.ui.markdown

import androidx.compose.ui.graphics.Color
import java.util.concurrent.ConcurrentHashMap
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class ParserSessionIncrementalTest {
    @Before
    fun setup() {
        MathTypesetter.engine = fakeMathEngine()
        resetSemanticTokenCacheForTest()
    }

    @After
    fun tearDown() {
        MathTypesetter.engine = RaTeXMathEngine
    }

    private fun buildRichMarkdown(sections: Int): String = buildString {
        repeat(sections) { i ->
            append("## 第 ").append(i).append(" 节标题\n\n")
            append("这是第 ")
                .append(i)
                .append(" 节包含 **加粗**、`inline_code_$i` 与 \$x_$i + y^2\$ 的正文。\n\n")
            append("```kotlin\n")
            append("fun compute").append(i).append("(value: Int): Int {\n")
            append("    val doubled = value * 2\n")
            append("    return doubled + ").append(i).append("\n")
            append("}\n```\n\n")
            append("| 列A | 列B | 列C |\n| :--- | :---: | ---: |\n| v")
                .append(i)
                .append(" | m")
                .append(i)
                .append(" | ")
                .append(i * 10)
                .append(" |\n\n")
            append("> 引用块第 ").append(i).append(" 段，含公式 \\(a + b\\)\n\n")
            append("- 列表项 ").append(i).append("a\n- 列表项 ").append(i).append("b\n\n")
            append("\$\$\n\\sum_{k=1}^{").append(i + 1).append("} k^2\n\$\$\n\n")
        }
    }

    @Test
    fun streaming50KbRichMarkdownIn17CharChunksMatchesFreshCompleteParse() {
        val source = buildRichMarkdown(170)
        assertTrue("样本应至少 50KB，实际=${source.length}", source.length >= 50_000)

        val session = StreamingGfmParserSession()
        var pos = 0
        while (pos < source.length) {
            pos = minOf(pos + 17, source.length)
            session.parse(source.substring(0, pos), isComplete = false, style = TestInlineStyle)
        }
        assertTrue(
            "流式 50KB 后冻结前缀应大幅推进，实际 frozenEndOffset=${session.frozenEndOffset}",
            session.frozenEndOffset > source.length * 8 / 10,
        )

        val streamedComplete = session.parse(source, isComplete = true, style = TestInlineStyle)
        val freshComplete =
            StreamingGfmParserSession().parse(source, isComplete = true, style = TestInlineStyle)

        assertEquals(
            "块结构应与一次性全量解析完全一致",
            describe(freshComplete.document.blocks),
            describe(streamedComplete.document.blocks),
        )
        assertEquals(
            "查找段与源码偏移应完全一致",
            freshComplete.document.findSegments(),
            streamedComplete.document.findSegments(),
        )
    }

    @Test
    fun appendingTo80KbDocumentParsesOnlyTailInOTail() {
        val base = buildRichMarkdown(270)
        assertTrue("基础文档应至少 80KB，实际=${base.length}", base.length >= 80_000)

        val session = StreamingGfmParserSession()
        // 分步流式推进到 80KB，建立冻结前缀
        var pos = 0
        while (pos < base.length) {
            pos = minOf(pos + 2_000, base.length)
            session.parse(base.substring(0, pos), isComplete = false, style = TestInlineStyle)
        }
        assertTrue(
            "80KB 文档应冻结绝大部分前缀，实际 frozenEndOffset=${session.frozenEndOffset}",
            session.frozenEndOffset > 70_000,
        )

        // 追加含 Markdown 行内记号（` * _）的 20 字符（触发解析而非 plainTail）
        val appended = base + "追加 `tok` **bold** 尾!"
        val snap = session.parse(appended, isComplete = false, style = TestInlineStyle)
        assertTrue(
            "80KB 追加 20 字时仅可解析活跃尾区（<=4KB），实际解析长度=${session.lastParsedTailLength}",
            session.lastParsedTailLength <= 4_096,
        )
        val fresh =
            StreamingGfmParserSession().parse(appended, isComplete = false, style = TestInlineStyle)
        assertEquals(describe(fresh.document.blocks), describe(snap.document.blocks))

        // 无引用式链接定义时终态封口同样只解析尾区（O(tail)）
        val sealed = session.parse(appended, isComplete = true, style = TestInlineStyle)
        assertTrue(
            "无引用链接定义时终态封口应复用冻结前缀（<=4KB），实际=${session.lastParsedTailLength}",
            session.lastParsedTailLength <= 4_096,
        )
        val freshComplete =
            StreamingGfmParserSession().parse(appended, isComplete = true, style = TestInlineStyle)
        assertEquals(describe(freshComplete.document.blocks), describe(sealed.document.blocks))
        assertEquals(freshComplete.document.findSegments(), sealed.document.findSegments())
    }

    @Test
    fun lateReferenceLinkDefinitionResolvesAcrossFrozenPrefixOnComplete() {
        val body =
            "开头引用 [文档][late-ref]\n\n" +
                (1..12).joinToString("\n\n") { "第 $it 段用于推进冻结前缀的普通正文内容。" } +
                "\n\n[late-ref]: https://example.org/spec"
        val session = StreamingGfmParserSession()
        for (cut in listOf(40, 120, 220, body.length - 10, body.length)) {
            session.parse(body.take(cut), isComplete = false, style = TestInlineStyle)
        }
        assertTrue("流式期应已冻结前几段", session.frozenEndOffset > 0)

        val sealed = session.parse(body, isComplete = true, style = TestInlineStyle)
        val fresh =
            StreamingGfmParserSession().parse(body, isComplete = true, style = TestInlineStyle)
        assertEquals(describe(fresh.document.blocks), describe(sealed.document.blocks))
        val firstPara = sealed.document.blocks.first() as MarkdownParagraph
        val urls =
            firstPara.text.getLinkAnnotations(0, firstPara.text.length).map {
                (it.item as androidx.compose.ui.text.LinkAnnotation.Url).url
            }
        assertEquals(listOf("https://example.org/spec"), urls)
    }

    @Test
    fun editingFrozenPrefixResetsSafelyAndMatchesFreshParse() {
        val original = (1..10).joinToString("\n\n") { "第 $it 段原文内容。" }
        val session = StreamingGfmParserSession()
        session.parse(original, isComplete = false, style = TestInlineStyle)
        assertTrue(session.frozenEndOffset > 0)

        val edited = "已被修改的首段！\n\n" + (2..10).joinToString("\n\n") { "第 $it 段原文内容。" }
        val result = session.parse(edited, isComplete = false, style = TestInlineStyle)
        val fresh =
            StreamingGfmParserSession().parse(edited, isComplete = false, style = TestInlineStyle)
        assertEquals(describe(fresh.document.blocks), describe(result.document.blocks))
    }

    @Test
    fun unclosedDisplayMathAcrossBlankLinesDoesNotFreezePrematurely() {
        val part1 = "\\[\na + b\n\nc + d\n\ne + f\n\ng + h\n"
        val full = "$part1\\]\n\n后文段落"
        val session = StreamingGfmParserSession()
        session.parse(part1, isComplete = false, style = TestInlineStyle)
        assertEquals("未闭合 \\[ 跨空行期间不应冻结其后内容", 0, session.frozenEndOffset)
        val closed = session.parse(full, isComplete = true, style = TestInlineStyle)
        val fresh =
            StreamingGfmParserSession().parse(full, isComplete = true, style = TestInlineStyle)
        assertEquals(describe(fresh.document.blocks), describe(closed.document.blocks))
    }

    @Test
    fun codeHighlighterDecouplesSemanticTokensFromThemeWithZeroReLexOnSwitch() {
        val lightPalette =
            SyntaxPalette(
                keyword = Color(0xFF8E24AA),
                string = Color(0xFF2E7D32),
                comment = Color(0xFF6B7280),
                number = Color(0xFFC25E00),
                type = Color(0xFF0B63CE),
                function = Color(0xFF00796B),
                annotation = Color(0xFF9A6700),
            )
        val darkPalette =
            SyntaxPalette(
                keyword = Color(0xFFC792EA),
                string = Color(0xFF98C379),
                comment = Color(0xFF7F8999),
                number = Color(0xFFE5A164),
                type = Color(0xFF61AFEF),
                function = Color(0xFF56B6C2),
                annotation = Color(0xFFE5C07B),
            )
        val code =
            """
            @Composable
            fun greet(name: String): Int {
                // comment
                val msg = "hello"
                return 42
            }
            """
                .trimIndent()

        resetSemanticTokenCacheForTest()
        val light = highlightCode(code, "Demo.kt", lightPalette)
        assertEquals("首次高亮应仅分词一次", 1L, semanticLexCountForTest())

        val dark = highlightCode(code, "Demo.kt", darkPalette)
        assertEquals("切换主题配色时不得重新词法分词", 1L, semanticLexCountForTest())

        assertEquals(light.text, dark.text)
        assertEquals(
            light.spanStyles.map { it.start to it.end },
            dark.spanStyles.map { it.start to it.end },
        )
        assertTrue(light.spanStyles.any { it.item.color == lightPalette.keyword })
        assertTrue(dark.spanStyles.any { it.item.color == darkPalette.keyword })
        assertFalse(dark.spanStyles.any { it.item.color == lightPalette.keyword })
    }

    @Test
    fun mermaidEngineUsesJavascriptInterfaceWithoutPollingAndViewportAwareEdge() = runBlocking {
        val html = MermaidEngine.harnessHtmlForTest()
        assertTrue(
            "Harness 应经 ZetaMermaid.onRendered 回调传回结果",
            "window.ZetaMermaid.onRendered" in html,
        )
        assertFalse("Harness 不得残留轮询函数 __zetaPollResult", "__zetaPollResult" in html)
        assertFalse("Harness 不得残留轮询状态 __zetaState", "__zetaState" in html)

        val pending = ConcurrentHashMap<String, CompletableDeferred<String>>()
        val deferred = CompletableDeferred<String>()
        pending["req-1"] = deferred
        val bridge = MermaidEngine.ZetaMermaidBridge(pending)
        val payload = """{"ok":true,"png":"iVBORw0KGgo="}"""
        bridge.onRendered("req-1", payload)

        assertTrue("JSInterface 回调应立即完成挂起任务", deferred.isCompleted)
        assertEquals(payload, deferred.await())
        assertTrue("完成后应立即清理待处理映射", pending.isEmpty())

        assertEquals(1024, MermaidEngine.resolveRasterEdgePx(400))
        assertEquals(1440, MermaidEngine.resolveRasterEdgePx(720))
        assertEquals(2048, MermaidEngine.resolveRasterEdgePx(1220))
        assertEquals(2048, MermaidEngine.resolveRasterEdgePx(0))
    }

    @Test
    fun revealCoordinatorActivatesGraphicsLayerOnlyForCurrentRevealingBlock() {
        val coordinator = RevealCoordinator()
        coordinator.onResume("")
        coordinator.onDocumentShown("", coordinator.epoch, "")

        val t0 = coordinator.tracker(0)
        val t1 = coordinator.tracker(50)
        val t2 = coordinator.tracker(120)
        val dummyTarget =
            object : RevealTarget {
                override val ready: Boolean = true

                override fun onRevealProgress() = Unit
            }
        t0.attach(dummyTarget)
        t1.attach(dummyTarget)
        t2.attach(dummyTarget)
        t0.setText("first block", emptyList())
        t1.setText("second block", emptyList())
        t2.setText("third block", emptyList())

        // 仅第 1 块活跃显现，后续块未轮到
        assertTrue(coordinator.isBlockActivelyRevealing(0, 50))
        assertFalse(coordinator.isBlockActivelyRevealing(50, 120))
        assertFalse(coordinator.isBlockActivelyRevealing(120, null))

        // 第 1 块显现完毕后立即释放其 graphicsLayer，转交给第 2 块
        t0.complete()
        coordinator.refreshDrained()
        assertFalse("已显现完成的块不得再持有 graphicsLayer", coordinator.isBlockActivelyRevealing(0, 50))
        assertTrue(coordinator.isBlockActivelyRevealing(50, 120))
        assertFalse(coordinator.isBlockActivelyRevealing(120, null))

        // 全部追平后所有块均释放 graphicsLayer
        coordinator.catchUp()
        assertFalse(coordinator.isBlockActivelyRevealing(0, 50))
        assertFalse(coordinator.isBlockActivelyRevealing(50, 120))
        assertFalse(coordinator.isBlockActivelyRevealing(120, null))
        assertNotNull(coordinator.drained.value)
        assertTrue(coordinator.drained.value)
    }
}
