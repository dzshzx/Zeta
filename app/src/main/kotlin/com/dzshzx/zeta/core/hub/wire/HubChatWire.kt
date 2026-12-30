package com.dzshzx.zeta.core.hub.wire

import com.dzshzx.zeta.core.conv.CrewGroup
import com.dzshzx.zeta.core.conv.SwarmCrew
import com.dzshzx.zeta.core.conv.SwarmLineup
import com.dzshzx.zeta.core.conv.WorkflowRun
import kotlinx.serialization.EncodeDefault
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/**
 * 活跃对话投影（对应 `hub/mobile.Chat`）。
 *
 * 13 个可省略大字段使用 [OptionalField]，严格区分键缺失（保留旧值）与显式 `[]`/`null`（替换或清空）；所有嵌套载荷均采用强类型 `@Serializable`
 * wire 模型并通过 `strictContractJson` 校验跨端字段一致。
 */
@Serializable
internal data class ChatWire(
    @SerialName("conv_id") val convId: String = "",
    val backend: String = "",
    val session: String = "",
    val harness: String = "",
    @SerialName("can_switch_harness") val canSwitchHarness: Boolean = false,
    val title: String = "",
    val cwd: String = "",
    val opening: Boolean = false,
    val parked: Boolean = false,
    val off: Boolean = false,
    val problem: String = "",
    @SerialName("link_problem") val linkProblem: String = "",
    val connected: Boolean = false,
    val busy: Boolean = false,
    val blocked: Boolean = false,
    val status: String = "",
    @SerialName("turn_activity") val turnActivity: TurnActivityWire? = null,
    val model: String = "",
    val earlier: Int = 0,
    val process: Boolean = false,
    @SerialName("can_end") val canEnd: Boolean = false,
    @SerialName("earlier_loading") val earlierLoading: Boolean = false,
    @SerialName("stop_reason") val stopReason: String = "",
    @SerialName("config_options")
    val configOptions: OptionalField<List<ConfigOptionWire>?> = OptionalField.Absent,
    val occupant: OccupantWire? = null,
    val handing: Boolean = false,
    @SerialName("handoff_problem") val handoffProblem: String = "",
    val handoff: HandoffCardWire? = null,
    @SerialName("session_link") val sessionLink: String = "",
    val key: String = "",
    @SerialName("loading_history") val loadingHistory: Boolean = false,
    @SerialName("chosen_model") val chosenModel: String = "",
    @SerialName("conv_mode") val convMode: ConvModeWire? = null,
    @SerialName("last_activity") val lastActivity: Long = 0L,
    val recalled: ConvMessageWire? = null,
    val items: List<ItemsChangeWire>? = null,
    val commands: OptionalField<List<SlashCommandWire>?> = OptionalField.Absent,
    val composer: OptionalField<ComposerWire?> = OptionalField.Absent,
    val tasks: OptionalField<List<BackgroundTaskWire>?> = OptionalField.Absent,
    val todos: OptionalField<List<TodoWire>?> = OptionalField.Absent,
    val artifacts: OptionalField<List<ArtifactInfoWire>?> = OptionalField.Absent,
    val swarm: OptionalField<SwarmStateWire?> = OptionalField.Absent,
    @SerialName("agent_tree")
    val agentTree: OptionalField<ChatAgentTreeWire?> = OptionalField.Absent,
    val workflows: OptionalField<List<WorkflowRun>?> = OptionalField.Absent,
    @SerialName("crew_records")
    val crewRecords: OptionalField<Map<String, CrewGroup>?> = OptionalField.Absent,
    @SerialName("swarm_crew") val swarmCrew: OptionalField<SwarmCrew?> = OptionalField.Absent,
    @SerialName("active_tasks") val activeTasks: Int = 0,
    @SerialName("agent_control") val agentControl: String = "",
    @SerialName("stoppable_subagents") val stoppableSubagents: List<String>? = null,
    val background: BackgroundStatusWire? = null,
    val untitled: Boolean = false,
    @SerialName("task_output_rev") val taskOutputRev: Long = 0L,
    @SerialName("subagent_rev") val subagentRev: Long = 0L,
    @SerialName("swarm_board_rev") val swarmBoardRev: Long = 0L,
    @SerialName("agent_tree_board_rev") val agentTreeBoardRev: Long = 0L,
    @SerialName("workflow_rev") val workflowRev: Long = 0L,
    @SerialName("next_suggestion") val nextSuggestion: String = "",
    val prompts: OptionalField<List<UserPromptWire>?> = OptionalField.Absent,
    @SerialName("raw_queued")
    val rawQueued: OptionalField<List<ConvMessageWire>?> = OptionalField.Absent,
)

/** 核心文本种类码与参数（对应 `helper/locales.Msg`）。 */
@Serializable
internal data class CoreMsgWire(
    val code: String = "",
    val args: JsonObject? = null,
)

/**
 * 外部占用进程状态（对应 `helper/sessionproto.Occupancy`）。`status` 用 [OptionalField] 区分缺失（未知忙闲）与显式
 * `null`（无人占用）。
 */
@Serializable
internal data class OccupantWire(
    val status: OptionalField<String?> = OptionalField.Absent,
    @SerialName("waiting_for") val waitingFor: String? = null,
    @SerialName("hands_over") val handsOver: Boolean = true,
    val shared: Boolean = false,
    @SerialName("shared_note_code") val sharedNoteCode: String = "",
    @SerialName("shared_note") val sharedNote: String = "",
    val app: String = "",
    val harness: String = "",
    val device: String = "",
    val local: Boolean = false,
)

/** 「别处运行」接管卡片（对应 `hub/chat.HandoffCard`）。 */
@Serializable
internal data class HandoffCardWire(
    val title: String = "",
    val summary: String = "",
    val button: String = "",
    val enabled: Boolean = false,
    val place: String = "",
)

/** `conv.handoff` 应答（`{handed, status}`）。 */
@Serializable
internal data class HandoffResultWire(
    val handed: Boolean = false,
    val status: String? = null,
)

/** 工作流单阶段进度（对应 `helper/sessionproto.WorkflowPhase`）。 */
@Serializable
internal data class TaskWorkflowPhaseWire(
    val key: String = "",
    val agentIds: List<String>? = null,
    val title: String = "",
    val total: Int = 0,
    val running: Int = 0,
    val done: Int = 0,
    val failed: Int = 0,
    val queued: List<String>? = null,
)

/** 后台任务/执行树节点携带的工作流总进度（对应 `helper/sessionproto.Workflow`）。 */
@Serializable
internal data class TaskWorkflowWire(
    val name: String = "",
    val tokens: Long = 0L,
    val phases: List<TaskWorkflowPhaseWire>? = null,
)

/** 后台任务条目（对应 `helper/tasks.Task` 及其 `MarshalJSON` 附加的 `running`/`readable`）。 */
@Serializable
internal data class BackgroundTaskWire(
    val id: String = "",
    val type: String = "",
    val kind: String = "",
    val description: String = "",
    val command: String = "",
    @SerialName("agent_type") val agentType: String = "",
    @SerialName("tool_use_id") val toolUseId: String = "",
    @SerialName("started_at") val startedAt: Long = 0L,
    @SerialName("ended_at") val endedAt: Long? = null,
    val state: String = "",
    val stopping: Boolean = false,
    val progress: String = "",
    @SerialName("tool_uses") val toolUses: Int? = null,
    val summary: String = "",
    val error: String = "",
    val workflow: TaskWorkflowWire? = null,
    val running: Boolean = false,
    val readable: Boolean = false,
)

/** `taskoutput` / `conv.task_output` 应答（对应 `hub/mobile.TaskOutput` 与 `helper/tasks.Output`）。 */
@Serializable
internal data class TaskOutputReplyWire(
    val got: Boolean = false,
    val text: String = "",
    @SerialName("total_bytes") val totalBytes: Long = 0L,
    val truncated: Boolean = false,
    val error: String = "",
    @SerialName("error_code") val errorCode: String = "",
)

/** 图片产物位置（对应 `helper/sessionproto.ArtifactImageRef`）。 */
@Serializable
internal data class ArtifactImageRefWire(
    val kind: String = "",
    val file: String = "",
    val ref: String = "",
)

/** 对话产物摘要（对应 `helper/sessionproto.ArtifactInfo`）。 */
@Serializable
internal data class ArtifactInfoWire(
    val name: String = "",
    val path: String = "",
    val kind: String? = null,
    val group: String? = null,
    val summary: String = "",
    val userFacing: Boolean = false,
    val updatedAt: String = "",
    val size: Long = 0L,
    val image: ArtifactImageRefWire? = null,
    val preview: String = "",
)

/** 单份产物正文内容（对应 `helper/sessionproto.ArtifactContent`）。 */
@Serializable
internal data class ArtifactContentWire(
    val name: String = "",
    val path: String = "",
    val kind: String? = null,
    val summary: String = "",
    val content: String = "",
    val truncated: Boolean = false,
    val size: Long = 0L,
    @SerialName("image_versions") val imageVersions: Map<String, String>? = null,
)

/** 协同工作板慢变成员摘要（对应 `helper/sessionproto.SwarmMember`）。 */
@Serializable
internal data class SwarmMemberWire(
    val name: String = "",
    val model: String = "",
    val role: String = "",
    val identity: String = "",
    val kind: String = "",
    val status: String = "",
    val alertKind: String = "",
    val conversationId: String = "",
)

/** 协同工作板慢变状态（对应 `helper/sessionproto.SwarmState`）。 */
@Serializable
internal data class SwarmStateWire(
    val title: String = "",
    val members: List<SwarmMemberWire>? = null,
    val workingCount: Int = 0,
    val alertCount: Int = 0,
    val remoteUnsupported: Boolean = false,
    val backend: String = "",
    val readError: String = "",
)

/** 消息板频道控制消息（对应 `helper/sessionproto.SwarmControl`）。 */
@Serializable
internal data class SwarmControlWire(
    val op: String = "",
    val channel: String = "",
    val topic: String = "",
    val members: List<String>? = null,
    val prev: Map<String, List<String>?>? = null,
    val next: Map<String, List<String>?>? = null,
)

/** 消息正文词法片段（对应 `hub/chat.SwarmTextToken`）。 */
@Serializable
internal data class SwarmTextTokenWire(
    val kind: String = "",
    val text: String = "",
    val seq: Int = 0,
)

/** 协同工作板单条消息（对应 `hub/chat.SwarmBoardMessage`）。 */
@Serializable
internal data class SwarmMessageWire(
    val seq: Int = 0,
    val agent: String = "",
    val text: String = "",
    val time: String = "",
    val shortTime: String = "",
    val timestamp: Long = 0L,
    val kind: String = "",
    val requestId: String = "",
    val channel: String = "",
    val control: SwarmControlWire? = null,
    val mentions: List<String>? = null,
    val all: Boolean = false,
    val channelMentions: List<String>? = null,
    val viaChannel: List<String>? = null,
    val seqRefs: List<Int>? = null,
    val tokens: List<SwarmTextTokenWire>? = null,
)

/** 共享消息板频道元信息（对应 `helper/sessionproto.SwarmChannel`）。 */
@Serializable
internal data class SwarmChannelWire(
    val name: String = "",
    val topic: String = "",
    val createdBy: String = "",
    val archived: Boolean = false,
)

/** 协同工作板告警视图（对应 `hub/mobile.SwarmAlertView`）。 */
@Serializable
internal data class SwarmAlertViewWire(
    val id: String = "",
    val kind: String = "",
    val member: String = "",
    val conversationId: String = "",
    val detail: String = "",
    val since: Long = 0L,
    val text: String = "",
    val severity: String = "",
)

/** 协同工作板快照（对应 `hub/mobile.SwarmPage`）。`dashboard` 按需原样透传给 WebView 仪表盘，不在解码期深度展开。 */
@Serializable
internal data class SwarmPageWire(
    val watched: Boolean = false,
    val loaded: Boolean = false,
    val rev: Int = 0,
    val id: String = "",
    val title: String = "",
    val subtitle: String = "",
    val backend: String = "",
    val remoteUnsupported: Boolean = false,
    val remoteNotice: String = "",
    val head: Int = 0,
    val boardEpoch: Int = 0,
    val workingCount: Int = 0,
    val alertCount: Int = 0,
    val omitted: Int = 0,
    val total: Int = 0,
    val readError: String = "",
    val readNotice: String = "",
    val stale: Boolean = false,
    val lastPostTime: String = "",
    val memberFilter: String = "",
    val filterChoices: List<String>? = null,
    val channels: List<SwarmChannelWire>? = null,
    val visibleChannels: List<SwarmChannelWire>? = null,
    val alerts: List<SwarmAlertViewWire>? = null,
    val messages: List<SwarmMessageWire>? = null,
    val lineup: SwarmLineup? = null,
    val dashboard: JsonObject? = null,
)

/** 协同工作板分页或 `#序号` 定位应答（对应 `hub/mobile.SwarmEarlierReply`）。 */
@Serializable
internal data class SwarmEarlierReplyWire(
    val omitted: Int = 0,
    val total: Int = 0,
    val boardEpoch: Int = 0,
    val stale: Boolean = false,
    val located: Boolean = false,
    val found: Boolean = false,
    val locateSeq: Int = 0,
    val locateIndex: Int = -1,
    val board: SwarmPageWire? = null,
)

@Serializable
internal data class TurnActivityWire(
    val kind: String = "",
    val prominent: Boolean = false,
    val text: String = "",
    @SerialName("queue_note") val queueNote: String = "",
    @SerialName("started_at") val startedAt: Long = 0L,
    @SerialName("work_row") val workRow: Int = -1,
    val target: String = "",
)

/** 执行树/子代理关联的 Git worktree 状态（对应 `helper/sessionproto.AgentTreeWorktree`）。 */
@Serializable
internal data class AgentTreeWorktreeWire(
    val path: String = "",
    val branch: String = "",
    @SerialName("base_commit") val baseCommit: String = "",
    val dirty: Boolean = false,
    @SerialName("changed_files") val changedFiles: Int = 0,
    @SerialName("ahead_commits") val aheadCommits: Int = 0,
    val status: String = "",
)

/** 执行树节点失败归类（对应 `helper/sessionproto.AgentFailure`）。 */
@Serializable
internal data class AgentTreeFailureWire(
    val kind: String = "",
    val text: String = "",
    val msg: CoreMsgWire? = null,
)

/** 汇报流节点筛选芯片（对应 `hub/chat.AgentTreeFilterChoice`）。 */
@Serializable
internal data class AgentTreeFilterChoiceWire(
    val id: String = "",
    val label: String = "",
)

@Serializable
internal data class ChatAgentTreeRootWire(
    val id: String = "",
    val typeName: String = "",
    val role: String = "",
    val label: String = "",
    val harness: String = "",
    val delegated: Boolean = false,
    val model: String = "",
    val effort: String = "",
    val status: String = "",
    val killed: Boolean = false,
    val swarm: Boolean = false,
    val hasNonSwarmChild: Boolean = false,
    val activity: String = "",
    val activityMsg: CoreMsgWire? = null,
    val activeCount: Int = 0,
    val startedAt: Long = 0L,
    val endedAt: Long = 0L,
    val statusText: String = "",
    val groupStatusText: String = "",
    val tone: String = "",
    val stageKind: String = "",
    val pureSwarm: Boolean = false,
    val ongoing: Boolean = false,
    val waiting: Boolean = false,
    val hasWritableWorktree: Boolean = false,
    val dirtyWorktrees: Int = 0,
)

@Serializable
internal data class AgentTreeEntrySummaryWire(
    val title: String = "",
    val primaryRootTitle: String = "",
    val running: Boolean = false,
    val activeDetail: String = "",
    val idleDetail: String = "",
    val cardSubtitle: String = "",
    val entrySummary: String = "",
    val entryEndText: String = "",
    val entryEndTone: String = "",
)

/** 移动端执行树看板节点视图（对应 `hub/mobile.AgentTreeNodeView`）。 */
@Serializable
internal data class AgentTreeNodeWire(
    val id: String = "",
    val parentId: String = "",
    val depth: Int = 0,
    val typeName: String = "",
    val role: String = "",
    val label: String = "",
    val harness: String = "",
    val sessionId: String = "",
    val delegated: Boolean = false,
    val round: Int = 0,
    @SerialName("access_mode") val accessMode: String = "",
    val worktree: AgentTreeWorktreeWire? = null,
    val phase: String = "",
    val toolUseId: String = "",
    val workflow: TaskWorkflowWire? = null,
    val tokens: Long = 0L,
    val model: String = "",
    val effort: String = "",
    val status: String = "",
    val waitReason: String = "",
    val killed: Boolean = false,
    val swarmMember: Boolean = false,
    val steps: Int = 0,
    val toolUses: Int = 0,
    val activity: String = "",
    val activityKind: String = "",
    val activityMsg: CoreMsgWire? = null,
    val summary: String = "",
    val failure: AgentTreeFailureWire? = null,
    val spawnStepIndex: Int = 0,
    val startedAt: Long = 0L,
    val updatedAt: Long = 0L,
    val transcriptMtime: Long = 0L,
    val stageKind: String = "",
    val stageLabel: String = "",
    val stageTag: String = "",
    val primaryTitle: String = "",
    val secondaryTitle: String = "",
    val displayTitle: String = "",
    val detailText: String = "",
    val metaLine: String = "",
    val displayStatusText: String = "",
    val groupStatusText: String = "",
    val tone: String = "",
    val modelName: String = "",
    val branchActive: Boolean = false,
    val ongoing: Boolean = false,
    val waiting: Boolean = false,
    val durationMs: Long = 0L,
    val tokensText: String = "",
    val worktreeLabel: String = "",
)

/** `/boost` 流水线单轮视图（对应 `hub/mobile.BoostRoundView`）。 */
@Serializable
internal data class BoostRoundWire(
    val index: Int = 0,
    val label: String = "",
    val tokens: Long = 0L,
    val tokensText: String = "",
    val stages: List<AgentTreeNodeWire>? = null,
)

/** `/boost` 流水线视图（对应 `hub/mobile.BoostPipelineView`）。 */
@Serializable
internal data class BoostPipelineWire(
    val kind: String = "",
    val title: String = "",
    val tokens: Long = 0L,
    val tokensText: String = "",
    val coordinator: AgentTreeNodeWire? = null,
    val rounds: List<BoostRoundWire>? = null,
)

/** 执行树看板汇报流预览消息（对应 `hub/mobile.AgentTreeMessageView`）。 */
@Serializable
internal data class AgentTreeMessageWire(
    val id: String = "",
    val nodeId: String = "",
    val fromId: String = "",
    val fromLabel: String = "",
    val toId: String = "",
    val toLabel: String = "",
    val kind: String = "",
    val title: String = "",
    val preview: String = "",
    val truncated: Boolean = false,
    val read: Boolean = false,
    val timestamp: Long = 0L,
    val time: String = "",
    val shortTime: String = "",
    val kindText: String = "",
    val kindTone: String = "",
)

/** 执行树看板告警视图（对应 `hub/mobile.AgentTreeAlertView`）。 */
@Serializable
internal data class AgentTreeAlertWire(
    val id: String = "",
    val kind: String = "",
    val nodeId: String = "",
    val label: String = "",
    val detail: String = "",
    val detailMsg: CoreMsgWire? = null,
    val since: Long = 0L,
    val text: String = "",
    val severity: String = "",
)

/** 多代理执行树看板快照（对应 `hub/mobile.AgentTreePage`）。 */
@Serializable
internal data class AgentTreePageWire(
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
    val setback: Boolean = false,
    val nodeFilter: String = "",
    val filterChoices: List<AgentTreeFilterChoiceWire>? = null,
    val nodes: List<AgentTreeNodeWire>? = null,
    val pipelines: List<BoostPipelineWire>? = null,
    val messages: List<AgentTreeMessageWire>? = null,
    val alerts: List<AgentTreeAlertWire>? = null,
)

/** 执行树节点消息全文应答（对应 `helper/sessionproto.AgentTreeMessageContent`）。 */
@Serializable
internal data class AgentTreeMessageContentWire(
    val id: String = "",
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

@Serializable
internal data class ChatAgentTreeWire(
    val mode: String = "",
    val boostKind: String = "",
    val title: String = "",
    val hasNonSwarm: Boolean = false,
    val totalNodes: Int = 0,
    val activeCount: Int = 0,
    val alertCount: Int = 0,
    val activeLabel: String = "",
    val activeAction: String = "",
    val roots: List<ChatAgentTreeRootWire>? = null,
    val entry: AgentTreeEntrySummaryWire? = null,
    val fallback: AgentTreePageWire? = null,
)

@Serializable
internal data class ConfigOptionChoiceWire(
    val value: String = "",
    val name: String = "",
    val description: String = "",
    val group: String = "",
)

@Serializable
internal data class ConfigOptionWire(
    val id: String = "",
    val category: String = "",
    val name: String = "",
    val description: String = "",
    val type: String = "",
    @SerialName("current_value") val currentValue: String = "",
    val options: List<ConfigOptionChoiceWire>? = null,
)

@Serializable
internal data class ConvModeWire(
    val user: String = "",
    val process: String = "",
    val shown: String = "",
    val native: String = "",
)

@Serializable
internal data class SlashCommandWire(
    val name: String? = null,
    val description: String = "",
    val argumentHint: String = "",
    val kind: String = "",
)

@Serializable
internal data class TodoWire(
    val key: String = "",
    val content: String = "",
    @SerialName("active_form") val activeForm: String = "",
    val status: String = "",
    val priority: String = "",
)

@Serializable
internal data class ConvImageWire(
    @SerialName("media_type") val mediaType: String = "",
    val data: String = "",
    val original: String = "",
)

@Serializable
internal data class ConvMessageWire(
    val uuid: String = "",
    val text: String = "",
    val images: List<ConvImageWire>? = null,
    val files: List<String>? = null,
    @SerialName("wait_mode") val waitMode: String = "",
    @SerialName("can_cancel") val canCancel: Boolean? = null,
)

@Serializable internal data class AllowAllWire(val on: Boolean = false, val locked: Boolean = false)

@Serializable internal data class ComposerChoiceWire(val value: String = "", val name: String = "")

@Serializable
internal data class ComposerModelMenuWire(
    val available: Boolean = false,
    @SerialName("can_open") val canOpen: Boolean = false,
    val chosen: String = "",
    @SerialName("chosen_name") val chosenName: String = "",
    @SerialName("icon_key") val iconKey: String = "",
    @SerialName("icon_symbol") val iconSymbol: String = "",
    val orchestrators: List<ComposerChoiceWire>? = null,
    val latest: List<ComposerChoiceWire>? = null,
    val older: List<ComposerChoiceWire>? = null,
)

@Serializable
internal data class ComposerTurnWire(
    val n: Int = 0,
    @SerialName("turn_id") val turnId: String = "",
    @SerialName("in_flight") val inFlight: Boolean = false,
    val duration: String = "",
    val ttft: String = "",
    val speed: String = "",
    val cost: String = "",
    val detail: String = "",
    @SerialName("thought_tokens") val thoughtTokens: Long = 0L,
    @SerialName("cache_drop") val cacheDrop: String = "",
)

@Serializable
internal data class ComposerBackgroundUsageWire(
    val cost: String = "",
    val detail: String = "",
    @SerialName("thought_tokens") val thoughtTokens: Long = 0L,
)

@Serializable
internal data class ComposerUsageWire(
    val fraction: Float? = null,
    val level: String = "",
    val context: String = "",
    @SerialName("context_known") val contextKnown: Boolean = false,
    @SerialName("context_estimated") val contextEstimated: Boolean = false,
    val compactions: Int = 0,
    val model: String = "",
    @SerialName("applied_effort") val appliedEffort: String = "",
    @SerialName("show_totals") val showTotals: Boolean = false,
    @SerialName("show_cache_read") val showCacheRead: Boolean = false,
    @SerialName("show_cache_write") val showCacheWrite: Boolean = false,
    @SerialName("cache_hit_rate") val cacheHitRate: String = "",
    val input: String = "",
    @SerialName("cache_read") val cacheRead: String = "",
    @SerialName("cache_write") val cacheWrite: String = "",
    val output: String = "",
    @SerialName("thought_tokens") val thoughtTokens: String = "",
    @SerialName("total_thought_tokens") val totalThoughtTokens: Long = 0L,
    val cost: String = "",
    val ttft: String = "",
    val speed: String = "",
    @SerialName("cost_partial") val costPartial: Boolean = false,
    val earlier: Boolean = false,
    @SerialName("turn_count") val turnCount: Int = 0,
    val turns: List<ComposerTurnWire>? = null,
    val background: ComposerBackgroundUsageWire? = null,
    @SerialName("turn_stats") val turnStats: Map<String, String>? = null,
)

@Serializable
internal data class ComposerQueuedPreviewWire(
    val uuid: String = "",
    val preview: String = "",
    @SerialName("wait_mode") val waitMode: String = "",
    @SerialName("can_cancel") val canCancel: Boolean? = null,
)

@Serializable
internal data class ComposerSpeedWire(
    val active: String = "",
    val choices: List<ComposerChoiceWire>? = null,
)

@Serializable
internal data class ComposerPermissionWire(
    val key: String = "",
    val name: String = "",
    val value: String = "",
    val label: String = "",
    val choices: List<ComposerChoiceWire>? = null,
)

@Serializable
internal data class ComposerWire(
    val model: ComposerModelMenuWire? = null,
    val effort: String = "",
    @SerialName("applied_effort") val appliedEffort: String = "",
    @SerialName("effort_modes") val effortModes: List<ComposerChoiceWire>? = null,
    @SerialName("effort_levels") val effortLevels: List<String>? = null,
    /** 思考强度菜单里的速度档（Codex）：choices 为空时不列。 */
    val speed: ComposerSpeedWire? = null,
    val mode: String = "",
    @SerialName("mode_label") val modeLabel: String = "",
    val modes: List<ComposerChoiceWire>? = null,
    /** 逐项权限（Codex 的审批策略、审批方、沙箱）；别的工具没有。 */
    val permissions: List<ComposerPermissionWire>? = null,
    @SerialName("allow_all") val allowAll: AllowAllWire? = null,
    val usage: ComposerUsageWire? = null,
    val agent: String = "",
    @SerialName("extra_dirs") val extraDirs: List<String>? = null,
    val sandbox: Boolean = false,
    @SerialName("can_edit_launch") val canEditLaunch: Boolean = false,
    val steering: Boolean = false,
    val queued: List<ComposerQueuedPreviewWire>? = null,
)

/** 5 类只读文件工具轻量计数元数据（对应 `hub/chat/items.FileActivity`）。 */
@Serializable
internal data class FileActivityWire(
    val kind: String = "",
    @SerialName("start_line") val startLine: Int = 0,
    @SerialName("end_line") val endLine: Int = 0,
    @SerialName("total_lines") val totalLines: Int = 0,
    @SerialName("match_count") val matchCount: Int = 0,
    @SerialName("file_count") val fileCount: Int = 0,
    @SerialName("entry_count") val entryCount: Int = 0,
    val truncated: Boolean = false,
)

@Serializable
internal data class FileActivityReadLineWire(
    val num: Int = 0,
    val text: String = "",
)

@Serializable
internal data class FileActivityGrepEntryWire(
    val path: String = "",
    val line: Int = 0,
    val col: Int = 0,
    val text: String = "",
)

@Serializable
internal data class FileActivityDirEntryWire(
    val name: String = "",
    @SerialName("is_dir") val isDir: Boolean = false,
    val meta: String = "",
    val raw: String = "",
)

@Serializable
internal data class FileActivityStatFieldWire(
    val key: String = "",
    val value: String = "",
)

/** 5 类只读文件工具结构化输出视图（对应 `hub/chat/items.FileActivityView`）。 */
@Serializable
internal data class FileActivityViewWire(
    val kind: String = "",
    val empty: Boolean = false,
    @SerialName("read_lines") val readLines: List<FileActivityReadLineWire>? = null,
    @SerialName("grep_entries") val grepEntries: List<FileActivityGrepEntryWire>? = null,
    @SerialName("glob_paths") val globPaths: List<String>? = null,
    @SerialName("dir_entries") val dirEntries: List<FileActivityDirEntryWire>? = null,
    @SerialName("stat_fields") val statFields: List<FileActivityStatFieldWire>? = null,
    @SerialName("head_count") val headCount: Int = 0,
    val omitted: Int = 0,
)

/** 工具外观独立线模型（对应 `helper/transcript.Look`）。 */
@Serializable
internal data class ToolLookWire(
    val icon: String = "",
    val title: String = "",
    @SerialName("title_code") val titleCode: String = "",
    @SerialName("title_args") val titleArgs: JsonObject? = null,
    @SerialName("phone_tool") val phoneTool: String = "",
    @SerialName("phone_args") val phoneArgs: JsonObject? = null,
    val path: String = "",
    val act: String = "",
    val hint: String = "",
    val outcome: String = "",
    @SerialName("has_detail") val hasDetail: Boolean = false,
    @SerialName("result_in_detail") val resultInDetail: Boolean = false,
    @SerialName("detail_ver") val detailVer: String = "",
    val swarm: Boolean = false,
    @SerialName("live_output") val liveOutput: Boolean = false,
    @SerialName("exit_code") val exitCode: Int? = null,
    @SerialName("file_activity") val fileActivity: FileActivityWire? = null,
    @SerialName("gui_needs_user") val guiNeedsUser: Boolean = false,
    @SerialName("gui_standby_id") val guiStandbyId: String = "",
    @SerialName("gui_standby_name") val guiStandbyName: String = "",
)

/** 工具涉及的精确文件位置（对应 `hub/chat/items.ToolLocation`）。 */
@Serializable
internal data class ToolLocationWire(
    val path: String = "",
    val line: Int? = null,
)

@Serializable
internal data class ToolLocationsEnvelopeWire(
    val locations: List<ToolLocationWire>? = null,
)

/** 工具携带的实时或终态终端块（对应 `hub/chat/items.ToolTerminalBlock`）。 */
@Serializable
internal data class ToolTerminalBlockWire(
    @SerialName("terminal_id") val terminalId: String = "",
    val command: String = "",
    val cwd: String = "",
    val output: String = "",
    @SerialName("output_delta") val outputDelta: String = "",
    val truncated: Boolean = false,
    @SerialName("exit_code") val exitCode: Int? = null,
    val signal: String = "",
    val running: Boolean = false,
)

/** 文件对比单行（对应 `hub/chat/items.Line`）。 */
@Serializable
internal data class DiffLineWire(
    val kind: String = "",
    val text: String = "",
    val old: Int? = null,
    val new: Int? = null,
)

/** 文件对比单段（对应 `hub/chat/items.Hunk`）。 */
@Serializable
internal data class DiffHunkWire(
    val lines: List<DiffLineWire>? = null,
)

/** 文件对比（对应 `hub/chat/items.Diff`）。 */
@Serializable
internal data class FileDiffWire(
    val path: String = "",
    val created: Boolean = false,
    val overwrite: Boolean = false,
    val numbered: Boolean = false,
    val truncated: Boolean = false,
    @SerialName("replace_all") val replaceAll: Boolean = false,
    val added: Int? = null,
    val removed: Int? = null,
    @SerialName("line_count") val lineCount: Int? = null,
    val deferred: Boolean = false,
    val hunks: List<DiffHunkWire>? = null,
)

/** 上下文压缩成功提示元信息（对应 `hub/chat/items.Compaction`）。 */
@Serializable
internal data class CompactionWire(
    val trigger: String = "",
    @SerialName("pre_tokens") val preTokens: Long? = null,
    @SerialName("post_tokens") val postTokens: Long? = null,
    @SerialName("post_tokens_excludes_system") val postTokensExcludesSystem: Boolean = false,
    @SerialName("covered_turns") val coveredTurns: Int = 0,
    @SerialName("has_summary") val hasSummary: Boolean = false,
)

/** 聊天图片引用（对应 `hub/chat/items.Image`）。 */
@Serializable
internal data class ChatImageWire(
    val kind: String = "",
    val key: String = "",
    val data: String = "",
    val file: String = "",
    val ref: String = "",
    val path: String = "",
    val url: String = "",
    val version: String = "",
    val original: String = "",
    @SerialName("read_from") val readFrom: String = "",
    @SerialName("max_edge") val maxEdge: Int = 0,
    @SerialName("min_edge") val minEdge: Int = 0,
)

/** `conversation://` 会话引用（对应 `hub/chat/items.ConversationLink`）。 */
@Serializable
internal data class ConversationLinkWire(
    val id: String = "",
    val label: String = "",
    val exists: Boolean = false,
)

/** 回答正文拆出的 Markdown 图片分组（对应 `hub/chat/items.AnswerImages`）。 */
@Serializable
internal data class AnswerImagesWire(
    val text: String = "",
    val groups: List<List<ChatImageWire>>? = null,
)

/** 工作组内单步（对应 `hub/chat/items.Step`，涵盖 `thinking` 与 `tool` 两类）。 */
@Serializable
internal data class WorkStepWire(
    val kind: String = "",
    val id: String = "",
    val text: String = "",
    val running: Boolean = false,
    val live: Boolean = false,
    val seconds: Int? = null,
    @SerialName("thought_tokens") val thoughtTokens: Long = 0L,
    val preview: String = "",
    val name: String = "",
    val input: JsonObject? = null,
    val status: String = "",
    val result: String? = null,
    val images: List<ChatImageWire>? = null,
    val diff: FileDiffWire? = null,
    val diffs: List<FileDiffWire>? = null,
    val locations: List<ToolLocationWire>? = null,
    val terminals: List<ToolTerminalBlockWire>? = null,
    val clipped: Boolean = false,
    val subagent: Boolean = false,
    @SerialName("started_at") val startedAt: Long = 0L,
    @SerialName("ended_at") val endedAt: Long = 0L,
    @SerialName("result_code") val resultCode: String = "",
    @SerialName("result_args") val resultArgs: JsonObject? = null,
    val icon: String = "",
    val title: String = "",
    @SerialName("title_code") val titleCode: String = "",
    @SerialName("title_args") val titleArgs: JsonObject? = null,
    @SerialName("phone_tool") val phoneTool: String = "",
    @SerialName("phone_args") val phoneArgs: JsonObject? = null,
    val path: String = "",
    @SerialName("has_detail") val hasDetail: Boolean = false,
    @SerialName("result_in_detail") val resultInDetail: Boolean = false,
    @SerialName("detail_ver") val detailVer: String = "",
    val act: String = "",
    val hint: String = "",
    val outcome: String = "",
    val swarm: Boolean = false,
    @SerialName("live_output") val liveOutput: Boolean = false,
    @SerialName("exit_code") val exitCode: Int? = null,
    @SerialName("file_activity") val fileActivity: FileActivityWire? = null,
    @SerialName("file_activity_preview") val fileActivityPreview: FileActivityViewWire? = null,
    @SerialName("gui_needs_user") val guiNeedsUser: Boolean = false,
    @SerialName("gui_standby_id") val guiStandbyId: String = "",
    @SerialName("gui_standby_name") val guiStandbyName: String = "",
)

/** 聊天列表条目（对应 `hub/chat/items.Item`）。 */
@Serializable
internal data class ChatItemWire(
    val kind: String = "",
    val id: String = "",
    val text: String = "",
    val images: List<ChatImageWire>? = null,
    val files: List<String>? = null,
    val uuid: String? = null,
    @SerialName("turn_id") val turnId: String? = null,
    val peer: String? = null,
    @SerialName("peer_session") val peerSession: String? = null,
    @SerialName("peer_harness") val peerHarness: String? = null,
    val forkable: Boolean = false,
    @SerialName("round_last") val roundLast: String? = null,
    val streaming: Boolean = false,
    val error: Boolean = false,
    val code: String = "",
    val args: JsonObject? = null,
    val compaction: CompactionWire? = null,
    val steps: List<WorkStepWire>? = null,
    @SerialName("answer_images") val answerImages: AnswerImagesWire? = null,
    @SerialName("rendered_text") val renderedText: String? = null,
    @SerialName("conversation_links") val conversationLinks: List<ConversationLinkWire>? = null,
)

/** `AskUserQuestion` 单个选项（对应 `helper/prompt.Option`）。 */
@Serializable
internal data class PromptQuestionOptionWire(
    val label: String = "",
    val description: String = "",
    val preview: String? = null,
    val title: String = "",
    val detail: String = "",
    val recommended: Boolean = false,
)

/** `AskUserQuestion` 单个问题（对应 `helper/prompt.Question`）。 */
@Serializable
internal data class PromptQuestionWire(
    @SerialName("answer_key") val answerKey: String = "",
    val question: String = "",
    val header: String = "",
    val options: List<PromptQuestionOptionWire>? = null,
    @SerialName("multi_select") val multiSelect: Boolean = false,
    @SerialName("takes_notes") val takesNotes: Boolean = false,
)

/** ACP 动态多选项权限审批按钮（对应 `helper/bridgeproto.PermissionOption`）。 */
@Serializable
internal data class PermissionOptionWire(
    @SerialName("option_id") val optionId: String = "",
    val name: String = "",
    val kind: String = "",
    val description: String = "",
)

/** 结构化征询单选/多选选项（对应 `helper/prompt.Choice`）。 */
@Serializable
internal data class ElicitChoiceWire(
    val value: String = "",
    val label: String = "",
)

/** 结构化征询单字段（对应 `helper/prompt.Field`）。 */
@Serializable
internal data class ElicitFieldWire(
    val key: String = "",
    val title: String = "",
    val description: String = "",
    val required: Boolean = false,
    val kind: String = "",
    val choices: List<ElicitChoiceWire>? = null,
    val default: List<String>? = null,
    val min: Double? = null,
    val max: Double? = null,
    @SerialName("min_length") val minLength: Int? = null,
    @SerialName("max_length") val maxLength: Int? = null,
    val format: String = "",
)

/** 等待用户回应的请求（对应 `helper/prompt.Prompt`，含权限审批、征询表单与跨对话扣留）。 */
@Serializable
internal data class UserPromptWire(
    val kind: String = "",
    @SerialName("request_id") val requestId: String? = null,
    @SerialName("tool_name") val toolName: String = "",
    val input: JsonObject? = null,
    val questions: List<PromptQuestionWire>? = null,
    val suggestions: List<JsonElement>? = null,
    @SerialName("suggestion_lines") val suggestionLines: List<String>? = null,
    @SerialName("suggestion_msgs") val suggestionMsgs: List<CoreMsgWire>? = null,
    val reason: String = "",
    @SerialName("agent_id") val agentId: String = "",
    @SerialName("agent_label") val agentLabel: String = "",
    @SerialName("agent_label_code") val agentLabelCode: String = "",
    @SerialName("tool_use_id") val toolUseId: String = "",
    @SerialName("is_plan") val isPlan: Boolean = false,
    @SerialName("rendered_plan") val renderedPlan: String = "",
    @SerialName("no_clarify") val noClarify: Boolean = false,
    @SerialName("async_question") val asyncQuestion: Boolean = false,
    val options: List<PermissionOptionWire>? = null,
    val locations: List<ToolLocationWire>? = null,
    @SerialName("requested_perms") val requestedPerms: JsonObject? = null,
    val icon: String = "",
    val title: String = "",
    @SerialName("title_code") val titleCode: String = "",
    @SerialName("title_args") val titleArgs: JsonObject? = null,
    @SerialName("phone_tool") val phoneTool: String = "",
    @SerialName("phone_args") val phoneArgs: JsonObject? = null,
    val path: String = "",
    val act: String = "",
    val hint: String = "",
    val outcome: String = "",
    @SerialName("has_detail") val hasDetail: Boolean = false,
    @SerialName("result_in_detail") val resultInDetail: Boolean = false,
    @SerialName("detail_ver") val detailVer: String = "",
    val swarm: Boolean = false,
    @SerialName("live_output") val liveOutput: Boolean = false,
    @SerialName("exit_code") val exitCode: Int? = null,
    @SerialName("file_activity") val fileActivity: FileActivityWire? = null,
    @SerialName("gui_needs_user") val guiNeedsUser: Boolean = false,
    @SerialName("gui_standby_id") val guiStandbyId: String = "",
    @SerialName("gui_standby_name") val guiStandbyName: String = "",
    val server: String = "",
    val message: String = "",
    val url: String = "",
    val fields: List<ElicitFieldWire>? = null,
    @SerialName("requested_schema") val requestedSchema: JsonObject? = null,
    @SerialName("peer_from") val peerFrom: String = "",
    @SerialName("peer_session") val peerSession: String = "",
    @SerialName("peer_harness") val peerHarness: String = "",
    @SerialName("peer_cause") val peerCause: String = "",
    @SerialName("peer_preview") val peerPreview: String = "",
    @SerialName("peer_truncated") val peerTruncated: Boolean = false,
    @SerialName("peer_can_deliver") val peerCanDeliver: Boolean = false,
    @SerialName("peer_can_always") val peerCanAlways: Boolean = false,
    @SerialName("delegated_task_id") val delegatedTaskId: String = "",
    @SerialName("delegated_harness") val delegatedHarness: String = "",
    @SerialName("delegated_session") val delegatedSession: String = "",
    @SerialName("delegated_round") val delegatedRound: Int = 0,
    @SerialName("delegated_title") val delegatedTitle: String = "",
    @SerialName("delegated_access_mode") val delegatedAccessMode: String = "",
    @SerialName("delegated_worktree_path") val delegatedWorktreePath: String = "",
    @SerialName("delegated_worktree_branch") val delegatedWorktreeBranch: String = "",
    val notice: String = "",
    @SerialName("notice_code") val noticeCode: String = "",
    @SerialName("notice_args") val noticeArgs: JsonObject? = null,
    @SerialName("asks_input") val asksInput: Boolean? = null,
)

/** 子代理元信息（对应 `hub/chat.SubagentMeta`）。 */
@Serializable
internal data class SubagentMetaWire(
    @SerialName("agent_id") val agentId: String = "",
    @SerialName("agent_type") val agentType: String = "",
    val description: String = "",
    val model: String = "",
    val effort: String = "",
    val finished: Boolean = false,
    val stopped: Boolean = false,
    val failed: Boolean = false,
    val background: Boolean? = null,
)

/** 子代理查看页应答（对应 `hub/mobile.SubagentPage`）。 */
@Serializable
internal data class SubagentPageWire(
    val meta: SubagentMetaWire? = null,
    val outcome: String = "",
    val error: String = "",
    @SerialName("error_msg") val errorMsg: CoreMsgWire? = null,
    val state: String? = null,
    @SerialName("swarm_status") val swarmStatus: String = "",
    val prompt: String = "",
    @SerialName("tool_uses") val toolUses: Int = 0,
    val running: Boolean = false,
    val loaded: Boolean = false,
    val missing: Boolean = false,
    val failure: String = "",
    val file: String = "",
    val skipped: Int = 0,
    @SerialName("access_mode") val accessMode: String = "",
    val worktree: AgentTreeWorktreeWire? = null,
    val worktreeLabel: String = "",
    val items: List<ChatItemWire>? = null,
    val rev: Int = 0,
    val watched: Boolean = false,
    val swarmStatusText: String = "",
    val modelName: String = "",
    val modelText: String = "",
)

/** `tool.detail` 应答（对应 `hub/mobile.ToolDetailReply`）。 */
@Serializable
internal data class ToolDetailReplyWire(
    val text: String? = null,
    val head: String = "",
    val result: String = "",
    @SerialName("file_activity_view") val fileActivityView: FileActivityViewWire? = null,
    val diff: FileDiffWire? = null,
    val truncated: Boolean = false,
    @SerialName("total_lines") val totalLines: Int = 0,
    @SerialName("total_bytes") val totalBytes: Int = 0,
    val degraded: Boolean = false,
)

/** `notice.detail` 应答（对应 `hub/mobile.NoticeDetailReply`）。 */
@Serializable
internal data class NoticeDetailReplyWire(
    val summary: String = "",
    val available: Boolean = false,
    val truncated: Boolean = false,
    val trigger: String = "",
    @SerialName("pre_tokens") val preTokens: Long? = null,
    @SerialName("post_tokens") val postTokens: Long? = null,
    @SerialName("post_tokens_excludes_system") val postTokensExcludesSystem: Boolean = false,
    @SerialName("covered_turns") val coveredTurns: Int = 0,
)

@Serializable
internal data class ItemAppendWire(
    val id: String? = null,
    @SerialName("step_id") val stepId: String = "",
    val text: String? = null,
    val preview: String = "",
)

@Serializable
internal data class StepPatchUpdateWire(
    val index: Int = -1,
    val step: WorkStepWire? = null,
)

@Serializable
internal data class StepPatchWire(
    val id: String? = null,
    val updates: List<StepPatchUpdateWire>? = null,
    val append: List<WorkStepWire>? = null,
)

@Serializable
internal data class ItemsChangeWire(
    val full: Boolean = false,
    val at: Int = 0,
    val remove: Int = 0,
    val items: List<ChatItemWire>? = null,
    val append: ItemAppendWire? = null,
    @SerialName("step_patch") val stepPatch: StepPatchWire? = null,
)

@Serializable
internal data class BackgroundInfoWire(
    @SerialName("conv_id") val convId: String = "",
    val backend: String = "",
    @SerialName("session_id") val sessionId: String = "",
    val key: String = "",
    val title: String = "",
    val cwd: String = "",
    val harness: String = "",
    val busy: Boolean = false,
    val prompts: List<UserPromptWire>? = null,
    val unattended: UnattendedWire? = null,
)

@Serializable internal data class ConvRefParamsWire(@SerialName("conv_id") val convId: String)

/** MCP JSON-RPC 2.0 错误对象。 */
@OptIn(ExperimentalSerializationApi::class)
@Serializable
internal data class McpRpcErrorWire(
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) val code: Int = 0,
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) val message: String = "",
    val data: JsonElement? = null,
)

/** MCP JSON-RPC 2.0 应答对象（通知类消息可全部省略为空对象 `{}`）。 */
@Serializable
internal data class McpRpcResponseWire(
    val jsonrpc: String? = null,
    val id: JsonPrimitive? = null,
    val result: JsonObject? = null,
    val error: McpRpcErrorWire? = null,
)

@Serializable
internal data class PhoneReplyParamsWire(
    val backend: String,
    @SerialName("request_id") val requestId: String,
    val response: McpRpcResponseWire,
)

@OptIn(ExperimentalSerializationApi::class)
@Serializable
internal data class ConvOpenParamsWire(
    val backend: String,
    val id: String,
    val file: String? = null,
    val cwd: String = "",
    val title: String = "",
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) val harness: String = "",
)

@OptIn(ExperimentalSerializationApi::class)
@Serializable
internal data class ConvNewParamsWire(
    val backend: String,
    val cwd: String = "",
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) val harness: String = "",
    val key: String = "",
)

@Serializable
internal data class UnattendedWire(
    @SerialName("run_id") val runId: String = "",
    val name: String = "",
    val source: String = "",
    @SerialName("only_on_change") val onlyOnChange: Boolean = false,
)

@Serializable
internal data class ConvSendParamsWire(
    val text: String,
    val images: List<ConvImageWire> = emptyList(),
    val files: List<String> = emptyList(),
    @SerialName("attachment_count") val attachmentCount: Int = 0,
)

/**
 * 后台无人值守运行下发的权限规则（对应 `apply_flag_settings` 的 `permissions` 层，见
 * `helper/testdata/unattended-rules.json`）。
 */
@Serializable
internal data class PermissionRulesWire(
    val deny: List<String>? = null,
    val allow: List<String>? = null,
    val ask: List<String>? = null,
)

@OptIn(ExperimentalSerializationApi::class)
@Serializable
internal data class BgOpenAndSendParamsWire(
    val backend: String,
    val cwd: String = "",
    @SerialName("session_id") val sessionId: String = "",
    val key: String = "",
    val file: String = "",
    val title: String = "",
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) val harness: String = "",
    val model: String = "",
    val effort: String = "",
    val hint: String = "",
    val text: String = "",
    val images: List<ConvImageWire> = emptyList(),
    val mode: String = "",
    @SerialName("allow_all") val allowAll: Boolean = false,
    val rules: PermissionRulesWire? = null,
    val unattended: UnattendedWire? = null,
)

/** 客户端对权限/计划/提问请求的回应（对应 `helper/prompt.Reply`）。 */
@Serializable
internal data class PermissionReplyWire(
    val kind: String,
    @SerialName("option_id") val optionId: String? = null,
    val feedback: String? = null,
    val mode: String? = null,
    val answers: Map<String, String>? = null,
    val notes: Map<String, String>? = null,
)

@Serializable
internal data class AnswerPromptParamsWire(
    @SerialName("request_id") val requestId: String,
    val reply: PermissionReplyWire,
)

@Serializable
internal data class ElicitPromptParamsWire(
    @SerialName("request_id") val requestId: String,
    val action: String,
    val values: Map<String, List<String>>? = null,
)

/** `composer.model` / `composer.effort` / `composer.mode` 参数（显式写出 `null` 表示恢复默认）。 */
@Serializable internal data class ChoiceParamsWire(val value: String?)

@Serializable
internal data class BackgroundStatusWire(
    val active: Boolean = false,
    val running: Int = 0,
    val total: Int = 0,
    val rest: Int = 0,
    val hasEntries: Boolean = false,
    val agentsOnly: Boolean = false,
    val tone: String = "",
    val activity: String = "",
    val order: List<String> = emptyList(),
    val extra: List<String> = emptyList(),
)
