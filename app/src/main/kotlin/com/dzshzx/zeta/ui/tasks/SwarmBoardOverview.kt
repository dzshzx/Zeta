package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.conv.SwarmCrewMember
import com.dzshzx.zeta.core.conv.SwarmLineup
import com.dzshzx.zeta.core.conv.SwarmLineupGroup
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.SwarmAvatar
import com.dzshzx.zeta.ui.components.SwarmMemberName
import com.dzshzx.zeta.ui.components.SwarmMemberNow
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.CardRowHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import top.yukonga.miuix.kmp.basic.Card
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 「总览」页的列表项：告警条、协调者和整队目标，再是按计划分组的成员（已结束的收在最后）。分组和字都是中枢排好的。 */
internal fun LazyListScope.swarmOverviewItems(
    board: SwarmPage,
    endedExpanded: Boolean,
    onToggleEnded: () -> Unit,
    onOpenMember: (String) -> Unit,
    onOpenConversation: () -> Unit,
) {
    if (board.alerts.isNotEmpty()) {
        item(key = "swarm-alerts") {
            val items =
                remember(board.alerts) {
                    board.alerts.map { alert ->
                        BoardAlertItem(
                            text = alert.text.ifBlank { alert.detail.ifBlank { alert.member } },
                            severity = alert.severity,
                            targetId = alert.conversationId,
                        )
                    }
                }
            BoardAlertsList(items = items, onOpenTarget = onOpenMember)
        }
    }
    val lineup = board.lineup
    if (lineup.coordinator == null && lineup.groups.isEmpty()) {
        item(key = "swarm-empty") {
            PreferenceGroup {
                item {
                    if (board.loaded) EmptyRow(Strings.swarmMembersEmpty())
                    else LoadingRow(Strings.swarmLoading())
                }
            }
        }
        return
    }
    if (lineup.coordinator != null || lineup.goal.isNotEmpty()) {
        item(key = "swarm-coordinator") { SwarmCoordinatorCard(lineup, onOpenConversation) }
    }
    lineup.groups.forEachIndexed { index, group ->
        swarmGroupItems(
            key = "swarm-group:$index",
            group = group,
            expanded = !group.collapsed || endedExpanded,
            onToggle = onToggleEnded,
            onOpenMember = onOpenMember,
        )
    }
}

/** 协调者和整队目标。协调者就是主对话，点了回到对话。 */
@Composable
private fun SwarmCoordinatorCard(lineup: SwarmLineup, onOpenConversation: () -> Unit) {
    Card(
        Modifier.fillMaxWidth()
            .padding(horizontal = CardGroupHorizontalPadding)
            .padding(bottom = 4.dp),
    ) {
        lineup.coordinator?.let {
            SwarmMemberRow(it, second = lineup.assigned, onOpen = onOpenConversation)
        }
        if (lineup.goal.isNotEmpty()) {
            Text(
                text = lineup.goal,
                style = MiuixTheme.textStyles.body1,
                color = MiuixTheme.colorScheme.onBackground,
                modifier =
                    Modifier.padding(horizontal = CardRowHorizontalPadding)
                        .padding(
                            top = if (lineup.coordinator == null) 14.dp else 0.dp,
                            bottom = 14.dp,
                        ),
            )
        }
    }
}

private fun LazyListScope.swarmGroupItems(
    key: String,
    group: SwarmLineupGroup,
    expanded: Boolean,
    onToggle: () -> Unit,
    onOpenMember: (String) -> Unit,
) {
    cardListGroup(
        key = key,
        title = group.title.takeIf { it.isNotEmpty() && !group.collapsed },
    ) {
        if (group.collapsed) {
            item(key = "toggle") {
                FoldHeaderRow(
                    icon = ZetaIcons.SwarmTeam,
                    title = group.title,
                    expanded = expanded,
                    onClick = onToggle,
                )
            }
        }
        if (!expanded) return@cardListGroup
        items(group.members, key = { _, member -> member.name }) { index, member ->
            if (index > 0) {
                HorizontalDivider(
                    Modifier.padding(start = MemberTextStart, end = CardRowHorizontalPadding),
                )
            }
            SwarmMemberRow(
                member = member,
                second = member.task,
                onOpen = member.id.takeIf { it.isNotEmpty() }?.let { id -> { onOpenMember(id) } },
            )
        }
    }
}

private val MemberAvatar = 36.dp
private val MemberTextStart = CardRowHorizontalPadding + MemberAvatar + 12.dp

/** 一个成员：头像，名字和身份，下面一行 [second]（计划里给它的任务），工作中时再一行在做什么，出错时写出了什么错。 */
@Composable
private fun SwarmMemberRow(member: SwarmCrewMember, second: String, onOpen: (() -> Unit)?) {
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .then(
                    if (onOpen != null) Modifier.clickable(role = Role.Button, onClick = onOpen)
                    else Modifier.semantics(mergeDescendants = true) {},
                )
                .padding(horizontal = CardRowHorizontalPadding, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        SwarmAvatar(member, diameter = MemberAvatar)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            SwarmMemberName(member)
            if (second.isNotEmpty()) {
                Text(
                    text = second,
                    style = MiuixTheme.textStyles.body2,
                    color = MiuixTheme.colorScheme.onBackground,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            SwarmMemberNow(member)
        }
        if (onOpen != null) RowArrow()
    }
}
