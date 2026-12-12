package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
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
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.WatchWhileStarted
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.CardRowHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.ListRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.ValuePickerRow
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.paneCardColor
import com.dzshzx.zeta.ui.components.miuix.textBlock
import com.dzshzx.zeta.ui.components.rememberNow
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.whileStarted
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 面板看全部对话时 scope 用的值。 */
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
    PreferenceGroup(title = Strings.tasksAgentTreeTitle()) {
        conversations.forEach { c ->
            val tree = c.agentTree ?: return@forEach
            val entry = tree.entry
            item(key = "agent-tree:${c.key}") {
                // 组标题已是「多代理执行树」：行标题取主根节点名，没有时回退为对话名（此时副标题不再重复对话名）。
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
                ListRow(
                    title = title,
                    summary = summary.ifBlank { null },
                    endText = endText,
                    endTextColor = statusTextColor(endTone, Color.Unspecified),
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

/** 正在看哪个对话的哪个任务。 */
private data class TaskRef(val conversation: String, val task: String)

/**
 * 面板上盖着的页：[viewing] 是任务详情，[steps] 是子代理查看页，[swarm] 是协同工作板看板，[agentTree] 是多代理执行树看板，[workflow] 是一次工作流。
 */
private class OpenedTask {
    var viewing by mutableStateOf<TaskRef?>(null)
    var steps by mutableStateOf<TaskRef?>(null)
    var swarm by mutableStateOf<String?>(null)
    var agentTree by mutableStateOf<String?>(null)
    var workflow by mutableStateOf<TaskRef?>(null)

    /** 点了对话 [conversation] 的 [task]：子代理直接进它的查看页；还不知道是哪一步发起的（task_started 没到）才看任务详情。 */
    fun open(conversation: String, task: BackgroundTask) {
        val use = task.toolUseId
        if (task.kind == TaskKind.Agent && use != null) steps = TaskRef(conversation, use)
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
    // 单对话页只列普通后台任务：执行树与工作板在聊天抽屉的后台页签里各有入口，这里不再列一遍。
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

/** 后台对话：切到别的对话时还在跑的，和定时任务在后台起的；点一个切过去。 */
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

/** 没有后台任务时的说明；[gone] 是只看一个对话、而它已经收起了。 */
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

/** 一组任务的标题：看全部时是对话名，当前对话注明；只看一个对话时就是它的名字。 */
private fun taskGroupTitle(c: Conversation, all: Boolean, current: Boolean): String =
    if (all && current) Strings.tasksCurrentConversation(c.label()) else c.label()

/** 一个对话的普通后台任务（排除已在执行树根节点呈现的代理），点一个看详情（子代理是它的查看页）。 */
@Composable
private fun ConversationTasksGroup(
    tasks: List<BackgroundTask>,
    title: String,
    footer: String?,
    onOpen: (BackgroundTask) -> Unit,
) {
    PreferenceGroup(title = title, footer = footer) {
        tasks.forEach { task ->
            item(key = task.id) { TaskRow(task, onClick = { onOpen(task) }) }
        }
    }
}

/** 点进一个任务：找到了是它的详情，对话被收起、或任务被清掉了时说明一句。 */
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
        // 对话被收起、或任务被清掉了
        MiuixPage(title = Strings.tasksTitle(), onBack = onBack) {
            item(key = "gone") {
                PreferenceGroup {
                    item { EmptyRow(Strings.tasksGone()) }
                }
            }
        }
        return
    }
    TaskDetail(
        conversation,
        task,
        onBack = onBack,
        onOpenConversation = { onOpenConversation(conversation.openKey) },
    )
}

/** 算“已运行”用的现在：没结束的任务每秒走一次，结束了的用不到（用时按结束时刻算）。 只在显示用时的那一行里调用，免得整页每秒重组。 */
@Composable private fun elapsedNow(task: BackgroundTask): Long = task.endedAt ?: rememberNow()

/**
 * 列表里的一个任务。说明行是种类，第三行单列用时，状态是行尾的短状态词（运行中、已完成、失败），按状态上色 （[taskStateColor]，和详情页「状态」一行一样），扫一眼分得出哪些还在跑。
 */
@Composable
private fun TaskRow(task: BackgroundTask, onClick: () -> Unit) {
    val title =
        remember(task.description, task.command, task.kind, task.agentType, task.type) {
            TaskLabels.title(task)
        }
    ListRow(
        title = title,
        summary = TaskLabels.kind(task),
        summaryMaxLines = 1,
        meta = TaskLabels.elapsed(task, elapsedNow(task)),
        endText = TaskLabels.state(task),
        endTextColor = taskStateColor(task.state),
        onClick = onClick,
    )
}

/** 详情里的“已运行”或“用时”（子代理查看页也用）。 */
@Composable
internal fun ElapsedRow(task: BackgroundTask) {
    ValueRow(
        if (task.running) Strings.tasksElapsedRunning() else Strings.tasksElapsedTook(),
        formatElapsed(task.elapsedMs(elapsedNow(task))),
    )
}

/** 一个任务：说明、状态、命令、输出，运行中可以停掉。子代理平常不进这页（面板里点了直接是它的查看页），进来时是进展和报告。 */
@Composable
private fun TaskDetail(
    conversation: Conversation,
    task: BackgroundTask,
    onBack: () -> Unit,
    onOpenConversation: () -> Unit,
) {
    var confirmStop by remember { mutableStateOf(false) }
    // 详情可见时请核心推输出（变了才推，任务结束后核心读完最后一次就不再问），退后台或关闭时停止订阅；子代理读不了输出，不看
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

/** 停止确认框里的说明：是哪个任务；子代理停下后 Claude 会接着处理。 */
internal fun stopSummary(task: BackgroundTask): String =
    TaskLabels.title(task).clipChars(80, "…") +
        if (task.kind == TaskKind.Agent) "\n" + Strings.tasksStopAgentNote() else ""

/** 任务的概要：说明、状态、用时，子代理还有类型、工具调用、在做什么；所属对话。 运行中最后是停止：输出在下面一直变长，按钮放在最后会被挤着走，点不准，所以放在这组里。 */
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
        item(key = "elapsed") { ElapsedRow(task) }
        if (task.kind == TaskKind.Agent) agentItems(task)
        item(key = "conversation") {
            ValuePickerRow(Strings.tasksConversation(), conversation.label(), onOpenConversation)
        }
        if (task.running) {
            item(key = "stop") { StopTaskRow(task, conversation.isProcessAlive, onStop) }
        }
    }
}

/** 停止一行（后台任务详情、子代理查看页共用）：叫停后到停下之前写「正在停止…」；任务跑在对话的进程里，进程不在（[processAlive] 为 false）就停不了，变灰并写明原因。 */
@Composable
internal fun StopTaskRow(task: BackgroundTask, processAlive: Boolean, onStop: () -> Unit) {
    DangerRow(
        title = if (task.stopping) Strings.tasksStoppingEllipsis() else Strings.tasksStopThis(),
        enabled = !task.stopping && processAlive,
        summary = if (task.stopping || processAlive) null else Strings.tasksStopProcessGone(),
        onClick = onStop,
    )
}

/** 状态的语义：在跑是进行中，失败是出错，完成和别的不上色；列表、详情和子代理查看页（SubagentScreen）都照它上色。 */
internal fun taskStateTone(state: TaskState): StatusTone? =
    when (state) {
        TaskState.Running -> StatusTone.Running
        TaskState.Failed -> StatusTone.Error
        else -> null
    }

/** [taskStateTone] 的颜色，不上色时是 Unspecified（用所在位置的默认颜色）。 */
@Composable
internal fun taskStateColor(state: TaskState): Color =
    statusTextColor(taskStateTone(state), Color.Unspecified)

/** 子代理才有的几行：类型、工具调用次数、（运行中）在做什么。 */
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

/** 出错的原因、命令（子代理是交给它的指令）和结果（子代理是报告），有的才列。 */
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
            // 交给子代理的指令常有几十行，和子代理页一样先收起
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

/** 后台命令、监视器的输出（最多 8 KiB）；还没读到、读不到或还没有输出时说明。 */
private fun LazyListScope.taskOutputItems(output: TaskOutput?, processAlive: Boolean) {
    // 核心推来的已经是去掉控制符的纯文本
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

/** 工作流（Claude Code 的 task_type）：有自己的页面，不当普通后台任务列。 */
private fun isWorkflowTask(task: BackgroundTask): Boolean = task.type == "local_workflow"

/** 排除工作流和已在 `agentTree.roots` 或 `swarm.members` 里登记的代理任务，避免多代理执行树、协同工作板与普通后台任务重复计数或重复展示。 */
internal fun extraBackgroundTasks(conversation: Conversation): List<BackgroundTask> {
    val tasks = conversation.tasks.list.filterNot(::isWorkflowTask)
    if (tasks.isEmpty()) return tasks
    val covered = buildSet {
        conversation.agentTree?.roots?.forEach { root ->
            if (root.id.isNotEmpty()) add(root.id)
        }
        conversation.swarm?.members?.forEach { member ->
            if (member.conversationId.isNotEmpty()) add(member.conversationId)
        }
    }
    if (covered.isEmpty()) return tasks
    return tasks.filter { task ->
        task.id !in covered && (task.toolUseId.isNullOrEmpty() || task.toolUseId !in covered)
    }
}

private fun hasExtraBackgroundTasks(conversation: Conversation): Boolean =
    extraBackgroundTasks(conversation).isNotEmpty()

/** 侧栏「后台运行」入口当前是否可见。 */
internal fun hasBackgroundTasksEntry(conversations: ConversationStore): Boolean {
    if (conversations.parkedConversations.isNotEmpty()) return true
    val live = conversations.liveConversations
    return live.any { c ->
        hasExtraBackgroundTasks(c) ||
            c.workflows.isNotEmpty() ||
            c.swarm?.hasBoard == true ||
            c.agentTree?.hasNonSwarm == true
    }
}

/** 侧栏里的“后台运行”入口：有后台对话或后台任务时出现，点进去看全部对话的。 [count] 是在跑的后台对话和后台任务的个数，为 0 时显示有几个结束了的任务。 */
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
            style = MiuixTheme.textStyles.body2.copy(fontWeight = FontWeight.Medium),
            color = colors.onBackground,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
        )
        Spacer(Modifier.width(8.dp))
        Text(
            text = text,
            style = MiuixTheme.textStyles.footnote1,
            color = colors.onSurfaceVariantSummary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        RowArrow()
    }
}
