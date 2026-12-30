package com.dzshzx.zeta.core.conv

import androidx.compose.runtime.Immutable

/** 跨工具可写委派节点关联的 Git worktree 状态（对应 `helper/sessionproto.AgentTreeWorktree`）。 */
@Immutable
data class AgentTreeWorktree(
    val path: String = "",
    val branch: String = "",
    val baseCommit: String = "",
    val dirty: Boolean = false,
    val changedFiles: Int = 0,
    val aheadCommits: Int = 0,
    val status: String = "",
) {
    /** 尚未清理且存在未提交改动或变动文件。 */
    val isDirtyPreserved: Boolean
        get() = status != STATUS_CLEANED && (dirty || changedFiles > 0)

    companion object {
        const val STATUS_ACTIVE = "active"
        const val STATUS_PRESERVED = "preserved"
        const val STATUS_CLEANED = "cleaned"
    }
}

/** 提取 worktree 路径的末级目录名（与核心 `worktreeBaseName` 口径一致）。 */
internal fun worktreeBaseName(path: String): String {
    val trimmed = path.trim().trimEnd('/', '\\')
    if (trimmed.isEmpty()) return ""
    val slash = maxOf(trimmed.lastIndexOf('/'), trimmed.lastIndexOf('\\'))
    return if (slash >= 0) trimmed.substring(slash + 1) else trimmed
}

/** 对话慢变状态里的单个顶层子代理根节点摘要（对应 `hub/mobile.ChatAgentTreeRoot`）。 */
@Immutable
data class ChatAgentTreeRoot(
    val id: String,
    val typeName: String = "",
    val role: String = "",
    val label: String = "",
    /** 该根子树里最深一层运行中节点的当前动作（逐根进度句），无运行节点时为空。 */
    val activity: String = "",
    /** 该根子树里运行中的节点数。 */
    val activeCount: Int = 0,
    /** 根节点开始时刻（主机 Unix 毫秒），未知为 0。 */
    val startedAt: Long = 0L,
    val endedAt: Long = 0L,
    val statusText: String = "",
    /** 面板分组里行尾的状态词，组名已经说了的为空。 */
    val groupStatusText: String = "",
    val tone: String = "",
    val stageKind: String = "",
    /** 只是协同工作板的成员（中枢算好，含会话 ID 落在工作板成员里的），归工作板卡片，不在执行树卡片里列出。 */
    val pureSwarm: Boolean = false,
    /** 这一摊活还没完（中枢按进程在不在、是否被结束、在跑或在等算好），面板将它列入进行中。 */
    val ongoing: Boolean = false,
    /** [ongoing] 的里面在等的。 */
    val waiting: Boolean = false,
    /** 该根子树是否包含可写委派或关联 worktree 的节点。 */
    val hasWritableWorktree: Boolean = false,
    /** 该根子树中未清理且存在脏态/改动文件的 worktree 数量。 */
    val dirtyWorktrees: Int = 0,
)

/** 汇报流节点筛选芯片项（同角色重名节点已由中枢消歧，对应 `hub/chat.AgentTreeFilterChoice`）。 */
@Immutable data class AgentTreeFilterChoice(val id: String, val label: String)

/** 聊天底条与后台任务页入口卡片共用的多代理执行树摘要投影（对应 `hub/chat.AgentTreeEntrySummary`）。 */
@Immutable
data class AgentTreeEntrySummary(
    val title: String = "",
    val primaryRootTitle: String = "",
    val running: Boolean = false,
    val activeDetail: String = "",
    val idleDetail: String = "",
    /** 抽屉执行树卡片标题下的计数行（「共 N 个节点 · M 运行中」）。 */
    val cardSubtitle: String = "",
    val entrySummary: String = "",
    val entryEndText: String = "",
    val entryEndTone: String = "",
)

/** 对话慢变状态里的多代理执行树摘要（对应 `hub/mobile.ChatAgentTree`）。 */
@Immutable
data class ChatAgentTree(
    val mode: String = "",
    val boostKind: String = "",
    val title: String = "",
    val hasNonSwarm: Boolean = false,
    val totalNodes: Int = 0,
    val activeCount: Int = 0,
    val alertCount: Int = 0,
    val activeLabel: String = "",
    val activeAction: String = "",
    /** 顶层根节点，新开始的在前。 */
    val roots: List<ChatAgentTreeRoot> = emptyList(),
    val entry: AgentTreeEntrySummary? = null,
    val fallback: AgentTreePage? = null,
)

/** 执行树节点失败时的归类详情（对应 `sessionproto.AgentFailure`，仅含 `error` | `quota`）。 */
@Immutable data class AgentTreeFailure(val kind: String = "", val text: String = "")

/** 移动端执行树看板中的单个子代理节点视图（对应 `hub/mobile.AgentTreeNodeView`）。 */
@Immutable
data class AgentTreeNode(
    val id: String,
    val sessionId: String = "",
    val parentId: String = "",
    val depth: Int = 0,
    val typeName: String = "",
    val role: String = "",
    val label: String = "",
    val harness: String = "",
    val delegated: Boolean = false,
    val round: Int = 0,
    val accessMode: String = "",
    val worktree: AgentTreeWorktree? = null,
    val worktreeLabel: String = "",
    val model: String = "",
    val modelName: String = "",
    /** 单独成行时的状态词。 */
    val displayStatusText: String = "",
    /** 列在「进行中 / 已结束」分组里时的状态词，组名已经说了的为空。 */
    val groupStatusText: String = "",
    /** 根子树中还有运行或等待的节点，按整棵子树分组，避免把子代理同父节点拆开。 */
    val branchActive: Boolean = false,
    /** 节点自己还没完，行尾计时。 */
    val ongoing: Boolean = false,
    /** [ongoing] 的里面在等的。 */
    val waiting: Boolean = false,
    val swarmMember: Boolean = false,
    val stageKind: String = "",
    val stageLabel: String = "",
    val stageTag: String = "",
    val primaryTitle: String = "",
    val secondaryTitle: String = "",
    val displayTitle: String = "",
    val detailText: String = "",
    val metaLine: String = "",
    val tone: String = "",
    val steps: Int = 0,
    val toolUses: Int = 0,
    val tokens: Long = 0L,
    val tokensText: String = "",
    val activity: String = "",
    val activityKind: String = "",
    val summary: String = "",
    val failure: AgentTreeFailure? = null,
    val spawnStepIndex: Int = 0,
    val startedAt: Long = 0L,
    val updatedAt: Long = 0L,
    val transcriptMtime: Long = 0L,
    val durationMs: Long = 0L,
)

/** `/boost` 流水线的单个执行轮次视图（对应 `hub/mobile.BoostRoundView`）。 */
@Immutable
data class BoostRound(
    val index: Int,
    val label: String = "",
    val tokens: Long = 0L,
    val tokensText: String = "",
    val stages: List<AgentTreeNode> = emptyList(),
)

/** 按协调者投影出的 `/boost` 流水线视图（对应 `hub/mobile.BoostPipelineView`）。 */
@Immutable
data class BoostPipeline(
    val kind: String = "",
    val title: String = "",
    val tokens: Long = 0L,
    val tokensText: String = "",
    val coordinator: AgentTreeNode,
    val rounds: List<BoostRound> = emptyList(),
)

/** 移动端看板汇报流中的单条预览消息（对应 `hub/mobile.AgentTreeMessageView`）。 */
@Immutable
data class AgentTreeMessage(
    val id: String,
    val nodeId: String = "",
    val fromId: String = "",
    val fromLabel: String = "",
    val toId: String = "",
    val toLabel: String = "",
    val kind: String = "",
    val kindText: String = "",
    val kindTone: String = "",
    val title: String = "",
    val preview: String = "",
    val truncated: Boolean = false,
    val read: Boolean = false,
    val timestamp: Long = 0L,
    val time: String = "",
    val shortTime: String = "",
)

/** 移动端看板告警视图（对应 `hub/mobile.AgentTreeAlertView`）。 */
@Immutable
data class AgentTreeAlert(
    val id: String,
    val kind: String = "",
    val nodeId: String = "",
    val label: String = "",
    val detail: String = "",
    val since: Long = 0L,
    val text: String = "",
    val severity: String = "",
)

/** 移动端只读多代理执行树看板快照（对应 `hub/mobile.AgentTreePage`）。 */
@Immutable
data class AgentTreePage(
    val watched: Boolean = false,
    val loaded: Boolean = false,
    val rev: Int = 0,
    val sessionId: String = "",
    val mode: String = "",
    val boostKind: String = "",
    val title: String = "",
    val subtitle: String = "",
    val totalNodes: Int = 0,
    val activeCount: Int = 0,
    val totalMessages: Int = 0,
    val readError: String = "",
    val readNotice: String = "",
    val stale: Boolean = false,
    /** 有节点出错或被中断。 */
    val setback: Boolean = false,
    val nodeFilter: String = "",
    val filterChoices: List<AgentTreeFilterChoice> = emptyList(),
    val nodes: List<AgentTreeNode> = emptyList(),
    val pipelines: List<BoostPipeline> = emptyList(),
    val messages: List<AgentTreeMessage> = emptyList(),
    val alerts: List<AgentTreeAlert> = emptyList(),
)

/** 按需取单条消息全文的应答结果（对应 `sessionproto.AgentTreeMessageContent`）。 */
@Immutable
data class AgentTreeMessageContent(
    val id: String,
    val nodeId: String = "",
    val fromId: String = "",
    val fromLabel: String = "",
    val toId: String = "",
    val toLabel: String = "",
    val title: String = "",
    val content: String = "",
    val truncated: Boolean = false,
    val timestamp: Long = 0L,
    val time: String = "",
)
