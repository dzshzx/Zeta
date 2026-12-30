package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.testTag
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.zIndex
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.FloatingBarPlacement
import com.dzshzx.zeta.ui.components.FloatingBarVisibility
import com.dzshzx.zeta.ui.components.InlineTrailingVisibility
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.fill16
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.AnchoredTooltip
import com.dzshzx.zeta.ui.components.miuix.InPanelSurface
import com.dzshzx.zeta.ui.components.miuix.SolidSurface
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.floatSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.solidCapsule
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.tintFill
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.tasks.extraBackgroundTasks
import com.dzshzx.zeta.ui.tasks.hubBoardTone
import top.yukonga.miuix.kmp.basic.CircularProgressIndicator
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val LanePillHeight = ZetaControlSize.Md

@Immutable private data class CrewSlot(val content: CrewDockContent?)

@Immutable
private data class TodoBadgeSnapshot(
    val todos: TodoList,
    val position: Int,
    val summary: String,
)

private enum class StandaloneLaneMode {
    Todo,
    AgentDock,
    AgentRow,
    Empty,
}

@Immutable
internal data class LaneAgentSummary(
    val label: String,
    val activity: String,
    val tone: StatusTone,
    val breathing: Boolean,
    val count: Int,
    val agentsOnly: Boolean,
)

@Immutable internal data class BackgroundEntries(val total: Int)

@Immutable
internal data class ComposerStatusSummary(
    val agents: LaneAgentSummary?,
    val background: BackgroundEntries?,
    val todos: TodoList?,
    val todoPosition: Int,
    val todoSummary: String,
)

internal class LaneSummaryRetainer {
    private var retained: ComposerStatusSummary? = null

    fun resolve(
        summary: ComposerStatusSummary,
        laneVisible: Boolean,
    ): ComposerStatusSummary {
        if (laneVisible) retained = summary
        return if (laneVisible) summary else (retained ?: summary)
    }
}

@Composable
internal fun ComposerStatusLane(
    conversation: Conversation,
    follow: FollowBottom,
    flow: ChatFlowState,
    modifier: Modifier = Modifier,
    collapsePanelsTick: Int = 0,
    onBeforeExpandPanel: (() -> Unit)? = null,
) {
    val summary = rememberComposerStatusSummary(conversation)
    val crew = crewDockContent(conversation)
    val hasBadges = summary.agents != null || summary.todos != null
    val standaloneVisible = follow.following && hasBadges
    val laneVisible = crew != null || standaloneVisible
    val shownCrew = rememberRetained(CrewSlot(crew).takeIf { laneVisible })?.content
    val summaryRetainer = remember { LaneSummaryRetainer() }
    val shownSummary = summaryRetainer.resolve(summary, laneVisible)
    FloatingBarVisibility(
        visible = laneVisible,
        placement = FloatingBarPlacement.AboveBottom,
        label = "composer-status-lane",
    ) {
        val openAgents = { flow.openStatusSheet(StatusSheetTab.Agents) }
        val openTodos = { flow.openStatusSheet(StatusSheetTab.Todos) }
        AnimatedContent(
            targetState = shownCrew != null,
            transitionSpec = {
                (fadeIn(ZetaMotion.EffectsFast) togetherWith fadeOut(ZetaMotion.EffectsFast)).using(
                    SizeTransform(clip = false),
                )
            },
            label = "composer-status-lane-mode",
            modifier = modifier.fillMaxWidth(),
        ) { inCrewMode ->
            if (inCrewMode && shownCrew != null) {
                val isSwarm = shownCrew.crew != null
                val firstRunId = shownCrew.runs.firstOrNull()?.id
                key(conversation.key, isSwarm, firstRunId) {
                    var expanded by
                        rememberSaveable(conversation.key, isSwarm, firstRunId) {
                            mutableStateOf(false)
                        }
                    CollapseOnTick(collapsePanelsTick) { expanded = false }
                    val expandState =
                        rememberExpandState(expanded, conversation.key, isSwarm, firstRunId)
                    val collapsed = !expanded
                    val liveTodoSnapshot =
                        shownSummary.todos?.let {
                            TodoBadgeSnapshot(
                                it,
                                shownSummary.todoPosition,
                                shownSummary.todoSummary,
                            )
                        }
                    val retainedTodo = rememberRetained(liveTodoSnapshot)
                    val liveAgents = shownSummary.agents
                    val retainedAgents = rememberRetained(liveAgents)
                    val activeBadgeCount =
                        (if (liveTodoSnapshot != null) 1 else 0) +
                            (if (liveAgents != null) 1 else 0)
                    val density = LocalDensity.current
                    val badgeSize = scaledLaneBadgeSize(DockRowHeight)
                    val singleBadgeSlotPx =
                        with(density) { ZetaSpacing.Sm.roundToPx() + badgeSize.roundToPx() }
                    BoxWithConstraints(Modifier.fillMaxWidth()) {
                        val collapsedDockMaxWidthPx =
                            if (!constraints.hasBoundedWidth) {
                                Int.MAX_VALUE
                            } else {
                                (constraints.maxWidth - activeBadgeCount * singleBadgeSlotPx)
                                    .coerceAtLeast(0)
                            }
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            CrewDock(
                                content = shownCrew,
                                expanded = expanded,
                                onToggle = {
                                    if (!expanded) onBeforeExpandPanel?.invoke()
                                    expanded = !expanded
                                },
                                modifier = Modifier.weight(1f).zIndex(1f),
                                expandState = expandState,
                                collapsedMaxWidthPx = collapsedDockMaxWidthPx,
                            )
                            InlineTrailingVisibility(
                                visible = collapsed && liveTodoSnapshot != null,
                                modifier = Modifier.align(Alignment.Bottom),
                                scale = true,
                                label = "crew-todo-badge",
                            ) {
                                retainedTodo?.let { snap ->
                                    Box(Modifier.padding(start = ZetaSpacing.Sm)) {
                                        TodoBadge(
                                            snap.todos,
                                            snap.position,
                                            snap.summary,
                                            openTodos,
                                        )
                                    }
                                }
                            }
                            InlineTrailingVisibility(
                                visible = collapsed && liveAgents != null,
                                modifier = Modifier.align(Alignment.Bottom),
                                scale = true,
                                label = "crew-agent-badge",
                            ) {
                                retainedAgents?.let { agents ->
                                    Box(Modifier.padding(start = ZetaSpacing.Sm)) {
                                        AgentCountBadge(agents, openAgents, DockRowHeight)
                                    }
                                }
                            }
                        }
                    }
                }
            } else {
                val standaloneSummary =
                    rememberRetained(
                        shownSummary.takeIf { it.todos != null || it.agents != null },
                    ) ?: shownSummary
                val mode =
                    when {
                        standaloneSummary.todos != null -> StandaloneLaneMode.Todo
                        standaloneSummary.agents?.agentsOnly == true -> StandaloneLaneMode.AgentDock
                        standaloneSummary.agents != null -> StandaloneLaneMode.AgentRow
                        else -> StandaloneLaneMode.Empty
                    }
                AnimatedContent(
                    targetState = mode,
                    transitionSpec = {
                        (fadeIn(ZetaMotion.EffectsFast) togetherWith
                                fadeOut(ZetaMotion.EffectsFast))
                            .using(SizeTransform(clip = false))
                    },
                    label = "composer-standalone-lane",
                    modifier = Modifier.fillMaxWidth(),
                ) { targetMode ->
                    when (targetMode) {
                        StandaloneLaneMode.Todo -> {
                            val retainedTodos =
                                rememberRetained(
                                    standaloneSummary.todos?.let {
                                        TodoBadgeSnapshot(
                                            it,
                                            standaloneSummary.todoPosition,
                                            standaloneSummary.todoSummary,
                                        )
                                    },
                                )
                            val retainedAgents = rememberRetained(standaloneSummary.agents)
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                retainedTodos?.let { snap ->
                                    TodoStatusPill(
                                        todos = snap.todos,
                                        position = snap.position,
                                        summary = snap.summary,
                                        onClick = openTodos,
                                        modifier = Modifier.weight(1f).zIndex(1f),
                                    )
                                }
                                InlineTrailingVisibility(
                                    visible = standaloneSummary.agents != null,
                                    scale = true,
                                    label = "todo-agent-badge",
                                ) {
                                    retainedAgents?.let { agents ->
                                        Box(Modifier.padding(start = ZetaSpacing.Sm)) {
                                            AgentCountBadge(agents = agents, onClick = openAgents)
                                        }
                                    }
                                }
                            }
                        }
                        StandaloneLaneMode.AgentDock -> {
                            val agents =
                                rememberRetained(standaloneSummary.agents) ?: return@AnimatedContent
                            key(conversation.key) {
                                var expanded by
                                    rememberSaveable(conversation.key) { mutableStateOf(false) }
                                CollapseOnTick(collapsePanelsTick) { expanded = false }
                                val expandState = rememberExpandState(expanded, conversation.key)
                                AgentDock(
                                    summary = agents,
                                    expanded = expanded,
                                    onToggle = {
                                        if (!expanded) onBeforeExpandPanel?.invoke()
                                        expanded = !expanded
                                    },
                                    onAll = openAgents,
                                    modifier = Modifier.fillMaxWidth(),
                                    expandState = expandState,
                                ) {
                                    val extra =
                                        extraBackgroundTasks(conversation).filter {
                                            it.kind == TaskKind.Agent
                                        }
                                    agentRows(conversation.agentTree, extra)
                                }
                            }
                        }
                        StandaloneLaneMode.AgentRow -> {
                            val agents =
                                rememberRetained(standaloneSummary.agents) ?: return@AnimatedContent
                            AgentStatusRow(
                                agents = agents,
                                onClick = openAgents,
                                modifier = Modifier.fillMaxWidth(),
                            )
                        }
                        StandaloneLaneMode.Empty -> Unit
                    }
                }
            }
        }
    }
}

@Composable
internal fun CollapseOnTick(tick: Int, onCollapse: () -> Unit) {
    val latestOnCollapse by rememberUpdatedState(onCollapse)
    var lastTick by remember { mutableIntStateOf(tick) }
    LaunchedEffect(tick) {
        if (tick != lastTick) {
            lastTick = tick
            latestOnCollapse()
        }
    }
}

@Composable
internal fun rememberHasComposerStatusLaneContent(conversation: Conversation): Boolean {
    val alerts = LocalPlatform.current.alerts
    val hasContent =
        remember(conversation, alerts) {
            derivedStateOf {
                val bg = conversation.background
                val hasActiveAgents = bg.active && bg.rest > 0
                val hasScreen =
                    alerts.overlayFocus !== conversation.overlay &&
                        conversation.phoneTools?.agentDisplay != null
                val hasTodos = conversation.todos?.allDone == false
                hasActiveAgents || hasScreen || hasTodos
            }
        }
    return whileStarted { hasContent.value }
}

@Composable
internal fun rememberComposerStatusSummary(conversation: Conversation): ComposerStatusSummary {
    val alerts = LocalPlatform.current.alerts
    val screen = whileStarted {
        if (alerts.overlayFocus !== conversation.overlay) conversation.phoneTools?.agentDisplay
        else null
    }
    val asleep =
        if (LocalPageOccluded.current) null else screen?.asleep?.collectAsStateWithLifecycle()
    return whileStarted {
        buildComposerStatusSummary(
            conversation = conversation,
            hasScreen = screen != null,
            screenAsleep = asleep?.value == true,
            screenApp = conversation.phoneTools?.agentDisplayApp.takeIf { screen != null },
        )
    }
}

internal fun buildComposerStatusSummary(
    conversation: Conversation,
    hasScreen: Boolean,
    screenAsleep: Boolean,
    screenApp: String? = null,
): ComposerStatusSummary {
    val todos = conversation.todos?.takeUnless { it.allDone }
    val current = todos?.current
    val position =
        if (todos != null) minOf(todos.done + if (current != null) 1 else 0, todos.total) else 0
    val todoSummary =
        when {
            todos == null -> ""
            current != null -> current.activeFormSaid()
            else ->
                todos.next?.let { Strings.chatTodoNext(it.contentSaid()) }
                    ?: Strings.chatTodoAllDone()
        }
    return ComposerStatusSummary(
        agents = buildLaneAgentSummary(conversation, hasScreen, screenAsleep, screenApp),
        background = buildBackgroundEntries(conversation, hasScreen),
        todos = todos,
        todoPosition = position,
        todoSummary = todoSummary,
    )
}

internal fun buildLaneAgentSummary(
    conversation: Conversation,
    hasScreen: Boolean,
    screenAsleep: Boolean,
    screenApp: String? = null,
): LaneAgentSummary? {
    val bg = conversation.background
    val active = bg.active && bg.rest > 0
    if (!active && !hasScreen) return null
    val screenAwake = hasScreen && !screenAsleep
    val count = (if (active) bg.rest else 0) + (if (hasScreen) 1 else 0)
    val tone =
        when {
            active -> hubBoardTone(bg.tone) ?: StatusTone.Running
            screenAwake -> StatusTone.Running
            else -> StatusTone.Neutral
        }
    val label =
        if (bg.agentsOnly && !hasScreen) Strings.chatLaneAgents(count)
        else Strings.chatLaneBackground(count)
    return LaneAgentSummary(
        label = label,
        activity = if (active) bg.activity else screenApp.takeIf { hasScreen }.orEmpty(),
        tone = tone,
        breathing = tone == StatusTone.Running,
        count = count,
        agentsOnly = bg.agentsOnly && !hasScreen,
    )
}

internal fun buildBackgroundEntries(
    conversation: Conversation,
    hasScreen: Boolean,
): BackgroundEntries? {
    val bg = conversation.background
    if (!bg.hasEntries && !hasScreen) return null
    return BackgroundEntries(total = bg.total + if (hasScreen) 1 else 0)
}

@Composable
private fun scaledLaneBadgeSize(base: Dp): Dp {
    val cappedScale = LocalDensity.current.fontScale.coerceIn(1f, 1.35f)
    return (((base.value * cappedScale) / 4f).toInt() * 4).dp.coerceAtLeast(base)
}

@Composable
private fun AgentCountBadge(
    agents: LaneAgentSummary,
    onClick: () -> Unit,
    size: Dp = LanePillHeight,
) {
    val colors = MiuixTheme.colorScheme
    val accent = statusColor(agents.tone)
    val tintAlpha = if (colors.isDark) 0.24f else 0.13f
    val borderAlpha = if (colors.isDark) 0.38f else 0.24f
    val tintFill =
        if (agents.tone == StatusTone.Neutral) Color.Transparent
        else colors.tintFill(accent, tintAlpha)
    val borderColor =
        if (agents.tone == StatusTone.Neutral) colors.fill16 else accent.copy(alpha = borderAlpha)
    val a11y = Strings.chatLaneAgentsA11y(agents.label)
    val shown = agents.count.coerceIn(0, 99)
    val density = LocalDensity.current
    val cappedScale = density.fontScale.coerceIn(1f, 1.35f)
    val digit =
        with(density) {
            ((if (shown >= 10) BadgeTwoDigits else BadgeOneDigit) * cappedScale).toSp()
        }
    val scaledSize = scaledLaneBadgeSize(size)
    LaneBadge(
        scaledSize,
        agents.label,
        a11y,
        a11y,
        LaneAgentBadgeTag,
        onClick,
        tintFill,
        borderColor,
    ) {
        Text(
            text = shown.toString(),
            style =
                ZetaType.Metric.copy(
                    fontSize = digit,
                    lineHeight = digit,
                    letterSpacing = 0.sp,
                ),
            color = statusTextColor(agents.tone),
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun LaneBadge(
    size: Dp,
    tooltip: String,
    a11y: String,
    clickLabel: String,
    tag: String,
    onClick: () -> Unit,
    fill: Color,
    border: Color,
    progressBarRangeInfo: ProgressBarRangeInfo? = null,
    content: @Composable () -> Unit,
) {
    AnchoredTooltip(text = tooltip) {
        Box(
            modifier =
                Modifier.size(size)
                    .solidCapsule(fallbackFill = cardSurfaceColor())
                    .background(fill, CircleShape)
                    .border(ZetaStroke.Rim.dp, border, CircleShape)
                    .clip(CircleShape)
                    .clickable(role = Role.Button, onClickLabel = clickLabel, onClick = onClick)
                    .clearAndSetSemantics {
                        testTag = tag
                        role = Role.Button
                        contentDescription = a11y
                        if (progressBarRangeInfo != null) {
                            this.progressBarRangeInfo = progressBarRangeInfo
                        }
                        onClick(label = clickLabel) {
                            onClick()
                            true
                        }
                    },
            contentAlignment = Alignment.Center,
        ) {
            content()
        }
    }
}

@Composable
private fun TodoBadge(
    todos: TodoList,
    position: Int,
    summary: String,
    onClick: () -> Unit,
) {
    val a11y = Strings.chatTodoA11y(todos.done, todos.total, summary)
    val progressInfo =
        if (!todos.allDone) {
            ProgressBarRangeInfo(
                current = todos.done.toFloat(),
                range = 0f..todos.total.coerceAtLeast(1).toFloat(),
            )
        } else {
            null
        }
    LaneBadge(
        size = scaledLaneBadgeSize(DockRowHeight),
        tooltip = "$position/${todos.total} $summary",
        a11y = a11y,
        clickLabel = Strings.chatTodoExpand(),
        tag = LaneTodoBadgeTag,
        onClick = onClick,
        fill = Color.Transparent,
        border = MiuixTheme.colorScheme.fill16,
        progressBarRangeInfo = progressInfo,
    ) {
        TodoProgressRing(position, todos.total, todos.allDone)
    }
}

internal const val LaneTodoBadgeTag = "lane-todo-badge"

private val BadgeOneDigit = 15.dp
private val BadgeTwoDigits = 12.dp

internal const val LaneAgentBadgeTag = "lane-agent-badge"

@Composable
private fun AgentStatusRow(
    agents: LaneAgentSummary,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Box(modifier = modifier.heightIn(min = LanePillHeight)) {
        Box(
            modifier =
                Modifier.matchParentSize()
                    .solidCapsule(
                        fill = SolidSurface.floatPanelFill(),
                        fallbackFill = floatSurfaceColor(),
                    ),
        )
        InPanelSurface {
            AgentPillContent(
                agents = agents,
                onClick = onClick,
                modifier =
                    Modifier.fillMaxWidth()
                        .padding(horizontal = ZetaSpacing.Md, vertical = ZetaSpacing.Xs),
            )
        }
    }
}

@Composable
private fun AgentPillContent(
    agents: LaneAgentSummary,
    onClick: () -> Unit,
    modifier: Modifier,
) {
    val colors = MiuixTheme.colorScheme
    val activity = agents.activity.takeIf { it.isNotBlank() }
    val a11y = Strings.chatLaneAgentsA11y(listOfNotNull(agents.label, activity).joinToString(" "))
    Row(
        modifier =
            Modifier.heightIn(min = LanePillHeight)
                .clip(CircleShape)
                .clickable(role = Role.Button, onClickLabel = a11y, onClick = onClick)
                .clearAndSetSemantics {
                    role = Role.Button
                    contentDescription = a11y
                    onClick(label = a11y) {
                        onClick()
                        true
                    }
                }
                .then(modifier),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.XsPlus),
    ) {
        StatusDot(tone = agents.tone, breathing = agents.breathing)
        Text(
            text = agents.label,
            style = ZetaType.Metric,
            color = statusTextColor(agents.tone),
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
        )
        if (activity != null) {
            Text(
                text = activity,
                style = MiuixTheme.textStyles.footnote1.copy(fontWeight = ZetaFontWeight.Label),
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
        }
    }
}

@Composable
private fun TodoStatusPill(
    todos: TodoList,
    position: Int,
    summary: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    val a11y = Strings.chatTodoA11y(todos.done, todos.total, summary)
    Box(modifier = modifier.heightIn(min = LanePillHeight)) {
        Box(
            modifier =
                Modifier.matchParentSize()
                    .solidCapsule(
                        fill = SolidSurface.floatPanelFill(),
                        fallbackFill = floatSurfaceColor(),
                    ),
        )
        InPanelSurface {
            Row(
                modifier =
                    Modifier.fillMaxWidth()
                        .heightIn(min = LanePillHeight)
                        .clip(CircleShape)
                        .clickable(
                            role = Role.Button,
                            onClickLabel = Strings.chatTodoExpand(),
                            onClick = onClick,
                        )
                        .clearAndSetSemantics {
                            role = Role.Button
                            contentDescription = a11y
                            if (!todos.allDone) {
                                progressBarRangeInfo =
                                    ProgressBarRangeInfo(
                                        todoProgressFraction(position, todos.total),
                                        0f..1f,
                                    )
                            }
                            onClick(label = Strings.chatTodoExpand()) {
                                onClick()
                                true
                            }
                        }
                        .padding(horizontal = ZetaSpacing.Md, vertical = ZetaSpacing.Xs),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                TodoProgressRing(
                    position = position,
                    total = todos.total,
                    allDone = todos.allDone,
                )
                Spacer(Modifier.width(ZetaSpacing.XsPlus))
                Text(
                    text = "$position/${todos.total}",
                    style = ZetaType.Metric,
                    color =
                        statusTextColor(
                            if (todos.allDone) StatusTone.Success else StatusTone.Running,
                        ),
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
                Spacer(Modifier.width(ZetaSpacing.XsPlus))
                Text(
                    text = summary,
                    style = MiuixTheme.textStyles.footnote1.copy(fontWeight = ZetaFontWeight.Label),
                    color = colors.onBackground,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@Composable
internal fun TodoProgressRing(position: Int, total: Int, allDone: Boolean) {
    if (allDone) {
        StatusMark(
            StatusMarkKind.Done,
            StatusMarkSize.Regular,
            modifier = Modifier.clearAndSetSemantics {},
        )
        return
    }
    val fraction by
        animateFloatAsState(
            todoProgressFraction(position, total),
            ZetaMotion.EffectsStandard,
            label = "todo-progress",
        )
    CircularProgressIndicator(
        progress = { fraction },
        modifier = Modifier.clearAndSetSemantics {},
        strokeWidth = ZetaStroke.AccentBar.dp,
        size = StatusMarkSize.Regular.diameter,
    )
}

internal fun todoProgressFraction(position: Int, total: Int): Float =
    if (total <= 0) 0f else (position.toFloat() / total).coerceIn(0f, 1f)
