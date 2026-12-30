package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.conv.CrewGroup
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.ZetaCard
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable
internal fun CrewRecords(group: CrewGroup, conversation: Conversation) {
    val pages = LocalCrewPages.current
    group.workflows.forEach { id ->
        val run = conversation.workflows.firstOrNull { it.id == id } ?: return@forEach
        CrewRecordRow(ZetaIcons.Workflow, run.title, run.record, run.running) {
            pages.openWorkflow(id)
        }
    }
    if (group.swarm)
        conversation.swarmCrew?.let { crew ->
            CrewRecordRow(ZetaIcons.SwarmTeam, crew.title, crew.record, crew.live, pages.openSwarm)
        }
}

@Composable
private fun CrewRecordRow(
    icon: ImageVector,
    title: String,
    record: String,
    ongoing: Boolean,
    onClick: () -> Unit,
) {
    ZetaCard(
        Modifier.fillMaxWidth()
            .padding(horizontal = LocalChatItemInsets.current.card, vertical = ZetaSpacing.Xs),
    ) {
        val colors = MiuixTheme.colorScheme
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .heightIn(min = FoldHeaderLevel.Card.minHeight)
                    .clickable(role = Role.Button, onClick = onClick)
                    .padding(
                        horizontal = FoldHeaderLevel.Card.inset,
                        vertical = ZetaSpacing.XsPlus,
                    ),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(icon, null, Modifier.size(17.dp), tint = colors.onBackground)
            Spacer(Modifier.width(ZetaSpacing.SmPlus))
            Column(Modifier.weight(1f)) {
                Text(
                    text = title,
                    style = MiuixTheme.textStyles.body2,
                    color = colors.onBackground,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (!ongoing) SmallNote(record, maxLines = 1)
            }
            if (ongoing) {
                Spacer(Modifier.width(ZetaSpacing.SmPlus))
                SmallNote(record, maxLines = 1)
            }
            RowArrow()
        }
    }
}
