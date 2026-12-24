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
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.node.GlobalPositionAwareModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.platform.InspectorInfo
import kotlin.math.abs
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.launch

private const val ScrollToEndDelta = 1_000_000f
internal const val ScrollToEndOffset = 1_000_000

private data class BottomOverflowSignal(
    val totalItemsCount: Int,
    val lastVisibleIndex: Int,
    val lastVisibleEnd: Int,
    val viewportEndOffset: Int,
    val afterContentPadding: Int,
)

/**
 * 贴底跟随：[following] 时内容一长出屏幕就滚到最底端。 用户往上拖就停下；拖完、或者滚动停下时在最底端（而且列表确实滚得动）就恢复。程序跳到别处（接上更早的记录、查找跳转）前调
 * [pause]， 发消息、点「回到底部」时调 [resume]。聊天页、子代理查看页和终端流输出区共用。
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
        active: () -> Boolean = { true },
    ) : this(
        scrollable = listState,
        interactions = listState.interactionSource,
        following = following,
        active = active,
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

    /** 手指按下期间同步阻断布局期 pinToEndSync()，消除异步 DragInteraction.Start 到达前的 1 帧回拽窗口（P1-04）。 */
    @Volatile private var userTouchActive = false

    /** 由 SwipeKeyboard 下拉收键盘触发时置位，防止 IME 缩矮底栏后 watchSettled 误把刚暂停的跟随翻回 true（P1-04）。 */
    private var suppressAutoResumeUntilScroll = false

    /** 呼出键盘期间放行布局期同步贴底：覆盖底端上拉手指尚未离屏/惯性未停期间的逐帧顶高， 并在下一次手指按下、上滑意图或显式 [pause] 时立即解除，绝不与用户主动回看历史对抗。 */
    private var keyboardOpenPinning = false

    /** 屏蔽当前底端上拉手势滞后到达的异步 [DragInteraction.Start]，避免把刚触发的键盘顶高跟底打回 false。 */
    private var ignorePendingDragStart = false

    internal fun onPointerDown() {
        userTouchActive = true
        keyboardOpenPinning = false
        ignorePendingDragStart = false
    }

    internal fun onPointerUp() {
        userTouchActive = false
        if (!scrollable.isScrollInProgress) {
            ignorePendingDragStart = false
        }
    }

    internal fun onUserScrollUpIntent() {
        pause()
    }

    /** 下拉收起键盘后抑制紧随其后的贴底自动重粘，直到下次用户主动滚动或显式 [resume]。 */
    fun suppressNextAutoResume() {
        suppressAutoResumeUntilScroll = true
        pause()
    }

    /** 在列表底端呼出键盘（底端上拉或点按输入框）时恢复并锁定键盘升起期的逐帧贴底。 */
    fun resumeForKeyboardOpen() {
        suppressAutoResumeUntilScroll = false
        resumeAfterSelection = false
        keyboardOpenPinning = true
        ignorePendingDragStart = userTouchActive || scrollable.isScrollInProgress
        following = true
    }

    private var pinning = false

    internal fun shouldPinNow(): Boolean = following && active() && !userTouchActive

    /**
     * 必须在布局完成后（如 `onGloballyPositioned`，位于 `measureAndLayout` 之外且早于首帧绘制）调用，确保 `dispatchRawDelta`
     * 触发的 `forceRemeasure` 当场消费 `scrollToBeConsumed` 不留脏值。
     */
    internal fun pinIfFollowing(listState: LazyListState) {
        if (pinning || !following || !active() || !listState.canScrollForward) return
        if (!keyboardOpenPinning && (userTouchActive || listState.isScrollInProgress)) {
            return
        }
        pinning = true
        try {
            listState.pinToEndSync()
        } finally {
            pinning = false
        }
    }

    private var selecting = false
    private var resumeAfterSelection = false

    fun onSelectionChange(active: Boolean) {
        if (selecting == active) return
        selecting = active
        if (active) {
            resumeAfterSelection = following
            following = false
        } else if (
            resumeAfterSelection && !scrollable.isScrollInProgress && !scrollable.canScrollForward
        ) {
            resumeIfAllowed()
        }
    }

    /** 停在最底端时恢复跟随；正在选字或处于收键盘抑制态时不动。调用方不许自动恢复时不动。 */
    private fun resumeIfAllowed() {
        if (suppressAutoResumeUntilScroll || !canAutoResume()) return
        if (selecting) resumeAfterSelection = true else following = true
    }

    fun pause() {
        keyboardOpenPinning = false
        ignorePendingDragStart = false
        resumeAfterSelection = false
        following = false
    }

    fun resume() {
        suppressAutoResumeUntilScroll = false
        keyboardOpenPinning = false
        ignorePendingDragStart = false
        following = true
    }

    suspend fun run() = coroutineScope {
        launch { watchDrags() }
        launch { watchSettled() }
        scrollWhileFollowing()
    }

    private suspend fun watchDrags() {
        interactions.interactions.collect { interaction ->
            when (interaction) {
                is DragInteraction.Start -> {
                    suppressAutoResumeUntilScroll = false
                    if (ignorePendingDragStart) {
                        ignorePendingDragStart = false
                    } else {
                        pause()
                    }
                }
                is DragInteraction.Stop,
                is DragInteraction.Cancel -> {
                    ignorePendingDragStart = false
                    if (!scrollable.canScrollForward) resumeIfAllowed()
                }
            }
        }
    }

    private suspend fun watchSettled() {
        snapshotFlow {
            !scrollable.isScrollInProgress &&
                !scrollable.canScrollForward &&
                scrollable.canScrollBackward
        }
            .collect { settledAtEnd ->
                if (settledAtEnd) resumeIfAllowed()
            }
    }

    private suspend fun scrollWhileFollowing() {
        snapshotFlow { following && active() }.collectLatest { on -> if (on) followToEnd() }
    }
}

fun Modifier.followBottom(follow: FollowBottom, listState: LazyListState): Modifier =
    this.pointerInput(follow) {
            try {
                awaitPointerEventScope {
                    val slop = viewConfiguration.touchSlop
                    var wasPressed = false
                    var downwardX = 0f
                    var downwardY = 0f
                    var gesturePaused = false
                    while (true) {
                        val event = awaitPointerEvent(PointerEventPass.Initial)
                        val pressed = event.changes.any { it.pressed }
                        if (pressed) {
                            if (!wasPressed) {
                                wasPressed = true
                                follow.onPointerDown()
                            }
                            val primary = event.changes.firstOrNull { it.pressed }
                            if (primary != null) {
                                if (gesturePaused && follow.following) {
                                    // 同一手势内若被半空反推键盘恢复跟底，复位锁存以便继续下拉能重新暂停跟随。
                                    gesturePaused = false
                                    downwardX = 0f
                                    downwardY = 0f
                                }
                                val delta = primary.position - primary.previousPosition
                                val nextY = (downwardY + delta.y).coerceAtLeast(0f)
                                if (nextY == 0f) {
                                    downwardX = 0f
                                    gesturePaused = false
                                } else {
                                    downwardX += delta.x
                                }
                                downwardY = nextY
                                if (
                                    !gesturePaused &&
                                        downwardY > slop &&
                                        downwardY >= abs(downwardX)
                                ) {
                                    gesturePaused = true
                                    follow.onUserScrollUpIntent()
                                }
                            }
                        } else if (wasPressed) {
                            wasPressed = false
                            downwardX = 0f
                            downwardY = 0f
                            gesturePaused = false
                            follow.onPointerUp()
                        }
                    }
                }
            } finally {
                follow.onPointerUp()
            }
        }
        .then(FollowBottomPinElement(follow, listState))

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
    override fun onGloballyPositioned(coordinates: LayoutCoordinates) {
        if (!coordinates.isAttached) return
        follow.pinIfFollowing(listState)
    }
}

/**
 * 挂在 [listState] 上的贴底跟随；[following] 是一开始跟不跟，[canAutoResume] 为假时不因停在底端自动恢复，[active] 为真时才随内容长高自动滚底。
 */
@Composable
fun rememberFollowBottom(
    listState: LazyListState,
    following: Boolean = true,
    canAutoResume: () -> Boolean = { true },
    active: Boolean = true,
): FollowBottom {
    val activeState = rememberUpdatedState(active)
    val latestCanAutoResume by rememberUpdatedState(canAutoResume)
    val follow =
        remember(listState) {
            FollowBottom(
                listState = listState,
                following = following,
                canAutoResume = { latestCanAutoResume() },
                active = { activeState.value },
            )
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
    val total = layoutInfo.totalItemsCount
    if (total <= 0) return
    val last = total - 1
    if (layoutInfo.visibleItemsInfo.none { it.index == last }) {
        scrollToItem(last, ScrollToEndOffset)
    }
    if (canScrollForward) scrollBy(ScrollToEndDelta)
}

internal fun LazyListState.pinToEndSync() {
    val total = layoutInfo.totalItemsCount
    if (total <= 0 || !canScrollForward) return
    val last = total - 1
    if (layoutInfo.visibleItemsInfo.none { it.index == last }) {
        // 直接锚到末项底端而非 offset = 0，避免超出一屏高的末项先闪到顶部再拽回底部。
        requestScrollToItem(last, ScrollToEndOffset)
        return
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

private suspend inline fun runScrollIgnoringPreemption(block: () -> Unit) {
    try {
        block()
    } catch (_: CancellationException) {
        currentCoroutineContext().ensureActive()
    }
}
