package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.conv.SwarmAlertView
import com.dzshzx.zeta.core.conv.SwarmBoardMember
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmPlan
import com.dzshzx.zeta.core.conv.SwarmPlanGoal
import com.dzshzx.zeta.core.conv.SwarmPlanThread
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
            SwarmAlertsList(
                alerts = board.alerts,
                members = board.members,
                onOpenMember = onOpenMember,
            )
        }
    }
    val plan = board.plan
    if (plan != null && plan.hasContent) {
        item(key = "swarm-plan") { SwarmPlanGroup(plan, board.members, board.alerts) }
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
    members: List<SwarmBoardMember>,
    onOpenMember: (String) -> Unit,
) {
    Column(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp).padding(bottom = 10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        alerts.forEach { alert ->
            val convId = resolveAlertConversationId(alert, members)
            NoticeBlock(
                text = alert.text.ifBlank { alert.detail.ifBlank { alert.member } },
                tone = alertKindTone(alert.kind) ?: StatusTone.Warning,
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
    alerts: List<SwarmAlertView>,
) {
    val byName = members.associateBy { it.name.lowercase() }
    val alertKinds = alertKindsByMember(alerts)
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
                    val member = byName[name.lowercase()]
                    val alert = member?.let {
                        memberAlertTone(it, alertKinds[name.lowercase()].orEmpty())
                    }
                    SwarmTaskRow(name, plan.tasks[name].orEmpty(), member, alert)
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
private fun SwarmTaskRow(
    name: String,
    task: String,
    member: SwarmBoardMember?,
    alert: StatusTone?,
) {
    BasicComponent(
        title = name,
        summary = task.ifBlank { null },
        endActions =
            if (member != null && memberStatusWord(member, alert).isNotBlank()) {
                { MemberStatusValue(member, alert) }
            } else {
                null
            },
    )
}

/** 成员的状态词：有告警时说告警（出错、额度用完）并取告警的颜色，和名字前的圆点、页顶的提示块说的是同一件事；没有告警时是成员自己的状态（工作中是进行中的颜色，其余中性）。 */
private fun memberStatusWord(member: SwarmBoardMember, alert: StatusTone?): String =
    when (alert) {
        StatusTone.Error -> Strings.swarmMemberErrored()
        StatusTone.Warning -> Strings.swarmMemberOutOfQuota()
        else -> member.statusText.ifBlank { member.status }
    }

@Composable
private fun MemberStatusValue(member: SwarmBoardMember, alert: StatusTone?) {
    PreferenceValue(
        memberStatusWord(member, alert),
        color = statusTextColor(alert ?: memberTextTone(member.status)),
    )
}

@Composable
private fun SwarmMembersGroup(
    board: SwarmPage,
    terminatedExpanded: Boolean,
    onToggleTerminated: () -> Unit,
    onOpenMember: (String) -> Unit,
) {
    val groups = groupAndSortMembers(board.members)
    val alertKinds = alertKindsByMember(board.alerts)
    val footer = if (board.members.isNotEmpty()) Strings.swarmMembersFooter() else null

    PreferenceGroup(title = Strings.swarmMembersTitle(), footer = footer) {
        if (board.members.isEmpty()) {
            item(key = "empty") {
                if (board.loaded) EmptyRow(Strings.swarmMembersEmpty())
                else LoadingRow(Strings.swarmLoading())
            }
            return@PreferenceGroup
        }
        swarmMemberRows("active", groups.active, alertKinds, onOpenMember)
        if (groups.terminated.isNotEmpty()) {
            item(key = "terminated-toggle") {
                SwarmTerminatedToggleRow(
                    count = groups.terminated.size,
                    expanded = terminatedExpanded,
                    onClick = onToggleTerminated,
                )
            }
            if (terminatedExpanded) {
                swarmMemberRows("term", groups.terminated, alertKinds, onOpenMember)
            }
        }
    }
}

/** 每个成员（名字小写）身上有哪几类告警。 */
private fun alertKindsByMember(alerts: List<SwarmAlertView>): Map<String, Set<String>> =
    alerts.groupBy({ it.member.lowercase() }, { it.kind }).mapValues { (_, kinds) -> kinds.toSet() }

/** 告警类型的语义：出错类是出错，额度类是警告；别的类型（卡住）不算成员告警，是 null。顶部告警横幅和成员行共用。 */
private fun alertKindTone(kind: String): StatusTone? =
    when (kind) {
        "error" -> StatusTone.Error
        "quota" -> StatusTone.Warning
        else -> null
    }

/** 成员告警的语义：身上的告警和最后一步出错里最重的一种（出错重于额度），没有告警是 null。归不了类的最后一步出错算出错。 */
private fun memberAlertTone(member: SwarmBoardMember, kinds: Set<String>): StatusTone? {
    val tones =
        kinds.mapNotNull(::alertKindTone) +
            listOfNotNull(member.failure?.let { alertKindTone(it.kind) ?: StatusTone.Error })
    return if (StatusTone.Error in tones) StatusTone.Error else tones.firstOrNull()
}

private fun PreferenceGroupScope.swarmMemberRows(
    keyPrefix: String,
    members: List<SwarmBoardMember>,
    alertKinds: Map<String, Set<String>>,
    onOpenMember: (String) -> Unit,
) {
    members.forEach { member ->
        item(key = "$keyPrefix:${member.name}") {
            val alert = memberAlertTone(member, alertKinds[member.name.lowercase()].orEmpty())
            val openAction =
                member.conversationId.takeIf { it.isNotBlank() }?.let { id -> { onOpenMember(id) } }
            SwarmMemberRow(member = member, alert = alert, onOpen = openAction)
        }
    }
}

/**
 * 一个成员：Miuix
 * 标准行，内容自己排三行。第一行状态圆点、名字和角色；工作中时第二行是在做什么（默认字色）；最后一行是模型和计数（成句说明的灰，小一档，和行尾的状态词并排时放得下一行）。行尾是成员自己的状态词，
 * 能打开时再跟一个箭头。
 */
@Composable
private fun SwarmMemberRow(
    member: SwarmBoardMember,
    alert: StatusTone?,
    onOpen: (() -> Unit)?,
) {
    val colors = MiuixTheme.colorScheme
    val working = member.status.equals("working", ignoreCase = true)
    BasicComponent(
        endActions = {
            MemberStatusValue(member, alert)
            if (onOpen != null) RowArrow()
        },
        onClick = onOpen,
    ) {
        MemberTitleRow(member, alert)
        if (working && member.activity.isNotBlank()) {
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
private fun MemberTitleRow(member: SwarmBoardMember, alert: StatusTone?) {
    val colors = MiuixTheme.colorScheme
    val roleLabel = member.roleText.ifBlank { member.role }
    Row(verticalAlignment = Alignment.CenterVertically) {
        MemberStatusDot(member.status, alert)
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
            )
        }
    }
}

/** 成员名前的状态圆点：各行一样大，只换颜色（有告警按告警取色，工作中进行中，等待中性，其余停用）。 */
@Composable
private fun MemberStatusDot(status: String, alert: StatusTone?) {
    StatusDot(alert ?: memberDotTone(status))
}

/** 没有告警时成员状态点的语义：工作中进行中，等待中性，其余（已终止）停用。每行都是同样大小的圆点，只换颜色。有告警时点和状态文字都用告警的语义。 */
private fun memberDotTone(status: String): StatusTone =
    when {
        status.equals("working", ignoreCase = true) -> StatusTone.Running
        status.equals("waiting", ignoreCase = true) -> StatusTone.Neutral
        else -> StatusTone.Disabled
    }

/** 没有告警时成员状态文字的语义：工作中进行中，其余中性。 */
private fun memberTextTone(status: String): StatusTone =
    when {
        status.equals("working", ignoreCase = true) -> StatusTone.Running
        else -> StatusTone.Neutral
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
