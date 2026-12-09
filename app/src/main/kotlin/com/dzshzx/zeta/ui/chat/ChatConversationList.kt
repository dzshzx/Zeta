package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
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
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.LocalPageBackdrop
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.TypingRow
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import kotlinx.coroutines.delay

/** 一轮里多久没有输出就在等待行上显示“已等待 N 秒”。 */
private const val IdleHintSeconds = 15

/** 聊天列表里画一条消息要用的东西：这个对话、各轮能做的操作、Markdown 缓存和打开子代理查看页。 */
internal class ChatRows(
    val conversation: Conversation,
    val turns: TurnIndex,
    val actions: MessageActions,
    val find: ChatFindState,
    val prompts: PromptsUi,
    val markdownCache: StreamingMarkdownStateCache,
    val openSubagent: (String) -> Unit,
)

/** 消息 [key] 在聊天列表里是第几项（前面有 [leading] 项不是消息）；不在了是 -1。 */
internal fun listIndexOf(shown: List<ChatItem>, key: Any, leading: Int): Int =
    shown.indexOfFirst { it.id == key }.let { if (it < 0) -1 else it + leading }

/** 查找查整个对话：打开查找栏时把还没载入的更早记录一次载完（整份记录只读一遍），之后只在载入的内容里查。 没读成就停下，查找栏里说明；点“更早的记录”那行重试成功后接着载。 */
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

/** 输入栏上面那一块：载入历史时转圈，有内容就是聊天列表（空对话页作为兄弟层叠在 pageBlurSource 之外）。 */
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

/** 有内容的对话：“更早的记录”那行、各条消息，在等输出时最后是等待行。 */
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
    // 每秒看一次离上次输出多久，够长要显示时才有值：回答流式输出时这一页不因它重组；退到后台时暂停计时
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val idleSeconds by
        produceState<Int?>(null, conversation.busy, lifecycle) {
            value = null
            if (!conversation.busy) return@produceState
            lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
                while (conversation.busy) {
                    value =
                        conversation.lastActivityAt
                            ?.let { ((WallClock.millis() - it) / 1000).toInt() }
                            ?.takeIf { it >= IdleHintSeconds }
                    delay(1000)
                }
            }
        }
    val activityProminent by
        remember(conversation) { derivedStateOf { conversation.turnActivity?.prominent == true } }
    val waitingText by
        remember(conversation) {
            derivedStateOf {
                conversation.turnActivity?.takeIf { it.kind == "waiting" }?.text?.ifEmpty { null }
            }
        }
    val statusText =
        conversation.status
            ?: idleSeconds?.let { sec ->
                val waited = Strings.chatWaitedSeconds(sec)
                if (waitingText != null) "$waitingText · $waited" else waited
            }
            ?: waitingText
    val waiting = showsWaiting(conversation, items.lastOrNull(), statusText, activityProminent)
    val pageBackdrop = LocalPageBackdrop.current as? PageLayerBackdrop
    LazyColumn(
        state = listState,
        modifier =
            Modifier.fillMaxSize()
                .nestedScroll(earlierPaging)
                .nestedScroll(swipeKeyboard)
                .followBottom(follow, listState)
                .invalidateBackdropOnLayoutChange(pageBackdrop, listState),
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
        items(shown, key = { it.id }, contentType = { it::class }) { item -> ChatRow(item, rows) }
        if (waiting) item(key = CHAT_WAITING_ITEM_KEY) { TypingRow(statusText) }
    }
}

/** 要不要在列表末尾显示等待行：高关注阻塞态已由输入栏上方状态条承接，不重复显示；其余场景在未明显出字或有状态说明时显示。 */
private fun showsWaiting(
    conversation: Conversation,
    last: ChatItem?,
    statusText: String?,
    activityProminent: Boolean,
): Boolean {
    if (!conversation.busy || conversation.pending != null) return false
    if (activityProminent) return false
    if (statusText != null) return true
    val producing =
        (last is AnswerItem && last.streaming) ||
            (last is ThoughtItem && last.streaming) ||
            (last is WorkItem && last.running)
    return !producing
}

/** 聊天列表里的一条：提问气泡、回答、一组步骤或提示，后面跟着这一轮能做的操作。 */
@Composable
private fun ChatRow(item: ChatItem, rows: ChatRows) {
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
            )
        }
        is AnswerItem ->
            AnswerBlock(
                item,
                rows.markdownCache,
                actions = {
                    ReadAloudButton(item)
                    TurnActionButtons(item.id, turns, conversation, actions)
                },
            )
        is ThoughtItem ->
            Column {
                ThoughtBlock(item, rows.markdownCache)
                TurnActionRow(item.id, turns, conversation, actions)
            }
        is WorkItem ->
            Column {
                WorkGroup(item, onOpenSubagent = rows.openSubagent)
                TurnActionRow(item.id, turns, conversation, actions)
            }
        is NoticeItem ->
            Column {
                NoticeRow(item)
                TurnActionRow(item.id, turns, conversation, actions)
            }
    }
}
