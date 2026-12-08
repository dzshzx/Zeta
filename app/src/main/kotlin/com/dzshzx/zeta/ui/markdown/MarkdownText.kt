package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.text.InlineTextContent
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextMotion
import androidx.compose.ui.unit.Dp
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.miuix.LocalLongPressMenuEnabled
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import top.yukonga.miuix.kmp.basic.Text

/** 画一份文档时一路往下传的东西：样式、逐字显现（流式回答才有，静态显示为 null）、代码块默认折行， 以及当前所在的引用深度和列表层级。 */
@Immutable
internal class MarkdownScope(
    val style: MarkdownStyle,
    val reveal: RevealCoordinator?,
    val wrapCode: Boolean,
    val quoteDepth: Int = 0,
    val listLevel: Int = 0,
) {
    fun inQuote() = MarkdownScope(style, reveal, wrapCode, quoteDepth + 1, listLevel)

    fun inList() = MarkdownScope(style, reveal, wrapCode, quoteDepth, listLevel + 1)
}

/**
 * 一个文字块（段落、标题、表格单元格、代码块正文）。静态显示经 [FindableText]（页面内查找的高亮和行内代码底块都由它画）， 编号就是块的
 * offset；逐字显现时用普通文字组件加显现裁剪，底块接在修饰链最后，跟着字一起出现。 [mathMaxWidth] 是行内公式的最大宽度，null 时按窗口宽度算。
 */
@Composable
internal fun MarkdownTextView(
    block: MarkdownTextBlock,
    style: TextStyle,
    scope: MarkdownScope,
    modifier: Modifier = Modifier,
    softWrap: Boolean = true,
    mathMaxWidth: Dp? = null,
) {
    val inlineContent = rememberInlineMath(block, style, scope.style, mathMaxWidth)
    val reveal = scope.reveal
    val hasLinkMenu =
        LocalLongPressMenuEnabled.current && remember(block.text) { block.text.hasUrlLinks() }
    if (hasLinkMenu) {
        MarkdownLinkMenuHost(text = block.text, modifier = modifier) { onLinkLayout ->
            MarkdownTextBody(
                block = block,
                style = style,
                reveal = reveal,
                modifier = Modifier,
                softWrap = softWrap,
                inlineContent = inlineContent,
                onTextLayout = onLinkLayout,
            )
        }
    } else {
        MarkdownTextBody(
            block = block,
            style = style,
            reveal = reveal,
            modifier = modifier,
            softWrap = softWrap,
            inlineContent = inlineContent,
            onTextLayout = null,
        )
    }
}

@Composable
private fun MarkdownTextBody(
    block: MarkdownTextBlock,
    style: TextStyle,
    reveal: RevealCoordinator?,
    modifier: Modifier,
    softWrap: Boolean,
    inlineContent: Map<String, InlineTextContent>,
    onTextLayout: ((TextLayoutResult) -> Unit)?,
) {
    if (reveal == null) {
        FindableText(
            text = block.text,
            block = block.start,
            style = style,
            modifier = modifier,
            softWrap = softWrap,
            inlineContent = inlineContent,
            onTextLayout = onTextLayout,
        )
    } else {
        RevealingText(
            text = block.text,
            key = block.start,
            atoms = remember(block) { block.maths.map { it.start until it.end } },
            style = style,
            reveal = reveal,
            modifier = modifier,
            softWrap = softWrap,
            inlineContent = inlineContent,
            onTextLayout = onTextLayout,
        )
    }
}

/** 不参与查找的一段文字（公式排版失败时的原文）：静态显示是普通文字，流式时同样逐字显现。 */
@Composable
internal fun MarkdownPlainText(
    text: AnnotatedString,
    key: Int,
    style: TextStyle,
    scope: MarkdownScope,
    modifier: Modifier = Modifier,
    softWrap: Boolean = true,
) {
    val reveal = scope.reveal
    if (reveal == null) {
        Text(text = text, modifier = modifier, softWrap = softWrap, style = style)
    } else {
        RevealingText(text, key, emptyList(), style, reveal, modifier, softWrap, emptyMap())
    }
}

@Composable
private fun RevealingText(
    text: AnnotatedString,
    key: Int,
    atoms: List<IntRange>,
    style: TextStyle,
    reveal: RevealCoordinator,
    modifier: Modifier,
    softWrap: Boolean,
    inlineContent: Map<String, InlineTextContent>,
    onTextLayout: ((TextLayoutResult) -> Unit)? = null,
) {
    val tracker = reveal.tracker(key)
    val backdrop = rememberInlineCodeBackdrop(text)
    // 裁剪边缘逐帧变化：按动画文字排版，字形位置不随裁剪抖动
    val animated = remember(style) { style.copy(textMotion = TextMotion.Animated) }
    Text(
        text = text,
        modifier = modifier.revealText(tracker, text.text, atoms).inlineCodeBackdrop(backdrop),
        softWrap = softWrap,
        inlineContent = inlineContent,
        onTextLayout = {
            tracker.layout = it
            backdrop?.onTextLayout(it)
            onTextLayout?.invoke(it)
        },
        style = animated,
    )
}
