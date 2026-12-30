package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.rememberScrollableState
import androidx.compose.foundation.gestures.scrollable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListLayoutInfo
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.DisableTextSelection
import com.dzshzx.zeta.ui.components.LocalIndicatorsActive
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.StableList
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.TypingRow
import com.dzshzx.zeta.ui.components.rememberNow
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.markdown.MarkdownDocument
import com.dzshzx.zeta.ui.markdown.MarkdownInlineStyle
import com.dzshzx.zeta.ui.markdown.MarkdownStyle
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.ProvideMarkdownLinks
import com.dzshzx.zeta.ui.markdown.RevealCoordinator
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownDriver
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import com.dzshzx.zeta.ui.markdown.VirtualizedMarkdownBlocks
import com.dzshzx.zeta.ui.markdown.buildVirtualizedMarkdown
import com.dzshzx.zeta.ui.markdown.markdownItems
import com.dzshzx.zeta.ui.markdown.parseStaticDocument
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import com.dzshzx.zeta.ui.markdown.staticMarkdownDocumentCache
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext

private const val IdleHintSeconds = 15
private const val WaitingRowKey = "chat_waiting"
internal const val TurnTopSpacerKey = "chat_turn_top_spacer"
private const val MainChatUserCollapsedLines = 12
internal const val VIRTUALIZE_CHAT_MIN_BLOCKS = 4
private val AlwaysFalse: () -> Boolean = { false }

@Stable
internal class ChatRows(
    val conversation: Conversation,
    val turns: TurnIndexHolder,
    val actions: MessageActions,
    val find: ChatFindState,
    val prompts: PromptsUi,
    val markdownCache: StreamingMarkdownStateCache,
    val openSubagent: (String) -> Unit,
    val openUsage: () -> Unit,
    val openCompaction: (NoticeItem) -> Unit = {},
    val bottomBarHeightPx: () -> Int = { 0 },
)

/**
 * 块级虚拟化后的主聊天列表索引映射：在 `KeepReadingPosition`（分页接续保位）与 `ChatFindDriver`（查找跳转） 之间精确映射 `(itemId,
 * blockOffset)` / `LazyColumn` 条目键 ↔ 真实 `LazyColumn` 下标。
 */
@Immutable
internal data class FlattenedChatIndex(
    val totalItems: Int,
    private val keyToIndex: Map<Any, Int>,
    private val itemFirstIndex: Map<String, Int>,
    private val itemBlockOffsets: Map<String, List<Pair<Int, Int>>>,
) {
    fun indexOfKey(key: Any): Int = keyToIndex[key] ?: -1

    fun indexOfItem(itemId: String): Int = itemFirstIndex[itemId] ?: -1

    /** 将查找命中的 `(itemId, blockOffset)` 定位到包含该块偏移的精确 `LazyColumn` 条目下标。 */
    fun indexOfMatch(itemId: String, blockOffset: Int): Int {
        val entries = itemBlockOffsets[itemId]
        if (entries.isNullOrEmpty()) return indexOfItem(itemId)
        var lo = 0
        var hi = entries.lastIndex
        var best = entries[0].second
        while (lo <= hi) {
            val mid = (lo + hi) ushr 1
            val (start, lazyIdx) = entries[mid]
            if (start <= blockOffset) {
                best = lazyIdx
                lo = mid + 1
            } else {
                hi = mid - 1
            }
        }
        return best
    }
}

/** 在 `ConversationMessagesLayer` 与 `ConversationList` 之间同帧传递最新 [FlattenedChatIndex]，不触发额外重组。 */
@Stable
internal class FlattenedChatIndexHolder {
    var current: FlattenedChatIndex? = null

    fun indexOfKey(key: Any, shown: List<ChatItem>, leading: Int): Int =
        current?.indexOfKey(key) ?: listIndexOf(shown, key, leading)

    fun indexOfMatch(match: FindMatch, shown: List<ChatItem>, leading: Int): Int =
        current?.indexOfMatch(match.itemId, match.block)
            ?: listIndexOf(shown, match.itemId, leading)
}

@Immutable
internal data class FlattenedChatPlan(
    val virtualizedById: Map<String, VirtualizedMarkdownBlocks>,
    val activeVirtualizedById: Map<String, VirtualizedMarkdownBlocks> = emptyMap(),
    val index: FlattenedChatIndex,
) {
    fun virtualizedFor(id: String): VirtualizedMarkdownBlocks? =
        activeVirtualizedById[id] ?: virtualizedById[id]

    fun isVirtualized(id: Any): Boolean =
        id is String && (id in activeVirtualizedById || id in virtualizedById)

    fun totalVirtualizedBlocks(): Int {
        var count = 0
        for ((id, blocks) in virtualizedById) {
            if (id !in activeVirtualizedById) count += blocks.entries.size
        }
        for (blocks in activeVirtualizedById.values) {
            count += blocks.entries.size
        }
        return count
    }
}

private class ActiveVirtualizedHolder(
    var value: Map<String, VirtualizedMarkdownBlocks> = emptyMap(),
)

internal class ParsedStaticDoc(
    val text: String,
    val inlineStyle: MarkdownInlineStyle,
    val document: MarkdownDocument,
)

internal fun isParsedStaticDocFresh(
    cached: ParsedStaticDoc?,
    text: String,
    inlineStyle: MarkdownInlineStyle,
): Boolean = cached != null && cached.text == text && cached.inlineStyle == inlineStyle

internal fun resolveStaticMarkdownDocument(
    text: String,
    inlineStyle: MarkdownInlineStyle,
    globalCached: MarkdownDocument?,
    localCached: ParsedStaticDoc?,
): MarkdownDocument? = globalCached ?: localCached?.takeIf { it.text == text }?.document

private class VirtualizedCacheEntry(
    val document: MarkdownDocument,
    val style: MarkdownStyle,
    val reveal: RevealCoordinator?,
    val blocks: VirtualizedMarkdownBlocks?,
)

/** 纯计算主聊天列表的块级虚拟化展开计划与索引映射，供 `ConversationList` 与单元测试共用。 */
internal fun buildFlattenedChatPlan(
    shown: List<ChatItem>,
    leading: Int,
    virtualizedById: Map<String, VirtualizedMarkdownBlocks>,
    activeVirtualizedById: Map<String, VirtualizedMarkdownBlocks> = emptyMap(),
): FlattenedChatPlan {
    val keyToIndex = HashMap<Any, Int>(shown.size * 2)
    val itemFirstIndex = HashMap<String, Int>(shown.size)
    val itemBlockOffsets = HashMap<String, List<Pair<Int, Int>>>()
    var cursor = leading
    for (item in shown) {
        val blocks = activeVirtualizedById[item.id] ?: virtualizedById[item.id]
        if (blocks != null && (item is AnswerItem || item is ThoughtItem)) {
            itemFirstIndex[item.id] = cursor
            keyToIndex[item.id] = cursor
            val ranges = ArrayList<Pair<Int, Int>>(blocks.entries.size)
            for (entry in blocks.entries) {
                val entryKey = "${item.id}:b:${entry.key}"
                keyToIndex[entryKey] = cursor
                ranges += entry.startOffset to cursor
                cursor++
            }
            itemBlockOffsets[item.id] = ranges
            keyToIndex["${item.id}:footer"] = cursor
            cursor++
        } else {
            itemFirstIndex[item.id] = cursor
            keyToIndex[item.id] = cursor
            cursor++
        }
    }
    return FlattenedChatPlan(
        virtualizedById = virtualizedById,
        activeVirtualizedById = activeVirtualizedById,
        index = FlattenedChatIndex(cursor, keyToIndex, itemFirstIndex, itemBlockOffsets),
    )
}

internal fun listIndexOf(shown: List<ChatItem>, key: Any, leading: Int): Int =
    shown.indexOfFirst { it.id == key }.let { if (it < 0) -1 else it + leading }

@Composable
internal fun LoadEarlierWhileFinding(
    find: ChatFindState,
    conversation: Conversation,
    onLoadEarlier: () -> Unit = {},
) {
    val latestOnLoadEarlier by rememberUpdatedState(onLoadEarlier)
    LaunchedEffect(find, find.active, conversation) {
        if (!find.active) return@LaunchedEffect
        snapshotFlow {
            conversation.earlier.takeIf {
                conversation.earlierState == EarlierState.Idle && !conversation.loadingHistory
            }
        }
            .collect {
                if (it != null) {
                    // 修复 P1-04：加载更早历史前同步暂停贴底跟随，避免与 KeepReadingPosition 同帧拉扯。
                    latestOnLoadEarlier()
                    conversation.loadEarlier(rest = true)
                }
            }
    }
}

@Composable
internal fun ChatContent(
    conversation: Conversation,
    shown: StableList<ChatItem>,
    listState: LazyListState,
    padding: PaddingValues,
    bottomBarHeightPx: () -> Int,
    earlierPaging: NestedScrollConnection,
    follow: FollowBottom,
    rows: ChatRows,
    indexHolder: FlattenedChatIndexHolder? = null,
    turnTopAnchorUserId: String? = null,
) {
    if (whileStarted { conversation.loadingHistory }) {
        val loadingPadding = rememberBottomBarPadding(base = padding, bottomPx = bottomBarHeightPx)
        LoadingPlaceholder(
            Modifier.scrollable(
                    state = rememberScrollableState { 0f },
                    orientation = Orientation.Vertical,
                )
                .padding(loadingPadding),
            fill = true,
        )
    } else {
        val listPadding =
            rememberBottomBarPadding(
                base = padding,
                topExtra = 4.dp,
                bottomExtra = 16.dp,
                bottomPx = bottomBarHeightPx,
            )
        ConversationList(
            conversation = conversation,
            items = shown,
            shown = shown,
            listState = listState,
            contentPadding = listPadding,
            earlierPaging = earlierPaging,
            follow = follow,
            rows = rows,
            indexHolder = indexHolder,
            turnTopAnchorUserId = turnTopAnchorUserId,
        )
    }
}

internal inline fun collectPendingStaticVirtualize(
    shown: List<ChatItem>,
    activeStreamingIds: Set<String>,
    isAlreadyCached: (id: String, text: String) -> Boolean,
): List<Pair<String, String>> {
    val out = ArrayList<Pair<String, String>>()
    for (i in shown.lastIndex downTo 0) {
        val item = shown[i]
        if (item.id in activeStreamingIds) continue
        val text =
            when (item) {
                is AnswerItem -> item.displayText.takeIf { !item.streaming }
                is ThoughtItem -> item.displayText.takeIf { !item.streaming }
                else -> null
            } ?: continue
        if (!looksLikeMultiBlockMarkdown(text)) continue
        if (isAlreadyCached(item.id, text)) continue
        out += item.id to text
    }
    return out
}

internal fun shouldReanchorTailBeforeLayout(
    initialAnchored: Boolean,
    tailCount: Int,
    sameHeadItem: Boolean,
    prevParsedStaticVersion: Int,
    parsedStaticVersion: Int,
    prevVirtualizedBlocks: Int,
    virtualizedBlocks: Int,
    followFollowing: Boolean,
    shouldPinNow: Boolean,
    isInitialAtZero: Boolean,
    isScrollInProgress: Boolean,
    findActive: Boolean,
    earlierLoading: Boolean,
    hasSelection: Boolean,
    hasTurnTopAnchor: Boolean,
): Boolean {
    if (tailCount <= 0 || findActive || hasTurnTopAnchor) return false
    if (!initialAnchored) {
        return followFollowing && isInitialAtZero
    }
    return sameHeadItem &&
        parsedStaticVersion > prevParsedStaticVersion &&
        virtualizedBlocks > prevVirtualizedBlocks &&
        shouldPinNow &&
        !isScrollInProgress &&
        !earlierLoading &&
        !hasSelection
}

private class BottomAnchorTracker {
    var initialAnchored: Boolean = false
    var lastFirstItemId: String? = null
    var lastParsedStaticVersion: Int = 0
    var lastVirtualizedBlocks: Int = 0
    var lastStaticVirtualizedIds: Set<String> = emptySet()
    var lastActiveVirtualizedIds: Set<String> = emptySet()
}

internal fun looksLikeMultiBlockMarkdown(text: String): Boolean {
    if (text.length < 120) return false
    var blocks = 0
    val threshold = VIRTUALIZE_CHAT_MIN_BLOCKS - 1
    var i = 0
    val n = text.length
    var lineStart = true
    var prevBlank = false
    while (i < n) {
        if (lineStart) {
            var p = i
            while (p < n && (text[p] == ' ' || text[p] == '\t')) p++
            if (p >= n || text[p] == '\n') {
                if (!prevBlank && i > 0) {
                    blocks++
                    if (blocks >= threshold) return true
                }
                prevBlank = true
                if (p < n) i = p + 1 else break
                lineStart = true
                continue
            }
            prevBlank = false
            val first = text[p]
            val isStructure =
                when (first) {
                    '-',
                    '*',
                    '+' -> p + 1 < n && text[p + 1] == ' '
                    '#' -> {
                        var h = p
                        while (h < n && text[h] == '#') h++
                        h - p in 1..6 && h < n && text[h] == ' '
                    }
                    '`' -> p + 2 < n && text[p + 1] == '`' && text[p + 2] == '`'
                    in '0'..'9' -> {
                        var d = p
                        while (d < n && text[d] in '0'..'9') d++
                        d > p && d + 1 < n && text[d] == '.' && text[d + 1] == ' '
                    }
                    else -> false
                }
            if (isStructure) {
                blocks++
                if (blocks >= threshold) return true
            }
            lineStart = false
            i = p
        }
        if (text[i] == '\n') {
            lineStart = true
        }
        i++
    }
    return false
}

@Composable
private fun ConversationList(
    conversation: Conversation,
    items: StableList<ChatItem>,
    shown: StableList<ChatItem>,
    listState: LazyListState,
    contentPadding: PaddingValues,
    earlierPaging: NestedScrollConnection,
    follow: FollowBottom,
    rows: ChatRows,
    indexHolder: FlattenedChatIndexHolder?,
    turnTopAnchorUserId: String? = null,
) {
    val idleReached = rememberIdleReached(conversation)
    val activityProminentState =
        remember(conversation) { derivedStateOf { conversation.turnActivity?.prominent == true } }
    val waitingTextState =
        remember(conversation) {
            derivedStateOf {
                conversation.turnActivity?.takeIf { it.kind == "waiting" }?.text?.ifEmpty { null }
            }
        }
    val activityProminent = whileStarted { activityProminentState.value }
    val waitingText = whileStarted { waitingTextState.value }
    val status = whileStarted { conversation.status }
    val hasWaitingHint = status != null || idleReached || waitingText != null
    val waiting = whileStarted {
        showsWaiting(conversation, items.lastOrNull(), hasWaitingHint, activityProminent)
    }
    val earlier = whileStarted { conversation.earlier }
    val earlierState = whileStarted { conversation.earlierState }
    val answerStyle = rememberMarkdownStyle(MarkdownTone.Answer)
    val revealCompleted = remember(conversation) { mutableStateMapOf<String, Boolean>() }
    val parsedStaticDocs = remember(conversation) { mutableMapOf<String, ParsedStaticDoc>() }
    var parsedStaticVersion by remember(conversation) { mutableIntStateOf(0) }
    val virtualizedCache = remember(conversation) { HashMap<String, VirtualizedCacheEntry>() }
    var hasListSelection by remember(conversation) { mutableStateOf(false) }

    // 挂载正在流式输出或逐字显现收尾中的消息驱动于 LazyColumn 外侧，保证块滚出视口时不卸载流式状态。
    val cacheStates = rows.markdownCache.states
    val streamingItems =
        remember(shown, cacheStates.size) {
            shown.mapIndexedNotNull { index, item ->
                val activeStreaming =
                    when (item) {
                        is AnswerItem -> item.streaming || cacheStates.containsKey(item.id)
                        is ThoughtItem -> item.streaming || cacheStates.containsKey(item.id)
                        else -> false
                    }
                if (activeStreaming) index to item else null
            }
        }
    val activeStreamingIds by
        remember(streamingItems, hasListSelection, revealCompleted) {
            derivedStateOf {
                if (streamingItems.isEmpty()) {
                    emptySet()
                } else {
                    val out = HashSet<String>(streamingItems.size)
                    for ((_, item) in streamingItems) {
                        val id = item.id
                        val streaming =
                            when (item) {
                                is AnswerItem -> item.streaming
                                is ThoughtItem -> item.streaming
                                else -> false
                            }
                        if (streaming || revealCompleted[id] != true || hasListSelection) {
                            out += id
                        }
                    }
                    if (out.isEmpty()) emptySet() else out
                }
            }
        }
    for ((index, item) in streamingItems) {
        val id = item.id
        if (id !in activeStreamingIds) continue
        val streaming =
            when (item) {
                is AnswerItem -> item.streaming
                is ThoughtItem -> item.streaming
                else -> false
            }
        val state = rows.markdownCache.getOrCreate(id)
        key(id) {
            val displayText =
                when (item) {
                    is AnswerItem -> item.displayText
                    is ThoughtItem -> item.displayText
                    else -> ""
                }
            val contentProvider: () -> String =
                when {
                    item is AnswerItem && item.streaming -> {
                        { conversation.liveRow(index, item).displayText }
                    }
                    item is ThoughtItem && item.streaming -> {
                        { conversation.liveRow(index, item).displayText }
                    }
                    else -> {
                        { displayText }
                    }
                }
            StreamingMarkdownDriver(
                state = state,
                contentProvider = contentProvider,
                isStreaming = streaming,
                tone = MarkdownTone.Answer,
                onRevealCompleteChange = { complete -> revealCompleted[id] = complete },
            )
        }
    }

    // 异步解析静态多块回答（仅对疑似 >= 4 块且未命中静态缓存的条目后台解析），不阻塞首帧组合。
    // 从列表尾部（首屏可见底端）倒序排向头部，首批优先提交末尾 2 条使首屏一帧定型，其余离屏条目按 ~24ms/6 条合并提交，
    // 消除逐条 parsedStaticVersion++ 引发的重复重排与无障碍语义树全量扫描。
    val pendingStaticVirtualize =
        remember(shown, answerStyle.inline, activeStreamingIds) {
            collectPendingStaticVirtualize(shown, activeStreamingIds) { id, text ->
                staticMarkdownDocumentCache.get(text, answerStyle.inline) != null ||
                    isParsedStaticDocFresh(parsedStaticDocs[id], text, answerStyle.inline)
            }
        }
    if (pendingStaticVirtualize.isNotEmpty()) {
        LaunchedEffect(pendingStaticVirtualize, answerStyle.inline) {
            var pendingPublish = 0
            var batchStartNs = System.nanoTime()
            val firstTailFlushIndex = minOf(1, pendingStaticVirtualize.lastIndex)
            try {
                for ((index, entry) in pendingStaticVirtualize.withIndex()) {
                    val (id, text) = entry
                    val isThemeRefresh = parsedStaticDocs[id]?.text == text
                    val doc =
                        staticMarkdownDocumentCache.get(text, answerStyle.inline)
                            ?: withContext(Dispatchers.Default) {
                                parseStaticDocument(text, answerStyle.inline)
                            }
                    parsedStaticDocs[id] = ParsedStaticDoc(text, answerStyle.inline, doc)
                    pendingPublish++
                    val isLast = index == pendingStaticVirtualize.lastIndex
                    val elapsedMs = (System.nanoTime() - batchStartNs) / 1_000_000L
                    if (
                        isLast ||
                            index == firstTailFlushIndex ||
                            pendingPublish >= 6 ||
                            elapsedMs >= 24L
                    ) {
                        // 首批尾 2 条与主题配色刷新立即生效；后续离屏新条目避开甩滑窗口再提交。
                        if (!isThemeRefresh && index > firstTailFlushIndex) {
                            snapshotFlow { listState.isScrollInProgress }.first { !it }
                        }
                        parsedStaticVersion++
                        pendingPublish = 0
                        batchStartNs = System.nanoTime()
                    }
                }
            } finally {
                if (pendingPublish > 0) {
                    parsedStaticVersion++
                }
            }
        }
    }

    // 静态历史消息虚拟化映射与流式帧解耦：仅随消息列表、样式、活跃流式集合或异步解析版本号变化重算。
    // 切换深浅色时 answerStyle.inline 变化但文本与块结构不变，继续沿用同文本旧文档兜底直到新配色解析完成，
    // 避免列表项瞬间坍缩引起滚动位置跳动。
    val staticVirtualizedById =
        remember(shown, answerStyle, activeStreamingIds, parsedStaticVersion) {
            val result = HashMap<String, VirtualizedMarkdownBlocks>()
            val liveMessageIds = HashSet<String>(shown.size)
            for (item in shown) {
                if (item !is AnswerItem && item !is ThoughtItem) continue
                val id = item.id
                liveMessageIds += id
                if (id in activeStreamingIds) continue
                val text =
                    if (item is AnswerItem) item.displayText else (item as ThoughtItem).displayText
                val doc =
                    resolveStaticMarkdownDocument(
                        text = text,
                        inlineStyle = answerStyle.inline,
                        globalCached = staticMarkdownDocumentCache.get(text, answerStyle.inline),
                        localCached = parsedStaticDocs[id],
                    ) ?: continue
                val cached = virtualizedCache[id]
                val blocks =
                    if (
                        cached != null &&
                            cached.document === doc &&
                            cached.style == answerStyle &&
                            cached.reveal == null
                    ) {
                        cached.blocks
                    } else {
                        buildVirtualizedMarkdown(
                                document = doc,
                                style = answerStyle,
                                reveal = null,
                                minBlocks = VIRTUALIZE_CHAT_MIN_BLOCKS,
                            )
                            .also {
                                virtualizedCache[id] =
                                    VirtualizedCacheEntry(doc, answerStyle, null, it)
                            }
                    }
                if (blocks != null) result[id] = blocks
            }
            if (virtualizedCache.size > liveMessageIds.size) {
                virtualizedCache.keys.retainAll(liveMessageIds)
            }
            if (parsedStaticDocs.size > liveMessageIds.size) {
                parsedStaticDocs.keys.retainAll(liveMessageIds)
            }
            result
        }

    // 流式帧仅单独维护 0–1 个活跃条目，避免每次重组拷贝整张历史 HashMap；
    // 离屏滚动中暂缓读取新 snapshot，滚动停下或重新贴底时立即合入最新 snapshot。
    val deferActiveSnapshots by
        remember(follow, listState) {
            derivedStateOf { !follow.following && listState.isScrollInProgress }
        }
    val activeVirtualizedHolder = remember(conversation) { ActiveVirtualizedHolder() }
    val activeStreamingVirtualized: Map<String, VirtualizedMarkdownBlocks> =
        if (activeStreamingIds.isEmpty()) {
            activeVirtualizedHolder.value = emptyMap()
            emptyMap()
        } else if (deferActiveSnapshots) {
            val prev = activeVirtualizedHolder.value
            if (prev.keys.all { it in activeStreamingIds }) {
                prev
            } else {
                prev
                    .filterKeys { it in activeStreamingIds }
                    .also {
                        activeVirtualizedHolder.value = it
                    }
            }
        } else {
            val next = HashMap<String, VirtualizedMarkdownBlocks>(activeStreamingIds.size)
            for (id in activeStreamingIds) {
                val state = rows.markdownCache.states[id] ?: continue
                val snapshot = state.snapshot ?: continue
                val doc = snapshot.document
                val reveal = state.revealCoordinator
                val cached = virtualizedCache[id]
                val blocks =
                    if (
                        cached != null &&
                            cached.document === doc &&
                            cached.style == answerStyle &&
                            cached.reveal === reveal
                    ) {
                        cached.blocks
                    } else {
                        buildVirtualizedMarkdown(
                                document = doc,
                                style = answerStyle,
                                reveal = reveal,
                                minBlocks = VIRTUALIZE_CHAT_MIN_BLOCKS,
                            )
                            .also {
                                virtualizedCache[id] =
                                    VirtualizedCacheEntry(doc, answerStyle, reveal, it)
                            }
                    }
                if (blocks != null) next[id] = blocks
            }
            val prev = activeVirtualizedHolder.value
            val same = next.size == prev.size && next.all { (id, blocks) -> prev[id] === blocks }
            if (same) {
                prev
            } else {
                (if (next.isEmpty()) emptyMap() else next).also {
                    activeVirtualizedHolder.value = it
                }
            }
        }
    val leading = if (earlier != null) 1 else 0
    val plan =
        remember(shown, leading, staticVirtualizedById, activeStreamingVirtualized) {
            buildFlattenedChatPlan(
                shown = shown,
                leading = leading,
                virtualizedById = staticVirtualizedById,
                activeVirtualizedById = activeStreamingVirtualized,
            )
        }
    val totalVirtualizedBlocks = remember(plan) { plan.totalVirtualizedBlocks() }
    indexHolder?.current = plan.index
    val anchorTracker = remember(conversation, listState) { BottomAnchorTracker() }
    val tailCount = plan.index.totalItems + (if (waiting) 1 else 0)
    // 历史会话首次挂载及静态 Markdown 块级裂变扩展时，在排版前同步锚到最新末项底端，
    // 避免末条消息从 answerId 裂变为 answerId:b:* 后丢失锚点先露一帧对话中段再被拽回底部；
    // 停滑状态下若首可见项自身刚从非虚拟化切入虚拟化，精确请求保位滚动，其余情况不调 requestScrollToItem 保留预取窗。
    SideEffect {
        val wasAnchored = anchorTracker.initialAnchored
        val firstId = shown.firstOrNull()?.id
        val sameHeadItem = anchorTracker.lastFirstItemId == firstId
        val prevStaticIds = anchorTracker.lastStaticVirtualizedIds
        val prevActiveIds = anchorTracker.lastActiveVirtualizedIds
        val shouldAnchor =
            shouldReanchorTailBeforeLayout(
                initialAnchored = wasAnchored,
                tailCount = tailCount,
                sameHeadItem = sameHeadItem,
                prevParsedStaticVersion = anchorTracker.lastParsedStaticVersion,
                parsedStaticVersion = parsedStaticVersion,
                prevVirtualizedBlocks = anchorTracker.lastVirtualizedBlocks,
                virtualizedBlocks = totalVirtualizedBlocks,
                followFollowing = follow.following,
                shouldPinNow = follow.shouldPinNow(),
                isInitialAtZero =
                    listState.firstVisibleItemIndex == 0 &&
                        listState.firstVisibleItemScrollOffset == 0,
                isScrollInProgress = listState.isScrollInProgress,
                findActive = rows.find.active,
                earlierLoading = earlierState == EarlierState.Loading,
                hasSelection = hasListSelection,
                hasTurnTopAnchor = turnTopAnchorUserId != null,
            )
        val anchorItem =
            if (
                !shouldAnchor &&
                    !follow.shouldPinNow() &&
                    !listState.isScrollInProgress &&
                    (prevStaticIds !== staticVirtualizedById.keys ||
                        prevActiveIds !== activeStreamingVirtualized.keys)
            ) {
                listState.layoutInfo.visibleItemsInfo.firstOrNull { it.key != EarlierRowKey }
            } else {
                null
            }
        val anchorKey = anchorItem?.key
        val anchorIndex =
            if (
                anchorItem != null &&
                    anchorKey is String &&
                    anchorKey !in prevStaticIds &&
                    anchorKey !in prevActiveIds &&
                    plan.isVirtualized(anchorKey)
            ) {
                plan.index.indexOfKey(anchorKey)
            } else {
                -1
            }
        if (!wasAnchored && tailCount > 0) {
            anchorTracker.initialAnchored = true
        }
        anchorTracker.lastFirstItemId = firstId
        anchorTracker.lastParsedStaticVersion = parsedStaticVersion
        anchorTracker.lastVirtualizedBlocks = totalVirtualizedBlocks
        anchorTracker.lastStaticVirtualizedIds = staticVirtualizedById.keys
        anchorTracker.lastActiveVirtualizedIds = activeStreamingVirtualized.keys
        if (shouldAnchor) {
            listState.requestScrollToItem(tailCount - 1, ScrollToEndOffset)
        } else if (anchorIndex >= 0 && anchorItem != null) {
            listState.requestScrollToItem(anchorIndex, (-anchorItem.offset).coerceAtLeast(0))
        }
    }
    val inset = LocalChatItemInsets.current.text

    ProvideMarkdownLinks {
        ProvideSelectionScrollViewport(
            scrollable = listState,
            contentPadding = contentPadding,
            onSelectionChange = follow::onSelectionChange,
            modifier = Modifier.fillMaxSize(),
        ) {
            TextSelectionContainer(
                modifier = Modifier.fillMaxSize(),
                scrollsInternally = true,
                onHasSelectionChange = { hasListSelection = it },
            ) {
                LazyColumn(
                    state = listState,
                    modifier =
                        Modifier.fillMaxSize()
                            .nestedScroll(earlierPaging)
                            .followBottom(follow, listState),
                    contentPadding = contentPadding,
                ) {
                    earlier?.let { skipped ->
                        item(key = EarlierRowKey, contentType = EarlierRowKey) {
                            DisableTextSelection {
                                EarlierHistoryRow(
                                    skipped = skipped,
                                    state = earlierState,
                                    onLoad = {
                                        follow.pause()
                                        conversation.loadEarlier()
                                    },
                                )
                            }
                        }
                    }
                    chatMessageItems(
                        shown = shown,
                        plan = plan,
                        rows = rows,
                        inset = inset,
                        hasListSelection = hasListSelection,
                        onExpandUser = follow::pause,
                        activeStreamingIds = activeStreamingIds,
                    )
                    if (waiting) {
                        item(key = WaitingRowKey, contentType = WaitingRowKey) {
                            DisableTextSelection {
                                ConversationWaitingRow(
                                    conversation = conversation,
                                    status = status,
                                    waitingText = waitingText,
                                    idleReached = idleReached,
                                )
                            }
                        }
                    }
                    val turnTopAnchorIndex =
                        if (turnTopAnchorUserId == null) -1
                        else plan.index.indexOfKey(turnTopAnchorUserId)
                    val turnTopSpacerIndex = plan.index.totalItems + (if (waiting) 1 else 0)
                    if (turnTopAnchorUserId != null && turnTopAnchorIndex >= 0) {
                        item(key = TurnTopSpacerKey, contentType = TurnTopSpacerKey) {
                            DisableTextSelection {
                                TurnTopTrailingSpacer(
                                    listState = listState,
                                    anchorKey = turnTopAnchorUserId,
                                    anchorListIndex = turnTopAnchorIndex,
                                    spacerListIndex = turnTopSpacerIndex,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

internal data class TurnTopSpacerState(
    val heightPx: Int,
    val overflowed: Boolean,
)

internal fun computeTurnTopSpacerState(
    info: LazyListLayoutInfo,
    anchorKey: String,
    anchorListIndex: Int,
    spacerListIndex: Int,
): TurnTopSpacerState {
    if (anchorListIndex < 0) return TurnTopSpacerState(heightPx = 0, overflowed = true)
    val viewportHeight =
        (info.viewportEndOffset -
                info.viewportStartOffset -
                info.beforeContentPadding -
                info.afterContentPadding)
            .coerceAtLeast(0)
    if (viewportHeight <= 0) return TurnTopSpacerState(heightPx = 0, overflowed = false)
    val visible = info.visibleItemsInfo
    if (visible.isEmpty()) {
        return TurnTopSpacerState(heightPx = viewportHeight, overflowed = false)
    }
    val anchorPos = visible.indexOfFirst { it.key == anchorKey }
    if (anchorPos < 0) {
        val firstVisible = visible.first().index
        // 锚点已滚出视口上方：说明本轮内容已超出整屏或用户已滑过该轮，无需继续补白。
        if (firstVisible > anchorListIndex) {
            return TurnTopSpacerState(heightPx = 0, overflowed = true)
        }
        // 锚点仍在视口下方（尚未滚入）：先预留满视口滚程，确保首帧 scrollToItem 有足够空间置顶。
        return TurnTopSpacerState(heightPx = viewportHeight, overflowed = false)
    }
    val spacing = info.mainAxisItemSpacing
    var turnHeight = 0
    for (i in anchorPos until visible.size) {
        val item = visible[i]
        if (item.key == TurnTopSpacerKey) break
        if (i > anchorPos) turnHeight += spacing
        turnHeight += item.size
    }
    val lastVisible = visible.last()
    val reachedTail =
        lastVisible.key == TurnTopSpacerKey || lastVisible.index >= spacerListIndex - 1
    if (!reachedTail) {
        return TurnTopSpacerState(heightPx = 0, overflowed = true)
    }
    val remaining = (viewportHeight - turnHeight).coerceAtLeast(0)
    return TurnTopSpacerState(heightPx = remaining, overflowed = remaining == 0)
}

@Composable
private fun TurnTopTrailingSpacer(
    listState: LazyListState,
    anchorKey: String,
    anchorListIndex: Int,
    spacerListIndex: Int,
) {
    val density = LocalDensity.current
    val spacerPx by
        remember(listState, anchorKey, anchorListIndex, spacerListIndex) {
            derivedStateOf {
                computeTurnTopSpacerState(
                        info = listState.layoutInfo,
                        anchorKey = anchorKey,
                        anchorListIndex = anchorListIndex,
                        spacerListIndex = spacerListIndex,
                    )
                    .heightPx
            }
        }
    if (spacerPx > 0) {
        Spacer(Modifier.fillMaxWidth().height(with(density) { spacerPx.toDp() }))
    }
}

/**
 * 将聊天消息序列挂载到主 `LazyColumn`：
 * - 块数 ≥ [VIRTUALIZE_CHAT_MIN_BLOCKS] 的 `AnswerItem` / `ThoughtItem` 按顶层块展平为 `key =
 *   "${item.id}:b:${entry.key}"`、`contentType = "md:${entry.contentType}"`，相邻尾部挂载轻量化操作栏项；
 * - 其余消息保持单条目渲染并复用外层 `TextSelectionContainer`（用户气泡与工作组置入 `DisableTextSelection` 保持各自交互隔离）。
 */
internal fun LazyListScope.chatMessageItems(
    shown: List<ChatItem>,
    plan: FlattenedChatPlan,
    rows: ChatRows,
    inset: Dp,
    hasListSelection: Boolean,
    onExpandUser: () -> Unit,
    activeStreamingIds: Set<String> = emptySet(),
) {
    shown.forEachIndexed { index, item ->
        val virtualized = plan.virtualizedFor(item.id)
        if (virtualized != null && item is AnswerItem) {
            markdownItems(
                blocks = virtualized,
                keyPrefix = "${item.id}:b",
                itemModifier = Modifier.padding(horizontal = inset),
                findItem = if (!item.streaming) item.id else null,
            )
            item(key = "${item.id}:footer", contentType = "answer_footer") {
                FlattenedAnswerFooter(item = item, rows = rows, inset = inset)
            }
        } else if (virtualized != null && item is ThoughtItem) {
            markdownItems(
                blocks = virtualized,
                keyPrefix = "${item.id}:b",
                itemModifier = Modifier.padding(horizontal = inset),
                findItem = if (!item.streaming) item.id else null,
            )
            item(key = "${item.id}:footer", contentType = "thought_footer") {
                DisableTextSelection {
                    TurnActionRow(
                        item.id,
                        rows.turns,
                        rows.conversation,
                        rows.actions,
                        onOpenUsage = rows.openUsage,
                        bottomMarginPx = rows.bottomBarHeightPx,
                    )
                }
            }
        } else {
            item(key = item.id, contentType = item::class) {
                ChatRow(
                    index = index,
                    item = item,
                    isLastShown = index == shown.lastIndex,
                    rows = rows,
                    onExpandUser = onExpandUser,
                    externalSelectionActive = hasListSelection,
                    externallyDriven = item.id in activeStreamingIds,
                )
            }
        }
    }
}

@Composable
private fun FlattenedAnswerFooter(
    item: AnswerItem,
    rows: ChatRows,
    inset: Dp,
) {
    val imageGroups = item.answerImages?.groups.orEmpty()
    val statsData = rememberTurnStatsData(item.id, rows.turns, rows.conversation)
    DisableTextSelection {
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .padding(start = inset, end = inset, bottom = ZetaSpacing.XsPlus),
        ) {
            AnswerImageGroups(imageGroups)
            AnswerActionRow(
                text = item.text,
                visible = !item.streaming && item.text.isNotBlank(),
                bottomMarginPx = rows.bottomBarHeightPx,
                trailing =
                    if (statsData != null) {
                        {
                            TurnStatsButton(
                                data = statsData,
                                onOpenUsage = rows.openUsage,
                                bottomMarginPx = rows.bottomBarHeightPx,
                            )
                        }
                    } else null,
            ) {
                TurnActionButtons(item.id, rows.turns, rows.conversation, rows.actions)
            }
        }
    }
}

@Composable
private fun rememberIdleReached(conversation: Conversation): Boolean {
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val indicatorsActive = LocalIndicatorsActive.current
    var idleReached by remember(conversation) { mutableStateOf(false) }
    LaunchedEffect(conversation, lifecycle, indicatorsActive) {
        if (!indicatorsActive) {
            idleReached = false
            return@LaunchedEffect
        }
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            var previous: Long? = null
            try {
                snapshotFlow { if (conversation.busy) conversation.lastActivityAt else null }
                    .filter { next ->
                        val old = previous
                        previous = next
                        // 连续出字只会延后提示，醒来再核对。校时导致时间戳倒退时立即重算。
                        next == null || old == null || next < old || idleReached
                    }
                    .collectLatest { last ->
                        idleReached = false
                        if (last == null) return@collectLatest
                        while (true) {
                            val at = conversation.lastActivityAt ?: return@collectLatest
                            val remaining = IdleHintSeconds * 1_000L - (WallClock.millis() - at)
                            if (remaining <= 0L) break
                            delay(remaining)
                        }
                        idleReached = true
                    }
            } finally {
                idleReached = false
            }
        }
    }
    return idleReached
}

@Composable
private fun ConversationWaitingRow(
    conversation: Conversation,
    status: String?,
    waitingText: String?,
    idleReached: Boolean,
) {
    val text =
        if (status != null) {
            status
        } else if (idleReached) {
            val lastAt = conversation.lastActivityAt
            val sec = lastAt?.let {
                ((rememberNow() - it) / 1_000L).toInt().coerceAtLeast(IdleHintSeconds)
            }
            if (sec != null) {
                val waited = Strings.chatWaitedSeconds(sec)
                if (waitingText != null) "$waitingText · $waited" else waited
            } else {
                waitingText
            }
        } else {
            waitingText
        }
    TypingRow(text, live = true)
}

internal fun isTailProducing(last: ChatItem?): Boolean =
    (last is AnswerItem && last.streaming) ||
        (last is ThoughtItem && last.streaming) ||
        (last is WorkItem && last.running)

private fun showsWaiting(
    conversation: Conversation,
    last: ChatItem?,
    hasStatusHint: Boolean,
    activityProminent: Boolean,
): Boolean {
    if (!conversation.busy || conversation.pending?.asyncQuestion == false) return false
    if (activityProminent) return false
    if (hasStatusHint) return true
    return !isTailProducing(last)
}

// 编辑时只截去末尾，行号不变。翻页或重排时旧组合不能读到占据同一下标的别条消息。
private inline fun <reified T : ChatItem> Conversation.liveRow(index: Int, item: T): T =
    (liveMessageAt(index) as? T)?.takeIf { it.id == item.id } ?: item

@Composable
private fun ChatRow(
    index: Int,
    item: ChatItem,
    isLastShown: Boolean,
    rows: ChatRows,
    onExpandUser: () -> Unit,
    externalSelectionActive: Boolean = false,
    externallyDriven: Boolean = false,
) {
    val conversation = rows.conversation
    val turns = rows.turns
    val actions = rows.actions
    when (item) {
        is UserItem -> {
            val onSave =
                if (item.text.isNotBlank()) {
                    remember(rows.prompts, item.text) { { rows.prompts.saveMessage(item.text) } }
                } else {
                    null
                }
            DisableTextSelection {
                UserBubble(
                    item,
                    onSave = onSave,
                    onExpandText = onExpandUser,
                    collapsedLines = MainChatUserCollapsedLines,
                )
            }
        }
        is AnswerItem -> {
            val statsData = rememberTurnStatsData(item.id, turns, conversation)
            AnswerBlock(
                item,
                rows.markdownCache,
                liveText =
                    if (item.streaming) {
                        { conversation.liveRow(index, item).displayText }
                    } else null,
                wrapSelection = false,
                externalSelectionActive = externalSelectionActive,
                externallyDriven = externallyDriven,
                actions = {
                    TurnActionButtons(item.id, turns, conversation, actions)
                },
                trailing =
                    if (statsData != null) {
                        {
                            TurnStatsButton(
                                data = statsData,
                                onOpenUsage = rows.openUsage,
                                bottomMarginPx = rows.bottomBarHeightPx,
                            )
                        }
                    } else null,
            )
        }
        is ThoughtItem ->
            Column {
                ThoughtBlock(
                    item,
                    rows.markdownCache,
                    liveText =
                        if (item.streaming) {
                            { conversation.liveRow(index, item).displayText }
                        } else null,
                    wrapSelection = false,
                    externalSelectionActive = externalSelectionActive,
                    externallyDriven = externallyDriven,
                )
                DisableTextSelection {
                    TurnActionRow(
                        item.id,
                        turns,
                        conversation,
                        actions,
                        onOpenUsage = rows.openUsage,
                        bottomMarginPx = rows.bottomBarHeightPx,
                    )
                }
            }
        is WorkItem ->
            DisableTextSelection {
                Column {
                    val liveThinking =
                        remember(conversation, item.id) {
                            { step: ThinkingStep -> conversation.liveThinking(item.id, step) }
                        }
                    val group = whileStarted { conversation.crewRecords[item.id] }
                    val hidden = group?.hidden
                    val visible =
                        remember(item, hidden) {
                            if (hidden.isNullOrEmpty()) item
                            else item.copy(steps = item.steps.filterNot { it.id in hidden })
                        }
                    if (visible.steps.isNotEmpty()) {
                        val live: () -> Boolean =
                            if (isLastShown) remember(conversation) { { conversation.busy } }
                            else AlwaysFalse
                        WorkGroup(
                            visible,
                            onOpenSubagent = rows.openSubagent,
                            liveThinking = liveThinking,
                            live = live,
                        )
                    }
                    if (group != null) CrewRecords(group, conversation)
                    TurnActionRow(
                        item.id,
                        turns,
                        conversation,
                        actions,
                        onOpenUsage = rows.openUsage,
                        bottomMarginPx = rows.bottomBarHeightPx,
                    )
                }
            }
        is NoticeItem ->
            Column {
                NoticeRow(
                    item,
                    onOpenCompaction = rows.openCompaction,
                    wrapSelection = false,
                )
                DisableTextSelection {
                    TurnActionRow(
                        item.id,
                        turns,
                        conversation,
                        actions,
                        onOpenUsage = rows.openUsage,
                        bottomMarginPx = rows.bottomBarHeightPx,
                    )
                }
            }
    }
}
