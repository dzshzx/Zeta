package com.dzshzx.zeta.assistant

import androidx.compose.animation.core.Animatable
import androidx.compose.foundation.gestures.ScrollableState
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.lazy.LazyListLayoutInfo
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.AwaitPointerEventScope
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerId
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.changedToUpIgnoreConsumed
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.ZetaMotion
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.roundToInt
import kotlin.math.sign
import kotlinx.coroutines.flow.collectLatest

private const val MediumFraction = 0.58f

private const val DismissRubber = 0.28f
private const val HandoffRubber = 0.36f

internal const val HandoffHintProgress = 0.18f

internal val AssistantDismissDistance = 96.dp

/** 回答面板上半截（把手、带上的屏幕、回答区）的几个尺寸，换成了像素。 */
@Immutable
internal data class SheetMetrics(
    /** 出回答时直接升到的基础高度。 */
    val base: Float,
    /** 拖到最低档以下再多拖这么多，松手关掉。 */
    val dismiss: Float,
    /** 在最高档从把手再往上拉这么多，松手打开 Zeta。 */
    val handoff: Float,
    /** 拉过最高档时面板往上跟手最多这么多。 */
    val maxLift: Float,
    /** 自动长高至少差这么多才动，免得来回抖。 */
    val tolerance: Float,
    /** 自动长高时回答下面多留的一点余量。 */
    val slack: Float,
) {
    companion object {
        fun of(density: Density): SheetMetrics =
            with(density) {
                SheetMetrics(
                    base = 304.dp.toPx(),
                    dismiss = AssistantDismissDistance.toPx(),
                    handoff = 24.dp.toPx(),
                    maxLift = 40.dp.toPx(),
                    tolerance = 6.dp.toPx(),
                    slack = 12.dp.toPx(),
                )
            }
    }
}

/** 面板上半截松手时停得住的几档高度（像素）：最低、基础、中间、最高。 */
@Immutable
internal data class SheetStops(val lowest: Float, val base: Float, val max: Float) {
    val medium: Float
        get() = base + (max - base) * MediumFraction

    /** 离 [height] 最近的一档。 */
    fun nearest(height: Float): Float = listOf(lowest, base, medium, max).minBy { abs(it - height) }

    companion object {
        /** [base] 是基础高度，[grown] 是已经长到（或上次停到）的高度，[max] 是放得下的最大高度；都截在 [max] 以内。 */
        fun of(base: Float, grown: Float, max: Float): SheetStops {
            val cap = max.coerceAtLeast(0f)
            val clampedBase = base.coerceIn(0f, cap)
            return SheetStops(minOf(clampedBase, grown).coerceIn(0f, cap), clampedBase, cap)
        }
    }
}

/** 一次拖动里面板的位置：[height] 截在最低和最高档之间，[dismiss] 是拖到最低档以下多出来的距离，[handoff] 是拉过最高档多出来的距离。 */
@Immutable
internal data class SheetPull(val height: Float, val dismiss: Float = 0f, val handoff: Float = 0f) {
    private val reach: Float
        get() = height + handoff - dismiss

    /** 手指往下移了 [delta]（根坐标，往上为负）以后的位置；[allowHandoff] 为 false 时拉过最高档不算数（列表区的拖动）。 */
    fun dragBy(delta: Float, stops: SheetStops, allowHandoff: Boolean): SheetPull {
        val wanted = reach - delta
        return SheetPull(
            height = wanted.coerceIn(stops.lowest, stops.max),
            dismiss = (stops.lowest - wanted).coerceAtLeast(0f),
            handoff = if (allowHandoff) (wanted - stops.max).coerceAtLeast(0f) else 0f,
        )
    }

    /** 已经在最高档、又拉够了：松手打开 Zeta。 */
    fun handoffReady(stops: SheetStops, metrics: SheetMetrics): Boolean =
        height >= stops.max - 1f && handoff >= metrics.handoff

    /** 面板整体跟手的位移：拖到最低档以下往下沉，拉过最高档往上浮（有阻尼）。 */
    fun rubber(metrics: SheetMetrics): Float =
        dismiss * DismissRubber - (handoff * HandoffRubber).coerceAtMost(metrics.maxLift)

    /** 松手（[commit] 为 false 是手势被取消）：拖够了关掉，在最高档从把手拉够了打开 Zeta，其余停到最近的一档。 */
    fun release(
        stops: SheetStops,
        metrics: SheetMetrics,
        commit: Boolean,
        allowHandoff: Boolean,
    ): SheetRelease =
        when {
            commit && dismiss >= metrics.dismiss -> SheetRelease.Dismiss
            commit && allowHandoff && handoffReady(stops, metrics) -> SheetRelease.Handoff
            else -> SheetRelease.Settle(stops.nearest(height))
        }
}

internal sealed interface SheetRelease {
    data object Dismiss : SheetRelease

    data object Handoff : SheetRelease

    data class Settle(val height: Float) : SheetRelease
}

/**
 * 回答面板上半截的高度：出回答时直接升到基础高度，之后按回答需要平滑长高、只长不缩，到最大高度后在回答区里滚动；用户拖过以后不再自动长高，松手停到最近的一档。
 *
 * 最大高度由面板量出来：浮窗可用的高度（[room]）减去面板上半截以外的部分（整块面板 [panel] 减上半截 [frame]），所以键盘弹出时跟着变小。
 */
@Stable
internal class SheetState(val metrics: SheetMetrics) {
    /** 有回答、面板铺开着。 */
    var open by mutableStateOf(false)
        private set

    private var settled by mutableFloatStateOf(0f)

    /** 上半截此刻的高度：动画和拖动都改它。 */
    var height by mutableFloatStateOf(0f)
        private set

    private var pull by mutableStateOf<SheetPull?>(null)

    /** 正在拖：只在开始、结束拖动时改，组合阶段可以读。 */
    var dragging by mutableStateOf(false)
        private set

    /** 松手次数：开始和结束拖动可能落在同一次快照通知之间，只看 [dragging] 的订阅会漏掉这次拖动，高度和整体位移就停在手指放开处； 带上它，每次松手都一定重新归位。 */
    var releases by mutableIntStateOf(0)
        private set

    /** 面板整体跟手的上下位移。 */
    var rubber by mutableFloatStateOf(0f)
        private set

    var autoExpand by mutableStateOf(true)
        private set

    var room by mutableIntStateOf(0)
    var panel by mutableIntStateOf(0)
    var frame by mutableIntStateOf(0)

    /** 回答区的可见高度和回答内容的全高。 */
    var viewport by mutableIntStateOf(0)
    var content by mutableIntStateOf(0)

    private val heightAnim = Animatable(0f)
    private val rubberAnim = Animatable(0f)

    val max: Float
        get() = (room - (panel - frame)).toFloat().coerceAtLeast(0f)

    private val effectiveBase: Float
        get() = if (room > 0) minOf(metrics.base, room * 0.48f) else metrics.base

    val stops: SheetStops
        get() = SheetStops.of(effectiveBase, settled, max)

    /** 不拖的时候高度往这里走。 */
    val target: Float
        get() = if (open) settled.coerceIn(0f, max) else 0f

    /** 过顶拉取的进度：0 到 1。 */
    val handoffProgress: Float
        get() = ((pull?.handoff ?: 0f) / metrics.handoff).coerceIn(0f, 1f)

    val handoffReady: Boolean
        get() = pull?.handoffReady(stops, metrics) == true

    /** 回答出来了：直接定到基础高度。 */
    fun show() {
        if (open) return
        open = true
        autoExpand = true
        settled = effectiveBase
    }

    /** 回答区需要的高度（截在基础和最大高度之间）；不该自动长高时为 null。 */
    fun wanted(): Float? {
        if (!open || !autoExpand || dragging || viewport <= 0) return null
        val need = frame - viewport + content + metrics.slack
        return minOf(maxOf(need, effectiveBase), max)
    }

    /** 只长不缩：比现在定下的高出一截才长。 */
    fun grow(need: Float) {
        if (autoExpand && !dragging && need > settled + metrics.tolerance) settled = need
    }

    /** 回答区的拖动要不要接过来改面板高度：往上拖时面板还没到最高，往下拖时回答已经滚到顶。 */
    fun claims(totalDy: Float, listAtTop: Boolean): Boolean =
        (totalDy < 0f && height < max - 1f) || (totalDy > 0f && listAtTop)

    fun startDrag() {
        if (autoExpand) {
            autoExpand = false
            if (settled > height + metrics.tolerance) settled = height
        }
        val stops = stops
        val start = SheetPull(height.coerceIn(stops.lowest, stops.max))
        pull = start
        dragging = true
        height = start.height
        rubber = 0f
    }

    fun dragBy(delta: Float, allowHandoff: Boolean) {
        val current = pull ?: return
        val next = current.dragBy(delta, stops, allowHandoff)
        pull = next
        height = next.height
        rubber = next.rubber(metrics)
    }

    fun finishDrag(commit: Boolean, allowHandoff: Boolean): SheetRelease {
        val current = pull ?: return SheetRelease.Settle(height)
        val release = current.release(stops, metrics, commit, allowHandoff)
        settled =
            when (release) {
                is SheetRelease.Settle -> release.height
                else -> settled
            }
        pull = null
        dragging = false
        releases++
        return release
    }

    /** 不拖的时候把高度弹到 [target]（弹簧不回弹，拖过以后快一些）。 */
    suspend fun follow(target: Float) {
        if (abs(heightAnim.value - height) > 0.5f) heightAnim.snapTo(height)
        val spec = if (autoExpand) ZetaMotion.spatialSlow<Float>() else ZetaMotion.SpatialStandard
        heightAnim.animateTo(target, spec) { if (!dragging) height = value }
    }

    /** 松手后面板整体的位移弹回 0。 */
    suspend fun settleRubber() {
        if (abs(rubber) <= 0.5f) {
            rubber = 0f
            return
        }
        rubberAnim.snapTo(rubber)
        rubberAnim.animateTo(0f, ZetaMotion.SpatialSnappy) { if (!dragging) rubber = value }
    }
}

@Composable
internal fun rememberSheetState(shown: Boolean): SheetState {
    val density = LocalDensity.current
    val sheet = remember { SheetState(SheetMetrics.of(density)) }
    LaunchedEffect(shown) { if (shown) sheet.show() }
    LaunchedEffect(sheet) {
        snapshotFlow { if (sheet.dragging) null else sheet.releases to sheet.target }
            .collectLatest { it?.let { (_, target) -> sheet.follow(target) } }
    }
    LaunchedEffect(sheet) {
        snapshotFlow { sheet.dragging to sheet.releases }
            .collectLatest { (dragging, _) -> if (!dragging) sheet.settleRubber() }
    }
    LaunchedEffect(sheet) { snapshotFlow { sheet.wanted() }.collect { it?.let(sheet::grow) } }
    return sheet
}

internal fun estimateLazyContentHeight(
    totalItemsCount: Int,
    firstVisibleIndex: Int,
    firstVisibleOffset: Int,
    lastVisibleIndex: Int,
    visibleCount: Int,
    maxVisibleBottom: Int,
    beforeContentPadding: Int,
    afterContentPadding: Int,
    canScrollBackward: Boolean,
    canScrollForward: Boolean,
    viewport: Int,
    tolerance: Float,
): Int? {
    if (totalItemsCount <= 0) return (beforeContentPadding + afterContentPadding).coerceAtLeast(0)
    if (visibleCount <= 0) return null
    if (!canScrollBackward && !canScrollForward) {
        return (beforeContentPadding + maxVisibleBottom + afterContentPadding).coerceAtLeast(0)
    }
    val hiddenBefore = firstVisibleIndex.coerceAtLeast(0)
    val hiddenAfter = (totalItemsCount - 1 - lastVisibleIndex).coerceAtLeast(0)
    val span = (maxVisibleBottom - firstVisibleOffset).coerceAtLeast(0)
    val avg = span.toFloat() / visibleCount
    val estimated =
        beforeContentPadding +
            span +
            ((hiddenBefore + hiddenAfter) * avg).roundToInt() +
            afterContentPadding
    val minOverflow = viewport + ceil(tolerance).toInt() + 1
    return maxOf(estimated, minOverflow)
}

/**
 * 从 [LazyListLayoutInfo] 估算回答内容全高，供 [SheetState.content] 自动长高：
 * - 无内容时返回上下内边距之和；
 * - 首尾都在视口内时取 `beforeContentPadding + maxVisibleBottom + afterContentPadding` 精确值；
 * - 任一侧可滚动（包括流式跟底后 `canScrollBackward && !canScrollForward`）时，按可见项跨度与前后隐藏项数估算总高， 确保面板随流式输出平滑长高到
 *   `max` 档而不必全量测量屏外项。
 */
internal fun LazyListLayoutInfo.estimateContentHeight(
    canScrollBackward: Boolean,
    canScrollForward: Boolean,
    viewport: Int,
    tolerance: Float,
): Int? {
    val visible = visibleItemsInfo
    return estimateLazyContentHeight(
        totalItemsCount = totalItemsCount,
        firstVisibleIndex = visible.firstOrNull()?.index ?: 0,
        firstVisibleOffset = visible.firstOrNull()?.offset ?: 0,
        lastVisibleIndex = visible.lastOrNull()?.index ?: -1,
        visibleCount = visible.size,
        maxVisibleBottom = visible.maxOfOrNull { it.offset + it.size } ?: 0,
        beforeContentPadding = beforeContentPadding,
        afterContentPadding = afterContentPadding,
        canScrollBackward = canScrollBackward,
        canScrollForward = canScrollForward,
        viewport = viewport,
        tolerance = tolerance,
    )
}

/** 面板上半截按 [SheetState.height] 定高（只在布局时读，拖动不引起重组），并量下实际的高度。 */
internal fun Modifier.sheetHeight(sheet: SheetState): Modifier = layout { measurable, constraints ->
    val height = sheet.height.roundToInt().coerceIn(constraints.minHeight, constraints.maxHeight)
    sheet.frame = height
    val placeable = measurable.measure(constraints.copy(minHeight = height, maxHeight = height))
    layout(placeable.width, height) { placeable.place(0, 0) }
}

/** 回答面板的拖动：[scrollable] 为 null 时是把手（Main 阶段，过顶拉取算数），否则是回答区（Initial 阶段，先于滚动拦下该归面板的拖动，过顶拉取不算）。 */
@Composable
internal fun Modifier.sheetDrag(
    sheet: SheetState,
    scrollable: ScrollableState?,
    onRelease: (SheetRelease) -> Unit,
): Modifier {
    val anchor = remember { RootAnchor() }
    val release = rememberUpdatedState(onRelease)
    val drag = remember(sheet, scrollable) { SheetDrag(sheet, scrollable, release) }
    val pass = if (scrollable == null) PointerEventPass.Main else PointerEventPass.Initial
    return onGloballyPositioned { anchor.coords = it }
        .pointerInput(drag) { detectRootVerticalDrag(anchor, pass, drag) }
}

private class SheetDrag(
    private val sheet: SheetState,
    private val scrollable: ScrollableState?,
    private val release: State<(SheetRelease) -> Unit>,
) : VerticalDragSink {
    private val fromHandle = scrollable == null

    override fun shouldStart(totalDy: Float): Boolean =
        fromHandle || sheet.claims(totalDy, scrollable?.canScrollBackward != true)

    override fun start() = sheet.startDrag()

    override fun drag(delta: Float) = sheet.dragBy(delta, allowHandoff = fromHandle)

    override fun end(commit: Boolean) =
        release.value(sheet.finishDrag(commit, allowHandoff = fromHandle))
}

/** 把本地坐标换成根坐标。面板拖动时自己在动，本地坐标的位移会抖，按根坐标算才稳；布局没挂上时只能用本地坐标。 */
internal class RootAnchor {
    var coords: LayoutCoordinates? = null

    fun toRoot(local: Offset): Offset {
        val current = coords
        return if (current != null && current.isAttached) current.localToRoot(local) else local
    }
}

internal interface VerticalDragSink {
    /** 手指刚竖着越过 touch slop 时问一次；[totalDy] 是从按下算起的根坐标竖直位移，向下为正。 */
    fun shouldStart(totalDy: Float): Boolean

    fun start()

    fun drag(delta: Float)

    /** [commit] 为 true 表示手指干净地抬起，false 表示被取消或被别人接走。 */
    fun end(commit: Boolean)
}

/**
 * 竖直拖动识别：每次手势只跟第一根按下的手指，按根坐标判方向。竖向越过 touch slop 且 [VerticalDragSink.shouldStart] 同意后才算这次拖动归面板，
 * 从此消费这根手指的移动；横向先越过 slop 的手势整个放弃。在 [PointerEventPass.Main] 阶段，别人先消费了移动就算被接走。
 *
 * 开始以后不论怎样结束（抬手、手指事件不见、被接走、协程被取消），都恰好调用一次 [VerticalDragSink.end]。
 */
internal suspend fun PointerInputScope.detectRootVerticalDrag(
    anchor: RootAnchor,
    pass: PointerEventPass,
    sink: VerticalDragSink,
) {
    awaitEachGesture {
        val down = awaitFirstDown(requireUnconsumed = false, pass = pass)
        val origin = anchor.toRoot(down.position)
        val totalDy =
            awaitVerticalSlop(down.id, origin, anchor, pass, sink) ?: return@awaitEachGesture
        sink.start()
        var commit = false
        try {
            // 补上 slop 以内没跟手的那一段，面板在越过 slop 那一刻不跳
            val catchUp = totalDy - sign(totalDy) * viewConfiguration.touchSlop
            if (catchUp != 0f) sink.drag(catchUp)
            commit = followVerticalDrag(down.id, origin.y + totalDy, anchor, pass, sink)
        } finally {
            sink.end(commit)
        }
    }
}

private suspend fun AwaitPointerEventScope.awaitVerticalSlop(
    id: PointerId,
    origin: Offset,
    anchor: RootAnchor,
    pass: PointerEventPass,
    sink: VerticalDragSink,
): Float? {
    val slop = viewConfiguration.touchSlop
    while (true) {
        val change = awaitPointerEvent(pass).changes.firstOrNull { it.id == id } ?: return null
        if (change.changedToUpIgnoreConsumed()) return null
        if (pass == PointerEventPass.Main && change.isConsumed) return null
        val total = anchor.toRoot(change.position) - origin
        val dx = abs(total.x)
        val dy = abs(total.y)
        if (dx > slop && dx > dy) return null
        if (dy > slop && dy >= dx) {
            if (!sink.shouldStart(total.y)) return null
            change.consume()
            return total.y
        }
    }
}

private suspend fun AwaitPointerEventScope.followVerticalDrag(
    id: PointerId,
    startY: Float,
    anchor: RootAnchor,
    pass: PointerEventPass,
    sink: VerticalDragSink,
): Boolean {
    var lastY = startY
    while (true) {
        val change = awaitPointerEvent(pass).changes.firstOrNull { it.id == id } ?: return false
        if (change.changedToUpIgnoreConsumed()) {
            return pass == PointerEventPass.Initial || !change.isConsumed
        }
        if (pass == PointerEventPass.Main && change.isConsumed) return false
        val y = anchor.toRoot(change.position).y
        val delta = y - lastY
        if (delta != 0f) sink.drag(delta)
        lastY = y
        change.consume()
    }
}
