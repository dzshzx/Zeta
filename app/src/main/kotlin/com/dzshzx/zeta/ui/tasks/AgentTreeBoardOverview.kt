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
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.alertSeverityTone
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
    unpipelined: Pair<List<AgentTreeNode>, Boolean>,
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
    if (board.pipelines.isNotEmpty()) {
        val (extraNodes, extraFirst) = unpipelined
        fun emitExtra(showFooter: Boolean) {
            if (extraNodes.isEmpty()) return
            item(key = "tree-extra-nodes") {
                GenericTreeNodesGroup(
                    nodes = extraNodes,
                    loaded = board.loaded,
                    showFooter = showFooter,
                    onOpenNode = onOpenNode,
                )
            }
        }
        if (extraFirst) emitExtra(showFooter = false)
        boostPipelinesItems(
            pipelines = board.pipelines,
            showFooter = extraNodes.isEmpty() || extraFirst,
            onOpenNode = onOpenNode,
        )
        if (!extraFirst) emitExtra(showFooter = true)
        return
    }
    item(key = "tree-nodes") {
        GenericTreeNodesGroup(
            nodes = board.nodes,
            loaded = board.loaded,
            showFooter = true,
            onOpenNode = onOpenNode,
        )
    }
}

internal fun partitionUnpipelinedNodes(board: AgentTreePage): Pair<List<AgentTreeNode>, Boolean> {
    if (board.pipelines.isEmpty()) return emptyList<AgentTreeNode>() to false
    val covered = buildSet {
        board.pipelines.forEach { pl ->
            pl.coordinator.id.trim().takeIf { it.isNotEmpty() }?.let(::add)
            pl.rounds.forEach { r ->
                r.stages.forEach { st -> st.id.trim().takeIf { it.isNotEmpty() }?.let(::add) }
            }
        }
    }
    val extra = board.nodes.filter { it.id.trim() !in covered }
    val firstUnpipelined = board.nodes.firstOrNull()?.id?.trim()?.let { it !in covered } ?: false
    return extra to firstUnpipelined
}

private fun LazyListScope.boostPipelinesItems(
    pipelines: List<BoostPipeline>,
    showFooter: Boolean,
    onOpenNode: (String) -> Unit,
) {
    pipelines.forEachIndexed { pIdx, pipeline ->
        val isLastPipeline = showFooter && pIdx == pipelines.lastIndex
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
                        onOpenNode = onOpenNode,
                    )
                }
            }
        }
        val stageBaseDepth = pipeline.coordinator.depth + 1
        pipeline.rounds.forEachIndexed { rIdx, round ->
            val isLastGroup = isLastPipeline && rIdx == pipeline.rounds.lastIndex
            item(key = "round:$pIdx:${round.index}") {
                PreferenceGroup(
                    title = round.label,
                    footer = if (isLastGroup) Strings.agentTreeNodesFooter() else null,
                ) {
                    round.stages.forEach { stage ->
                        val extraDepth = (stage.depth - stageBaseDepth).coerceAtLeast(0)
                        item(key = "stage:${stage.id}") {
                            AgentTreeNodeRow(
                                node = stage,
                                showStagePill = extraDepth == 0,
                                indentLevel = extraDepth.coerceAtMost(4),
                                onOpenNode = onOpenNode,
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
    nodes: List<AgentTreeNode>,
    loaded: Boolean,
    showFooter: Boolean,
    onOpenNode: (String) -> Unit,
) {
    val hasAny = nodes.isNotEmpty()
    val footer = if (showFooter && hasAny) Strings.agentTreeNodesFooter() else null
    PreferenceGroup(title = Strings.agentTreeTreeSection(), footer = footer) {
        if (!hasAny) {
            item(key = "empty") {
                if (loaded) EmptyRow(Strings.agentTreeNodesEmpty())
                else LoadingRow(Strings.agentTreeLoading())
            }
            return@PreferenceGroup
        }
        nodes.forEach { node ->
            item(key = "node:${node.id}") {
                AgentTreeNodeRow(
                    node = node,
                    showStagePill = node.stageLabel.isNotBlank(),
                    indentLevel = (node.depth - 1).coerceIn(0, 4),
                    onOpenNode = onOpenNode,
                )
            }
        }
    }
}

/** 执行树单个节点行：状态圆点 + 可选阶段标签胶囊 + 角色名；第二行动作或摘要；第三行模型·步数·耗时；行尾状态词与箭头。 */
@Composable
private fun AgentTreeNodeRow(
    node: AgentTreeNode,
    showStagePill: Boolean,
    indentLevel: Int = 0,
    onOpenNode: (String) -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val isRunning = node.status.equals("running", ignoreCase = true)
    val indentModifier =
        if (indentLevel > 0) Modifier.padding(start = (indentLevel * 16).dp) else Modifier
    val onOpen =
        remember(node.id, onOpenNode) {
            node.id.takeIf { it.isNotBlank() }?.let { id -> { onOpenNode(id) } }
        }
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
                detailText = node.detailText,
                detailColor =
                    if (isRunning) colors.onBackground else colors.onSurfaceVariantSummary,
                metaLine = node.metaLine,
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

private fun resolveNodeDot(node: AgentTreeNode): Pair<StatusTone, Boolean> {
    val dotTone =
        hubBoardTone(node.tone)
            ?: alertSeverityTone(node.alertSeverity)
            ?: agentNodeDotTone(node.status)
    val dotHollow =
        node.toneHollow ||
            (node.tone.isEmpty() &&
                node.status.equals("waiting", ignoreCase = true) &&
                alertSeverityTone(node.alertSeverity) == null)
    return dotTone to dotHollow
}

private fun resolveNodeTitleParts(
    node: AgentTreeNode,
    showStagePill: Boolean,
): Triple<String, String, String> {
    val pillText = if (showStagePill) node.stageTag.ifBlank { node.stageLabel } else ""
    val titleText =
        if (showStagePill) {
            node.primaryTitle.ifBlank { node.displayTitle.ifBlank { node.id } }
        } else {
            node.displayTitle.ifBlank { node.primaryTitle.ifBlank { node.id } }
        }
    val rawSecondary =
        if (showStagePill) node.secondaryTitle
        else node.secondaryTitle.ifBlank { node.label.takeIf { node.role.isNotBlank() }.orEmpty() }
    val secondaryText = rawSecondary.takeIf { it.isNotBlank() && it != titleText }.orEmpty()
    return Triple(pillText.takeIf { it != titleText }.orEmpty(), titleText, secondaryText)
}

@Composable
private fun NodeTitleRow(node: AgentTreeNode, showStagePill: Boolean) {
    val colors = MiuixTheme.colorScheme
    val (dotTone, dotHollow) = resolveNodeDot(node)
    val (pillText, titleText, secondaryText) = resolveNodeTitleParts(node, showStagePill)
    Row(verticalAlignment = Alignment.CenterVertically) {
        StatusDot(dotTone, hollow = dotHollow)
        Spacer(Modifier.width(8.dp))
        if (pillText.isNotBlank()) {
            TextTag(pillText)
            Spacer(Modifier.width(6.dp))
        }
        Text(
            text = titleText,
            style = MiuixTheme.textStyles.body1,
            color = if (node.terminated) colors.onSurfaceVariantSummary else colors.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false),
        )
        if (secondaryText.isNotBlank()) {
            Spacer(Modifier.width(6.dp))
            Text(
                text = secondaryText,
                style = MiuixTheme.textStyles.body2,
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun RowScope.NodeStatusValue(node: AgentTreeNode) {
    val hubTone =
        hubBoardTone(node.tone)?.let { if (it == StatusTone.Disabled) StatusTone.Neutral else it }
    val tone = hubTone ?: alertSeverityTone(node.alertSeverity) ?: agentNodeTextTone(node.status)
    PreferenceValue(
        node.displayStatusText.ifBlank { node.statusText.ifBlank { node.status } },
        color = statusTextColor(tone),
    )
}
