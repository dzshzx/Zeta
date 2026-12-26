package com.dzshzx.zeta.ui.markdown

import android.graphics.Color as AndroidColor
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.PlaceholderVerticalAlign
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextMeasurer
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.createFontFamilyResolver
import androidx.compose.ui.text.style.TextDirection
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.ChatFind
import com.dzshzx.zeta.ui.chat.FindSegment
import com.dzshzx.zeta.ui.components.INLINE_CODE_TAG
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.decodeInlineCodeFill
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.inlineCodeBlocks
import com.dzshzx.zeta.ui.components.inlineCodeHasLeadingBreak
import com.dzshzx.zeta.ui.components.inlineCodeHasPads
import com.dzshzx.zeta.ui.components.markInlineCode
import com.dzshzx.zeta.ui.components.pxPlaceholder
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.components.withInlineBlock
import com.dzshzx.zeta.ui.components.withInlineCode
import io.ratex.DisplayList
import kotlin.random.Random
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.GraphicsMode

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class MarkdownRenderFixesTest : ComposeUiTest() {
    @After
    fun restoreEngine() {
        MathTypesetter.engine = RaTeXMathEngine
    }

    @Test
    fun rtlRevealStartsFromTheRight() {
        val coordinator = RevealCoordinator()
        coordinator.onResume("")
        coordinator.onDocumentShown("", coordinator.epoch, "")
        val tracker = coordinator.tracker(0)
        val text = "مرحبا بالعالم مرحبا"
        compose.setContent {
            Box(Modifier.fillMaxSize().padding(16.dp)) {
                BasicText(
                    text = text,
                    modifier = Modifier.testTag(TEXT).revealText(tracker, text, emptyList()),
                    style = TextStyle(fontSize = 24.sp, textDirection = TextDirection.Rtl),
                    onTextLayout = { tracker.layout = it },
                )
            }
        }
        compose.waitForIdle()
        compose.runOnUiThread { tracker.advance(tracker.total / 2f) }
        compose.waitForIdle()
        val bitmap = compose.onNodeWithTag(TEXT).captureToImage().asAndroidBitmap()
        val third = bitmap.width / 3
        val left = inkColumns(bitmap, 0, third)
        val right = inkColumns(bitmap, bitmap.width - third, bitmap.width)
        assertTrue("右边先显现：右侧有字 $right 列", right > 0)
        assertEquals("左边还没显现", 0, left)
    }

    @Test
    fun unrevealedTextKeepsDocumentOrderForSelection() {
        val coordinator = RevealCoordinator()
        coordinator.onResume("")
        coordinator.onDocumentShown("", coordinator.epoch, "")
        val intro = "前面的一段话"
        val random = Random(7)
        val rows =
            (1..6).joinToString("\n") { row ->
                (1..5).joinToString(" | ", "| ", " |") { col ->
                    "r${row}c$col" + "长短不一的单元格".repeat(random.nextInt(1, 6))
                }
            }
        val content = "$intro\n\n| A | B | C | D | E |\n|---|---|---|---|---|\n$rows\n"
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                val style = rememberMarkdownStyle(MarkdownTone.Answer)
                TextSelectionContainer(Modifier.testTag("doc")) {
                    MarkdownBlocks(
                        parseStaticDocument(content, style.inline).blocks,
                        MarkdownScope(style, coordinator),
                    )
                }
            }
        }
        compose.waitForIdle()
        val tracker = coordinator.tracker(0)
        compose.runOnUiThread { tracker.advance(tracker.total.toFloat()) }
        compose.waitForIdle()

        val unrevealed =
            (1..6).flatMap { row ->
                (1..5).map { col ->
                    compose
                        .onNodeWithText("r${row}c$col", substring = true)
                        .getUnclippedBoundsInRoot()
                }
            }
        for (i in 1 until unrevealed.size) {
            assertTrue(
                "未显现单元格按文档顺序纵向递增且不重叠: [${i - 1}]=${unrevealed[i - 1]}, [$i]=${unrevealed[i]}",
                unrevealed[i].top >= unrevealed[i - 1].bottom,
            )
        }
        compose.onNodeWithText(intro).performTouchInput { longClick(Offset(20f, 12f)) }
        compose.waitForIdle()

        compose.runOnUiThread { coordinator.catchUp() }
        compose.waitForIdle()
        val r1c1 = compose.onNodeWithText("r1c1", substring = true).getUnclippedBoundsInRoot()
        val r1c2 = compose.onNodeWithText("r1c2", substring = true).getUnclippedBoundsInRoot()
        assertEquals("显现后同行单元格回到同一行", r1c1.top, r1c2.top)
        assertTrue("显现后第二列在第一列右侧", r1c2.left > r1c1.left)
    }

    @Test
    fun unrevealedOrderedListAtHighOffsetDoesNotCrashOrInflateRowHeight() {
        val coordinator = RevealCoordinator()
        coordinator.onResume("")
        coordinator.onDocumentShown("", coordinator.epoch, "")
        // 偏移 20_000 在旧实现里会把 y 推到 1_000_000 + 20_000 * 1024 = 21_480_000，
        // 超过 Compose 16_777_215 尺寸上限直接触发 RowMeasurePolicy 崩溃；中等偏移也会把行撑到百万像素导致白屏闪跳。
        val highOffset = 20_000
        val list =
            MarkdownList(
                start = highOffset,
                ordered = true,
                loose = false,
                items =
                    listOf(
                        MarkdownListItem(
                            start = highOffset,
                            number = 19,
                            checked = null,
                            blocks =
                                listOf(
                                    MarkdownParagraph(
                                        start = highOffset + 4,
                                        text = AnnotatedString("高偏移有序列表项正文"),
                                        maths = emptyList(),
                                    ),
                                ),
                        ),
                    ),
            )
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                val style = rememberMarkdownStyle(MarkdownTone.Answer)
                TextSelectionContainer(Modifier.testTag("high-offset-list")) {
                    ListItemRow(
                        list = list,
                        item = list.items.single(),
                        scope = MarkdownScope(style, coordinator),
                        modifier = Modifier.testTag("ordered-row"),
                    )
                }
            }
        }
        compose.waitForIdle()
        val unrevealedHeight =
            compose.onNodeWithTag("ordered-row").getUnclippedBoundsInRoot().height
        assertTrue(
            "未显现的高偏移有序列表项高度应维持单行量级，不能被选区偏移撑大：$unrevealedHeight",
            unrevealedHeight in 1.dp..120.dp,
        )

        compose.runOnUiThread { coordinator.catchUp() }
        compose.waitForIdle()
        val revealedHeight = compose.onNodeWithTag("ordered-row").getUnclippedBoundsInRoot().height
        assertEquals("显现前后有序列表项基线与高度应稳定衔接", unrevealedHeight.value, revealedHeight.value, 2f)
        compose.onNodeWithText("19.").assertExists()
        compose.onNodeWithText("高偏移有序列表项正文").assertExists()
    }

    @Test
    fun streamingCodeBlockAppendKeepsGutterRendered() {
        var code by mutableStateOf("val line1 = 1\nval line2 = 2")
        val deviceSettings = DeviceSettingsStore(Settings.of(app)).apply { setWrapLines(true) }
        compose.setContent {
            CompositionLocalProvider(LocalDeviceSettings provides deviceSettings) {
                ZetaTheme(darkTheme = false) {
                    val style = rememberMarkdownStyle(MarkdownTone.Answer)
                    val block =
                        MarkdownCodeBlock(
                            start = 100,
                            language = "kotlin",
                            code = code,
                            closed = false,
                            text = AnnotatedString(code),
                        )
                    CodeBlockView(
                        block = block,
                        scope = MarkdownScope(style, null),
                        modifier = Modifier,
                    )
                }
            }
        }
        compose.waitForIdle()
        val initialGutter =
            compose.onNodeWithTag(CODE_LINE_GUTTER_TAG).captureToImage().asAndroidBitmap()
        assertTrue("初始行号槽应已绘制", inkColumns(initialGutter, 0, initialGutter.width) > 0)

        compose.runOnUiThread { code = "$code\nval line3 = 3\nval line4 = 4" }
        compose.waitForIdle()
        val appendedGutter =
            compose.onNodeWithTag(CODE_LINE_GUTTER_TAG).captureToImage().asAndroidBitmap()
        assertTrue("流式追加代码行后行号槽应持续有墨迹绘制", inkColumns(appendedGutter, 0, appendedGutter.width) > 0)
        assertTrue(
            "追加代码行后行号槽高度应单调增长：${appendedGutter.height} vs ${initialGutter.height}",
            appendedGutter.height > initialGutter.height,
        )

        // 同 block.start 下切换为非前缀更短代码时，旧 textLayout 应立即失效并收拢行号槽高度
        compose.runOnUiThread { code = "val shortOnly = 0" }
        compose.waitForIdle()
        val replacedGutter =
            compose.onNodeWithTag(CODE_LINE_GUTTER_TAG).captureToImage().asAndroidBitmap()
        assertTrue(
            "同偏移替换为更短代码后行号槽高度应回落：${replacedGutter.height} vs ${appendedGutter.height}",
            replacedGutter.height < appendedGutter.height,
        )
        assertTrue("替换后行号槽仍正常绘制", inkColumns(replacedGutter, 0, replacedGutter.width) > 0)
    }

    private fun inkColumns(bitmap: android.graphics.Bitmap, from: Int, to: Int): Int =
        (from until to).count { x ->
            (0 until bitmap.height).any { y -> AndroidColor.red(bitmap.getPixel(x, y)) < INK_RED }
        }

    @Test
    fun wrapToggleSurvivesScrollingAway() {
        val listState = LazyListState()
        val filler = (1..60).joinToString("\n\n") { "第 $it 段" }
        val content = "```kotlin\nval x = 1\n```\n\n$filler"
        val deviceSettings = DeviceSettingsStore(Settings.of(app)).apply { setWrapLines(false) }
        compose.setContent {
            CompositionLocalProvider(LocalDeviceSettings provides deviceSettings) {
                ZetaTheme(darkTheme = false) {
                    LazyStaticMarkdown(content, MarkdownTone.Answer, listState = listState)
                }
            }
        }
        awaitNodes(hasText("val x = 1"))
        compose.onNodeWithContentDescription(Strings.markdownWrapLines()).performClick()
        compose.waitForIdle()
        assertTrue("点开关写回全局设置", deviceSettings.wrapLines)
        compose.runOnIdle { runBlocking { listState.scrollToItem(50) } }
        compose.waitForIdle()
        compose.runOnIdle { runBlocking { listState.scrollToItem(0) } }
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.markdownUnwrapLines()).assertExists()
    }

    @Test
    fun blockMathKeepsNewlinesInItsText() {
        MathTypesetter.engine = MathEngine { _, _ -> MathLayout(2f, 0.8f, 0.3f) }
        val multi = "\$\$\na % 注释\n+ b\n\$\$"
        val single = "\$\$ a + b \$\$"
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Column {
                    StaticMarkdown(multi, MarkdownTone.Answer, Modifier.testTag("multi"))
                    StaticMarkdown(single, MarkdownTone.Answer, Modifier.testTag("single"))
                }
            }
        }
        awaitNodes(hasTestTag("multi") and !hasText(multi))
        awaitNodes(hasTestTag("single") and !hasText(single))
        awaitNodes(hasText(multi))
        val multiHeight = compose.onNodeWithTag("multi").fetchSemanticsNode().size.height
        val singleHeight = compose.onNodeWithTag("single").fetchSemanticsNode().size.height
        assertEquals(singleHeight, multiHeight)
    }

    @Test
    fun blockMathPlaceholderIsNotSplitByNewlines() {
        val source = "\$\$\na\n\n+ b\n\$\$"
        val text = blockMathText(source)
        assertEquals(source, text.text)
        val density = Density(app)
        val measurer = TextMeasurer(createFontFamilyResolver(app), density, LayoutDirection.Ltr)
        val placeholders =
            text.getStringAnnotations(0, text.length).map {
                val size = if (it.start == 0) 300f else 0f
                AnnotatedString.Range(
                    density.pxPlaceholder(size, size / 3f, PlaceholderVerticalAlign.Top),
                    it.start,
                    it.end,
                )
            }
        val result =
            measurer.measure(
                text,
                TextStyle(fontSize = 1.sp),
                softWrap = false,
                placeholders = placeholders,
            )
        val rect = result.placeholderRects.first()
        assertNotNull("公式占位没被换行拆开", rect)
        assertEquals(300f, rect!!.width, 0.5f)
        assertEquals(100f, result.getLineBottom(0), 0.5f)
    }

    @Test
    fun placeholderPixelsMatchUnderNonlinearFontScale() {
        RuntimeEnvironment.setFontScale(2f)
        val density = Density(app)
        assertTrue(with(density) { 16.sp.toPx() } < 16f * density.density * 2f)
        val measurer = TextMeasurer(createFontFamilyResolver(app), density, LayoutDirection.Ltr)
        val text = AnnotatedString("x")
        val placeholder = density.pxPlaceholder(300f, 120f, PlaceholderVerticalAlign.TextCenter)
        val result =
            measurer.measure(
                text,
                TextStyle(fontSize = 16.sp),
                placeholders = listOf(AnnotatedString.Range(placeholder, 0, 1)),
            )
        val rect = result.placeholderRects.first()!!
        assertEquals(300f, rect.width, 0.5f)
        assertEquals(120f, rect.height, 0.5f)
    }

    @Test
    fun nonFileLinksGoToTheOuterHandler() {
        val opened = ArrayList<String>()
        val outer =
            object : UriHandler {
                override fun openUri(uri: String) {
                    opened += uri
                }
            }
        MarkdownUriHandler(outer, app).openUri("https://example.com/a")
        assertEquals(listOf("https://example.com/a"), opened)
        assertNull(shadowOf(app).nextStartedActivity)
    }

    @Test
    fun conversationLinksStayInApp() {
        val outerOpened = ArrayList<String>()
        val convOpened = ArrayList<String>()
        val outer =
            object : UriHandler {
                override fun openUri(uri: String) {
                    outerOpened += uri
                }
            }
        val filesOpened = ArrayList<com.dzshzx.zeta.core.FileLinkTarget>()
        val handler =
            MarkdownUriHandler(
                outer,
                app,
                onOpenConversation = { convOpened += it },
                onOpenFile = { filesOpened += it },
            )
        handler.openUri("conversation://11112222-aaaa-bbbb-cccc-1234567890ab")
        handler.openUri("conversation://bad")
        handler.openUri("file:///workspace/sample%20image.png")
        handler.openUri("file:///workspace/main.go#L10-L20")
        assertEquals(
            listOf(
                com.dzshzx.zeta.core.FileLinkTarget("/workspace/sample image.png"),
                com.dzshzx.zeta.core.FileLinkTarget("/workspace/main.go", 10, 20),
            ),
            filesOpened,
        )
        assertEquals(listOf("11112222-aaaa-bbbb-cccc-1234567890ab"), convOpened)
        assertEquals(emptyList<String>(), outerOpened)
    }

    @Test
    fun findSkipsInlineMathSource() {
        MathTypesetter.engine = MathEngine { _, _ -> MathLayout(1f, 0.7f, 0.2f) }
        val document =
            StreamingGfmParserSession()
                .parse("求 \$\\alpha\$ 和 alpha", isComplete = true, style = TestInlineStyle)
                .document
        val block = document.blocks.single() as MarkdownParagraph
        assertEquals(1, block.maths.size)
        val segments = document.findSegments()
        assertEquals(block.text.searchableText(), segments.single().second)
        assertEquals(block.text.length, segments.single().second.length)
        val matches =
            ChatFind.matches(segments.map { FindSegment("a", it.first, it.second) }, "alpha")
        assertEquals(1, matches.size)
        assertEquals(block.text.text.lastIndexOf("alpha"), matches.single().start)
    }

    @Test
    fun nativeRuntimeExceptionFailsOnlyThatFormula() {
        var fail = true
        val engine = NativeMathEngine { _, _ ->
            if (fail) throw IllegalStateException("bad json")
            else DisplayList(1.0, 0.5, 0.1, emptyList())
        }
        assertNull(engine.layout("x", display = false))
        fail = false
        assertNotNull(engine.layout("x", display = false))
    }

    @Test
    fun inlineCodePaddingStaysSymmetricAcrossLineBreaks() {
        val sample =
            "Workflow 运行：`#49121203950`（`version` 26s、`desktop` 44s、`build` 3m25s、`sign` 37s、`publish` 30s），" +
                "资产：`Zeta-v0.8.23.apk`、`Zeta-v0.8.23.msi`、`update.json`、`update.json.sig`"
        val paragraph =
            StreamingGfmParserSession()
                .parse(sample, isComplete = true, style = TestInlineStyle)
                .document
                .blocks
                .single() as MarkdownParagraph
        val text = paragraph.text
        val density = Density(3f, 1f)
        val measurer = TextMeasurer(createFontFamilyResolver(app), density, LayoutDirection.Ltr)
        val style = TextStyle(fontSize = 16.sp, lineHeight = 25.sp, letterSpacing = 0.1.sp)
        val result =
            measurer.measure(
                text = text,
                style = style,
                constraints = Constraints(maxWidth = (310 * density.density).toInt()),
            )
        val ranges = text.getStringAnnotations(INLINE_CODE_TAG, 0, text.length)
        val blocks = result.inlineCodeBlocks(text)
        assertEquals("每个短行内代码都应完整落在单行内不被前导空白拆开", ranges.size, blocks.size)
        val codePx = with(density) { (16.sp * 0.87f).toPx() }
        var sawLineStart = false
        for (i in ranges.indices) {
            val range = ranges[i]
            val rect = blocks[i].first
            val firstCode = range.start + 1
            val lastCode = range.end - 2
            val padL = result.getBoundingBox(firstCode).left - rect.left
            val padR = rect.right - result.getBoundingBox(lastCode).right
            if (rect.left <= 1f) sawLineStart = true
            assertTrue("第 $i 项左右留白偏窄：padL=$padL padR=$padR", padL > 4f && padR > 4f)
            assertTrue(
                "第 $i 项左右留白过宽（不应落成整格等宽）：padL=$padL codePx=$codePx",
                padL < codePx * 0.48f && padR < codePx * 0.48f,
            )
            assertEquals(
                "第 $i 项（${text.text.substring(firstCode, lastCode + 1)}）左右留白应对称：padL=$padL padR=$padR",
                padL,
                padR,
                1.0f,
            )
        }
        assertTrue("测试宽度应触发至少一个行内代码落在行首", sawLineStart)
        for (line in 1 until result.lineCount) {
            val lineStartChar = text.text[result.getLineStart(line)]
            assertTrue(
                "行首不应出现孤立顿号或右括号：$lineStartChar",
                lineStartChar != '、' && lineStartChar != '）',
            )
        }
    }

    @Test
    fun findIgnoresInlineCodePaddingAndMapsExactHighlightRanges() {
        MathTypesetter.engine = MathEngine { _, _ -> MathLayout(1f, 0.7f, 0.2f) }
        val source = "算 \$\\alpha\$ 与调用 `alpha` 方法，配置：`k`=`v`"
        val document =
            StreamingGfmParserSession()
                .parse(source, isComplete = true, style = TestInlineStyle)
                .document
        val block = document.blocks.single() as MarkdownParagraph
        val segments = document.findSegments()
        assertEquals(
            "算 ${"\uFFFC".repeat("\$\\alpha\$".length)} 与调用 alpha 方法，配置：k=v",
            segments.single().second,
        )

        // 1. 跨公式 + 行内代码：只命中行内代码处，且 matchStart 与 ChatFind 对齐，高亮首尾精准落在真实字符上。
        val crossMatches =
            ChatFind.matches(segments.map { FindSegment("a", it.first, it.second) }, "调用 alpha 方法")
        val crossHits = block.text.findOccurrencesMapped("调用 alpha 方法")
        assertEquals(1, crossMatches.size)
        assertEquals(1, crossHits.size)
        assertEquals(crossMatches.single().start, crossHits.single().matchStart)
        val crossSlice = block.text.text.substring(crossHits.single().range)
        assertTrue(crossSlice.startsWith("调用 "))
        assertTrue(crossSlice.endsWith(" 方法"))

        // 2. 仅查行内代码内容本身时，高亮区间不包含两端合成的 U+00A0 留白。
        val innerHits = block.text.findOccurrencesMapped("alpha")
        assertEquals(1, innerHits.size)
        assertEquals("alpha", block.text.text.substring(innerHits.single().range))

        // 3. 连续两个行内代码跨 `=` 边界也能命中并精确映射首尾字符。
        val pairHits = block.text.findOccurrencesMapped("k=v")
        assertEquals(1, pairHits.size)
        val pairSlice = block.text.text.substring(pairHits.single().range)
        assertEquals('k', pairSlice.first())
        assertEquals('v', pairSlice.last())

        // 4. 紧挨着的两段 withInlineCode（中间仅有 U+00A0 + U+200B + U+00A0）也能跨界命中。
        val adjacent = buildAnnotatedString {
            withInlineCode { append("foo") }
            withInlineCode { append("bar") }
        }
        assertEquals("foobar", adjacent.searchableText())
        val adjHit = adjacent.findOccurrencesMapped("foobar").single()
        assertEquals('f', adjacent.text[adjHit.range.first])
        assertEquals('r', adjacent.text[adjHit.range.last])
    }

    @Test
    fun inlineCodeTagEncodingPreservesRealNbspAndZwspInTextFind() {
        val fillColor = Color(0xFF112233)
        val built = buildAnnotatedString {
            withInlineCode { append("first") }
            append("a\u00A0b\u200Bc")
            withInlineBlock(SpanStyle(), fill = fillColor) { append("seq\u00A01") }
            append(" ")
            val markStart = length
            append("marked")
            markInlineCode(markStart, length)
        }
        val annotations = built.getStringAnnotations(INLINE_CODE_TAG, 0, built.length)
        assertEquals(3, annotations.size)
        assertEquals("p", annotations[0].item)
        assertEquals("b:${fillColor.value}", annotations[1].item)
        assertEquals("", annotations[2].item)

        // 兼容旧格式与新编码解码
        assertTrue(inlineCodeHasPads("p"))
        assertTrue(!inlineCodeHasLeadingBreak("p"))
        assertEquals(Color.Unspecified, decodeInlineCodeFill("p"))
        assertTrue(inlineCodeHasPads("b"))
        assertTrue(inlineCodeHasLeadingBreak("b"))
        assertEquals(Color.Unspecified, decodeInlineCodeFill("b"))
        assertEquals(fillColor, decodeInlineCodeFill("b:${fillColor.value}"))
        assertTrue(!inlineCodeHasPads(""))
        assertTrue(!inlineCodeHasLeadingBreak(""))
        assertEquals(Color.Unspecified, decodeInlineCodeFill(""))
        assertTrue(!inlineCodeHasPads(fillColor.value.toString()))
        assertEquals(fillColor, decodeInlineCodeFill(fillColor.value.toString()))

        // TextFind 只剥离合成断行点与两端留白，不误伤正文与代码内真实存在的 \u00A0 / \u200B。
        assertEquals("firsta\u00A0b\u200Bcseq\u00A01 marked", built.searchableText())
        val proseHit = built.findOccurrencesMapped("a\u00A0b\u200Bc").single()
        assertEquals("a\u00A0b\u200Bc", built.text.substring(proseHit.range))
        val innerHit = built.findOccurrencesMapped("seq\u00A01").single()
        assertEquals("seq\u00A01", built.text.substring(innerHit.range))
    }

    @Test
    fun inlineCodeBlocksHandleDenseWrappedSpans() {
        val sample = buildString {
            append("普通段落里的 ")
            repeat(60) { i ->
                if (i > 0) append("、")
                append("`long_identifier_segment_$i/path_$i`")
            }
        }
        val paragraph =
            StreamingGfmParserSession()
                .parse(sample, isComplete = true, style = TestInlineStyle)
                .document
                .blocks
                .single() as MarkdownParagraph
        val text = paragraph.text
        val density = Density(3f, 1f)
        val measurer = TextMeasurer(createFontFamilyResolver(app), density, LayoutDirection.Ltr)
        val style = TextStyle(fontSize = 16.sp, lineHeight = 25.sp, letterSpacing = 0.1.sp)
        val result =
            measurer.measure(
                text = text,
                style = style,
                constraints = Constraints(maxWidth = (310 * density.density).toInt()),
            )
        val blocks = result.inlineCodeBlocks(text)
        assertTrue("60 个较长行内代码折行后应产生不少于 60 个胶囊块", blocks.size >= 60)
        for ((rect, _) in blocks) {
            assertTrue("胶囊宽高应为正数：$rect", rect.width > 0f && rect.height > 0f)
            assertTrue(
                "胶囊右边界不应超出容器宽：$rect vs ${result.size.width}",
                rect.right <= result.size.width + 1f,
            )
        }
    }

    @Test
    fun inlineCodeBackdropDrawsEllipsizedAndClippedRangesSafely() {
        val sample =
            (1..20).joinToString("\n") { i ->
                "第 $i 行 `code_span_$i` 与 `مرحبا_$i` 混合文本"
            }
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                val style = rememberMarkdownStyle(MarkdownTone.Answer)
                val annotated =
                    remember(sample, style) {
                        com.dzshzx.zeta.ui.chat.markdownSourceText(sample, style)
                    }
                val backdrop = rememberInlineCodeBackdrop(annotated)
                val scroll = rememberScrollState()
                Column {
                    BasicText(
                        text = annotated,
                        style = style.body,
                        maxLines = 3,
                        overflow = TextOverflow.Ellipsis,
                        onTextLayout = { backdrop?.onTextLayout(it) },
                        modifier =
                            Modifier.testTag("ellipsized-code")
                                .width(220.dp)
                                .inlineCodeBackdrop(backdrop),
                    )
                    val scrollBackdrop = rememberInlineCodeBackdrop(annotated)
                    BasicText(
                        text = annotated,
                        style = style.body,
                        onTextLayout = { scrollBackdrop?.onTextLayout(it) },
                        modifier =
                            Modifier.testTag("clipped-code")
                                .width(220.dp)
                                .height(80.dp)
                                .verticalScroll(scroll)
                                .inlineCodeBackdrop(scrollBackdrop, scroll),
                    )
                }
            }
        }
        compose.waitForIdle()
        val ellipsizedImg =
            compose.onNodeWithTag("ellipsized-code").captureToImage().asAndroidBitmap()
        val clippedImg = compose.onNodeWithTag("clipped-code").captureToImage().asAndroidBitmap()
        assertTrue("省略号行绘制结果非空", ellipsizedImg.width > 0 && ellipsizedImg.height > 0)
        assertTrue("裁切视口绘制结果非空", clippedImg.width > 0 && clippedImg.height > 0)
    }

    @Test
    fun largeCodeBlockCollapsesExpandsAndRevealsFindMatch() {
        val codeLines = (1..28).map { "val line$it = $it" }
        val markdown = "```kotlin\n${codeLines.joinToString("\n")}\n```"
        var findQuery by mutableStateOf("")
        var segmentsRef: List<Pair<Int, String>> = emptyList()
        val finder =
            object : TextFinder {
                override val query: String
                    get() = findQuery

                override fun isCurrent(itemId: String, block: Int, start: Int): Boolean {
                    val seg = segmentsRef.firstOrNull { it.first == block } ?: return false
                    return itemId == "code-item" &&
                        findQuery.isNotEmpty() &&
                        seg.second.indexOf(findQuery, ignoreCase = true) == start
                }

                override fun placeCurrent(bounds: Rect) {}
            }
        compose.setContent {
            CompositionLocalProvider(
                LocalTextFinder provides finder,
                LocalFindItem provides "code-item",
            ) {
                ZetaTheme(darkTheme = false) {
                    val style = rememberMarkdownStyle(MarkdownTone.Answer)
                    val doc =
                        remember(markdown, style.inline) {
                            parseStaticDocument(markdown, style.inline)
                        }
                    segmentsRef = remember(doc) { doc.findSegments() }
                    Column(Modifier.verticalScroll(rememberScrollState())) {
                        MarkdownBlocks(doc.blocks, MarkdownScope(style, null))
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("val line1 = 1", substring = true).assertExists()
        compose.onNodeWithText("val line26 = 26", substring = true).assertDoesNotExist()

        // 命中可见预览区时保持折叠且保留展开按钮
        findQuery = "line2"
        compose.waitForIdle()
        compose.onNodeWithText("val line26 = 26", substring = true).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatExpand()).assertExists()

        // 跨第 16/17 行截断点命中时自动展开
        findQuery = "val line16 = 16\nval line17"
        compose.waitForIdle()
        compose.onNodeWithText("val line26 = 26", substring = true).assertExists()
        compose.onNodeWithText(Strings.chatCollapse()).assertDoesNotExist()

        findQuery = ""
        compose.waitForIdle()
        compose.onNodeWithText("val line26 = 26", substring = true).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatExpand()).performScrollTo().performClick()
        compose.waitForIdle()
        compose.onNodeWithText("val line26 = 26", substring = true).assertExists()
        compose.onNodeWithText(Strings.chatCollapse()).performScrollTo().performClick()
        compose.waitForIdle()
        compose.onNodeWithText("val line26 = 26", substring = true).assertDoesNotExist()

        findQuery = "line26"
        compose.waitForIdle()
        compose.onNodeWithText("val line26 = 26", substring = true).assertExists()
        compose.onNodeWithText(Strings.chatCollapse()).assertDoesNotExist()
    }

    @Test
    fun largeTableCollapsesExpandsAndRevealsHiddenRowOnFind() {
        val header = "| C1 | C2 |\n|---|---|"
        val body = (1..14).joinToString("\n") { r -> "| r${r}a | r${r}b |" }
        val markdown = "$header\n$body"
        var findQuery by mutableStateOf("")
        var segmentsRef: List<Pair<Int, String>> = emptyList()
        val finder =
            object : TextFinder {
                override val query: String
                    get() = findQuery

                override fun isCurrent(itemId: String, block: Int, start: Int): Boolean {
                    val seg = segmentsRef.firstOrNull { it.first == block } ?: return false
                    return itemId == "table-item" &&
                        findQuery.isNotEmpty() &&
                        seg.second.indexOf(findQuery, ignoreCase = true) == start
                }

                override fun placeCurrent(bounds: Rect) {}
            }
        compose.setContent {
            CompositionLocalProvider(
                LocalTextFinder provides finder,
                LocalFindItem provides "table-item",
            ) {
                ZetaTheme(darkTheme = false) {
                    val style = rememberMarkdownStyle(MarkdownTone.Answer)
                    val doc =
                        remember(markdown, style.inline) {
                            parseStaticDocument(markdown, style.inline)
                        }
                    segmentsRef = remember(doc) { doc.findSegments() }
                    Column(Modifier.verticalScroll(rememberScrollState())) {
                        MarkdownBlocks(doc.blocks, MarkdownScope(style, null))
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("r1a").assertExists()
        compose.onNodeWithText("r8a").assertExists()
        compose.onNodeWithText("r9a").assertDoesNotExist()
        compose.onNodeWithText(Strings.chatExpand()).assertExists()

        // 命中可见行时不应展开隐藏行
        findQuery = "r2a"
        compose.waitForIdle()
        compose.onNodeWithText("r9a").assertDoesNotExist()
        compose.onNodeWithText(Strings.chatExpand()).assertExists()

        findQuery = ""
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatExpand()).performScrollTo().performClick()
        compose.waitForIdle()
        compose.onNodeWithText("r14a").assertExists()
        compose.onNodeWithText(Strings.chatCollapse()).performScrollTo().performClick()
        compose.waitForIdle()
        compose.onNodeWithText("r9a").assertDoesNotExist()

        findQuery = "r14a"
        compose.waitForIdle()
        compose.onNodeWithText("r14a").assertExists()
        compose.onNodeWithText(Strings.chatCollapse()).assertDoesNotExist()
    }

    @Test
    fun staticMarkdownCollapsesLongDocumentAndRevealsOnFind() {
        val markdown = (1..65).joinToString("\n\n") { "第 $it 个自然段内容" }
        var findQuery by mutableStateOf("")
        var segmentsRef: List<Pair<Int, String>> = emptyList()
        val finder =
            object : TextFinder {
                override val query: String
                    get() = findQuery

                override fun isCurrent(itemId: String, block: Int, start: Int): Boolean {
                    val seg = segmentsRef.firstOrNull { it.first == block } ?: return false
                    return itemId == "static-item" &&
                        findQuery.isNotEmpty() &&
                        seg.second.indexOf(findQuery, ignoreCase = true) == start
                }

                override fun placeCurrent(bounds: Rect) {}
            }
        compose.setContent {
            CompositionLocalProvider(LocalTextFinder provides finder) {
                ZetaTheme(darkTheme = false) {
                    val style = rememberMarkdownStyle(MarkdownTone.Answer)
                    val doc =
                        remember(markdown, style.inline) {
                            parseStaticDocument(markdown, style.inline)
                        }
                    segmentsRef = remember(doc) { doc.findSegments() }
                    Column(Modifier.verticalScroll(rememberScrollState())) {
                        StaticMarkdown(
                            content = markdown,
                            tone = MarkdownTone.Answer,
                            findItem = "static-item",
                        )
                    }
                }
            }
        }
        awaitNodes(hasText("第 1 个自然段内容"))
        compose.onNodeWithText("第 24 个自然段内容").assertExists()
        compose.onNodeWithText("第 25 个自然段内容").assertDoesNotExist()
        compose.onNodeWithText("第 65 个自然段内容").assertDoesNotExist()

        // 命中可见段（第 1 段）时不应展开隐藏段
        findQuery = "第 1 个自然段内容"
        compose.waitForIdle()
        compose.onNodeWithText("第 25 个自然段内容").assertDoesNotExist()
        compose.onNodeWithText(Strings.chatExpand()).assertExists()

        findQuery = ""
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatExpand()).performScrollTo().performClick()
        compose.waitForIdle()
        compose.onNodeWithText("第 65 个自然段内容").assertExists()
        compose.onNodeWithText(Strings.chatCollapse()).performScrollTo().performClick()
        compose.waitForIdle()
        compose.onNodeWithText("第 65 个自然段内容").assertDoesNotExist()

        findQuery = "第 65 个自然段内容"
        compose.waitForIdle()
        compose.onNodeWithText("第 65 个自然段内容").assertExists()
        compose.onNodeWithText(Strings.chatCollapse()).assertDoesNotExist()
    }

    @Test
    fun lazyStaticMarkdownShowsPlaceholderBeforeAsyncParseCompletes() {
        val markdown =
            (1..20).joinToString("\n\n") { "### LazyFirstFramePara_$it\n\n首帧占位验证正文第 $it 段。" }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.testTag("lazy-placeholder-host")) {
                    LazyStaticMarkdown(content = markdown, tone = MarkdownTone.Answer)
                }
            }
        }
        compose.mainClock.advanceTimeByFrame()
        val initialHeight =
            compose.onNodeWithTag("lazy-placeholder-host").getUnclippedBoundsInRoot().height
        assertTrue("首帧异步解析完成前应渲染非零高度文本占位，实际=$initialHeight", initialHeight > 0.dp)
        // 占位清语义，不提前暴露未解析原文本以免抢跑无障碍或异步就绪判断
        assertEquals(
            0,
            compose
                .onAllNodesWithText("LazyFirstFramePara_1", substring = true)
                .fetchSemanticsNodes()
                .size,
        )

        compose.mainClock.autoAdvance = true
        awaitNodes(hasText("LazyFirstFramePara_1", substring = true))
        compose.onNode(hasScrollToIndexAction()).assertExists()
    }

    @Test
    fun lazyStaticMarkdownDoesNotStickOnPlaceholderForZeroBlockDocument() {
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.testTag("lazy-zero-block-host")) {
                    LazyStaticMarkdown(
                        content = "[ref]: https://example.com",
                        tone = MarkdownTone.Answer,
                    )
                }
            }
        }
        awaitUi(5_000) {
            compose.onAllNodes(hasScrollToIndexAction()).fetchSemanticsNodes().isNotEmpty()
        }
        val height = compose.onNodeWithTag("lazy-zero-block-host").getUnclippedBoundsInRoot().height
        assertEquals("0 块文档解析完成后不应残留纯文本占位高度", 0.dp, height)
    }

    @Test
    fun orderedListWithNestedBulletsDoesNotOverlapAfterRevealGrowth() {
        val md =
            """
            1. 第一项说明文本
            2. 第二项引导段需要折成多行以覆盖高度从零展开的场景：参考 [guide.md](file:///workspace/docs/guide.md) 中的说明，以下列出具体拆解要点：
               - 第一条子项说明：包含 `alpha_flag`、`beta_flag` 与较长的折行正文内容
               - 第二条子项说明：继续列出多个并列条目与细节补充，确保嵌套列表占据多行高度；
               - 第三条子项说明：补充最终约束条件，用于验证项底到下一段落之间不留多余空白。

            列表之后的独立段落，用于校验整项总高与底部间距是否一致。
            """
                .trimIndent()
        val coordinator = RevealCoordinator()
        coordinator.onResume("")
        coordinator.onDocumentShown("", coordinator.epoch, "")
        var useReveal by mutableStateOf(true)
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                val style = rememberMarkdownStyle(MarkdownTone.Answer)
                val doc = remember(md, style.inline) { parseStaticDocument(md, style.inline) }
                val list = doc.blocks.first() as MarkdownList
                val after = doc.blocks[1]
                Column(Modifier.width(375.dp).height(1200.dp)) {
                    ListItemRow(
                        list = list,
                        item = list.items[1],
                        scope = MarkdownScope(style, if (useReveal) coordinator else null),
                    )
                    MarkdownBlockView(
                        after,
                        MarkdownScope(style, if (useReveal) coordinator else null),
                    )
                }
            }
        }
        compose.waitForIdle()
        // 从全未显现（高度 0）一步推进到全量显现，覆盖首段高度从 0 展开时嵌套列表重排
        compose.runOnUiThread {
            coordinator.step(0.1f)
            coordinator.step(0.1f)
            coordinator.catchUp()
        }
        compose.waitForIdle()
        val revealIntro =
            compose.onNodeWithText("第二项引导段", substring = true).getUnclippedBoundsInRoot()
        val revealSub1 =
            compose.onNodeWithText("第一条子项说明", substring = true).getUnclippedBoundsInRoot()
        val revealSub3 =
            compose.onNodeWithText("第三条子项说明", substring = true).getUnclippedBoundsInRoot()
        val revealAfter =
            compose.onNodeWithText("列表之后的独立段落", substring = true).getUnclippedBoundsInRoot()
        assertTrue(
            "显现后嵌套列表首项必须在首段下方，不能重叠：intro=$revealIntro sub1=$revealSub1",
            revealSub1.top >= revealIntro.bottom,
        )
        assertTrue(
            "嵌套列表末尾到下段之间不应多出一段正文高度的空白：sub3=$revealSub3 after=$revealAfter",
            revealAfter.top - revealSub3.bottom < 30.dp,
        )

        // 原地切换为静态模式后坐标保持正确
        compose.runOnUiThread { useReveal = false }
        compose.waitForIdle()
        val staticIntro =
            compose.onNodeWithText("第二项引导段", substring = true).getUnclippedBoundsInRoot()
        val staticSub1 =
            compose.onNodeWithText("第一条子项说明", substring = true).getUnclippedBoundsInRoot()
        assertTrue(
            "切回静态后嵌套列表首项仍须在首段下方：intro=$staticIntro sub1=$staticSub1",
            staticSub1.top >= staticIntro.bottom,
        )
    }

    @Test
    fun renderedTextOffsetShiftDoesNotOverlapVirtualizedOrderedList() {
        val md =
            """
            先概述背景与排查思路，下面按条拆解具体原因。

            主要有两个独立因素，分别展开说明：

            1. 第一项包含行内路径 `docs/config.md` 以及足够长的折行描述文本，用于模拟前面列表项在流式结束后触发路径链接改写。
            2. 第二项引导段需要折成多行以覆盖偏移漂移后的重排场景：参考 [guide.md](file:///workspace/docs/guide.md) 中的说明，以下列出具体拆解要点：
               - 第一条子项说明：包含 `alpha_flag`、`beta_flag` 与较长的折行正文内容
               - 第二条子项说明：继续列出多个并列条目与细节补充，确保嵌套列表占据多行高度；
               - 第三条子项说明：补充最终约束条件，用于验证项底到下一段落之间不留多余空白。

            列表之后的独立段落，用于校验整项总高与底部间距是否一致。

            补充段落一：继续向下输出更多内容。

            补充段落二：再追加一段普通文字。
            """
                .trimIndent()
        // 模拟流式结束时核心 renderedText 把第 1 项行内路径改写为 file:// 链接，可见字数不变但第 2 项源码偏移整体后移
        val mdRendered =
            md.replace(
                "`docs/config.md`",
                "[`docs/config.md`](file:///workspace/project/docs/config.md)",
            )
        val coordinator = RevealCoordinator()
        coordinator.onResume("")
        coordinator.onDocumentShown("", coordinator.epoch, "")
        var useReveal by mutableStateOf(true)
        var streaming by mutableStateOf(true)
        var currentMd by mutableStateOf(md)
        val listState = LazyListState()
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                val style = rememberMarkdownStyle(MarkdownTone.Answer)
                val doc =
                    remember(currentMd, style.inline) {
                        parseStaticDocument(currentMd, style.inline)
                    }
                val virtualized =
                    remember(doc, style, useReveal) {
                        buildVirtualizedMarkdown(
                            document = doc,
                            style = style,
                            reveal = if (useReveal) coordinator else null,
                            minBlocks = 1,
                        )!!
                    }
                ProvideVirtualizedMarkdownHost(
                    scrollable = listState,
                    modifier = Modifier.width(375.dp).height(1200.dp),
                ) {
                    androidx.compose.foundation.lazy.LazyColumn(
                        state = listState,
                        modifier = Modifier.fillMaxSize(),
                    ) {
                        markdownItems(
                            blocks = virtualized,
                            keyPrefix = "msg:b",
                            findItem = if (!streaming) "msg" else null,
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        var guard = 0
        while (coordinator.activeRevealKey in 0 until 450 && guard++ < 200) {
            compose.runOnUiThread { coordinator.step(0.015f) }
            compose.waitForIdle()
        }
        // 流式结束同时落入 renderedText 与 findItem 切换
        compose.runOnUiThread {
            currentMd = mdRendered
            streaming = false
        }
        compose.waitForIdle()
        compose.runOnUiThread { coordinator.step(0.1f) }
        compose.waitForIdle()
        val midIntro = compose.onNodeWithText("第二项引导段", substring = true).getUnclippedBoundsInRoot()
        val midSub1 = compose.onNodeWithText("第一条子项说明", substring = true).getUnclippedBoundsInRoot()
        assertTrue(
            "renderedText 偏移漂移后显现期不应重叠：intro=$midIntro sub1=$midSub1",
            midSub1.top >= midIntro.bottom,
        )

        compose.runOnUiThread {
            coordinator.catchUp()
            useReveal = false
        }
        compose.waitForIdle()
        val endIntro = compose.onNodeWithText("第二项引导段", substring = true).getUnclippedBoundsInRoot()
        val endSub1 = compose.onNodeWithText("第一条子项说明", substring = true).getUnclippedBoundsInRoot()
        assertTrue(
            "renderedText 偏移漂移切静态后不应重叠：intro=$endIntro sub1=$endSub1",
            endSub1.top >= endIntro.bottom,
        )
    }

    @Test
    fun orderedListMarkerAlignsWithParagraphHeadingAndQuote() {
        val md =
            """
            1. 普通段落首行文本
            2. # 一级标题列表项
            3. > 引用块列表项
            """
                .trimIndent()
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                StaticMarkdown(md, MarkdownTone.Answer, Modifier.width(340.dp))
            }
        }
        awaitNodes(hasText("引用块列表项"))
        assertEquals(
            "普通段落项序号真实首行基线应与首行相等",
            compose.onNodeWithText("普通段落首行文本").firstLineBaselineInRoot(),
            compose.onNodeWithText("1.").firstLineBaselineInRoot(),
            1f,
        )
        assertEquals(
            "一级标题项序号真实首行基线应与标题首行相等",
            compose.onNodeWithText("一级标题列表项").firstLineBaselineInRoot(),
            compose.onNodeWithText("2.").firstLineBaselineInRoot(),
            1f,
        )
        assertEquals(
            "引用块项序号真实首行基线应与引用内首行相等",
            compose.onNodeWithText("引用块列表项").firstLineBaselineInRoot(),
            compose.onNodeWithText("3.").firstLineBaselineInRoot(),
            1f,
        )
    }

    @Test
    fun tableColumnWidthsCacheKeySeparatesFoldedAndExpandedStatesAndMetrics() {
        val header =
            listOf(
                MarkdownTableCell(0, AnnotatedString("Col1"), emptyList()),
                MarkdownTableCell(5, AnnotatedString("Col2"), emptyList()),
            )
        val rows =
            (1..12).map { i ->
                listOf(
                    MarkdownTableCell(i * 10, AnnotatedString("r${i}a"), emptyList()),
                    MarkdownTableCell(i * 10 + 5, AnnotatedString("r${i}b"), emptyList()),
                )
            }
        val table =
            MarkdownTable(
                start = 0,
                alignments = listOf(MarkdownColumnAlign.Start, MarkdownColumnAlign.End),
                header = header,
                rows = rows,
            )
        val cellStyle = TextStyle(fontSize = 14.sp, lineHeight = 20.sp)
        val headerStyle = TextStyle(fontSize = 14.sp, lineHeight = 20.sp)
        val foldedKey =
            tableColumnWidthsCacheKey(
                table = table,
                contentHash = 100,
                displayedRowCount = 8,
                availableWidthPx = 1080,
                density = 3f,
                fontScale = 1f,
                cellStyle = cellStyle,
                headerStyle = headerStyle,
            )
        val expandedKey =
            tableColumnWidthsCacheKey(
                table = table,
                contentHash = 100,
                displayedRowCount = 12,
                availableWidthPx = 1080,
                density = 3f,
                fontScale = 1f,
                cellStyle = cellStyle,
                headerStyle = headerStyle,
            )
        val resizedKey =
            tableColumnWidthsCacheKey(
                table = table,
                contentHash = 100,
                displayedRowCount = 8,
                availableWidthPx = 720,
                density = 3f,
                fontScale = 1f,
                cellStyle = cellStyle,
                headerStyle = headerStyle,
            )
        val fontScaledKey =
            tableColumnWidthsCacheKey(
                table = table,
                contentHash = 100,
                displayedRowCount = 8,
                availableWidthPx = 1080,
                density = 3f,
                fontScale = 1.3f,
                cellStyle = cellStyle,
                headerStyle = headerStyle,
            )
        val fontSizeChangedKey =
            tableColumnWidthsCacheKey(
                table = table,
                contentHash = 100,
                displayedRowCount = 8,
                availableWidthPx = 1080,
                density = 3f,
                fontScale = 1f,
                cellStyle = cellStyle.copy(fontSize = 16.sp),
                headerStyle = headerStyle,
            )
        assertTrue("折叠 8 行与展开 12 行缓存键必须不同", foldedKey != expandedKey)
        assertTrue("不同可用宽度缓存键必须不同", foldedKey != resizedKey)
        assertTrue("不同 fontScale 缓存键必须不同", foldedKey != fontScaledKey)
        assertTrue("不同字号缓存键必须不同", foldedKey != fontSizeChangedKey)
    }

    @Test
    fun mermaidCacheKeyMatchesReferenceSha256() {
        fun referenceKey(code: String, dark: Boolean, bgArgb: Int, edgePx: Int): String {
            val digest = java.security.MessageDigest.getInstance("SHA-256")
            digest.update(if (dark) 1 else 0)
            digest.update((bgArgb ushr 24).toByte())
            digest.update((bgArgb ushr 16).toByte())
            digest.update((bgArgb ushr 8).toByte())
            digest.update(bgArgb.toByte())
            if (edgePx != MermaidEngine.MAX_RASTER_EDGE_PX) {
                digest.update((edgePx ushr 8).toByte())
                digest.update(edgePx.toByte())
            }
            digest.update(code.toByteArray(Charsets.UTF_8))
            return "mermaid:" + digest.digest().joinToString("") { "%02x".format(it) }
        }
        val code = "graph TD\nA[Start] --> B[End]"
        val bg = 0xFF181A1F.toInt()
        assertEquals(
            referenceKey(code, dark = true, bgArgb = bg, edgePx = MermaidEngine.MAX_RASTER_EDGE_PX),
            MermaidEngine.cacheKey(code, dark = true, backgroundArgb = bg),
        )
        assertEquals(
            referenceKey(code, dark = false, bgArgb = AndroidColor.WHITE, edgePx = 1440),
            MermaidEngine.cacheKey(
                code,
                dark = false,
                backgroundArgb = AndroidColor.WHITE,
                edgePx = 1440,
            ),
        )
        // 连续调用复用 ThreadLocal MessageDigest 不应残留上一次摘要状态
        assertEquals(
            referenceKey(code, dark = true, bgArgb = bg, edgePx = MermaidEngine.MAX_RASTER_EDGE_PX),
            MermaidEngine.cacheKey(code, dark = true, backgroundArgb = bg),
        )
    }

    private fun SemanticsNodeInteraction.firstLineBaselineInRoot(): Float {
        val node = fetchSemanticsNode()
        val layouts = mutableListOf<TextLayoutResult>()
        assertTrue(
            "节点缺少 GetTextLayoutResult 语义",
            node.config[SemanticsActions.GetTextLayoutResult].action?.invoke(layouts) == true,
        )
        assertTrue("TextLayoutResult 应至少有一行", layouts.isNotEmpty() && layouts.first().lineCount > 0)
        return node.positionInRoot.y + layouts.first().getLineBaseline(0)
    }

    private companion object {
        const val TEXT = "text"

        const val INK_RED = 128
    }
}
