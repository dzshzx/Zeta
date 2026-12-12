package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.SubagentScreen
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.TabSwitchMotion
import com.dzshzx.zeta.ui.components.WatchWhileStarted
import com.dzshzx.zeta.ui.components.mappedJsonSaver
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.rememberTabSwitchMotion
import com.dzshzx.zeta.ui.components.whileStarted
import kotlinx.coroutines.delay
import kotlinx.serialization.Serializable

/**
 * Antigravity `/swarm` 只读协同工作板页面。 页面打开时经中枢 `watch {kind: "swarm", on: true}` 订阅实时看板，通过
 * [whileStarted] 消费高频推送； 点击成员或告警行打开现有 [SubagentScreen]。
 */
@Composable
fun SwarmBoardScreen(
    conversationKey: String,
    onBack: () -> Unit,
    onOpenConversation: ((String) -> Unit)? = null,
) {
    val conversations = LocalConversations.current
    val conversation = conversations.liveConversations.firstOrNull { it.key == conversationKey }
    if (conversation == null) {
        MiuixPage(title = Strings.tasksSwarmTitle(), onBack = onBack) {
            item(key = "gone") {
                PreferenceGroup {
                    item { EmptyRow(Strings.chatChatClosed()) }
                }
            }
        }
        return
    }
    var memberFilter by rememberSaveable(conversationKey) { mutableStateOf("") }
    var openedMember by rememberSaveable(conversationKey) { mutableStateOf<String?>(null) }

    WatchWhileStarted(
        conversation,
        onStart = { conversation.watchSwarm(true, member = memberFilter) },
        onStop = { conversation.watchSwarm(false) },
    )
    DisposableEffect(conversation) { onDispose { conversation.clearSwarmBoard() } }

    val liveBoard = whileStarted { conversation.swarmBoard }
    val board = liveBoard ?: fallbackSwarmPage(conversation.swarm, conversation.swarmCrew)

    SwarmBoardPage(
        board = board,
        onBack = onBack,
        memberFilter = memberFilter,
        onSelectMember = { next ->
            memberFilter = next
            conversation.fetchSwarmBoard(next)
        },
        onLoadEarlier = { onDone ->
            // 传 0 交由中枢按未筛选的全量最早序号向前翻页，避免按成员筛选时卡在筛选后的最早帖子序号。
            conversation.loadSwarmEarlier(beforeSeq = 0, member = memberFilter) { _, err ->
                onDone(err?.message)
            }
        },
        onLocateSeq = { seq, onDone ->
            locateSwarmMessage(conversation, seq, memberFilter, onDone)
        },
        onOpenMember = { convId -> openedMember = convId },
        onOpenConversation = {
            onOpenConversation?.invoke(conversation.openKey) ?: onBack()
        },
    )

    SlideInPage(openedMember, onBack = { openedMember = null }) { convId ->
        SubagentScreen(
            conversationKey = conversationKey,
            toolUseId = convId,
            onBack = { openedMember = null },
            onOpenConversation = onOpenConversation,
        )
    }
}

private fun locateSwarmMessage(
    conversation: Conversation,
    seq: Int,
    memberFilter: String,
    onDone: (found: Boolean, clearFilter: Boolean, error: String?) -> Unit,
) {
    conversation.locateSwarmSeq(seq, member = memberFilter) { reply, err ->
        if (err != null) {
            onDone(false, false, err.message)
        } else if (reply == null || !reply.found) {
            onDone(false, false, null)
        } else {
            val needClear = reply.locateIndex < 0 && memberFilter.isNotEmpty()
            onDone(true, needClear, null)
        }
    }
}

internal class SwarmBoardUiState(
    initialTab: SwarmTab,
    endedExpanded: Boolean = false,
    channelFilter: String = "",
) {
    var tab by mutableStateOf(initialTab)
    var endedExpanded by mutableStateOf(endedExpanded)
    var channelFilter by mutableStateOf(channelFilter)
    var loadingEarlier by mutableStateOf(false)
    var highlightedSeq by mutableStateOf<Int?>(null)
    var pendingLocateSeq by mutableStateOf<Int?>(null)
    var statusHint by mutableStateOf<String?>(null)
    var earlierError by mutableStateOf<String?>(null)

    companion object {
        @Serializable
        private data class Saved(
            val tab: String = SwarmTab.Overview.name,
            val endedExpanded: Boolean = false,
            val channelFilter: String = "",
        )

        val Saver =
            mappedJsonSaver<SwarmBoardUiState, Saved>(
                toSaved = { Saved(it.tab.name, it.endedExpanded, it.channelFilter) },
                fromSaved = { saved ->
                    val tab =
                        SwarmTab.entries.firstOrNull { it.name == saved.tab } ?: SwarmTab.Overview
                    SwarmBoardUiState(
                        initialTab = tab,
                        endedExpanded = saved.endedExpanded,
                        channelFilter = saved.channelFilter,
                    )
                },
            )
    }
}

/** 无状态可测试的协同工作板界面（供生产与界面测试共用）。 */
@Composable
fun SwarmBoardPage(
    board: SwarmPage,
    onBack: () -> Unit,
    initialTab: SwarmTab = SwarmTab.Overview,
    memberFilter: String = board.memberFilter,
    onSelectMember: (String) -> Unit = {},
    onLoadEarlier: (onDone: (error: String?) -> Unit) -> Unit = { it(null) },
    onLocateSeq:
        (seq: Int, onDone: (found: Boolean, clearFilter: Boolean, error: String?) -> Unit) -> Unit =
        { _, cb ->
            cb(true, false, null)
        },
    onOpenMember: (String) -> Unit = {},
    /** 回到这个协同工作板所在的对话（看不了时提示块给的出路）。 */
    onOpenConversation: () -> Unit = onBack,
) {
    val ui =
        rememberSaveable(initialTab, saver = SwarmBoardUiState.Saver) {
            SwarmBoardUiState(initialTab)
        }
    val overviewState = rememberLazyListState()
    val feedState = rememberLazyListState()
    val effectiveChannel =
        remember(board.loaded, board.visibleChannels, ui.channelFilter) {
            if (!board.loaded) ui.channelFilter
            else reconcileChannelFilter(ui.channelFilter, board.visibleChannels)
        }
    LaunchedEffect(board.loaded, effectiveChannel, ui.channelFilter) {
        if (board.loaded && effectiveChannel != ui.channelFilter) {
            ui.channelFilter = effectiveChannel
        }
    }
    // 中枢给的是从旧到新；这里新的在上，往下翻是更早的
    val displayedMessages =
        remember(board.messages, effectiveChannel) {
            filterMessagesByChannel(board.messages, effectiveChannel).asReversed()
        }

    SwarmFeedEffects(
        tab = ui.tab,
        feedState = feedState,
        displayedMessages = displayedMessages,
        pendingLocateSeq = ui.pendingLocateSeq,
        highlightedSeq = ui.highlightedSeq,
        headerCount = feedHeaderCount(board, ui.statusHint),
        onLocated = { seq ->
            ui.pendingLocateSeq = null
            ui.highlightedSeq = seq
        },
        onClearHighlight = { ui.highlightedSeq = null },
    )

    val feedCallbacks =
        rememberFeedCallbacks(
            ui = ui,
            memberFilter = memberFilter,
            channelFilter = effectiveChannel,
            onSelectMember = onSelectMember,
            onLoadEarlier = onLoadEarlier,
            onLocateSeq = onLocateSeq,
        )

    val activeListState = if (ui.tab == SwarmTab.Overview) overviewState else feedState
    val tabMotion = rememberTabSwitchMotion()
    MiuixPage(
        title = board.title.ifBlank { Strings.tasksSwarmTitle() },
        subtitle = board.subtitle,
        onBack = onBack,
        listState = activeListState,
    ) {
        swarmPageItems(
            board = board,
            ui = ui,
            tabMotion = tabMotion,
            displayedMessages = displayedMessages,
            feedCallbacks = feedCallbacks,
            onOpenMember = onOpenMember,
            onOpenConversation = onOpenConversation,
        )
    }
}

@Composable
private fun rememberFeedCallbacks(
    ui: SwarmBoardUiState,
    memberFilter: String,
    channelFilter: String,
    onSelectMember: (String) -> Unit,
    onLoadEarlier: (onDone: (error: String?) -> Unit) -> Unit,
    onLocateSeq:
        (seq: Int, onDone: (found: Boolean, clearFilter: Boolean, error: String?) -> Unit) -> Unit,
): SwarmFeedCallbacks {
    val currentSelectMember by rememberUpdatedState(onSelectMember)
    val currentLoadEarlier by rememberUpdatedState(onLoadEarlier)
    val currentLocateSeq by rememberUpdatedState(onLocateSeq)
    val selectMember =
        remember(ui) {
            { next: String ->
                ui.statusHint = null
                currentSelectMember(next)
            }
        }
    val selectChannel =
        remember(ui) {
            { next: String ->
                ui.statusHint = null
                ui.channelFilter = next
            }
        }
    val loadEarlier = remember(ui) { { triggerLoadEarlier(ui, currentLoadEarlier) } }
    val locateSeq =
        remember(ui) {
            { seq: Int -> triggerLocateSeq(ui, seq, currentSelectMember, currentLocateSeq) }
        }
    return SwarmFeedCallbacks(
        memberFilter = memberFilter,
        channelFilter = channelFilter,
        loadingEarlier = ui.loadingEarlier,
        highlightedSeq = ui.highlightedSeq,
        statusHint = ui.statusHint,
        earlierError = ui.earlierError,
        onSelectMember = selectMember,
        onSelectChannel = selectChannel,
        onLoadEarlier = loadEarlier,
        onLocateSeq = locateSeq,
    )
}

private fun triggerLoadEarlier(
    ui: SwarmBoardUiState,
    onLoadEarlier: (onDone: (error: String?) -> Unit) -> Unit,
) {
    if (ui.loadingEarlier) return
    ui.loadingEarlier = true
    ui.earlierError = null
    onLoadEarlier { err ->
        ui.loadingEarlier = false
        if (!err.isNullOrBlank()) ui.earlierError = Strings.swarmEarlierFailed(err)
    }
}

private fun triggerLocateSeq(
    ui: SwarmBoardUiState,
    seq: Int,
    onSelectMember: (String) -> Unit,
    onLocateSeq:
        (seq: Int, onDone: (found: Boolean, clearFilter: Boolean, error: String?) -> Unit) -> Unit,
) {
    ui.statusHint = null
    onLocateSeq(seq) { found, clearFilter, err ->
        when {
            !err.isNullOrBlank() -> ui.statusHint = Strings.swarmEarlierFailed(err)
            !found -> ui.statusHint = Strings.swarmLocateNotFound(seq)
            else -> {
                if (clearFilter) onSelectMember("")
                ui.channelFilter = ""
                ui.pendingLocateSeq = seq
            }
        }
    }
}

private fun LazyListScope.swarmPageItems(
    board: SwarmPage,
    ui: SwarmBoardUiState,
    tabMotion: TabSwitchMotion,
    displayedMessages: List<SwarmMessage>,
    feedCallbacks: SwarmFeedCallbacks,
    onOpenMember: (String) -> Unit,
    onOpenConversation: () -> Unit,
) {
    if (board.remoteUnsupported) {
        item(key = "swarm-remote-unsupported") {
            // 第一句是为什么看不了（中枢给的，带着在哪），第二句是出路：点了回到对话看协调者的汇报
            ListNotice(
                text = board.remoteNotice.ifBlank { Strings.swarmRemoteFallback() },
                tone = StatusTone.Warning,
                summary = Strings.swarmRemoteExit(),
                onClick = onOpenConversation,
            )
        }
        return
    }
    val messageCount = maxOf(board.total, board.messages.size)
    item(key = "swarm-tabs") {
        SegmentedTabs(
            tabs =
                listOf(
                    Strings.swarmTabOverview(),
                    Strings.swarmTabFeed(messageCount),
                ),
            selectedIndex = ui.tab.ordinal,
            onSelect = { idx ->
                val next = SwarmTab.entries.getOrElse(idx) { SwarmTab.Overview }
                tabMotion.select(ui.tab, next) { ui.tab = it }
            },
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp),
        )
    }
    if (board.readError.isNotBlank()) {
        item(key = "swarm-read-error") {
            ListNotice(
                text = board.readNotice.ifBlank { board.readError },
                tone = StatusTone.Error,
            )
        }
    }
    tabMotion.enter(this) {
        when (ui.tab) {
            SwarmTab.Overview ->
                swarmOverviewItems(
                    board = board,
                    endedExpanded = ui.endedExpanded,
                    onToggleEnded = { ui.endedExpanded = !ui.endedExpanded },
                    onOpenMember = onOpenMember,
                    onOpenConversation = onOpenConversation,
                )
            SwarmTab.Feed ->
                swarmFeedItems(
                    board = board,
                    displayedMessages = displayedMessages,
                    callbacks = feedCallbacks,
                )
        }
    }
}

private fun feedHeaderCount(board: SwarmPage, statusHint: String?): Int {
    var count = 2 // tabs + filters
    if (board.readError.isNotBlank()) count++
    if (!statusHint.isNullOrBlank()) count++
    return count
}

@Composable
private fun SwarmFeedEffects(
    tab: SwarmTab,
    feedState: LazyListState,
    displayedMessages: List<SwarmMessage>,
    pendingLocateSeq: Int?,
    highlightedSeq: Int?,
    headerCount: Int,
    onLocated: (Int) -> Unit,
    onClearHighlight: () -> Unit,
) {
    // 点击 #序号 定位后滚动到目标帖并短暂高亮
    LaunchedEffect(tab, pendingLocateSeq, displayedMessages) {
        val targetSeq = pendingLocateSeq ?: return@LaunchedEffect
        if (tab != SwarmTab.Feed) return@LaunchedEffect
        val idx = displayedMessages.indexOfFirst { it.seq == targetSeq }
        if (idx >= 0) {
            feedState.animateScrollToItem(headerCount + idx)
            onLocated(targetSeq)
        }
    }
    LaunchedEffect(highlightedSeq) {
        if (highlightedSeq != null) {
            delay(2_000)
            onClearHighlight()
        }
    }
}
