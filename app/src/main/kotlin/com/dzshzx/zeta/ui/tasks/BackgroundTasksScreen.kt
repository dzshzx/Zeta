package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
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
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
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
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.WatchWhileStarted
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.agentGroupedRowStatus
import com.dzshzx.zeta.ui.components.agentTimeText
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
        SmallTitle(text = Strings.tasksAgentTreeTitle())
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

private data class TaskRef(val conversation: String, val task: String)

private class OpenedTask {
    var viewing by mutableStateOf<TaskRef?>(null)
    var steps by mutableStateOf<TaskRef?>(null)
    var swarm by mutableStateOf<String?>(null)
    var agentTree by mutableStateOf<String?>(null)
    var workflow by mutableStateOf<TaskRef?>(null)

    /** 点了对话 [conversation] 的 [task]：子代理直接进它的查看页；还不知道是哪一步发起的（task_started 没到）才看任务详情。 */
    fun open(conversation: String, task: BackgroundTask) {
        val use = task.toolUseId
        if (task.kind == TaskKind.Agent && !use.isNullOrBlank()) steps = TaskRef(conversation, use)
        else viewing = TaskRef(conversation, task.id)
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
    val live = conversations.liveConversations
    val all = scope == AllConversations
    val shown = if (all) live else live.filter { it.key == scope }
    val opened =
        remember(task) {
            OpenedTask().apply { if (!all && task != null) viewing = TaskRef(scope, task) }
        }
    val withTasks = shown.mapNotNull { c ->
        extraBackgroundTasks(c).takeIf { it.isNotEmpty() }?.let { c to it }
    }
    val finished = withTasks.any { (_, list) -> list.any { !it.running } }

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
        backgroundTaskPageItems(conversations, shown, withTasks, all, opened, onOpenConversation)
    }

    BackgroundTaskOverlays(live, opened, onOpenConversation)
}

private fun LazyListScope.backgroundTaskPageItems(
    conversations: ConversationStore,
    shown: List<Conversation>,
    withTasks: List<Pair<Conversation, List<BackgroundTask>>>,
    all: Boolean,
    opened: OpenedTask,
    onOpenConversation: (String) -> Unit,
) {
    if (all) {
        item(key = "conversations") { ParkedConversationsGroup(onOpenConversation) }
    }
    val hasBoards = all && backgroundBoardEntryItems(conversations, shown, all = true, opened)
    if (withTasks.isEmpty() && !hasBoards) {
        item(key = "empty") { NoTasksGroup(gone = !all && shown.isEmpty()) }
    }
    withTasks.forEachIndexed { index, (c, tasks) ->
        item(key = "tasks:" + c.key) {
            ConversationTasksGroup(
                tasks = tasks,
                title = taskGroupTitle(c, all, current = c === conversations.current),
                footer = if (index == withTasks.lastIndex) Strings.tasksListFooter() else null,
            ) { task ->
                opened.open(c.key, task)
            }
        }
    }
}

private fun LazyListScope.backgroundBoardEntryItems(
    conversations: ConversationStore,
    shown: List<Conversation>,
    all: Boolean,
    opened: OpenedTask,
): Boolean {
    val workflowConvs = shown.filter { it.workflows.isNotEmpty() }
    if (workflowConvs.isNotEmpty()) {
        item(key = "workflow-entries") {
            WorkflowEntriesGroup(
                conversations = workflowConvs,
                current = conversations.current,
                onOpenWorkflow = { c, run ->
                    focusConversation(conversations, c)
                    opened.workflow = TaskRef(c.key, run)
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
                    focusConversation(conversations, c)
                    opened.agentTree = c.key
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
                    focusConversation(conversations, c)
                    opened.swarm = c.key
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
private fun BackgroundTaskOverlays(
    live: List<Conversation>,
    opened: OpenedTask,
    onOpenConversation: (String) -> Unit,
) {
    SlideInPage(opened.viewing, onBack = { opened.viewing = null }) { ref ->
        TaskPage(
            live = live,
            ref = ref,
            onBack = { opened.viewing = null },
            onOpenConversation = onOpenConversation,
        )
    }

    SlideInPage(opened.steps, onBack = { opened.steps = null }) { ref ->
        SubagentScreen(
            ref.conversation,
            ref.task,
            onBack = { opened.steps = null },
            onOpenConversation = onOpenConversation,
        )
    }

    SlideInPage(opened.workflow, onBack = { opened.workflow = null }) { ref ->
        WorkflowScreen(
            conversationKey = ref.conversation,
            runId = ref.task,
            onBack = { opened.workflow = null },
            onOpenConversation = onOpenConversation,
        )
    }

    SlideInPage(opened.swarm, onBack = { opened.swarm = null }) { convKey ->
        SwarmBoardScreen(
            conversationKey = convKey,
            onBack = { opened.swarm = null },
            onOpenConversation = onOpenConversation,
        )
    }

    SlideInPage(opened.agentTree, onBack = { opened.agentTree = null }) { convKey ->
        AgentTreeBoardScreen(
            conversationKey = convKey,
            onBack = { opened.agentTree = null },
            onOpenConversation = onOpenConversation,
        )
    }
}

@Composable
private fun ParkedConversationsGroup(onOpenConversation: (String) -> Unit) {
    val conversations = LocalConversations.current
    val platform = LocalPlatform.current
    val others = conversations.parkedConversations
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
            SmallTitle(text = title)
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
                val tone = taskStateTone(task.state)
                val status =
                    agentGroupedRowStatus(
                        activeGroup = active,
                        statusCode = task.state.name.lowercase(),
                        statusText = TaskLabels.state(task),
                        ongoing = active,
                        stopping = task.stopping,
                        hasAlert = tone == StatusTone.Error || tone == StatusTone.Warning,
                    )
                AgentListRow(
                    id = task.toolUseId?.ifBlank { null } ?: task.id,
                    title = TaskLabels.title(task),
                    preview =
                        if (active)
                            task.progress.orEmpty().singleLine().ifBlank { TaskLabels.kind(task) }
                        else task.agentType.orEmpty(),
                    trailing = time,
                    modifier = Modifier.padding(vertical = 2.dp),
                    status = status,
                    statusTone = tone.takeUnless { it == StatusTone.Success },
                    onClick = { onOpen(task) },
                )
            }
        }
    }
}

@Composable
private fun TaskPage(
    live: List<Conversation>,
    ref: TaskRef,
    onBack: () -> Unit,
    onOpenConversation: (String) -> Unit,
) {
    val conversation = live.firstOrNull { it.key == ref.conversation }
    val task = conversation?.tasks?.list?.firstOrNull { it.id == ref.task }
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
private fun rememberTaskElapsedNow(task: BackgroundTask): () -> Long {
    val fixed = task.endedAt
    if (fixed != null) return { fixed }
    if (!TaskLabels.hasElapsed(task)) return { 0L }
    val now = rememberNow()
    return { now }
}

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
    if (!TaskLabels.hasElapsed(task)) return
    val now = rememberTaskElapsedNow(task)()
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
        if (task.running) {
            item(key = "stop") { StopTaskRow(task, conversation.isProcessAlive, onStop) }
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

internal fun hasBackgroundTasksEntry(conversations: ConversationStore): Boolean {
    if (conversations.parkedConversations.isNotEmpty()) return true
    val live = conversations.liveConversations
    return live.any { c ->
        extraBackgroundTasks(c).isNotEmpty() ||
            c.workflows.isNotEmpty() ||
            c.swarm?.hasBoard == true ||
            c.agentTree?.hasNonSwarm == true
    }
}

@Composable
fun BackgroundTasksEntry(onOpen: () -> Unit, modifier: Modifier = Modifier) {
    val conversationsStore = LocalConversations.current
    val conversations = conversationsStore.parkedConversations.size
    val live = conversationsStore.liveConversations
    val runningTasks = live.sumOf { it.backgroundTasks }
    val finishedTasks = live.sumOf { c ->
        if (c.tasks.list.any { !it.running }) extraBackgroundTasks(c).count { !it.running } else 0
    }
    val swarmBoards = live.count { it.swarm?.hasBoard == true }
    val treeBoards = live.count { it.agentTree?.hasNonSwarm == true }
    val workflows = live.sumOf { it.workflows.size }
    if (
        conversations == 0 &&
            runningTasks == 0 &&
            finishedTasks == 0 &&
            swarmBoards == 0 &&
            workflows == 0 &&
            treeBoards == 0
    ) {
        return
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
    val colors = MiuixTheme.colorScheme
    val active = conversations > 0 || runningTasks > 0
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .cardSurface(paneCardColor())
                .clickable(onClickLabel = Strings.tasksEntryOpen(), onClick = onOpen)
                .padding(
                    start = CardRowHorizontalPadding,
                    end = CardGroupHorizontalPadding,
                    top = 10.dp,
                    bottom = 10.dp,
                ),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        StatusDot(if (active) StatusTone.Running else StatusTone.Neutral)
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
        SmallNote(text, Modifier.weight(1f), maxLines = 1)
        RowArrow()
    }
}
