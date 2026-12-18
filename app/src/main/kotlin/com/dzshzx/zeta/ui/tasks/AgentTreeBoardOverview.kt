package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.conv.AgentTreeNode
import com.dzshzx.zeta.core.conv.AgentTreePage
import com.dzshzx.zeta.core.conv.BoostPipeline
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.AgentEmptyActiveNote
import com.dzshzx.zeta.ui.components.AgentListRow
import com.dzshzx.zeta.ui.components.AgentSectionTitle
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.agentGroupedRowStatus
import com.dzshzx.zeta.ui.components.agentTimeText
import com.dzshzx.zeta.ui.components.agentUngroupedRowStatus
import com.dzshzx.zeta.ui.components.alertSeverityTone
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup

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
            genericTreeNodes(extraNodes, board.loaded, showFooter, onOpenNode)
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
    genericTreeNodes(board.nodes, board.loaded, showFooter = false, onOpenNode)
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
                        grouped = false,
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
                                grouped = false,
                                onOpenNode = onOpenNode,
                            )
                        }
                    }
                }
            }
        }
    }
}

private fun LazyListScope.genericTreeNodes(
    nodes: List<AgentTreeNode>,
    loaded: Boolean,
    showFooter: Boolean,
    onOpenNode: (String) -> Unit,
) {
    if (nodes.isEmpty()) {
        item(key = "tree-empty") {
            if (loaded) EmptyRow(Strings.agentTreeNodesEmpty())
            else LoadingRow(Strings.agentTreeLoading())
        }
        return
    }
    // 中枢已经按根子树标记分组。看板保留完整的先序列表，避免分页把父节点和子节点拆开。
    val (active, ended) = nodes.partition { it.branchActive }
    if (active.isNotEmpty() || loaded) {
        item(key = "tree-active") {
            Column(Modifier.padding(horizontal = 12.dp).padding(top = 12.dp)) {
                AgentSectionTitle(
                    active = true,
                    count =
                        active.count { it.ongoing }.coerceAtLeast(if (active.isEmpty()) 0 else 1),
                    waiting = active.count { it.ongoing && it.status == "waiting" },
                )
                if (active.isEmpty()) {
                    AgentEmptyActiveNote()
                }
            }
        }
    }
    fun emitRows(group: List<AgentTreeNode>) {
        items(group, key = { "node:" + it.id }) { node ->
            AgentTreeNodeRow(
                node = node,
                showStagePill = node.stageLabel.isNotBlank(),
                indentLevel = (node.depth - 1).coerceIn(0, 4),
                onOpenNode = onOpenNode,
                modifier = Modifier.padding(horizontal = 12.dp, vertical = 2.dp),
            )
        }
    }
    emitRows(active)
    if (ended.isNotEmpty()) {
        item(key = "tree-ended") {
            Column(Modifier.padding(horizontal = 12.dp).padding(top = 20.dp)) {
                AgentSectionTitle(active = false, count = ended.size)
            }
        }
        emitRows(ended)
    }
    if (showFooter) {
        item(key = "tree-footer") {
            FooterHint(Strings.agentTreeNodesFooter(), Modifier.padding(top = 12.dp))
        }
    }
}

private val AgentTreeNode.ongoing: Boolean
    get() = branchActive && !killed && (status == "running" || status == "waiting")

@Composable
private fun AgentTreeNodeRow(
    node: AgentTreeNode,
    showStagePill: Boolean,
    indentLevel: Int = 0,
    grouped: Boolean = true,
    onOpenNode: (String) -> Unit,
    modifier: Modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp),
) {
    val (tag, title, secondary) = resolveNodeTitleParts(node, showStagePill)
    val time = agentTimeText(node.startedAt, node.updatedAt, node.ongoing)
    val rawTone = alertSeverityTone(node.alertSeverity) ?: hubBoardTone(node.tone)
    val tone =
        if (
            node.alertSeverity.isBlank() &&
                ((node.killed && node.status != "failed") ||
                    (!node.branchActive && node.status == "running"))
        ) {
            StatusTone.Neutral
        } else {
            rawTone
        }
    val rawStatus = node.displayStatusText.ifBlank { node.statusText.ifBlank { node.status } }
    val status =
        if (grouped) {
            agentGroupedRowStatus(
                activeGroup = node.branchActive,
                statusCode = node.status,
                statusText = rawStatus,
                ongoing = node.ongoing,
                killed = node.killed,
                tone = tone,
                hasAlert = node.alertSeverity.isNotBlank(),
            )
        } else {
            agentUngroupedRowStatus(
                statusCode = node.status,
                statusText = rawStatus,
                ongoing = node.ongoing,
                killed = node.killed,
                tone = tone,
                hasAlert = node.alertSeverity.isNotBlank(),
            )
        }
    val preview = node.detailText.ifBlank { secondary }
    val meta =
        listOf(secondary.takeUnless { it == preview }.orEmpty(), node.metaLine)
            .filter { it.isNotBlank() }
            .joinToString(" · ")
    AgentListRow(
        id = node.id,
        title = title,
        preview = preview,
        trailing = time,
        modifier = modifier.padding(start = (indentLevel * 16).dp),
        status = status,
        statusTone = tone,
        meta = meta,
        tag = tag,
        onClick = if (node.id.isNotBlank()) ({ onOpenNode(node.id) }) else null,
    )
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
