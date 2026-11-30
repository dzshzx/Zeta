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
import androidx.compose.ui.graphics.Color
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
import com.dzshzx.zeta.ui.components.StatusWarning
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.success
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.icon.MiuixIcons
import top.yukonga.miuix.kmp.icon.extended.ChevronForward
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
                clickable = convId.isNotBlank(),
                onClick = { if (convId.isNotBlank()) onOpenMember(convId) },
            )
        }
    }
}

@Composable
private fun SwarmAlertBanner(text: String, clickable: Boolean, onClick: () -> Unit) {
    val warning = StatusWarning
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .squircleClip(16.dp)
                .squircleBackground(warning.copy(alpha = 0.12f), 16.dp)
                .then(if (clickable) Modifier.clickable(onClick = onClick) else Modifier)
                .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = text,
            style = MiuixTheme.textStyles.body2.copy(fontSize = 14.sp, lineHeight = 20.sp),
            color = warning,
            modifier = Modifier.weight(1f),
        )
        if (clickable) {
            Spacer(Modifier.width(8.dp))
            Icon(
                imageVector = MiuixIcons.ChevronForward,
                contentDescription = null,
                modifier = Modifier.size(18.dp),
                tint = warning,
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
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        entries.forEach { (name, desc) ->
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.Top,
            ) {
                if (desc.isNotBlank()) {
                    Text(
                        text = name,
                        style =
                            MiuixTheme.textStyles.footnote1.copy(
                                fontSize = 13.sp,
                                fontWeight = FontWeight.SemiBold,
                            ),
                        color = colors.onBackground,
                        modifier = Modifier.width(64.dp),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Spacer(Modifier.width(8.dp))
                    Text(
                        text = desc,
                        style =
                            MiuixTheme.textStyles.footnote1.copy(
                                fontSize = 13.sp,
                                lineHeight = 18.sp,
                            ),
                        color = colors.onSurfaceVariantSummary,
                        modifier = Modifier.weight(1f),
                    )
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
}

@Composable
private fun SwarmMembersGroup(
    board: SwarmPage,
    terminatedExpanded: Boolean,
    onToggleTerminated: () -> Unit,
    onOpenMember: (String) -> Unit,
) {
    val groups = groupAndSortMembers(board.members)
    val alertedMembers = alertedMemberNames(board.alerts)
    val footer = if (board.members.isNotEmpty()) Strings.swarmMembersFooter() else null

    PreferenceGroup(title = Strings.swarmMembersTitle(), footer = footer) {
        if (board.members.isEmpty()) {
            item(key = "empty") {
                val label =
                    if (board.loaded) Strings.swarmMembersEmpty() else Strings.swarmLoading()
                BasicComponent(title = label, enabled = false)
            }
            return@PreferenceGroup
        }
        swarmMemberRows("active", groups.active, alertedMembers, onOpenMember)
        if (groups.terminated.isNotEmpty()) {
            item(key = "terminated-toggle") {
                SwarmTerminatedToggleRow(
                    count = groups.terminated.size,
                    expanded = terminatedExpanded,
                    onClick = onToggleTerminated,
                )
            }
            if (terminatedExpanded) {
                swarmMemberRows("term", groups.terminated, alertedMembers, onOpenMember)
            }
        }
    }
}

private fun alertedMemberNames(alerts: List<SwarmAlertView>): Set<String> =
    alerts.filter { it.kind == "error" || it.kind == "quota" }.map { it.member.lowercase() }.toSet()

private fun PreferenceGroupScope.swarmMemberRows(
    keyPrefix: String,
    members: List<SwarmBoardMember>,
    alertedMembers: Set<String>,
    onOpenMember: (String) -> Unit,
) {
    members.forEach { member ->
        item(key = "$keyPrefix:${member.name}") {
            val hasAlert = member.name.lowercase() in alertedMembers || member.failure != null
            val openAction =
                member.conversationId.takeIf { it.isNotBlank() }?.let { id -> { onOpenMember(id) } }
            SwarmMemberRow(member = member, hasAlert = hasAlert, onOpen = openAction)
        }
    }
}

@Composable
private fun SwarmMemberRow(
    member: SwarmBoardMember,
    hasAlert: Boolean,
    onOpen: (() -> Unit)?,
) {
    val colors = MiuixTheme.colorScheme
    val working = member.status.equals("working", ignoreCase = true)
    val metaColor = if (hasAlert) StatusWarning else colors.onSurfaceVariantSummary

    Row(
        modifier =
            Modifier.fillMaxWidth()
                .then(if (onOpen != null) Modifier.clickable(onClick = onOpen) else Modifier)
                .padding(horizontal = 16.dp, vertical = 13.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            MemberTitleRow(member, hasAlert)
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
        MemberStatusEnd(member, working, hasAlert, clickable = onOpen != null)
    }
}

@Composable
private fun MemberTitleRow(member: SwarmBoardMember, hasAlert: Boolean) {
    val colors = MiuixTheme.colorScheme
    val roleLabel = member.roleText.ifBlank { member.role }
    Row(verticalAlignment = Alignment.CenterVertically) {
        MemberStatusDot(member.status, hasAlert)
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
    hasAlert: Boolean,
    clickable: Boolean,
) {
    val colors = MiuixTheme.colorScheme
    val statusLabel = member.statusText.ifBlank { member.status }
    val statusColor = memberStatusColor(member.status, hasAlert)
    val weight = if (working || hasAlert) FontWeight.Medium else FontWeight.Normal
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
            text = statusLabel,
            style = MiuixTheme.textStyles.footnote1.copy(fontSize = 13.sp, fontWeight = weight),
            color = statusColor,
            maxLines = 1,
        )
        if (clickable) {
            Spacer(Modifier.width(4.dp))
            Icon(
                imageVector = MiuixIcons.ChevronForward,
                contentDescription = null,
                modifier = Modifier.size(16.dp),
                tint = colors.onSurfaceVariantActions,
            )
        }
    }
}

@Composable
private fun MemberStatusDot(status: String, hasAlert: Boolean) {
    val colors = MiuixTheme.colorScheme
    when {
        hasAlert -> Box(Modifier.size(8.dp).clip(CircleShape).background(colors.error))
        status.equals("working", ignoreCase = true) ->
            Box(Modifier.size(8.dp).clip(CircleShape).background(colors.success))
        status.equals("waiting", ignoreCase = true) ->
            Box(
                Modifier.size(8.dp)
                    .clip(CircleShape)
                    .border(1.5.dp, colors.onSurfaceVariantActions, CircleShape),
            )
        else ->
            Box(
                Modifier.size(8.dp).clip(CircleShape).background(colors.disabledOnSecondaryVariant),
            )
    }
}

@Composable
private fun memberStatusColor(status: String, hasAlert: Boolean): Color {
    val colors = MiuixTheme.colorScheme
    return when {
        hasAlert -> StatusWarning
        status.equals("working", ignoreCase = true) -> colors.success
        else -> colors.onSurfaceVariantActions
    }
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
    val accent = if (isWarning) StatusWarning else MiuixTheme.colorScheme.onSurfaceVariantSummary
    val container =
        if (isWarning) accent.copy(alpha = 0.12f) else MiuixTheme.colorScheme.surfaceContainer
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
