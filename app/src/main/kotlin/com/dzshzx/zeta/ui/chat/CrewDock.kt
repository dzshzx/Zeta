package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedContentTransitionScope
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.ContentTransform
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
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
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.graphicsLayer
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
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Density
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
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaMotion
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

internal val DockRowHeight = ZetaControlSize.Lg
private val DockPadding = ZetaSpacing.Lg
private val DockIconSize = ZetaIconSize.Xl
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

internal const val DockHeaderFadeInDelayMs = 80

internal fun <S> AnimatedContentTransitionScope<S>.dockHeaderContentTransform(): ContentTransform =
    (fadeIn(ZetaMotion.effectsTweenFast(delayMillis = DockHeaderFadeInDelayMs)) togetherWith
            fadeOut(ZetaMotion.EffectsFast))
        .using(null)

@Composable
internal fun <S> RowScope.DockHeaderAnimatedContent(
    targetState: S,
    label: String,
    content: @Composable (S) -> Unit,
) {
    AnimatedContent(
        targetState = targetState,
        transitionSpec = { dockHeaderContentTransform() },
        contentAlignment = Alignment.CenterStart,
        label = label,
        modifier = Modifier.weight(1f),
    ) { state ->
        content(state)
    }
}

@Composable
internal fun rememberExpandState(
    expanded: Boolean,
    vararg keys: Any?,
): MutableTransitionState<Boolean> =
    remember(*keys) { MutableTransitionState(expanded) }.also { it.targetState = expanded }

@Composable
private fun DockFoldBody(
    expandState: MutableTransitionState<Boolean>,
    content: @Composable () -> Unit,
) {
    AnimatedVisibility(
        visibleState = expandState,
        enter = foldEnter(Alignment.Top),
        exit = foldExit(Alignment.Top),
        modifier = Modifier.fillMaxWidth(),
    ) {
        content()
    }
}

@Composable
private fun DockFoldSection(
    body: @Composable () -> Unit,
    footer: @Composable () -> Unit,
) {
    BottomAnchoredColumn(
        modifier = Modifier.fillMaxWidth(),
        top = { DockBody(body) },
        bottom = footer,
    )
}

@Composable
private fun DockFoldBody(
    expandState: MutableTransitionState<Boolean>,
    body: @Composable () -> Unit,
    footer: @Composable () -> Unit,
) {
    DockFoldBody(expandState) { DockFoldSection(body = body, footer = footer) }
}

@Composable
internal fun AgentDock(
    summary: LaneAgentSummary,
    expanded: Boolean,
    onToggle: () -> Unit,
    onAll: () -> Unit,
    modifier: Modifier,
    expandState: MutableTransitionState<Boolean> = rememberExpandState(expanded),
    rows: () -> List<SheetRow>,
) {
    val pages = LocalCrewPages.current
    expandState.targetState = expanded
    val showActivity = !expanded && summary.activity.isNotBlank()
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
            DockHeaderAnimatedContent(
                targetState = showActivity,
                label = "agent-dock-header",
            ) { showingActivity ->
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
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
                        modifier = if (showingActivity) Modifier else Modifier.weight(1f),
                    )
                    if (showingActivity) {
                        Spacer(Modifier.width(ZetaSpacing.Sm))
                        Text(
                            summary.activity,
                            style =
                                MiuixTheme.textStyles.footnote1.copy(fontFeatureSettings = "tnum"),
                            color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            }
        }
        DockFoldBody(expandState) {
            val all = whileStarted(rows)
            val active = all.filter { it.agent?.active == true }
            // 本轮的最后一个代理做完后，主会话可能仍在收尾。
            val shown = active.ifEmpty { all.take(summary.count) }
            DockFoldSection(
                body = {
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
                },
                footer = { DockFooter(Strings.chatStatusTabAgents(all.size), onAll) },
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
    expandState: MutableTransitionState<Boolean> =
        rememberExpandState(expanded, content.crew != null, content.runs.firstOrNull()?.id),
    collapsedMaxWidthPx: Int = Int.MAX_VALUE,
) {
    val pages = LocalCrewPages.current
    expandState.targetState = expanded
    val crew = content.crew
    if (crew != null) {
        SwarmDock(
            crew = crew,
            expanded = expanded,
            expandState = expandState,
            onToggle = onToggle,
            onOpen = pages.openSwarm,
            onOpenMember = pages.openSubagent,
            modifier = modifier,
            collapsedMaxWidthPx = collapsedMaxWidthPx,
        )
    } else {
        WorkflowDock(
            runs = content.runs,
            expanded = expanded,
            expandState = expandState,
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
    val chevronRotation by
        animateFloatAsState(
            targetValue = if (expanded) 180f else 0f,
            animationSpec = ZetaMotion.SpatialSnappy,
            label = "dock-chevron",
        )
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
                .padding(horizontal = DockPadding, vertical = ZetaSpacing.Xs),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icon, null, Modifier.size(DockIconSize), tint = colors.onBackground)
        Spacer(Modifier.width(DockGap))
        content()
        Spacer(Modifier.width(DockGap))
        Icon(
            imageVector = ZetaIcons.ChevronUp,
            contentDescription = null,
            modifier = Modifier.size(ZetaIconSize.Xs).graphicsLayer { rotationZ = chevronRotation },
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
                    .heightIn(min = ZetaControlSize.Touch)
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
    val collapsed = !expanded
    val collapsedDescription = if (collapsed) workflowDockCollapsedDescription(runs) else ""
    DockPanel(modifier, WorkflowDockTag) {
        DockHeader(
            icon = ZetaIcons.Workflow,
            expanded = expanded,
            description = collapsedDescription,
            onToggle = onToggle,
        ) {
            DockHeaderAnimatedContent(
                targetState = collapsed,
                label = "workflow-dock-header",
            ) { isCollapsed ->
                if (isCollapsed) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        WorkflowDockLineContent(runs)
                    }
                } else {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        DockTitle(
                            single?.title ?: Strings.workflowDockMany(runs.size),
                            Modifier.weight(1f).semantics { heading() },
                        )
                    }
                }
            }
        }
        DockFoldBody(
            expandState = expandState,
            body = {
                if (single != null) {
                    WorkflowPhaseRows(single.phases)
                } else {
                    runs.forEachIndexed { index, run ->
                        if (index > 0) DockDivider()
                        WorkflowRunRow(run, onClick = { onOpen(run.id) })
                        WorkflowPhaseRows(run.phases)
                    }
                }
            },
            footer = {
                if (single != null) {
                    DockFooter(Strings.workflowOpenPage(), onClick = { onOpen(single.id) })
                }
            },
        )
    }
}

private fun workflowDockCollapsedDescription(runs: List<WorkflowRun>): String {
    val single = runs.singleOrNull()
    val phase = single?.currentPhase
    val title =
        when {
            single == null -> Strings.workflowDockMany(runs.size)
            phase == null -> single.title
            else -> phase.title
        }
    val ended = phase?.ended ?: runs.sumOf { it.ended }
    val total = phase?.total ?: runs.sumOf { it.total }
    val progress = phase?.progress ?: "$ended/$total"
    return listOfNotNull(single?.title, title, progress).distinct().joinToString(" ")
}

@Composable
private fun RowScope.WorkflowDockLineContent(runs: List<WorkflowRun>) {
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
    if (total <= 0) {
        DockTitle(title)
        return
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
                    .heightIn(min = ZetaControlSize.Sm)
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
    collapsedMaxWidthPx: Int = Int.MAX_VALUE,
) {
    val collapsed = !expanded
    val density = LocalDensity.current
    val collapsedContentMaxWidthPx = collapsedSwarmContentMaxWidthPx(density, collapsedMaxWidthPx)
    DockPanel(modifier, SwarmDockTag) {
        DockHeader(
            icon = ZetaIcons.SwarmTeam,
            expanded = expanded,
            description = if (collapsed) swarmDockDescription(crew) else "",
            onToggle = onToggle,
        ) {
            DockHeaderAnimatedContent(
                targetState = collapsed,
                label = "swarm-dock-header",
            ) { isCollapsed ->
                if (isCollapsed) {
                    AvatarRow(
                        members = crew.members,
                        modifier = Modifier.fillMaxWidth(),
                        collapsedContentMaxWidthPx = collapsedContentMaxWidthPx,
                    )
                } else {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        DockTitle(crew.title, Modifier.weight(1f).semantics { heading() })
                    }
                }
            }
        }
        DockFoldBody(
            expandState = expandState,
            body = { crew.members.forEach { DockMemberRow(it, onOpenMember) } },
            footer = { DockFooter(Strings.swarmOpenBoard(), onClick = onOpen) },
        )
    }
}

private fun swarmDockDescription(crew: SwarmCrew): String =
    (listOf(crew.title) +
            crew.members
                .filter { it.alert.isNotEmpty() || it.working }
                .map { listOf(it.name, it.alert).filter(String::isNotEmpty).joinToString(" ") })
        .joinToString(Strings.commonListSeparator())

private val DockAvatar = 28.dp
private val DockAvatarGap = ZetaSpacing.Sm

internal fun collapsedSwarmContentMaxWidthPx(
    density: Density,
    collapsedDockMaxWidthPx: Int,
): Int =
    if (
        collapsedDockMaxWidthPx == Int.MAX_VALUE || collapsedDockMaxWidthPx == Constraints.Infinity
    ) {
        Int.MAX_VALUE
    } else {
        val headerChromePx =
            with(density) {
                DockPadding.roundToPx() * 2 +
                    DockIconSize.roundToPx() +
                    DockGap.roundToPx() * 2 +
                    ZetaIconSize.Xs.roundToPx()
            }
        (collapsedDockMaxWidthPx - headerChromePx).coerceAtLeast(0)
    }

internal fun swarmAvatarShownCount(
    memberCount: Int,
    availableWidthPx: Int,
    density: Density,
    collapsedContentMaxWidthPx: Int = Int.MAX_VALUE,
): Int {
    if (memberCount <= 0) return 0
    val budgetPx = minOf(availableWidthPx, collapsedContentMaxWidthPx).coerceAtLeast(0)
    val avatarPx = with(density) { DockAvatar.roundToPx() }
    val gapPx = with(density) { DockAvatarGap.roundToPx() }
    if (budgetPx >= Int.MAX_VALUE - gapPx) return memberCount
    val stridePx = (avatarPx + gapPx).coerceAtLeast(1)
    val slots = (budgetPx + gapPx) / stridePx
    return if (memberCount <= slots) memberCount else (slots - 1).coerceAtLeast(0)
}

@Composable
private fun AvatarRow(
    members: List<SwarmCrewMember>,
    modifier: Modifier,
    collapsedContentMaxWidthPx: Int = Int.MAX_VALUE,
) {
    val density = LocalDensity.current
    BoxWithConstraints(modifier, contentAlignment = Alignment.CenterStart) {
        val shownCount =
            swarmAvatarShownCount(
                memberCount = members.size,
                availableWidthPx = constraints.maxWidth,
                density = density,
                collapsedContentMaxWidthPx = collapsedContentMaxWidthPx,
            )
        val shown = members.take(shownCount)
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
                .heightIn(min = DockRowHeight)
                .then(
                    if (clickable) {
                        Modifier.clickable(role = Role.Button) { onOpenMember(member.id) }
                    } else {
                        Modifier
                    },
                )
                .padding(horizontal = DockPadding, vertical = ZetaSpacing.Xs)
                .semantics(mergeDescendants = true) {},
        verticalAlignment = Alignment.CenterVertically,
    ) {
        SwarmAvatar(member, diameter = 30.dp)
        Spacer(Modifier.width(ZetaSpacing.Md))
        Column(Modifier.weight(1f)) {
            SwarmMemberName(member)
            SwarmMemberNow(member)
        }
        if (clickable) {
            Spacer(Modifier.width(ZetaSpacing.Sm))
            RowArrow()
        }
    }
}
