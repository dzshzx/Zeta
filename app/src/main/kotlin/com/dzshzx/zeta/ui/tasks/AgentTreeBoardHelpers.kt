package com.dzshzx.zeta.ui.tasks

import com.dzshzx.zeta.core.conv.AgentTreeMessage
import com.dzshzx.zeta.core.conv.AgentTreeNode
import com.dzshzx.zeta.core.conv.AgentTreePage
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.core.singleLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone

/** 多代理执行树看板的页签。 */
enum class AgentTreeTab {
    Overview,
    Messages,
}

/** 根据模式与 `/boost` 委托类型返回本地化默认标题。 */
internal fun defaultAgentTreeTitle(mode: String, boostKind: String): String =
    when {
        mode == "boost" && boostKind == "investigate" -> Strings.tasksBoostInvestigateTitle()
        mode == "boost" -> Strings.tasksBoostCodingTitle()
        else -> Strings.tasksAgentTreeTitle()
    }

/** 节点状态的圆点语义色（无告警时）：运行中蓝、已完成绿、出错红、等待中中性、已停止/已终止停用。 */
internal fun agentNodeDotTone(status: String): StatusTone =
    when (status.trim().lowercase()) {
        "running" -> StatusTone.Running
        "completed" -> StatusTone.Success
        "failed" -> StatusTone.Error
        "waiting" -> StatusTone.Neutral
        else -> StatusTone.Disabled
    }

/** 节点状态词的文字语义色（无告警时）：运行中蓝、已完成绿、出错红，其余中性（避免停用灰字读不清）。 */
internal fun agentNodeTextTone(status: String): StatusTone =
    when (status.trim().lowercase()) {
        "running" -> StatusTone.Running
        "completed" -> StatusTone.Success
        "failed" -> StatusTone.Error
        else -> StatusTone.Neutral
    }

/** 执行树节点展示的状态词：优先消费中枢算好的 `displayStatusText`，缺省按本地状态表回退。 */
internal fun agentNodeStatusWord(node: AgentTreeNode): String =
    node.displayStatusText.ifBlank {
        node.statusText.ifBlank { agentTreeStatusFallback(node.status) }
    }

internal fun agentTreeStatusFallback(status: String): String =
    when (status.trim().lowercase()) {
        "running" -> Strings.agentTreeStatusRunning()
        "waiting" -> Strings.agentTreeStatusWaiting()
        "completed" -> Strings.agentTreeStatusCompleted()
        "failed" -> Strings.agentTreeStatusFailed()
        "stopped" -> Strings.agentTreeStatusStopped()
        "killed" -> Strings.agentTreeStatusKilled()
        else -> status
    }

/** 执行树节点展示的主名称：优先角色，其次标签、类型名、节点 ID。 */
internal fun agentNodeTitle(node: AgentTreeNode): String =
    node.role.ifBlank { node.label.ifBlank { node.typeName.ifBlank { node.id } } }.singleLine()

/** 节点行底部的元信息：「模型 · N 步 · 耗时」。 */
internal fun agentNodeMetaLine(node: AgentTreeNode): String = buildList {
    val model = node.modelName.ifBlank { node.model }
    if (model.isNotBlank()) add(model)
    if (node.steps > 0) add(Strings.agentTreeNodeSteps(node.steps))
    if (node.durationMs > 0L) add(formatElapsed(node.durationMs))
    if (isEmpty() && node.toolUses > 0) add(Strings.agentTreeNodeTools(node.toolUses))
}
    .joinToString(" · ")

/** 节点筛选芯片的候选列表 `(nodeId, label)`；同角色重名节点附加序号消歧。 */
internal fun nodeFilterChoices(board: AgentTreePage): List<Pair<String, String>> {
    val raw = board.nodes.filter { it.id.isNotBlank() }
    val baseNames = raw.map { node ->
        node.stageLabel.ifBlank { agentNodeTitle(node) }.singleLine()
    }
    val totals = baseNames.groupingBy { it }.eachCount()
    val seen = HashMap<String, Int>()
    return raw.mapIndexed { idx, node ->
        val base = baseNames[idx]
        val label =
            if ((totals[base] ?: 0) > 1) {
                val n = (seen[base] ?: 0) + 1
                seen[base] = n
                "$base #$n"
            } else {
                base
            }
        node.id to label
    }
}

/** 汇报消息唯一键：结合落盘节点与消息 ID，避免跨节点重名冲突。 */
internal fun agentMessageKey(msg: AgentTreeMessage): String = "${msg.nodeId}:${msg.id}"

/** 消息类型徽标文字：优先中枢本地化后的 `kindText`，缺省按本地表回退。 */
internal fun agentMessageKindWord(msg: AgentTreeMessage): String =
    msg.kindText.ifBlank {
        when (msg.kind.trim().lowercase()) {
            "delegate" -> Strings.agentTreeMsgDelegate()
            "report" -> Strings.agentTreeMsgReport()
            "error" -> Strings.agentTreeMsgError()
            "notice" -> Strings.agentTreeMsgNotice()
            else -> Strings.agentTreeMsgMessage()
        }
    }

/** 首次 `conv.agent_tree` 推送尚未到达时，用 `conv.state.agent_tree` 构出初始占位看板。 */
internal fun fallbackAgentTreePage(
    tree: ChatAgentTree?,
    processAlive: Boolean = true,
): AgentTreePage {
    if (tree == null) return AgentTreePage(subtitle = Strings.agentTreeLoading())
    val nodes =
        tree.roots
            .filterNot { it.swarm }
            .map { r ->
                AgentTreeNode(
                    id = r.id,
                    depth = 1,
                    typeName = r.typeName,
                    role = r.role,
                    label = r.label,
                    status = r.status,
                    statusText = r.statusText,
                    displayStatusText = r.statusText,
                    killed = r.killed,
                    terminated = r.killed || r.status == "killed" || r.status == "stopped",
                    stageKind = r.stageKind,
                )
            }
    return AgentTreePage(
        mode = tree.mode.ifBlank { "tree" },
        boostKind = tree.boostKind,
        title = tree.title.ifBlank { defaultAgentTreeTitle(tree.mode, tree.boostKind) },
        subtitle = Strings.agentTreeLoading(),
        totalNodes = tree.totalNodes,
        activeCount = if (processAlive) tree.activeCount else 0,
        alertCount = tree.alertCount,
        nodes = nodes,
    )
}

/** 后台任务页里多代理执行树直达卡片的摘要行。 */
internal fun agentTreeEntrySummary(
    tree: ChatAgentTree,
    conversation: String?,
    processAlive: Boolean = true,
): String = buildList {
    conversation?.takeIf { it.isNotBlank() }?.let(::add)
    val count = tree.totalNodes.coerceAtLeast(tree.roots.count { !it.swarm })
    if (count > 0) add(Strings.tasksStripAgentTreeNodes(count))
    val running = processAlive && tree.activeCount > 0
    val activeDetail =
        listOf(tree.activeLabel.singleLine(), tree.activeAction.singleLine())
            .filter { it.isNotEmpty() }
            .joinToString(" · ")
    if (running && activeDetail.isNotEmpty()) {
        add(activeDetail)
    } else if (!running) {
        val rootNames =
            tree.roots
                .filterNot { it.swarm }
                .mapNotNull { it.role.ifBlank { it.label }.singleLine().ifEmpty { null } }
                .distinct()
                .take(2)
                .joinToString(" · ")
        if (rootNames.isNotEmpty()) add(rootNames)
    }
}
    .joinToString(" · ")
