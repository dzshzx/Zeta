package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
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
import androidx.compose.ui.platform.testTag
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
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.FloatingBarPlacement
import com.dzshzx.zeta.ui.components.FloatingBarVisibility
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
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

private val LanePillHeight = 36.dp

@Immutable private data class CrewSlot(val content: CrewDockContent?)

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
    val others = follow.following && (summary.agents != null || summary.todos != null)
    val shownCrew = rememberRetained(CrewSlot(crew).takeIf { crew != null || others })?.content
    val shownSummary = rememberRetained(summary.takeIf { others }) ?: summary
    FloatingBarVisibility(
        visible = crew != null || others,
        placement = FloatingBarPlacement.AboveBottom,
        label = "composer-status-lane",
    ) {
        Row(
            modifier = modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            val openAgents = { flow.openStatusSheet(StatusSheetTab.Agents) }
            val openTodos = { flow.openStatusSheet(StatusSheetTab.Todos) }
            if (shownCrew != null) {
                val isSwarm = shownCrew.crew != null
                val firstRunId = shownCrew.runs.firstOrNull()?.id
                var expanded by
                    rememberSaveable(conversation.key, isSwarm, firstRunId) {
                        mutableStateOf(false)
                    }
                CollapseOnTick(collapsePanelsTick) { expanded = false }
                val expandState =
                    rememberExpandState(expanded, conversation.key, isSwarm, firstRunId)
                CrewDock(
                    content = shownCrew,
                    expanded = expanded,
                    onToggle = {
                        if (!expanded) onBeforeExpandPanel?.invoke()
                        expanded = !expanded
                    },
                    modifier = Modifier.weight(1f),
                    expandState = expandState,
                )
                if (others && expandState.isSettledCollapsed) {
                    summary.todos?.let { TodoBadge(it, summary, openTodos) }
                    summary.agents?.let { AgentCountBadge(it, openAgents, DockRowHeight) }
                }
                return@Row
            }
            shownSummary.todos?.let { todos ->
                TodoStatusPill(
                    todos = todos,
                    position = shownSummary.todoPosition,
                    summary = shownSummary.todoSummary,
                    onClick = openTodos,
                    modifier = Modifier.weight(1f),
                )
            }
            shownSummary.agents?.let { agents ->
                if (shownSummary.todos == null && agents.agentsOnly) {
                    var expanded by rememberSaveable(conversation.key) { mutableStateOf(false) }
                    CollapseOnTick(collapsePanelsTick) { expanded = false }
                    val expandState = rememberExpandState(expanded, conversation.key)
                    AgentDock(
                        agents,
                        expanded,
                        onToggle = {
                            if (!expanded) onBeforeExpandPanel?.invoke()
                            expanded = !expanded
                        },
                        onAll = openAgents,
                        modifier = Modifier.weight(1f),
                        expandState = expandState,
                    ) {
                        val extra =
                            extraBackgroundTasks(conversation).filter { it.kind == TaskKind.Agent }
                        agentRows(conversation.agentTree, extra)
                    }
                } else if (shownSummary.todos == null) {
                    AgentStatusRow(
                        agents = agents,
                        onClick = openAgents,
                        modifier = Modifier.weight(1f),
                    )
                } else {
                    AgentCountBadge(agents = agents, onClick = openAgents)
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
    val scaledSize = (((size.value * cappedScale) / 4f).toInt() * 4).dp.coerceAtLeast(size)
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
                MiuixTheme.textStyles.footnote1.copy(
                    fontSize = digit,
                    lineHeight = digit,
                    fontWeight = ZetaFontWeight.Metric,
                    fontFeatureSettings = "tnum",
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
                    .border(0.75.dp, border, CircleShape)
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
private fun TodoBadge(todos: TodoList, summary: ComposerStatusSummary, onClick: () -> Unit) {
    val a11y = Strings.chatTodoA11y(todos.done, todos.total, summary.todoSummary)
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
        size = DockRowHeight,
        tooltip = "${summary.todoPosition}/${todos.total} ${summary.todoSummary}",
        a11y = a11y,
        clickLabel = Strings.chatTodoExpand(),
        tag = LaneTodoBadgeTag,
        onClick = onClick,
        fill = Color.Transparent,
        border = MiuixTheme.colorScheme.fill16,
        progressBarRangeInfo = progressInfo,
    ) {
        TodoProgressRing(summary.todoPosition, todos.total, todos.allDone)
    }
}

internal const val LaneTodoBadgeTag = "lane-todo-badge"

private val BadgeOneDigit = 15.dp
private val BadgeTwoDigits = 12.5.dp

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
                        .padding(start = 12.dp, end = 12.dp, top = 4.dp, bottom = 4.dp),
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
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        StatusDot(tone = agents.tone, breathing = agents.breathing)
        Text(
            text = agents.label,
            style =
                MiuixTheme.textStyles.footnote1.copy(
                    fontWeight = ZetaFontWeight.Metric,
                    fontFeatureSettings = "tnum",
                ),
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
                        .padding(start = 11.dp, end = 12.dp, top = 4.dp, bottom = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                TodoProgressRing(
                    position = position,
                    total = todos.total,
                    allDone = todos.allDone,
                )
                Spacer(Modifier.width(6.dp))
                Text(
                    text = "$position/${todos.total}",
                    style =
                        MiuixTheme.textStyles.footnote1.copy(
                            fontWeight = ZetaFontWeight.Metric,
                            fontFeatureSettings = "tnum",
                        ),
                    color =
                        statusTextColor(
                            if (todos.allDone) StatusTone.Success else StatusTone.Running,
                        ),
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
                Spacer(Modifier.width(6.dp))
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
        strokeWidth = 2.2.dp,
        size = StatusMarkSize.Regular.diameter,
    )
}

internal fun todoProgressFraction(position: Int, total: Int): Float =
    if (total <= 0) 0f else (position.toFloat() / total).coerceIn(0f, 1f)
