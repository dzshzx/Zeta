package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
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
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.TabContent
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PanelRowDivider
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.SheetBlockGap
import com.dzshzx.zeta.ui.components.miuix.dialogOptionSelectedColor
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.textTone
import com.dzshzx.zeta.ui.tasks.TaskLabels
import com.dzshzx.zeta.ui.tasks.agentNodeDotTone
import com.dzshzx.zeta.ui.tasks.agentNodeTextTone
import com.dzshzx.zeta.ui.tasks.extraBackgroundTasks
import com.dzshzx.zeta.ui.tasks.hubBoardTone
import com.dzshzx.zeta.ui.tasks.taskStateTone
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 抽屉里一项点了去哪儿：每个入口只有一个去处，对照表测试按它核对。 */
internal sealed interface SheetTarget {
    /** 子代理查看页（执行树根节点 ID，或子代理任务的 tool_use id）。 */
    data class Subagent(val id: String) : SheetTarget

    /** 普通后台任务的详情。 */
    data class Task(val id: String) : SheetTarget

    data object AgentTreeBoard : SheetTarget

    data object SwarmBoard : SheetTarget

    /** 一次工作流的页面，[run] 是哪一次。 */
    data class Workflow(val run: String) : SheetTarget

    data object TasksPanel : SheetTarget

    data object ScreenViewer : SheetTarget
}

/** 抽屉卡片里的一行：[status] 是行尾状态字（失败只在这里显示）。 */
@Immutable
internal data class SheetRow(
    val title: String,
    val detail: String,
    val status: String,
    val statusTone: StatusTone,
    val dotTone: StatusTone,
    val breathing: Boolean,
    val target: SheetTarget,
)

internal enum class SheetCardKind {
    Workflow,
    AgentTree,
    Swarm,
    Tasks,
    Screen,
}

/**
 * 「后台与多代理」页签里的一张卡片。执行树与后台任务卡片有还没完的子项时：顶部只是标题（不可点、没有箭头），子项行各自直达，底部一个「进入……」；
 * 子项都结束了、工作板与虚拟屏卡片：整行可点（[rowTarget]）加行尾箭头。
 */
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

/** 泳道胶囊与「⋮」菜单「后台与多代理」共用的半屏抽屉：顶部双页签切换「待办清单」与「后台与多代理」。[onOpen] 按 [SheetTarget] 打开对应页面。 */
@Composable
internal fun ComposerStatusSheet(
    show: Boolean,
    initialTab: StatusSheetTab,
    conversation: Conversation,
    onOpen: (SheetTarget) -> Unit,
    onDismissRequest: () -> Unit,
) {
    var selectedTab by remember { mutableStateOf(initialTab) }
    LaunchedEffect(show, initialTab) { if (show) selectedTab = initialTab }

    val summary = rememberComposerStatusSummary(conversation)
    val hasContent = summary.todos != null || summary.background != null
    LaunchedEffect(show, hasContent) { if (show && !hasContent) onDismissRequest() }

    val model = buildStatusSheetModel(summary, selectedTab)
    val headerTabs = statusSheetHeaderTabs(model) { selectedTab = it }

    PageBottomSheet(
        show = show,
        onDismissRequest = onDismissRequest,
        title = model.sheetTitle,
        headerBottomContent = headerTabs,
    ) {
        TabContent(tab = model.effectiveTab, label = "status-sheet-tab") { tab ->
            // 面板正文本来按 SheetBlockGap 隔开各张卡片，动画容器里补回同样的间距
            Column(verticalArrangement = Arrangement.spacedBy(SheetBlockGap)) {
                when (tab) {
                    StatusSheetTab.Todos -> summary.todos?.let { TodoSheetBody(it) }
                    StatusSheetTab.Agents ->
                        AgentsSheetBody(conversation = conversation, onOpen = onOpen)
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
            modifier = Modifier.fillMaxWidth().padding(top = 4.dp, bottom = 4.dp),
        )
    }
}

@Composable
private fun TodoSheetBody(todos: TodoList) {
    GlassSectionCard(insideMargin = PaddingValues(vertical = 4.dp)) {
        todos.entries.forEachIndexed { index, entry ->
            SheetTodoRow(entry = entry, showDivider = index > 0)
        }
    }
}

@Composable
private fun SheetTodoRow(entry: TodoEntry, showDivider: Boolean) {
    val inProgress = entry.status == TodoStatus.InProgress
    val completed = entry.status == TodoStatus.Completed
    val rowBg = if (inProgress) Modifier.background(dialogOptionSelectedColor()) else Modifier
    Column(Modifier.fillMaxWidth()) {
        if (showDivider) PanelRowDivider(startIndent = 44.dp, endIndent = 16.dp)
        Row(
            modifier =
                Modifier.fillMaxWidth().then(rowBg).padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TodoRowStatusMark(entry.status, completed)
            Spacer(Modifier.width(12.dp))
            TodoRowLabel(entry, inProgress, completed, Modifier.weight(1f))
            if (inProgress) TodoInProgressTag()
        }
    }
}

@Composable
private fun TodoRowStatusMark(status: TodoStatus, completed: Boolean) {
    StatusMark(
        kind = todoMark(status),
        size = StatusMarkSize.Regular,
        modifier = Modifier.semantics { if (completed) contentDescription = Strings.chatDone() },
    )
}

/** 待办一项的状态对应的记号：完成、进行中、待做。 */
private fun todoMark(status: TodoStatus): StatusMarkKind =
    when (status) {
        TodoStatus.Completed -> StatusMarkKind.Done
        TodoStatus.InProgress -> StatusMarkKind.Running
        TodoStatus.Pending -> StatusMarkKind.Idle
    }

@Composable
private fun TodoRowLabel(
    entry: TodoEntry,
    inProgress: Boolean,
    completed: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    Text(
        text = if (inProgress) entry.activeFormSaid() else entry.contentSaid(),
        style =
            MiuixTheme.textStyles.body2.copy(
                fontSize = 15.sp,
                lineHeight = 22.sp,
                fontWeight = if (inProgress) FontWeight.SemiBold else FontWeight.Normal,
                textDecoration = if (completed) TextDecoration.LineThrough else null,
            ),
        color = if (completed) colors.onSurfaceVariantSummary else colors.onBackground,
        modifier = modifier,
    )
}

@Composable
private fun TodoInProgressTag() {
    Text(
        text = Strings.chatStatusTodoInProgress(),
        style = MiuixTheme.textStyles.footnote2,
        fontWeight = FontWeight.Medium,
        color = statusTextColor(StatusTone.Running),
        maxLines = 1,
        softWrap = false,
        modifier = Modifier.padding(start = 8.dp),
    )
}

@Composable
private fun AgentsSheetBody(conversation: Conversation, onOpen: (SheetTarget) -> Unit) {
    val alerts = LocalPlatform.current.alerts
    val phone =
        conversation.phoneTools?.takeIf {
            alerts.overlayFocus !== conversation.overlay && it.agentDisplay != null
        }
    val asleep = phone?.agentDisplay?.asleep?.collectAsState()?.value == true
    val cards =
        buildAgentsSheetCards(
            conversation = conversation,
            screen = phone?.let { SheetScreen(asleep = asleep, app = it.agentDisplayApp) },
        )
    cards.forEach { card -> SheetCardView(card = card, onOpen = onOpen) }
}

/** 本机后台虚拟屏的样子（端上才知道）：[app] 是屏上开着的应用名。 */
@Immutable internal data class SheetScreen(val asleep: Boolean, val app: String?)

/**
 * 按对话状态算出「后台与多代理」页签的卡片（纯函数，对照表测试直接调）。工作流、执行树、工作板与后台任务按中枢给的顺序（`background.order`，新开始的在上）；
 * 顺序里没有的卡片（还没算出后台状态，或几份状态没在同一次推送里到齐）按工作流、执行树、工作板、后台任务的先后接在后面，宁可排得不准也不让卡片消失； 本机后台虚拟屏不是代理，固定在最后。
 */
internal fun buildAgentsSheetCards(
    conversation: Conversation,
    screen: SheetScreen?,
): List<SheetCard> {
    val extra = extraBackgroundTasks(conversation)
    val byKind =
        listOfNotNull(
                conversation.workflows
                    .takeIf { it.isNotEmpty() }
                    ?.let { "workflow" to workflowCard(it) },
                conversation.agentTree
                    ?.takeIf { it.hasNonSwarm }
                    ?.let { "tree" to agentTreeCard(it) },
                conversation.swarm
                    ?.takeIf { it.hasBoard }
                    ?.let { "swarm" to swarmCard(it, conversation.isProcessAlive) },
                extra.takeIf { it.isNotEmpty() }?.let { "tasks" to tasksCard(it) },
            )
            .toMap()
    val order = conversation.background.order
    return order.mapNotNull(byKind::get) +
        byKind.filterKeys { it !in order }.values +
        listOfNotNull(screen?.let(::screenCard))
}

/** 工作流卡片：只有一次时整行点进它的页面，有几次时逐行列出，各自直达。 */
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

/**
 * 执行树卡片只逐行列出还没完的根节点（新的在上、是否还没完都由中枢算好）；已完成、出错、被结束的不占地方，进看板看。 全部结束时整张卡片收成一行，点了进看板，跟工作板卡片一个样；
 * 有告警时标题下带上告警数、圆点是告警色，出错不会因为不逐行列出而看不见。
 */
private fun agentTreeCard(tree: ChatAgentTree): SheetCard {
    val entry = tree.entry
    val title =
        entry?.title?.ifBlank { null } ?: tree.title.ifBlank { Strings.tasksAgentTreeTitle() }
    val rows = tree.roots.filter { !it.pureSwarm && it.ongoing }.map(::agentRootRow)
    val collapsed = rows.isEmpty()
    // 中枢给的告警（警告或出错）才带进副标题、给收起后的圆点上色；「N 运行中」已在 cardSubtitle 里
    val alertTone =
        entry
            ?.let { hubBoardTone(it.entryEndTone) }
            ?.takeIf { it == StatusTone.Warning || it == StatusTone.Error }
    val alertText = entry?.entryEndText?.takeIf { alertTone != null }.orEmpty()
    val subtitle =
        listOf(entry?.cardSubtitle.orEmpty(), alertText)
            .filter { it.isNotBlank() }
            .joinToString(" · ")
    return SheetCard(
        kind = SheetCardKind.AgentTree,
        title = title.singleLine(),
        subtitle = subtitle.takeIf { it != title }.orEmpty(),
        // 有告警时圆点总是告警色（展开时失败的根节点也已不逐行列出）；没告警时只有收起成一行才给中性圆点
        dotTone = alertTone ?: StatusTone.Neutral.takeIf { collapsed },
        rowTarget = SheetTarget.AgentTreeBoard.takeIf { collapsed },
        rows = rows,
        footer = Strings.chatStatusOpenAgentTree().takeIf { !collapsed },
        footerTarget = SheetTarget.AgentTreeBoard.takeIf { !collapsed },
    )
}

private fun agentRootRow(root: ChatAgentTreeRoot): SheetRow {
    val title =
        root.label
            .ifBlank { root.role.ifBlank { root.typeName } }
            .ifBlank { Strings.tasksAgentTreeTitle() }
            .singleLine()
    val running = root.status.trim().lowercase() == "running"
    val detail =
        if (running && root.activity.isNotBlank()) root.activity
        else root.typeName.takeIf { it.isNotBlank() && it != title }.orEmpty()
    return SheetRow(
        title = title,
        detail = detail.singleLine().takeIf { it != title }.orEmpty(),
        status = root.statusText,
        statusTone = agentNodeTextTone(root.status),
        dotTone = agentNodeDotTone(root.status),
        breathing = running,
        target = SheetTarget.Subagent(root.id),
    )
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

/**
 * 后台任务卡片只列在跑的（中枢已按在跑优先、新的在前排好）；都结束了就收成一行「N 个任务已结束」，点了进后台任务面板。
 * 失败的任务不再逐行列出，标题下带上失败数、圆点标成出错色，不会因为收起而看不见。
 */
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
        dotTone = StatusTone.Error.takeIf { failed > 0 },
        rowTarget = SheetTarget.TasksPanel.takeIf { collapsed },
        rows =
            running.map { task ->
                val tone = taskStateTone(task.state) ?: StatusTone.Neutral
                SheetRow(
                    title = TaskLabels.title(task),
                    detail = TaskLabels.kind(task),
                    status = TaskLabels.state(task),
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

/** 子代理任务（知道是哪一步发起的）进子代理查看页，其余进任务详情。 */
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

/** 四张卡片统一的标题字号。 */
@Composable
private fun sheetCardTitleStyle() =
    MiuixTheme.textStyles.body1.copy(fontSize = 16.sp, fontWeight = FontWeight.SemiBold)

@Composable
private fun SheetCardView(card: SheetCard, onOpen: (SheetTarget) -> Unit) {
    val colors = MiuixTheme.colorScheme
    GlassSectionCard(insideMargin = PaddingValues(vertical = 4.dp)) {
        val rowTarget = card.rowTarget
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .then(
                        if (rowTarget != null) Modifier.clickable { onOpen(rowTarget) }
                        else Modifier,
                    )
                    .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            card.dotTone?.let { tone ->
                StatusDot(tone = tone, breathing = tone == StatusTone.Running)
                Spacer(Modifier.width(10.dp))
            }
            Column(Modifier.weight(1f)) {
                Text(
                    text = card.title,
                    style = sheetCardTitleStyle(),
                    color = colors.onBackground,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (card.subtitle.isNotBlank()) {
                    Text(
                        text = card.subtitle,
                        style = MiuixTheme.textStyles.footnote1,
                        color = colors.onSurfaceVariantSummary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            if (rowTarget != null) RowArrow()
        }
        card.rows.forEach { row -> SheetRowView(row = row, onClick = { onOpen(row.target) }) }
        val footerTarget = card.footerTarget
        if (card.footer != null && footerTarget != null) {
            PanelRowDivider(startIndent = 16.dp, endIndent = 16.dp)
            Row(
                modifier =
                    Modifier.fillMaxWidth()
                        .clickable { onOpen(footerTarget) }
                        .padding(horizontal = 16.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = card.footer,
                    style = MiuixTheme.textStyles.body2,
                    fontWeight = FontWeight.Medium,
                    color = statusTextColor(StatusTone.Running),
                    modifier = Modifier.weight(1f),
                )
                RowArrow()
            }
        }
    }
}

@Composable
private fun SheetRowView(row: SheetRow, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    PanelRowDivider(startIndent = 34.dp, endIndent = 16.dp)
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .clickable(onClick = onClick)
                .padding(horizontal = 16.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        StatusDot(tone = row.dotTone, breathing = row.breathing)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(
                text = row.title,
                style = MiuixTheme.textStyles.body2,
                fontWeight = FontWeight.Medium,
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (row.detail.isNotBlank()) {
                Text(
                    text = row.detail,
                    style = MiuixTheme.textStyles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        if (row.status.isNotBlank()) {
            Text(
                text = row.status,
                style = MiuixTheme.textStyles.footnote1,
                fontWeight = FontWeight.Medium,
                color = statusTextColor(row.statusTone),
                maxLines = 1,
                softWrap = false,
                modifier = Modifier.padding(start = 8.dp, end = 4.dp),
            )
        }
        RowArrow()
    }
}
