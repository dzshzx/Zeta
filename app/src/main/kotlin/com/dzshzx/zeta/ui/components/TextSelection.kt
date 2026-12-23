package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.MutatePriority
import androidx.compose.foundation.gestures.BringIntoViewSpec
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.gestures.ScrollableState
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.awaitLongPressOrCancellation
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.foundation.text.selection.SelectionContainer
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
import androidx.compose.runtime.snapshotFlow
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
import androidx.compose.ui.text.style.ResolvedTextDirection
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.min
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.isActive

internal val DefaultSelectionEdgeZone = 56.dp
private val DefaultHandleBringMargin = 20.dp
private val SelectionAnchorVerticalSlop = 6.dp
private val MinAutoScrollSpeed = 180.dp
private val MaxAutoScrollSpeed = 1120.dp

val LocalClearTextSelection = staticCompositionLocalOf<(() -> Unit)?> { null }

internal val LocalSelectionScrollViewport =
    staticCompositionLocalOf<SelectionScrollViewport?> { null }

internal val LocalSelectableBlockRegistry =
    staticCompositionLocalOf<SelectableBlockRegistry?> { null }

@Stable
internal class SelectionLongPressBlocker {
    private val blockedPointerIds = HashSet<Long>()

    fun block(pointerId: Long) {
        blockedPointerIds.add(pointerId)
    }

    fun consumeIfBlocked(pointerId: Long): Boolean = blockedPointerIds.remove(pointerId)

    fun clear(pointerId: Long) {
        blockedPointerIds.remove(pointerId)
    }
}

internal val LocalSelectionLongPressBlocker =
    staticCompositionLocalOf<SelectionLongPressBlocker?> { null }

/**
 * 与 Compose [DisableSelection] 同步清空 [LocalSelectableBlockRegistry]，防止不可选区域（用户气泡、工作组、操作栏等）内的
 * `FindableText` / `SelectableText` 仍注册进自研选区表，避免长按气泡串选下方 AI 正文或污染整条会话的字符偏移。
 */
@Composable
fun DisableTextSelection(content: @Composable () -> Unit) {
    DisableSelection {
        CompositionLocalProvider(
            LocalSelectableBlockRegistry provides null,
            content = content,
        )
    }
}

internal class ActiveSelectionDrag(
    val token: Any,
    val selectionBounds: LayoutCoordinates?,
    var windowPosition: Offset,
    var onAutoScrollFrame: (Offset) -> Unit,
)

@Stable
internal class SelectionScrollViewport(
    val scrollable: ScrollableState,
    private val parent: SelectionScrollViewport?,
) {
    var coordinates: LayoutCoordinates? = null
    var contentPadding: PaddingValues = PaddingValues()
    var density: Density = Density(1f)
    var edgeZonePx: Float = 0f
    var handleMarginPx: Float = 0f
    var minSpeedPxPerSec: Float = 0f
    var maxSpeedPxPerSec: Float = 0f
    var onSelectionChange: ((Boolean) -> Unit)? = null
    private var activeSelections = 0

    private val topInsetPx: Float
        get() = with(density) { contentPadding.calculateTopPadding().toPx() }

    private val bottomInsetPx: Float
        get() = with(density) { contentPadding.calculateBottomPadding().toPx() }

    private var activeDrag: ActiveSelectionDrag? = null
    var autoScrollActive by mutableStateOf(false)
        private set

    // 同一页可能有多个选区容器。旧选区释放之前，新选区已经可以生效。
    fun selectionChanged(active: Boolean) {
        val wasActive = activeSelections > 0
        activeSelections += if (active) 1 else -1
        if (wasActive != (activeSelections > 0)) {
            onSelectionChange?.invoke(active)
            parent?.selectionChanged(active)
        }
    }

    fun scrollTarget(): SelectionScrollViewport =
        if (scrollable.canScrollBackward || scrollable.canScrollForward) this
        else parent?.scrollTarget() ?: this

    fun updateActiveDrag(
        token: Any,
        selectionBounds: LayoutCoordinates?,
        windowPosition: Offset,
        onAutoScrollFrame: (Offset) -> Unit,
    ): Boolean {
        val current = activeDrag
        if (current != null && current.token === token) {
            current.windowPosition = windowPosition
            current.onAutoScrollFrame = onAutoScrollFrame
        } else {
            activeDrag =
                ActiveSelectionDrag(token, selectionBounds, windowPosition, onAutoScrollFrame)
        }
        autoScrollActive = abs(edgeVelocityPxPerSec(windowPosition.y)) >= 0.5f
        return autoScrollActive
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
        val topInset = topInsetPx
        val bottomInset = bottomInsetPx
        var topTrigger = topInWindow + topInset + edgeZonePx
        var bottomTrigger = bottomInWindow - bottomInset - edgeZonePx
        if (topTrigger > bottomTrigger) {
            val mid = (topInWindow + topInset + bottomInWindow - bottomInset) * 0.5f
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

    // 聊天列表里的选区只属于一条消息。文档自身在选区内部滚动，交给滚动状态限制范围。
    private fun limitToSelection(step: Float, bounds: LayoutCoordinates?): Float {
        if (bounds == null) return step
        val viewport = coordinates ?: return 0f
        if (!bounds.isAttached || !viewport.isAttached) return 0f
        val top = viewport.localPositionOf(bounds, Offset.Zero).y
        val bottom = top + bounds.size.height
        return step.coerceIn(
            min(0f, top - topInsetPx - handleMarginPx),
            max(0f, bottom - viewport.size.height + bottomInsetPx + handleMarginPx),
        )
    }

    /** 一直挂着：手指进了边缘区就滚，停下后接着等下一次。 */
    suspend fun runAutoScroll() {
        while (true) {
            snapshotFlow { autoScrollActive }.first { it }
            try {
                coroutineScope { scrollAtEdge() }
            } catch (_: CancellationException) {
                // 同优先级的滚动会取消本次 scroll，手指仍停在边缘时等它结束再接着滚。
                currentCoroutineContext().ensureActive()
                do {
                    withFrameNanos {}
                } while (autoScrollActive && scrollable.isScrollInProgress)
            }
        }
    }

    private suspend fun scrollAtEdge() {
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
                    limitToSelection(velocity * dtSec, drag.selectionBounds)
                }
                val drag = activeDrag ?: break
                if (abs(stepPx) < 0.25f) {
                    autoScrollActive = false
                    break
                }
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
        if (
            activeSelections == 0 ||
                viewportHeight <= 1f ||
                abs(containerSize - viewportHeight) > 2f
        ) {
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
        return when {
            leading >= 0f && trailing <= visibleSize -> 0f
            leading < 0f && trailing > visibleSize -> 0f
            abs(leading) < abs(trailing - visibleSize) -> leading
            else -> trailing - visibleSize
        }
    }
}

@Composable
fun ProvideSelectionScrollViewport(
    scrollable: ScrollableState,
    contentPadding: PaddingValues = PaddingValues(),
    edgeZone: Dp = DefaultSelectionEdgeZone,
    onSelectionChange: ((Boolean) -> Unit)? = null,
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    val density = LocalDensity.current
    val parentBringSpec = LocalBringIntoViewSpec.current
    val parent = LocalSelectionScrollViewport.current
    val viewport = remember(scrollable, parent) { SelectionScrollViewport(scrollable, parent) }
    val edgePx = with(density) { edgeZone.coerceAtLeast(16.dp).toPx() }
    val marginPx = with(density) { DefaultHandleBringMargin.toPx() }
    val minSpeed = with(density) { MinAutoScrollSpeed.toPx() }
    val maxSpeed = with(density) { MaxAutoScrollSpeed.toPx() }
    SideEffect {
        viewport.contentPadding = contentPadding
        viewport.density = density
        viewport.edgeZonePx = edgePx
        viewport.handleMarginPx = marginPx
        viewport.minSpeedPxPerSec = minSpeed
        viewport.maxSpeedPxPerSec = maxSpeed
        viewport.onSelectionChange = onSelectionChange
    }
    LaunchedEffect(viewport) { viewport.runAutoScroll() }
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

private class AlignedBlock(
    val block: SelectableTextBlock,
    val layout: TextLayoutResult,
    val coordinates: LayoutCoordinates?,
    val boundsInContainer: Rect,
    var globalStart: Int = 0,
)

@Stable
internal class SelectableBlockRegistry {
    private val blocks = LinkedHashSet<SelectableTextBlock>()
    private var cachedContainerCoords: LayoutCoordinates? = null
    private var cachedAligned: List<AlignedBlock>? = null
    var cacheAligned: Boolean = true
        set(value) {
            field = value
            if (!value) invalidate()
        }

    internal var sortCount = 0
        private set

    fun register(block: SelectableTextBlock) {
        blocks.add(block)
        invalidate()
    }

    fun unregister(block: SelectableTextBlock) {
        blocks.remove(block)
        invalidate()
    }

    fun invalidate() {
        cachedAligned = null
        cachedContainerCoords = null
    }

    fun resolveAnchor(
        containerCoords: LayoutCoordinates,
        windowPos: Offset,
        maxVerticalDistancePx: Float = Float.POSITIVE_INFINITY,
    ): SelectionAnchor? {
        if (!containerCoords.isAttached) return null
        val aligned =
            if (cacheAligned) computeAndCacheAligned(containerCoords)
            else alignedBlocks(containerCoords)
        val hit =
            findClosestPlacedBlock(
                aligned,
                containerCoords.windowToLocal(windowPos),
                maxVerticalDistancePx = maxVerticalDistancePx,
            ) ?: return null
        val coords = hit.coordinates?.takeIf { it.isAttached } ?: return null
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
        val aligned =
            if (cacheAligned) {
                cachedAligned?.takeIf { cachedContainerCoords === containerCoords }
                    ?: computeAndCacheAligned(containerCoords)
            } else {
                alignedBlocks(containerCoords)
            }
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
        val targetCoords =
            targetEntry.coordinates?.takeIf { it.isAttached }
                ?: return TextRange(anchorStart, anchorEnd)
        val targetLocalPos = targetCoords.windowToLocal(fingerWindowPos)
        val targetCharOffset = resolveDragOffset(targetEntry.layout, targetLocalPos)
        val targetGlobal = targetEntry.globalStart + targetCharOffset
        return when {
            targetGlobal < anchorStart -> TextRange(targetGlobal, anchorEnd)
            targetGlobal > anchorEnd -> TextRange(anchorStart, targetGlobal)
            else -> TextRange(anchorStart, anchorEnd)
        }
    }

    private fun computeAndCacheAligned(containerCoords: LayoutCoordinates): List<AlignedBlock> {
        val aligned = alignedBlocks(containerCoords)
        cachedContainerCoords = containerCoords
        cachedAligned = aligned
        return aligned
    }

    private fun alignedBlocks(containerCoords: LayoutCoordinates): List<AlignedBlock> {
        val aligned = ArrayList<AlignedBlock>(blocks.size)
        for (block in blocks) {
            val layout = block.layout ?: continue
            val coords = block.coordinates?.takeIf { it.isAttached }
            val bounds =
                if (coords == null) Rect.Zero
                else {
                    val origin = containerCoords.localPositionOf(coords, Offset.Zero)
                    Rect(
                        origin.x,
                        origin.y,
                        origin.x + coords.size.width,
                        origin.y + coords.size.height,
                    )
                }
            aligned.add(AlignedBlock(block, layout, coords, bounds))
        }
        sortCount++
        aligned.sortWith { a, b ->
            compareSelectionBounds(a.boundsInContainer, b.boundsInContainer)
        }
        var cursor = 0
        for (entry in aligned) {
            entry.globalStart = cursor
            cursor += entry.layout.layoutInput.text.length
        }
        return aligned
    }

    private fun findClosestPlacedBlock(
        aligned: List<AlignedBlock>,
        containerPos: Offset,
        maxVerticalDistancePx: Float = Float.POSITIVE_INFINITY,
    ): AlignedBlock? {
        var best: AlignedBlock? = null
        var bestDy = Float.POSITIVE_INFINITY
        var bestDx = Float.POSITIVE_INFINITY
        for (entry in aligned) {
            val coords = entry.coordinates
            if (coords == null || !coords.isAttached || entry.layout.layoutInput.text.isEmpty()) {
                continue
            }
            val rect = entry.boundsInContainer
            val dy =
                when {
                    containerPos.y < rect.top -> rect.top - containerPos.y
                    containerPos.y > rect.bottom -> containerPos.y - rect.bottom
                    else -> 0f
                }
            if (dy > maxVerticalDistancePx) continue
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

private class LineHit(val line: Int, val left: Float, val right: Float, val midY: Float)

/** 纵坐标 [y] 落在哪一行，以及这一行文字的左右界和中线；超出首末行时取首末行。 */
private fun TextLayoutResult.lineHit(y: Float): LineHit {
    val maxY = (size.height - 1).coerceAtLeast(0).toFloat()
    val line = getLineForVerticalPosition(y.coerceIn(0f, maxY)).coerceIn(0, lineCount - 1)
    val a = getLineLeft(line)
    val b = getLineRight(line)
    return LineHit(line, min(a, b), max(a, b), (getLineTop(line) + getLineBottom(line)) * 0.5f)
}

internal fun resolveNonEmptyWordRange(layout: TextLayoutResult, localPos: Offset): TextRange? {
    val text = layout.layoutInput.text.text
    if (text.isEmpty() || layout.lineCount <= 0) return null
    val hit = layout.lineHit(localPos.y)
    val line = hit.line
    val rawOffset =
        layout
            .getOffsetForPosition(Offset(localPos.x.coerceIn(hit.left, hit.right), hit.midY))
            .coerceIn(0, text.length)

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
        if (safe > 0 && Character.isSurrogatePair(text[safe - 1], text[safe])) safe - 1 else safe
    return TextRange(start, start + Character.charCount(text.codePointAt(start)))
}

private fun Char.isSelectionPadding(): Boolean =
    isWhitespace() || this == '\u200B' || this == '\u00A0' || this == '\uFEFF'

internal fun resolveDragOffset(layout: TextLayoutResult, localPos: Offset): Int {
    val text = layout.layoutInput.text.text
    if (text.isEmpty() || layout.lineCount <= 0) return 0
    val firstLineHeight = (layout.getLineBottom(0) - layout.getLineTop(0)).coerceAtLeast(1f)
    if (localPos.y < -firstLineHeight * 0.45f) return 0
    val lastLine = layout.lineCount - 1
    val lastLineHeight =
        (layout.getLineBottom(lastLine) - layout.getLineTop(lastLine)).coerceAtLeast(1f)
    if (localPos.y > layout.size.height + lastLineHeight * 0.45f) return text.length

    val hit = layout.lineHit(localPos.y)
    if (localPos.x <= hit.left || localPos.x >= hit.right) {
        val lineStart = layout.getLineStart(hit.line)
        val lineEnd = layout.getLineEnd(hit.line, visibleEnd = true)
        if (lineEnd <= lineStart) return lineStart
        // 界面可能指定了从左到右的段落方向，行内文字仍可以整行从右到左排。
        val startDirection = layout.getBidiRunDirection(lineStart)
        val direction =
            if (startDirection == layout.getBidiRunDirection(lineEnd - 1)) startDirection
            else layout.getParagraphDirection(lineStart)
        val atStart =
            if (direction == ResolvedTextDirection.Rtl) localPos.x >= hit.right
            else localPos.x <= hit.left
        return if (atStart) lineStart else lineEnd
    }
    return layout.getOffsetForPosition(Offset(localPos.x, hit.midY)).coerceIn(0, text.length)
}

@Composable
fun TextSelectionContainer(
    modifier: Modifier = Modifier,
    scrollsInternally: Boolean = false,
    onHasSelectionChange: ((Boolean) -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val state = rememberSelectionState()
    val registry = remember { SelectableBlockRegistry() }
    SideEffect { registry.cacheAligned = !scrollsInternally }
    val viewport = LocalSelectionScrollViewport.current
    val haptic = LocalHapticFeedback.current
    fun anySelected() = state.selectedTexts.any { it.isNotEmpty() }
    val hasSelection by remember(state) { derivedStateOf { anySelected() } }
    if (hasSelection) {
        val latestOnHasSelectionChange by rememberUpdatedState(onHasSelectionChange)
        DisposableEffect(viewport, state) {
            latestOnHasSelectionChange?.invoke(true)
            viewport?.selectionChanged(true)
            onDispose {
                viewport?.selectionChanged(false)
                latestOnHasSelectionChange?.invoke(false)
            }
        }
    }
    val containerCoordsHolder = remember { arrayOfNulls<LayoutCoordinates>(1) }
    fun attachedCoords() = containerCoordsHolder[0]?.takeIf { it.isAttached }
    val dragToken = remember(scrollsInternally) { Any() }
    val longPressBlocker = remember { SelectionLongPressBlocker() }
    val clearAction = remember(state) { { state.clear() } }
    val latestHaptic = rememberUpdatedState(haptic)
    val gestureModifier =
        modifier
            .onGloballyPositioned { containerCoordsHolder[0] = it }
            .pointerInput(state, viewport, dragToken, longPressBlocker) {
                val anchorVerticalSlopPx = SelectionAnchorVerticalSlop.toPx()
                awaitEachGesture {
                    val down =
                        awaitFirstDown(
                            requireUnconsumed = true,
                            pass = PointerEventPass.Final,
                        )
                    if (down.type != PointerType.Touch) return@awaitEachGesture
                    longPressBlocker.clear(down.id.value)
                    val downPosInContainer = down.position
                    val downCoords = attachedCoords() ?: return@awaitEachGesture
                    val downWindowPos = downCoords.localToWindow(downPosInContainer)

                    val longPressed =
                        awaitLongPressOrCancellation(down.id) ?: return@awaitEachGesture
                    if (longPressBlocker.consumeIfBlocked(down.id.value)) return@awaitEachGesture

                    val coordsAtLongPress = attachedCoords() ?: return@awaitEachGesture
                    val anchor =
                        registry.resolveAnchor(
                            coordsAtLongPress,
                            downWindowPos,
                            maxVerticalDistancePx = anchorVerticalSlopPx,
                        ) ?: return@awaitEachGesture
                    val nativeSelected = anySelected()
                    var tookOverDrag = !nativeSelected
                    var dragged = false
                    var lastAppliedRange: TextRange? = null
                    fun applySelection(range: TextRange?) {
                        if (range == null || range.collapsed || range == lastAppliedRange) return
                        lastAppliedRange = range
                        state.select(range)
                    }
                    if (!nativeSelected) {
                        latestHaptic.value.performHapticFeedback(HapticFeedbackType.LongPress)
                        applySelection(anchor.globalFallbackRange)
                    }
                    if (!longPressed.pressed) return@awaitEachGesture

                    val extendSelection: (Offset) -> Unit = { position ->
                        attachedCoords()?.let {
                            applySelection(registry.globalRangeFor(it, anchor, position))
                        }
                    }

                    val scrollTarget = viewport?.scrollTarget()
                    try {
                        while (true) {
                            // 首次进入边缘时也要先于原生拖选处理，否则它会把指尖而非文字滚进视口。
                            val event = awaitPointerEvent(PointerEventPass.Initial)
                            val change = event.changes.firstOrNull { it.id == down.id } ?: break
                            if (longPressBlocker.consumeIfBlocked(down.id.value)) {
                                scrollTarget?.endActiveDrag(dragToken)
                                break
                            }
                            if (!change.pressed) {
                                scrollTarget?.endActiveDrag(dragToken)
                                // 原生拖选会在 Main 阶段收尾。它可能把句末标点处的选区收成空区间，
                                // 抬手后再核对一次，保留有效的原生选区，只给空选区补回长按命中的词。
                                awaitPointerEvent(PointerEventPass.Final)
                                if (longPressBlocker.consumeIfBlocked(down.id.value)) break
                                val finalRange = lastAppliedRange
                                if (finalRange != null) {
                                    state.select(finalRange)
                                } else if (!anySelected()) {
                                    state.select(anchor.globalFallbackRange)
                                }
                                break
                            }
                            val liveCoords = attachedCoords() ?: break
                            val fingerWindowPos = liveCoords.localToWindow(change.position)
                            // 手指按着难免微动，离开按下处一段才算拖选：在边缘区里长按选词不该滚动。
                            dragged =
                                dragged ||
                                    (fingerWindowPos - downWindowPos).getDistance() >
                                        viewConfiguration.touchSlop
                            if (
                                dragged &&
                                    scrollTarget?.updateActiveDrag(
                                        dragToken,
                                        liveCoords.takeUnless {
                                            scrollsInternally && viewport === scrollTarget
                                        },
                                        fingerWindowPos,
                                        extendSelection,
                                    ) == true
                            ) {
                                tookOverDrag = true
                            }
                            if (tookOverDrag) {
                                change.consume()
                                if (dragged) extendSelection(fingerWindowPos)
                            }
                        }
                    } finally {
                        scrollTarget?.endActiveDrag(dragToken)
                    }
                }
            }

    CompositionLocalProvider(
        LocalSelectableBlockRegistry provides registry,
        LocalClearTextSelection provides clearAction,
        LocalSelectionLongPressBlocker provides longPressBlocker,
    ) {
        SelectionContainer(state, gestureModifier) { content() }
    }
}
