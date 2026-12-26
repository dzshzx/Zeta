package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalSelectableBlockRegistry
import com.dzshzx.zeta.ui.components.SelectableBlockRegistry
import com.dzshzx.zeta.ui.components.TextLineMetricsSnapshot
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.measureOrderedMarkerWidthPx
import com.dzshzx.zeta.ui.components.rememberTextLineMetrics
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

/** 纯 JVM 首块解析与缓存键单测，无 Robolectric 依赖。 */
class ResolveFirstLineTargetTest {
    private val style = testMarkdownStyle()

    @Test
    fun resolvesParagraphAndAllHeadingLevels() {
        val para = MarkdownParagraph(start = 10, text = AnnotatedString("正文"), maths = emptyList())
        val paraTarget = resolveFirstLineTarget(listOf(para), quoteDepth = 0, style = style)
        assertEquals(
            FirstLineTarget.Text(
                leafStart = 10,
                leafKind = FirstLineLeafKind.Paragraph,
                style = style.body,
                topOffsetDp = 0.dp,
            ),
            paraTarget,
        )

        for (level in 1..6) {
            val heading =
                MarkdownHeading(
                    start = 20 + level,
                    level = level,
                    text = AnnotatedString("H$level"),
                    maths = emptyList(),
                )
            val target = resolveFirstLineTarget(listOf(heading), quoteDepth = 0, style = style)
            assertEquals(
                "H$level 解析结果应匹配",
                FirstLineTarget.Text(
                    leafStart = 20 + level,
                    leafKind = FirstLineLeafKind.Heading,
                    style = style.heading(level),
                    topOffsetDp = 0.dp,
                ),
                target,
            )
        }
    }

    @Test
    fun resolvesNestedQuoteHeadingListAndAlert() {
        val quoteHeading = parseBlocks("- > # 标题").single() as MarkdownList
        val quoteHeadingTarget =
            resolveFirstLineTarget(
                quoteHeading.items.single().blocks,
                quoteDepth = 0,
                style = style,
            )
        assertTrue(quoteHeadingTarget is FirstLineTarget.Text)
        quoteHeadingTarget as FirstLineTarget.Text
        assertEquals(FirstLineLeafKind.Heading, quoteHeadingTarget.leafKind)
        assertEquals(style.heading(1), quoteHeadingTarget.style)
        assertEquals(QuoteTopPadding, quoteHeadingTarget.topOffsetDp)

        val doubleQuoteHeading = parseBlocks("- > > # 标题").single() as MarkdownList
        val doubleQuoteTarget =
            resolveFirstLineTarget(
                doubleQuoteHeading.items.single().blocks,
                quoteDepth = 0,
                style = style,
            )
        assertTrue(doubleQuoteTarget is FirstLineTarget.Text)
        doubleQuoteTarget as FirstLineTarget.Text
        assertEquals(FirstLineLeafKind.Heading, doubleQuoteTarget.leafKind)
        assertEquals(style.heading(1), doubleQuoteTarget.style)
        assertEquals("仅最外层 quoteDepth==0 累加顶距", QuoteTopPadding, doubleQuoteTarget.topOffsetDp)

        val nestedQuoteTarget =
            resolveFirstLineTarget(
                quoteHeading.items.single().blocks,
                quoteDepth = 1,
                style = style,
            )
        assertEquals("外层已在引用中时不重复累加顶距", 0.dp, nestedQuoteTarget.topOffsetDp)

        val listQuote = parseBlocks("1. - > 正文").single() as MarkdownList
        val listQuoteTarget =
            resolveFirstLineTarget(listQuote.items.single().blocks, quoteDepth = 0, style = style)
        assertTrue(listQuoteTarget is FirstLineTarget.Text)
        listQuoteTarget as FirstLineTarget.Text
        assertEquals(FirstLineLeafKind.Paragraph, listQuoteTarget.leafKind)
        assertEquals(style.body, listQuoteTarget.style)
        assertEquals(QuoteTopPadding, listQuoteTarget.topOffsetDp)

        val alertList = parseBlocks("- > [!NOTE]\n  > 提示内容").single() as MarkdownList
        val alertTarget =
            resolveFirstLineTarget(alertList.items.single().blocks, quoteDepth = 0, style = style)
        assertTrue(alertTarget is FirstLineTarget.Text)
        alertTarget as FirstLineTarget.Text
        assertEquals(FirstLineLeafKind.Alert, alertTarget.leafKind)
        assertEquals(style.alertTitle, alertTarget.style)
        assertEquals(AlertVerticalPadding, alertTarget.topOffsetDp)

        val quotedAlert =
            MarkdownQuote(
                start = 1,
                blocks =
                    listOf(
                        MarkdownAlert(
                            start = 3,
                            kind = MarkdownAlertKind.Note,
                            blocks = emptyList(),
                        ),
                    ),
            )
        val quotedAlertTarget =
            resolveFirstLineTarget(listOf(quotedAlert), quoteDepth = 0, style = style)
        assertTrue(quotedAlertTarget is FirstLineTarget.Text)
        quotedAlertTarget as FirstLineTarget.Text
        assertEquals(FirstLineLeafKind.Alert, quotedAlertTarget.leafKind)
        assertEquals(style.alertTitle, quotedAlertTarget.style)
        assertEquals(QuoteTopPadding + AlertVerticalPadding, quotedAlertTarget.topOffsetDp)
    }

    @Test
    fun resolvesRulesAndFallbackBlocks() {
        // CommonMark 中 "- ---" 会解析为独立水平线而非列表项；列表内分隔线须用 "- ***"
        val ruleList = parseBlocks("- ***").single() as MarkdownList
        assertEquals(
            FirstLineTarget.Rule(topOffsetDp = 0.dp, nestedInList = false),
            resolveFirstLineTarget(ruleList.items.single().blocks, quoteDepth = 0, style = style),
        )

        val quoteRuleList = parseBlocks("- > ***").single() as MarkdownList
        assertEquals(
            FirstLineTarget.Rule(topOffsetDp = QuoteTopPadding, nestedInList = false),
            resolveFirstLineTarget(
                quoteRuleList.items.single().blocks,
                quoteDepth = 0,
                style = style,
            ),
        )

        val nestedRule =
            MarkdownList(
                start = 1,
                ordered = false,
                loose = false,
                items =
                    listOf(
                        MarkdownListItem(
                            start = 1,
                            number = 1,
                            checked = null,
                            blocks = listOf(MarkdownRule(3)),
                        ),
                    ),
            )
        assertEquals(
            FirstLineTarget.Rule(topOffsetDp = 0.dp, nestedInList = true),
            resolveFirstLineTarget(listOf(nestedRule), quoteDepth = 0, style = style),
        )

        val fallbackBlocks: List<List<MarkdownBlock>> =
            listOf(
                emptyList(),
                listOf(MarkdownCodeBlock(start = 1, language = "kt", code = "val x = 1")),
                listOf(
                    MarkdownTable(
                        start = 2,
                        alignments = listOf(MarkdownColumnAlign.Start),
                        header = listOf(MarkdownTableCell(3, AnnotatedString("A"), emptyList())),
                        rows = emptyList(),
                    ),
                ),
                listOf(MarkdownMath(start = 4, latex = "x", source = "\$\$x\$\$", layout = null)),
                listOf(MarkdownImageBlock(start = 5, path = "/tmp/a.png", alt = "图")),
                listOf(
                    MarkdownMediaBlock(
                        start = 6,
                        path = "/tmp/a.mp4",
                        caption = "视频",
                        isVideo = true,
                    ),
                ),
                listOf(MarkdownEmbedBlock(start = 7, path = "/tmp/a.html", title = "图表")),
                listOf(MarkdownCarousel(start = 8, slides = emptyList())),
            )
        for (blocks in fallbackBlocks) {
            val target = resolveFirstLineTarget(blocks, quoteDepth = 0, style = style)
            assertEquals(FirstLineTarget.Fallback(style.body, 0.dp), target)
            assertEquals(
                FirstLineTargetKey(
                    Int.MIN_VALUE,
                    FirstLineLeafKind.Fallback,
                    0.dp,
                    expectsSinkReport = false,
                ),
                target.cacheKey,
            )
        }
    }

    @Test
    fun cacheKeyIgnoresCheckedNumberTextHeadingLevelAndInvalidatesOnTypeOrTopOffset() {
        val basePara =
            MarkdownParagraph(start = 42, text = AnnotatedString("甲"), maths = emptyList())
        val updatedPara =
            MarkdownParagraph(start = 42, text = AnnotatedString("乙很长很长"), maths = emptyList())
        val k1 = resolveFirstLineTarget(listOf(basePara), quoteDepth = 0, style = style).cacheKey
        val k2 = resolveFirstLineTarget(listOf(updatedPara), quoteDepth = 0, style = style).cacheKey
        assertEquals("正文文本变化不应使缓存键失效", k1, k2)

        // checked 与 number 仅属于 MarkdownListItem，不进入 cacheKey
        val h2 =
            MarkdownHeading(
                start = 50,
                level = 2,
                text = AnnotatedString("标题"),
                maths = emptyList(),
            )
        val h1 =
            MarkdownHeading(
                start = 50,
                level = 1,
                text = AnnotatedString("标题"),
                maths = emptyList(),
            )
        assertEquals(
            "headingLevel 变化刻意排除出 cacheKey",
            resolveFirstLineTarget(listOf(h2), quoteDepth = 0, style = style).cacheKey,
            resolveFirstLineTarget(listOf(h1), quoteDepth = 0, style = style).cacheKey,
        )

        val sameStartHeading =
            MarkdownHeading(start = 42, level = 1, text = AnnotatedString("甲"), maths = emptyList())
        assertNotEquals(
            "同 start 从段落切换为标题必须失效",
            k1,
            resolveFirstLineTarget(listOf(sameStartHeading), quoteDepth = 0, style = style)
                .cacheKey,
        )

        val sameStartRule = MarkdownRule(start = 42)
        assertNotEquals(
            "同 start 切换为分隔线必须失效",
            k1,
            resolveFirstLineTarget(listOf(sameStartRule), quoteDepth = 0, style = style).cacheKey,
        )

        val quotedSamePara = MarkdownQuote(start = 40, blocks = listOf(basePara))
        assertNotEquals(
            "顶距变化（QuoteTopPadding）必须失效",
            k1,
            resolveFirstLineTarget(listOf(quotedSamePara), quoteDepth = 0, style = style).cacheKey,
        )

        val directRule = MarkdownRule(start = 70)
        val nestedRuleList =
            MarkdownList(
                start = 68,
                ordered = false,
                loose = false,
                items =
                    listOf(
                        MarkdownListItem(
                            start = 68,
                            number = 1,
                            checked = false,
                            blocks = listOf(MarkdownRule(start = 70)),
                        ),
                    ),
            )
        assertNotEquals(
            "嵌套列表分隔线与直接分隔线不得撞缓存键",
            resolveFirstLineTarget(listOf(nestedRuleList), quoteDepth = 0, style = style).cacheKey,
            resolveFirstLineTarget(listOf(directRule), quoteDepth = 0, style = style).cacheKey,
        )

        val directCode = MarkdownCodeBlock(start = 80, language = "kt", code = "val x = 1")
        val nestedCodeList =
            MarkdownList(
                start = 78,
                ordered = false,
                loose = false,
                items =
                    listOf(
                        MarkdownListItem(
                            start = 78,
                            number = 1,
                            checked = null,
                            blocks = listOf(directCode),
                        ),
                    ),
            )
        assertNotEquals(
            "嵌套列表回退块与直接回退块不得撞缓存键",
            resolveFirstLineTarget(listOf(nestedCodeList), quoteDepth = 0, style = style).cacheKey,
            resolveFirstLineTarget(listOf(directCode), quoteDepth = 0, style = style).cacheKey,
        )
    }

    @Test
    fun recursionDepthGuardReturnsFallback() {
        var block: MarkdownBlock =
            MarkdownParagraph(start = 99, text = AnnotatedString("深层"), maths = emptyList())
        repeat(20) { i -> block = MarkdownQuote(start = i, blocks = listOf(block)) }
        val target = resolveFirstLineTarget(listOf(block), quoteDepth = 0, style = style)
        assertTrue("超过递归深度上限应回退为 Fallback", target is FirstLineTarget.Fallback)
        assertEquals(false, target.expectsSinkReport)
        assertEquals(QuoteTopPadding, target.topOffsetDp)
    }

    @Test
    fun markdownListPrecomputesTaskAndDigitMetadata() {
        val plain = parseBlocks("- 甲\n- 乙").single() as MarkdownList
        assertEquals("普通无序列表 hasTaskItem 应为 false", false, plain.hasTaskItem)
        assertEquals("无序列表 maxNumberDigits 应为 1", 1, plain.maxNumberDigits)

        val mixed = parseBlocks("- [ ] 任务\n- 普通").single() as MarkdownList
        assertEquals("混合任务列表 hasTaskItem 应为 true", true, mixed.hasTaskItem)

        val ordered12 =
            MarkdownList(
                start = 0,
                ordered = true,
                loose = false,
                items =
                    (1..12).map { n ->
                        MarkdownListItem(
                            start = n,
                            number = n,
                            checked = null,
                            blocks = emptyList(),
                        )
                    },
            )
        assertEquals("1..12 有序列表最大位数应为 2", 2, ordered12.maxNumberDigits)
        assertEquals("纯有序列表 hasTaskItem 应为 false", false, ordered12.hasTaskItem)
    }

    private fun testMarkdownStyle(): MarkdownStyle {
        val body = TextStyle(fontSize = 16.sp, lineHeight = 25.sp)
        val headings =
            listOf(
                TextStyle(fontSize = 20.sp, lineHeight = 28.sp),
                TextStyle(fontSize = 18.sp, lineHeight = 26.sp),
                TextStyle(fontSize = 17.sp, lineHeight = 24.sp),
                TextStyle(fontSize = 16.sp, lineHeight = 24.sp),
                TextStyle(fontSize = 16.sp, lineHeight = 24.sp),
                TextStyle(fontSize = 16.sp, lineHeight = 24.sp),
            )
        val table = TextStyle(fontSize = 14.sp, lineHeight = 21.sp)
        val alertColors = AlertColors(Color.Blue, Color.Blue)
        return MarkdownStyle(
            tone = MarkdownTone.Answer,
            inline = MarkdownInlineStyle(linkColor = Color.Blue),
            secondaryColor = Color.DarkGray,
            textColor = Color.Black,
            body = body,
            headings = headings,
            code = table,
            table = table,
            tableHeader = table,
            orderedMarker = body,
            codeLabel = table,
            alertTitle = TextStyle(fontSize = 14.sp),
            hairline = Color.LightGray,
            divider = Color.LightGray,
            container = Color.White,
            quoteBar = Color.LightGray,
            checked = Color.Blue,
            alerts = MarkdownAlertKind.entries.associateWith { alertColors },
            mathSize = 17.sp,
            quoteMathSize = 16.sp,
            gapScale = 1f,
            metrics = ListMetrics(11f, 10f, 6f, 8f, 5f, 5f, 4f),
        )
    }
}

/** Robolectric 1.0x 真实基线/中线对齐测试（零大字号排版、零像素采样）。 */
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class MarkdownListAlignmentTest : ComposeUiTest() {
    @After
    fun restoreEngine() {
        MathTypesetter.engine = RaTeXMathEngine
    }

    @Test
    fun orderedMarkerAlignsRealBaselineAcrossVariants() {
        MathTypesetter.engine = MathEngine { _, _ ->
            MathLayout(widthEm = 1.6f, heightEm = 2.4f, depthEm = 1.4f)
        }
        val md =
            """
            1. 普通段落首行文本
            2. # 一级标题列表项
            3. #### 四级标题列表项
            4. > 引用块正文
            5. > # 引用内一级标题
            6. > [!NOTE]
               > 提示块内正文
            7. - > 嵌套列表引用正文
            8. 分式 ${'$'}\frac{a}{b}${'$'} 正文
            """
                .trimIndent()
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                StaticMarkdown(md, MarkdownTone.Answer, Modifier.width(360.dp))
            }
        }
        awaitNodes(hasText("嵌套列表引用正文"))

        val cases =
            listOf(
                "1." to "普通段落首行文本",
                "2." to "一级标题列表项",
                "3." to "四级标题列表项",
                "4." to "引用块正文",
                "5." to "引用内一级标题",
                "6." to Strings.markdownAlertNote(),
                "7." to "嵌套列表引用正文",
            )
        for ((marker, text) in cases) {
            assertEquals(
                "序号 $marker 与「$text」真实首行基线应相等",
                compose.onNodeWithText(text).firstLineBaselineInRoot(),
                compose.onNodeWithText(marker).firstLineBaselineInRoot(),
                1f,
            )
        }
        assertEquals(
            "序号 8. 与含高分式行真实首行基线应相等",
            compose.onNodeWithText("分式", substring = true).firstLineBaselineInRoot(),
            compose.onNodeWithText("8.").firstLineBaselineInRoot(),
            1f,
        )
    }

    @Test
    fun bulletCheckboxAndOrderedShareOpticalCenterWithMathAndRule() {
        MathTypesetter.engine = MathEngine { _, _ ->
            MathLayout(widthEm = 1.6f, heightEm = 2.4f, depthEm = 1.4f)
        }
        lateinit var bodyMetrics: TextLineMetricsSnapshot
        lateinit var orderedMetrics: TextLineMetricsSnapshot
        val mdBulletPara = "- 无序普通段落"
        val mdCheckboxPara = "- [ ] 任务普通段落"
        val mdBulletMath = "- 无序高分式 ${'$'}\\frac{a}{b}${'$'} 文本"
        val mdCheckboxMath = "- [x] 任务高分式 ${'$'}\\frac{a}{b}${'$'} 文本"
        val mdBulletRule = "- ***"
        val mdCheckboxRule = "- [ ] ***"
        val mdOrderedRule = "1. ***"
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                val style = rememberMarkdownStyle(MarkdownTone.Answer)
                bodyMetrics = rememberTextLineMetrics(style.body)
                orderedMetrics = rememberTextLineMetrics(style.orderedMarker)
                Column(Modifier.width(340.dp)) {
                    TaggedList(mdBulletPara, "r_bullet_para", style)
                    TaggedList(mdCheckboxPara, "r_check_para", style)
                    TaggedList(mdBulletMath, "r_bullet_math", style)
                    TaggedList(mdCheckboxMath, "r_check_math", style)
                    TaggedList(mdBulletRule, "r_bullet_rule", style)
                    TaggedList(mdCheckboxRule, "r_check_rule", style)
                    TaggedList(mdOrderedRule, "r_ordered_rule", style)
                }
            }
        }
        awaitNodes(hasText("任务高分式", substring = true))

        val bulletParaTextCenter =
            compose.onNodeWithText("无序普通段落").firstLineOpticalCenterInRoot(bodyMetrics)
        assertEquals(
            "圆点中线应与普通段落光学中线对齐",
            bulletParaTextCenter,
            compose.nodeCenterY(LIST_BULLET_MARKER_TAG, "r_bullet_para"),
            1f,
        )

        val checkParaTextCenter =
            compose.onNodeWithText("任务普通段落").firstLineOpticalCenterInRoot(bodyMetrics)
        assertEquals(
            "复选框中线应与普通段落光学中线对齐",
            checkParaTextCenter,
            compose.nodeCenterY(LIST_CHECKBOX_MARKER_TAG, "r_check_para"),
            1f,
        )

        val bulletMathCenter =
            compose
                .onNodeWithText("无序高分式", substring = true)
                .firstLineOpticalCenterInRoot(bodyMetrics)
        assertEquals(
            "圆点中线应与高分式首行光学中线对齐",
            bulletMathCenter,
            compose.nodeCenterY(LIST_BULLET_MARKER_TAG, "r_bullet_math"),
            1f,
        )

        val checkMathCenter =
            compose
                .onNodeWithText("任务高分式", substring = true)
                .firstLineOpticalCenterInRoot(bodyMetrics)
        assertEquals(
            "复选框中线应与高分式首行光学中线对齐",
            checkMathCenter,
            compose.nodeCenterY(LIST_CHECKBOX_MARKER_TAG, "r_check_math"),
            1f,
        )

        val bulletRuleDelta =
            compose.nodeCenterY(LIST_BULLET_MARKER_TAG, "r_bullet_rule") -
                compose.nodeCenterY(MARKDOWN_RULE_TAG, "r_bullet_rule")
        val checkRuleDelta =
            compose.nodeCenterY(LIST_CHECKBOX_MARKER_TAG, "r_check_rule") -
                compose.nodeCenterY(MARKDOWN_RULE_TAG, "r_check_rule")
        val orderedRuleCenter =
            compose
                .onNode(hasText("1.") and hasAnyAncestor(hasTestTag("r_ordered_rule")))
                .firstLineOpticalCenterInRoot(orderedMetrics)
        val orderedRuleDelta =
            orderedRuleCenter - compose.nodeCenterY(MARKDOWN_RULE_TAG, "r_ordered_rule")
        assertEquals("圆点与分隔线中线共线", 0f, bulletRuleDelta, 1f)
        assertEquals("复选框与分隔线中线共线", 0f, checkRuleDelta, 1f)
        assertEquals("有序序号与分隔线中线共线", 0f, orderedRuleDelta, 1f)
    }

    @Test
    fun togglingCheckedReusesCacheAndStaysAligned() {
        var checked by mutableStateOf(false)
        lateinit var bodyMetrics: TextLineMetricsSnapshot
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                val style = rememberMarkdownStyle(MarkdownTone.Answer)
                bodyMetrics = rememberTextLineMetrics(style.body)
                val item =
                    MarkdownListItem(
                        start = 10,
                        number = 1,
                        checked = checked,
                        blocks =
                            listOf(
                                MarkdownParagraph(
                                    start = 14,
                                    text = AnnotatedString("可切换任务项"),
                                    maths = emptyList(),
                                ),
                            ),
                    )
                val list =
                    MarkdownList(start = 10, ordered = false, loose = false, items = listOf(item))
                Box(Modifier.width(300.dp).testTag("toggle_row")) {
                    ListItemRow(list, item, MarkdownScope(style, null))
                }
            }
        }
        compose.waitForIdle()
        val beforeTextCenter =
            compose.onNodeWithText("可切换任务项").firstLineOpticalCenterInRoot(bodyMetrics)
        val beforeCheckCenter = compose.nodeCenterY(LIST_CHECKBOX_MARKER_TAG, "toggle_row")
        assertEquals("切换前复选框与文字光学中线对齐", beforeTextCenter, beforeCheckCenter, 1f)

        compose.runOnUiThread { checked = true }
        compose.waitForIdle()
        val afterTextCenter =
            compose.onNodeWithText("可切换任务项").firstLineOpticalCenterInRoot(bodyMetrics)
        val afterCheckCenter = compose.nodeCenterY(LIST_CHECKBOX_MARKER_TAG, "toggle_row")
        assertEquals("切换后复选框与文字光学中线仍对齐", afterTextCenter, afterCheckCenter, 1f)
        assertEquals("切换前后文本中线零抖动", beforeTextCenter, afterTextCenter, 0.5f)
    }

    @Test
    fun streamingSameStartBlockTypeSwitchFallsBackImmediately() {
        var mode by mutableStateOf(0)
        lateinit var orderedMetrics: TextLineMetricsSnapshot
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                val style = rememberMarkdownStyle(MarkdownTone.Answer)
                orderedMetrics = rememberTextLineMetrics(style.orderedMarker)
                val firstBlock: MarkdownBlock =
                    when (mode) {
                        0 ->
                            MarkdownParagraph(
                                start = 10,
                                text = AnnotatedString("流式首块"),
                                maths = emptyList(),
                            )
                        1 ->
                            MarkdownHeading(
                                start = 10,
                                level = 1,
                                text = AnnotatedString("流式首块"),
                                maths = emptyList(),
                            )
                        else -> MarkdownRule(start = 10)
                    }
                val item =
                    MarkdownListItem(
                        start = 8,
                        number = 1,
                        checked = null,
                        blocks = listOf(firstBlock),
                    )
                val list =
                    MarkdownList(start = 8, ordered = true, loose = false, items = listOf(item))
                Box(Modifier.width(320.dp).testTag("switch_row")) {
                    ListItemRow(list, item, MarkdownScope(style, null))
                }
            }
        }
        compose.waitForIdle()
        assertEquals(
            "初始段落基线对齐",
            compose.onNodeWithText("流式首块").firstLineBaselineInRoot(),
            compose.onNodeWithText("1.").firstLineBaselineInRoot(),
            1f,
        )

        compose.runOnUiThread { mode = 1 }
        compose.waitForIdle()
        assertEquals(
            "同 start 切换为一级标题后立刻对齐新基线",
            compose.onNodeWithText("流式首块").firstLineBaselineInRoot(),
            compose.onNodeWithText("1.").firstLineBaselineInRoot(),
            1f,
        )

        compose.runOnUiThread { mode = 2 }
        compose.waitForIdle()
        val orderedCenter =
            compose
                .onNode(hasText("1.") and hasAnyAncestor(hasTestTag("switch_row")))
                .firstLineOpticalCenterInRoot(orderedMetrics)
        assertEquals(
            "切换为分隔线后序号中线与分隔线中心对齐",
            compose.nodeCenterY(MARKDOWN_RULE_TAG, "switch_row"),
            orderedCenter,
            1f,
        )
    }

    @Test
    fun nestedRuleSwitchToDirectRuleClearsStaleAnchor() {
        var nested by mutableStateOf(true)
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                val style = rememberMarkdownStyle(MarkdownTone.Answer)
                val blocks: List<MarkdownBlock> =
                    if (nested) {
                        listOf(
                            MarkdownList(
                                start = 10,
                                ordered = false,
                                loose = false,
                                items =
                                    listOf(
                                        MarkdownListItem(
                                            start = 10,
                                            number = 1,
                                            checked = false,
                                            blocks = listOf(MarkdownRule(start = 16)),
                                        ),
                                    ),
                            ),
                        )
                    } else {
                        listOf(MarkdownRule(start = 10))
                    }
                val item = MarkdownListItem(start = 8, number = 1, checked = null, blocks = blocks)
                val list =
                    MarkdownList(start = 8, ordered = false, loose = false, items = listOf(item))
                Box(Modifier.width(320.dp).testTag("nested_rule_switch")) {
                    ListItemRow(list, item, MarkdownScope(style, null))
                }
            }
        }
        compose.waitForIdle()
        compose.runOnUiThread { nested = false }
        compose.waitForIdle()
        val bulletCenter = compose.nodeCenterY(LIST_BULLET_MARKER_TAG, "nested_rule_switch")
        val ruleCenter = compose.nodeCenterY(MARKDOWN_RULE_TAG, "nested_rule_switch")
        assertEquals(
            "从嵌套任务分隔线切到直接分隔线后圆点必须对齐当前分隔线而非陈旧锚点",
            ruleCenter,
            bulletCenter,
            1f,
        )
    }

    @Test
    fun outOfBandFirstLineGrowthRemeasuresTotalHeightWithoutOverlap() {
        MathTypesetter.engine = MathEngine { _, _ ->
            MathLayout(widthEm = 1.6f, heightEm = 3.2f, depthEm = 1.8f)
        }
        var withMath by mutableStateOf(false)
        val coordinator = RevealCoordinator()
        coordinator.onResume("")
        coordinator.onDocumentShown("", coordinator.epoch, "")
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                val style = rememberMarkdownStyle(MarkdownTone.Answer)
                val md =
                    if (withMath) {
                        "1. 首行含高分式 ${'$'}\\frac{a}{b}${'$'} 文本\n2. 第二项正文"
                    } else {
                        "1. 首行短句\n2. 第二项正文"
                    }
                val doc = remember(md, style.inline) { parseStaticDocument(md, style.inline) }
                Column(Modifier.width(340.dp).height(600.dp)) {
                    MarkdownBlocks(doc.blocks, MarkdownScope(style, coordinator))
                }
            }
        }
        compose.waitForIdle()
        compose.runOnUiThread { withMath = true }
        compose.waitForIdle()

        val marker1 = compose.onNodeWithText("1.").fetchSemanticsNode().boundsInRoot
        val marker2 = compose.onNodeWithText("2.").fetchSemanticsNode().boundsInRoot
        assertTrue(
            "带外首行增高后第 1 项必须重测 totalHeight，不得与第 2 项重叠（m1Bottom=${marker1.bottom}, m2Top=${marker2.top}）",
            marker2.top >= marker1.bottom - 0.5f,
        )
    }

    @Test
    fun orderedMarkerWidthCacheScalesMonotonicallyAndFitsRealOrderedItems() {
        val w1 = measureOrderedMarkerWidthPx(typeface = null, sizePx = 52f, maxDigits = 1)
        val w1Cached = measureOrderedMarkerWidthPx(typeface = null, sizePx = 52f, maxDigits = 1)
        val w2 = measureOrderedMarkerWidthPx(typeface = null, sizePx = 52f, maxDigits = 2)
        val w3 = measureOrderedMarkerWidthPx(typeface = null, sizePx = 52f, maxDigits = 3)
        assertEquals("同键宽度缓存应稳定一致", w1, w1Cached, 0f)
        assertTrue("2 位序号槽宽应大于 1 位（w1=$w1, w2=$w2）", w2 > w1)
        assertTrue("3 位序号槽宽应大于 2 位（w2=$w2, w3=$w3）", w3 > w2)
    }

    @Test
    fun highMathAndQuoteNestedRevealDoesNotOverlapOrJumpHeight() {
        MathTypesetter.engine = MathEngine { _, _ ->
            MathLayout(widthEm = 1.6f, heightEm = 2.4f, depthEm = 1.4f)
        }
        val md =
            """
            1. 引导段包含高分式 ${'$'}\frac{a}{b}${'$'} 且拆解如下：
               - 第一条子项文本
               - 第二条子项文本
            2. > 引用内引导段同样包含说明：
               - 引用后子项文本
            """
                .trimIndent()
        val coordinator = RevealCoordinator()
        coordinator.onResume("")
        coordinator.onDocumentShown("", coordinator.epoch, "")
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                val style = rememberMarkdownStyle(MarkdownTone.Answer)
                val doc = remember(md, style.inline) { parseStaticDocument(md, style.inline) }
                Column(Modifier.width(360.dp).height(900.dp)) {
                    MarkdownBlocks(
                        blocks = doc.blocks,
                        scope = MarkdownScope(style, coordinator),
                        modifier = Modifier.fillMaxWidth().testTag("reveal_list"),
                    )
                }
            }
        }
        compose.waitForIdle()
        val initialHeight =
            compose.onNodeWithTag("reveal_list").getUnclippedBoundsInRoot().let {
                it.bottom - it.top
            }
        assertTrue("未显现期高度应保持正常量级：$initialHeight", initialHeight in 1.dp..400.dp)

        compose.runOnUiThread {
            coordinator.step(0.1f)
            coordinator.catchUp()
        }
        compose.waitForIdle()
        val intro = compose.onNodeWithText("引导段包含高分式", substring = true).getUnclippedBoundsInRoot()
        val sub1 = compose.onNodeWithText("第一条子项文本").getUnclippedBoundsInRoot()
        val quoteIntro =
            compose.onNodeWithText("引用内引导段", substring = true).getUnclippedBoundsInRoot()
        val quoteSub = compose.onNodeWithText("引用后子项文本").getUnclippedBoundsInRoot()
        assertTrue(
            "高分式项显现后子项不得与首段重叠：intro=$intro sub1=$sub1",
            sub1.top >= intro.bottom,
        )
        assertTrue(
            "引用嵌套项显现后子项不得与引用首段重叠：quoteIntro=$quoteIntro quoteSub=$quoteSub",
            quoteSub.top >= quoteIntro.bottom,
        )
        val finalHeight =
            compose.onNodeWithTag("reveal_list").getUnclippedBoundsInRoot().let {
                it.bottom - it.top
            }
        assertTrue("显现完成后高度保持合理且无百万像素跳高：$finalHeight", finalHeight in 40.dp..600.dp)
    }

    @Test
    fun textSelectionPreservesMarkerAndItemReadingOrder() {
        val md =
            """
            1. 第一项列表正文
            2. > 第二项引用正文
            """
                .trimIndent()
        lateinit var registry: SelectableBlockRegistry
        lateinit var containerCoords: LayoutCoordinates
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                TextSelectionContainer(
                    Modifier.width(340.dp).testTag("sel_list").onGloballyPositioned {
                        containerCoords = it
                    },
                ) {
                    registry = checkNotNull(LocalSelectableBlockRegistry.current)
                    StaticMarkdown(md, MarkdownTone.Answer)
                }
            }
        }
        awaitNodes(hasText("第二项引用正文"))
        val m1 = compose.onNodeWithText("1.").getBoundsInRoot()
        val t1 = compose.onNodeWithText("第一项列表正文").getBoundsInRoot()
        val m2 = compose.onNodeWithText("2.").getBoundsInRoot()
        val t2 = compose.onNodeWithText("第二项引用正文").getBoundsInRoot()
        assertTrue("序号 1. 应位于正文左侧", m1.right <= t1.left)
        assertTrue("序号 2. 应位于引用正文左侧", m2.right <= t2.left)
        assertTrue("第一项应在第二项上方", t1.bottom <= t2.top)

        val startWindow =
            containerCoords.localToWindow(
                with(compose.density) {
                    Offset(((m1.left + m1.right) / 2).toPx(), ((m1.top + m1.bottom) / 2).toPx())
                },
            )
        val endWindow =
            containerCoords.localToWindow(
                with(compose.density) {
                    Offset((t2.left + 24.dp).toPx(), ((t2.top + t2.bottom) / 2).toPx())
                },
            )
        val anchor = registry.resolveAnchor(containerCoords, startWindow)
        assertTrue("应能从序号 1. 解析出选区锚点", anchor != null)
        val range = registry.globalRangeFor(containerCoords, anchor!!, endWindow)
        assertTrue("从序号 1. 拖到第二项应产出正向连续选区：$range", range != null && range.length > 2)
    }

    @androidx.compose.runtime.Composable
    private fun TaggedList(md: String, tag: String, style: MarkdownStyle) {
        val doc = remember(md, style.inline) { parseStaticDocument(md, style.inline) }
        Box(Modifier.fillMaxWidth().testTag(tag)) {
            MarkdownBlocks(doc.blocks, MarkdownScope(style, null))
        }
    }

    private fun androidx.compose.ui.test.junit4.ComposeContentTestRule.nodeCenterY(
        tag: String,
        ancestorTag: String,
    ): Float {
        val node =
            onNode(hasTestTag(tag) and hasAnyAncestor(hasTestTag(ancestorTag))).fetchSemanticsNode()
        return node.positionInRoot.y + node.size.height / 2f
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

    private fun SemanticsNodeInteraction.firstLineOpticalCenterInRoot(
        @Suppress("UNUSED_PARAMETER") metrics: TextLineMetricsSnapshot,
    ): Float {
        val node = fetchSemanticsNode()
        val layouts = mutableListOf<TextLayoutResult>()
        assertTrue(
            "节点缺少 GetTextLayoutResult 语义",
            node.config[SemanticsActions.GetTextLayoutResult].action?.invoke(layouts) == true,
        )
        val layout = layouts.first()
        return node.positionInRoot.y + (layout.getLineTop(0) + layout.getLineBottom(0)) / 2f
    }
}
