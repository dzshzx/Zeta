package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.text.InlineTextContent
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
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

internal class SelectableTextBlock {
    var coordinates: LayoutCoordinates? = null
    var layout: TextLayoutResult? = null
}

@Composable
private fun rememberSelectableTextBlock(
    registry: SelectableBlockRegistry?,
): SelectableTextBlock? {
    if (registry == null) return null
    val block = remember(registry) { SelectableTextBlock() }
    DisposableEffect(registry, block) {
        registry.register(block)
        onDispose { registry.unregister(block) }
    }
    return block
}

// 保留文字本身的坐标系，拖选时再换算到容器内，祖先滚动时不用逐块回调。
private fun Modifier.recordPlacement(
    block: SelectableTextBlock?,
    registry: SelectableBlockRegistry?,
): Modifier =
    if (block == null) this
    else
        onPlaced {
            block.coordinates = it
            registry?.invalidate()
        }

private fun SelectableTextBlock?.recordLayout(
    registry: SelectableBlockRegistry?,
    onTextLayout: ((TextLayoutResult) -> Unit)?,
): ((TextLayoutResult) -> Unit)? =
    if (this == null) onTextLayout
    else
        { result ->
            layout = result
            registry?.invalidate()
            onTextLayout?.invoke(result)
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
    val registry = LocalSelectableBlockRegistry.current
    val block = rememberSelectableTextBlock(registry)
    Text(
        text = text,
        style = style,
        modifier = modifier.recordPlacement(block, registry),
        color = color,
        softWrap = softWrap,
        maxLines = maxLines,
        overflow = overflow,
        onTextLayout = block.recordLayout(registry, onTextLayout),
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
    val registry = LocalSelectableBlockRegistry.current
    val block = rememberSelectableTextBlock(registry)
    Text(
        text = text,
        style = style,
        modifier = modifier.recordPlacement(block, registry),
        color = color,
        softWrap = softWrap,
        inlineContent = inlineContent,
        onTextLayout = block.recordLayout(registry, onTextLayout) ?: {},
    )
}
