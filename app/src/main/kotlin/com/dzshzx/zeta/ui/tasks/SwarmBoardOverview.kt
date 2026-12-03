package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.conv.SwarmAlertView
import com.dzshzx.zeta.core.conv.SwarmBoardMember
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmPlan
import com.dzshzx.zeta.core.conv.SwarmPlanThread
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.squircle.squircleBackground
import top.yukonga.miuix.kmp.squircle.squircleClip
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
        item(key = "swarm-plan") { SwarmPlanGroup(plan) }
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
            SwarmAlertBanner(
                text = alert.text.ifBlank { alert.detail.ifBlank { alert.member } },
                tone = alertKindTone(alert.kind) ?: StatusTone.Warning,
                clickable = convId.isNotBlank(),
                onClick = { if (convId.isNotBlank()) onOpenMember(convId) },
            )
        }
    }
}

@Composable
private fun SwarmAlertBanner(
    text: String,
    tone: StatusTone,
    clickable: Boolean,
    onClick: () -> Unit,
) {
    val ink = statusTextColor(tone)
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .squircleClip(16.dp)
                .squircleBackground(statusColor(tone).copy(alpha = 0.12f), 16.dp)
                .then(if (clickable) Modifier.clickable(onClick = onClick) else Modifier)
                .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = text,
            style = MiuixTheme.textStyles.body2.copy(fontSize = 14.sp, lineHeight = 20.sp),
            color = ink,
            modifier = Modifier.weight(1f),
        )
        if (clickable) {
            Spacer(Modifier.width(8.dp))
            Icon(
                imageVector = MiuixSymbolIcons.ChevronForward,
                contentDescription = null,
                modifier = Modifier.size(18.dp),
                tint = ink,
            )
        }
    }
}

@Composable
private fun SwarmPlanGroup(plan: SwarmPlan) {
    PreferenceGroup(title = Strings.swarmPlanTitle()) {
        item(key = "plan-body") {
            Column(
                modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 14.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                plan.goal?.let { goal ->
                    if (goal.title.isNotBlank() || goal.line.isNotBlank()) {
                        SwarmGoalBlock(goal.title, goal.line)
                    }
                }
                val coveredTasks = LinkedHashSet<String>()
                plan.threads.forEach { thread ->
                    coveredTasks += thread.tasks
                    SwarmThreadBlock(thread, plan.tasks)
                }
                val extraTasks = plan.tasks.filterKeys { it !in coveredTasks }
                if (extraTasks.isNotEmpty()) {
                    SwarmTaskEntries(extraTasks.entries.map { it.key to it.value })
                }
            }
        }
    }
}

@Composable
private fun SwarmGoalBlock(title: String, line: String) {
    val colors = MiuixTheme.colorScheme
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        if (title.isNotBlank()) {
            Text(
                text = title,
                style =
                    MiuixTheme.textStyles.body1.copy(
                        fontSize = 15.5.sp,
                        fontWeight = FontWeight.SemiBold,
                    ),
                color = colors.onBackground,
            )
        }
        if (line.isNotBlank()) {
            Text(
                text = line,
                style = MiuixTheme.textStyles.body2.copy(fontSize = 13.5.sp, lineHeight = 19.sp),
                color = colors.onSurfaceVariantSummary,
            )
        }
    }
}

@Composable
private fun SwarmThreadBlock(thread: SwarmPlanThread, taskMap: Map<String, String>) {
    val colors = MiuixTheme.colorScheme
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        if (thread.title.isNotBlank()) {
            Text(
                text = thread.title,
                style =
                    MiuixTheme.textStyles.body2.copy(
                        fontSize = 14.5.sp,
                        fontWeight = FontWeight.SemiBold,
                    ),
                color = colors.onBackground,
            )
        }
        if (thread.goal.isNotBlank()) {
            Text(
                text = thread.goal,
                style = MiuixTheme.textStyles.footnote1.copy(fontSize = 13.sp),
                color = colors.onSurfaceVariantSummary,
            )
        }
        val pairs = thread.tasks.map { key -> key to (taskMap[key] ?: "") }
        if (pairs.isNotEmpty()) SwarmTaskEntries(pairs)
    }
}

@Composable
private fun SwarmTaskEntries(entries: List<Pair<String, String>>) {
    val colors = MiuixTheme.colorScheme
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        entries.forEach { (name, desc) ->
            if (desc.isNotBlank()) {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = name,
                        style =
                            MiuixTheme.textStyles.footnote1.copy(
                                fontSize = 13.sp,
                                fontWeight = FontWeight.SemiBold,
                            ),
                        color = colors.onBackground,
                    )
                    Text(
                        text = desc,
                        style =
                            MiuixTheme.textStyles.footnote1.copy(
                                fontSize = 13.sp,
                                lineHeight = 18.sp,
                            ),
                        color = colors.onSurfaceVariantSummary,
                    )
                }
            } else {
                Text(
                    text = "• $name",
                    style =
                        MiuixTheme.textStyles.footnote1.copy(
                            fontSize = 13.sp,
                            lineHeight = 18.sp,
                        ),
                    color = colors.onSurfaceVariantSummary,
                )
            }
        }
    }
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

@Composable
private fun SwarmMemberRow(
    member: SwarmBoardMember,
    alert: StatusTone?,
    onOpen: (() -> Unit)?,
) {
    val colors = MiuixTheme.colorScheme
    val working = member.status.equals("working", ignoreCase = true)
    val metaColor = statusTextColor(alert, colors.onSurfaceVariantSummary)

    Row(
        modifier =
            Modifier.fillMaxWidth()
                .then(if (onOpen != null) Modifier.clickable(onClick = onOpen) else Modifier)
                .padding(horizontal = 16.dp, vertical = 13.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            MemberTitleRow(member, alert)
            if (working && member.activity.isNotBlank()) {
                Text(
                    text = member.activity,
                    style = MiuixTheme.textStyles.footnote1.copy(fontSize = 13.sp),
                    color = colors.primary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Text(
                text = memberMetaLine(member),
                style = MiuixTheme.textStyles.footnote1.copy(fontSize = 12.5.sp),
                color = metaColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Spacer(Modifier.width(10.dp))
        MemberStatusEnd(member, working, alert, clickable = onOpen != null)
    }
}

@Composable
private fun MemberTitleRow(member: SwarmBoardMember, alert: StatusTone?) {
    val colors = MiuixTheme.colorScheme
    val roleLabel = member.roleText.ifBlank { member.role }
    Row(verticalAlignment = Alignment.CenterVertically) {
        MemberStatusDot(member.status, alert)
        Spacer(Modifier.width(8.dp))
        Text(
            text = member.name,
            style =
                MiuixTheme.textStyles.body1.copy(
                    fontSize = 15.5.sp,
                    fontWeight = FontWeight.SemiBold,
                ),
            color = colors.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        if (roleLabel.isNotBlank()) {
            Spacer(Modifier.width(8.dp))
            Text(
                text = roleLabel,
                style = MiuixTheme.textStyles.footnote1.copy(fontSize = 12.5.sp),
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun MemberStatusEnd(
    member: SwarmBoardMember,
    working: Boolean,
    alert: StatusTone?,
    clickable: Boolean,
) {
    val colors = MiuixTheme.colorScheme
    val statusLabel = member.statusText.ifBlank { member.status }
    val textColor = statusTextColor(alert ?: memberTextTone(member.status))
    val weight = if (working || alert != null) FontWeight.Medium else FontWeight.Normal
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
            text = statusLabel,
            style = MiuixTheme.textStyles.footnote1.copy(fontSize = 13.sp, fontWeight = weight),
            color = textColor,
            maxLines = 1,
        )
        if (clickable) {
            Spacer(Modifier.width(4.dp))
            Icon(
                imageVector = MiuixSymbolIcons.ChevronForward,
                contentDescription = null,
                modifier = Modifier.size(16.dp),
                tint = colors.onSurfaceVariantActions,
            )
        }
    }
}

@Composable
private fun MemberStatusDot(status: String, alert: StatusTone?) {
    val color = statusColor(alert ?: memberDotTone(status))
    if (alert == null && status.equals("waiting", ignoreCase = true)) {
        Box(Modifier.size(8.dp).clip(CircleShape).border(1.5.dp, color, CircleShape))
    } else {
        Box(Modifier.size(8.dp).clip(CircleShape).background(color))
    }
}

/** 没有告警时成员状态点的语义：工作中进行中，等待中性（空心环），其余停用。有告警时点和状态文字都用告警的语义。 */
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

@Composable
private fun SwarmTerminatedToggleRow(count: Int, expanded: Boolean, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .clickable(onClick = onClick)
                .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = Strings.swarmTerminatedGroup(count),
            style = MiuixTheme.textStyles.body2.copy(fontSize = 14.sp),
            color = colors.onSurfaceVariantSummary,
            modifier = Modifier.weight(1f),
        )
        Text(
            text = if (expanded) "${Strings.swarmCollapse()} ▴" else "${Strings.swarmExpand()} ▾",
            style = MiuixTheme.textStyles.footnote1.copy(fontSize = 13.sp),
            color = colors.onSurfaceVariantActions,
        )
    }
}

/** 独立的状态提示卡片（多机不支持或读盘出错），保持 Miuix 无边框圆角风格。 */
@Composable
internal fun SwarmNoticeCard(text: String, isWarning: Boolean = true) {
    val accent =
        if (isWarning) statusTextColor(StatusTone.Warning)
        else MiuixTheme.colorScheme.onSurfaceVariantSummary
    val container =
        if (isWarning) statusColor(StatusTone.Warning).copy(alpha = 0.12f)
        else MiuixTheme.colorScheme.surfaceContainer
    Box(
        modifier =
            Modifier.fillMaxWidth()
                .padding(horizontal = 12.dp)
                .padding(bottom = 12.dp)
                .squircleClip(16.dp)
                .squircleBackground(container, 16.dp)
                .padding(horizontal = 16.dp, vertical = 14.dp),
    ) {
        Text(
            text = text,
            style = MiuixTheme.textStyles.body2.copy(fontSize = 14.sp, lineHeight = 20.sp),
            color = accent,
        )
    }
}
