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
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import top.yukonga.miuix.kmp.basic.Card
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

/** 还在进行时 [record] 只有「进行中」，写在行尾；结束后的结果长，写到标题下面，不和标题抢地方。 */
@Composable
private fun CrewRecordRow(
    icon: ImageVector,
    title: String,
    record: String,
    ongoing: Boolean,
    onClick: () -> Unit,
) {
    Card(
        Modifier.fillMaxWidth()
            .padding(horizontal = LocalChatItemInsets.current.card, vertical = 4.dp),
    ) {
        val colors = MiuixTheme.colorScheme
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .heightIn(min = FoldHeaderLevel.Card.minHeight)
                    .clickable(role = Role.Button, onClick = onClick)
                    .padding(horizontal = FoldHeaderLevel.Card.inset, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(icon, null, Modifier.size(17.dp), tint = colors.onBackground)
            Spacer(Modifier.width(10.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    text = title,
                    style = MiuixTheme.textStyles.body2,
                    color = colors.onBackground,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (!ongoing) RecordText(record)
            }
            if (ongoing) {
                Spacer(Modifier.width(10.dp))
                RecordText(record)
            }
            RowArrow()
        }
    }
}

@Composable
private fun RecordText(text: String) {
    Text(
        text = text,
        style = MiuixTheme.textStyles.footnote1,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
    )
}
