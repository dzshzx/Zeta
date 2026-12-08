package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.conv.AgentTreeNode
import com.dzshzx.zeta.core.conv.AgentTreePage
import com.dzshzx.zeta.core.conv.BoostPipeline
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.TextTag
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 「总览与阶段」页签内容：告警条、`/boost` 按协调者与轮次分组的阶段卡片，或普通多层执行树缩进列表。 */
internal fun LazyListScope.agentTreeOverviewItems(
    board: AgentTreePage,
    onOpenNode: (String) -> Unit,
) {
    if (board.alerts.isNotEmpty()) {
        item(key = "tree-alerts") {
            val items =
                remember(board.alerts) {
                    board.alerts.map { alert ->
                        BoardAlertItem(
                            text =
                                alert.text.ifBlank {
                                    alert.detail.ifBlank { alert.label.ifBlank { alert.nodeId } }
                                },
                            severity = alert.severity,
                            targetId = alert.nodeId,
                        )
                    }
                }
            BoardAlertsList(items = items, onOpenTarget = onOpenNode)
        }
    }
    if (board.mode == "boost" && board.pipelines.isNotEmpty()) {
        boostPipelinesItems(board.pipelines, onOpenNode)
        return
    }
    item(key = "tree-nodes") {
        GenericTreeNodesGroup(board = board, onOpenNode = onOpenNode)
    }
}

private fun LazyListScope.boostPipelinesItems(
    pipelines: List<BoostPipeline>,
    onOpenNode: (String) -> Unit,
) {
    pipelines.forEachIndexed { pIdx, pipeline ->
        val isLastPipeline = pIdx == pipelines.lastIndex
        val coordTitle =
            if (pipelines.size == 1) {
                Strings.agentTreeCoordinatorSection()
            } else {
                listOf(Strings.agentTreeCoordinatorSection(), pipeline.title)
                    .filter { it.isNotBlank() }
                    .joinToString(" · ")
            }
        item(key = "coord:$pIdx:${pipeline.coordinator.id}") {
            val footer =
                if (isLastPipeline && pipeline.rounds.isEmpty()) Strings.agentTreeNodesFooter()
                else null
            PreferenceGroup(title = coordTitle, footer = footer) {
                item(key = "coord-row") {
                    AgentTreeNodeRow(
                        node = pipeline.coordinator,
                        showStagePill = false,
                        onOpen = nodeClickAction(pipeline.coordinator.id, onOpenNode),
                    )
                }
            }
        }
        pipeline.rounds.forEachIndexed { rIdx, round ->
            val isLastGroup = isLastPipeline && rIdx == pipeline.rounds.lastIndex
            val roundTitle = round.label.ifBlank { Strings.agentTreeRoundLabel(round.index) }
            item(key = "round:$pIdx:${round.index}") {
                PreferenceGroup(
                    title = roundTitle,
                    footer = if (isLastGroup) Strings.agentTreeNodesFooter() else null,
                ) {
                    round.stages.forEach { stage ->
                        item(key = "stage:${stage.id}") {
                            AgentTreeNodeRow(
                                node = stage,
                                showStagePill = true,
                                onOpen = nodeClickAction(stage.id, onOpenNode),
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun GenericTreeNodesGroup(
    board: AgentTreePage,
    onOpenNode: (String) -> Unit,
) {
    val hasAny = board.nodes.isNotEmpty()
    val footer = if (hasAny) Strings.agentTreeNodesFooter() else null
    PreferenceGroup(title = Strings.agentTreeTreeSection(), footer = footer) {
        if (!hasAny) {
            item(key = "empty") {
                if (board.loaded) EmptyRow(Strings.agentTreeNodesEmpty())
                else LoadingRow(Strings.agentTreeLoading())
            }
            return@PreferenceGroup
        }
        board.nodes.forEach { node ->
            item(key = "node:${node.id}") {
                AgentTreeNodeRow(
                    node = node,
                    showStagePill = node.stageLabel.isNotBlank(),
                    indentLevel = (node.depth - 1).coerceIn(0, 4),
                    onOpen = nodeClickAction(node.id, onOpenNode),
                )
            }
        }
    }
}

private fun nodeClickAction(nodeId: String, onOpenNode: (String) -> Unit): (() -> Unit)? =
    nodeId.takeIf { it.isNotBlank() }?.let { id -> { onOpenNode(id) } }

private fun nodeDetailText(node: AgentTreeNode, isRunning: Boolean): String =
    when {
        isRunning && node.activity.isNotBlank() -> node.activity
        node.summary.isNotBlank() -> node.summary
        !node.failure?.text.isNullOrBlank() -> node.failure?.text.orEmpty()
        node.activity.isNotBlank() -> node.activity
        else -> ""
    }

/** 执行树单个节点行：状态圆点 + 可选阶段标签胶囊 + 角色名；第二行动作或摘要；第三行模型·步数·耗时；行尾状态词与箭头。 */
@Composable
private fun AgentTreeNodeRow(
    node: AgentTreeNode,
    showStagePill: Boolean,
    indentLevel: Int = 0,
    onOpen: (() -> Unit)?,
) {
    val colors = MiuixTheme.colorScheme
    val isRunning = node.status.equals("running", ignoreCase = true)
    val detailText = nodeDetailText(node, isRunning)
    val metaLine = agentNodeMetaLine(node)
    val indentModifier =
        if (indentLevel > 0) Modifier.padding(start = (indentLevel * 16).dp) else Modifier
    BasicComponent(
        endActions = {
            NodeStatusValue(node)
            if (onOpen != null) RowArrow()
        },
        onClick = onOpen,
    ) {
        Column(modifier = indentModifier, verticalArrangement = Arrangement.spacedBy(3.dp)) {
            NodeTitleRow(node = node, showStagePill = showStagePill)
            NodeRowBody(
                detailText = detailText,
                detailColor =
                    if (isRunning) colors.onBackground else colors.onSurfaceVariantSummary,
                metaLine = metaLine,
                metaColor = colors.onSurfaceVariantSummary,
            )
        }
    }
}

@Composable
private fun NodeRowBody(
    detailText: String,
    detailColor: androidx.compose.ui.graphics.Color,
    metaLine: String,
    metaColor: androidx.compose.ui.graphics.Color,
) {
    if (detailText.isNotBlank()) {
        Text(
            text = detailText,
            style = MiuixTheme.textStyles.body2,
            color = detailColor,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
    }
    if (metaLine.isNotBlank()) {
        Text(
            text = metaLine,
            style = MiuixTheme.textStyles.footnote1,
            color = metaColor,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun NodeTitleRow(node: AgentTreeNode, showStagePill: Boolean) {
    val colors = MiuixTheme.colorScheme
    val dotTone = alertSeverityTone(node.alertSeverity) ?: agentNodeDotTone(node.status)
    Row(verticalAlignment = Alignment.CenterVertically) {
        StatusDot(dotTone)
        Spacer(Modifier.width(8.dp))
        if (showStagePill && node.stageLabel.isNotBlank()) {
            TextTag(node.stageLabel)
            Spacer(Modifier.width(6.dp))
        }
        Text(
            text = agentNodeTitle(node),
            style = MiuixTheme.textStyles.body1,
            color = colors.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false),
        )
    }
}

@Composable
private fun RowScope.NodeStatusValue(node: AgentTreeNode) {
    val tone = alertSeverityTone(node.alertSeverity) ?: agentNodeTextTone(node.status)
    PreferenceValue(agentNodeStatusWord(node), color = statusTextColor(tone))
}
