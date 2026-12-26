package com.dzshzx.zeta.ui.components

import android.app.Application
import android.graphics.Canvas as AndroidCanvas
import android.graphics.Paint
import android.graphics.Rect as AndroidRect
import android.graphics.Typeface
import android.graphics.text.MeasuredText
import android.os.LocaleList as AndroidLocaleList
import androidx.compose.ui.graphics.Canvas as ComposeCanvas
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextMeasurer
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontSynthesis
import androidx.compose.ui.text.font.createFontFamilyResolver
import androidx.compose.ui.text.intl.LocaleList as ComposeLocaleList
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.sp
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.ui.chat.markdownSourceText
import com.dzshzx.zeta.ui.markdown.ListMetrics
import com.dzshzx.zeta.ui.markdown.MarkdownStyle
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.TestInlineStyle
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [37])
class InlineCodeComposeContractTest {
    private val app: Application
        get() = ApplicationProvider.getApplicationContext()

    private val density = Density(3f, 1f)

    private class RecordingTextPaintCanvas : AndroidCanvas() {
        data class TextRun(
            val text: String?,
            val start: Int,
            val end: Int,
            val y: Float,
            val textSize: Float,
        )

        val runs = ArrayList<TextRun>()
        private var translateY = 0f
        private val savedStates = ArrayList<Pair<Int, Float>>()

        override fun getClipBounds(bounds: AndroidRect): Boolean {
            bounds.set(0, 0, 4000, 4000)
            return true
        }

        override fun quickReject(left: Float, top: Float, right: Float, bottom: Float): Boolean =
            false

        @Suppress("OVERRIDE_DEPRECATION", "DEPRECATION")
        override fun quickReject(
            left: Float,
            top: Float,
            right: Float,
            bottom: Float,
            type: EdgeType,
        ): Boolean = false

        override fun save(): Int {
            val count = super.save()
            savedStates.add(count to translateY)
            return count
        }

        override fun restore() {
            if (savedStates.isNotEmpty()) {
                translateY = savedStates.removeAt(savedStates.lastIndex).second
            }
            super.restore()
        }

        override fun restoreToCount(saveCount: Int) {
            while (savedStates.isNotEmpty() && savedStates.last().first >= saveCount) {
                translateY = savedStates.removeAt(savedStates.lastIndex).second
            }
            super.restoreToCount(saveCount)
        }

        override fun translate(dx: Float, dy: Float) {
            translateY += dy
            super.translate(dx, dy)
        }

        override fun drawTextRun(
            text: MeasuredText,
            start: Int,
            end: Int,
            contextStart: Int,
            contextEnd: Int,
            x: Float,
            y: Float,
            isRtl: Boolean,
            paint: Paint,
        ) {
            if (start < end) {
                runs +=
                    TextRun(
                        text = null,
                        start = start,
                        end = end,
                        y = translateY + y,
                        textSize = paint.textSize,
                    )
            }
        }

        override fun drawTextRun(
            text: CharSequence,
            start: Int,
            end: Int,
            contextStart: Int,
            contextEnd: Int,
            x: Float,
            y: Float,
            isRtl: Boolean,
            paint: Paint,
        ) {
            if (start < end && end <= text.length) {
                runs +=
                    TextRun(
                        text = text.subSequence(start, end).toString(),
                        start = start,
                        end = end,
                        y = translateY + y,
                        textSize = paint.textSize,
                    )
            }
        }

        override fun drawTextRun(
            text: CharArray,
            index: Int,
            count: Int,
            contextIndex: Int,
            contextCount: Int,
            x: Float,
            y: Float,
            isRtl: Boolean,
            paint: Paint,
        ) {
            if (count > 0 && index + count <= text.size) {
                runs +=
                    TextRun(
                        text = String(text, index, count),
                        start = index,
                        end = index + count,
                        y = translateY + y,
                        textSize = paint.textSize,
                    )
            }
        }

        override fun drawText(
            text: CharSequence,
            start: Int,
            end: Int,
            x: Float,
            y: Float,
            paint: Paint,
        ) {
            if (start < end && end <= text.length) {
                runs +=
                    TextRun(
                        text = text.subSequence(start, end).toString(),
                        start = start,
                        end = end,
                        y = translateY + y,
                        textSize = paint.textSize,
                    )
            }
        }

        override fun drawText(
            text: String,
            start: Int,
            end: Int,
            x: Float,
            y: Float,
            paint: Paint,
        ) {
            if (start < end && end <= text.length) {
                runs +=
                    TextRun(
                        text = text.substring(start, end),
                        start = start,
                        end = end,
                        y = translateY + y,
                        textSize = paint.textSize,
                    )
            }
        }

        override fun drawText(text: String, x: Float, y: Float, paint: Paint) {
            if (text.isNotEmpty()) {
                runs +=
                    TextRun(
                        text = text,
                        start = 0,
                        end = text.length,
                        y = translateY + y,
                        textSize = paint.textSize,
                    )
            }
        }

        override fun drawText(
            text: CharArray,
            index: Int,
            count: Int,
            x: Float,
            y: Float,
            paint: Paint,
        ) {
            if (count > 0 && index + count <= text.size) {
                runs +=
                    TextRun(
                        text = String(text, index, count),
                        start = index,
                        end = index + count,
                        y = translateY + y,
                        textSize = paint.textSize,
                    )
            }
        }
    }

    private fun newMeasurer(): TextMeasurer =
        TextMeasurer(
            defaultFontFamilyResolver = createFontFamilyResolver(app),
            defaultDensity = density,
            defaultLayoutDirection = LayoutDirection.Ltr,
            defaultLocaleList = ComposeLocaleList("zh-Hans"),
        )

    private fun recordRun(
        layout: TextLayoutResult,
        annotated: AnnotatedString,
        token: String,
    ): RecordingTextPaintCanvas.TextRun {
        val spy = RecordingTextPaintCanvas()
        layout.multiParagraph.paint(ComposeCanvas(spy))
        val tokenStart = annotated.text.indexOf(token)
        val tokenEnd = tokenStart + token.length
        val match =
            spy.runs.firstOrNull { run ->
                run.text?.contains(token) == true ||
                    (run.text == null &&
                        tokenStart >= 0 &&
                        run.start <= tokenStart &&
                        run.end >= tokenEnd)
            }
        assertNotNull("未录制到包含 $token 的 text run，已录制：${spy.runs}", match)
        return match!!
    }

    private fun assertMatchesPaint(
        annotated: AnnotatedString,
        style: TextStyle,
        token: String,
    ): PreparedCodeRange {
        val layout = newMeasurer().measure(text = annotated, style = style)
        val prepared = prepareInlineCode(layout, annotated)
        assertNotNull("prepareInlineCode 不应返回 null", prepared)
        val range = prepared!!.ranges.single()
        val run = recordRun(layout, annotated, token)
        val line = layout.getLineForOffset(annotated.text.indexOf(token))
        val observedShift = run.y - layout.getLineBaseline(line)
        assertEquals("textSize 契约不一致", range.codePx, run.textSize, 0.01f)
        assertEquals("baselineShift 契约不一致", range.shiftPx, observedShift, 0.01f)
        return range
    }

    private fun sampleMarkdownStyle(): MarkdownStyle {
        val text = TextStyle(fontSize = 16.sp, lineHeight = 25.sp)
        val metrics =
            ListMetrics(
                looseItemGap = 10f,
                blockItemGap = 8f,
                tightItemGap = 6f,
                compactBoxGap = 8f,
                compactTextGap = 5f,
                dotDiameter = 5f,
                squareSide = 4f,
            )
        return MarkdownStyle(
            tone = MarkdownTone.Answer,
            inline = TestInlineStyle,
            secondaryColor = Color.LightGray,
            textColor = Color.Black,
            body = text,
            headings = List(6) { text },
            code = text,
            table = text,
            tableHeader = text,
            orderedMarker = text,
            codeLabel = text,
            alertTitle = text,
            hairline = Color.LightGray,
            divider = Color.LightGray,
            container = Color.White,
            quoteBar = Color.LightGray,
            checked = Color.Blue,
            alerts = emptyMap(),
            mathSize = 16.sp,
            quoteMathSize = 16.sp,
            gapScale = 1f,
            metrics = metrics,
        )
    }

    @Test
    fun inlineCodeMatchesComposePaintMetrics() {
        val text = buildAnnotatedString {
            append("正文 ")
            withInlineCode { append("codeTok") }
            append(" 结束")
        }
        val range =
            assertMatchesPaint(
                annotated = text,
                style = TextStyle(fontSize = 16.sp, lineHeight = 25.sp),
                token = "codeTok",
            )
        assertTrue("行内代码应存在负向 baselineShift", range.shiftPx < 0f)
    }

    @Test
    fun boldNestedInlineCodeMatchesComposePaintMetrics() {
        val text = buildAnnotatedString {
            append("前缀 ")
            withStyle(SpanStyle(fontWeight = ZetaFontWeight.Strong)) {
                withInlineCode { append("boldTok") }
            }
            append(" 后缀")
        }
        val range =
            assertMatchesPaint(
                annotated = text,
                style = TextStyle(fontSize = 16.sp, lineHeight = 25.sp),
                token = "boldTok",
            )
        assertTrue("加粗内嵌行内代码应存在负向 baselineShift", range.shiftPx < 0f)
    }

    @Test
    fun composerHeadingInlineCodeCompoundsEmSizesAndMatchesComposePaint() {
        val style = TextStyle(fontSize = 16.sp, lineHeight = 25.sp)
        val bodyPx = with(density) { 16.sp.toPx() }
        val text = markdownSourceText("# 标题 `hdrTok`", sampleMarkdownStyle())
        val range = assertMatchesPaint(annotated = text, style = style, token = "hdrTok")
        assertEquals("标题 outerPx 应为 bodyPx * 1.1f", bodyPx * 1.1f, range.outerPx, 0.5f)
        assertEquals("标题内行内代码 codePx 应叠乘 0.87em", bodyPx * 1.1f * 0.87f, range.codePx, 0.5f)
    }

    @Test
    fun swarmSeqRefInlineBlockHasZeroShiftAndBodyFontSize() {
        val style =
            TextStyle(
                fontSize = 14.sp,
                lineHeight = 21.sp,
                lineHeightStyle = EditorialLineHeightStyle,
            )
        val bodyPx = with(density) { 14.sp.toPx() }
        val text = buildAnnotatedString {
            append("引用 ")
            withInlineBlock(SpanStyle()) { append("seqTok") }
            append(" 说明")
        }
        val range = assertMatchesPaint(annotated = text, style = style, token = "seqTok")
        assertEquals(0f, range.shiftPx, 0.01f)
        assertEquals(bodyPx, range.codePx, 0.01f)
        assertEquals(bodyPx, range.outerPx, 0.01f)
    }

    @Test
    fun textLineMetricsUsesCjkFallbackAndCachesByKey() {
        val monoTypeface =
            createFontFamilyResolver(app)
                .resolve(
                    fontFamily = MonoFont,
                    fontWeight = ZetaFontWeight.Body,
                    fontStyle = FontStyle.Normal,
                    fontSynthesis = FontSynthesis.All,
                )
                .value as? Typeface
        assertNotNull("MonoFont 应能解析出真实 Typeface", monoTypeface)

        val first = measureTextLineMetrics(monoTypeface, 48f, "zh-Hans")
        val second = measureTextLineMetrics(monoTypeface, 48f, "zh-Hans")
        assertSame("同键二次调用应命中 LRU 缓存", first, second)
        assertTrue("CJK 回退 inkTop 应 < 0：${first.inkTop}", first.inkTop < 0f)
        assertTrue(
            "CJK 回退 opticalInkCenter 应 < 0：${first.opticalInkCenter}",
            first.opticalInkCenter < 0f,
        )
        assertTrue(
            "ascent (${first.ascent}) 应高于 inkTop (${first.inkTop})，排除顶部空隙",
            first.ascent < first.inkTop,
        )
        assertEquals((first.ascent + first.descent) / 2f, first.fontMetricsCenter, 0.001f)
        assertTrue(
            "fontMetricsCenter (${first.fontMetricsCenter}) 与 opticalInkCenter (${first.opticalInkCenter}) 应独立返回",
            first.fontMetricsCenter != first.opticalInkCenter,
        )
    }

    @Test
    fun textLineMetricsDefaultLocaleFollowsProcessLocaleChangeAndSharesCache() {
        val monoTypeface =
            createFontFamilyResolver(app)
                .resolve(
                    fontFamily = MonoFont,
                    fontWeight = ZetaFontWeight.Body,
                    fontStyle = FontStyle.Normal,
                    fontSynthesis = FontSynthesis.All,
                )
                .value as? Typeface
        assertNotNull("MonoFont 应能解析出真实 Typeface", monoTypeface)

        val prev = AndroidLocaleList.getDefault()
        try {
            AndroidLocaleList.setDefault(AndroidLocaleList.forLanguageTags("zh-Hans"))
            val zhDefault = measureTextLineMetrics(monoTypeface, 47f)
            val zhExplicit = measureTextLineMetrics(monoTypeface, 47f, "zh-Hans")
            assertSame("默认 locale 与显式同标签应共享同一缓存条目", zhExplicit, zhDefault)

            AndroidLocaleList.setDefault(AndroidLocaleList.forLanguageTags("en-US"))
            val enDefault = measureTextLineMetrics(monoTypeface, 47f)
            val enExplicit = measureTextLineMetrics(monoTypeface, 47f, "en-US")
            assertSame("切默认语言后应命中新 locale 对应缓存条目", enExplicit, enDefault)
            assertNotSame("进程内切默认语言后不得命中旧语言的空键缓存", zhDefault, enDefault)
        } finally {
            AndroidLocaleList.setDefault(prev)
        }
    }
}
