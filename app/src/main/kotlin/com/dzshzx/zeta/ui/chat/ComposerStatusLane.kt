package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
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
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.fill16
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.CapsuleGlassShape
import com.dzshzx.zeta.ui.components.miuix.OnGlassPanel
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.chatPanelSurface
import com.dzshzx.zeta.ui.components.miuix.clearGlassCapsule
import com.dzshzx.zeta.ui.components.miuix.currentGlassBackdrop
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.tintFill
import com.dzshzx.zeta.ui.tasks.extraBackgroundTasks
import com.dzshzx.zeta.ui.tasks.hubBoardTone
import top.yukonga.miuix.kmp.basic.CircularProgressIndicator
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val LanePillHeight = 36.dp

@Immutable
internal data class LaneAgentSummary(
    val label: String,
    val tone: StatusTone,
    val breathing: Boolean,
    val count: Int,
    val hasTree: Boolean,
    val hasSwarm: Boolean,
    val hasExtraTasks: Boolean,
    val hasScreen: Boolean,
)

@Immutable
internal data class ComposerStatusSummary(
    val agents: LaneAgentSummary?,
    val todos: TodoList?,
    val todoPosition: Int,
    val todoSummary: String,
)

/**
 * 输入框上方的严格单行水平双胶囊泳道：
 * - 左侧紧凑蓝色胶囊（存在多代理执行树 / 协同工作板 / 后台任务 / 后台虚拟屏时显示）
 * - 右侧自适应白色胶囊（存在待办清单时显示，展示进度环、计数、当前项单行省略与展开箭头）
 * - 上滑翻阅历史脱离底部（`!follow.following`）时自动收起，把阅读面积还给历史记录。
 */
@Composable
internal fun ComposerStatusLane(
    conversation: Conversation,
    follow: FollowBottom,
    flow: ChatFlowState,
    modifier: Modifier = Modifier,
) {
    val summary = rememberComposerStatusSummary(conversation)
    val visible = follow.following && (summary.agents != null || summary.todos != null)
    AnimatedVisibility(
        visible = visible,
        enter = FoldEnter,
        exit = FoldExit,
        label = "composer-status-lane",
    ) {
        Row(
            modifier = modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            summary.agents?.let { agents ->
                AgentStatusPill(
                    agents = agents,
                    onClick = { flow.openStatusSheet(StatusSheetTab.Agents) },
                )
            }
            summary.todos?.let { todos ->
                TodoStatusPill(
                    todos = todos,
                    position = summary.todoPosition,
                    summary = summary.todoSummary,
                    sheetOpen = flow.overlay is ChatOverlay.StatusSheet,
                    onClick = { flow.openStatusSheet(StatusSheetTab.Todos) },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@Composable
internal fun rememberComposerStatusSummary(conversation: Conversation): ComposerStatusSummary {
    val alerts = LocalPlatform.current.alerts
    val screen =
        if (alerts.overlayFocus !== conversation.overlay) conversation.phoneTools?.agentDisplay
        else null
    val screenAsleep = screen?.asleep?.collectAsState()?.value == true
    return buildComposerStatusSummary(
        conversation = conversation,
        hasScreen = screen != null,
        screenAsleep = screenAsleep,
    )
}

private fun buildComposerStatusSummary(
    conversation: Conversation,
    hasScreen: Boolean,
    screenAsleep: Boolean,
): ComposerStatusSummary {
    val agents = buildLaneAgentSummary(conversation, hasScreen, screenAsleep)
    val rawTodos = conversation.todos
    val todos = rawTodos?.takeUnless { it.allDone && !conversation.busy }
    val current = todos?.current
    val position =
        if (todos != null) minOf(todos.done + if (current != null) 1 else 0, todos.total) else 0
    val todoSummary =
        when {
            todos == null -> ""
            todos.allDone -> Strings.chatTodoAllDone()
            current != null -> current.activeFormSaid()
            else ->
                todos.next?.let { Strings.chatTodoNext(it.contentSaid()) }
                    ?: Strings.chatTodoAllDone()
        }
    return ComposerStatusSummary(
        agents = agents,
        todos = todos,
        todoPosition = position,
        todoSummary = todoSummary,
    )
}

internal fun buildLaneAgentSummary(
    conversation: Conversation,
    hasScreen: Boolean,
    screenAsleep: Boolean,
): LaneAgentSummary? {
    val tree = conversation.agentTree?.takeIf { it.hasNonSwarm }
    val swarm = conversation.swarm?.takeIf { it.hasBoard }
    val extraTasks = extraBackgroundTasks(conversation)
    val runningExtra = extraTasks.filter { it.running }
    if (tree == null && swarm == null && runningExtra.isEmpty() && !hasScreen) return null

    val runningCount = conversation.backgroundTasks + (if (hasScreen && !screenAsleep) 1 else 0)
    val count = resolveLaneBadgeCount(runningCount, tree, swarm, hasScreen)
    val alerts = (tree?.alertCount ?: 0) + (swarm?.alertCount ?: 0)
    val tone = resolveLaneTone(runningCount, alerts, tree)
    val pureAgents =
        !hasScreen &&
            runningExtra.none { it.kind != TaskKind.Agent } &&
            (tree != null || swarm != null || runningExtra.isNotEmpty())
    val label = if (pureAgents) Strings.chatLaneAgents(count) else Strings.chatLaneBackground(count)

    return LaneAgentSummary(
        label = label,
        tone = tone,
        breathing = tone == StatusTone.Running && runningCount > 0,
        count = count,
        hasTree = tree != null,
        hasSwarm = swarm != null,
        hasExtraTasks = extraTasks.isNotEmpty(),
        hasScreen = hasScreen,
    )
}

private fun resolveLaneBadgeCount(
    runningCount: Int,
    tree: ChatAgentTree?,
    swarm: SwarmState?,
    hasScreen: Boolean,
): Int =
    if (runningCount > 0) {
        runningCount
    } else {
        maxOf(tree?.totalNodes ?: 0, swarm?.members?.size ?: 0, if (hasScreen) 1 else 0)
    }

private fun resolveLaneTone(
    runningCount: Int,
    alerts: Int,
    tree: ChatAgentTree?,
): StatusTone {
    val entryTone = tree?.entry?.stripTone?.let(::hubBoardTone)
    return when {
        alerts > 0 -> StatusTone.Warning
        runningCount > 0 -> StatusTone.Running
        entryTone != null -> entryTone
        else -> StatusTone.Neutral
    }
}

@Composable
private fun AgentStatusPill(agents: LaneAgentSummary, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    val accent = statusColor(agents.tone)
    val textColor = statusTextColor(agents.tone)
    val tintAlpha = if (colors.isDark) 0.24f else 0.13f
    val borderAlpha = if (colors.isDark) 0.38f else 0.24f
    val tintFill =
        if (agents.tone == StatusTone.Neutral) Color.Transparent
        else colors.tintFill(accent, tintAlpha)
    val borderColor =
        if (agents.tone == StatusTone.Neutral) colors.fill16 else accent.copy(alpha = borderAlpha)
    val a11y = Strings.chatLaneAgentsA11y(agents.label)
    Box(modifier = Modifier.heightIn(min = LanePillHeight)) {
        Box(
            modifier =
                Modifier.matchParentSize()
                    .clearGlassCapsule(
                        backdrop = currentGlassBackdrop(),
                        fallbackFill = cardSurfaceColor(),
                    )
                    .background(tintFill, CircleShape)
                    .border(0.75.dp, borderColor, CircleShape),
        )
        OnGlassPanel {
            Row(
                modifier =
                    Modifier.heightIn(min = LanePillHeight)
                        .clip(CircleShape)
                        .clickable(role = Role.Button, onClickLabel = a11y, onClick = onClick)
                        .semantics { contentDescription = a11y }
                        .padding(horizontal = 12.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                StatusDot(tone = agents.tone, breathing = agents.breathing)
                Text(
                    text = agents.label,
                    style =
                        MiuixTheme.textStyles.footnote1.copy(
                            fontWeight = FontWeight.SemiBold,
                            fontFeatureSettings = "tnum",
                        ),
                    color = textColor,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }
    }
}

@Composable
private fun TodoStatusPill(
    todos: TodoList,
    position: Int,
    summary: String,
    sheetOpen: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    val chevronRotation by
        animateFloatAsState(
            targetValue = if (sheetOpen) 180f else 0f,
            animationSpec = tween(180),
            label = "todo-lane-chevron",
        )
    val a11y = Strings.chatTodoA11y(todos.done, todos.total, summary)
    Box(modifier = modifier.heightIn(min = LanePillHeight)) {
        Box(
            modifier =
                Modifier.matchParentSize()
                    .chatPanelSurface(
                        glassShape = CapsuleGlassShape,
                        fallbackShape = CircleShape,
                    ),
        )
        OnGlassPanel {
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
                        .semantics { contentDescription = a11y }
                        .padding(start = 11.dp, end = 10.dp, top = 4.dp, bottom = 4.dp),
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
                            fontWeight = FontWeight.SemiBold,
                            fontFeatureSettings = "tnum",
                        ),
                    color =
                        statusTextColor(
                            if (todos.allDone) StatusTone.Success else StatusTone.Running,
                        ),
                    maxLines = 1,
                    softWrap = false,
                )
                Spacer(Modifier.width(6.dp))
                Text(
                    text = summary,
                    style = MiuixTheme.textStyles.footnote1.copy(fontWeight = FontWeight.Medium),
                    color = colors.onBackground,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Spacer(Modifier.width(4.dp))
                Icon(
                    imageVector = ZetaIcons.ChevronDown,
                    contentDescription = null,
                    modifier = Modifier.size(14.dp).graphicsLayer { rotationZ = chevronRotation },
                    tint = colors.onSurfaceVariantActions,
                )
            }
        }
    }
}

/** 当前进度比例的小圆环（与数字 `position/total` 对齐）；全部完成时是完成记号。 */
@Composable
internal fun TodoProgressRing(position: Int, total: Int, allDone: Boolean) {
    if (allDone) {
        StatusMark(StatusMarkKind.Done, StatusMarkSize.Regular)
        return
    }
    val fraction by
        animateFloatAsState(
            todoProgressFraction(position, total),
            tween(300),
            label = "todo-progress",
        )
    // 和全部完成时的记号一样大，换过去时不跳
    CircularProgressIndicator(
        progress = { fraction },
        strokeWidth = 2.2.dp,
        size = StatusMarkSize.Regular.diameter,
    )
}

internal fun todoProgressFraction(position: Int, total: Int): Float =
    if (total <= 0) 0f else (position.toFloat() / total).coerceIn(0f, 1f)
