package com.dzshzx.zeta.ui.tasks

import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ActiveChatItem
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskOutput
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.core.singleLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.SubagentScreen
import com.dzshzx.zeta.ui.components.AgentListRow
import com.dzshzx.zeta.ui.components.AgentSectionTitle
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSessionList
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.WatchWhileStarted
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.agentTimeText
import com.dzshzx.zeta.ui.components.isSettledVisible
import com.dzshzx.zeta.ui.components.isVisibleOrTransitioning
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.CardRowHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.ListRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.UnavailablePage
import com.dzshzx.zeta.ui.components.miuix.ValuePickerRow
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.paneCardColor
import com.dzshzx.zeta.ui.components.miuix.textBlock
import com.dzshzx.zeta.ui.components.rememberNow
import com.dzshzx.zeta.ui.components.rememberRetainedWhile
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.whileStarted
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.SmallTitle
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

const val AllConversations = "*"

@Composable
private fun WorkflowEntriesGroup(
    conversations: List<Conversation>,
    current: Conversation,
    onOpenWorkflow: (Conversation, String) -> Unit,
) {
    PreferenceGroup(title = Strings.workflowTitle()) {
        conversations.forEach { c ->
            val conversation =
                taskGroupTitle(c, all = true, current = c === current).takeIf {
                    conversations.size > 1
                }
            c.workflows.forEach { run ->
                item(key = "workflow:${c.key}:${run.id}") {
                    ListRow(
                        title = run.title,
                        summary = listOfNotNull(conversation, run.now).joinToString(" · "),
                        onClick = { onOpenWorkflow(c, run.id) },
                    )
                }
            }
        }
    }
}

@Composable
private fun AgentTreeEntriesGroup(
    conversations: List<Conversation>,
    all: Boolean,
    current: Conversation,
    onOpenAgentTree: (Conversation) -> Unit,
) {
    Column {
        SmallTitle(
            text = Strings.tasksAgentTreeTitle(),
            modifier = Modifier.semantics { heading() },
        )
        conversations.forEach { c ->
            val tree = c.agentTree ?: return@forEach
            val entry = tree.entry
            key("agent-tree:${c.key}") {
                val root = entry?.primaryRootTitle?.ifBlank { null }
                val convName = taskGroupTitle(c, all, current = c === current)
                val title = (root ?: convName).singleLine()
                val conversation = convName.takeIf { root != null && all && conversations.size > 1 }
                val summary =
                    listOfNotNull(
                            conversation?.takeIf { it.isNotBlank() },
                            entry?.entrySummary?.takeIf { it.isNotBlank() },
                        )
                        .joinToString(" · ")
                        .singleLine()
                val endText = entry?.entryEndText?.ifBlank { null }
                val endTone = entry?.let { hubBoardTone(it.entryEndTone) }
                val first = tree.roots.firstOrNull { !it.pureSwarm && it.id.isNotBlank() }
                AgentListRow(
                    id = first?.id ?: c.key,
                    title = title,
                    preview = summary,
                    trailing =
                        if (first != null && tree.totalNodes == 1) {
                            agentTimeText(first.startedAt, first.endedAt, first.ongoing)
                        } else "",
                    status = endText.orEmpty(),
                    statusTone = endTone,
                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 2.dp),
                    onClick = { onOpenAgentTree(c) },
                )
            }
        }
    }
}

@Composable
private fun SwarmEntriesGroup(
    conversations: List<Conversation>,
    all: Boolean,
    current: Conversation,
    onOpenSwarm: (Conversation) -> Unit,
) {
    PreferenceGroup(title = Strings.tasksSwarmTitle()) {
        conversations.forEach { c ->
            val swarm = c.swarm ?: return@forEach
            item(key = "swarm:${c.key}") {
                val title = swarm.title.ifBlank { c.label() }.singleLine()
                val conversation =
                    if (all && conversations.size > 1) {
                        taskGroupTitle(c, all = true, current = c === current)
                    } else {
                        null
                    }
                val summary = swarmEntrySummary(swarm, conversation, c.isProcessAlive).singleLine()
                val alertText =
                    swarm.alertCount.takeIf { it > 0 }?.let { Strings.tasksStripSwarmAlerts(it) }
                ListRow(
                    title = title,
                    summary = summary.ifBlank { null },
                    endText = alertText,
                    endTextColor = statusTextColor(StatusTone.Warning),
                    onClick = { onOpenSwarm(c) },
                )
            }
        }
    }
}

internal fun Conversation.label(): String = title.ifBlank { Strings.tasksUntitled() }

internal sealed interface TaskSubPage {
    data class Task(val conversation: String, val task: String) : TaskSubPage

    data class Subagent(val conversation: String, val toolUseId: String) : TaskSubPage

    data class Workflow(val conversation: String, val runId: String) : TaskSubPage

    data class Swarm(val conversation: String) : TaskSubPage

    data class AgentTree(val conversation: String) : TaskSubPage
}

internal class TaskSubPageHostState(initial: TaskSubPage? = null) {
    var current by mutableStateOf(initial)
        private set

    fun open(target: TaskSubPage): Boolean {
        if (current != null) return false
        current = target
        return true
    }

    /** 点了对话 [conversation] 的 [task]：子代理直接进它的查看页；还不知道是哪一步发起的（task_started 没到）才看任务详情。 */
    fun openTask(conversation: String, task: BackgroundTask): Boolean {
        val use = task.toolUseId
        val target =
            if (task.kind == TaskKind.Agent && !use.isNullOrBlank()) {
                TaskSubPage.Subagent(conversation, use)
            } else {
                TaskSubPage.Task(conversation, task.id)
            }
        return open(target)
    }

    fun close() {
        current = null
    }
}

/**
 * 后台任务面板。[scope] 是对话的 key 时只看这个对话的（聊天页的后台任务条点进来）； 是 [AllConversations] 时看全部：Zeta
 * 的后台对话，和每个还开着的对话的后台任务（侧栏入口）。 [onOpenConversation] 切到那个对话并回到聊天页。
 */
@Composable
fun BackgroundTasksScreen(
    scope: String,
    onBack: () -> Unit,
    task: String? = null,
    onOpenConversation: (String) -> Unit,
) {
    val conversations = LocalConversations.current
    val sessionList = LocalSessionList.current
    val live = conversations.liveConversations
    val all = scope == AllConversations
    val shown = if (all) live else live.filter { it.key == scope }
    val opened =
        remember(scope, task) {
            TaskSubPageHostState(
                initial = if (!all && task != null) TaskSubPage.Task(scope, task) else null,
            )
        }
    val subPageTransition = remember(opened) { MutableTransitionState(opened.current != null) }
    subPageTransition.targetState = opened.current != null
    var subPageScrubbing by remember(opened) { mutableStateOf(false) }
    val withTasks = shown.mapNotNull { c ->
        extraBackgroundTasks(c).takeIf { it.isNotEmpty() }?.let { c to it }
    }
    val finished = withTasks.any { (_, list) -> list.any { !it.running } }

    Box(Modifier.fillMaxSize()) {
        ProvidePageOcclusion(
            occluded = {
                opened.current != null && subPageTransition.isSettledVisible && !subPageScrubbing
            },
            isolateNavigation = {
                opened.current != null || subPageTransition.isVisibleOrTransitioning
            },
        ) {
            MiuixPage(
                title = Strings.tasksTitle(),
                onBack = onBack,
                actions = {
                    if (finished)
                        IconActionButton(
                            icon = MiuixSymbolIcons.Clear,
                            contentDescription = Strings.tasksClearFinished(),
                            onClick = { shown.forEach { it.tasks.clearFinished() } },
                        )
                },
            ) {
                backgroundTaskPageItems(
                    conversations = conversations,
                    sessionList = sessionList,
                    shown = shown,
                    withTasks = withTasks,
                    all = all,
                    opened = opened,
                    onBack = onBack,
                    onOpenConversation = onOpenConversation,
                )
            }
        }

        BackgroundTaskOverlay(
            live = live,
            subPage = opened.current,
            transition = subPageTransition,
            onClose = opened::close,
            onBackScrubChange = { subPageScrubbing = it },
            onOpenConversation = onOpenConversation,
        )
    }
}

private fun LazyListScope.backgroundTaskPageItems(
    conversations: ConversationStore,
    sessionList: SessionList,
    shown: List<Conversation>,
    withTasks: List<Pair<Conversation, List<BackgroundTask>>>,
    all: Boolean,
    opened: TaskSubPageHostState,
    onBack: () -> Unit,
    onOpenConversation: (String) -> Unit,
) {
    val activeChats = if (all) sessionList.activeChats else emptyList()
    if (all) {
        if (activeChats.isNotEmpty()) {
            todoCenterItems(
                activeChats = activeChats,
                conversations = conversations,
                sessionList = sessionList,
                opened = opened,
                onBack = onBack,
                onOpenConversation = onOpenConversation,
            )
            val extraParked =
                conversations.parkedConversations.filterNot { c ->
                    activeChats.any {
                        it.backend == c.backend &&
                            (it.id == c.openKey || (c.sessionId != null && it.id == c.sessionId))
                    }
                }
            if (extraParked.isNotEmpty()) {
                item(key = "conversations") {
                    ParkedConversationsGroup(onOpenConversation, extraParked)
                }
            }
        } else {
            item(key = "conversations") { ParkedConversationsGroup(onOpenConversation) }
        }
    }
    val hasBoards = all && backgroundBoardEntryItems(conversations, shown, all = true, opened)
    if (withTasks.isEmpty() && !hasBoards && activeChats.isEmpty()) {
        item(key = "empty") { NoTasksGroup(gone = !all && shown.isEmpty()) }
    }
    withTasks.forEachIndexed { index, (c, tasks) ->
        item(key = "tasks:" + c.key) {
            ConversationTasksGroup(
                tasks = tasks,
                title = taskGroupTitle(c, all, current = c === conversations.current),
                footer = if (index == withTasks.lastIndex) Strings.tasksListFooter() else null,
            ) { task ->
                if (opened.current == null) {
                    // 任务页只跟着当前对话刷新
                    focusConversation(conversations, c)
                    opened.openTask(c.key, task)
                }
            }
        }
    }
}

private fun LazyListScope.backgroundBoardEntryItems(
    conversations: ConversationStore,
    shown: List<Conversation>,
    all: Boolean,
    opened: TaskSubPageHostState,
): Boolean {
    val workflowConvs = shown.filter { it.workflows.isNotEmpty() }
    if (workflowConvs.isNotEmpty()) {
        item(key = "workflow-entries") {
            WorkflowEntriesGroup(
                conversations = workflowConvs,
                current = conversations.current,
                onOpenWorkflow = { c, run ->
                    if (opened.current == null) {
                        focusConversation(conversations, c)
                        opened.open(TaskSubPage.Workflow(c.key, run))
                    }
                },
            )
        }
    }
    val treeConvs = shown.filter { it.agentTree?.hasNonSwarm == true }
    if (treeConvs.isNotEmpty()) {
        item(key = "agent-tree-entries") {
            AgentTreeEntriesGroup(
                conversations = treeConvs,
                all = all,
                current = conversations.current,
                onOpenAgentTree = { c ->
                    if (opened.current == null) {
                        focusConversation(conversations, c)
                        opened.open(TaskSubPage.AgentTree(c.key))
                    }
                },
            )
        }
    }
    val swarmConvs = shown.filter { it.swarm?.hasBoard == true }
    if (swarmConvs.isNotEmpty()) {
        item(key = "swarm-entries") {
            SwarmEntriesGroup(
                conversations = swarmConvs,
                all = all,
                current = conversations.current,
                onOpenSwarm = { c ->
                    if (opened.current == null) {
                        focusConversation(conversations, c)
                        opened.open(TaskSubPage.Swarm(c.key))
                    }
                },
            )
        }
    }
    return workflowConvs.isNotEmpty() || treeConvs.isNotEmpty() || swarmConvs.isNotEmpty()
}

private fun focusConversation(conversations: ConversationStore, c: Conversation) {
    if (c !== conversations.current) conversations.openConversation(c.openKey)
}

@Composable
private fun BackgroundTaskOverlay(
    live: List<Conversation>,
    subPage: TaskSubPage?,
    transition: MutableTransitionState<Boolean>,
    onClose: () -> Unit,
    onBackScrubChange: (Boolean) -> Unit,
    onOpenConversation: (String) -> Unit,
) {
    val shown =
        rememberRetainedWhile(
            value = subPage,
            keepWhenNull = transition.isVisibleOrTransitioning,
        )
    SlideInPage(
        state = transition,
        onBack = onClose,
        onBackScrubChange = onBackScrubChange,
    ) {
        shown?.let { target ->
            key(target) {
                when (target) {
                    is TaskSubPage.Task ->
                        TaskPage(
                            live = live,
                            subPage = target,
                            onBack = onClose,
                            onOpenConversation = onOpenConversation,
                        )
                    is TaskSubPage.Subagent ->
                        SubagentScreen(
                            target.conversation,
                            target.toolUseId,
                            onBack = onClose,
                            onOpenConversation = onOpenConversation,
                        )
                    is TaskSubPage.Workflow ->
                        WorkflowScreen(
                            conversationKey = target.conversation,
                            runId = target.runId,
                            onBack = onClose,
                            onOpenConversation = onOpenConversation,
                        )
                    is TaskSubPage.Swarm ->
                        SwarmBoardScreen(
                            conversationKey = target.conversation,
                            onBack = onClose,
                            onOpenConversation = onOpenConversation,
                        )
                    is TaskSubPage.AgentTree ->
                        AgentTreeBoardScreen(
                            conversationKey = target.conversation,
                            onBack = onClose,
                            onOpenConversation = onOpenConversation,
                        )
                }
            }
        }
    }
}

private fun todoItemSummary(
    entry: ActiveChatItem,
    label: String,
    detail: String? = null,
): String =
    listOfNotNull(
            entry.device.takeIf { it.isNotBlank() },
            Harnesses.title(entry.harness),
            label,
            detail?.takeIf { it.isNotBlank() },
        )
        .joinToString(" · ")
        .singleLine()

private fun LazyListScope.todoCenterItems(
    activeChats: List<ActiveChatItem>,
    conversations: ConversationStore,
    sessionList: SessionList,
    opened: TaskSubPageHostState,
    onBack: () -> Unit,
    onOpenConversation: (String) -> Unit,
) {
    val pending = ArrayList<ActiveChatItem>()
    val swarmAlerts = ArrayList<ActiveChatItem>()
    val running = ArrayList<ActiveChatItem>()
    val unread = ArrayList<ActiveChatItem>()
    for (item in activeChats) {
        when {
            item.needsApproval -> pending.add(item)
            item.hasSwarmAlert -> swarmAlerts.add(item)
            item.unread -> unread.add(item)
            else -> running.add(item)
        }
    }

    fun openItem(item: ActiveChatItem, openSwarmIfCurrent: Boolean = false) {
        if (item.unread) {
            sessionList.markSeen(item.backend, item.id)
        }
        if (item.current) {
            if (openSwarmIfCurrent && conversations.current.swarm?.hasBoard == true) {
                opened.open(TaskSubPage.Swarm(conversations.current.key))
            } else {
                onBack()
            }
            return
        }
        val listed =
            sessionList.sessions.firstOrNull { it.backend == item.backend && it.id == item.id }
        if (listed != null) {
            conversations.open(listed)
            onBack()
            return
        }
        val parked =
            conversations.parkedConversations.firstOrNull {
                it.backend == item.backend &&
                    (it.openKey == item.id || (it.sessionId != null && it.sessionId == item.id))
            }
        if (parked != null) {
            conversations.openConversation(parked.openKey)
            onBack()
            return
        }
        if (item.backend.isNotEmpty() && item.id.isNotEmpty()) {
            val started =
                sessionList.lookup(item.id, backend = item.backend) { found ->
                    conversations.open(found)
                    onBack()
                }
            if (started) return
        }
        if (item.id.isNotEmpty()) {
            onOpenConversation(item.id)
        } else {
            onBack()
        }
    }

    fun todoListGroup(
        key: String,
        title: String,
        rowKeyPrefix: String,
        entries: List<ActiveChatItem>,
        footer: String? = null,
        openSwarmIfCurrent: Boolean = false,
        summaryOf: (ActiveChatItem) -> String,
    ) {
        if (entries.isEmpty()) return
        item(key = key) {
            PreferenceGroup(title = title, footer = footer) {
                entries.forEach { entry ->
                    item(key = "$rowKeyPrefix:${entry.key}") {
                        val rowTitle =
                            if (entry.current) Strings.tasksCurrentConversation(entry.title)
                            else entry.title
                        ListRow(
                            title = rowTitle.singleLine(),
                            summary = summaryOf(entry),
                            onClick = { openItem(entry, openSwarmIfCurrent) },
                        )
                    }
                }
            }
        }
    }

    todoListGroup(
        key = "todo-pending",
        title = Strings.todoCenterPendingGroup(pending.size),
        rowKeyPrefix = "pending",
        entries = pending,
    ) { entry ->
        val state =
            TaskLabels.conversation(
                busy = entry.activity == SessionStatus.Activity.Answering,
                waiting = true,
                tasks = entry.tasks,
                schedule = null,
            )
        todoItemSummary(entry, state, entry.pendingSummary)
    }
    todoListGroup(
        key = "todo-swarm",
        title = Strings.todoCenterSwarmGroup(swarmAlerts.size),
        rowKeyPrefix = "swarm",
        entries = swarmAlerts,
        openSwarmIfCurrent = true,
    ) { entry ->
        todoItemSummary(entry, swarmAlertLabel(entry.swarmAlertKind), entry.swarmAlertDetail)
    }
    todoListGroup(
        key = "todo-active",
        title = Strings.todoCenterActiveGroup(running.size),
        rowKeyPrefix = "active",
        entries = running,
        footer = if (unread.isEmpty()) Strings.tasksConversationsFooter() else null,
    ) { entry ->
        val state =
            TaskLabels.conversation(
                busy = entry.activity == SessionStatus.Activity.Answering,
                waiting = false,
                tasks = entry.tasks,
                schedule = null,
            )
        todoItemSummary(entry, state)
    }
    if (unread.isNotEmpty()) {
        item(key = "todo-unread") {
            PreferenceGroup(
                title = Strings.todoCenterUnreadGroup(unread.size),
                footer = Strings.tasksConversationsFooter(),
            ) {
                unread.forEach { entry ->
                    item(key = "unread:${entry.key}") {
                        val statusLabel =
                            if (entry.isUnreadFailed) Strings.todoCenterUnreadFailed()
                            else Strings.todoCenterUnreadDone()
                        val summary =
                            todoItemSummary(
                                entry,
                                statusLabel,
                                entry.unreadPreview.takeIf { it.isNotBlank() }?.clipChars(80, "…"),
                            )
                        Row(
                            modifier =
                                Modifier.fillMaxWidth()
                                    .clickable(role = Role.Button) { openItem(entry) }
                                    .padding(
                                        start = CardRowHorizontalPadding,
                                        end = 8.dp,
                                        top = 12.dp,
                                        bottom = 12.dp,
                                    ),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            StatusDot(
                                if (entry.isUnreadFailed) StatusTone.Error else StatusTone.Success,
                            )
                            Spacer(Modifier.width(10.dp))
                            Column(Modifier.weight(1f)) {
                                Text(
                                    text = entry.title.singleLine(),
                                    style = MiuixTheme.textStyles.body1,
                                    color = MiuixTheme.colorScheme.onBackground,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                Text(
                                    text = summary,
                                    style = MiuixTheme.textStyles.body2,
                                    color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            IconActionButton(
                                icon = MiuixSymbolIcons.Ok,
                                contentDescription = Strings.todoCenterMarkRead(),
                                onClick = { sessionList.markSeen(entry.backend, entry.id) },
                            )
                        }
                    }
                }
            }
        }
    }
}

private fun swarmAlertLabel(kind: String): String =
    when (kind) {
        "stuck" -> Strings.todoCenterSwarmStuck()
        "question" -> Strings.todoCenterSwarmQuestion()
        "quota" -> Strings.todoCenterSwarmQuota()
        else -> Strings.todoCenterSwarmError()
    }

@Composable
private fun ParkedConversationsGroup(
    onOpenConversation: (String) -> Unit,
    overrideOthers: List<Conversation>? = null,
) {
    val conversations = LocalConversations.current
    val platform = LocalPlatform.current
    val others = overrideOthers ?: conversations.parkedConversations
    PreferenceGroup(
        title = Strings.tasksParkedGroup(others.size),
        footer = Strings.tasksConversationsFooter(),
    ) {
        if (others.isEmpty()) item { EmptyRow(Strings.tasksNoParked()) }
        others.forEach { c ->
            item(key = c.key) {
                val baseSummary =
                    TaskLabels.conversation(
                        c.busy,
                        c.pending != null,
                        c.backgroundTasks,
                        platform.unattendedName(c),
                    )
                val summary = "${com.dzshzx.zeta.core.Harnesses.title(c.harness)} · $baseSummary"
                ListRow(
                    title = c.label().singleLine(),
                    summary = summary.singleLine(),
                    onClick = { onOpenConversation(c.openKey) },
                )
            }
        }
    }
}

@Composable
private fun NoTasksGroup(gone: Boolean) {
    PreferenceGroup(footer = Strings.tasksListFooter()) {
        item {
            EmptyRow(
                if (gone) Strings.tasksConversationGone() else Strings.tasksNone(),
                Strings.tasksNoneSummary(),
            )
        }
    }
}

private fun taskGroupTitle(c: Conversation, all: Boolean, current: Boolean): String =
    if (all && current) Strings.tasksCurrentConversation(c.label()) else c.label()

@Composable
private fun ConversationTasksGroup(
    tasks: List<BackgroundTask>,
    title: String,
    footer: String?,
    onOpen: (BackgroundTask) -> Unit,
) {
    val (agents, other) = tasks.partition { it.kind == TaskKind.Agent }
    Column {
        if (agents.isNotEmpty()) {
            SmallTitle(text = title, modifier = Modifier.semantics { heading() })
            val (active, ended) = agents.partition { it.running }
            Column(Modifier.padding(horizontal = 12.dp)) {
                if (active.isNotEmpty()) BackgroundAgentGroup(active, true, onOpen)
                if (ended.isNotEmpty()) BackgroundAgentGroup(ended, false, onOpen)
            }
        }
        if (other.isNotEmpty()) {
            PreferenceGroup(title = title.takeIf { agents.isEmpty() }, footer = footer) {
                other.forEach { task ->
                    item(key = task.id) { TaskRow(task, onClick = { onOpen(task) }) }
                }
            }
        } else if (footer != null) {
            FooterHint(footer)
        }
    }
}

@Composable
private fun BackgroundAgentGroup(
    tasks: List<BackgroundTask>,
    active: Boolean,
    onOpen: (BackgroundTask) -> Unit,
) {
    Column(Modifier.padding(bottom = 16.dp)) {
        AgentSectionTitle(active = active, count = tasks.size)
        tasks.forEach { task ->
            key(task.id) {
                val time = agentTimeText(task.startedAt, task.endedAt ?: 0, active)
                AgentListRow(
                    id = task.toolUseId?.ifBlank { null } ?: task.id,
                    title = TaskLabels.title(task),
                    preview =
                        if (active)
                            task.progress.orEmpty().singleLine().ifBlank { TaskLabels.kind(task) }
                        else task.agentType.orEmpty(),
                    trailing = time,
                    modifier = Modifier.padding(vertical = 2.dp),
                    status = TaskLabels.groupState(task),
                    statusTone = taskStateTone(task.state),
                    onClick = { onOpen(task) },
                )
            }
        }
    }
}

@Composable
private fun TaskPage(
    live: List<Conversation>,
    subPage: TaskSubPage.Task,
    onBack: () -> Unit,
    onOpenConversation: (String) -> Unit,
) {
    val conversation = live.firstOrNull { it.key == subPage.conversation }
    val task = conversation?.tasks?.list?.firstOrNull { it.id == subPage.task }
    if (conversation == null || task == null) {
        UnavailablePage(Strings.tasksTitle(), Strings.tasksGone(), onBack)
        return
    }
    TaskDetail(
        conversation,
        task,
        onBack = onBack,
        onOpenConversation = { onOpenConversation(conversation.openKey) },
    )
}

@Composable
private fun rememberTaskElapsedNow(task: BackgroundTask): Long =
    if (task.endedAt == null && TaskLabels.hasElapsed(task)) rememberNow() else 0L

@Composable
private fun TaskRow(task: BackgroundTask, onClick: () -> Unit) {
    val title =
        remember(task.description, task.command, task.kind, task.agentType, task.type) {
            TaskLabels.title(task)
        }
    val now = rememberTaskElapsedNow(task)
    ListRow(
        title = title,
        summary = TaskLabels.kind(task),
        summaryMaxLines = 1,
        meta = TaskLabels.elapsedOrNull(task, now),
        endText = TaskLabels.state(task),
        endTextColor = taskStateColor(task.state),
        onClick = onClick,
    )
}

@Composable
internal fun ElapsedRow(task: BackgroundTask) {
    val now = rememberTaskElapsedNow(task)
    ValueRow(
        if (task.running) Strings.tasksElapsedRunning() else Strings.tasksElapsedTook(),
        formatElapsed(task.elapsedMs(now)),
    )
}

@Composable
private fun TaskDetail(
    conversation: Conversation,
    task: BackgroundTask,
    onBack: () -> Unit,
    onOpenConversation: () -> Unit,
) {
    var confirmStop by remember { mutableStateOf(false) }
    if (task.readable) {
        WatchWhileStarted(
            conversation,
            task.id,
            onStart = { conversation.watchTaskOutput(task.id, true) },
            onStop = { conversation.watchTaskOutput(task.id, false) },
        )
    }
    val output = whileStarted { conversation.tasks.outputs[task.id] }
    MiuixPage(
        title = TaskLabels.page(task),
        onBack = onBack,
        dialogs = {
            ConfirmDialog(
                show = confirmStop,
                title = Strings.tasksStopConfirm(),
                summary = stopSummary(task),
                confirmText = Strings.tasksStop(),
                destructive = true,
                onConfirm = {
                    confirmStop = false
                    conversation.stopTask(task.id)
                },
                onDismissRequest = { confirmStop = false },
            )
        },
    ) {
        item(key = "info") {
            TaskInfoGroup(conversation, task, onOpenConversation) {
                confirmStop = true
            }
        }
        taskTextItems(task)
        if (task.readable) {
            taskOutputItems(output, conversation.isProcessAlive)
        }
    }
}

internal fun stopSummary(task: BackgroundTask): String =
    TaskLabels.title(task).clipChars(80, "…") +
        if (task.kind == TaskKind.Agent) "\n" + Strings.tasksStopAgentNote() else ""

@Composable
private fun TaskInfoGroup(
    conversation: Conversation,
    task: BackgroundTask,
    onOpenConversation: () -> Unit,
    onStop: () -> Unit,
) {
    PreferenceGroup {
        item(key = "title") {
            val command = task.command?.trim()
            val repeatsCommand =
                !command.isNullOrEmpty() &&
                    (task.description.isBlank() || task.description.trim() == command)
            if (repeatsCommand) {
                ListRow(title = TaskLabels.title(task), titleMaxLines = 2, showArrow = false)
            } else {
                BasicComponent(title = task.description.trim().ifBlank { TaskLabels.title(task) })
            }
        }
        item(key = "state") {
            ValueRow(
                Strings.tasksState(),
                TaskLabels.state(task),
                color = taskStateColor(task.state),
            )
        }
        if (TaskLabels.hasElapsed(task)) {
            item(key = "elapsed") { ElapsedRow(task) }
        }
        if (task.kind == TaskKind.Agent) agentItems(task)
        item(key = "conversation") {
            ValuePickerRow(Strings.tasksConversation(), conversation.label(), onOpenConversation)
        }
        if (
            task.running &&
                (task.kind != TaskKind.Agent ||
                    task.stopping ||
                    conversation.canStopSubagent(task.id, task.toolUseId) ||
                    conversation.hasAgentControl)
        ) {
            val stopEnabled =
                if (task.kind == TaskKind.Agent) {
                    conversation.canStopSubagent(task.id, task.toolUseId)
                } else {
                    conversation.isProcessAlive
                }
            item(key = "stop") { StopTaskRow(task, stopEnabled, onStop) }
        }
    }
}

@Composable
internal fun StopTaskRow(task: BackgroundTask, processAlive: Boolean, onStop: () -> Unit) {
    DangerRow(
        title = if (task.stopping) Strings.tasksStoppingEllipsis() else Strings.tasksStopThis(),
        enabled = !task.stopping && processAlive,
        summary = if (task.stopping || processAlive) null else Strings.tasksStopProcessGone(),
        onClick = onStop,
    )
}

internal fun taskStateTone(state: TaskState): StatusTone? =
    when (state) {
        TaskState.Running -> StatusTone.Running
        TaskState.Failed -> StatusTone.Error
        else -> null
    }

@Composable
internal fun taskStateColor(state: TaskState): Color =
    statusTextColor(taskStateTone(state), Color.Unspecified)

private fun PreferenceGroupScope.agentItems(task: BackgroundTask) {
    task.agentType?.let { type ->
        item(key = "agent") { ValueRow(Strings.tasksAgentType(), type) }
    }
    task.toolUses?.let { uses ->
        item(key = "tools") { ValueRow(Strings.tasksToolUses(), Strings.tasksToolUsesCount(uses)) }
    }
    if (task.running)
        task.progress?.let { progress ->
            item(key = "progress") {
                BasicComponent(title = Strings.tasksProgress(), summary = progress)
            }
        }
}

private fun LazyListScope.taskTextItems(task: BackgroundTask) {
    val agent = task.kind == TaskKind.Agent
    task.error?.let { error ->
        textBlock("error", error, title = Strings.tasksError())
    }
    task.command?.let { command ->
        textBlock(
            "command",
            command,
            title = if (agent) Strings.tasksAgentPrompt() else Strings.tasksCommand(),
            mono = !agent,
            collapsible = agent,
        )
    }
    task.summary?.let { summary ->
        textBlock(
            "summary",
            summary,
            title = if (agent) Strings.tasksReport() else Strings.tasksResult(),
        )
    }
}

private fun LazyListScope.taskOutputItems(output: TaskOutput?, processAlive: Boolean) {
    val text = output?.text?.trimEnd()
    textBlock(
        "output",
        outputText(output, text, processAlive),
        title =
            output
                ?.takeIf { it.error == null }
                ?.let { TaskLabels.outputHeader(it.totalBytes, it.truncated) }
                ?: Strings.tasksOutput(),
        mono = output?.error == null && !text.isNullOrEmpty(),
    )
}

private fun outputText(output: TaskOutput?, text: String?, processAlive: Boolean): String =
    when {
        output == null ->
            if (processAlive) Strings.tasksOutputLoading() else Strings.tasksOutputProcessGone()
        output.error != null -> Strings.tasksOutputFailed(output.errorSaid().orEmpty())
        text.isNullOrEmpty() -> Strings.tasksOutputEmpty()
        else -> text
    }

internal fun extraBackgroundTasks(conversation: Conversation): List<BackgroundTask> {
    val ids = conversation.background.extra
    return conversation.tasks.list.filter { it.id in ids }
}

internal fun hasBackgroundTasksEntry(
    conversations: ConversationStore,
    sessionList: SessionList? = null,
): Boolean {
    if (
        sessionList != null &&
            (sessionList.activeChats.isNotEmpty() || sessionList.activeChatCounts.total > 0)
    ) {
        return true
    }
    if (conversations.parkedConversations.isNotEmpty()) return true
    val live = conversations.liveConversations
    return live.any { c ->
        extraBackgroundTasks(c).isNotEmpty() ||
            c.workflows.isNotEmpty() ||
            c.swarm?.hasBoard == true ||
            c.agentTree?.hasNonSwarm == true
    }
}

private data class BackgroundTasksEntryModel(
    val text: String,
    val dotTone: StatusTone,
)

private class RetainedBackgroundTasksEntry(
    var model: BackgroundTasksEntryModel? = null,
)

@Composable
fun BackgroundTasksEntry(
    onOpen: () -> Unit,
    modifier: Modifier = Modifier,
    frozen: Boolean = false,
) {
    val sessionList = LocalSessionList.current
    val conversationsStore = LocalConversations.current
    val retained = remember { RetainedBackgroundTasksEntry() }
    val model =
        if (frozen) {
            retained.model
        } else {
            computeBackgroundTasksEntryModel(sessionList, conversationsStore).also {
                retained.model = it
            }
        } ?: return
    val colors = MiuixTheme.colorScheme
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .cardSurface(paneCardColor())
                .clickable(
                    enabled = !frozen,
                    role = Role.Button,
                    onClickLabel = Strings.tasksEntryOpen(),
                    onClick = onOpen,
                )
                .padding(
                    start = CardRowHorizontalPadding,
                    end = CardGroupHorizontalPadding,
                    top = 10.dp,
                    bottom = 10.dp,
                ),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        StatusDot(model.dotTone)
        Spacer(Modifier.width(10.dp))
        Text(
            text = Strings.tasksEntry(),
            style = MiuixTheme.textStyles.body2.copy(fontWeight = ZetaFontWeight.ItemTitle),
            color = colors.onBackground,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
        )
        Spacer(Modifier.width(8.dp))
        SmallNote(model.text, Modifier.weight(1f), maxLines = 1)
        RowArrow()
    }
}

@Composable
private fun computeBackgroundTasksEntryModel(
    sessionList: SessionList,
    conversationsStore: ConversationStore,
): BackgroundTasksEntryModel? {
    val counts = sessionList.activeChatCounts
    val hubActiveTotal = counts.total
    val live = conversationsStore.liveConversations
    val runningTasks = live.sumOf { it.backgroundTasks }
    val finishedTasks = live.sumOf { c ->
        if (c.tasks.list.any { !it.running }) extraBackgroundTasks(c).count { !it.running } else 0
    }
    val swarmBoards = live.count { it.swarm?.hasBoard == true }
    val treeBoards = live.count { it.agentTree?.hasNonSwarm == true }
    val workflows = live.sumOf { it.workflows.size }
    if (hubActiveTotal > 0) {
        val activeCount = counts.answering + counts.background
        val activeChats = sessionList.activeChats
        val extraParked =
            conversationsStore.parkedConversations.count { c ->
                activeChats.none {
                    it.backend == c.backend &&
                        (it.id == c.openKey || (c.sessionId != null && it.id == c.sessionId))
                }
            }
        val showLocalRunning = activeCount == 0 && runningTasks > 0
        val showLocalIdle = activeCount == 0 && runningTasks == 0
        val text =
            listOfNotNull(
                    counts.waiting.takeIf { it > 0 }?.let { Strings.todoCenterEntryWaiting(it) },
                    counts.swarmAlerts.takeIf { it > 0 }?.let { Strings.todoCenterEntrySwarm(it) },
                    (activeCount + extraParked)
                        .takeIf { it > 0 }
                        ?.let { Strings.tasksEntryConversations(it) },
                    runningTasks.takeIf { showLocalRunning }?.let { Strings.tasksEntryRunning(it) },
                    workflows
                        .takeIf { showLocalIdle && it > 0 }
                        ?.let { Strings.tasksEntryWorkflow(it) },
                    treeBoards
                        .takeIf { showLocalIdle && it > 0 }
                        ?.let { Strings.tasksEntryAgentTree(it) },
                    swarmBoards
                        .takeIf { showLocalIdle && it > 0 }
                        ?.let { Strings.tasksEntrySwarm(it) },
                    finishedTasks
                        .takeIf { showLocalIdle && it > 0 }
                        ?.let { Strings.tasksEntryFinished(it) },
                    counts.unreadFailed
                        .takeIf { it > 0 }
                        ?.let { Strings.todoCenterEntryUnreadError(it) },
                    counts.unreadDone.takeIf { it > 0 }?.let { Strings.todoCenterEntryUnread(it) },
                )
                .joinToString(" · ")
        val dotTone =
            when {
                counts.unreadFailed > 0 -> StatusTone.Error
                counts.waiting > 0 || counts.swarmAlerts > 0 -> StatusTone.Warning
                activeCount > 0 || extraParked > 0 || runningTasks > 0 -> StatusTone.Running
                counts.unreadDone > 0 -> StatusTone.Success
                else -> StatusTone.Neutral
            }
        return BackgroundTasksEntryModel(text = text, dotTone = dotTone)
    }
    val conversations = conversationsStore.parkedConversations.size
    if (
        conversations == 0 &&
            runningTasks == 0 &&
            finishedTasks == 0 &&
            swarmBoards == 0 &&
            workflows == 0 &&
            treeBoards == 0
    ) {
        return null
    }
    val text =
        listOfNotNull(
                conversations.takeIf { it > 0 }?.let { Strings.tasksEntryConversations(it) },
                runningTasks.takeIf { it > 0 }?.let { Strings.tasksEntryRunning(it) },
                workflows
                    .takeIf { it > 0 && runningTasks == 0 }
                    ?.let { Strings.tasksEntryWorkflow(it) },
                treeBoards
                    .takeIf { it > 0 && runningTasks == 0 }
                    ?.let { Strings.tasksEntryAgentTree(it) },
                swarmBoards
                    .takeIf { it > 0 && runningTasks == 0 }
                    ?.let { Strings.tasksEntrySwarm(it) },
                finishedTasks
                    .takeIf { it > 0 && runningTasks == 0 }
                    ?.let { Strings.tasksEntryFinished(it) },
            )
            .joinToString(" · ")
    val dotTone =
        if (conversations > 0 || runningTasks > 0) StatusTone.Running else StatusTone.Neutral
    return BackgroundTasksEntryModel(text = text, dotTone = dotTone)
}
