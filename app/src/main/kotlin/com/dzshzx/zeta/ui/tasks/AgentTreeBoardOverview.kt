package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.core.conv.AgentTreeNode
import com.dzshzx.zeta.core.conv.AgentTreePage
import com.dzshzx.zeta.core.conv.AgentTreeWorktree
import com.dzshzx.zeta.core.conv.BoostPipeline
import com.dzshzx.zeta.core.conv.worktreeBaseName
import com.dzshzx.zeta.core.delegatedWorktreeTarget
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.AgentEmptyActiveNote
import com.dzshzx.zeta.ui.components.AgentListRow
import com.dzshzx.zeta.ui.components.AgentSectionTitle
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.agentTimeText
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal fun LazyListScope.agentTreeOverviewItems(
    board: AgentTreePage,
    unpipelined: Pair<List<AgentTreeNode>, Boolean>,
    suppressLoading: Boolean = false,
    prompts: List<UserPrompt> = emptyList(),
    onReplyPrompt: ((PermissionRequest, PermissionReply) -> Unit)? = null,
    onOpenApprovalInChat: (() -> Unit)? = null,
    onOpenNode: (String) -> Unit,
) {
    val relevantPrompts = boardRelevantPrompts(prompts, board)
    if (relevantPrompts.isNotEmpty()) {
        item(key = "tree-inline-approvals") {
            AgentTreeApprovalsCard(
                board = board,
                prompts = relevantPrompts,
                onReplyPrompt = onReplyPrompt,
                onOpenApprovalInChat = onOpenApprovalInChat,
            )
        }
    }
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
            genericTreeNodes(extraNodes, board.loaded, showFooter, suppressLoading, onOpenNode)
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
    genericTreeNodes(board.nodes, board.loaded, showFooter = false, suppressLoading, onOpenNode)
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
            listOfNotNull(
                    Strings.agentTreeCoordinatorSection(),
                    pipeline.title.takeIf { pipelines.size > 1 && it.isNotBlank() },
                    pipeline.tokensText.takeIf { it.isNotBlank() },
                )
                .joinToString(" · ")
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
            val roundTitle =
                listOfNotNull(
                        round.label.takeIf { it.isNotBlank() },
                        round.tokensText.takeIf { it.isNotBlank() },
                    )
                    .joinToString(" · ")
            item(key = "round:$pIdx:${round.index}") {
                PreferenceGroup(
                    title = roundTitle,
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
    suppressLoading: Boolean,
    onOpenNode: (String) -> Unit,
) {
    if (nodes.isEmpty()) {
        if (!loaded && suppressLoading) return
        item(key = "tree-empty") {
            if (loaded) EmptyRow(Strings.agentTreeNodesEmpty())
            else LoadingRow(CoreStrings.agentTreeLoading())
        }
        return
    }
    // 中枢已经按根子树标记分组。看板保留完整的先序列表，避免分页把父节点和子节点拆开。
    val (active, ended) = nodes.partition { it.branchActive }
    if (active.isNotEmpty() || loaded) {
        item(key = "tree-active") {
            Column(Modifier.padding(horizontal = ZetaSpacing.Md).padding(top = ZetaSpacing.Md)) {
                AgentSectionTitle(
                    active = true,
                    count =
                        active.count { it.ongoing }.coerceAtLeast(if (active.isEmpty()) 0 else 1),
                    waiting = active.count { it.waiting },
                )
                if (active.isEmpty()) {
                    AgentEmptyActiveNote()
                }
            }
        }
    }
    fun emitRows(group: List<AgentTreeNode>) {
        items(
            group,
            key = { "node:" + it.id },
            contentType = { "agent_tree_node" },
        ) { node ->
            AgentTreeNodeRow(
                node = node,
                showStagePill = node.stageLabel.isNotBlank(),
                indentLevel = (node.depth - 1).coerceIn(0, 4),
                onOpenNode = onOpenNode,
                modifier =
                    Modifier.padding(horizontal = ZetaSpacing.Md, vertical = ZetaSpacing.Xxs),
            )
        }
    }
    emitRows(active)
    if (ended.isNotEmpty()) {
        item(key = "tree-ended") {
            Column(Modifier.padding(horizontal = ZetaSpacing.Md).padding(top = ZetaSpacing.Xl)) {
                AgentSectionTitle(active = false, count = ended.size)
            }
        }
        emitRows(ended)
    }
    if (showFooter) {
        item(key = "tree-footer") {
            FooterHint(Strings.agentTreeNodesFooter(), Modifier.padding(top = ZetaSpacing.Md))
        }
    }
}

/** 优先复用中枢预格式化的 worktree 摘要；缺失时按节点 worktree 字段就地拼出单行摘要。 */
internal fun formatAgentTreeWorktreeLabel(
    worktree: AgentTreeWorktree?,
    preformatted: String = "",
): String {
    val ready = preformatted.trim()
    if (ready.isNotEmpty()) return ready
    if (worktree == null) return ""
    val parts = mutableListOf<String>()
    val head = worktree.branch.trim().ifEmpty { worktreeBaseName(worktree.path) }
    if (head.isNotEmpty()) parts += head
    if (worktree.status == AgentTreeWorktree.STATUS_CLEANED) {
        parts += CoreStrings.agentTreeWorktreeCleaned()
    } else {
        when {
            worktree.changedFiles > 0 ->
                parts += CoreStrings.agentTreeWorktreeChangedFiles(worktree.changedFiles)
            worktree.dirty -> parts += CoreStrings.agentTreeWorktreeDirty()
        }
        if (worktree.aheadCommits > 0) {
            parts += CoreStrings.agentTreeWorktreeAheadCommits(worktree.aheadCommits)
        }
        if (worktree.status == AgentTreeWorktree.STATUS_PRESERVED) {
            parts += CoreStrings.agentTreeWorktreePreserved()
        }
    }
    return parts.joinToString(" · ")
}

@Composable
private fun AgentTreeNodeRow(
    node: AgentTreeNode,
    showStagePill: Boolean,
    indentLevel: Int = 0,
    grouped: Boolean = true,
    onOpenNode: (String) -> Unit,
    modifier: Modifier = Modifier.padding(horizontal = ZetaSpacing.Sm, vertical = ZetaSpacing.Xxs),
) {
    val (tag, title, secondary) = resolveNodeTitleParts(node, showStagePill)
    val time = agentTimeText(node.startedAt, node.updatedAt, node.ongoing)
    val preview = node.detailText.ifBlank { secondary }
    val worktreeText = formatAgentTreeWorktreeLabel(node.worktree, node.worktreeLabel)
    val meta =
        listOf(
                worktreeText,
                secondary.takeUnless { it == preview }.orEmpty(),
                node.metaLine,
            )
            .filter { it.isNotBlank() }
            .joinToString(" · ")
    AgentListRow(
        id = node.id,
        title = title,
        preview = preview,
        trailing = time,
        modifier = modifier.padding(start = (indentLevel * 16).dp),
        status = if (grouped) node.groupStatusText else node.displayStatusText,
        statusTone = hubBoardTone(node.tone),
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

internal fun boardRelevantPrompts(
    all: List<UserPrompt>,
    board: AgentTreePage,
): List<UserPrompt> {
    if (all.isEmpty()) return emptyList()
    if (board.mode == "boost") return all
    val nodeIds = buildSet {
        for (n in board.nodes) {
            if (n.id.isNotBlank()) add(n.id)
            if (n.sessionId.isNotBlank()) add(n.sessionId)
        }
    }
    if (nodeIds.isEmpty()) return emptyList()
    return all.filter { prompt ->
        (prompt.agentId.isNotEmpty() && prompt.agentId in nodeIds) ||
            (prompt.delegatedSession.isNotEmpty() && prompt.delegatedSession in nodeIds)
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AgentTreeApprovalsCard(
    board: AgentTreePage,
    prompts: List<UserPrompt>,
    onReplyPrompt: ((PermissionRequest, PermissionReply) -> Unit)?,
    onOpenApprovalInChat: (() -> Unit)?,
) {
    val nodeTitles =
        remember(board.nodes) {
            buildMap {
                for (n in board.nodes) {
                    val label = n.displayTitle.ifBlank { n.primaryTitle.ifBlank { n.id } }
                    if (n.id.isNotBlank()) put(n.id, label)
                    if (n.sessionId.isNotBlank()) putIfAbsent(n.sessionId, label)
                }
            }
        }
    PreferenceGroup(title = Strings.agentTreeApprovalsGroup(prompts.size)) {
        prompts.forEach { prompt ->
            item(key = "approval:${prompt.requestId}") {
                val perm = prompt as? PermissionRequest
                val agent =
                    nodeTitles[prompt.agentId]
                        ?: nodeTitles[prompt.delegatedSession]
                        ?: perm?.agentLabelSaid().orEmpty()
                val rawTitle =
                    perm?.look?.title?.takeIf { it.isNotBlank() }
                        ?: perm?.toolName?.takeIf { it.isNotBlank() }
                        ?: prompt.noticeSaid()
                val title =
                    if (
                        agent.isNotBlank() && rawTitle.isNotBlank() && !rawTitle.startsWith(agent)
                    ) {
                        "$agent · $rawTitle"
                    } else {
                        rawTitle.ifBlank { agent }
                    }
                val summary = prompt.noticeSaid().takeIf { it.isNotBlank() && it != title }
                val inlinePerm =
                    perm != null &&
                        onReplyPrompt != null &&
                        !perm.isPlan &&
                        perm.questions.isEmpty() &&
                        !perm.asksInput
                Column(Modifier.fillMaxWidth().padding(CardRowPadding)) {
                    Text(
                        text = title,
                        style = MiuixTheme.textStyles.body1,
                        fontWeight = ZetaFontWeight.ItemTitle,
                        color = MiuixTheme.colorScheme.onBackground,
                    )
                    if (prompt.isDelegated) {
                        val scopeBadge =
                            if (prompt.isDelegatedWrite) Strings.promptDelegatedWriteBadge()
                            else Strings.promptDelegatedReadOnlyBadge()
                        val worktreeTarget =
                            delegatedWorktreeTarget(
                                branch = prompt.delegatedWorktreeBranch,
                                path = prompt.delegatedWorktreePath,
                            )
                        val scopeText =
                            listOfNotNull(
                                    scopeBadge,
                                    worktreeTarget
                                        .takeIf { it.isNotEmpty() }
                                        ?.let { Strings.promptDelegatedWorktree(it) },
                                )
                                .joinToString(" · ")
                        Spacer(Modifier.height(ZetaSpacing.Xs))
                        Text(
                            text = scopeText,
                            style = MiuixTheme.textStyles.footnote1,
                            fontWeight = ZetaFontWeight.Label,
                            color =
                                if (prompt.isDelegatedWrite) {
                                    statusTextColor(StatusTone.Warning)
                                } else {
                                    MiuixTheme.colorScheme.onSurfaceVariantSummary
                                },
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    if (summary != null) {
                        Spacer(Modifier.height(ZetaSpacing.Xs))
                        Text(
                            text = summary,
                            style = MiuixTheme.textStyles.body2,
                            color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                        )
                    }
                    Spacer(Modifier.height(ZetaSpacing.SmPlus))
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
                        verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
                    ) {
                        if (inlinePerm) {
                            if (perm.options.isNotEmpty()) {
                                val filtered =
                                    perm.options.filterNot {
                                        perm.delegatedTaskId.isNotEmpty() &&
                                            it.isAllow &&
                                            it.isAlways
                                    }
                                val (rejects, allows) = filtered.partition { it.isReject }
                                val picked =
                                    if (rejects.isNotEmpty()) {
                                        val a = allows.take(2)
                                        a + rejects.take((3 - a.size).coerceAtLeast(1))
                                    } else {
                                        allows.take(3)
                                    }
                                if (picked.isEmpty()) {
                                    if (onOpenApprovalInChat != null) {
                                        ActionPill(
                                            text = Strings.agentTreeOpenApproval(),
                                            onClick = onOpenApprovalInChat,
                                        )
                                    }
                                } else {
                                    picked.forEachIndexed { idx, opt ->
                                        val optId = opt.optionId.trim()
                                        ActionPill(
                                            text = opt.name.ifBlank { optId },
                                            primary = idx == 0 && !opt.isReject,
                                            onClick = {
                                                val reply =
                                                    when {
                                                        opt.isReject ->
                                                            PermissionReply.Deny(
                                                                null,
                                                                optId.ifEmpty { null },
                                                            )
                                                        optId.isNotEmpty() ->
                                                            PermissionReply.SelectOption(optId)
                                                        opt.isAlways -> PermissionReply.AllowAlways
                                                        else -> PermissionReply.Allow
                                                    }
                                                onReplyPrompt(perm, reply)
                                            },
                                        )
                                    }
                                }
                            } else {
                                ActionPill(
                                    text = Strings.composerAllow(),
                                    primary = true,
                                    onClick = { onReplyPrompt(perm, PermissionReply.Allow) },
                                )
                                ActionPill(
                                    text = Strings.composerDeny(),
                                    onClick = { onReplyPrompt(perm, PermissionReply.Deny(null)) },
                                )
                            }
                        } else if (onOpenApprovalInChat != null) {
                            ActionPill(
                                text = Strings.agentTreeOpenApproval(),
                                onClick = onOpenApprovalInChat,
                            )
                        }
                    }
                }
            }
        }
    }
}
