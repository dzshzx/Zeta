package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.lazy.LazyListLayoutInfo
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.node.GlobalPositionAwareModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.unit.IntSize
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.transformLatest
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 聊天列表全部视觉信号稳定多久后再进入页面毛玻璃静止冻结态（不随系统动画倍率缩放）。 */
internal const val CHAT_BLUR_FREEZE_SETTLE_MS = 150L

/** 列表末尾等待行的 LazyColumn item key，与 [ConversationList] 保持一致。 */
internal const val CHAT_WAITING_ITEM_KEY = "waiting"

/** 列表可见项的位置与尺寸快照。 */
internal data class VisibleItemGeometry(
    val key: Any,
    val index: Int,
    val offset: Int,
    val size: Int,
)

/** 聊天列表布局快照：可见项几何、视口尺寸与上下留白任一变化都视为布局变动。 */
internal data class ChatLayoutSnapshot(
    val totalItemsCount: Int,
    val viewportStartOffset: Int,
    val viewportEndOffset: Int,
    val viewportWidth: Int,
    val viewportHeight: Int,
    val beforeContentPadding: Int,
    val afterContentPadding: Int,
    val visibleItems: List<VisibleItemGeometry>,
)

/** 聊天页页面毛玻璃静止冻结的完整判定输入。 */
internal data class ChatBlurFreezeSignal(
    val isScrolling: Boolean,
    val overlayOpen: Boolean,
    val loadingHistory: Boolean,
    val revealingMarkdown: Boolean,
    val indicatorInGlassBand: Boolean,
    val layout: ChatLayoutSnapshot,
    val items: List<ChatItem>,
    val shown: List<ChatItem>,
    val busy: Boolean,
    val showEmpty: Boolean,
    val earlier: Int?,
    val earlierState: EarlierState,
    val status: String?,
    val surfaceColor: Color,
    val isDark: Boolean,
    val containerSize: IntSize,
    val bottomBarHeightPx: Int,
    val findQuery: String,
    val findIndex: Int,
    val editingUserId: String?,
    val resumeToken: Int,
) {
    /** 任一活跃交互、遮挡弹层、逐字显现或玻璃区动画存在时禁止进入冻结态。 */
    val blocksFreeze: Boolean
        get() =
            isScrolling ||
                overlayOpen ||
                loadingHistory ||
                revealingMarkdown ||
                indicatorInGlassBand
}

internal fun LazyListLayoutInfo.toChatLayoutSnapshot(): ChatLayoutSnapshot =
    ChatLayoutSnapshot(
        totalItemsCount = totalItemsCount,
        viewportStartOffset = viewportStartOffset,
        viewportEndOffset = viewportEndOffset,
        viewportWidth = viewportSize.width,
        viewportHeight = viewportSize.height,
        beforeContentPadding = beforeContentPadding,
        afterContentPadding = afterContentPadding,
        visibleItems =
            visibleItemsInfo.map { item ->
                VisibleItemGeometry(
                    key = item.key,
                    index = item.index,
                    offset = item.offset,
                    size = item.size,
                )
            },
    )

/**
 * 判断正在跳点的条目是否与顶部或底部毛玻璃遮罩区域相交： LazyColumn 中 offset=0 为顶部留白底边，viewportEndOffset-afterContentPadding
 * 为底部留白顶边。 正常新对话与贴底等待都在安全区内，仅在用户手动把跳点停进玻璃区时保持实时录制以防穿帮。
 */
internal fun isIndicatorItemInGlassBand(
    layout: ChatLayoutSnapshot,
    indicatorKeys: Set<Any>,
): Boolean {
    if (indicatorKeys.isEmpty() || layout.visibleItems.isEmpty()) return false
    val safeBottom = layout.viewportEndOffset - layout.afterContentPadding
    return layout.visibleItems.any { item ->
        item.key in indicatorKeys && (item.offset < 0 || item.offset + item.size > safeBottom)
    }
}

/** 收集正在执行周期动画的条目 key：末尾等待行、尚无文字的流式回答/思考条目、存在运行中步骤的工作组（呼吸标题与等宽秒表），以及加载更早记录时的顶部转圈行。 */
internal fun activeIndicatorKeys(
    shown: List<ChatItem>,
    busy: Boolean,
    earlierState: EarlierState = EarlierState.Idle,
    includeWaitingRow: Boolean = busy,
): Set<Any> = buildSet {
    if (earlierState == EarlierState.Loading) add(EarlierRowKey)
    shown.filterIsInstance<WorkItem>().forEach { item ->
        if (item.steps.any { it.running }) add(item.id)
    }
    if (!busy) return@buildSet
    if (includeWaitingRow) add(CHAT_WAITING_ITEM_KEY)
    blankStreamingKey(shown.lastOrNull())?.let(::add)
}

private fun blankStreamingKey(last: ChatItem?): String? =
    when (last) {
        is AnswerItem -> last.id.takeIf { last.streaming && last.text.isBlank() }
        is ThoughtItem -> last.id.takeIf { last.streaming && last.text.isBlank() }
        else -> null
    }

/**
 * 将视觉信号流转换为毛玻璃冻结状态流：
 * - 任一信号变化或存在阻断条件时立即发出 `false`（解冻）；
 * - 全部信号持续不变满 [settleMs]（不随系统动画倍率缩短）并至少完成一帧绘制 [awaitRenderedFrame] 后，才发出 `true`。
 */
@OptIn(ExperimentalCoroutinesApi::class)
internal fun observeChatBlurFrozen(
    signals: Flow<ChatBlurFreezeSignal>,
    settleMs: Long = CHAT_BLUR_FREEZE_SETTLE_MS,
    awaitRenderedFrame: suspend () -> Unit = { withFrameNanos {} },
): Flow<Boolean> =
    signals
        .distinctUntilChanged()
        .transformLatest { signal ->
            emit(false)
            if (signal.blocksFreeze) return@transformLatest
            delay(settleMs)
            awaitRenderedFrame()
            emit(true)
        }
        .distinctUntilChanged()

/** 供 [rememberChatBlurFrozen] 聚合组合期参数的不可变快照，避免 [LaunchedEffect] 频繁重启。 */
private data class ChatBlurComposeInputs(
    val showEmpty: Boolean,
    val surfaceColor: Color,
    val isDark: Boolean,
    val containerSize: IntSize,
)

/** 前置阻断条件成立时复用的静态信号常量，避免滚动/流式显现期间反复读取 `layoutInfo` 并分配列表与重启协程。 */
private val BlockedChatBlurFreezeSignal =
    ChatBlurFreezeSignal(
        isScrolling = true,
        overlayOpen = false,
        loadingHistory = false,
        revealingMarkdown = false,
        indicatorInGlassBand = false,
        layout =
            ChatLayoutSnapshot(
                totalItemsCount = 0,
                viewportStartOffset = 0,
                viewportEndOffset = 0,
                viewportWidth = 0,
                viewportHeight = 0,
                beforeContentPadding = 0,
                afterContentPadding = 0,
                visibleItems = emptyList(),
            ),
        items = emptyList(),
        shown = emptyList(),
        busy = false,
        showEmpty = false,
        earlier = null,
        earlierState = EarlierState.Idle,
        status = null,
        surfaceColor = Color.Unspecified,
        isDark = false,
        containerSize = IntSize.Zero,
        bottomBarHeightPx = 0,
        findQuery = "",
        findIndex = 0,
        editingUserId = null,
        resumeToken = 0,
    )

/** 计算聊天内容区是否可进入页面毛玻璃静止冻结态；毛玻璃关闭（[backdrop] 为 null）时恒为 false 且不启协程。 */
@Composable
internal fun rememberChatBlurFrozen(
    backdrop: PageLayerBackdrop?,
    conversation: Conversation,
    listState: LazyListState,
    showEmpty: Boolean,
    overlayOpen: Boolean,
    find: ChatFindState,
    actions: MessageActions,
    prompts: PromptsUi,
    pathAttach: PathAttach,
    sink: IntakeSink,
    markdownCache: StreamingMarkdownStateCache,
    bottomBarHeightPx: () -> Int,
    containerSize: IntSize,
): Boolean {
    if (backdrop == null) return false
    val resumeToken = rememberLifecycleResumeToken()
    val revealingMarkdown = rememberRevealingMarkdown(markdownCache)
    val overlayOpenState = rememberUpdatedState(overlayOpen)
    val colors = MiuixTheme.colorScheme
    val composeInputs =
        rememberUpdatedState(
            ChatBlurComposeInputs(
                showEmpty = showEmpty,
                surfaceColor = colors.surface,
                isDark = colors.isDark,
                containerSize = containerSize,
            ),
        )
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    var frozen by remember(backdrop, conversation, listState) { mutableStateOf(false) }
    LaunchedEffect(
        backdrop,
        lifecycle,
        conversation,
        listState,
        find,
        actions,
        prompts,
        pathAttach,
        sink,
        bottomBarHeightPx,
    ) {
        val signals = snapshotFlow {
            val preBlocked =
                listState.isScrollInProgress ||
                    overlayOpenState.value ||
                    hasBodyOverlayOpen(actions, prompts, pathAttach, sink, find.active) ||
                    conversation.loadingHistory ||
                    revealingMarkdown.value
            if (preBlocked) return@snapshotFlow BlockedChatBlurFreezeSignal
            val inputs = composeInputs.value
            val items = conversation.items
            val shown = actions.visible(items)
            val layout = listState.layoutInfo.toChatLayoutSnapshot()
            val activityProminent = conversation.turnActivity?.prominent == true
            // 安全超集：与 ConversationList.showsWaiting 对齐前置排除条件，避免未渲染等待行时误标活跃指示器
            val waitingRowShown =
                conversation.busy && conversation.pending == null && !activityProminent
            val indicatorKeys =
                activeIndicatorKeys(
                    shown = shown,
                    busy = conversation.busy,
                    earlierState = conversation.earlierState,
                    includeWaitingRow = waitingRowShown,
                )
            ChatBlurFreezeSignal(
                isScrolling = false,
                overlayOpen = false,
                loadingHistory = false,
                revealingMarkdown = false,
                indicatorInGlassBand = isIndicatorItemInGlassBand(layout, indicatorKeys),
                layout = layout,
                items = items,
                shown = shown,
                busy = conversation.busy,
                showEmpty = inputs.showEmpty,
                earlier = conversation.earlier,
                earlierState = conversation.earlierState,
                status = conversation.status,
                surfaceColor = inputs.surfaceColor,
                isDark = inputs.isDark,
                containerSize = inputs.containerSize,
                bottomBarHeightPx = bottomBarHeightPx(),
                findQuery = find.query,
                findIndex = find.index,
                editingUserId = actions.editing?.user?.id,
                resumeToken = resumeToken.value,
            )
        }
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            try {
                observeChatBlurFrozen(signals).collect { frozen = it }
            } finally {
                frozen = false
            }
        }
    }
    return frozen
}

private fun hasBodyOverlayOpen(
    actions: MessageActions,
    prompts: PromptsUi,
    pathAttach: PathAttach,
    sink: IntakeSink,
    findActive: Boolean,
): Boolean =
    findActive ||
        actions.flow != MessageActionFlow.Idle ||
        prompts.listOpen ||
        prompts.editing != null ||
        prompts.deleting != null ||
        pathAttach.folder ||
        pathAttach.path ||
        sink.problems.isNotEmpty()

/** 记录宿主从后台/暂停恢复到前台的次数，用于恢复时强制解冻重录。 */
@Composable
private fun rememberLifecycleResumeToken(): State<Int> {
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val token = remember(lifecycle) { mutableIntStateOf(0) }
    DisposableEffect(lifecycle) {
        var paused =
            lifecycle.currentState == Lifecycle.State.STARTED ||
                lifecycle.currentState == Lifecycle.State.CREATED
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_PAUSE,
                Lifecycle.Event.ON_STOP -> paused = true
                Lifecycle.Event.ON_RESUME ->
                    if (paused) {
                        paused = false
                        token.intValue++
                    }
                else -> Unit
            }
        }
        lifecycle.addObserver(observer)
        onDispose { lifecycle.removeObserver(observer) }
    }
    return token
}

/** 观察流式 Markdown 缓存中是否还有未追平的逐字显现动画。 */
@Composable
private fun rememberRevealingMarkdown(
    cache: StreamingMarkdownStateCache,
): State<Boolean> {
    val revealing = remember(cache) { mutableStateOf(false) }
    LaunchedEffect(cache) {
        snapshotFlow { cache.states.values.toList() }
            .collectLatest { states ->
                if (states.isEmpty()) {
                    revealing.value = false
                    return@collectLatest
                }
                combine(states.map { it.revealCoordinator.drained }) { flags ->
                        flags.any { !it }
                    }
                    .collect { revealing.value = it }
            }
    }
    return revealing
}

/**
 * 列表布局或滚动位置发生变化时在绘制前立刻失效静止冻结的离屏录制，避免折叠展开或滚动首帧先画出一帧旧毛玻璃。
 * 空闲态仅发生重绘（如跳点/呼吸）不改布局几何，不触发失效，保持静止冻结省电语义；活跃非冻结态跳过失效调用。
 */
internal fun Modifier.invalidateBackdropOnLayoutChange(
    backdrop: PageLayerBackdrop?,
    listState: LazyListState,
): Modifier = backdrop?.let { this then BackdropLayoutInvalidateElement(it, listState) } ?: this

private data class BackdropLayoutInvalidateElement(
    private val backdrop: PageLayerBackdrop,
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
    private var backdrop: PageLayerBackdrop,
    private var listState: LazyListState,
) : Modifier.Node(), GlobalPositionAwareModifierNode {
    private var hasFingerprint = false
    private var lastFingerprint = 0L

    fun updateTarget(newBackdrop: PageLayerBackdrop, newListState: LazyListState) {
        val targetChanged = backdrop !== newBackdrop || listState !== newListState
        backdrop = newBackdrop
        listState = newListState
        if (targetChanged) {
            hasFingerprint = false
            lastFingerprint = 0L
        }
    }

    override fun onGloballyPositioned(coordinates: LayoutCoordinates) {
        if (!coordinates.isAttached) return
        val current = layoutGeometryFingerprint(listState.layoutInfo)
        val shouldInvalidate = !hasFingerprint || current != lastFingerprint
        hasFingerprint = true
        lastFingerprint = current
        if (shouldInvalidate && backdrop.isFrozen && backdrop.hasRecorded) {
            backdrop.invalidateRecording()
        }
    }

    override fun onDetach() {
        if (backdrop.isFrozen && backdrop.hasRecorded) {
            backdrop.invalidateRecording()
        }
        hasFingerprint = false
        lastFingerprint = 0L
    }
}

/** 零分配计算当前列表可见项与视口留白的几何指纹，仅用于探测静止冻结后首帧布局变化。 */
private fun layoutGeometryFingerprint(info: LazyListLayoutInfo): Long {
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
