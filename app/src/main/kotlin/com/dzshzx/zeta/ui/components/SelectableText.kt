package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.text.InlineTextContent
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextOverflow
import top.yukonga.miuix.kmp.basic.Text

@Stable
internal class SelectableTextBlock(private val registry: SelectableBlockRegistry) {
    var coordinates: LayoutCoordinates? = null
        private set

    var layout: TextLayoutResult? = null
        private set

    // 保留文字本身的坐标系，拖选时再换算到容器内，祖先滚动时不用逐块回调。
    val onPlaced: (LayoutCoordinates) -> Unit = {
        coordinates = it
        registry.invalidate()
    }

    val onTextLayout: (TextLayoutResult) -> Unit = {
        layout = it
        registry.invalidate()
    }

    fun recordLayout(result: TextLayoutResult) {
        layout = result
        registry.invalidate()
    }
}

@Composable
private fun rememberSelectableTextBlock(): SelectableTextBlock? {
    val registry = LocalSelectableBlockRegistry.current ?: return null
    val block = remember(registry) { SelectableTextBlock(registry) }
    DisposableEffect(registry, block) {
        registry.register(block)
        onDispose { registry.unregister(block) }
    }
    return block
}

@Composable
private fun Modifier.rememberPlacement(block: SelectableTextBlock?): Modifier =
    if (block == null) this else this then remember(block) { Modifier.onPlaced(block.onPlaced) }

@Composable
private fun rememberLayoutCallback(
    block: SelectableTextBlock?,
    onTextLayout: ((TextLayoutResult) -> Unit)?,
): ((TextLayoutResult) -> Unit)? =
    when {
        block == null -> onTextLayout
        onTextLayout == null -> block.onTextLayout
        else ->
            remember(block, onTextLayout) {
                { result ->
                    block.recordLayout(result)
                    onTextLayout(result)
                }
            }
    }

@Composable
internal fun SelectableText(
    text: String,
    style: TextStyle,
    modifier: Modifier = Modifier,
    color: Color = Color.Unspecified,
    softWrap: Boolean = true,
    maxLines: Int = Int.MAX_VALUE,
    overflow: TextOverflow = TextOverflow.Clip,
    onTextLayout: ((TextLayoutResult) -> Unit)? = null,
) {
    val block = rememberSelectableTextBlock()
    Text(
        text = text,
        style = style,
        modifier = modifier.rememberPlacement(block),
        color = color,
        softWrap = softWrap,
        maxLines = maxLines,
        overflow = overflow,
        onTextLayout = rememberLayoutCallback(block, onTextLayout),
    )
}

@Composable
internal fun SelectableText(
    text: AnnotatedString,
    style: TextStyle,
    modifier: Modifier = Modifier,
    color: Color = Color.Unspecified,
    softWrap: Boolean = true,
    inlineContent: Map<String, InlineTextContent> = emptyMap(),
    onTextLayout: ((TextLayoutResult) -> Unit)? = null,
) {
    val block = rememberSelectableTextBlock()
    Text(
        text = text,
        style = style,
        modifier = modifier.rememberPlacement(block),
        color = color,
        softWrap = softWrap,
        inlineContent = inlineContent,
        onTextLayout = rememberLayoutCallback(block, onTextLayout) ?: {},
    )
}
