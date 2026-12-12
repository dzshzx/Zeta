package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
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
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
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
import com.dzshzx.zeta.ui.components.FoldResize
import com.dzshzx.zeta.ui.components.SwarmAvatar
import com.dzshzx.zeta.ui.components.SwarmMemberName
import com.dzshzx.zeta.ui.components.SwarmMemberNow
import com.dzshzx.zeta.ui.components.WorkflowBar
import com.dzshzx.zeta.ui.components.WorkflowMarkIcon
import com.dzshzx.zeta.ui.components.miuix.ChatPanelShape
import com.dzshzx.zeta.ui.components.miuix.OnGlassPanel
import com.dzshzx.zeta.ui.components.miuix.PanelRowDivider
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.chatPanelSurface
import com.dzshzx.zeta.ui.components.overflowFade
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 从聊天页打开工作流页（参数是哪一次）和协同工作板。进度条和聊天里的记录行都用它，不逐层传回调。 */
@Immutable internal class CrewPages(val openWorkflow: (String) -> Unit, val openSwarm: () -> Unit)

internal val LocalCrewPages = staticCompositionLocalOf { CrewPages({}, {}) }

internal val DockRowHeight = 40.dp
private val DockPadding = 16.dp
private val DockIconSize = 20.dp
private val DockGap = 10.dp

internal const val WorkflowDockTag = "workflow-dock"
internal const val SwarmDockTag = "swarm-dock"

/** 输入框上方的进度条要画的：在跑的各次工作流，或还在的协同队伍。前者只有 Claude Code 有，后者只有 Antigravity 有，不会同时出现。 */
@Immutable internal data class CrewDockContent(val runs: List<WorkflowRun>, val crew: SwarmCrew?)

/** 工作流都跑完、协同队伍也不在了时为 null。 */
@Composable
internal fun crewDockContent(conversation: Conversation): CrewDockContent? {
    val content by
        remember(conversation) {
            derivedStateOf {
                val runs = conversation.workflows.filter { it.running }
                val crew = conversation.swarmCrew?.takeIf { it.live && runs.isEmpty() }
                if (runs.isEmpty() && crew == null) null else CrewDockContent(runs, crew)
            }
        }
    return content
}

/**
 * 输入框上方那一行（[ComposerStatusLane]）的主位：工作流的进度或协同队伍，翻看历史、接着聊天都不收起（聊天里只留一行记录，会被新消息顶上去）。
 * 收起时一行，点开是工作流的各阶段或队伍的每个成员，再往下点进整页。
 */
@Composable
internal fun CrewDock(
    content: CrewDockContent,
    expanded: Boolean,
    onToggle: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val pages = LocalCrewPages.current
    val crew = content.crew
    if (crew != null) SwarmDock(crew, expanded, onToggle, pages.openSwarm, modifier)
    else WorkflowDock(content.runs, expanded, onToggle, pages.openWorkflow, modifier)
}

/** 进度条的底板：和输入框同一种面板，点开、收起时高度跟着变。 */
@Composable
private fun DockPanel(modifier: Modifier, tag: String, content: @Composable () -> Unit) {
    Box(modifier.testTag(tag)) {
        Box(Modifier.matchParentSize().chatPanelSurface())
        OnGlassPanel {
            Column(
                Modifier.fillMaxWidth().clip(ChatPanelShape).animateContentSize(FoldResize),
            ) {
                content()
            }
        }
    }
}

/** 点开以后中间那一段最高到哪：窗口去掉键盘以后的一半，再长就在里面滚，输入框始终够得着。 */
@Composable
private fun dockContentMaxHeight(): Dp {
    val density = LocalDensity.current
    val window = LocalWindowInfo.current.containerSize.height
    val ime = WindowInsets.ime.getBottom(density)
    return with(density) { ((window - ime) * 0.42f).toDp() }.coerceAtLeast(96.dp)
}

/** 点开以后中间那一段，长了在里面滚。 */
@Composable
private fun DockBody(content: @Composable () -> Unit) {
    val scroll = rememberScrollState()
    Column(
        Modifier.heightIn(max = dockContentMaxHeight())
            .overflowFade(scroll)
            .verticalScroll(scroll)
            .padding(bottom = 6.dp),
    ) {
        content()
    }
}

/** 进度条的第一行：图标、中间的内容和展开、收起的折角，整行可点。 */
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
private fun RowScope.DockTitle(text: String) {
    Text(
        text = text,
        style = dockTextStyle(),
        fontWeight = FontWeight.Medium,
        color = MiuixTheme.colorScheme.onBackground,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier = Modifier.weight(1f),
    )
}

/** 最后一行「查看每个子代理」「打开消息板与分工」。 */
@Composable
private fun DockFooter(text: String, onClick: () -> Unit) {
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
            modifier = Modifier.weight(1f),
        )
        RowArrow()
    }
}

@Composable private fun DockDivider() = PanelRowDivider(DockPadding, DockPadding)

@Composable
private fun dockTextStyle(): TextStyle =
    MiuixTheme.textStyles.body2.copy(fontFeatureSettings = "tnum")

// ---- 工作流

@Composable
private fun WorkflowDock(
    runs: List<WorkflowRun>,
    expanded: Boolean,
    onToggle: () -> Unit,
    onOpen: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val single = runs.singleOrNull()
    DockPanel(modifier, WorkflowDockTag) {
        if (!expanded) {
            WorkflowDockLine(runs, onToggle)
            return@DockPanel
        }
        DockHeader(ZetaIcons.Workflow, expanded = true, description = "", onToggle = onToggle) {
            DockTitle(single?.title ?: Strings.workflowDockMany(runs.size))
        }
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
        if (single != null) DockFooter(Strings.workflowOpenPage(), onClick = { onOpen(single.id) })
    }
}

/** 收起时的一行：正在做的阶段和它的进度；还没分出阶段时是整次的，同时几个时是合起来的。 */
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
        Text(
            text = title,
            style = dockTextStyle(),
            fontWeight = FontWeight.Medium,
            color = MiuixTheme.colorScheme.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.widthIn(max = 160.dp),
        )
        Spacer(Modifier.width(DockGap))
        WorkflowBar(ended, failed, total, Modifier.weight(1f))
        Spacer(Modifier.width(DockGap))
        Text(
            text = progress,
            style = dockTextStyle(),
            color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            maxLines = 1,
            softWrap = false,
        )
    }
}

/** 同时有几个工作流时，各自的标题行，点了进它的整页。 */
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

/** 各阶段一行一个：状态图标和标题行的图标对齐，进度条和行尾的字各行对齐。 */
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
                modifier = Modifier.width(endWidth),
            )
        }
    }
}

/** 几段单行字里最宽的那段有多宽。 */
@Composable
private fun rememberWidest(texts: List<String>, style: TextStyle): Dp {
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    return remember(texts, style, density) {
        val widest = texts.maxOfOrNull { measurer.measure(it, style, maxLines = 1).size.width } ?: 0
        with(density) { (widest + 1).toDp() }
    }
}

// ---- 协同队伍

@Composable
private fun SwarmDock(
    crew: SwarmCrew,
    expanded: Boolean,
    onToggle: () -> Unit,
    onOpen: () -> Unit,
    modifier: Modifier = Modifier,
) {
    DockPanel(modifier, SwarmDockTag) {
        if (!expanded) {
            DockHeader(
                icon = ZetaIcons.SwarmTeam,
                expanded = false,
                description = swarmDockDescription(crew),
                onToggle = onToggle,
            ) {
                AvatarRow(crew.members, Modifier.weight(1f))
            }
            return@DockPanel
        }
        DockHeader(ZetaIcons.SwarmTeam, expanded = true, description = "", onToggle = onToggle) {
            DockTitle(crew.title)
        }
        DockBody {
            crew.members.forEach { DockMemberRow(it) }
        }
        DockFooter(Strings.swarmOpenBoard(), onClick = onOpen)
    }
}

/** 收起时只有头像，读屏念队伍标题、出错的和工作中的成员。 */
private fun swarmDockDescription(crew: SwarmCrew): String =
    (listOf(crew.title) +
            crew.members
                .filter { it.alert.isNotEmpty() || it.working }
                .map { listOf(it.name, it.alert).filter(String::isNotEmpty).joinToString(" ") })
        .joinToString(Strings.commonListSeparator())

private val DockAvatar = 28.dp
private val DockAvatarGap = 8.dp

/** 一排头像，放不下的写成「+N」。 */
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
                )
            }
        }
    }
}

/** 一个成员：头像、名字和后面的身份，工作中时下面是在做什么，出错时是出了什么错。 */
@Composable
private fun DockMemberRow(member: SwarmCrewMember) {
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .heightIn(min = 40.dp)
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
    }
}
