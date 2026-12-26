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
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop

@Immutable
internal class MarkdownScope(
    val style: MarkdownStyle,
    val reveal: RevealCoordinator?,
    val quoteDepth: Int = 0,
    val listLevel: Int = 0,
) {
    fun inQuote() = MarkdownScope(style, reveal, quoteDepth + 1, listLevel)

    fun inList() = MarkdownScope(style, reveal, quoteDepth, listLevel + 1)
}

@Composable
internal fun MarkdownTextView(
    block: MarkdownTextBlock,
    style: TextStyle,
    scope: MarkdownScope,
    modifier: Modifier = Modifier,
    softWrap: Boolean = true,
    mathMaxWidth: Dp? = null,
    onTextLayout: ((TextLayoutResult) -> Unit)? = null,
) {
    val inlineContent = rememberInlineMath(block, style, scope.style, mathMaxWidth)
    val reveal = scope.reveal
    MarkdownLinkMenuHost(text = block.text, modifier = modifier) { bodyModifier, onLinkLayout ->
        val mergedLayout: ((TextLayoutResult) -> Unit)? =
            remember(onLinkLayout, onTextLayout) {
                when {
                    onLinkLayout == null -> onTextLayout
                    onTextLayout == null -> onLinkLayout
                    else -> {
                        { result ->
                            onLinkLayout(result)
                            onTextLayout(result)
                        }
                    }
                }
            }
        if (reveal == null) {
            FindableText(
                text = block.text,
                block = block.start,
                style = style,
                modifier = bodyModifier,
                softWrap = softWrap,
                inlineContent = inlineContent,
                onTextLayout = mergedLayout,
            )
        } else {
            RevealingText(
                text = block.text,
                key = block.start,
                atoms = remember(block) { block.maths.map { it.start until it.end } },
                style = style,
                reveal = reveal,
                modifier = bodyModifier,
                softWrap = softWrap,
                inlineContent = inlineContent,
                onTextLayout = mergedLayout,
            )
        }
    }
}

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
        SelectableText(
            text = text,
            modifier = modifier,
            softWrap = softWrap,
            style = style,
        )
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
    val animated = remember(style) { style.copy(textMotion = TextMotion.Animated) }
    SelectableText(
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
