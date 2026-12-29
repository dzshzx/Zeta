package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.text.InlineTextContent
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.node.GlobalPositionAwareModifierNode
import androidx.compose.ui.node.LayoutAwareModifierNode
import androidx.compose.ui.node.LayoutModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.UnplacedAwareModifierNode
import androidx.compose.ui.node.invalidatePlacement
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import top.yukonga.miuix.kmp.basic.Text

@Stable
internal class SelectableTextBlock(private val registry: SelectableBlockRegistry) {
    var coordinates: LayoutCoordinates? = null
        private set

    var isPlaced: Boolean = false
        private set

    var layout: TextLayoutResult? = null
        private set

    // 保留文字本身的坐标系，拖选时再换算到容器内，祖先滚动时不用逐块回调。
    fun markPlaced(coordinates: LayoutCoordinates) {
        this.coordinates = coordinates
        isPlaced = true
        registry.invalidate()
    }

    fun markUnplaced() {
        coordinates = null
        isPlaced = false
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

private data class SelectableTextPlacementElement(private val block: SelectableTextBlock?) :
    ModifierNodeElement<SelectableTextPlacementNode>() {
    override fun create(): SelectableTextPlacementNode = SelectableTextPlacementNode(block)

    override fun update(node: SelectableTextPlacementNode) {
        if (node.block !== block) {
            node.block?.markUnplaced()
            node.block = block
            val coords = node.lastCoordinates
            if (node.isAttached && !node.needsPlacementResync && coords?.isAttached == true) {
                block?.markPlaced(coords)
            }
        }
    }

    override fun InspectorInfo.inspectableProperties() {
        name = "selectableTextPlacement"
    }
}

// Compose 1.13.0 unplace notifies LayoutModifierNodeCoordinator, while re-place only notifies
// innerCoordinator, leaving wrapped BasicText unsubscribed from SelectionRegistrar.
private class SelectableTextPlacementNode(var block: SelectableTextBlock?) :
    Modifier.Node(),
    LayoutModifierNode,
    LayoutAwareModifierNode,
    UnplacedAwareModifierNode,
    GlobalPositionAwareModifierNode {
    var needsPlacementResync: Boolean = false
    var lastCoordinates: LayoutCoordinates? = null

    override fun MeasureScope.measure(
        measurable: Measurable,
        constraints: Constraints,
    ): MeasureResult {
        val placeable = measurable.measure(constraints)
        return layout(placeable.width, placeable.height) { placeable.place(0, 0) }
    }

    override fun onPlaced(coordinates: LayoutCoordinates) {
        needsPlacementResync = false
        lastCoordinates = coordinates
        block?.markPlaced(coordinates)
    }

    override fun onUnplaced() {
        needsPlacementResync = true
        lastCoordinates = null
        block?.markUnplaced()
    }

    override fun onGloballyPositioned(coordinates: LayoutCoordinates) {
        if (needsPlacementResync && coordinates.isAttached) {
            needsPlacementResync = false
            invalidatePlacement()
        }
    }

    override fun onDetach() {
        needsPlacementResync = false
        lastCoordinates = null
        block?.markUnplaced()
    }

    override fun onReset() {
        needsPlacementResync = false
        lastCoordinates = null
        block?.markUnplaced()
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
        modifier = modifier.then(SelectableTextPlacementElement(block)),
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
        modifier = modifier.then(SelectableTextPlacementElement(block)),
        color = color,
        softWrap = softWrap,
        inlineContent = inlineContent,
        onTextLayout = rememberLayoutCallback(block, onTextLayout) ?: {},
    )
}
