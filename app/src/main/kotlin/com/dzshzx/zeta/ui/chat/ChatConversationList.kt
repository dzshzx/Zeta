package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.nestedScroll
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
import com.dzshzx.zeta.ui.components.LocalIndicatorsActive
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.TypingRow
import com.dzshzx.zeta.ui.components.rememberNow
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filter

private const val IdleHintSeconds = 15
private const val WaitingRowKey = "chat_waiting"
private const val MainChatUserCollapsedLines = 12

@Stable
internal class ChatRows(
    val conversation: Conversation,
    val turns: TurnIndex,
    val actions: MessageActions,
    val find: ChatFindState,
    val prompts: PromptsUi,
    val markdownCache: StreamingMarkdownStateCache,
    val openSubagent: (String) -> Unit,
    val openUsage: () -> Unit,
    val openCompaction: (NoticeItem) -> Unit = {},
    val bottomBarHeightPx: () -> Int = { 0 },
)

internal fun listIndexOf(shown: List<ChatItem>, key: Any, leading: Int): Int =
    shown.indexOfFirst { it.id == key }.let { if (it < 0) -1 else it + leading }

@Composable
internal fun LoadEarlierWhileFinding(find: ChatFindState, conversation: Conversation) {
    LaunchedEffect(find.active) {
        if (!find.active) return@LaunchedEffect
        snapshotFlow {
            conversation.earlier.takeIf {
                conversation.earlierState == EarlierState.Idle && !conversation.loadingHistory
            }
        }
            .collect { if (it != null) conversation.loadEarlier(rest = true) }
    }
}

@Composable
internal fun ChatContent(
    conversation: Conversation,
    shown: List<ChatItem>,
    listState: LazyListState,
    padding: PaddingValues,
    bottomBarHeightPx: Int,
    earlierPaging: NestedScrollConnection,
    swipeKeyboard: NestedScrollConnection,
    follow: FollowBottom,
    rows: ChatRows,
) {
    if (conversation.loadingHistory) {
        val loadingPadding = rememberBottomBarPadding(base = padding, bottomPx = bottomBarHeightPx)
        LoadingPlaceholder(Modifier.padding(loadingPadding), fill = true)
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
            swipeKeyboard = swipeKeyboard,
            follow = follow,
            rows = rows,
        )
    }
}

@Composable
private fun ConversationList(
    conversation: Conversation,
    items: List<ChatItem>,
    shown: List<ChatItem>,
    listState: LazyListState,
    contentPadding: PaddingValues,
    earlierPaging: NestedScrollConnection,
    swipeKeyboard: NestedScrollConnection,
    follow: FollowBottom,
    rows: ChatRows,
) {
    val idleReached = rememberIdleReached(conversation)
    val activityProminent by
        remember(conversation) { derivedStateOf { conversation.turnActivity?.prominent == true } }
    val waitingText by
        remember(conversation) {
            derivedStateOf {
                conversation.turnActivity?.takeIf { it.kind == "waiting" }?.text?.ifEmpty { null }
            }
        }
    val status = whileStarted { conversation.status }
    val hasWaitingHint = status != null || idleReached || waitingText != null
    val waiting = showsWaiting(conversation, items.lastOrNull(), hasWaitingHint, activityProminent)
    ProvideSelectionScrollViewport(
        scrollable = listState,
        contentPadding = contentPadding,
        onSelectionChange = follow::onSelectionChange,
        modifier = Modifier.fillMaxSize(),
    ) {
        LazyColumn(
            state = listState,
            modifier =
                Modifier.fillMaxSize()
                    .nestedScroll(earlierPaging)
                    .nestedScroll(swipeKeyboard)
                    .followBottom(follow, listState),
            contentPadding = contentPadding,
        ) {
            conversation.earlier?.let { earlier ->
                item(key = EarlierRowKey, contentType = EarlierRowKey) {
                    EarlierHistoryRow(
                        skipped = earlier,
                        state = conversation.earlierState,
                        onLoad = {
                            follow.pause()
                            conversation.loadEarlier()
                        },
                    )
                }
            }
            itemsIndexed(
                shown,
                key = { _, item -> item.id },
                contentType = { _, item -> item::class },
            ) { index, item ->
                ChatRow(index, item, index == shown.lastIndex, rows, onExpandUser = follow::pause)
            }
            if (waiting) {
                item(key = WaitingRowKey, contentType = WaitingRowKey) {
                    ConversationWaitingRow(
                        conversation = conversation,
                        status = status,
                        waitingText = waitingText,
                        idleReached = idleReached,
                    )
                }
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
    TypingRow(text)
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
) {
    val conversation = rows.conversation
    val turns = rows.turns
    val actions = rows.actions
    when (item) {
        is UserItem -> {
            val turn =
                turns.byUser[item.id]?.takeIf {
                    it.user.rewindable && conversation.canRewind && actions.editing == null
                }
            UserBubble(
                item,
                editing = actions.editing?.user?.id == item.id,
                onEdit =
                    turn?.let {
                        {
                            rows.find.close()
                            actions.beginEdit(it)
                        }
                    },
                onDelete = turn?.let { { actions.askDelete(it) } },
                onSave = { rows.prompts.saveMessage(item.text) }.takeIf { item.text.isNotBlank() },
                onExpandText = onExpandUser,
                collapsedLines = MainChatUserCollapsedLines,
            )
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
                actions = {
                    ReadAloudButton(item)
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
                )
                TurnActionRow(
                    item.id,
                    turns,
                    conversation,
                    actions,
                    onOpenUsage = rows.openUsage,
                    bottomMarginPx = rows.bottomBarHeightPx,
                )
            }
        is WorkItem ->
            Column {
                val liveThinking =
                    remember(conversation, item.id) {
                        { step: ThinkingStep -> conversation.liveThinking(item.id, step) }
                    }
                val group = conversation.crewRecords[item.id]
                val hidden = group?.hidden
                val visible =
                    remember(item, hidden) {
                        if (hidden.isNullOrEmpty()) item
                        else item.copy(steps = item.steps.filterNot { it.id in hidden })
                    }
                if (visible.steps.isNotEmpty()) {
                    val live: () -> Boolean =
                        if (isLastShown) remember(conversation) { { conversation.busy } }
                        else {
                            { false }
                        }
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
        is NoticeItem ->
            Column {
                NoticeRow(item, onOpenCompaction = rows.openCompaction)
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
