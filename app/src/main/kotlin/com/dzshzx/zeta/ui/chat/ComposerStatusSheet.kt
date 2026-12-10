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
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.singleLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ActionPill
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
import com.dzshzx.zeta.ui.tasks.hubBoardTone
import com.dzshzx.zeta.ui.tasks.taskStateColor
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Immutable
private data class SheetJumpTarget(
    val title: String,
    val summary: String?,
    val tone: StatusTone,
    val breathing: Boolean,
    val onClick: () -> Unit,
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
    val agents = summary.agents
    val hasTodos = todos != null
    val hasAgents = agents != null
    val showBothTabs = hasTodos && hasAgents
    val effectiveTab =
        when {
            showBothTabs -> selectedTab
            hasTodos -> StatusSheetTab.Todos
            else -> StatusSheetTab.Agents
        }
    val todosTabTitle =
        todos?.let { Strings.chatStatusTabTodos(summary.todoPosition, it.total) }.orEmpty()
    val agentsTabTitle = agents?.let { Strings.chatStatusTabAgents(it.count) }.orEmpty()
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

/** 点击底部双胶囊后弹出的统一半屏抽屉：顶部双页签切换「待办清单」与「后台与多代理」，底部附看板跳转入口。 */
@Composable
internal fun ComposerStatusSheet(
    show: Boolean,
    initialTab: StatusSheetTab,
    conversation: Conversation,
    onOpenTasks: () -> Unit,
    onOpenSwarm: () -> Unit,
    onOpenAgentTree: () -> Unit,
    onOpenScreenViewer: () -> Unit,
    onDismissRequest: () -> Unit,
) {
    var selectedTab by remember { mutableStateOf(initialTab) }
    LaunchedEffect(show, initialTab) { if (show) selectedTab = initialTab }

    val summary = rememberComposerStatusSummary(conversation)
    val hasContent = summary.todos != null || summary.agents != null
    LaunchedEffect(show, hasContent) { if (show && !hasContent) onDismissRequest() }

    val model = buildStatusSheetModel(summary, selectedTab)
    val headerTabs = statusSheetHeaderTabs(model) { selectedTab = it }

    PageBottomSheet(
        show = show,
        onDismissRequest = onDismissRequest,
        title = model.sheetTitle,
        headerBottomContent = headerTabs,
    ) {
        StatusSheetBody(
            effectiveTab = model.effectiveTab,
            summary = summary,
            conversation = conversation,
            onOpenTasks = onOpenTasks,
            onOpenSwarm = onOpenSwarm,
            onOpenAgentTree = onOpenAgentTree,
            onOpenScreenViewer = onOpenScreenViewer,
        )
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
private fun StatusSheetBody(
    effectiveTab: StatusSheetTab,
    summary: ComposerStatusSummary,
    conversation: Conversation,
    onOpenTasks: () -> Unit,
    onOpenSwarm: () -> Unit,
    onOpenAgentTree: () -> Unit,
    onOpenScreenViewer: () -> Unit,
) {
    val todos = summary.todos
    if (effectiveTab == StatusSheetTab.Todos && todos != null) {
        TodoSheetBody(
            todos = todos,
            conversation = conversation,
            agents = summary.agents,
            onOpenAgentTree = onOpenAgentTree,
            onOpenSwarm = onOpenSwarm,
            onOpenTasks = onOpenTasks,
            onOpenScreenViewer = onOpenScreenViewer,
        )
    } else {
        AgentsSheetBody(
            conversation = conversation,
            onOpenAgentTree = onOpenAgentTree,
            onOpenSwarm = onOpenSwarm,
            onOpenTasks = onOpenTasks,
            onOpenScreenViewer = onOpenScreenViewer,
        )
    }
}

@Composable
private fun TodoSheetBody(
    todos: TodoList,
    conversation: Conversation,
    agents: LaneAgentSummary?,
    onOpenAgentTree: () -> Unit,
    onOpenSwarm: () -> Unit,
    onOpenTasks: () -> Unit,
    onOpenScreenViewer: () -> Unit,
) {
    GlassSectionCard(insideMargin = PaddingValues(vertical = 4.dp)) {
        todos.entries.forEachIndexed { index, entry ->
            SheetTodoRow(entry = entry, showDivider = index > 0)
        }
    }
    if (agents != null) {
        val jumpTarget =
            resolveSheetJumpTarget(
                conversation = conversation,
                agents = agents,
                onOpenAgentTree = onOpenAgentTree,
                onOpenSwarm = onOpenSwarm,
                onOpenTasks = onOpenTasks,
                onOpenScreenViewer = onOpenScreenViewer,
            )
        SheetJumpCard(jumpTarget)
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
private fun SheetJumpCard(target: SheetJumpTarget) {
    val colors = MiuixTheme.colorScheme
    GlassSectionCard(insideMargin = PaddingValues(0.dp)) {
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .clickable(onClick = target.onClick)
                    .padding(horizontal = 16.dp, vertical = 13.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            StatusDot(tone = target.tone, breathing = target.breathing)
            Spacer(Modifier.width(10.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    text = target.title,
                    style =
                        MiuixTheme.textStyles.body2.copy(
                            fontSize = 15.sp,
                            fontWeight = FontWeight.Medium,
                        ),
                    color = statusTextColor(StatusTone.Running),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (!target.summary.isNullOrBlank()) {
                    Text(
                        text = target.summary,
                        style = MiuixTheme.textStyles.footnote1,
                        color = colors.onSurfaceVariantSummary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            Spacer(Modifier.width(8.dp))
            RowArrow()
        }
    }
}

@Composable
private fun AgentsSheetBody(
    conversation: Conversation,
    onOpenAgentTree: () -> Unit,
    onOpenSwarm: () -> Unit,
    onOpenTasks: () -> Unit,
    onOpenScreenViewer: () -> Unit,
) {
    val tree = conversation.agentTree?.takeIf { it.hasNonSwarm }
    val swarm = conversation.swarm?.takeIf { it.hasBoard }
    val extraTasks = extraBackgroundTasks(conversation)
    val alerts = LocalPlatform.current.alerts
    val screenPhone =
        conversation.phoneTools?.takeIf {
            alerts.overlayFocus !== conversation.overlay && it.agentDisplay != null
        }

    if (tree != null) {
        AgentTreeSectionCard(tree = tree, onOpenAgentTree = onOpenAgentTree)
    }
    if (swarm != null) {
        SwarmSectionCard(
            swarm = swarm,
            processAlive = conversation.isProcessAlive,
            onOpenSwarm = onOpenSwarm,
        )
    }
    if (extraTasks.isNotEmpty()) {
        BackgroundTasksSectionCard(tasks = extraTasks, onOpenTasks = onOpenTasks)
    }
    if (screenPhone != null) {
        VirtualScreenSectionCard(phone = screenPhone, onOpenViewer = onOpenScreenViewer)
    }
}

@Composable
private fun AgentTreeSectionCard(tree: ChatAgentTree, onOpenAgentTree: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    val entry = tree.entry
    val headerTone =
        entry?.stripTone?.let(::hubBoardTone)
            ?: if (tree.activeCount > 0) StatusTone.Running else StatusTone.Neutral
    val title =
        entry?.title?.ifBlank { null } ?: tree.title.ifBlank { Strings.tasksAgentTreeTitle() }
    GlassSectionCard(insideMargin = PaddingValues(vertical = 4.dp)) {
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .clickable(onClick = onOpenAgentTree)
                    .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            StatusDot(
                tone = headerTone,
                breathing = tree.activeCount > 0 && headerTone == StatusTone.Running,
            )
            Spacer(Modifier.width(10.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    text = title.singleLine(),
                    style = MiuixTheme.textStyles.headline1,
                    fontWeight = FontWeight.Medium,
                    color = colors.onBackground,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                val headline = entry?.stripHeadline?.ifBlank { null }
                if (headline != null && headline != title) {
                    Text(
                        text = headline,
                        style = MiuixTheme.textStyles.footnote1,
                        color = colors.onSurfaceVariantSummary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            RowArrow()
        }
        tree.roots.forEach { root ->
            AgentRootNodeRow(
                root = root,
                activeAction = tree.activeAction,
                onClick = onOpenAgentTree,
            )
        }
        SheetRowDivider(startIndent = 16.dp)
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .clickable(onClick = onOpenAgentTree)
                    .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = Strings.chatStatusOpenAgentTree(),
                style = MiuixTheme.textStyles.body2,
                fontWeight = FontWeight.Medium,
                color = statusTextColor(StatusTone.Running),
                modifier = Modifier.weight(1f),
            )
            RowArrow()
        }
    }
}

@Composable
private fun AgentRootNodeRow(
    root: ChatAgentTreeRoot,
    activeAction: String,
    onClick: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val title =
        root.label
            .ifBlank { root.role.ifBlank { root.typeName } }
            .ifBlank { Strings.tasksAgentTreeTitle() }
    val detail =
        if (root.status == "running" && activeAction.isNotBlank()) activeAction
        else root.typeName.takeIf { it.isNotBlank() && it != title }
    SheetRowDivider(startIndent = 34.dp)
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .clickable(onClick = onClick)
                .padding(horizontal = 16.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        StatusDot(
            tone = agentNodeDotTone(root.status),
            breathing = root.status.trim().lowercase() == "running",
        )
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(
                text = title.singleLine(),
                style = MiuixTheme.textStyles.body2,
                fontWeight = FontWeight.Medium,
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (!detail.isNullOrBlank()) {
                Text(
                    text = detail.singleLine(),
                    style = MiuixTheme.textStyles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        if (root.statusText.isNotBlank()) {
            Text(
                text = root.statusText,
                style = MiuixTheme.textStyles.footnote1,
                fontWeight = FontWeight.Medium,
                color = statusTextColor(agentNodeTextTone(root.status)),
                maxLines = 1,
                softWrap = false,
                modifier = Modifier.padding(start = 8.dp),
            )
        }
    }
}

@Composable
private fun SwarmSectionCard(
    swarm: SwarmState,
    processAlive: Boolean,
    onOpenSwarm: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val tone =
        when {
            swarm.alertCount > 0 -> StatusTone.Warning
            processAlive && swarm.workingCount > 0 -> StatusTone.Running
            else -> StatusTone.Neutral
        }
    GlassSectionCard(insideMargin = PaddingValues(vertical = 4.dp)) {
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .clickable(onClick = onOpenSwarm)
                    .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            StatusDot(tone = tone, breathing = tone == StatusTone.Running)
            Spacer(Modifier.width(10.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    text = swarm.title.ifBlank { Strings.tasksSwarmTitle() }.singleLine(),
                    style = MiuixTheme.textStyles.body2,
                    fontWeight = FontWeight.Medium,
                    color = colors.onBackground,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                val sub =
                    when {
                        swarm.remoteUnsupported -> Strings.tasksSwarmRemoteShort()
                        swarm.members.isEmpty() && swarm.readError.isNotBlank() ->
                            swarm.readError.trim()
                        processAlive && swarm.workingCount > 0 ->
                            Strings.tasksStripSwarmWorking(swarm.workingCount)
                        else -> Strings.tasksStripSwarmCount(swarm.members.size)
                    }
                Text(
                    text = sub,
                    style = MiuixTheme.textStyles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            RowArrow()
        }
    }
}

@Composable
private fun BackgroundTasksSectionCard(
    tasks: List<BackgroundTask>,
    onOpenTasks: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    GlassSectionCard(insideMargin = PaddingValues(vertical = 4.dp)) {
        tasks.forEachIndexed { index, task ->
            if (index > 0) SheetRowDivider(startIndent = 34.dp)
            Row(
                modifier =
                    Modifier.fillMaxWidth()
                        .clickable(onClick = onOpenTasks)
                        .padding(horizontal = 16.dp, vertical = 11.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                StatusDot(
                    tone = if (task.running) StatusTone.Running else StatusTone.Neutral,
                    breathing = task.running,
                )
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Text(
                        text = TaskLabels.title(task),
                        style = MiuixTheme.textStyles.body2,
                        fontWeight = FontWeight.Medium,
                        color = colors.onBackground,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = TaskLabels.kind(task),
                        style = MiuixTheme.textStyles.footnote1,
                        color = colors.onSurfaceVariantSummary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Text(
                    text = TaskLabels.state(task),
                    style = MiuixTheme.textStyles.footnote1,
                    color = taskStateColor(task.state),
                    maxLines = 1,
                    softWrap = false,
                    modifier = Modifier.padding(start = 8.dp, end = 4.dp),
                )
                RowArrow()
            }
        }
    }
}

@Composable
private fun VirtualScreenSectionCard(phone: PhoneTools, onOpenViewer: () -> Unit) {
    val screen = phone.agentDisplay ?: return
    val asleep by screen.asleep.collectAsState()
    val colors = MiuixTheme.colorScheme
    GlassSectionCard(insideMargin = PaddingValues(vertical = 4.dp)) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            StatusDot(
                tone = if (asleep) StatusTone.Neutral else StatusTone.Running,
                breathing = !asleep,
            )
            Spacer(Modifier.width(10.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    text =
                        if (asleep) Strings.chatAgentDisplayAsleep()
                        else Strings.chatAgentDisplay(),
                    style = MiuixTheme.textStyles.body2,
                    fontWeight = FontWeight.Medium,
                    color = colors.onBackground,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = phone.agentDisplayApp ?: Strings.chatNoAppOpen(),
                    style = MiuixTheme.textStyles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Spacer(Modifier.width(8.dp))
            ActionPill(
                text = Strings.chatStatusVirtualScreenOpen(),
                onClick = onOpenViewer,
                primary = true,
            )
        }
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

private fun resolveSheetJumpTarget(
    conversation: Conversation,
    agents: LaneAgentSummary,
    onOpenAgentTree: () -> Unit,
    onOpenSwarm: () -> Unit,
    onOpenTasks: () -> Unit,
    onOpenScreenViewer: () -> Unit,
): SheetJumpTarget =
    when {
        agents.hasTree -> {
            val tree = conversation.agentTree
            val summary =
                tree?.entry?.activeDetail?.ifBlank { null }
                    ?: tree
                        ?.roots
                        ?.firstOrNull()
                        ?.let { root ->
                            root.label.ifBlank { root.role.ifBlank { root.typeName } }
                        }
                        ?.ifBlank { null }
                    ?: tree?.activeLabel?.ifBlank { null }
            SheetJumpTarget(
                title = Strings.chatStatusOpenAgentTree(),
                summary = summary,
                tone = agents.tone,
                breathing = agents.breathing,
                onClick = onOpenAgentTree,
            )
        }
        agents.hasSwarm ->
            SheetJumpTarget(
                title = Strings.chatStatusOpenSwarm(),
                summary = conversation.swarm?.title?.ifBlank { null },
                tone = agents.tone,
                breathing = agents.breathing,
                onClick = onOpenSwarm,
            )
        agents.hasExtraTasks ->
            SheetJumpTarget(
                title = Strings.chatStatusOpenTasks(),
                summary =
                    extraBackgroundTasks(conversation)
                        .firstOrNull { it.running }
                        ?.let(TaskLabels::title),
                tone = agents.tone,
                breathing = agents.breathing,
                onClick = onOpenTasks,
            )
        else ->
            SheetJumpTarget(
                title = Strings.chatAgentDisplay(),
                summary = conversation.phoneTools?.agentDisplayApp ?: Strings.chatNoAppOpen(),
                tone = agents.tone,
                breathing = agents.breathing,
                onClick = onOpenScreenViewer,
            )
    }
