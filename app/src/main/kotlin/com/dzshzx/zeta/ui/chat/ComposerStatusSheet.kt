package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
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
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.singleLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.dialogOptionSelectedColor
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.tasks.TaskLabels
import com.dzshzx.zeta.ui.tasks.agentNodeDotTone
import com.dzshzx.zeta.ui.tasks.agentNodeTextTone
import com.dzshzx.zeta.ui.tasks.extraBackgroundTasks
import com.dzshzx.zeta.ui.tasks.taskStateTone
import top.yukonga.miuix.kmp.basic.HorizontalDivider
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
    AgentTree,
    Swarm,
    Tasks,
    Screen,
}

/**
 * 「后台与多代理」页签里的一张卡片。执行树与后台任务卡片：顶部只是标题（不可点、没有箭头），子项行各自直达，底部一个「进入……」；工作板与虚拟屏卡片：整行可点
 * （[rowTarget]）加行尾箭头。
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
        val todos = summary.todos
        if (model.effectiveTab == StatusSheetTab.Todos && todos != null) {
            TodoSheetBody(todos)
        } else {
            AgentsSheetBody(conversation = conversation, onOpen = onOpen)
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
        if (showDivider) SheetRowDivider(startIndent = 44.dp)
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

/** 按对话状态算出「后台与多代理」页签的卡片（纯函数，对照表测试直接调）。 */
internal fun buildAgentsSheetCards(
    conversation: Conversation,
    screen: SheetScreen?,
): List<SheetCard> =
    listOfNotNull(
        conversation.agentTree?.takeIf { it.hasNonSwarm }?.let(::agentTreeCard),
        conversation.swarm
            ?.takeIf { it.hasBoard }
            ?.let { swarmCard(it, conversation.isProcessAlive) },
        extraBackgroundTasks(conversation).takeIf { it.isNotEmpty() }?.let(::tasksCard),
        screen?.let(::screenCard),
    )

private fun agentTreeCard(tree: ChatAgentTree): SheetCard {
    val entry = tree.entry
    val title =
        entry?.title?.ifBlank { null } ?: tree.title.ifBlank { Strings.tasksAgentTreeTitle() }
    return SheetCard(
        kind = SheetCardKind.AgentTree,
        title = title.singleLine(),
        subtitle = entry?.cardSubtitle.orEmpty().takeIf { it != title }.orEmpty(),
        dotTone = null,
        rowTarget = null,
        rows = tree.roots.filter { !it.swarm || it.hasNonSwarmChild }.map(::agentRootRow),
        footer = Strings.chatStatusOpenAgentTree(),
        footerTarget = SheetTarget.AgentTreeBoard,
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

private fun tasksCard(tasks: List<BackgroundTask>): SheetCard =
    SheetCard(
        kind = SheetCardKind.Tasks,
        title = Strings.tasksTitle(),
        subtitle = "",
        dotTone = null,
        rowTarget = null,
        rows =
            tasks.map { task ->
                val tone = taskStateTone(task.state) ?: StatusTone.Neutral
                SheetRow(
                    title = TaskLabels.title(task),
                    detail = TaskLabels.kind(task),
                    status = TaskLabels.state(task),
                    statusTone = tone,
                    dotTone = if (task.running) StatusTone.Running else StatusTone.Neutral,
                    breathing = task.running,
                    target = taskTarget(task),
                )
            },
        footer = Strings.chatStatusOpenTasks(),
        footerTarget = SheetTarget.TasksPanel,
    )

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
            SheetRowDivider(startIndent = 16.dp)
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
    SheetRowDivider(startIndent = 34.dp)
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

@Composable
private fun SheetRowDivider(startIndent: androidx.compose.ui.unit.Dp) {
    val colors = MiuixTheme.colorScheme
    HorizontalDivider(
        modifier = Modifier.padding(start = startIndent, end = 16.dp),
        thickness = 0.7.dp,
        color = colors.onSurface.copy(alpha = if (colors.isDark) 0.14f else 0.09f),
    )
}
