package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.MutatePriority
import androidx.compose.foundation.gestures.BringIntoViewSpec
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.gestures.ScrollableState
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.awaitLongPressOrCancellation
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.text.selection.SelectionState
import androidx.compose.foundation.text.selection.rememberSelectionState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.min
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.isActive

private val DefaultSelectionEdgeZone = 56.dp
private val DefaultHandleBringMargin = 20.dp
private val MinAutoScrollSpeed = 180.dp
private val MaxAutoScrollSpeed = 1120.dp

val LocalClearTextSelection = staticCompositionLocalOf<(() -> Unit)?> { null }

internal val LocalSelectionScrollViewport =
    staticCompositionLocalOf<SelectionScrollViewport?> { null }

internal val LocalSelectableBlockRegistry =
    staticCompositionLocalOf<SelectableBlockRegistry?> { null }

@Stable
class SelectableTextBlock internal constructor() {
    internal var coordinates: LayoutCoordinates? = null
    internal var layout: TextLayoutResult? = null

    fun onTextLayout(result: TextLayoutResult) {
        layout = result
    }
}

@Composable
fun rememberSelectableTextBlock(): SelectableTextBlock? {
    val registry = LocalSelectableBlockRegistry.current ?: return null
    val block = remember { SelectableTextBlock() }
    DisposableEffect(registry, block) {
        registry.register(block)
        onDispose { registry.unregister(block) }
    }
    return block
}

fun Modifier.selectableTextBlock(block: SelectableTextBlock?): Modifier =
    if (block == null) this else this.onGloballyPositioned { block.coordinates = it }

internal class ActiveSelectionDrag(
    val token: Any,
    var windowPosition: Offset,
    var onAutoScrollFrame: (Offset) -> Unit,
)

@Stable
internal class SelectionScrollViewport(
    var scrollable: ScrollableState,
) {
    var coordinates: LayoutCoordinates? = null
    var topInsetPx: Float = 0f
    var bottomInsetPx: Float = 0f
    var edgeZonePx: Float = 0f
    var handleMarginPx: Float = 0f
    var minSpeedPxPerSec: Float = 0f
    var maxSpeedPxPerSec: Float = 0f
    var onPauseFollow: (() -> Unit)? = null

    private var activeDrag: ActiveSelectionDrag? = null
    var autoScrollActive by mutableStateOf(false)
        private set

    fun onSelectionActive() {
        onPauseFollow?.invoke()
    }

    fun updateActiveDrag(
        token: Any,
        windowPosition: Offset,
        onAutoScrollFrame: (Offset) -> Unit,
    ) {
        val current = activeDrag
        if (current != null && current.token === token) {
            current.windowPosition = windowPosition
            current.onAutoScrollFrame = onAutoScrollFrame
        } else {
            activeDrag = ActiveSelectionDrag(token, windowPosition, onAutoScrollFrame)
        }
        autoScrollActive = abs(edgeVelocityPxPerSec(windowPosition.y)) >= 0.5f
    }

    fun endActiveDrag(token: Any) {
        if (activeDrag?.token === token) {
            activeDrag = null
            autoScrollActive = false
        }
    }

    fun edgeVelocityPxPerSec(windowY: Float): Float {
        val coords = coordinates?.takeIf { it.isAttached } ?: return 0f
        val height = coords.size.height.toFloat()
        if (height <= 1f) return 0f
        val topInWindow = coords.localToWindow(Offset.Zero).y
        val bottomInWindow = topInWindow + height
        var topTrigger = topInWindow + topInsetPx + edgeZonePx
        var bottomTrigger = bottomInWindow - bottomInsetPx - edgeZonePx
        if (topTrigger > bottomTrigger) {
            val mid = (topInWindow + topInsetPx + bottomInWindow - bottomInsetPx) * 0.5f
            topTrigger = mid
            bottomTrigger = mid
        }
        val span = (edgeZonePx * 1.35f).coerceAtLeast(1f)
        if (windowY < topTrigger && scrollable.canScrollBackward) {
            val t = ((topTrigger - windowY) / span).coerceIn(0f, 1f)
            return -rampSpeed(t)
        }
        if (windowY > bottomTrigger && scrollable.canScrollForward) {
            val t = ((windowY - bottomTrigger) / span).coerceIn(0f, 1f)
            return rampSpeed(t)
        }
        return 0f
    }

    private fun rampSpeed(t: Float): Float {
        val eased = t * t * 0.65f + t * 0.35f
        return minSpeedPxPerSec + (maxSpeedPxPerSec - minSpeedPxPerSec) * eased
    }

    suspend fun runAutoScrollLoop() {
        var lastFrameNanos = -1L
        scrollable.scroll(MutatePriority.UserInput) {
            while (currentCoroutineContext().isActive) {
                val stepPx = withFrameNanos { frameNanos ->
                    val drag = activeDrag ?: return@withFrameNanos 0f
                    val velocity = edgeVelocityPxPerSec(drag.windowPosition.y)
                    val dtSec =
                        if (lastFrameNanos < 0L) {
                            0.016f
                        } else {
                            (frameNanos - lastFrameNanos).coerceIn(1_000_000L, 64_000_000L) /
                                1_000_000_000f
                        }
                    lastFrameNanos = frameNanos
                    velocity * dtSec
                }
                val drag = activeDrag ?: break
                if (abs(stepPx) < 0.25f) {
                    autoScrollActive = false
                    break
                }
                if (stepPx < 0f) onPauseFollow?.invoke()
                val consumed = scrollBy(stepPx)
                drag.onAutoScrollFrame(drag.windowPosition)
                if (abs(consumed) < 0.05f) {
                    autoScrollActive = false
                    break
                }
            }
        }
    }

    fun calculateBringIntoViewScroll(
        fallback: BringIntoViewSpec,
        offset: Float,
        size: Float,
        containerSize: Float,
    ): Float {
        val coords = coordinates?.takeIf { it.isAttached }
        val viewportHeight = coords?.size?.height?.toFloat() ?: -1f
        if (viewportHeight <= 1f || abs(containerSize - viewportHeight) > 2f) {
            return fallback.calculateScrollDistance(offset, size, containerSize)
        }
        val visibleStart = topInsetPx + handleMarginPx
        val visibleEnd = containerSize - bottomInsetPx - handleMarginPx
        val visibleSize = visibleEnd - visibleStart
        if (visibleSize <= 1f) {
            return fallback.calculateScrollDistance(offset, size, containerSize)
        }
        val leading = offset - visibleStart
        val trailing = leading + size
        val distance =
            when {
                leading >= 0f && trailing <= visibleSize -> 0f
                leading < 0f && trailing > visibleSize -> 0f
                abs(leading) < abs(trailing - visibleSize) -> leading
                else -> trailing - visibleSize
            }
        if (distance < -0.5f) onPauseFollow?.invoke()
        return distance
    }
}

@Composable
fun ProvideSelectionScrollViewport(
    scrollable: ScrollableState,
    topInset: Dp = 0.dp,
    bottomInset: Dp = 0.dp,
    edgeZone: Dp = DefaultSelectionEdgeZone,
    onPauseFollow: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    val density = LocalDensity.current
    val parentBringSpec = LocalBringIntoViewSpec.current
    val viewport = remember(scrollable) { SelectionScrollViewport(scrollable) }
    val topPx = with(density) { topInset.coerceAtLeast(0.dp).toPx() }
    val bottomPx = with(density) { bottomInset.coerceAtLeast(0.dp).toPx() }
    val edgePx = with(density) { edgeZone.coerceAtLeast(16.dp).toPx() }
    val marginPx = with(density) { DefaultHandleBringMargin.toPx() }
    val minSpeed = with(density) { MinAutoScrollSpeed.toPx() }
    val maxSpeed = with(density) { MaxAutoScrollSpeed.toPx() }
    SideEffect {
        viewport.scrollable = scrollable
        viewport.topInsetPx = topPx
        viewport.bottomInsetPx = bottomPx
        viewport.edgeZonePx = edgePx
        viewport.handleMarginPx = marginPx
        viewport.minSpeedPxPerSec = minSpeed
        viewport.maxSpeedPxPerSec = maxSpeed
        viewport.onPauseFollow = onPauseFollow
    }
    LaunchedEffect(viewport, viewport.autoScrollActive) {
        if (viewport.autoScrollActive) {
            viewport.runAutoScrollLoop()
        }
    }
    val bringSpec =
        remember(viewport, parentBringSpec) {
            object : BringIntoViewSpec {
                override fun calculateScrollDistance(
                    offset: Float,
                    size: Float,
                    containerSize: Float,
                ): Float =
                    viewport.calculateBringIntoViewScroll(
                        fallback = parentBringSpec,
                        offset = offset,
                        size = size,
                        containerSize = containerSize,
                    )
            }
        }
    CompositionLocalProvider(
        LocalSelectionScrollViewport provides viewport,
        LocalBringIntoViewSpec provides bringSpec,
    ) {
        Box(
            modifier = modifier.onGloballyPositioned { viewport.coordinates = it },
            propagateMinConstraints = true,
        ) {
            content()
        }
    }
}

internal data class SelectionAnchor(
    val block: SelectableTextBlock,
    val wordRange: TextRange,
    val globalFallbackRange: TextRange,
)

private data class AlignedBlock(
    val block: SelectableTextBlock,
    val layout: TextLayoutResult,
    val coordinates: LayoutCoordinates?,
    val boundsInContainer: Rect,
    val globalStart: Int,
)

internal class SelectableBlockRegistry {
    private val blocks = LinkedHashSet<SelectableTextBlock>()

    fun register(block: SelectableTextBlock) {
        blocks.add(block)
    }

    fun unregister(block: SelectableTextBlock) {
        blocks.remove(block)
    }

    fun isRegistered(block: SelectableTextBlock): Boolean = block in blocks

    fun resolveAnchor(
        containerCoords: LayoutCoordinates,
        windowPos: Offset,
    ): SelectionAnchor? {
        if (!containerCoords.isAttached) return null
        val aligned = alignedBlocks(containerCoords)
        val hit =
            findClosestPlacedBlock(aligned, containerCoords.windowToLocal(windowPos)) ?: return null
        val coords = hit.coordinates ?: return null
        val localPos = coords.windowToLocal(windowPos)
        val wordRange = resolveNonEmptyWordRange(hit.layout, localPos) ?: return null
        val globalRange =
            TextRange(hit.globalStart + wordRange.min, hit.globalStart + wordRange.max)
        return SelectionAnchor(hit.block, wordRange, globalRange)
    }

    fun globalRangeFor(
        containerCoords: LayoutCoordinates,
        anchor: SelectionAnchor,
        fingerWindowPos: Offset,
    ): TextRange? {
        if (!containerCoords.isAttached) return null
        val aligned = alignedBlocks(containerCoords)
        if (aligned.isEmpty()) return null
        val totalLen = aligned.last().let { it.globalStart + it.layout.layoutInput.text.length }
        val anchorEntry = aligned.firstOrNull { it.block === anchor.block }
        val anchorStart: Int
        val anchorEnd: Int
        if (anchorEntry != null) {
            val anchorTextLen = anchorEntry.layout.layoutInput.text.length
            anchorStart = anchorEntry.globalStart + anchor.wordRange.min.coerceIn(0, anchorTextLen)
            anchorEnd = anchorEntry.globalStart + anchor.wordRange.max.coerceIn(0, anchorTextLen)
        } else {
            anchorStart = anchor.globalFallbackRange.min.coerceIn(0, totalLen)
            anchorEnd = anchor.globalFallbackRange.max.coerceIn(0, totalLen)
        }
        if (anchorStart >= anchorEnd) return null

        val targetEntry =
            findClosestPlacedBlock(aligned, containerCoords.windowToLocal(fingerWindowPos))
                ?: return TextRange(anchorStart, anchorEnd)
        val targetCoords = targetEntry.coordinates ?: return TextRange(anchorStart, anchorEnd)
        val targetLocalPos = targetCoords.windowToLocal(fingerWindowPos)
        val targetCharOffset = resolveDragOffset(targetEntry.layout, targetLocalPos)
        val targetGlobal = targetEntry.globalStart + targetCharOffset
        return when {
            targetGlobal < anchorStart -> TextRange(targetGlobal, anchorEnd)
            targetGlobal > anchorEnd -> TextRange(anchorStart, targetGlobal)
            else -> TextRange(anchorStart, anchorEnd)
        }
    }

    private fun alignedBlocks(containerCoords: LayoutCoordinates): List<AlignedBlock> {
        val raw = blocks.mapNotNull { block ->
            val layout = block.layout ?: return@mapNotNull null
            val coords = block.coordinates?.takeIf { it.isAttached }
            val rect =
                if (coords != null) {
                    val topLeft = containerCoords.localPositionOf(coords, Offset.Zero)
                    Rect(
                        left = topLeft.x,
                        top = topLeft.y,
                        right = topLeft.x + coords.size.width.toFloat(),
                        bottom = topLeft.y + coords.size.height.toFloat(),
                    )
                } else {
                    Rect.Zero
                }
            Triple(block, layout, coords to rect)
        }
        if (raw.isEmpty()) return emptyList()
        val sorted = raw.sortedWith { a, b ->
            compareSelectionBounds(a.third.second, b.third.second)
        }
        val out = ArrayList<AlignedBlock>(sorted.size)
        var globalCursor = 0
        for ((block, layout, pair) in sorted) {
            out += AlignedBlock(block, layout, pair.first, pair.second, globalCursor)
            globalCursor += layout.layoutInput.text.length
        }
        return out
    }

    private fun findClosestPlacedBlock(
        aligned: List<AlignedBlock>,
        containerPos: Offset,
    ): AlignedBlock? {
        var best: AlignedBlock? = null
        var bestDy = Float.POSITIVE_INFINITY
        var bestDx = Float.POSITIVE_INFINITY
        for (entry in aligned) {
            if (entry.coordinates == null || entry.layout.layoutInput.text.isEmpty()) continue
            val rect = entry.boundsInContainer
            val dy =
                when {
                    containerPos.y < rect.top -> rect.top - containerPos.y
                    containerPos.y > rect.bottom -> containerPos.y - rect.bottom
                    else -> 0f
                }
            val dx =
                when {
                    containerPos.x < rect.left -> rect.left - containerPos.x
                    containerPos.x > rect.right -> containerPos.x - rect.right
                    else -> 0f
                }
            if (dy < bestDy - 0.5f || (abs(dy - bestDy) <= 0.5f && dx < bestDx)) {
                best = entry
                bestDy = dy
                bestDx = dx
            }
        }
        return best
    }
}

private fun compareSelectionBounds(a: Rect, b: Rect): Int {
    val verticalOverlap = max(0f, min(a.bottom, b.bottom) - max(a.top, b.top))
    val horizontalOverlap = max(0f, min(a.right, b.right) - max(a.left, b.left))
    val isVerticalOverlap = verticalOverlap >= a.height * 0.5f || verticalOverlap >= b.height * 0.5f
    val isNotHorizontalOverlap =
        horizontalOverlap < a.width * 0.5f && horizontalOverlap < b.width * 0.5f
    return if (isVerticalOverlap && isNotHorizontalOverlap) {
        a.left.compareTo(b.left)
    } else {
        a.top.compareTo(b.top)
    }
}

internal fun resolveNonEmptyWordRange(layout: TextLayoutResult, localPos: Offset): TextRange? {
    val text = layout.layoutInput.text.text
    if (text.isEmpty() || layout.lineCount <= 0) return null
    val maxY = (layout.size.height - 1).coerceAtLeast(0).toFloat()
    val clampedY = localPos.y.coerceIn(0f, maxY)
    val line = layout.getLineForVerticalPosition(clampedY).coerceIn(0, layout.lineCount - 1)
    val lineLeft = min(layout.getLineLeft(line), layout.getLineRight(line))
    val lineRight = max(layout.getLineLeft(line), layout.getLineRight(line))
    val clampedX = localPos.x.coerceIn(lineLeft, lineRight)
    val midY = (layout.getLineTop(line) + layout.getLineBottom(line)) * 0.5f
    val rawOffset = layout.getOffsetForPosition(Offset(clampedX, midY)).coerceIn(0, text.length)

    trimSelectionRange(text, layout.getWordBoundary(rawOffset))?.let {
        return it
    }

    val lineStart = layout.getLineStart(line)
    val lineEnd = layout.getLineEnd(line, visibleEnd = true).coerceAtLeast(lineStart)
    findNearestWordOrChar(layout, text, rawOffset, lineStart, lineEnd)?.let {
        return it
    }
    findNearestWordOrChar(layout, text, rawOffset, 0, text.length)?.let {
        return it
    }

    return codePointRangeAt(text, rawOffset.coerceIn(0, text.length - 1))
}

private fun findNearestWordOrChar(
    layout: TextLayoutResult,
    text: String,
    origin: Int,
    boundStart: Int,
    boundEnd: Int,
): TextRange? {
    if (boundStart >= boundEnd) return null
    val maxRadius = max(origin - boundStart, boundEnd - 1 - origin).coerceAtLeast(0)
    for (radius in 0..maxRadius) {
        val left = origin - radius
        if (left in boundStart until boundEnd && !text[left].isSelectionPadding()) {
            wordOrCharAt(layout, text, left, boundStart)?.let {
                return it
            }
        }
        val right = origin + radius
        if (
            right != left && right in boundStart until boundEnd && !text[right].isSelectionPadding()
        ) {
            wordOrCharAt(layout, text, right, boundStart)?.let {
                return it
            }
        }
    }
    return null
}

private fun wordOrCharAt(
    layout: TextLayoutResult,
    text: String,
    index: Int,
    lineStart: Int,
): TextRange? {
    trimSelectionRange(text, layout.getWordBoundary(index))?.let {
        return it
    }
    if (index > lineStart && !text[index - 1].isSelectionPadding()) {
        trimSelectionRange(text, layout.getWordBoundary(index - 1))?.let { prevWord ->
            val end = codePointRangeAt(text, index).end
            return TextRange(prevWord.start, max(prevWord.end, end))
        }
    }
    return codePointRangeAt(text, index)
}

private fun trimSelectionRange(text: String, range: TextRange): TextRange? {
    var s = range.min.coerceIn(0, text.length)
    var e = range.max.coerceIn(0, text.length)
    while (s < e && text[s].isSelectionPadding()) s += 1
    while (e > s && text[e - 1].isSelectionPadding()) e -= 1
    return if (s < e) TextRange(s, e) else null
}

private fun codePointRangeAt(text: String, index: Int): TextRange {
    val safe = index.coerceIn(0, text.length - 1)
    val start =
        if (
            Character.isLowSurrogate(text[safe]) &&
                safe > 0 &&
                Character.isHighSurrogate(text[safe - 1])
        ) {
            safe - 1
        } else {
            safe
        }
    val end =
        if (
            Character.isHighSurrogate(text[start]) &&
                start + 1 < text.length &&
                Character.isLowSurrogate(text[start + 1])
        ) {
            start + 2
        } else {
            start + 1
        }
    return TextRange(start, end)
}

private fun Char.isSelectionPadding(): Boolean =
    isWhitespace() || this == '\u200B' || this == '\u00A0' || this == '\uFEFF'

private fun resolveDragOffset(layout: TextLayoutResult, localPos: Offset): Int {
    val text = layout.layoutInput.text.text
    if (text.isEmpty() || layout.lineCount <= 0) return 0
    val firstLineHeight = (layout.getLineBottom(0) - layout.getLineTop(0)).coerceAtLeast(1f)
    if (localPos.y < -firstLineHeight * 0.45f) return 0
    val lastLine = layout.lineCount - 1
    val lastLineHeight =
        (layout.getLineBottom(lastLine) - layout.getLineTop(lastLine)).coerceAtLeast(1f)
    if (localPos.y > layout.size.height + lastLineHeight * 0.45f) return text.length

    val maxY = (layout.size.height - 1).coerceAtLeast(0).toFloat()
    val clampedY = localPos.y.coerceIn(0f, maxY)
    val line = layout.getLineForVerticalPosition(clampedY).coerceIn(0, lastLine)
    val lineLeft = min(layout.getLineLeft(line), layout.getLineRight(line))
    val lineRight = max(layout.getLineLeft(line), layout.getLineRight(line))
    return when {
        localPos.x <= lineLeft -> layout.getLineStart(line)
        localPos.x >= lineRight -> layout.getLineEnd(line, visibleEnd = true)
        else -> {
            val midY = (layout.getLineTop(line) + layout.getLineBottom(line)) * 0.5f
            layout.getOffsetForPosition(Offset(localPos.x, midY)).coerceIn(0, text.length)
        }
    }
}

@Composable
fun TextSelectionContainer(
    modifier: Modifier = Modifier,
    selectionState: SelectionState? = null,
    onHasSelectionChange: ((Boolean) -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val state = selectionState ?: rememberSelectionState()
    val registry = remember { SelectableBlockRegistry() }
    val viewport = LocalSelectionScrollViewport.current
    val haptic = LocalHapticFeedback.current
    val hasSelection by
        remember(state) {
            derivedStateOf { state.selectedTexts.any { it.isNotEmpty() } }
        }
    val latestOnHasSelectionChange by rememberUpdatedState(onHasSelectionChange)
    LaunchedEffect(hasSelection) {
        latestOnHasSelectionChange?.invoke(hasSelection)
        if (hasSelection) {
            viewport?.onSelectionActive()
        }
    }
    val containerCoordsHolder = remember { arrayOfNulls<LayoutCoordinates>(1) }
    val dragToken = remember { Any() }
    DisposableEffect(viewport, dragToken) {
        onDispose { viewport?.endActiveDrag(dragToken) }
    }
    val clearAction = remember(state) { { state.clear() } }
    val latestViewport = rememberUpdatedState(viewport)
    val latestHaptic = rememberUpdatedState(haptic)
    val gestureModifier =
        modifier
            .onGloballyPositioned { containerCoordsHolder[0] = it }
            .pointerInput(state, registry, dragToken) {
                awaitEachGesture {
                    val down =
                        awaitFirstDown(
                            requireUnconsumed = true,
                            pass = PointerEventPass.Final,
                        )
                    if (down.type != PointerType.Touch) return@awaitEachGesture
                    val downPosInContainer = down.position
                    val downCoords =
                        containerCoordsHolder[0]?.takeIf { it.isAttached }
                            ?: return@awaitEachGesture
                    val downWindowPos = downCoords.localToWindow(downPosInContainer)
                    val anchorAtDown = registry.resolveAnchor(downCoords, downWindowPos)

                    val longPressed =
                        awaitLongPressOrCancellation(down.id) ?: return@awaitEachGesture

                    val coordsAtLongPress =
                        containerCoordsHolder[0]?.takeIf { it.isAttached }
                            ?: return@awaitEachGesture
                    val anchor =
                        anchorAtDown?.takeIf { registry.isRegistered(it.block) }
                            ?: registry.resolveAnchor(coordsAtLongPress, downWindowPos)
                            ?: return@awaitEachGesture
                    val nativeSelected = state.selectedTexts.any { it.isNotEmpty() }
                    var tookOverDrag = !nativeSelected
                    var lastAppliedRange: TextRange? = null
                    if (!nativeSelected) {
                        latestHaptic.value.performHapticFeedback(HapticFeedbackType.LongPress)
                        val initialRange =
                            registry.globalRangeFor(coordsAtLongPress, anchor, downWindowPos)
                        if (initialRange != null && !initialRange.collapsed) {
                            lastAppliedRange = initialRange
                            state.select(initialRange)
                        }
                    }
                    latestViewport.value?.onSelectionActive()
                    if (!longPressed.pressed) return@awaitEachGesture

                    val onAutoScrollFrame: (Offset) -> Unit = { fingerWindowPos ->
                        val activeCoords = containerCoordsHolder[0]?.takeIf { it.isAttached }
                        if (activeCoords != null) {
                            tookOverDrag = true
                            val nextRange =
                                registry.globalRangeFor(activeCoords, anchor, fingerWindowPos)
                            if (
                                nextRange != null &&
                                    !nextRange.collapsed &&
                                    nextRange != lastAppliedRange
                            ) {
                                lastAppliedRange = nextRange
                                state.select(nextRange)
                            }
                        }
                    }

                    try {
                        val startWinPos = coordsAtLongPress.localToWindow(longPressed.position)
                        val vp = latestViewport.value
                        if (vp != null && abs(vp.edgeVelocityPxPerSec(startWinPos.y)) >= 0.5f) {
                            tookOverDrag = true
                        }
                        vp?.updateActiveDrag(dragToken, startWinPos, onAutoScrollFrame)

                        while (true) {
                            val pass =
                                if (tookOverDrag) PointerEventPass.Initial
                                else PointerEventPass.Final
                            val event = awaitPointerEvent(pass)
                            val change = event.changes.firstOrNull { it.id == down.id } ?: break
                            if (!change.pressed) {
                                latestViewport.value?.endActiveDrag(dragToken)
                                if (tookOverDrag) {
                                    if (pass == PointerEventPass.Initial) {
                                        awaitPointerEvent(PointerEventPass.Final)
                                    }
                                    lastAppliedRange?.let { finalRange ->
                                        if (!finalRange.collapsed) state.select(finalRange)
                                    }
                                }
                                break
                            }
                            val liveCoords =
                                containerCoordsHolder[0]?.takeIf { it.isAttached } ?: break
                            val fingerWindowPos = liveCoords.localToWindow(change.position)
                            val currentVp = latestViewport.value
                            if (
                                currentVp != null &&
                                    abs(currentVp.edgeVelocityPxPerSec(fingerWindowPos.y)) >= 0.5f
                            ) {
                                tookOverDrag = true
                            }
                            currentVp?.updateActiveDrag(
                                dragToken,
                                fingerWindowPos,
                                onAutoScrollFrame,
                            )
                            if (tookOverDrag) {
                                change.consume()
                                val nextRange =
                                    registry.globalRangeFor(
                                        liveCoords,
                                        anchor,
                                        fingerWindowPos,
                                    )
                                if (
                                    nextRange != null &&
                                        !nextRange.collapsed &&
                                        nextRange != lastAppliedRange
                                ) {
                                    lastAppliedRange = nextRange
                                    state.select(nextRange)
                                }
                            }
                        }
                    } finally {
                        latestViewport.value?.endActiveDrag(dragToken)
                    }
                }
            }

    CompositionLocalProvider(
        LocalSelectableBlockRegistry provides registry,
        LocalClearTextSelection provides clearAction,
    ) {
        SelectionContainer(state, gestureModifier) { content() }
    }
}
