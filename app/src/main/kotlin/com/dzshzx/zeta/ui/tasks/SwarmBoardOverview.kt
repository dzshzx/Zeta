package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.conv.SwarmCrewMember
import com.dzshzx.zeta.core.conv.SwarmLineup
import com.dzshzx.zeta.core.conv.SwarmLineupGroup
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.SwarmAvatar
import com.dzshzx.zeta.ui.components.SwarmMemberName
import com.dzshzx.zeta.ui.components.SwarmMemberNow
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.CardRowHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.HorizontalDivider
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.ZetaCard
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal fun LazyListScope.swarmOverviewItems(
    board: SwarmPage,
    endedExpanded: Boolean,
    suppressLoading: Boolean = false,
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
        if (!board.loaded && suppressLoading) return
        item(key = "swarm-empty") {
            PreferenceGroup {
                item {
                    if (board.loaded) EmptyRow(Strings.swarmMembersEmpty())
                    else LoadingRow(CoreStrings.swarmLoading())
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

@Composable
private fun SwarmCoordinatorCard(lineup: SwarmLineup, onOpenConversation: () -> Unit) {
    ZetaCard(
        Modifier.fillMaxWidth()
            .padding(horizontal = CardGroupHorizontalPadding)
            .padding(bottom = ZetaSpacing.Xs),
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
                            bottom = ZetaSpacing.MdPlus,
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
        items(
            group.members,
            key = { _, member -> member.name },
            contentType = { _, _ -> "swarm_member" },
        ) { index, member ->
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

@Composable
private fun SwarmMemberRow(member: SwarmCrewMember, second: String, onOpen: (() -> Unit)?) {
    BoardMemberRow(
        onOpen,
        leading = {
            SwarmAvatar(member, diameter = MemberAvatar)
        },
    ) {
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
}
