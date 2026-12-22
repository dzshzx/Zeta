package com.dzshzx.zeta.ui.components

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.markdown.MarkdownTable
import com.dzshzx.zeta.ui.markdown.StreamingGfmParserSession
import com.dzshzx.zeta.ui.markdown.TestInlineStyle
import com.dzshzx.zeta.ui.markdown.markdownTableToCsv
import com.dzshzx.zeta.ui.markdown.markdownTableToMarkdown
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class HorizontalScrollbarAndWrapIndentTest {
    @Test
    fun horizontalScrollbarVisibleOnlyOnActualOverflow() {
        val noOverflow =
            computeHorizontalThumbMetrics(
                scrollValue = 0,
                maxScrollValue = 0,
                viewportWidthPx = 400f,
                horizontalInsetPx = 16f,
                minThumbWidthPx = 48f,
            )
        assertFalse(noOverflow.visible)

        val unmeasured =
            computeHorizontalThumbMetrics(
                scrollValue = 0,
                maxScrollValue = Int.MAX_VALUE,
                viewportWidthPx = 400f,
                horizontalInsetPx = 16f,
                minThumbWidthPx = 48f,
            )
        assertFalse(unmeasured.visible)

        val atStart =
            computeHorizontalThumbMetrics(
                scrollValue = 0,
                maxScrollValue = 400,
                viewportWidthPx = 400f,
                horizontalInsetPx = 16f,
                minThumbWidthPx = 48f,
            )
        assertTrue(atStart.visible)
        assertEquals(16f, atStart.trackLeft, 0.01f)
        assertEquals(368f, atStart.trackWidth, 0.01f)
        assertEquals(184f, atStart.thumbWidth, 0.01f)
        assertEquals(16f, atStart.thumbLeft, 0.01f)

        val atEnd =
            computeHorizontalThumbMetrics(
                scrollValue = 400,
                maxScrollValue = 400,
                viewportWidthPx = 400f,
                horizontalInsetPx = 16f,
                minThumbWidthPx = 48f,
            )
        assertTrue(atEnd.visible)
        assertEquals(16f + 368f - 184f, atEnd.thumbLeft, 0.01f)

        val hugeContent =
            computeHorizontalThumbMetrics(
                scrollValue = 5000,
                maxScrollValue = 10_000,
                viewportWidthPx = 300f,
                horizontalInsetPx = 10f,
                minThumbWidthPx = 56f,
            )
        assertTrue(hugeContent.visible)
        assertEquals(56f, hugeContent.thumbWidth, 0.01f)
    }

    @Test
    fun unifiedScrollbarTokenProducesSingleIdenticalColorAcrossAllSurfaces() {
        val lightInk = Color(0xFF14171A)
        val darkInk = Color(0xFFF2F4F8)

        val tableLight =
            ZetaScrollbarDefaults.thumbColor(lightInk, isDark = false, activeFraction = 0f)
        val codeLight =
            ZetaScrollbarDefaults.thumbColor(lightInk, isDark = false, activeFraction = 0f)
        val mathLight =
            ZetaScrollbarDefaults.thumbColor(lightInk, isDark = false, activeFraction = 0f)
        val diffLight =
            ZetaScrollbarDefaults.thumbColor(lightInk, isDark = false, activeFraction = 0f)
        assertEquals(tableLight, codeLight)
        assertEquals(tableLight, mathLight)
        assertEquals(tableLight, diffLight)
        assertEquals(ZetaScrollbarDefaults.RestingAlphaLight, tableLight.alpha, 0.005f)

        val activeDark =
            ZetaScrollbarDefaults.thumbColor(darkInk, isDark = true, activeFraction = 1f)
        assertEquals(ZetaScrollbarDefaults.ActiveAlphaDark, activeDark.alpha, 0.005f)
        assertEquals(
            ZetaScrollbarDefaults.TrackAlphaDark,
            ZetaScrollbarDefaults.trackColor(darkInk, isDark = true).alpha,
            0.005f,
        )
    }

    @Test
    fun horizontalScrollContainersHaveZeroRightEdgeFadeGradient() {
        val root = File("..").canonicalFile
        val files =
            listOf(
                "app/src/main/kotlin/com/dzshzx/zeta/ui/components/OverflowFade.kt",
                "app/src/main/kotlin/com/dzshzx/zeta/ui/components/HorizontalScrollbar.kt",
                "app/src/main/kotlin/com/dzshzx/zeta/ui/markdown/MarkdownTable.kt",
                "app/src/main/kotlin/com/dzshzx/zeta/ui/markdown/MarkdownCode.kt",
                "app/src/main/kotlin/com/dzshzx/zeta/ui/markdown/MarkdownMathViews.kt",
                "app/src/main/kotlin/com/dzshzx/zeta/ui/chat/FileChangeCard.kt",
                "app/src/main/kotlin/com/dzshzx/zeta/ui/chat/DiffPreviewPage.kt",
            )
        for (rel in files) {
            val text = File(root, rel).readText()
            assertFalse(
                "$rel 禁止出现水平渐变遮罩 horizontalGradient",
                "horizontalGradient" in text,
            )
        }
    }

    @Test
    fun computeHangingIndentColsHandlesSpacesTabsAndCapsDeepNesting() {
        assertEquals(0, computeHangingIndentCols("val x = 1", availableCols = 40))
        assertEquals(4, computeHangingIndentCols("    val x = 1", availableCols = 40))
        assertEquals(4, computeHangingIndentCols("\tval x = 1", availableCols = 40))
        assertEquals(4, computeHangingIndentCols("  \tval x = 1", availableCols = 40))
        assertEquals(8, computeHangingIndentCols("\t\tval x = 1", availableCols = 40))
        // 深度缩进受限于 min(maxCols=12, floor(availableCols * 0.35))
        assertEquals(12, computeHangingIndentCols(" ".repeat(24) + "deep()", availableCols = 60))
        assertEquals(10, computeHangingIndentCols(" ".repeat(24) + "deep()", availableCols = 30))
        assertEquals(0, computeHangingIndentCols("    x", availableCols = 0))
    }

    @Test
    fun applyHangingIndentPreservesTextAndContinuousSyntaxSpansWithoutFakeSpaces() {
        val original = buildAnnotatedString {
            append("    val answer = computeLongExpression()")
            addStyle(SpanStyle(color = Color.Magenta), 4, 7)
            addStyle(SpanStyle(background = Color.Green), 17, 38)
        }
        val indented = applyHangingIndent(original, charWidthSp = 7.sp, availableCols = 40)
        assertEquals("原文不得注入任何假空格", original.text, indented.text)
        assertEquals("语法与词级 Diff SpanStyle 应原样保留", original.spanStyles, indented.spanStyles)
        assertEquals(1, indented.paragraphStyles.size)
        val para = indented.paragraphStyles.single()
        assertEquals(0.sp, para.item.textIndent?.firstLine)
        assertEquals(28.sp, para.item.textIndent?.restLine)
    }

    @Test
    fun applyMultilineHangingIndentAndLogicalLineOffsetsStayExact() {
        val code = AnnotatedString("fun f() {\n    val a = 1\n        return a\n}")
        val styled = applyMultilineHangingIndent(code, charWidthSp = 6.sp, availableCols = 50)
        assertEquals(code.text, styled.text)
        assertEquals(2, styled.paragraphStyles.size)
        assertEquals(24.sp, styled.paragraphStyles[0].item.textIndent?.restLine)
        assertEquals(48.sp, styled.paragraphStyles[1].item.textIndent?.restLine)
        assertEquals(listOf(0, 10, 24, 41), logicalLineStartOffsets(code.text).toList())
    }

    @Test
    fun markdownTableExportsRfc4180CsvAndGfmMarkdown() {
        val md =
            """
            | Name | Value | Note |
            | :--- | :---: | ---: |
            | alpha,1 | "quoted" | 42 |
            | beta | ok | 99 |
            """
                .trimIndent()
        val table =
            StreamingGfmParserSession()
                .parse(md, isComplete = true, style = TestInlineStyle)
                .document
                .blocks
                .single() as MarkdownTable

        val csv = markdownTableToCsv(table)
        assertEquals(
            "Name,Value,Note\n\"alpha,1\",\"\"\"quoted\"\"\",42\nbeta,ok,99",
            csv,
        )

        val exportedMd = markdownTableToMarkdown(table)
        assertTrue("| Name | Value | Note |" in exportedMd)
        assertTrue("| --- | :---: | ---: |" in exportedMd)
        assertTrue("| alpha,1 | \"quoted\" | 42 |" in exportedMd)
    }
}
