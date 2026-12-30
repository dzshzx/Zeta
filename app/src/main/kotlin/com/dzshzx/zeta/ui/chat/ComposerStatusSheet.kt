package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.conv.WorkflowRun
import com.dzshzx.zeta.core.singleLine
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.AgentEmptyActiveNote
import com.dzshzx.zeta.ui.components.AgentListRow
import com.dzshzx.zeta.ui.components.AgentRowTextInset
import com.dzshzx.zeta.ui.components.AgentSectionTitle
import com.dzshzx.zeta.ui.components.FirstLineAlignedRow
import com.dzshzx.zeta.ui.components.FirstLineTrailingAlignment
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.TabContent
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.agentTimeText
import com.dzshzx.zeta.ui.components.miuix.CardRowHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PanelRowDivider
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.SheetBlockGap
import com.dzshzx.zeta.ui.components.miuix.SheetSectionCard
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.StatusTag
import com.dzshzx.zeta.ui.components.overflowFade
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.textTone
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.tasks.TaskLabels
import com.dzshzx.zeta.ui.tasks.extraBackgroundTasks
import com.dzshzx.zeta.ui.tasks.hubBoardTone
import com.dzshzx.zeta.ui.tasks.taskStateTone
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal sealed interface SheetTarget {
    data class Subagent(val id: String) : SheetTarget

    data class Task(val id: String) : SheetTarget

    data object AgentTreeBoard : SheetTarget

    data object SwarmBoard : SheetTarget

    data class Workflow(val run: String) : SheetTarget

    data object TasksPanel : SheetTarget

    data object ScreenViewer : SheetTarget
}

@Immutable
internal data class AgentTiming(
    val id: String,
    val active: Boolean,
    val waiting: Boolean,
    val startedAt: Long,
    val endedAt: Long,
)

@Immutable
internal data class SheetRow(
    val title: String,
    val detail: String,
    val status: String,
    val statusTone: StatusTone,
    val target: SheetTarget,
    /** 行首圆点的颜色与是否呼吸；子代理行（[agent] 不为 null）自带头像，不画圆点。 */
    val dotTone: StatusTone = StatusTone.Neutral,
    val breathing: Boolean = false,
    val agent: AgentTiming? = null,
    /** 完整的状态。[status] 用在「进行中 / 已结束」分组里，和组名重复时为空；没有分组的地方用这个。 */
    val fullStatus: String = status,
)

internal enum class SheetCardKind {
    Workflow,
    AgentTree,
    Swarm,
    Tasks,
    Screen,
}

@Immutable
internal data class SheetCard(
    val kind: SheetCardKind,
    val title: String,
    val subtitle: String,
    val dotTone: StatusTone?,
    val rowTarget: SheetTarget?,
    val rows: List<SheetRow>,
    val footer: String?,
    val footerTarget: SheetTarget?,
)

@Immutable
private data class StatusSheetModel(
    val effectiveTab: StatusSheetTab,
    val showBothTabs: Boolean,
    val todosTabTitle: String,
    val agentsTabTitle: String,
    val sheetTitle: String?,
)

private fun buildStatusSheetModel(
    summary: ComposerStatusSummary,
    selectedTab: StatusSheetTab,
): StatusSheetModel {
    val todos = summary.todos
    val background = summary.background
    val hasTodos = todos != null
    val hasAgents = background != null
    val showBothTabs = hasTodos && hasAgents
    val effectiveTab =
        when {
            showBothTabs -> selectedTab
            hasTodos -> StatusSheetTab.Todos
            else -> StatusSheetTab.Agents
        }
    val todosTabTitle =
        todos?.let { Strings.chatStatusTabTodos(summary.todoPosition, it.total) }.orEmpty()
    val agentsTabTitle = background?.let { Strings.chatStatusTabAgents(it.total) }.orEmpty()
    val sheetTitle =
        when {
            showBothTabs -> null
            hasTodos -> todosTabTitle
            hasAgents -> agentsTabTitle
            else -> null
        }
    return StatusSheetModel(
        effectiveTab = effectiveTab,
        showBothTabs = showBothTabs,
        todosTabTitle = todosTabTitle,
        agentsTabTitle = agentsTabTitle,
        sheetTitle = sheetTitle,
    )
}

private const val ActiveLimit = 4
private const val DonePageSize = 10

internal class StatusSheetOpenEpoch(initialShow: Boolean) {
    private var committedShow = initialShow
    private var committedEpoch = 0

    fun currentEpoch(show: Boolean): Int =
        if (show && !committedShow) committedEpoch + 1 else committedEpoch

    fun commit(show: Boolean) {
        committedEpoch = currentEpoch(show)
        committedShow = show
    }
}

private class AgentPanelState {
    val scroll = ScrollState(0)
    val todosScroll = ScrollState(0)
    var activeLimit by mutableIntStateOf(ActiveLimit)
    var doneLimit by mutableIntStateOf(DonePageSize)
}

@Composable
internal fun ComposerStatusSheet(
    show: Boolean,
    initialTab: StatusSheetTab,
    conversation: Conversation,
    onOpen: (SheetTarget) -> Unit,
    onDismissRequest: () -> Unit,
) {
    val openTracker = remember { StatusSheetOpenEpoch(show) }
    val openEpoch = openTracker.currentEpoch(show)
    SideEffect { openTracker.commit(show) }
    val activeInitialTab = rememberRetained(initialTab.takeIf { show }) ?: initialTab
    var selectedTab by
        rememberSaveable(openEpoch, activeInitialTab) { mutableStateOf(activeInitialTab) }

    // 详情页覆盖时由外层 ProvidePageOcclusion 负责隔离返回键、暂停 whileStarted 与跳过底层绘制；
    // 抽屉自身保持挂载在弹层宿主里，返回时直接原地露出而不再重播底部弹出动画，并保留分页与滚动位置。
    // 仅在 show: false -> true 递增 openEpoch 重置面板，避免关闭第 0 帧滚顶与闪切页签。
    val panel = remember(conversation, openEpoch) { AgentPanelState() }
    val latestShow by rememberUpdatedState(show)
    val latestOnOpen by rememberUpdatedState(onOpen)
    val summary = rememberComposerStatusSummary(conversation)
    val hasContent = summary.todos != null || summary.background != null
    LaunchedEffect(show, hasContent) { if (show && !hasContent) onDismissRequest() }

    val model = buildStatusSheetModel(summary, selectedTab)
    val onlyAgentsLive = whileStarted {
        if (!show) null
        else {
            !model.showBothTabs &&
                summary.todos == null &&
                conversation.background.agentsOnly &&
                conversation.workflows.isEmpty() &&
                conversation.swarm?.hasBoard != true &&
                conversation.phoneTools?.agentDisplay == null &&
                extraBackgroundTasks(conversation).all { it.kind == TaskKind.Agent }
        }
    }
    val onlyAgents = rememberRetained(onlyAgentsLive) ?: false
    val headerTabs = statusSheetHeaderTabs(model) { if (latestShow) selectedTab = it }

    PageBottomSheet(
        scrollable = false,
        show = show,
        onDismissRequest = onDismissRequest,
        title = if (onlyAgents) Strings.chatSubagent() else model.sheetTitle,
        headerBottomContent = headerTabs,
    ) {
        TabContent(tab = model.effectiveTab, label = "status-sheet-tab") { tab ->
            val scroll = if (tab == StatusSheetTab.Agents) panel.scroll else panel.todosScroll
            Column(
                Modifier.overflowFade(scroll).verticalScroll(scroll),
                verticalArrangement = Arrangement.spacedBy(SheetBlockGap),
            ) {
                when (tab) {
                    StatusSheetTab.Todos -> summary.todos?.let { TodoSheetBody(it) }
                    StatusSheetTab.Agents ->
                        AgentsSheetBody(
                            conversation = conversation,
                            panel = panel,
                            onOpen = { if (latestShow) latestOnOpen(it) },
                        )
                }
            }
        }
    }
}

private fun statusSheetHeaderTabs(
    model: StatusSheetModel,
    onSelectTab: (StatusSheetTab) -> Unit,
): (@Composable () -> Unit)? {
    if (!model.showBothTabs) return null
    return {
        SegmentedTabs(
            tabs = listOf(model.todosTabTitle, model.agentsTabTitle),
            selectedIndex = model.effectiveTab.ordinal,
            onSelect = { idx -> onSelectTab(StatusSheetTab.entries[idx]) },
            modifier = Modifier.fillMaxWidth().padding(top = ZetaSpacing.Xs),
        )
    }
}

@Composable
private fun TodoSheetBody(todos: TodoList) {
    SheetSectionCard(insideMargin = PaddingValues(vertical = ZetaSpacing.Xs)) {
        todos.entries.forEachIndexed { index, entry ->
            SheetTodoRow(
                entry = entry,
                showDivider = index > 0,
            )
        }
    }
}

@Composable
private fun SheetTodoRow(
    entry: TodoEntry,
    showDivider: Boolean,
) {
    val priority = entry.priority.trim()
    val statusBadge =
        when (entry.status) {
            TodoStatus.Failed -> Strings.chatFailed() to StatusTone.Error
            TodoStatus.Cancelled -> Strings.tasksStateStopped() to null
            TodoStatus.Skipped -> CoreStrings.stepSkipped() to null
            else -> null
        }
    val bodyStyle = ZetaType.Body
    Column(Modifier.fillMaxWidth()) {
        if (showDivider)
            PanelRowDivider(
                startIndent =
                    CardRowHorizontalPadding + StatusMarkSize.Regular.diameter + ZetaSpacing.Md,
                endIndent = CardRowHorizontalPadding,
            )
        FirstLineAlignedRow(
            firstLineStyle = bodyStyle,
            leading = { TodoRowStatusMark(entry.status) },
            trailing =
                if (priority.isNotEmpty() || statusBadge != null) {
                    {
                        Row(
                            horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            if (priority.isNotEmpty())
                                StatusTag(priority, todoPriorityTone(priority))
                            if (statusBadge != null)
                                StatusTag(statusBadge.first, statusBadge.second)
                        }
                    }
                } else null,
            leadingGap = ZetaSpacing.Md,
            trailingGap = ZetaSpacing.Sm,
            trailingAlignment = FirstLineTrailingAlignment.FirstLine,
            modifier = Modifier.fillMaxWidth().padding(CardRowPadding),
        ) {
            TodoRowLabel(entry, bodyStyle)
        }
    }
}

private fun todoPriorityTone(priority: String): StatusTone? =
    when (priority.trim().lowercase()) {
        "high",
        "urgent",
        "critical",
        "p0",
        "p1" -> StatusTone.Warning
        else -> null
    }

@Composable
private fun TodoRowStatusMark(status: TodoStatus) {
    val description =
        when (status) {
            TodoStatus.Completed -> Strings.chatDone()
            TodoStatus.InProgress -> Strings.chatStatusTodoInProgress()
            TodoStatus.Pending -> null
            TodoStatus.Failed -> Strings.chatFailed()
            TodoStatus.Cancelled -> Strings.tasksStateStopped()
            TodoStatus.Skipped -> CoreStrings.stepSkipped()
        }
    StatusMark(
        kind = todoMark(status),
        size = StatusMarkSize.Regular,
        modifier =
            if (description != null) {
                Modifier.semantics { contentDescription = description }
            } else {
                Modifier
            },
    )
}

private fun todoMark(status: TodoStatus): StatusMarkKind =
    when (status) {
        TodoStatus.Completed -> StatusMarkKind.Done
        TodoStatus.InProgress -> StatusMarkKind.Running
        TodoStatus.Pending -> StatusMarkKind.Idle
        TodoStatus.Failed -> StatusMarkKind.Failed
        TodoStatus.Cancelled -> StatusMarkKind.Stopped
        TodoStatus.Skipped -> StatusMarkKind.Stopped
    }

@Composable
private fun TodoRowLabel(
    entry: TodoEntry,
    baseStyle: TextStyle,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    val inProgress = entry.status == TodoStatus.InProgress
    val prominent = inProgress || entry.status == TodoStatus.Failed
    val struck =
        entry.status == TodoStatus.Completed ||
            entry.status == TodoStatus.Cancelled ||
            entry.status == TodoStatus.Skipped
    Text(
        text = if (inProgress) entry.activeFormSaid() else entry.contentSaid(),
        style =
            baseStyle.copy(
                fontWeight = if (inProgress) ZetaFontWeight.Selected else ZetaFontWeight.Body,
                textDecoration = if (struck) TextDecoration.LineThrough else null,
            ),
        color = if (prominent) colors.onBackground else colors.onSurfaceVariantSummary,
        modifier = modifier,
    )
}

@Composable
private fun AgentsSheetBody(
    conversation: Conversation,
    panel: AgentPanelState,
    onOpen: (SheetTarget) -> Unit,
) {
    val alerts = LocalPlatform.current.alerts
    val phone = whileStarted {
        conversation.phoneTools?.takeIf {
            alerts.overlayFocus !== conversation.overlay && it.agentDisplay != null
        }
    }
    val asleep =
        if (LocalPageOccluded.current) null
        else phone?.agentDisplay?.asleep?.collectAsStateWithLifecycle()
    val cards = whileStarted {
        buildAgentsSheetCards(
            conversation = conversation,
            screen =
                phone?.let {
                    SheetScreen(asleep = asleep?.value == true, app = it.agentDisplayApp)
                },
        )
    }
    cards.forEach { card ->
        if (card.kind == SheetCardKind.AgentTree && card.rows.isNotEmpty()) {
            AgentGroups(card, panel, onOpen)
        } else {
            SheetCardView(card = card, onOpen = onOpen)
        }
    }
}

@Immutable internal data class SheetScreen(val asleep: Boolean, val app: String?)

internal fun buildAgentsSheetCards(
    conversation: Conversation,
    screen: SheetScreen?,
): List<SheetCard> {
    val (agents, extra) = extraBackgroundTasks(conversation).partition { it.kind == TaskKind.Agent }
    val tree = conversation.agentTree?.takeIf { it.hasNonSwarm }
    val byKind =
        listOfNotNull(
                conversation.workflows
                    .takeIf { it.isNotEmpty() }
                    ?.let { "workflow" to workflowCard(it) },
                if (tree != null || agents.isNotEmpty()) {
                    (if (tree != null) "tree" else "agents") to
                        agentTreeCard(tree, agents, extra.isEmpty())
                } else null,
                conversation.swarm
                    ?.takeIf { it.hasBoard }
                    ?.let { "swarm" to swarmCard(it, conversation.isProcessAlive) },
                extra.takeIf { it.isNotEmpty() }?.let { "tasks" to tasksCard(it) },
            )
            .toMap()
    val order =
        conversation.background.order.flatMap {
            if (it == "tasks") listOf("agents", "tasks") else listOf(it)
        }
    return order.mapNotNull(byKind::get) +
        byKind.filterKeys { it !in order }.values +
        listOfNotNull(screen?.let(::screenCard))
}

private fun workflowCard(runs: List<WorkflowRun>): SheetCard {
    val single = runs.singleOrNull()
    return SheetCard(
        kind = SheetCardKind.Workflow,
        title = single?.title ?: Strings.workflowTitle(),
        subtitle = single?.now.orEmpty(),
        dotTone = single?.mark?.textTone,
        rowTarget = single?.let { SheetTarget.Workflow(it.id) },
        rows =
            if (single != null) emptyList()
            else {
                runs.map { run ->
                    SheetRow(
                        title = run.title,
                        detail = run.now,
                        status = "",
                        statusTone = StatusTone.Neutral,
                        dotTone = run.mark.textTone,
                        breathing = run.running,
                        target = SheetTarget.Workflow(run.id),
                    )
                }
            },
        footer = null,
        footerTarget = null,
    )
}

/** 执行树已覆盖的任务由中枢从 extra 中剔除。两种来源共用一个子代理列表。 */
internal fun agentRows(tree: ChatAgentTree?, agents: List<BackgroundTask>): List<SheetRow> =
    buildList {
        tree?.roots?.filterNot { it.pureSwarm || it.id.isBlank() }?.mapTo(this, ::agentRootRow)
        agents.mapTo(this, ::agentTaskRow)
    }
    .sortedByDescending { it.agent?.let { a -> maxOf(a.startedAt, a.endedAt) } }

private fun agentTreeCard(
    tree: ChatAgentTree?,
    agents: List<BackgroundTask>,
    includeTasksLink: Boolean,
): SheetCard {
    val entry = tree?.entry
    val rows = agentRows(tree, agents)
    val alertTone =
        entry
            ?.let { hubBoardTone(it.entryEndTone) }
            ?.takeIf { it == StatusTone.Warning || it == StatusTone.Error }
    val board = tree != null
    val target =
        when {
            board -> SheetTarget.AgentTreeBoard
            includeTasksLink -> SheetTarget.TasksPanel
            else -> null
        }
    return SheetCard(
        kind = SheetCardKind.AgentTree,
        title = Strings.chatSubagent(),
        subtitle = entry?.entryEndText?.takeIf { alertTone != null }.orEmpty(),
        dotTone = alertTone,
        rowTarget = target.takeIf { rows.isEmpty() },
        rows = rows,
        footer =
            if (rows.isEmpty() || target == null) null
            else if (board) Strings.chatStatusOpenAgentTree() else Strings.chatStatusOpenTasks(),
        footerTarget = target.takeIf { rows.isNotEmpty() },
    )
}

private fun agentRootRow(root: ChatAgentTreeRoot): SheetRow {
    val title =
        root.role
            .ifBlank { root.label }
            .ifBlank { root.typeName }
            .ifBlank { Strings.chatSubagent() }
            .singleLine()
    val active = root.ongoing
    return SheetRow(
        title = title,
        detail = if (active) root.activity.singleLine().takeIf { it != title }.orEmpty() else "",
        status = root.groupStatusText,
        statusTone = hubBoardTone(root.tone) ?: StatusTone.Neutral,
        target = SheetTarget.Subagent(root.id),
        agent = AgentTiming(root.id, active, root.waiting, root.startedAt, root.endedAt),
        fullStatus = root.statusText,
    )
}

private fun agentTaskRow(task: BackgroundTask): SheetRow {
    val title = TaskLabels.title(task)
    return SheetRow(
        title = title,
        detail =
            if (task.running) task.progress.orEmpty().singleLine().takeIf { it != title }.orEmpty()
            else "",
        status = TaskLabels.groupState(task),
        statusTone = taskStateTone(task.state) ?: StatusTone.Neutral,
        target = taskTarget(task),
        agent =
            AgentTiming(
                task.toolUseId?.ifBlank { null } ?: task.id,
                task.running,
                false,
                task.startedAt,
                task.endedAt ?: 0,
            ),
        fullStatus = TaskLabels.state(task),
    )
}

@Composable
private fun AgentGroups(card: SheetCard, panel: AgentPanelState, onOpen: (SheetTarget) -> Unit) {
    val (active, done) = remember(card.rows) { card.rows.partition { it.agent?.active == true } }
    Column(
        Modifier.fillMaxWidth().padding(horizontal = ZetaSpacing.Xs, vertical = ZetaSpacing.Sm),
    ) {
        AgentGroup(active, true, panel, onOpen)
        if (done.isNotEmpty()) {
            Spacer(Modifier.height(ZetaSpacing.Xxl))
            AgentGroup(done, false, panel, onOpen)
        }
        if (card.footer != null && card.footerTarget != null) {
            Row(
                Modifier.fillMaxWidth()
                    .clickable(role = Role.Button) { onOpen(card.footerTarget) }
                    .padding(horizontal = ZetaSpacing.Sm, vertical = ZetaSpacing.Md),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    card.footer,
                    style = MiuixTheme.textStyles.body2,
                    modifier = Modifier.weight(1f),
                )
                if (card.subtitle.isNotBlank()) {
                    Text(
                        card.subtitle,
                        style = MiuixTheme.textStyles.footnote1,
                        color =
                            statusTextColor(
                                card.dotTone,
                                MiuixTheme.colorScheme.onSurfaceVariantSummary,
                            ),
                    )
                }
                RowArrow()
            }
        }
    }
}

@Composable
private fun AgentGroup(
    rows: List<SheetRow>,
    active: Boolean,
    panel: AgentPanelState,
    onOpen: (SheetTarget) -> Unit,
) {
    val base = if (active) ActiveLimit else DonePageSize
    val limit = if (active) panel.activeLimit else panel.doneLimit
    val colors = MiuixTheme.colorScheme
    AgentSectionTitle(active, rows.size, rows.count { it.agent?.waiting == true })
    if (rows.isEmpty()) {
        AgentEmptyActiveNote()
    }
    Column(verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Xs)) {
        rows.take(limit).forEach { row ->
            val a = requireNotNull(row.agent)
            val time = agentTimeText(a.startedAt, a.endedAt, active)
            AgentListRow(
                id = a.id,
                title = row.title,
                preview = row.detail,
                trailing = time,
                status = row.status,
                statusTone = row.statusTone,
                onClick = { onOpen(row.target) },
            )
        }
    }
    if (rows.size > base) {
        val more = rows.size > limit
        Text(
            if (more) Strings.subagentsShowMore() else Strings.chatCollapse(),
            style = MiuixTheme.textStyles.body2,
            color = colors.onSurfaceVariantSummary,
            modifier =
                Modifier.padding(start = AgentRowTextInset)
                    .clickable(role = Role.Button) {
                        if (active) panel.activeLimit = if (more) Int.MAX_VALUE else base
                        else panel.doneLimit = if (more) limit + base else base
                    }
                    .padding(horizontal = ZetaSpacing.Sm, vertical = ZetaSpacing.Md),
        )
    }
}

private fun swarmCard(swarm: SwarmState, processAlive: Boolean): SheetCard {
    val tone =
        when {
            swarm.alertCount > 0 -> StatusTone.Warning
            processAlive && swarm.workingCount > 0 -> StatusTone.Running
            else -> StatusTone.Neutral
        }
    val sub =
        when {
            swarm.remoteUnsupported -> Strings.tasksSwarmRemoteShort()
            swarm.members.isEmpty() && swarm.readError.isNotBlank() -> swarm.readError.trim()
            processAlive && swarm.workingCount > 0 ->
                Strings.tasksStripSwarmWorking(swarm.workingCount)
            else -> Strings.tasksStripSwarmCount(swarm.members.size)
        }
    return SheetCard(
        kind = SheetCardKind.Swarm,
        title = swarm.title.ifBlank { Strings.tasksSwarmTitle() }.singleLine(),
        subtitle = sub,
        dotTone = tone,
        rowTarget = SheetTarget.SwarmBoard,
        rows = emptyList(),
        footer = null,
        footerTarget = null,
    )
}

private fun tasksCard(tasks: List<BackgroundTask>): SheetCard {
    val running = tasks.filter { it.running }
    val collapsed = running.isEmpty()
    val failed = tasks.count { it.state == TaskState.Failed }
    val subtitle =
        listOfNotNull(
                Strings.tasksEntryFinished(tasks.size).takeIf { collapsed },
                Strings.tasksFailedCount(failed).takeIf { failed > 0 },
            )
            .joinToString(" · ")
    return SheetCard(
        kind = SheetCardKind.Tasks,
        title = Strings.tasksTitle(),
        subtitle = subtitle,
        dotTone = StatusTone.Error.takeIf { failed > 0 } ?: StatusTone.Neutral.takeIf { collapsed },
        rowTarget = SheetTarget.TasksPanel.takeIf { collapsed },
        rows =
            running.map { task ->
                val tone = taskStateTone(task.state) ?: StatusTone.Neutral
                SheetRow(
                    title = TaskLabels.title(task),
                    detail = TaskLabels.kind(task),
                    status = if (task.stopping) Strings.tasksStopping() else "",
                    statusTone = tone,
                    dotTone = StatusTone.Running,
                    breathing = true,
                    target = taskTarget(task),
                )
            },
        footer = Strings.chatStatusOpenTasks().takeIf { !collapsed },
        footerTarget = SheetTarget.TasksPanel.takeIf { !collapsed },
    )
}

private fun taskTarget(task: BackgroundTask): SheetTarget {
    val use = task.toolUseId
    return if (task.kind == TaskKind.Agent && !use.isNullOrEmpty()) SheetTarget.Subagent(use)
    else SheetTarget.Task(task.id)
}

private fun screenCard(screen: SheetScreen): SheetCard =
    SheetCard(
        kind = SheetCardKind.Screen,
        title = if (screen.asleep) Strings.chatAgentDisplayAsleep() else Strings.chatAgentDisplay(),
        subtitle = screen.app ?: Strings.chatNoAppOpen(),
        dotTone = if (screen.asleep) StatusTone.Neutral else StatusTone.Running,
        rowTarget = SheetTarget.ScreenViewer,
        rows = emptyList(),
        footer = null,
        footerTarget = null,
    )

@Composable
private fun sheetCardTitleStyle() =
    ZetaType.BodyLarge.copy(fontWeight = ZetaFontWeight.SectionTitle)

@Composable
private fun SheetCardView(card: SheetCard, onOpen: (SheetTarget) -> Unit) {
    val colors = MiuixTheme.colorScheme
    val headerClick = card.rowTarget?.let { target -> { onOpen(target) } }
    SheetSectionCard(insideMargin = PaddingValues(vertical = ZetaSpacing.Xs)) {
        BasicComponent(
            startAction =
                card.dotTone?.let { tone ->
                    { StatusDot(tone = tone, breathing = tone == StatusTone.Running) }
                },
            endActions = headerClick?.let { { RowArrow() } },
            insideMargin = CardRowPadding,
            onClick = headerClick,
        ) {
            Text(
                text = card.title,
                modifier = Modifier.semantics { heading() },
                style = sheetCardTitleStyle(),
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (card.subtitle.isNotBlank()) {
                SmallNote(
                    card.subtitle,
                    maxLines = 1,
                )
            }
        }
        card.rows.forEach { row ->
            PanelRowDivider(
                startIndent = CardRowHorizontalPadding + 18.dp,
                endIndent = CardRowHorizontalPadding,
            )
            SheetRowView(row = row, onClick = { onOpen(row.target) })
        }
        val footerTarget = card.footerTarget
        if (card.footer != null && footerTarget != null) {
            PanelRowDivider(
                startIndent = CardRowHorizontalPadding,
                endIndent = CardRowHorizontalPadding,
            )
            BasicComponent(
                endActions = { RowArrow() },
                insideMargin = CardRowPadding,
                onClick = { onOpen(footerTarget) },
            ) {
                Text(
                    text = card.footer,
                    style = MiuixTheme.textStyles.body2,
                    fontWeight = ZetaFontWeight.Action,
                    color = statusTextColor(StatusTone.Running),
                )
            }
        }
    }
}

@Composable
private fun SheetRowView(row: SheetRow, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    BasicComponent(
        startAction = { StatusDot(tone = row.dotTone, breathing = row.breathing) },
        endActions = {
            if (row.status.isNotBlank()) {
                Text(
                    text = row.status,
                    style = MiuixTheme.textStyles.footnote1,
                    fontWeight = ZetaFontWeight.Label,
                    color = statusTextColor(row.statusTone),
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(end = ZetaSpacing.Xs),
                )
            }
            RowArrow()
        },
        insideMargin = PaddingValues(horizontal = CardRowHorizontalPadding, vertical = 11.dp),
        onClick = onClick,
    ) {
        Text(
            text = row.title,
            style = MiuixTheme.textStyles.body2,
            fontWeight = ZetaFontWeight.ItemTitle,
            color = colors.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        if (row.detail.isNotBlank()) {
            SmallNote(
                row.detail,
                maxLines = 1,
            )
        }
    }
}
