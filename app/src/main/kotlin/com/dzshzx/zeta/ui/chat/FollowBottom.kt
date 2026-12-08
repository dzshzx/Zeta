package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.gestures.ScrollableState
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.interaction.DragInteraction
import androidx.compose.foundation.interaction.InteractionSource
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.node.GlobalPositionAwareModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.platform.InspectorInfo
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.launch

/** 一次贴底滚动请求的位移量：足够大以触发列表同步重测并夹紧到内容最底端。 */
private const val ScrollToEndDelta = 1_000_000f

/** 列表仍可继续向下滚时的底部几何签名：避免布尔值去重吞掉连续多帧增高事件。 */
private data class BottomOverflowSignal(
    val totalItemsCount: Int,
    val lastVisibleIndex: Int,
    val lastVisibleEnd: Int,
    val viewportEndOffset: Int,
    val afterContentPadding: Int,
)

/**
 * 贴底跟随：[following] 时内容一长出屏幕就滚到最底端。 用户往上拖就停下；拖完、或者滚动停下时在最底端（而且列表确实滚得动）就恢复。程序跳到别处（接上更早的记录、查找跳转）前调
 * [pause]， 发消息、点「回到底部」时调 [resume]。聊天页、子代理查看页和助理回复区共用。
 */
@Stable
class FollowBottom(
    private val scrollable: ScrollableState,
    private val interactions: InteractionSource,
    following: Boolean,
    private val active: () -> Boolean = { true },
    private val canAutoResume: () -> Boolean = { true },
    private val followToEnd: suspend () -> Unit,
) {
    constructor(
        listState: LazyListState,
        following: Boolean,
        canAutoResume: () -> Boolean = { true },
    ) : this(
        scrollable = listState,
        interactions = listState.interactionSource,
        following = following,
        canAutoResume = canAutoResume,
        followToEnd = {
            snapshotFlow { listState.bottomOverflowSignal() }
                .collect { signal ->
                    if (signal != null) runScrollIgnoringPreemption { listState.scrollToEnd() }
                }
        },
    )

    var following by mutableStateOf(following)
        private set

    /** 当前是否处于应同步贴底的状态。 */
    internal fun shouldPinNow(): Boolean = following && active()

    fun pause() {
        following = false
    }

    fun resume() {
        following = true
    }

    /** 跟着手势和内容变化走，直到所在的协程被取消。由 [rememberFollowBottom] 挂在界面上。 */
    suspend fun run() = coroutineScope {
        launch { watchDrags() }
        launch { watchSettled() }
        scrollWhileFollowing()
    }

    /** 用户往上拖就停下；拖完时在最底端就恢复。 */
    private suspend fun watchDrags() {
        interactions.interactions.collect { interaction ->
            when (interaction) {
                is DragInteraction.Start -> following = false
                is DragInteraction.Stop,
                is DragInteraction.Cancel ->
                    if (!scrollable.canScrollForward && canAutoResume()) following = true
            }
        }
    }

    /** 滚动停下时停在最底端就恢复。 */
    private suspend fun watchSettled() {
        // 内容还不满一屏时不算「停在底部」：子代理查看页一开始不跟，内容还没载入时不能就此跟上
        snapshotFlow {
            !scrollable.isScrollInProgress &&
                !scrollable.canScrollForward &&
                scrollable.canScrollBackward
        }
            .collect { settledAtEnd -> if (settledAtEnd && canAutoResume()) following = true }
    }

    /** 跟着的时候，内容一长出屏幕就滚到最底端。 */
    private suspend fun scrollWhileFollowing() {
        snapshotFlow { following && active() }.collectLatest { on -> if (on) followToEnd() }
    }
}

/** 挂在 `LazyColumn` 上的同帧贴底修饰符：列表布局落定后、绘制之前同步把底部追平，避免卡片展开或底栏增高时 首帧先向下越过底栏，下一帧才被异步协程拉回造成的跳动。 */
fun Modifier.followBottom(follow: FollowBottom, listState: LazyListState): Modifier =
    this then FollowBottomPinElement(follow, listState)

private data class FollowBottomPinElement(
    private val follow: FollowBottom,
    private val listState: LazyListState,
) : ModifierNodeElement<FollowBottomPinNode>() {
    override fun create(): FollowBottomPinNode = FollowBottomPinNode(follow, listState)

    override fun update(node: FollowBottomPinNode) {
        node.follow = follow
        node.listState = listState
    }

    override fun InspectorInfo.inspectableProperties() {
        name = "followBottom"
    }
}

private class FollowBottomPinNode(
    var follow: FollowBottom,
    var listState: LazyListState,
) : Modifier.Node(), GlobalPositionAwareModifierNode {
    private var pinning = false

    override fun onGloballyPositioned(coordinates: LayoutCoordinates) {
        if (pinning || !coordinates.isAttached) return
        if (!follow.shouldPinNow() || listState.isScrollInProgress || !listState.canScrollForward) {
            return
        }
        pinning = true
        try {
            listState.pinToEndSync()
        } finally {
            pinning = false
        }
    }
}

/** 挂在 [listState] 上的贴底跟随；[following] 是一开始跟不跟，[canAutoResume] 为假时不因停在底端自动恢复。 */
@Composable
fun rememberFollowBottom(
    listState: LazyListState,
    following: Boolean = true,
    canAutoResume: () -> Boolean = { true },
): FollowBottom {
    val latestCanAutoResume by rememberUpdatedState(canAutoResume)
    val follow =
        remember(listState) {
            FollowBottom(listState, following, canAutoResume = { latestCanAutoResume() })
        }
    LaunchedEffect(follow) { follow.run() }
    return follow
}

/** 挂在 [scrollState] 上的贴底跟随；只在 [active] 为真（如回答流式输出中）时随内容长高自动滚底。 */
@Composable
fun rememberFollowBottom(
    scrollState: ScrollState,
    active: Boolean = true,
    following: Boolean = true,
): FollowBottom {
    val activeState = rememberUpdatedState(active)
    val follow =
        remember(scrollState) {
            FollowBottom(
                scrollable = scrollState,
                interactions = scrollState.interactionSource,
                following = following,
                active = { activeState.value },
                followToEnd = {
                    snapshotFlow {
                        if (scrollState.isScrollInProgress) null else scrollState.maxValue
                    }
                        .collect { max ->
                            if (max != null && max > scrollState.value) {
                                runScrollIgnoringPreemption { scrollState.scrollTo(max) }
                            }
                        }
                },
            )
        }
    LaunchedEffect(follow) { follow.run() }
    return follow
}

/**
 * 滚到内容的最底端。最后一项不在屏上时先定位到它，再往下滚到底：只定位不够，它比一屏还高时会停在它的顶部。
 * 最后一项已在屏上（回答流式输出、贴底跟随时就是这样，每长一行来一次）时直接往下滚：定位会多强制测量一遍整个列表。
 */
suspend fun LazyListState.scrollToEnd() {
    val last = (layoutInfo.totalItemsCount - 1).coerceAtLeast(0)
    if (layoutInfo.visibleItemsInfo.none { it.index == last }) scrollToItem(last)
    scrollBy(ScrollToEndDelta)
}

/** 在绘制前同步把列表滚到底部：最后一项未进入视口时先切到该项，再以大位移触发同步重测并夹紧到底端。 */
internal fun LazyListState.pinToEndSync() {
    val total = layoutInfo.totalItemsCount
    if (total <= 0 || !canScrollForward) return
    val last = total - 1
    if (layoutInfo.visibleItemsInfo.none { it.index == last }) {
        requestScrollToItem(last, 0)
    }
    dispatchRawDelta(ScrollToEndDelta)
}

private fun LazyListState.bottomOverflowSignal(): BottomOverflowSignal? {
    if (isScrollInProgress || !canScrollForward) return null
    val info = layoutInfo
    val lastVisible = info.visibleItemsInfo.lastOrNull()
    return BottomOverflowSignal(
        totalItemsCount = info.totalItemsCount,
        lastVisibleIndex = lastVisible?.index ?: -1,
        lastVisibleEnd = lastVisible?.let { it.offset + it.size } ?: 0,
        viewportEndOffset = info.viewportEndOffset,
        afterContentPadding = info.afterContentPadding,
    )
}

/** 执行程序滚动并吞掉高优先级手势抢占抛出的互斥取消，确保贴底协程不被用户瞬时触摸永久终止；真正的协程取消照常向上抛出。 */
private suspend inline fun runScrollIgnoringPreemption(block: () -> Unit) {
    try {
        block()
    } catch (_: CancellationException) {
        currentCoroutineContext().ensureActive()
    }
}
