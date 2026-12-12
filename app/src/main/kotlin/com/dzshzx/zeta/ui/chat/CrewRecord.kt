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
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.conv.WorkflowRun
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import top.yukonga.miuix.kmp.basic.Card
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 这组步骤启动的各次工作流，先启动的在前。 */
@Composable
internal fun launchedWorkflows(item: WorkItem, conversation: Conversation): List<WorkflowRun> {
    val runs by
        remember(item, conversation) {
            derivedStateOf {
                conversation.workflows
                    .filter { run ->
                        run.toolUseId.isNotEmpty() && item.steps.any { it.id == run.toolUseId }
                    }
                    .reversed()
            }
        }
    return runs
}

/**
 * 启动工作流、建起协同队伍的那组步骤后面各留一行记录：标题，进行中或最后的结果，点了进整页。进展只在输入框上方（[CrewDock]）更新。
 * 协同队伍只有一个，后来再派成员时不重复画，记录跟着第一次建队的那组步骤。
 */
@Composable
internal fun CrewRecords(item: WorkItem, runs: List<WorkflowRun>, conversation: Conversation) {
    val pages = LocalCrewPages.current
    runs.forEach { run ->
        CrewRecordRow(ZetaIcons.Workflow, run.title, run.record, run.running) {
            pages.openWorkflow(run.id)
        }
    }
    if (!item.launchesSwarm()) return
    val crew = conversation.swarmCrew ?: return
    val first by
        remember(item.id, conversation) {
            derivedStateOf { firstSwarmLaunch(conversation.items) == item.id }
        }
    if (first)
        CrewRecordRow(ZetaIcons.SwarmTeam, crew.title, crew.record, crew.live, pages.openSwarm)
}

private fun WorkItem.launchesSwarm(): Boolean = steps.any { it is ToolStep && it.swarm }

/** 最先建起协同队伍的那组步骤的 id。 */
internal fun firstSwarmLaunch(items: List<ChatItem>): String? =
    items.firstOrNull { it is WorkItem && it.launchesSwarm() }?.id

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
