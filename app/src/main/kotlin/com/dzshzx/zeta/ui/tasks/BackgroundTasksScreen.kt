package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskOutput
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.conv.SwarmMember
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.conv.memberStatus
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.core.singleLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.SubagentScreen
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.CardRowHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.ChatStrip
import com.dzshzx.zeta.ui.components.miuix.ChatStripStatusLines
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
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
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 面板看全部对话时 scope 用的值。 */
const val AllConversations = "*"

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
                val summary = swarmEntrySummary(swarm, conversation).singleLine()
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

/** 面板上盖着的页：[viewing] 是任务详情，[steps] 是子代理查看页，[swarm] 是协同工作板看板。 */
private class OpenedTask {
    var viewing by mutableStateOf<TaskRef?>(null)
    var steps by mutableStateOf<TaskRef?>(null)
    var swarm by mutableStateOf<String?>(null)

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
    onOpenConversation: (String) -> Unit,
) {
    val conversations = LocalConversations.current
    val live = conversations.liveConversations
    val all = scope == AllConversations
    val shown = if (all) live else live.filter { it.key == scope }
    val opened = remember { OpenedTask() }
    val finished = shown.any { c -> c.tasks.list.any { !it.running } }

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
        backgroundTaskPageItems(conversations, shown, all, opened, onOpenConversation)
    }

    BackgroundTaskOverlays(live, opened, onOpenConversation)
}

private fun LazyListScope.backgroundTaskPageItems(
    conversations: ConversationStore,
    shown: List<Conversation>,
    all: Boolean,
    opened: OpenedTask,
    onOpenConversation: (String) -> Unit,
) {
    if (all) {
        item(key = "conversations") { ParkedConversationsGroup(onOpenConversation) }
    }
    val swarmConvs = shown.filter { it.swarm?.hasBoard == true }
    if (swarmConvs.isNotEmpty()) {
        item(key = "swarm-entries") {
            SwarmEntriesGroup(
                conversations = swarmConvs,
                all = all,
                current = conversations.current,
                onOpenSwarm = { c ->
                    if (c !== conversations.current) conversations.openConversation(c.openKey)
                    opened.swarm = c.key
                },
            )
        }
    }
    val withTasks = shown.filter { it.tasks.list.isNotEmpty() }
    if (withTasks.isEmpty() && swarmConvs.isEmpty()) {
        item(key = "empty") { NoTasksGroup(gone = !all && shown.isEmpty()) }
    }
    withTasks.forEachIndexed { index, c ->
        item(key = "tasks:" + c.key) {
            ConversationTasksGroup(
                c,
                title = taskGroupTitle(c, all, current = c === conversations.current),
                footer = if (index == withTasks.lastIndex) Strings.tasksListFooter() else null,
            ) { task ->
                opened.open(c.key, task)
            }
        }
    }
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

    SlideInPage(opened.swarm, onBack = { opened.swarm = null }) { convKey ->
        SwarmBoardScreen(
            conversationKey = convKey,
            onBack = { opened.swarm = null },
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

/** 一个对话的后台任务，点一个看详情（子代理是它的查看页）。 */
@Composable
private fun ConversationTasksGroup(
    c: Conversation,
    title: String,
    footer: String?,
    onOpen: (BackgroundTask) -> Unit,
) {
    PreferenceGroup(title = title, footer = footer) {
        c.tasks.list.forEach { task ->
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
    // 详情开着时请核心推输出（变了才推，任务结束后核心读完最后一次就不再问），关了就停；子代理读不了输出，不看
    if (task.readable) {
        DisposableEffect(conversation, task.id) {
            conversation.watchTaskOutput(task.id, true)
            onDispose { conversation.watchTaskOutput(task.id, false) }
        }
    }
    val output = conversation.tasks.outputs[task.id]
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

/** 输入卡片上方的“后台任务”条：这个对话有后台任务或协同工作板在跑时出现。只有协同工作板且无普通任务时一步直达看板页。 */
@Composable
fun BackgroundTaskStrip(
    conversation: Conversation,
    onOpen: () -> Unit,
    modifier: Modifier = Modifier,
    onOpenSwarm: () -> Unit = onOpen,
) {
    val running = conversation.tasks.list.filter { it.running }
    val swarm = conversation.swarm
    val activeSwarm = swarm?.members.orEmpty().filterNot { memberStatus(it.status).terminated }
    val showSwarm = swarm != null && (activeSwarm.isNotEmpty() || swarm.remoteUnsupported)
    if (running.isEmpty() && !showSwarm) return
    val swarmOnly = conversation.tasks.list.isEmpty() && showSwarm
    val clickAction = if (swarmOnly) onOpenSwarm else onOpen
    val colors = MiuixTheme.colorScheme
    val (tone, header) =
        if (running.isNotEmpty() || swarm == null) {
            StatusTone.Running to stripHeader(running, showSwarm)
        } else {
            swarmStripStatus(swarm)
        }
    val detail =
        if (running.isNotEmpty()) AnnotatedString(stripDetail(running.first()))
        else swarmStripDetail(swarm, activeSwarm, colors.onSurfaceVariantSummary)
    ChatStrip(modifier = modifier, onClick = clickAction, onClickLabel = Strings.tasksOpen()) {
        // 两行的内容上下各多留 3dp，和后台屏幕条的缩略图一样离边 6dp
        ChatStripStatusLines(
            tone = tone,
            status = header,
            detail = detail,
            modifier = Modifier.weight(1f).padding(vertical = 3.dp),
            breathing = tone == StatusTone.Running,
        )
        // 跳转箭头右缘和其它条行尾的图标键对齐
        RowArrow()
        Spacer(Modifier.width(IconButtonSize.Small.inset))
    }
}

private fun stripHeader(running: List<BackgroundTask>, showSwarm: Boolean): String =
    when {
        running.isNotEmpty() && showSwarm -> Strings.tasksStripRunningWithSwarm(running.size)
        running.isNotEmpty() -> Strings.tasksStripRunning(running.size)
        else -> Strings.tasksSwarmTitle()
    }

/**
 * 只有协同工作板时条的第一行：和后台任务条一样是「种类 · 状态」，状态只放最要紧的一种，圆点取它的语义。有告警说告警（警告），否则有人在做说几个在做（进行中），
 * 都没有时说几位成员（中性）；多机看不了时说明这一点。
 */
private fun swarmStripStatus(swarm: SwarmState): Pair<StatusTone, String> {
    val (tone, status) =
        when {
            swarm.remoteUnsupported -> StatusTone.Neutral to Strings.tasksSwarmRemoteShort()
            swarm.alertCount > 0 ->
                StatusTone.Warning to Strings.tasksStripSwarmAlerts(swarm.alertCount)
            swarm.workingCount > 0 ->
                StatusTone.Running to Strings.tasksStripSwarmWorking(swarm.workingCount)
            else -> StatusTone.Neutral to Strings.tasksStripSwarmCount(swarm.members.size)
        }
    return tone to "${Strings.tasksSwarmTitle()} · $status"
}

/** 只有协同工作板时条的第二行，和后台任务条第二行的任务名对应：协同工作板的标题（默认字色），后面是没终止的成员名（说明灰）。没有标题时只列成员名。 */
private fun swarmStripDetail(
    swarm: SwarmState?,
    activeSwarm: List<SwarmMember>,
    namesColor: Color,
): AnnotatedString = buildAnnotatedString {
    val title = swarm?.title?.singleLine()?.takeIf { it.isNotEmpty() }
    title?.let(::append)
    if (swarm?.remoteUnsupported != true && activeSwarm.isNotEmpty()) {
        withStyle(SpanStyle(color = namesColor)) {
            append(
                activeSwarm.joinToString(" · ", prefix = if (title != null) " · " else "") {
                    it.name.singleLine()
                },
            )
        }
    }
    if (length == 0) append(Strings.tasksSwarmTitle())
}

private fun stripDetail(task: BackgroundTask): String {
    val title = TaskLabels.title(task)
    val progress = task.progress?.singleLine().orEmpty()
    return if (progress.isNotEmpty() && progress != title) "$title · $progress" else title
}

/** 侧栏「后台运行」入口当前是否可见。 */
internal fun hasBackgroundTasksEntry(conversations: ConversationStore): Boolean {
    if (conversations.parkedConversations.isNotEmpty()) return true
    val live = conversations.liveConversations
    return live.any { c -> c.tasks.list.isNotEmpty() || c.swarm?.hasBoard == true }
}

/** 侧栏里的“后台运行”入口：有后台对话或后台任务时出现，点进去看全部对话的。 [count] 是在跑的后台对话和后台任务的个数，为 0 时显示有几个结束了的任务。 */
@Composable
fun BackgroundTasksEntry(onOpen: () -> Unit, modifier: Modifier = Modifier) {
    val conversationsStore = LocalConversations.current
    val conversations = conversationsStore.parkedConversations.size
    val live = conversationsStore.liveConversations
    val runningTasks = live.sumOf { c -> c.tasks.list.count { it.running } + c.swarmWorkingCount }
    val finishedTasks = live.sumOf { c -> c.tasks.list.count { !it.running } }
    val swarmBoards = live.count { it.swarm?.hasBoard == true }
    if (conversations == 0 && runningTasks == 0 && finishedTasks == 0 && swarmBoards == 0) return
    val text =
        listOfNotNull(
                conversations.takeIf { it > 0 }?.let { Strings.tasksEntryConversations(it) },
                runningTasks.takeIf { it > 0 }?.let { Strings.tasksEntryRunning(it) },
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
