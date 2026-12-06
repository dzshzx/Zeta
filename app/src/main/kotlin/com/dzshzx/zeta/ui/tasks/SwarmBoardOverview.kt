package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.conv.MemberStatus
import com.dzshzx.zeta.core.conv.SwarmAlertView
import com.dzshzx.zeta.core.conv.SwarmBoardMember
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmPlan
import com.dzshzx.zeta.core.conv.SwarmPlanGoal
import com.dzshzx.zeta.core.conv.SwarmPlanThread
import com.dzshzx.zeta.core.conv.memberStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.NoticeBlock
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.SmallTitle
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 「总览与成员」页的列表项：告警条、目标与任务进度、成员名册（含默认折叠的已终止分组）。 */
internal fun LazyListScope.swarmOverviewItems(
    board: SwarmPage,
    terminatedExpanded: Boolean,
    onToggleTerminated: () -> Unit,
    onOpenMember: (String) -> Unit,
) {
    if (board.alerts.isNotEmpty()) {
        item(key = "swarm-alerts") {
            SwarmAlertsList(alerts = board.alerts, onOpenMember = onOpenMember)
        }
    }
    val plan = board.plan
    if (plan != null && plan.hasContent) {
        item(key = "swarm-plan") { SwarmPlanGroup(plan, board.members) }
    }
    item(key = "swarm-members") {
        SwarmMembersGroup(
            board = board,
            terminatedExpanded = terminatedExpanded,
            onToggleTerminated = onToggleTerminated,
            onOpenMember = onOpenMember,
        )
    }
}

@Composable
private fun SwarmAlertsList(
    alerts: List<SwarmAlertView>,
    onOpenMember: (String) -> Unit,
) {
    Column(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp).padding(bottom = 10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        alerts.forEach { alert ->
            val convId = alert.conversationId
            NoticeBlock(
                text = alert.text.ifBlank { alert.detail.ifBlank { alert.member } },
                tone = alertSeverityTone(alert.severity) ?: StatusTone.Warning,
                onClick = if (convId.isNotBlank()) ({ onOpenMember(convId) }) else null,
            )
        }
    }
}

/** 计划里的一段：一条任务线（没有线的散任务 [thread] 为 null）和它下面的任务名。 */
private data class SwarmPlanSection(val thread: SwarmPlanThread?, val tasks: List<String>)

/** 按任务线分段；没归进任何一条线的任务放在最后一段。 */
private fun planSections(plan: SwarmPlan): List<SwarmPlanSection> {
    val covered = plan.threads.flatMap { it.tasks }.toSet()
    val extra = plan.tasks.keys.filter { it !in covered }
    return plan.threads.map { SwarmPlanSection(it, it.tasks) } +
        listOfNotNull(extra.takeIf { it.isNotEmpty() }?.let { SwarmPlanSection(null, it) })
}

/**
 * 「目标与任务进度」卡片：总目标是卡片头（标题、说明），下面每条任务线一个卡片里的小标题，任务一行一个 Miuix 标准行（任务名、要做的事），
 * 行尾是负责它的成员的状态词，和名册里同一个词同一个颜色（[MemberStatusValue]）。计划里任务按成员名记（`tasks: {成员:
 * 任务}`），状态取同名成员的；对不上成员的任务不写状态。
 */
@Composable
private fun SwarmPlanGroup(
    plan: SwarmPlan,
    members: List<SwarmBoardMember>,
) {
    val byName = remember(members) { members.associateBy { it.name.lowercase() } }
    val sections = planSections(plan)
    val goal = plan.goal ?: SwarmPlanGoal()
    PreferenceGroup(title = Strings.swarmPlanTitle()) {
        if (goal.title.isNotBlank() || goal.line.isNotBlank()) {
            item(key = "plan-head") { SwarmPlanHeader(goal) }
        }
        sections.forEachIndexed { index, section ->
            val thread = section.thread
            if (thread != null && (thread.title.isNotBlank() || thread.goal.isNotBlank())) {
                item(key = "thread:$index") { SwarmThreadLabel(thread) }
            }
            section.tasks.forEach { name ->
                item(key = "task:$index:$name") {
                    SwarmTaskRow(name, plan.tasks[name].orEmpty(), byName[name.lowercase()])
                }
            }
        }
    }
}

@Composable
private fun SwarmPlanHeader(goal: SwarmPlanGoal) {
    val colors = MiuixTheme.colorScheme
    Column(
        modifier = Modifier.fillMaxWidth().padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        if (goal.title.isNotBlank()) {
            Text(
                text = goal.title,
                style = MiuixTheme.textStyles.title4,
                fontWeight = FontWeight.SemiBold,
                color = colors.onBackground,
            )
        }
        if (goal.line.isNotBlank()) {
            Text(
                text = goal.line,
                style = MiuixTheme.textStyles.body2,
                color = colors.onSurfaceVariantSummary,
            )
        }
    }
}

/** 一条任务线的小标题：Miuix 分组小标题的样子挪进卡片，左缘对齐行的文字；线的目标是下面一句小号说明。 */
@Composable
private fun SwarmThreadLabel(thread: SwarmPlanThread) {
    Column(Modifier.fillMaxWidth().padding(top = 8.dp)) {
        if (thread.title.isNotBlank()) {
            SmallTitle(thread.title, insideMargin = PaddingValues(horizontal = 16.dp))
        }
        if (thread.goal.isNotBlank()) {
            SmallNote(thread.goal, Modifier.padding(horizontal = 16.dp).padding(top = 2.dp))
        }
    }
}

@Composable
private fun SwarmTaskRow(name: String, task: String, member: SwarmBoardMember?) {
    val word = member?.let(::memberStatusWord).orEmpty()
    BasicComponent(
        title = name,
        summary = task.ifBlank { null },
        endActions =
            if (member != null && word.isNotBlank()) {
                { MemberStatusValue(member, word) }
            } else {
                null
            },
    )
}

/** 成员的状态词：直接消费中枢算好的 `displayStatusText`，缺省回退 `statusText` / `status`。 */
private fun memberStatusWord(member: SwarmBoardMember): String =
    member.displayStatusText.ifBlank { member.statusText.ifBlank { member.status } }

@Composable
private fun RowScope.MemberStatusValue(member: SwarmBoardMember, word: String) {
    val tone = alertSeverityTone(member.alertSeverity) ?: memberStatus(member.status).textTone
    PreferenceValue(word, color = statusTextColor(tone))
}

@Composable
private fun SwarmMembersGroup(
    board: SwarmPage,
    terminatedExpanded: Boolean,
    onToggleTerminated: () -> Unit,
    onOpenMember: (String) -> Unit,
) {
    val active = board.activeMembers
    val terminated = board.terminatedMembers
    val hasAny = active.isNotEmpty() || terminated.isNotEmpty()
    val footer = if (hasAny) Strings.swarmMembersFooter() else null

    PreferenceGroup(title = Strings.swarmMembersTitle(), footer = footer) {
        if (!hasAny) {
            item(key = "empty") {
                if (board.loaded) EmptyRow(Strings.swarmMembersEmpty())
                else LoadingRow(Strings.swarmLoading())
            }
            return@PreferenceGroup
        }
        swarmMemberRows("active", active, onOpenMember)
        swarmTerminatedSection(terminated, terminatedExpanded, onToggleTerminated, onOpenMember)
    }
}

private fun PreferenceGroupScope.swarmTerminatedSection(
    terminated: List<SwarmBoardMember>,
    expanded: Boolean,
    onToggle: () -> Unit,
    onOpenMember: (String) -> Unit,
) {
    if (terminated.isEmpty()) return
    item(key = "terminated-toggle") {
        SwarmTerminatedToggleRow(
            count = terminated.size,
            expanded = expanded,
            onClick = onToggle,
        )
    }
    if (expanded) {
        swarmMemberRows("term", terminated, onOpenMember)
    }
}

private fun PreferenceGroupScope.swarmMemberRows(
    keyPrefix: String,
    members: List<SwarmBoardMember>,
    onOpenMember: (String) -> Unit,
) {
    members.forEach { member ->
        item(key = "$keyPrefix:${member.name}") {
            val openAction =
                member.conversationId.takeIf { it.isNotBlank() }?.let { id -> { onOpenMember(id) } }
            SwarmMemberRow(member, onOpen = openAction)
        }
    }
}

/**
 * 一个成员：Miuix
 * 标准行，内容自己排三行。第一行状态圆点、名字和角色；工作中时第二行是在做什么（默认字色）；最后一行是模型和计数（成句说明的灰，小一档，和行尾的状态词并排时放得下一行）。行尾是成员自己的状态词，
 * 能打开时再跟一个箭头。
 */
@Composable
private fun SwarmMemberRow(member: SwarmBoardMember, onOpen: (() -> Unit)?) {
    val colors = MiuixTheme.colorScheme
    val status = memberStatus(member.status)
    BasicComponent(
        endActions = {
            MemberStatusValue(member, memberStatusWord(member))
            if (onOpen != null) RowArrow()
        },
        onClick = onOpen,
    ) {
        MemberTitleRow(member, status)
        if (status == MemberStatus.Working && member.activity.isNotBlank()) {
            Text(
                text = member.activity,
                style = MiuixTheme.textStyles.body2,
                color = colors.onBackground,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Text(
            text = memberMetaLine(member),
            style = MiuixTheme.textStyles.footnote1,
            color = colors.onSurfaceVariantSummary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun MemberTitleRow(member: SwarmBoardMember, status: MemberStatus) {
    val colors = MiuixTheme.colorScheme
    val roleLabel = member.roleText.ifBlank { member.role }
    val dotTone = alertSeverityTone(member.alertSeverity) ?: status.dotTone
    Row(verticalAlignment = Alignment.CenterVertically) {
        // 状态圆点各行一样大，只换颜色；有告警时圆点和状态词都用告警的语义
        StatusDot(dotTone)
        Spacer(Modifier.width(8.dp))
        // 名字太长时自己省略，后面的角色词留着
        Text(
            text = member.name,
            style = MiuixTheme.textStyles.body1,
            color = colors.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false),
        )
        if (roleLabel.isNotBlank()) {
            Spacer(Modifier.width(8.dp))
            Text(
                text = roleLabel,
                style = MiuixTheme.textStyles.body2,
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.widthIn(max = 120.dp),
            )
        }
    }
}

/** 「已终止成员」分组的开关行：和聊天页的可折叠块同一种标题行（行首图标、弱化的小字标题、行尾展开箭头），一眼看得出是折叠开关，不像上面成员行那样点进别的页。 */
@Composable
private fun SwarmTerminatedToggleRow(count: Int, expanded: Boolean, onClick: () -> Unit) {
    FoldHeaderRow(
        icon = MiuixSymbolIcons.Contacts,
        title = Strings.swarmTerminatedGroup(count),
        expanded = expanded,
        onClick = onClick,
    )
}
