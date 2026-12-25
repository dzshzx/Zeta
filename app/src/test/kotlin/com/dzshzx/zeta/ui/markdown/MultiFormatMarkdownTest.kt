package com.dzshzx.zeta.ui.markdown

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.LinkAnnotation
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class MultiFormatMarkdownTest {
    private val linkStyle =
        MarkdownInlineStyle(
            linkColor = Color(0xFF3482FF),
            cwd = "/work/repo",
            home = "/home/u",
        )

    private val palette =
        SyntaxPalette(
            keyword = Color(0xFF8E24AA),
            string = Color(0xFF2E7D32),
            comment = Color(0xFF6B7280),
            number = Color(0xFFC25E00),
            type = Color(0xFF0B63CE),
            function = Color(0xFF00796B),
            annotation = Color(0xFF9A6700),
        )

    @Test
    fun parsesAllThreeVendorFileLinkFormatsIncludingBackticksAndBarePaths() {
        val md =
            "见 [a.go](/abs/a.go:12)、[b.go](file:///abs/b.go#L10-L20)、`src/c.go:15` 与正文 src/d.kt:22:4，时间为 12:30，服务在 example.com:8080。"
        val doc =
            StreamingGfmParserSession().parse(md, isComplete = true, style = linkStyle).document
        val para = doc.blocks.single() as MarkdownParagraph
        val urls =
            para.text.getLinkAnnotations(0, para.text.length).mapNotNull {
                (it.item as? LinkAnnotation.Url)?.url
            }
        assertEquals(
            listOf(
                "file:///abs/a.go#L12",
                "file:///abs/b.go#L10-L20",
                "file:///work/repo/src/c.go#L15",
                "file:///work/repo/src/d.kt#L22",
            ),
            urls,
        )
    }

    @Test
    fun codeIdentifiersAndDomainPathsDoNotFalsePositiveAsFileLinks() {
        val md =
            "常见标识符 `console.log`、`process.env`、`data.sum`、`mutex.lock`、`x.c` 以及域名 github.com/org/repo/main.go:12 和 api/v1.0:2 均不生成链接。"
        val doc =
            StreamingGfmParserSession().parse(md, isComplete = true, style = linkStyle).document
        val para = doc.blocks.single() as MarkdownParagraph
        val urls =
            para.text.getLinkAnnotations(0, para.text.length).mapNotNull {
                (it.item as? LinkAnnotation.Url)?.url
            }
        assertTrue("expected no false-positive links, got $urls", urls.isEmpty())
    }

    @Test
    fun streamingUnclosedMermaidFenceMarksClosedFalseAndClosesWhenFinished() {
        val session = StreamingGfmParserSession()
        val openSnap =
            session.parse("```mermaid\ngraph TD\n  A-->B", isComplete = false, style = linkStyle)
        val openCode = openSnap.document.blocks.single() as MarkdownCodeBlock
        assertEquals("mermaid", openCode.language)
        assertFalse(openCode.closed)

        val closedSnap =
            session.parse(
                "```mermaid\ngraph TD\n  A-->B\n```",
                isComplete = true,
                style = linkStyle,
            )
        val closedCode = closedSnap.document.blocks.single() as MarkdownCodeBlock
        assertEquals("mermaid", closedCode.language)
        assertTrue(closedCode.closed)
    }

    @Test
    fun mermaidAssetAllowlistBlocksExternalAndFileRequests() {
        assertTrue(MermaidEngine.isAllowedAssetRequest(MermaidEngine.ENTRY_URL))
        assertTrue(MermaidEngine.isAllowedAssetRequest(MermaidEngine.SCRIPT_URL))
        assertFalse(MermaidEngine.isAllowedAssetRequest("https://cdn.jsdelivr.net/npm/mermaid"))
        assertFalse(MermaidEngine.isAllowedAssetRequest("file:///etc/passwd"))
        assertFalse(MermaidEngine.isAllowedAssetRequest("https://example.com/x.js"))
    }

    @Test
    fun parsesCarouselSlidesIgnoringSeparatorInsideNestedCodeFence() {
        val md =
            """
            ````carousel
            ![架构图](file:///abs/arch.svg)
            <!-- slide -->
            ```html
            <!-- slide -->
            <div>stay in slide 2</div>
            ```
            <!-- slide -->
            第三页总结
            ````
            """
                .trimIndent()
        val doc =
            StreamingGfmParserSession().parse(md, isComplete = true, style = linkStyle).document
        val carousel = doc.blocks.single() as MarkdownCarousel
        assertEquals(3, carousel.slides.size)

        val slide0Img = carousel.slides[0].single() as MarkdownImageBlock
        assertEquals("/abs/arch.svg", slide0Img.path)
        assertEquals("架构图", slide0Img.alt)

        val slide1Code = carousel.slides[1].single() as MarkdownCodeBlock
        assertEquals("html", slide1Code.language)
        assertTrue("<!-- slide -->" in slide1Code.code)

        val slide2Para = carousel.slides[2].single() as MarkdownParagraph
        assertEquals("第三页总结", slide2Para.text.text)

        // 不同幻灯片内的块起始偏移量必须递增不冲突，避免 Mermaid/Carousel 状态键碰撞
        assertTrue(slide0Img.start < slide1Code.start)
        assertTrue(slide1Code.start < slide2Para.start)
    }

    @Test
    fun extractsEmbedCardsAndMediaCardsWithoutRawMarkerLeakage() {
        val md =
            """
            前置说明
            <agent-embed src="file:///srv/chart.html" title="销售趋势" fragment="false"></agent-embed>
            visualize{"path":"/srv/frag.html","title":"交互片段"}
            ![会议录音](file:///srv/meeting.mp3)
            ![操作录屏](file:///srv/demo.mp4)
            ![矢量图](file:///srv/diagram.svg)
            后置说明
            """
                .trimIndent()
        val doc =
            StreamingGfmParserSession().parse(md, isComplete = true, style = linkStyle).document
        val embeds = doc.blocks.filterIsInstance<MarkdownEmbedBlock>()
        val media = doc.blocks.filterIsInstance<MarkdownMediaBlock>()
        val images = doc.blocks.filterIsInstance<MarkdownImageBlock>()
        val paras = doc.blocks.filterIsInstance<MarkdownParagraph>()

        assertEquals(2, embeds.size)
        assertEquals("/srv/chart.html", embeds[0].path)
        assertEquals("销售趋势", embeds[0].title)
        assertEquals("/srv/frag.html", embeds[1].path)
        assertEquals("交互片段", embeds[1].title)

        assertEquals(2, media.size)
        assertEquals("/srv/meeting.mp3", media[0].path)
        assertFalse(media[0].isVideo)
        assertEquals("/srv/demo.mp4", media[1].path)
        assertTrue(media[1].isVideo)

        assertEquals(1, images.size)
        assertEquals("/srv/diagram.svg", images[0].path)

        val paraTexts = paras.map { it.text.text }
        assertEquals(listOf("前置说明", "后置说明"), paraTexts)
        assertTrue(paraTexts.none { "<agent-embed" in it || "\uE200" in it })
    }

    @Test
    fun embedParserIgnoresInlineCodeSupportsFragmentOneAndPreservesMalformedHtml() {
        val md =
            """
            示例写法：`<agent-embed src="file:///srv/inline.html"></agent-embed>` 与 `visualize{"path":"/srv/inline2.html"}`。

            <agent-embed src="file:///srv/flag1.html" title="片段一" fragment="1"></agent-embed>

            visualize  {"path":"/srv/spaced.html","title":"带空格"}  

            <agent-embed></agent-embed>
            """
                .trimIndent()
        val doc =
            StreamingGfmParserSession().parse(md, isComplete = true, style = linkStyle).document
        val embeds = doc.blocks.filterIsInstance<MarkdownEmbedBlock>()
        assertEquals(2, embeds.size)
        assertEquals("/srv/flag1.html", embeds[0].path)
        assertEquals("/srv/spaced.html", embeds[1].path)
        assertEquals("带空格", embeds[1].title)

        // 缺少 src 的畸形 HTML 块回退保留原文本而非静默吞掉
        val paras = doc.blocks.filterIsInstance<MarkdownParagraph>().map { it.text.text }
        assertTrue(paras.any { "<agent-embed></agent-embed>" in it })
        assertTrue(paras.any { "示例写法" in it })
    }

    @Test
    fun mermaidHarnessDisablesCssVariablesUsesCanvasPngAndParsesPayload() {
        val html = MermaidEngine.harnessHtmlForTest()
        assertTrue("Mermaid 13 须关闭 cssVariables 以输出静态颜色", "cssVariables: false" in html)
        assertTrue("应通过离屏 Canvas 栅格化为 PNG", "canvas.toDataURL(\"image/png\")" in html)
        assertTrue("须忽略 width=\"100%\" 百分比属性以免回退为 100px", "endsWith(\"%\")" in html)
        assertTrue("运行时/栅格化失败须携带 transient: true", "transient: true" in html)
        assertTrue(
            "仅确定性 MermaidError 才作为非瞬时失败缓存",
            "err.name === \"MermaidError\" && (" in html,
        )
        assertEquals("#1a1b1e", MermaidEngine.formatBackgroundHex(0xFF1A1B1E.toInt()))
        assertEquals("#ffffff", MermaidEngine.formatBackgroundHex(0xFFFFFFFF.toInt()))

        assertEquals(
            MermaidEngine.ParsedRenderResponse.Png("iVBORw0KGgo="),
            MermaidEngine.parseRenderResponse("""{"ok":true,"png":"iVBORw0KGgo="}"""),
        )
        assertEquals(
            MermaidEngine.ParsedRenderResponse.Png("iVBORw0KGgo="),
            MermaidEngine.parseRenderResponse(
                """{"ok":true,"png":"data:image/png;base64,iVBORw0KGgo="}""",
            ),
        )
        assertEquals(
            MermaidEngine.ParsedRenderResponse.Failed("syntax error", transient = false),
            MermaidEngine.parseRenderResponse("""{"ok":false,"error":"syntax error"}"""),
        )
        assertEquals(
            MermaidEngine.ParsedRenderResponse.Failed("canvas unavailable", transient = true),
            MermaidEngine.parseRenderResponse(
                """{"ok":false,"error":"canvas unavailable","transient":true}""",
            ),
        )
        assertEquals(
            MermaidEngine.ParsedRenderResponse.Failed("empty png", transient = true),
            MermaidEngine.parseRenderResponse("""{"ok":true,"png":""}"""),
        )
        assertEquals(
            MermaidEngine.ParsedRenderResponse.Failed("invalid response", transient = true),
            MermaidEngine.parseRenderResponse("not-json"),
        )
    }

    @Test
    fun syntaxHighlighterHighlightsCommonLanguagesAndMultilineComments() {
        val goLines =
            listOf(
                "package main",
                "/* multi",
                "   comment */",
                "func run() { fmt.Println(\"hi\", 42) }",
            )
        val highlighted = highlightCodeLines(goLines, "main.go", palette)
        assertEquals(4, highlighted.size)
        // 第 1 行 `package` 为关键词色
        assertTrue(highlighted[0].spanStyles.any { it.item.color == palette.keyword })
        // 第 2-3 行跨行块注释都应带注释色
        assertTrue(highlighted[1].spanStyles.any { it.item.color == palette.comment })
        assertTrue(highlighted[2].spanStyles.any { it.item.color == palette.comment })
        // 第 4 行同时包含关键词、字符串与数字
        assertTrue(highlighted[3].spanStyles.any { it.item.color == palette.keyword })
        assertTrue(highlighted[3].spanStyles.any { it.item.color == palette.string })
        assertTrue(highlighted[3].spanStyles.any { it.item.color == palette.number })

        assertEquals("kotlin", inferCodeLanguage("/a/b/ArtifactsScreen.kt"))
        assertEquals("json", inferCodeLanguage("config.json"))
        assertEquals("sql", inferCodeLanguage("query.sql"))
    }

    @Test
    fun syntaxHighlighterFallsBackToPlainTextWhenExceedingMaxChars() {
        val line = "val item = 42"
        val oversized = List(15_500) { line }
        val result = highlightCodeLines(oversized, "big.kt", palette)
        assertEquals(oversized.size, result.size)
        assertTrue(result.all { it.spanStyles.isEmpty() })
    }

    @Test
    fun inlineHighlightFallsBackAt64kWhileLinesHighlightKeeps200kLimit() {
        val unit = "val item = 42\n"
        val withinInline = unit.repeat(4_000)
        val overInline = unit.repeat(5_000)
        assertTrue(withinInline.length < 64_000)
        assertTrue(overInline.length in 64_001..199_999)

        val inlineOk = highlightCode(withinInline, "ok.kt", palette)
        assertTrue(inlineOk.spanStyles.isNotEmpty())

        val inlineFallback = highlightCode(overInline, "big.kt", palette)
        assertEquals(overInline, inlineFallback.text)
        assertTrue(inlineFallback.spanStyles.isEmpty())

        val overInlineLines = List(5_000) { "val item = 42" }
        val linesOk = highlightCodeLines(overInlineLines, "big.kt", palette)
        assertEquals(overInlineLines.size, linesOk.size)
        assertTrue(linesOk.first().spanStyles.isNotEmpty())
    }
}
