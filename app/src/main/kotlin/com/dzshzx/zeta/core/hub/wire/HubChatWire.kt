package com.dzshzx.zeta.core.hub.wire

import com.dzshzx.zeta.core.conv.CrewGroup
import com.dzshzx.zeta.core.conv.SwarmCrew
import com.dzshzx.zeta.core.conv.WorkflowRun
import kotlinx.serialization.EncodeDefault
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject

/**
 * 活跃对话投影（对应 `hub/mobile.Chat`）。
 *
 * 11 个可省略大字段使用 [OptionalField]，严格区分键缺失（保留旧值）与显式 `[]`/`null`（替换或清空）； 尚待 `#10` 调整线格式的局部载荷（`occupant`、
 * `swarm`、条目内容）保持 `JsonObject` 透传，避免与并行任务冲突。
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
    val occupant: JsonObject? = null,
    val handing: Boolean = false,
    @SerialName("handoff_problem") val handoffProblem: String = "",
    val handoff: JsonObject? = null,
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
    val tasks: OptionalField<List<JsonObject>?> = OptionalField.Absent,
    val todos: OptionalField<List<TodoWire>?> = OptionalField.Absent,
    val artifacts: OptionalField<List<JsonObject>?> = OptionalField.Absent,
    val swarm: OptionalField<JsonObject?> = OptionalField.Absent,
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
    val prompts: OptionalField<List<JsonObject>?> = OptionalField.Absent,
    @SerialName("raw_queued")
    val rawQueued: OptionalField<List<ConvMessageWire>?> = OptionalField.Absent,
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

@Serializable
internal data class ChatAgentTreeRootWire(
    val id: String = "",
    val typeName: String = "",
    val role: String = "",
    val label: String = "",
    val activity: String = "",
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
    val fallback: JsonObject? = null,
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
    val step: JsonObject? = null,
)

@Serializable
internal data class StepPatchWire(
    val id: String? = null,
    val updates: List<StepPatchUpdateWire>? = null,
    val append: List<JsonObject>? = null,
)

@Serializable
internal data class ItemsChangeWire(
    val full: Boolean = false,
    val at: Int = 0,
    val remove: Int = 0,
    val items: List<JsonObject>? = null,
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
    val prompts: List<JsonObject>? = null,
)

@Serializable internal data class ConvRefParamsWire(@SerialName("conv_id") val convId: String)

@Serializable
internal data class PhoneReplyParamsWire(
    val backend: String,
    @SerialName("request_id") val requestId: String,
    val response: JsonElement,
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
    val rules: JsonObject? = null,
    val unattended: UnattendedWire? = null,
)

@Serializable
internal data class AnswerPromptParamsWire(
    @SerialName("request_id") val requestId: String,
    val reply: JsonObject,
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
