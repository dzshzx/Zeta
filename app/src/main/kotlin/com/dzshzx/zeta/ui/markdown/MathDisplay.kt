package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.InlineTextContent
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextMotion
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.overflowFade
import top.yukonga.miuix.kmp.basic.Text

/** 排好版的一个公式。共用代码只存着它，交回排出它的那个 [MathEngine] 去画（手机上包着 RaTeX 的 DisplayList）。 */
interface MathLayout

/** 公式的排版和绘制：RaTeX（[RaTeXMathEngine]，ui/markdown/RaTeXMath.kt）。 */
interface MathEngine {
    /** 排版；排不了（不认识的写法、引擎不可用）是 null，界面按原文显示。在后台线程上调用。 */
    fun layout(latex: String, displayMode: Boolean): MathLayout?

    /** 画块级公式 [block]，[layout] 是它排好的版。 */
    @Composable
    fun DisplayMath(
        block: MarkdownMath,
        layout: MathLayout,
        style: MarkdownStyle,
        inQuote: Boolean,
        reveal: SmoothTextRevealCoordinator?,
        modifier: Modifier,
    )

    /** 段落 [text] 里各行内公式 [specs] 的占位内容，键是占位的 id。 */
    @Composable
    fun inlineContent(
        text: AnnotatedString,
        specs: List<InlineMathSpec>,
        textStyle: TextStyle,
        fallbackColor: Color,
        maxInlineWidthDp: Dp?,
    ): Map<String, InlineTextContent>

    companion object {
        val current: MathEngine by lazy {
            RaTeXMathEngine()
        }
    }
}

/** 块级公式：排好版的交给 [MathEngine] 画；没排成的保留完整 LaTeX 原文，不丢字符，支持横向滚动与划词复制。 */
@Composable
fun MarkdownDisplayMathBlock(
    block: MarkdownMath,
    style: MarkdownStyle,
    inQuote: Boolean,
    reveal: SmoothTextRevealCoordinator?,
    modifier: Modifier = Modifier,
) {
    val layout = block.layout
    if (layout != null) {
        MathEngine.current.DisplayMath(block, layout, style, inQuote, reveal, modifier)
        return
    }
    val fallbackParagraph =
        remember(block.offset, block.rawSource) {
            MarkdownParagraph(offset = block.offset, text = AnnotatedString(block.rawSource))
        }
    val scrollState = rememberScrollState()
    val canScroll by
        remember(scrollState) { derivedStateOf { scrollState.maxValue in 1 until Int.MAX_VALUE } }
    Box(
        modifier =
            modifier
                .fillMaxWidth()
                .overflowFade(scrollState, Orientation.Horizontal)
                .horizontalScroll(scrollState, enabled = canScroll)
                .padding(vertical = 2.dp),
    ) {
        MarkdownMathFallbackText(
            block = fallbackParagraph,
            textStyle = style.code.copy(color = style.secondaryColor),
            reveal = reveal,
        )
    }
}

@Composable
private fun MarkdownMathFallbackText(
    block: MarkdownParagraph,
    textStyle: TextStyle,
    reveal: SmoothTextRevealCoordinator?,
) {
    if (reveal == null || block.text.isEmpty()) {
        Text(text = block.text, style = textStyle, softWrap = false)
        return
    }
    val revealState = rememberSmoothTextRevealState(block.revealKey, reveal)
    val animatedStyle = remember(textStyle) { textStyle.copy(textMotion = TextMotion.Animated) }
    Text(
        text = block.text,
        style = animatedStyle,
        softWrap = false,
        modifier = Modifier.smoothTextReveal(revealState),
        onTextLayout = { layout -> revealState.onTextLayout(block.text.text, layout) },
    )
}
