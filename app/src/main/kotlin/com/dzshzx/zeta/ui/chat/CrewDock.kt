package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.conv.SwarmCrew
import com.dzshzx.zeta.core.conv.SwarmCrewMember
import com.dzshzx.zeta.core.conv.WorkflowMark
import com.dzshzx.zeta.core.conv.WorkflowPhase
import com.dzshzx.zeta.core.conv.WorkflowRun
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.AgentAvatar
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.SwarmAvatar
import com.dzshzx.zeta.ui.components.SwarmMemberName
import com.dzshzx.zeta.ui.components.SwarmMemberNow
import com.dzshzx.zeta.ui.components.WorkflowBar
import com.dzshzx.zeta.ui.components.WorkflowMarkIcon
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.foldEnter
import com.dzshzx.zeta.ui.components.foldExit
import com.dzshzx.zeta.ui.components.miuix.ChatPanelShape
import com.dzshzx.zeta.ui.components.miuix.InPanelSurface
import com.dzshzx.zeta.ui.components.miuix.PanelRowDivider
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.chatPanelSurface
import com.dzshzx.zeta.ui.components.overflowFade
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.whileStarted
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Immutable
internal class CrewPages(
    val openWorkflow: (String) -> Unit,
    val openSwarm: () -> Unit,
    val openSubagent: (String) -> Unit = {},
    val openTask: (String) -> Unit = {},
)

internal val LocalCrewPages = staticCompositionLocalOf { CrewPages({}, {}) }

internal val DockRowHeight = 40.dp
private val DockPadding = 16.dp
private val DockIconSize = 20.dp
private val DockGap = 10.dp

internal const val WorkflowDockTag = "workflow-dock"
internal const val SwarmDockTag = "swarm-dock"

@Immutable internal data class CrewDockContent(val runs: List<WorkflowRun>, val crew: SwarmCrew?)

@Composable
internal fun crewDockContent(conversation: Conversation): CrewDockContent? {
    val content =
        remember(conversation) {
            derivedStateOf {
                val runs = conversation.workflows.filter { it.running }
                val crew = conversation.swarmCrew?.takeIf { it.live && runs.isEmpty() }
                if (runs.isEmpty() && crew == null) null else CrewDockContent(runs, crew)
            }
        }
    return whileStarted { content.value }
}

@Composable
internal fun AgentDock(
    summary: LaneAgentSummary,
    expanded: Boolean,
    onToggle: () -> Unit,
    onAll: () -> Unit,
    modifier: Modifier,
    rows: () -> List<SheetRow>,
) {
    val pages = LocalCrewPages.current
    val expandState = remember { MutableTransitionState(expanded) }
    expandState.targetState = expanded
    val settledCollapsed = !expandState.targetState && !expandState.currentState
    val showActivity = settledCollapsed && summary.activity.isNotBlank()
    val description =
        Strings.chatLaneAgentsA11y(
            if (showActivity) "${summary.label} ${summary.activity}" else summary.label,
        )
    DockPanel(modifier, "agent-dock") {
        DockHeader(
            icon = ZetaIcons.Ultra,
            expanded = expanded,
            description = description,
            onToggle = onToggle,
        ) {
            Text(
                summary.label,
                style = dockTextStyle(),
                color =
                    if (summary.tone == StatusTone.Warning) statusTextColor(summary.tone)
                    else MiuixTheme.colorScheme.onBackground,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
                modifier = if (showActivity) Modifier else Modifier.weight(1f),
            )
            if (showActivity) {
                Spacer(Modifier.width(ZetaSpacing.Sm))
                Text(
                    summary.activity,
                    style = MiuixTheme.textStyles.footnote1.copy(fontFeatureSettings = "tnum"),
                    color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }
        }
        AnimatedVisibility(
            visibleState = expandState,
            enter = foldEnter(Alignment.Top),
            exit = foldExit(Alignment.Top),
            modifier = Modifier.fillMaxWidth(),
        ) {
            val all = whileStarted(rows)
            val active = all.filter { it.agent?.active == true }
            // 本轮的最后一个代理做完后，主会话可能仍在收尾。
            val shown = active.ifEmpty { all.take(summary.count) }
            BottomAnchoredColumn(
                modifier = Modifier.fillMaxWidth(),
                top = {
                    DockBody {
                        shown.forEach { row ->
                            val agent = requireNotNull(row.agent)
                            Row(
                                Modifier.fillMaxWidth()
                                    .heightIn(min = DockRowHeight)
                                    .clickable(role = Role.Button) {
                                        when (val target = row.target) {
                                            is SheetTarget.Subagent -> pages.openSubagent(target.id)
                                            is SheetTarget.Task -> pages.openTask(target.id)
                                            else -> onAll()
                                        }
                                    }
                                    .padding(horizontal = DockPadding, vertical = ZetaSpacing.Xs),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                AgentAvatar(agent.id, DockIconSize)
                                Spacer(Modifier.width(DockGap))
                                Column(Modifier.weight(1f)) {
                                    Row(verticalAlignment = Alignment.CenterVertically) {
                                        DockTitle(row.title, Modifier.weight(1f, fill = false))
                                        Spacer(Modifier.width(ZetaSpacing.Sm))
                                        Text(
                                            row.fullStatus.ifBlank {
                                                if (agent.active) Strings.chatWorking()
                                                else Strings.tasksStateEnded()
                                            },
                                            style = dockTextStyle(),
                                            color =
                                                if (row.statusTone == StatusTone.Error)
                                                    statusTextColor(row.statusTone)
                                                else MiuixTheme.colorScheme.onSurfaceVariantSummary,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    if (row.detail.isNotBlank()) {
                                        Text(
                                            row.detail,
                                            style = MiuixTheme.textStyles.footnote1,
                                            color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }
                            }
                        }
                    }
                },
                bottom = { DockFooter(Strings.chatStatusTabAgents(all.size), onAll) },
            )
        }
    }
}

@Composable
internal fun CrewDock(
    content: CrewDockContent,
    expanded: Boolean,
    onToggle: () -> Unit,
    modifier: Modifier = Modifier,
    expandState: MutableTransitionState<Boolean>? = null,
) {
    val pages = LocalCrewPages.current
    val resolvedExpandState = expandState ?: remember { MutableTransitionState(expanded) }
    resolvedExpandState.targetState = expanded
    val crew = content.crew
    if (crew != null) {
        SwarmDock(
            crew = crew,
            expanded = expanded,
            expandState = resolvedExpandState,
            onToggle = onToggle,
            onOpen = pages.openSwarm,
            onOpenMember = pages.openSubagent,
            modifier = modifier,
        )
    } else {
        WorkflowDock(
            runs = content.runs,
            expanded = expanded,
            expandState = resolvedExpandState,
            onToggle = onToggle,
            onOpen = pages.openWorkflow,
            modifier = modifier,
        )
    }
}

@Composable
private fun DockPanel(
    modifier: Modifier,
    tag: String,
    content: @Composable ColumnScope.() -> Unit,
) {
    Box(modifier.testTag(tag)) {
        Box(Modifier.matchParentSize().chatPanelSurface())
        InPanelSurface {
            Column(
                Modifier.fillMaxWidth().clip(ChatPanelShape),
                content = content,
            )
        }
    }
}

private val DockBodyMaxHeight = 220.dp
private val DockBodyBottomPadding = 6.dp

@Composable
private fun DockBody(content: @Composable () -> Unit) {
    val scroll = rememberScrollState()
    Column(
        Modifier.fillMaxWidth()
            .heightIn(max = DockBodyMaxHeight)
            .overflowFade(scroll)
            .verticalScroll(scroll)
            .padding(bottom = DockBodyBottomPadding),
    ) {
        content()
    }
}

@Composable
private fun DockHeader(
    icon: ImageVector,
    expanded: Boolean,
    description: String,
    onToggle: () -> Unit,
    content: @Composable RowScope.() -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .heightIn(min = DockRowHeight)
                .clickable(
                    role = Role.Button,
                    onClickLabel = if (expanded) Strings.chatCollapse() else Strings.chatExpand(),
                    onClick = onToggle,
                )
                .semantics { if (description.isNotEmpty()) contentDescription = description }
                .padding(horizontal = DockPadding, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icon, null, Modifier.size(DockIconSize), tint = colors.onBackground)
        Spacer(Modifier.width(DockGap))
        content()
        Spacer(Modifier.width(DockGap))
        Icon(
            imageVector = if (expanded) ZetaIcons.ChevronDown else ZetaIcons.ChevronUp,
            contentDescription = null,
            modifier = Modifier.size(12.dp),
            tint = colors.onSurfaceVariantActions,
        )
    }
}

@Composable
private fun RowScope.DockTitle(text: String, modifier: Modifier = Modifier.weight(1f)) {
    Text(
        text = text,
        style = dockTextStyle(),
        fontWeight = ZetaFontWeight.ItemTitle,
        color = MiuixTheme.colorScheme.onBackground,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier = modifier,
    )
}

@Composable
private fun DockFooter(text: String, onClick: () -> Unit) {
    Column(Modifier.fillMaxWidth()) {
        DockDivider()
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .heightIn(min = 44.dp)
                    .clickable(role = Role.Button, onClick = onClick)
                    .padding(horizontal = DockPadding),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = text,
                style = dockTextStyle(),
                color = MiuixTheme.colorScheme.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            RowArrow()
        }
    }
}

@Composable private fun DockDivider() = PanelRowDivider(DockPadding, DockPadding)

@Composable
private fun dockTextStyle(): TextStyle =
    MiuixTheme.textStyles.body2.copy(fontFeatureSettings = "tnum")

@Composable
private fun WorkflowDock(
    runs: List<WorkflowRun>,
    expanded: Boolean,
    expandState: MutableTransitionState<Boolean>,
    onToggle: () -> Unit,
    onOpen: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val single = runs.singleOrNull()
    val settledCollapsed = !expandState.targetState && !expandState.currentState
    DockPanel(modifier, WorkflowDockTag) {
        if (settledCollapsed) {
            WorkflowDockLine(runs, onToggle)
        } else {
            DockHeader(
                icon = ZetaIcons.Workflow,
                expanded = expanded,
                description = "",
                onToggle = onToggle,
            ) {
                DockTitle(
                    single?.title ?: Strings.workflowDockMany(runs.size),
                    Modifier.weight(1f).semantics { heading() },
                )
            }
        }
        AnimatedVisibility(
            visibleState = expandState,
            enter = foldEnter(Alignment.Top),
            exit = foldExit(Alignment.Top),
            modifier = Modifier.fillMaxWidth(),
        ) {
            BottomAnchoredColumn(
                modifier = Modifier.fillMaxWidth(),
                top = {
                    DockBody {
                        if (single != null) {
                            WorkflowPhaseRows(single.phases)
                        } else {
                            runs.forEachIndexed { index, run ->
                                if (index > 0) DockDivider()
                                WorkflowRunRow(run, onClick = { onOpen(run.id) })
                                WorkflowPhaseRows(run.phases)
                            }
                        }
                    }
                },
                bottom = {
                    if (single != null) {
                        DockFooter(Strings.workflowOpenPage(), onClick = { onOpen(single.id) })
                    }
                },
            )
        }
    }
}

@Composable
private fun WorkflowDockLine(runs: List<WorkflowRun>, onToggle: () -> Unit) {
    val single = runs.singleOrNull()
    val phase = single?.currentPhase
    val title =
        when {
            single == null -> Strings.workflowDockMany(runs.size)
            phase == null -> single.title
            else -> phase.title
        }
    val ended = phase?.ended ?: runs.sumOf { it.ended }
    val failed = phase?.failed ?: runs.sumOf { it.failed }
    val total = phase?.total ?: runs.sumOf { it.total }
    val progress = phase?.progress ?: "$ended/$total"
    DockHeader(
        icon = ZetaIcons.Workflow,
        expanded = false,
        description = listOfNotNull(single?.title, title, progress).distinct().joinToString(" "),
        onToggle = onToggle,
    ) {
        if (total <= 0) {
            DockTitle(title)
            return@DockHeader
        }
        DockTitle(title, Modifier.widthIn(max = 160.dp))
        Spacer(Modifier.width(DockGap))
        WorkflowBar(ended, failed, total, Modifier.weight(1f))
        Spacer(Modifier.width(DockGap))
        Text(
            text = progress,
            style = dockTextStyle(),
            color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun WorkflowRunRow(run: WorkflowRun, onClick: () -> Unit) {
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .heightIn(min = DockRowHeight)
                .clickable(role = Role.Button, onClick = onClick)
                .padding(horizontal = DockPadding),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        DockTitle(run.title)
        RowArrow()
    }
}

@Composable
private fun WorkflowPhaseRows(phases: List<WorkflowPhase>) {
    val style = dockTextStyle()
    val titleWidth = rememberWidest(phases.map { it.title }, style).coerceAtMost(132.dp)
    val endWidth = rememberWidest(phases.map { it.progress }, style)
    phases.forEach { phase ->
        val pending = phase.mark == WorkflowMark.Pending
        val colors = MiuixTheme.colorScheme
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .heightIn(min = 32.dp)
                    .padding(horizontal = DockPadding)
                    .semantics(mergeDescendants = true) {},
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.width(DockIconSize), contentAlignment = Alignment.Center) {
                WorkflowMarkIcon(phase.mark)
            }
            Spacer(Modifier.width(DockGap))
            Text(
                text = phase.title,
                style = style,
                color = if (pending) colors.onSurfaceVariantSummary else colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.width(titleWidth),
            )
            Spacer(Modifier.width(DockGap))
            WorkflowBar(phase.ended, phase.failed, phase.total, Modifier.weight(1f))
            Spacer(Modifier.width(DockGap))
            Text(
                text = phase.progress,
                style = style,
                color = colors.onSurfaceVariantSummary,
                textAlign = TextAlign.End,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.width(endWidth),
            )
        }
    }
}

@Composable
private fun rememberWidest(texts: List<String>, style: TextStyle): Dp {
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    return remember(texts, style, density) {
        val widest = texts.maxOfOrNull { measurer.measure(it, style, maxLines = 1).size.width } ?: 0
        with(density) { (widest + 1).toDp() }
    }
}

@Composable
private fun SwarmDock(
    crew: SwarmCrew,
    expanded: Boolean,
    expandState: MutableTransitionState<Boolean>,
    onToggle: () -> Unit,
    onOpen: () -> Unit,
    onOpenMember: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val settledCollapsed = !expandState.targetState && !expandState.currentState
    DockPanel(modifier, SwarmDockTag) {
        if (settledCollapsed) {
            DockHeader(
                icon = ZetaIcons.SwarmTeam,
                expanded = false,
                description = swarmDockDescription(crew),
                onToggle = onToggle,
            ) {
                AvatarRow(crew.members, Modifier.weight(1f))
            }
        } else {
            DockHeader(
                icon = ZetaIcons.SwarmTeam,
                expanded = expanded,
                description = "",
                onToggle = onToggle,
            ) {
                DockTitle(crew.title, Modifier.weight(1f).semantics { heading() })
            }
        }
        AnimatedVisibility(
            visibleState = expandState,
            enter = foldEnter(Alignment.Top),
            exit = foldExit(Alignment.Top),
            modifier = Modifier.fillMaxWidth(),
        ) {
            BottomAnchoredColumn(
                modifier = Modifier.fillMaxWidth(),
                top = {
                    DockBody {
                        crew.members.forEach { DockMemberRow(it, onOpenMember) }
                    }
                },
                bottom = { DockFooter(Strings.swarmOpenBoard(), onClick = onOpen) },
            )
        }
    }
}

private fun swarmDockDescription(crew: SwarmCrew): String =
    (listOf(crew.title) +
            crew.members
                .filter { it.alert.isNotEmpty() || it.working }
                .map { listOf(it.name, it.alert).filter(String::isNotEmpty).joinToString(" ") })
        .joinToString(Strings.commonListSeparator())

private val DockAvatar = 28.dp
private val DockAvatarGap = 8.dp

@Composable
private fun AvatarRow(members: List<SwarmCrewMember>, modifier: Modifier) {
    BoxWithConstraints(modifier, contentAlignment = Alignment.CenterStart) {
        val slots = ((maxWidth + DockAvatarGap) / (DockAvatar + DockAvatarGap)).toInt()
        val shown =
            if (members.size <= slots) members else members.take((slots - 1).coerceAtLeast(0))
        Row(
            horizontalArrangement = Arrangement.spacedBy(DockAvatarGap),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            shown.forEach { SwarmAvatar(it, diameter = DockAvatar) }
            if (shown.size < members.size) {
                Text(
                    text = "+${members.size - shown.size}",
                    style = dockTextStyle(),
                    color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
private fun DockMemberRow(member: SwarmCrewMember, onOpenMember: (String) -> Unit) {
    val clickable = member.id.isNotEmpty()
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .heightIn(min = 40.dp)
                .then(
                    if (clickable) {
                        Modifier.clickable(role = Role.Button) { onOpenMember(member.id) }
                    } else {
                        Modifier
                    },
                )
                .padding(horizontal = DockPadding, vertical = 4.dp)
                .semantics(mergeDescendants = true) {},
        verticalAlignment = Alignment.CenterVertically,
    ) {
        SwarmAvatar(member, diameter = 30.dp)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            SwarmMemberName(member)
            SwarmMemberNow(member)
        }
        if (clickable) {
            Spacer(Modifier.width(8.dp))
            RowArrow()
        }
    }
}
