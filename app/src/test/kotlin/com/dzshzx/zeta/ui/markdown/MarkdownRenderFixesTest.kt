package com.dzshzx.zeta.ui.markdown

import android.graphics.Color as AndroidColor
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.text.BasicText
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.PlaceholderVerticalAlign
import androidx.compose.ui.text.TextMeasurer
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.createFontFamilyResolver
import androidx.compose.ui.text.style.TextDirection
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.ChatFind
import com.dzshzx.zeta.ui.chat.FindSegment
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalWrapLines
import io.ratex.DisplayList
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

/** 渲染层的几处边界：从右往左的逐字显现、折行状态的保存、块级公式复制原文、链接、占位尺寸、查找、公式引擎出错。 */
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class MarkdownRenderFixesTest : ComposeUiTest() {
    @After
    fun restoreEngine() {
        MathTypesetter.engine = RaTeXMathEngine
    }

    /** 从右往左的段落显现了一半：已显现的字在右边，左边还是空的。 */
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

    private fun inkColumns(bitmap: android.graphics.Bitmap, from: Int, to: Int): Int =
        (from until to).count { x ->
            (0 until bitmap.height).any { y -> AndroidColor.red(bitmap.getPixel(x, y)) < INK_RED }
        }

    /** 懒加载列表里，代码块滚出视野再滚回来（条目离开组合又重建），折行开关仍跟着改过的全局设置，不回到初始值。 */
    @Test
    fun wrapToggleSurvivesScrollingAway() {
        val listState = LazyListState()
        val filler = (1..60).joinToString("\n\n") { "第 $it 段" }
        val content = "```kotlin\nval x = 1\n```\n\n$filler"
        var wrapLines by mutableStateOf(false)
        compose.setContent {
            CompositionLocalProvider(
                LocalWrapLines provides wrapLines,
                LocalSetWrapLines provides { wrapLines = it },
            ) {
                ZetaTheme(darkTheme = false, windowBackdrop = false) {
                    LazyStaticMarkdown(content, MarkdownTone.Answer, listState = listState)
                }
            }
        }
        awaitNodes(hasText("val x = 1"))
        compose.onNodeWithContentDescription(Strings.markdownWrapLines()).performClick()
        compose.waitForIdle()
        assertTrue("点开关写回全局设置", wrapLines)
        compose.runOnIdle { runBlocking { listState.scrollToItem(50) } }
        compose.waitForIdle()
        compose.runOnIdle { runBlocking { listState.scrollToItem(0) } }
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.markdownUnwrapLines()).assertExists()
    }

    /** 块级公式复制出原文，换行照样保留；块的高度和单行写法一样，只占公式那一行。 */
    @Test
    fun blockMathKeepsNewlinesInItsText() {
        MathTypesetter.engine = MathEngine { _, _ -> MathLayout(2f, 0.8f, 0.3f) }
        val multi = "\$\$\na % 注释\n+ b\n\$\$"
        val single = "\$\$ a + b \$\$"
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                Column {
                    StaticMarkdown(multi, MarkdownTone.Answer, Modifier.testTag("multi"))
                    StaticMarkdown(single, MarkdownTone.Answer, Modifier.testTag("single"))
                }
            }
        }
        // 解析完成前带标签的是整段原文的占位文字，解析完换成块序列
        awaitNodes(hasTestTag("multi") and !hasText(multi))
        awaitNodes(hasTestTag("single") and !hasText(single))
        awaitNodes(hasText(multi))
        val multiHeight = compose.onNodeWithTag("multi").fetchSemanticsNode().size.height
        val singleHeight = compose.onNodeWithTag("single").fetchSemanticsNode().size.height
        assertEquals(singleHeight, multiHeight)
    }

    /** 跨行的原文拆成第一行一个公式占位、其余各行零尺寸占位，排版时公式占位不被换行拆开。 */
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

    /** 字号缩放 2 倍（Android 14 起是非线性的）时，占位的像素尺寸仍和给定的一致。 */
    @Test
    fun placeholderPixelsMatchUnderNonlinearFontScale() {
        RuntimeEnvironment.setFontScale(2f)
        val density = Density(app)
        // 非线性缩放生效：16sp 换出的像素小于线性的 16 × density × 2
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

    /** 不是 `file://` 的链接都交给外层处理器（悬浮窗里外层是悬浮窗自己的，见 OverlayUriHandlerTest），自己不发 Intent。 */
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

    /** `conversation://` 链接只交给会话点击回调，无论合法与否都不交给外层系统浏览器处理器。 */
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
        val handler = MarkdownUriHandler(outer, app) { convOpened += it }
        handler.openUri("conversation://11112222-aaaa-bbbb-cccc-1234567890ab")
        handler.openUri("conversation://bad")
        assertEquals(listOf("11112222-aaaa-bbbb-cccc-1234567890ab"), convOpened)
        assertEquals(emptyList<String>(), outerOpened)
    }

    /** 行内公式的 LaTeX 原文不参与查找：计数和高亮经同一个函数，偏移不变。 */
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

    /** 原生层抛出解析错误以外的运行时异常：只算这一个公式失败，之后的公式照常排。 */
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

    private companion object {
        const val TEXT = "text"

        /** 白底黑字：红色通道低于它的像素算字。 */
        const val INK_RED = 128
    }
}
