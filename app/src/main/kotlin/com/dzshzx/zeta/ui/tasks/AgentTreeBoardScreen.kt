package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.core.conv.AgentTreeMessage
import com.dzshzx.zeta.core.conv.AgentTreeMessageContent
import com.dzshzx.zeta.core.conv.AgentTreePage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.SubagentOverlay
import com.dzshzx.zeta.ui.chat.scrollToEnd
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.TabSwitchMotion
import com.dzshzx.zeta.ui.components.WatchWhileStarted
import com.dzshzx.zeta.ui.components.mappedJsonSaver
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.StatusTag
import com.dzshzx.zeta.ui.components.miuix.UnavailablePage
import com.dzshzx.zeta.ui.components.rememberTabSwitchMotion
import com.dzshzx.zeta.ui.components.whileStarted
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable

/**
 * 多代理执行树与 Antigravity `/boost` 只读看板页面。 页面打开时经中枢 `watch {kind: "agent_tree", on: true}` 订阅实时快照，通过
 * [whileStarted] 消费高频推送； 点击任意节点或告警条按 UUID 一步直达现有 [SubagentScreen]。
 */
@Composable
fun AgentTreeBoardScreen(
    conversationKey: String,
    onBack: () -> Unit,
    onOpenConversation: ((String) -> Unit)? = null,
) {
    val conversations = LocalConversations.current
    val conversation = conversations.liveConversations.firstOrNull { it.key == conversationKey }
    if (conversation == null) {
        UnavailablePage(Strings.tasksAgentTreeTitle(), Strings.chatChatClosed(), onBack)
        return
    }
    var nodeFilter by rememberSaveable(conversationKey) { mutableStateOf("") }
    var openedNode by rememberSaveable(conversationKey) { mutableStateOf<String?>(null) }

    WatchWhileStarted(
        conversation,
        onStart = { conversation.watchAgentTree(true, nodeId = nodeFilter) },
        onStop = { conversation.watchAgentTree(false) },
    )
    DisposableEffect(conversation) { onDispose { conversation.clearAgentTreeBoard() } }

    val liveBoard = whileStarted { conversation.agentTreeBoard }
    val watchError = whileStarted { conversation.agentTreeBoardError }
    val prompts = whileStarted { conversation.prompts }
    val board =
        liveBoard
            ?: conversation.agentTree?.fallback
            ?: AgentTreePage(
                title = Strings.tasksAgentTreeTitle(),
                subtitle = Strings.agentTreeLoading(),
            )

    AgentTreeBoardPage(
        board = board,
        onBack = onBack,
        watchError = watchError,
        onRetry = { conversation.watchAgentTree(true, nodeId = nodeFilter) },
        prompts = prompts,
        onReplyPrompt = { req, reply -> conversation.reply(req, reply) },
        onOpenApprovalInChat = {
            onOpenConversation?.invoke(conversation.openKey) ?: onBack()
        },
        nodeFilter = nodeFilter,
        onSelectNode = { next ->
            nodeFilter = next
            conversation.fetchAgentTreeBoard(next)
        },
        onLoadMessage = { nodeId, messageId, onDone ->
            conversation.loadAgentTreeMessage(nodeId, messageId, onDone)
        },
        onOpenNode = { nodeId -> openedNode = nodeId },
    )

    SubagentOverlay(conversationKey, openedNode, onBack = { openedNode = null }, onOpenConversation)
}

internal class AgentTreeBoardUiState(
    initialTab: AgentTreeTab,
    followingLatest: Boolean = true,
    initialExpandedMessages: Map<String, AgentTreeMessageContent> = emptyMap(),
) {
    var tab by mutableStateOf(initialTab)
    var followingLatest by mutableStateOf(followingLatest)
    var expandedContents by mutableStateOf(initialExpandedMessages)
    var loadingKeys by mutableStateOf<Set<String>>(emptySet())
    var errorByKey by mutableStateOf<Map<String, String>>(emptyMap())

    companion object {
        @Serializable
        private data class Saved(
            val tab: String = AgentTreeTab.Overview.name,
            val followingLatest: Boolean = true,
        )

        fun saver(
            initialExpandedMessages: Map<String, AgentTreeMessageContent>,
        ) =
            mappedJsonSaver<AgentTreeBoardUiState, Saved>(
                toSaved = { Saved(it.tab.name, it.followingLatest) },
                fromSaved = { saved ->
                    val tab =
                        AgentTreeTab.entries.firstOrNull { it.name == saved.tab }
                            ?: AgentTreeTab.Overview
                    AgentTreeBoardUiState(
                        initialTab = tab,
                        followingLatest = saved.followingLatest,
                        initialExpandedMessages = initialExpandedMessages,
                    )
                },
            )
    }
}

@Composable
fun AgentTreeBoardPage(
    board: AgentTreePage,
    onBack: () -> Unit,
    initialTab: AgentTreeTab = AgentTreeTab.Overview,
    initialFollowingLatest: Boolean = true,
    watchError: String? = null,
    onRetry: (() -> Unit)? = null,
    prompts: List<UserPrompt> = emptyList(),
    onReplyPrompt: ((PermissionRequest, PermissionReply) -> Unit)? = null,
    onOpenApprovalInChat: (() -> Unit)? = null,
    nodeFilter: String = board.nodeFilter,
    onSelectNode: (String) -> Unit = {},
    onLoadMessage:
        (
            nodeId: String,
            messageId: String,
            onDone: (AgentTreeMessageContent?, Throwable?) -> Unit,
        ) -> Unit =
        { _, _, cb ->
            cb(null, null)
        },
    onOpenNode: (String) -> Unit = {},
    initialExpandedMessages: Map<String, AgentTreeMessageContent> = emptyMap(),
) {
    val saver =
        remember(initialExpandedMessages) {
            AgentTreeBoardUiState.saver(initialExpandedMessages)
        }
    val ui =
        rememberSaveable(initialTab, initialFollowingLatest, saver = saver) {
            AgentTreeBoardUiState(
                initialTab = initialTab,
                followingLatest = initialFollowingLatest,
                initialExpandedMessages = initialExpandedMessages,
            )
        }
    val overviewState = rememberLazyListState()
    val messagesState = rememberLazyListState()
    val scope = rememberCoroutineScope()

    AgentTreeFeedEffects(
        tab = ui.tab,
        listState = messagesState,
        messages = board.messages,
        followingLatest = ui.followingLatest,
        onCancelFollow = { ui.followingLatest = false },
    )

    val callbacks =
        rememberMessagesCallbacks(
            ui = ui,
            nodeFilter = nodeFilter,
            onSelectNode = onSelectNode,
            onLoadMessage = onLoadMessage,
            onScrollEnd = { scope.launch { messagesState.scrollToEnd() } },
        )

    val unpipelined = remember(board.nodes, board.pipelines) { partitionUnpipelinedNodes(board) }
    val activeListState = if (ui.tab == AgentTreeTab.Overview) overviewState else messagesState
    val pageTitle = board.title.ifBlank { Strings.tasksAgentTreeTitle() }
    val showSubtitle =
        (!board.loaded && watchError.isNullOrBlank()) || board.mode == "boost" || board.setback
    val pageSubtitle = if (showSubtitle) board.subtitle else ""
    val boostBadge =
        if (board.mode == "boost") {
            if (board.boostKind == "investigate") Strings.agentTreeBoostInvestigateBadge()
            else Strings.agentTreeBoostCodingBadge()
        } else {
            null
        }
    val tabMotion = rememberTabSwitchMotion()
    MiuixPage(
        title = pageTitle,
        subtitle = pageSubtitle,
        onBack = onBack,
        actions = {
            if (boostBadge != null) {
                StatusTag(boostBadge, StatusTone.Running, Modifier.padding(end = 12.dp))
            }
        },
        listState = activeListState,
        onSelectionChange = {
            if (it && ui.tab == AgentTreeTab.Messages) ui.followingLatest = false
        },
    ) {
        agentTreePageItems(
            board = board,
            unpipelined = unpipelined,
            ui = ui,
            watchError = watchError,
            onRetry = onRetry,
            prompts = prompts,
            onReplyPrompt = onReplyPrompt,
            onOpenApprovalInChat = onOpenApprovalInChat,
            tabMotion = tabMotion,
            callbacks = callbacks,
            onOpenNode = onOpenNode,
        )
    }
}

@Composable
private fun rememberMessagesCallbacks(
    ui: AgentTreeBoardUiState,
    nodeFilter: String,
    onSelectNode: (String) -> Unit,
    onLoadMessage:
        (
            nodeId: String,
            messageId: String,
            onDone: (AgentTreeMessageContent?, Throwable?) -> Unit,
        ) -> Unit,
    onScrollEnd: () -> Unit,
): AgentTreeMessagesCallbacks {
    val currentSelectNode by rememberUpdatedState(onSelectNode)
    val currentLoadMessage by rememberUpdatedState(onLoadMessage)
    val currentScrollEnd by rememberUpdatedState(onScrollEnd)
    val toggleFollow =
        remember(ui) {
            {
                val next = !ui.followingLatest
                ui.followingLatest = next
                if (next) currentScrollEnd()
            }
        }
    val expandMessage =
        remember(ui) {
            { msg: AgentTreeMessage -> triggerExpandMessage(ui, msg, currentLoadMessage) }
        }
    val collapseMessage =
        remember(ui) {
            { key: String ->
                ui.expandedContents = ui.expandedContents - key
                ui.errorByKey = ui.errorByKey - key
            }
        }
    return AgentTreeMessagesCallbacks(
        nodeFilter = nodeFilter,
        followingLatest = ui.followingLatest,
        expandedContents = ui.expandedContents,
        loadingKeys = ui.loadingKeys,
        errorByKey = ui.errorByKey,
        onSelectNode = currentSelectNode,
        onToggleFollow = toggleFollow,
        onExpandMessage = expandMessage,
        onCollapseMessage = collapseMessage,
    )
}

private fun triggerExpandMessage(
    ui: AgentTreeBoardUiState,
    msg: AgentTreeMessage,
    onLoadMessage:
        (
            nodeId: String,
            messageId: String,
            onDone: (AgentTreeMessageContent?, Throwable?) -> Unit,
        ) -> Unit,
) {
    val key = agentMessageKey(msg)
    if (key in ui.loadingKeys) return
    ui.loadingKeys = ui.loadingKeys + key
    ui.errorByKey = ui.errorByKey - key
    onLoadMessage(msg.nodeId, msg.id) { content, err ->
        ui.loadingKeys = ui.loadingKeys - key
        if (err != null) {
            ui.errorByKey = ui.errorByKey + (key to (err.message ?: Strings.coreFailedGeneric()))
        } else if (content != null) {
            ui.expandedContents = ui.expandedContents + (key to content)
        } else {
            ui.errorByKey = ui.errorByKey + (key to Strings.coreFailedGeneric())
        }
    }
}

private fun LazyListScope.agentTreePageItems(
    board: AgentTreePage,
    unpipelined: Pair<List<com.dzshzx.zeta.core.conv.AgentTreeNode>, Boolean>,
    ui: AgentTreeBoardUiState,
    watchError: String?,
    onRetry: (() -> Unit)?,
    prompts: List<UserPrompt>,
    onReplyPrompt: ((PermissionRequest, PermissionReply) -> Unit)?,
    onOpenApprovalInChat: (() -> Unit)?,
    tabMotion: TabSwitchMotion,
    callbacks: AgentTreeMessagesCallbacks,
    onOpenNode: (String) -> Unit,
) {
    val nodeCount = maxOf(board.totalNodes, board.nodes.size)
    val messageCount = maxOf(board.totalMessages, board.messages.size)
    item(key = "tree-tabs") {
        SegmentedTabs(
            tabs =
                listOf(
                    Strings.agentTreeTabOverview(nodeCount),
                    Strings.agentTreeTabMessages(messageCount),
                ),
            selectedIndex = ui.tab.ordinal,
            onSelect = { idx ->
                val next = AgentTreeTab.entries.getOrElse(idx) { AgentTreeTab.Overview }
                tabMotion.select(ui.tab, next) { ui.tab = it }
            },
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp),
        )
    }
    if (!watchError.isNullOrBlank()) {
        item(key = "tree-watch-error") {
            ListNotice(
                text = Strings.agentTreeWatchFailed(watchError),
                tone = StatusTone.Error,
                summary = if (onRetry != null) Strings.commonRetry() else null,
                onClick = onRetry,
            )
        }
    }
    if (board.readError.isNotBlank()) {
        item(key = "tree-read-error") {
            ListNotice(
                text = board.readNotice.ifBlank { board.readError },
                tone = StatusTone.Error,
            )
        }
    }
    val suppressLoading = !watchError.isNullOrBlank()
    tabMotion.enter(this) {
        when (ui.tab) {
            AgentTreeTab.Overview ->
                agentTreeOverviewItems(
                    board = board,
                    unpipelined = unpipelined,
                    suppressLoading = suppressLoading,
                    prompts = prompts,
                    onReplyPrompt = onReplyPrompt,
                    onOpenApprovalInChat = onOpenApprovalInChat,
                    onOpenNode = onOpenNode,
                )
            AgentTreeTab.Messages ->
                agentTreeMessageItems(
                    board = board,
                    suppressLoading = suppressLoading,
                    callbacks = callbacks,
                )
        }
    }
}

@Composable
private fun AgentTreeFeedEffects(
    tab: AgentTreeTab,
    listState: LazyListState,
    messages: List<AgentTreeMessage>,
    followingLatest: Boolean,
    onCancelFollow: () -> Unit,
) {
    BoardFollowEffects(
        active = tab == AgentTreeTab.Messages,
        listState = listState,
        lastKey = messages.lastOrNull()?.let(::agentMessageKey).orEmpty(),
        itemCount = messages.size,
        followingLatest = followingLatest,
        onCancelFollow = onCancelFollow,
    )
}
