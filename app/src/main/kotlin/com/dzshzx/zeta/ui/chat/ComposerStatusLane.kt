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
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.TodoList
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
import com.dzshzx.zeta.ui.components.miuix.AnchoredTooltip
import com.dzshzx.zeta.ui.components.miuix.CapsuleGlassShape
import com.dzshzx.zeta.ui.components.miuix.OnGlassPanel
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.chatPanelSurface
import com.dzshzx.zeta.ui.components.miuix.clearGlassCapsule
import com.dzshzx.zeta.ui.components.miuix.currentGlassBackdrop
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.tintFill
import com.dzshzx.zeta.ui.tasks.hubBoardTone
import top.yukonga.miuix.kmp.basic.CircularProgressIndicator
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val LanePillHeight = 36.dp

/** 泳道主位上的工作流或协同队伍，空着时 [content] 为 null。 */
@Immutable private data class CrewSlot(val content: CrewDockContent?)

/** 泳道左侧的代理胶囊：[label] 是「代理 N」或「后台 N」，[activity] 是当前在做的事（只在撑满整行时显示）。 */
@Immutable
internal data class LaneAgentSummary(
    val label: String,
    val activity: String,
    val tone: StatusTone,
    val breathing: Boolean,
    val count: Int,
)

/**
 * 「后台与多代理」的入口：对话里有执行树、工作板、普通后台任务或本机后台虚拟屏时非空。「⋮」菜单项与抽屉页签都只认它，[total] 是固定总数（中枢的
 * `background.total`，有虚拟屏时加一），运行与否都不变。
 */
@Immutable internal data class BackgroundEntries(val total: Int)

@Immutable
internal data class ComposerStatusSummary(
    val agents: LaneAgentSummary?,
    val background: BackgroundEntries?,
    val todos: TodoList?,
    val todoPosition: Int,
    val todoSummary: String,
)

/**
 * 输入框上方的严格单行泳道：工作流在跑、协同队伍还在、中枢判定后台活跃、有本机后台虚拟屏（含休眠）或有未完成待办时显示，其余情况整行收起。 各种状态同时有也只占这一行，不往上叠。
 * - 工作流或协同队伍（[CrewDock]）占主位，翻阅历史时也在；同时有的待办、别的代理缩成右侧的圆形标记，主位点开后只剩它自己；
 * - 只有代理时，代理胶囊撑满整行（与待办胶囊同高同样式），写「● 代理 N」加当前在做的事；
 * - 与待办同时出现时左右并排：左侧自适应的待办胶囊，右侧只写个数的圆形代理标记（[AgentCountBadge]）；
 * - 上滑翻阅历史脱离底部（`!follow.following`）时待办和代理自动收起，把阅读面积还给历史记录。
 */
@Composable
internal fun ComposerStatusLane(
    conversation: Conversation,
    follow: FollowBottom,
    flow: ChatFlowState,
    modifier: Modifier = Modifier,
) {
    val summary = rememberComposerStatusSummary(conversation)
    val crew = crewDockContent(conversation)
    val others = follow.following && (summary.agents != null || summary.todos != null)
    // 收起的动画期间照原样画完，不中途换成别的
    val shownCrew = rememberRetained(CrewSlot(crew).takeIf { crew != null || others })?.content
    AnimatedVisibility(
        visible = crew != null || others,
        enter = FoldEnter,
        exit = FoldExit,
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
                var expanded by rememberSaveable { mutableStateOf(false) }
                CrewDock(shownCrew, expanded, { expanded = !expanded }, Modifier.weight(1f))
                if (others && !expanded) {
                    summary.todos?.let { TodoBadge(it, summary, openTodos) }
                    summary.agents?.let { AgentCountBadge(it, openAgents, DockRowHeight) }
                }
                return@Row
            }
            summary.todos?.let { todos ->
                TodoStatusPill(
                    todos = todos,
                    position = summary.todoPosition,
                    summary = summary.todoSummary,
                    onClick = openTodos,
                    modifier = Modifier.weight(1f),
                )
            }
            summary.agents?.let { agents ->
                if (summary.todos == null) {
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
        screenApp = conversation.phoneTools?.agentDisplayApp.takeIf { screen != null },
    )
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

/**
 * 泳道代理胶囊：后台活跃或有本机后台虚拟屏时才有；数字是工作流和协同队伍以外正在跑的个数（中枢的 `background.rest`，虚拟屏另加一），那两样由 [CrewDock] 显示。
 * 后面那句在做的事取中枢的进度；只有虚拟屏时写虚拟屏上最近打开的应用名 [screenApp]。
 */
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
    )
}

/** 「⋮」菜单项与抽屉「后台与多代理」页签的入口；什么都没有时为 null。 */
internal fun buildBackgroundEntries(
    conversation: Conversation,
    hasScreen: Boolean,
): BackgroundEntries? {
    val bg = conversation.background
    if (!bg.hasEntries && !hasScreen) return null
    return BackgroundEntries(total = bg.total + if (hasScreen) 1 else 0)
}

/** 与待办同时出现时右侧的代理标记：与泳道同高的固定正圆，只写个数，不写「代理」「后台」；两位数缩小字号仍是同一个圆，超过 99 写 99；读屏与长按提示给出完整的「代理 N」「后台 N」。 */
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
    // 固定 dp 字号：圆的大小不随系统字号变，跟着放大会顶出圆
    val digit =
        with(LocalDensity.current) { (if (shown >= 10) BadgeTwoDigits else BadgeOneDigit).toSp() }
    LaneBadge(size, agents.label, a11y, a11y, LaneAgentBadgeTag, onClick, tintFill, borderColor) {
        Text(
            text = shown.toString(),
            style =
                MiuixTheme.textStyles.footnote1.copy(
                    fontSize = digit,
                    lineHeight = digit,
                    fontWeight = FontWeight.SemiBold,
                    fontFeatureSettings = "tnum",
                    letterSpacing = 0.sp,
                ),
            color = statusTextColor(agents.tone),
            maxLines = 1,
            softWrap = false,
        )
    }
}

/** 泳道右侧的圆形标记：长按出 [tooltip]，读屏念 [a11y]。 */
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
    content: @Composable () -> Unit,
) {
    AnchoredTooltip(text = tooltip) {
        Box(
            modifier =
                Modifier.size(size)
                    .clearGlassCapsule(
                        backdrop = currentGlassBackdrop(),
                        fallbackFill = cardSurfaceColor(),
                    )
                    .background(fill, CircleShape)
                    .border(0.75.dp, border, CircleShape)
                    .clip(CircleShape)
                    .clickable(role = Role.Button, onClickLabel = clickLabel, onClick = onClick)
                    .semantics { contentDescription = a11y }
                    .testTag(tag),
            contentAlignment = Alignment.Center,
        ) {
            content()
        }
    }
}

/** 工作流或协同队伍占着主位时右侧的待办标记：和主位同高的正圆，只画进度圆环；读屏与长按提示念完整的进度和当前这一项。 */
@Composable
private fun TodoBadge(todos: TodoList, summary: ComposerStatusSummary, onClick: () -> Unit) {
    val a11y = Strings.chatTodoA11y(todos.done, todos.total, summary.todoSummary)
    LaneBadge(
        size = DockRowHeight,
        tooltip = "${summary.todoPosition}/${todos.total} ${summary.todoSummary}",
        a11y = a11y,
        clickLabel = Strings.chatTodoExpand(),
        tag = LaneTodoBadgeTag,
        onClick = onClick,
        fill = Color.Transparent,
        border = MiuixTheme.colorScheme.fill16,
    ) {
        TodoProgressRing(summary.todoPosition, todos.total, todos.allDone)
    }
}

/** 待办缩成圆形标记时的测试标签。 */
internal const val LaneTodoBadgeTag = "lane-todo-badge"

private val BadgeOneDigit = 15.dp
private val BadgeTwoDigits = 12.5.dp

/** 并排时右侧圆形代理标记的测试标签。 */
internal const val LaneAgentBadgeTag = "lane-agent-badge"

/** 只有代理、没有待办时撑满整行的代理胶囊：与待办胶囊同高同样式，写「● 代理 N」加当前在做的事。 */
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
                    .chatPanelSurface(
                        glassShape = CapsuleGlassShape,
                        fallbackShape = CircleShape,
                    ),
        )
        OnGlassPanel {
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
                .semantics { contentDescription = a11y }
                .then(modifier),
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
            color = statusTextColor(agents.tone),
            maxLines = 1,
            softWrap = false,
        )
        if (activity != null) {
            Text(
                text = activity,
                style = MiuixTheme.textStyles.footnote1.copy(fontWeight = FontWeight.Medium),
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
