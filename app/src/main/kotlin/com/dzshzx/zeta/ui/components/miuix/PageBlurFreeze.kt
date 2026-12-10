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

/** 页面毛玻璃静止冻结的默认稳定窗口（不随系统动画倍率缩短）。 */
internal const val PAGE_BLUR_FREEZE_SETTLE_MS = 150L

/**
 * 通用毛玻璃静止冻结状态机：
 * - 任一信号变化或存在阻断条件时立即发出 `false`（解冻）；
 * - 信号持续不变满 [settleMs] 并完成至少一帧绘制 [awaitRenderedFrame] 后发出 `true`。
 */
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

/**
 * 触摸交互追踪器：在 [PointerEventPass.Initial] 旁路监听按下与抬起（不消费任何手势），
 * 让用户点击开关、按钮、长按菜单或拖动列表时立即解冻并在松手后继续录制一个稳定窗口，确保弹层与顶底栏拿到最新画面。
 */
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

/** 旁路记录容器上的手指交互，驱动静止冻结在点击/拖动瞬间解冻。 */
internal fun Modifier.trackBlurInteraction(tracker: BlurInteractionTracker): Modifier =
    pointerInput(tracker) {
        awaitPointerEventScope {
            while (true) {
                val event = awaitPointerEvent(PointerEventPass.Initial)
                tracker.onPointerState(event.changes.any { it.pressed })
            }
        }
    }

/** 通用页面静止冻结信号：阻断态复用静态常量避免热路径分配。 */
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

/**
 * 通用列表页（[MiuixPage]、侧栏列表等）静止冻结状态： 滚动、手指交互、[blocked] 为真或列表几何/[extraKey] 变化时解冻，静止满
 * [PAGE_BLUR_FREEZE_SETTLE_MS] 后冻结， 使页内呼吸点、转圈与整秒秒表不再触发整页离屏重录。
 */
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

/** 通用静态/整窗容器（如侧栏抽屉整窗录制）的静止冻结状态。 */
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

/** 支持在 `LazyListState` 与单/双向 `ScrollState` 间切换的页面共用冻结位置键。 */
internal data class ScrollableBlurPositionKey(
    val layoutFingerprint: Long,
    val scrollX: Int,
    val scrollY: Int,
)

/** 判断当前活跃滚动容器是否正在滚动（用于阻断页面毛玻璃静止冻结）。 */
internal fun scrollableBlurBlocked(
    usesLazyList: Boolean,
    listState: LazyListState,
    verticalScroll: ScrollState,
    horizontalScroll: ScrollState? = null,
): Boolean =
    if (usesLazyList) listState.isScrollInProgress
    else verticalScroll.isScrollInProgress || horizontalScroll?.isScrollInProgress == true

/** 读取当前活跃滚动容器的位置指纹或偏移量（用于静止冻结状态机探测滚动变化）。 */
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

/**
 * 列表布局或滚动位置发生变化时在绘制前立刻失效静止冻结的离屏录制，避免折叠展开或滚动首帧先画出一帧旧毛玻璃。
 * 空闲态仅发生重绘（如跳点/呼吸）不改布局几何，不触发失效，保持静止冻结省电语义；活跃非冻结态跳过失效调用。
 */
internal fun Modifier.invalidateBackdropOnLayoutChange(
    backdrop: PageLayerBackdrop?,
    listState: LazyListState,
): Modifier = backdrop?.let { this then BackdropLayoutInvalidateElement(it, listState) } ?: this

/** 默认读取当前 [LocalPageBackdrop] 的重载，供 [MiuixPageScaffold] 子树直接挂载而无需层层透传 backdrop。 */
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
        val current = layoutGeometryFingerprint(listState.layoutInfo)
        val shouldInvalidate = !hasFingerprint || current != lastFingerprint
        hasFingerprint = true
        lastFingerprint = current
        if (shouldInvalidate && backdrop.isFrozen && backdrop.hasRecorded) {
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

/** 零分配计算当前列表可见项与视口留白的几何指纹，仅用于探测静止冻结后首帧布局变化。 */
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
