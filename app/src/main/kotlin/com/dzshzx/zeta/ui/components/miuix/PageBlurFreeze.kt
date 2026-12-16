package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.lazy.LazyListLayoutInfo
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.node.CompositionLocalConsumerModifierNode
import androidx.compose.ui.node.GlobalPositionAwareModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.currentValueOf
import androidx.compose.ui.platform.InspectorInfo
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.transformLatest

internal const val PAGE_BLUR_FREEZE_SETTLE_MS = 150L

@OptIn(ExperimentalCoroutinesApi::class)
internal fun <T> observeBlurFrozen(
    signals: Flow<T>,
    blocksFreeze: (T) -> Boolean,
    settleMs: Long = PAGE_BLUR_FREEZE_SETTLE_MS,
    awaitRenderedFrame: suspend () -> Unit = { withFrameNanos {} },
): Flow<Boolean> =
    signals
        .distinctUntilChanged()
        .transformLatest { signal ->
            emit(false)
            if (blocksFreeze(signal)) return@transformLatest
            delay(settleMs)
            awaitRenderedFrame()
            emit(true)
        }
        .distinctUntilChanged()

@Stable
internal class BlurInteractionTracker {
    var touching by mutableStateOf(false)
        private set

    var token by mutableIntStateOf(0)
        private set

    internal fun onPointerState(anyPressed: Boolean) {
        if (anyPressed == touching) return
        touching = anyPressed
        if (!anyPressed) token++
    }
}

internal fun Modifier.trackBlurInteraction(tracker: BlurInteractionTracker): Modifier =
    pointerInput(tracker) {
        awaitPointerEventScope {
            while (true) {
                val event = awaitPointerEvent(PointerEventPass.Initial)
                tracker.onPointerState(event.changes.any { it.pressed })
            }
        }
    }

internal data class PageBlurFreezeSignal(
    val blocked: Boolean,
    val layoutFingerprint: Long,
    val interactionToken: Int,
    val extraKey: Any?,
)

private val BlockedPageBlurFreezeSignal =
    PageBlurFreezeSignal(
        blocked = true,
        layoutFingerprint = 0L,
        interactionToken = 0,
        extraKey = null,
    )

@Composable
internal fun rememberLazyListBlurFrozen(
    backdrop: PageLayerBackdrop?,
    listState: LazyListState,
    interaction: BlurInteractionTracker,
    blocked: () -> Boolean = { false },
    extraKey: () -> Any? = { null },
): Boolean {
    if (backdrop == null) return false
    val currentBlocked by rememberUpdatedState(blocked)
    val currentExtraKey by rememberUpdatedState(extraKey)
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    var frozen by remember(backdrop, listState) { mutableStateOf(false) }
    LaunchedEffect(backdrop, lifecycle, listState, interaction) {
        val signals = snapshotFlow {
            if (listState.isScrollInProgress || interaction.touching || currentBlocked()) {
                BlockedPageBlurFreezeSignal
            } else {
                PageBlurFreezeSignal(
                    blocked = false,
                    layoutFingerprint = layoutGeometryFingerprint(listState.layoutInfo),
                    interactionToken = interaction.token,
                    extraKey = currentExtraKey(),
                )
            }
        }
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            try {
                observeBlurFrozen(signals, blocksFreeze = { it.blocked }).collect { frozen = it }
            } finally {
                frozen = false
            }
        }
    }
    return frozen
}

@Composable
internal fun rememberStaticBlurFrozen(
    backdrop: PageLayerBackdrop?,
    interaction: BlurInteractionTracker,
    blocked: () -> Boolean,
    extraKey: () -> Any? = { null },
): Boolean {
    if (backdrop == null) return false
    val currentBlocked by rememberUpdatedState(blocked)
    val currentExtraKey by rememberUpdatedState(extraKey)
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    var frozen by remember(backdrop) { mutableStateOf(false) }
    LaunchedEffect(backdrop, lifecycle, interaction) {
        val signals = snapshotFlow {
            if (interaction.touching || currentBlocked()) {
                BlockedPageBlurFreezeSignal
            } else {
                PageBlurFreezeSignal(
                    blocked = false,
                    layoutFingerprint = 0L,
                    interactionToken = interaction.token,
                    extraKey = currentExtraKey(),
                )
            }
        }
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            try {
                observeBlurFrozen(signals, blocksFreeze = { it.blocked }).collect { frozen = it }
            } finally {
                frozen = false
            }
        }
    }
    return frozen
}

internal data class ScrollableBlurPositionKey(
    val layoutFingerprint: Long,
    val scrollX: Int,
    val scrollY: Int,
)

internal fun scrollableBlurBlocked(
    usesLazyList: Boolean,
    listState: LazyListState,
    verticalScroll: ScrollState,
    horizontalScroll: ScrollState? = null,
): Boolean =
    if (usesLazyList) listState.isScrollInProgress
    else verticalScroll.isScrollInProgress || horizontalScroll?.isScrollInProgress == true

internal fun scrollableBlurPositionKey(
    usesLazyList: Boolean,
    listState: LazyListState,
    verticalScroll: ScrollState,
    horizontalScroll: ScrollState? = null,
): ScrollableBlurPositionKey =
    if (usesLazyList) {
        ScrollableBlurPositionKey(layoutGeometryFingerprint(listState.layoutInfo), 0, 0)
    } else {
        ScrollableBlurPositionKey(0L, horizontalScroll?.value ?: 0, verticalScroll.value)
    }

internal fun Modifier.invalidateBackdropOnLayoutChange(
    backdrop: PageLayerBackdrop?,
    listState: LazyListState,
): Modifier = backdrop?.let { this then BackdropLayoutInvalidateElement(it, listState) } ?: this

internal fun Modifier.invalidateBackdropOnLayoutChange(listState: LazyListState): Modifier =
    this then BackdropLayoutInvalidateElement(backdrop = null, listState = listState)

private data class BackdropLayoutInvalidateElement(
    private val backdrop: PageLayerBackdrop?,
    private val listState: LazyListState,
) : ModifierNodeElement<BackdropLayoutInvalidateNode>() {
    override fun create(): BackdropLayoutInvalidateNode =
        BackdropLayoutInvalidateNode(backdrop, listState)

    override fun update(node: BackdropLayoutInvalidateNode) {
        node.updateTarget(backdrop, listState)
    }

    override fun InspectorInfo.inspectableProperties() {
        name = "invalidateBackdropOnLayoutChange"
    }
}

private class BackdropLayoutInvalidateNode(
    private var explicitBackdrop: PageLayerBackdrop?,
    private var listState: LazyListState,
) : Modifier.Node(), GlobalPositionAwareModifierNode, CompositionLocalConsumerModifierNode {
    private var resolvedBackdrop: PageLayerBackdrop? = explicitBackdrop
    private var hasFingerprint = false
    private var lastFingerprint = 0L

    private fun activeBackdrop(): PageLayerBackdrop? {
        val current =
            explicitBackdrop
                ?: if (isAttached) currentValueOf(LocalPageBackdrop) as? PageLayerBackdrop else null
        if (current !== resolvedBackdrop) {
            resolvedBackdrop = current
            hasFingerprint = false
            lastFingerprint = 0L
        }
        return current
    }

    fun updateTarget(newBackdrop: PageLayerBackdrop?, newListState: LazyListState) {
        val targetChanged = explicitBackdrop !== newBackdrop || listState !== newListState
        explicitBackdrop = newBackdrop
        listState = newListState
        if (targetChanged) {
            resolvedBackdrop = newBackdrop
            hasFingerprint = false
            lastFingerprint = 0L
        }
    }

    override fun onGloballyPositioned(coordinates: LayoutCoordinates) {
        if (!coordinates.isAttached) return
        val backdrop = activeBackdrop() ?: return
        if (!backdrop.isFrozen || !backdrop.hasRecorded) {
            hasFingerprint = false
            return
        }
        val current = layoutGeometryFingerprint(listState.layoutInfo)
        val shouldInvalidate = !hasFingerprint || current != lastFingerprint
        hasFingerprint = true
        lastFingerprint = current
        if (shouldInvalidate) {
            backdrop.invalidateRecording()
        }
    }

    override fun onDetach() {
        val backdrop = resolvedBackdrop
        if (backdrop != null && backdrop.isFrozen && backdrop.hasRecorded) {
            backdrop.invalidateRecording()
        }
        resolvedBackdrop = null
        hasFingerprint = false
        lastFingerprint = 0L
    }
}

internal fun layoutGeometryFingerprint(info: LazyListLayoutInfo): Long {
    var h = 1125899906842597L
    h = h * 31L + info.totalItemsCount
    h = h * 31L + info.viewportStartOffset
    h = h * 31L + info.viewportEndOffset
    h = h * 31L + info.viewportSize.width
    h = h * 31L + info.viewportSize.height
    h = h * 31L + info.beforeContentPadding
    h = h * 31L + info.afterContentPadding
    val visible = info.visibleItemsInfo
    h = h * 31L + visible.size
    for (i in 0 until visible.size) {
        val item = visible[i]
        h = h * 31L + item.key.hashCode()
        h = h * 31L + item.index
        h = h * 31L + item.offset
        h = h * 31L + item.size
    }
    return h
}
