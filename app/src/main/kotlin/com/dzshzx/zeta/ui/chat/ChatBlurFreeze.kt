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
import androidx.compose.ui.graphics.Color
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
import com.dzshzx.zeta.ui.components.miuix.PAGE_BLUR_FREEZE_SETTLE_MS
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.observeBlurFrozen
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal const val CHAT_BLUR_FREEZE_SETTLE_MS = PAGE_BLUR_FREEZE_SETTLE_MS

internal const val CHAT_WAITING_ITEM_KEY = "waiting"

internal data class VisibleItemGeometry(
    val key: Any,
    val index: Int,
    val offset: Int,
    val size: Int,
)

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

/** 只有伸入顶栏或底栏下方的可见行会影响玻璃取样。行号要扣掉可选的历史加载行。 */
internal fun isIndicatorItemInGlassBand(
    layout: ChatLayoutSnapshot,
    shown: List<ChatItem>,
    busy: Boolean,
    hasEarlier: Boolean = false,
    earlierState: EarlierState = EarlierState.Idle,
    includeWaitingRow: Boolean = busy,
): Boolean {
    val safeBottom = layout.viewportEndOffset - layout.afterContentPadding
    val leading = if (hasEarlier) 1 else 0
    return layout.visibleItems.any { row ->
        if (row.offset >= 0 && row.offset + row.size <= safeBottom) return@any false
        when (row.key) {
            EarlierRowKey -> earlierState == EarlierState.Loading
            CHAT_WAITING_ITEM_KEY -> busy && includeWaitingRow
            else -> {
                val index = row.index - leading
                val item = shown.getOrNull(index)
                when {
                    // 数据刚换过、布局还没追上时先别冻结。
                    item == null || item.id != row.key -> true
                    item is WorkItem -> item.running
                    else -> busy && index == shown.lastIndex && blankStreamingKey(item) != null
                }
            }
        }
    }
}

private fun blankStreamingKey(last: ChatItem?): String? =
    when (last) {
        is AnswerItem -> last.id.takeIf { last.streaming && last.text.isBlank() }
        is ThoughtItem -> last.id.takeIf { last.streaming && last.text.isBlank() }
        else -> null
    }

@OptIn(ExperimentalCoroutinesApi::class)
internal fun observeChatBlurFrozen(
    signals: Flow<ChatBlurFreezeSignal>,
    settleMs: Long = CHAT_BLUR_FREEZE_SETTLE_MS,
    awaitRenderedFrame: suspend () -> Unit = { withFrameNanos {} },
): Flow<Boolean> =
    observeBlurFrozen(
        signals = signals,
        blocksFreeze = { it.blocksFreeze },
        settleMs = settleMs,
        awaitRenderedFrame = awaitRenderedFrame,
    )

private data class ChatBlurComposeInputs(
    val showEmpty: Boolean,
    val surfaceColor: Color,
    val isDark: Boolean,
    val containerSize: IntSize,
)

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
    expandedThinking: ExpandedThinkingTracker? = null,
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
        expandedThinking,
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
            val items =
                if (expandedThinking?.hasAnyExpanded == true) conversation.items
                else conversation.listItems
            val shown = actions.visible(items)
            val layout = listState.layoutInfo.toChatLayoutSnapshot()
            val activityProminent = conversation.turnActivity?.prominent == true
            val waitingRowShown =
                conversation.busy &&
                    conversation.pending?.asyncQuestion != false &&
                    !activityProminent
            ChatBlurFreezeSignal(
                isScrolling = false,
                overlayOpen = false,
                loadingHistory = false,
                revealingMarkdown = false,
                indicatorInGlassBand =
                    isIndicatorItemInGlassBand(
                        layout = layout,
                        shown = shown,
                        busy = conversation.busy,
                        hasEarlier = conversation.earlier != null,
                        earlierState = conversation.earlierState,
                        includeWaitingRow = waitingRowShown,
                    ),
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
