package com.dzshzx.zeta.core.conv

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.ElicitField
import com.dzshzx.zeta.core.ElicitationRequest
import com.dzshzx.zeta.core.HandoffCard
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.Occupant
import com.dzshzx.zeta.core.PeerHoldRequest
import com.dzshzx.zeta.core.PermissionOption
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.Question
import com.dzshzx.zeta.core.QuestionOption
import com.dzshzx.zeta.core.SessionImage
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskOutput
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.core.hub.wire.AgentTreeWorktreeWire
import com.dzshzx.zeta.core.hub.wire.ArtifactContentWire
import com.dzshzx.zeta.core.hub.wire.ArtifactInfoWire
import com.dzshzx.zeta.core.hub.wire.BackgroundTaskWire
import com.dzshzx.zeta.core.hub.wire.ConvMessageWire
import com.dzshzx.zeta.core.hub.wire.ElicitFieldWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.PromptQuestionWire
import com.dzshzx.zeta.core.hub.wire.SubagentMetaWire
import com.dzshzx.zeta.core.hub.wire.SubagentPageWire
import com.dzshzx.zeta.core.hub.wire.TaskOutputReplyWire
import com.dzshzx.zeta.core.hub.wire.UserPromptWire
import com.dzshzx.zeta.core.toFileActivityOrNull
import com.dzshzx.zeta.core.toToolLocations
import com.dzshzx.zeta.i18n.CoreMsg
import com.dzshzx.zeta.i18n.coreSaid
import kotlinx.serialization.json.JsonObject

/** ACP 动态配置项的可选取值（对应 `bridgeproto.ConfigOptionChoice`）。 */
@Immutable
data class ConfigOptionChoice(
    val value: String,
    val name: String = "",
    val description: String = "",
    val group: String = "",
)

/** ACP 动态下发的会话配置项（对应 `bridgeproto.ConfigOption`）。 */
@Immutable
data class ConfigOption(
    val id: String,
    val category: String = "",
    val name: String = "",
    val description: String = "",
    val type: String = "",
    val currentValue: String = "",
    val options: List<ConfigOptionChoice> = emptyList(),
)

/** 中枢算好的当前轮次占用原因摘要（对应 `hub/chat.TurnActivity`）。 */
@Immutable
data class TurnActivity(
    val kind: String = "",
    val prominent: Boolean = false,
    val text: String = "",
    val queueNote: String = "",
    val startedAt: Long = 0L,
    val workRow: Int = -1,
    val target: String = "",
)

/**
 * 核心推来的一个对话的状态（conv.state 合并到现在的样子，字段见 helper/conv/state.go 的 stateFields）。 没推来的字段是默认值。
 * 每次推送都换一份新的，拿着它不会被后来的推送改掉。
 */
@Immutable
data class ConvState(
    /** 这个对话在核心里的标识（整个核心里不重复），断线重连时按它重新打开；还没推来时是空串。 */
    val key: String = "",
    /** 会话号；新对话第一条消息之前没有。 */
    val session: String? = null,
    val title: String = "",
    val cwd: String = "",
    /** 接着 CLI 进程。 */
    val process: Boolean = false,
    /** 是否存在可结束的存活进程或外部占用（由中枢 `can_end` 计算）。 */
    val canEnd: Boolean = false,
    /** 在回答。 */
    val busy: Boolean = false,
    /** 等待指示旁的一句，比如正在重试（源语言；有 [statusCode] 时按它出字，见 [statusSaid]）。 */
    val status: String = "",
    /** [status] 的种类码和参数（种类码即 helper/locales/zh-Hans.json 的键）；没有时为空。 */
    val statusCode: String = "",
    val statusArgs: JsonObject? = null,
    /** 中枢算好的当前轮次占用原因摘要（执行工具、思考、等子代理/后台命令、流式回复等）。 */
    val turnActivity: TurnActivity? = null,
    /** 会话正被 Zeta 之外的进程占着。 */
    val blocked: Boolean = false,
    /** [blocked] 时占着会话的那个进程的样子（核心每 3 秒查一次，变了才推）；不 blocked 或还没查到时为 null。 */
    val occupant: Occupant? = null,
    /** [blocked] 时中枢按界面语言算好的接管卡片；不 blocked 时为 null。 */
    val handoff: HandoffCard? = null,
    val loadingHistory: Boolean = false,
    /** 会话记录里还没载入的更早事件数，0 是全载入了。 */
    val earlier: Int = 0,
    /** 正在载入更早的一段（核心第二批的字段，没推来时为 false）。 */
    val earlierLoading: Boolean = false,
    /** 代理当前的任务清单（核心归并好的）；没有清单时为 null。 */
    val todos: TodoList? = null,
    val tasks: List<BackgroundTask> = emptyList(),
    /** 排队等发的消息。 */
    val queued: List<ConvMessage> = emptyList(),
    /** 立即插话发出去了，还没有结果。 */
    val steering: Boolean = false,
    /** 等用户回应的请求，按到达顺序，界面弹第一个。 */
    val prompts: List<UserPrompt> = emptyList(),
    /** 撤回放回输入框、还没取走的那条（取走用 `Conversation.takeRecalled`）。 */
    val recalled: ConvMessage? = null,
    /** 这个对话指定的模型；null 是用默认。 */
    val model: String? = null,
    /** CLI 报的模型，还没报时为 null。 */
    val reportedModel: String? = null,
    /** 这个对话指定的思考强度；null 是用默认。 */
    val effort: String? = null,
    /** 工具实际生效的思考强度（`composer.applied_effort`）；为空或未推来时为 null。 */
    val appliedEffort: String? = null,
    val mode: ConvMode = ConvMode(),
    /** 权限模式按钮上显示的字（中枢按工具和界面语言出好：例如 Antigravity 的「默认模式」）；还没推来时为空。 */
    val modeLabel: String = "",
    /** 这个对话的工具能选的模式（值和按界面语言出好的名字，中枢给的，按各工具定义）；还没推来时是空的。 */
    val modes: List<Pair<String, String>> = emptyList(),
    /** 逐项权限（Codex 的审批策略、审批方、沙箱）和这个对话里选的；没有的工具和还没推来时是空的。 */
    val permissions: List<ComposerPermission> = emptyList(),
    /** Antigravity 对话的本对话全部放行；非 Antigravity 对话和还没推来时为 null。 */
    val allowAll: AllowAll? = null,
    /** CLI 报的斜杠命令；进程还没起过时是核心按工作目录记着的上一份，都没有时是空的。 */
    val commands: List<SlashCommand> = emptyList(),
    /** 中枢算好的输入栏模型菜单与当前模型展示（`composer.model`）。 */
    val composerModel: ComposerModelMenu = ComposerModelMenu(),
    /** 当前模型支持的思考强度档位（`composer.effort_levels`）；null 表示未推来（按全档），空列表表示不可调。 */
    val effortLevels: List<String>? = null,
    val effortModes: List<Pair<String, String>> = emptyList(),
    /** 思考强度菜单里的速度档（`composer.speed`，Codex 才有）；没有可选的档位时 `choices` 为空。 */
    val speed: ComposerSpeed = ComposerSpeed(),
    val usage: UsageView = UsageView(),
    /** 这个对话能否切换命令行工具（中枢 `can_switch_harness`）。 */
    val canSwitchHarness: Boolean = false,
    /** 这个对话能否修改启动项（中枢 `composer.can_edit_launch`）。 */
    val canEditLaunch: Boolean = false,
    /** 本轮结算的原生结束原因（如 `end_turn`、`max_tokens`、`refusal`、`cancelled`）。 */
    val stopReason: String = "",
    /** ACP 动态下发的会话配置项列表（`config_options`）。 */
    val configOptions: List<ConfigOption> = emptyList(),
    /** 最近一次有动静的时刻（Unix 毫秒，取整到秒，主机的时钟），界面据此显示「已等待 N 秒」；0 是还没有过。 */
    val lastActivity: Long = 0,
    /** 这个对话用的命令行工具（[Harnesses.ALL] 之一）。 */
    val harness: String = Harnesses.DEFAULT,
    val agent: String? = null,
    val extraDirs: List<String> = emptyList(),
    val sandbox: Boolean = false,
    val artifacts: List<ArtifactInfo> = emptyList(),
    val swarm: SwarmState? = null,
    val agentTree: ChatAgentTree? = null,
    /** 对话里的各次工作流，新的在前。 */
    val workflows: List<WorkflowRun> = emptyList(),
    val crewRecords: Map<String, CrewGroup> = emptyMap(),
    val swarmCrew: SwarmCrew? = null,
    /** 中枢去重后的活跃后台任务数（非代理任务 + 去重后的在跑代理/协同/执行树节点）。 */
    val activeTasks: Int = 0,
    /** 后端是否声明支持单停子代理能力（`agent_control` 非空）。 */
    val hasAgentControl: Boolean = false,
    /** 中枢判定支持单停的运行中子代理任务 ID 集合。 */
    val stoppableSubagents: Set<String> = emptySet(),
    /** 中枢算好的「后台与多代理」状态（泳道、「⋮」菜单项与抽屉标题共用）。 */
    val background: BackgroundStatus = BackgroundStatus(),
    /** 对话还没有标题：[title] 是中枢补的占位字（「新对话」），顶栏改写「工具 · 模型」。 */
    val untitled: Boolean = false,
    /** 看着的后台命令输出的单调序号（中枢 `task_output_rev`），变化时只刷新已订阅的任务输出。 */
    val taskOutputRev: Long = 0L,
    /** 看着的子代理记录的单调序号（中枢 `subagent_rev`），变化时只刷新已订阅的子代理。 */
    val subagentRev: Long = 0L,
    /** 看着的协同工作板看板的单调序号（中枢 `swarm_board_rev`），变化时只刷新协同工作板。 */
    val swarmBoardRev: Long = 0L,
    /** 看着的多代理执行树看板的单调序号（中枢 `agent_tree_board_rev`），变化时只刷新执行树看板。 */
    val agentTreeBoardRev: Long = 0L,
    /** 看着的工作流页的单调序号（中枢 `workflow_rev`），变化时只刷新工作流页。 */
    val workflowRev: Long = 0L,
    /** 「复制会话链接」的文字（`session_link`，中枢按对话状态给的）；还没有会话号时为空。 */
    val sessionLink: String = "",
    /** 本轮结束后在空输入框内联提示的下一句建议（`next_suggestion`）；无建议或已清空时为空串。 */
    val nextSuggestion: String = "",
) {
    /** 等待指示旁的一句用界面语言说出来；没有时是空串。 */
    fun statusSaid(): String = coreSaid(statusCode, statusArgs, status)
}

/** 输入栏模型菜单里的一项（对应 `hub/mobile.Choice`）。 */
@Immutable data class ComposerModelChoice(val value: String, val name: String)

/** 输入栏模型菜单与当前展示状态（对应 `hub/mobile.ModelMenu`）：由中枢统一计算可用性、能不能点开、当前模型名与分层选项。 */
@Immutable
data class ComposerModelMenu(
    val available: Boolean = false,
    /** 能不能点开模型菜单（中枢算好的 `can_open`；中枢没给时按不能）。 */
    val canOpen: Boolean = false,
    val chosen: String = "",
    val chosenName: String = "",
    /**
     * 底栏模型按钮的图标键（中枢 `chat.ModelIconKey`）与 Antigravity 元素符号（中枢 `icon_symbol`）；无匹配矢量且无符号时按 generic 画。
     */
    val iconKey: String = "",
    val iconSymbol: String = "",
    val orchestrators: List<ComposerModelChoice> = emptyList(),
    val latest: List<ComposerModelChoice> = emptyList(),
    val older: List<ComposerModelChoice> = emptyList(),
)

/**
 * 权限模式（conv.state 的 mode）：[user] 是用户选的，[process] 是进程此刻实际在用的（计划模式批准后等会变），[shown] 是输入栏显示的
 * （[user]，没有时是 CLI 设置里的默认，核心算好的）；不知道时是空串。
 */
@Immutable
data class ConvMode(
    val user: String = "",
    val process: String = "",
    val shown: String = "",
    val native: String = "",
)

/**
 * Antigravity 对话的「本对话全部放行」（中枢输入栏状态和 conv.state 的 allow_all）：[on] 是开着（用户开的，或设置锁定的），[locked]
 * 是设备设置里的默认工具放行已是全部放行、关不掉。核心定好，界面照着画，切换只发一条。
 */
@Immutable data class AllowAll(val on: Boolean = false, val locked: Boolean = false)

@Immutable
/**
 * 对话产物清单里的一项（docs/core.md 的 conv.artifacts）。[kind] 是核心按文件内容认的种类，[group]
 * 是核心定的分组（[ArtifactGroup]）；图片带 [image]，经 sessions.image 取；文字带 [preview]，是正文开头的一小段。
 */
data class ArtifactInfo(
    val name: String,
    val path: String = "",
    val summary: String = "",
    val userFacing: Boolean = false,
    val updatedAt: String = "",
    val size: Long = 0,
    val kind: String = ArtifactKind.TEXT,
    val group: String = ArtifactGroup.OTHER,
    val image: SessionImage? = null,
    val preview: String = "",
)

/** 产物的种类（核心定的字面量）。 */
object ArtifactKind {
    const val IMAGE = "image"
    const val SVG = "svg"
    const val AUDIO = "audio"
    const val VIDEO = "video"
    const val MARKDOWN = "markdown"
    const val TEXT = "text"
    const val CSV = "csv"
    const val HTML = "html"
    const val PDF = "pdf"
    const val ARCHIVE = "archive"
    const val BINARY = "binary"
}

/** 产物的分组（核心定的字面量），产物页按它分块画；认不出的当 [OTHER]。 */
object ArtifactGroup {
    const val IMAGE = "image"
    const val DOCUMENT = "document"
    const val OTHER = "other"
}

@Immutable
data class ArtifactContent(
    val name: String,
    val path: String = "",
    val summary: String = "",
    val content: String = "",
    val truncated: Boolean = false,
    val size: Long = 0,
    val kind: String = ArtifactKind.TEXT,
    val imageVersions: Map<String, String> = emptyMap(),
)

/** 工作板名册里的一个成员，这里只认它是哪个代理；画出来的样子在 [SwarmCrew]。 */
@Immutable data class SwarmMember(val conversationId: String = "")

@Immutable
data class SwarmState(
    val title: String = "",
    val members: List<SwarmMember> = emptyList(),
    val workingCount: Int = 0,
    val alertCount: Int = 0,
    val remoteUnsupported: Boolean = false,
    val backend: String = "",
    val readError: String = "",
) {
    /** 是否有可展示的协同工作板状态（含成员、多机不支持或读盘错误）。 */
    val hasBoard: Boolean
        get() = members.isNotEmpty() || remoteUnsupported || readError.isNotBlank()
}

/** 排队的、撤回的一条消息（helper/conv/state.go 的 messageView）。 */
@Immutable
data class ConvMessage(
    val uuid: String,
    val text: String,
    val images: List<ConvImage> = emptyList(),
    /** 主机上的路径。 */
    val files: List<String> = emptyList(),
    val waitMode: String = "",
    val canCancel: Boolean = true,
)

/** 随消息发的一张图：base64 的数据和它的 MIME 类型（helper/conv/message.go 的 Image）。 */
@Immutable
data class ConvImage(
    val mediaType: String,
    val data: String,
    /** 这张图是消息 files 里这一项（复制进主机的图片文件）的缩小图；单独的图是空的。 */
    val original: String = "",
)

internal fun artifactInfoOf(o: JsonObject): ArtifactInfo =
    HubWireJson.decode(ArtifactInfoWire.serializer(), o, "artifact_info").toArtifactInfo()

internal fun ArtifactInfoWire.toArtifactInfo(): ArtifactInfo =
    ArtifactInfo(
        name = name,
        path = path,
        summary = summary,
        userFacing = userFacing,
        updatedAt = updatedAt,
        size = size,
        kind = kind ?: ArtifactKind.TEXT,
        group = group ?: ArtifactGroup.OTHER,
        preview = preview,
        image =
            image?.let { im ->
                if (im.file.isEmpty() || im.ref.isEmpty()) null else SessionImage(im.file, im.ref)
            },
    )

internal fun artifactContentOf(o: JsonObject): ArtifactContent =
    HubWireJson.decode(ArtifactContentWire.serializer(), o, "artifact_content").toArtifactContent()

internal fun ArtifactContentWire.toArtifactContent(): ArtifactContent =
    ArtifactContent(
        name = name,
        path = path,
        summary = summary,
        content = content,
        truncated = truncated,
        size = size,
        kind = kind ?: ArtifactKind.TEXT,
        imageVersions =
            imageVersions.orEmpty().filter { (k, v) -> k.isNotEmpty() && v.isNotEmpty() },
    )

internal fun convMessageOf(o: JsonObject): ConvMessage =
    HubWireJson.decode(ConvMessageWire.serializer(), o, "conv_message").toConvMessage()

internal fun ConvMessageWire.toConvMessage(): ConvMessage =
    ConvMessage(
        uuid = uuid,
        text = text,
        images = images.orEmpty().map { ConvImage(it.mediaType, it.data, it.original) },
        files = files.orEmpty(),
        waitMode = waitMode,
        canCancel = canCancel != false,
    )

/** 后台任务（helper/tasks/task.go 的 Task）。running、readable 两项 [BackgroundTask] 自己算，不读。 */
internal fun backgroundTaskOf(o: JsonObject): BackgroundTask =
    HubWireJson.decode(BackgroundTaskWire.serializer(), o, "task").toBackgroundTask()

internal fun BackgroundTaskWire.toBackgroundTask(): BackgroundTask =
    BackgroundTask(
        id = id,
        type = type,
        kind = TaskKind.entries.firstOrNull { it.name.lowercase() == kind } ?: TaskKind.Other,
        description = description,
        command = command.ifEmpty { null },
        agentType = agentType.ifEmpty { null },
        toolUseId = toolUseId.ifEmpty { null },
        startedAt = startedAt,
        endedAt = endedAt,
        state = TaskState.entries.firstOrNull { it.name.lowercase() == state } ?: TaskState.Running,
        stopping = stopping,
        progress = progress.ifEmpty { null },
        toolUses = toolUses,
        summary = summary.ifEmpty { null },
        error = error.ifEmpty { null },
    )

internal fun taskOutputOf(o: JsonObject): TaskOutput =
    HubWireJson.decode(TaskOutputReplyWire.serializer(), o, "task_output").toTaskOutput()

internal fun TaskOutputReplyWire.toTaskOutput(): TaskOutput =
    TaskOutput(
        text = text,
        totalBytes = totalBytes,
        truncated = truncated,
        error = error.ifEmpty { null },
        errorCode = errorCode,
    )

/**
 * 等用户回应的请求（helper/prompt/prompt.go 的 Prompt）。notice、asks_input、is_plan、suggestion_lines、takes_notes
 * 照核心给的读。认不出的种类是 null。
 */
internal fun userPromptOf(o: JsonObject): UserPrompt? =
    HubWireJson.decode(UserPromptWire.serializer(), o, "prompt").toUserPrompt()

internal fun UserPromptWire.toUserPrompt(): UserPrompt? {
    val id = requestId ?: return null
    return when (kind) {
        "permission" ->
            PermissionRequest(
                requestId = id,
                toolName = toolName,
                input = input ?: JsonObject(emptyMap()),
                questions = questions.orEmpty().map(PromptQuestionWire::toQuestion),
                suggestionLines = suggestionLines.orEmpty(),
                suggestionMsgs =
                    suggestionMsgs.orEmpty().map { msg ->
                        if (msg.code.isEmpty()) CoreMsg("") else CoreMsg(msg.code, msg.args)
                    },
                options =
                    options.orEmpty().mapNotNull { opt ->
                        val optionId =
                            opt.optionId.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
                        PermissionOption(
                            optionId = optionId,
                            name = opt.name.ifEmpty { optionId },
                            kind = opt.kind,
                            description = opt.description,
                        )
                    },
                locations = locations.toToolLocations(),
                requestedPerms = requestedPerms,
                reason = reason.ifEmpty { null },
                agentId = agentId,
                agentLabel = agentLabel.ifEmpty { null },
                agentLabelCode = agentLabelCode,
                toolUseId = toolUseId.ifEmpty { null },
                isPlan = isPlan,
                renderedPlan = renderedPlan,
                noClarify = noClarify,
                asyncQuestion = asyncQuestion,
                look = toToolLook(),
                notice = notice,
                noticeCode = noticeCode,
                noticeArgs = noticeArgs,
                asksInput = asksInput == true,
                delegatedTaskId = delegatedTaskId,
                delegatedHarness = delegatedHarness,
                delegatedSession = delegatedSession,
                delegatedRound = delegatedRound,
                delegatedTitle = delegatedTitle,
                delegatedAccessMode = delegatedAccessMode,
                delegatedWorktreePath = delegatedWorktreePath,
                delegatedWorktreeBranch = delegatedWorktreeBranch,
            )
        "elicitation" ->
            ElicitationRequest(
                requestId = id,
                server = server,
                message = message,
                url = url.ifEmpty { null },
                fields = fields.orEmpty().map(ElicitFieldWire::toElicitField),
                requestedSchema = requestedSchema,
                notice = notice,
                noticeCode = noticeCode,
                noticeArgs = noticeArgs,
                asksInput = asksInput != false,
                agentId = agentId,
                delegatedTaskId = delegatedTaskId,
                delegatedHarness = delegatedHarness,
                delegatedSession = delegatedSession,
                delegatedRound = delegatedRound,
                delegatedTitle = delegatedTitle,
                delegatedAccessMode = delegatedAccessMode,
                delegatedWorktreePath = delegatedWorktreePath,
                delegatedWorktreeBranch = delegatedWorktreeBranch,
            )
        "peer_hold" ->
            PeerHoldRequest(
                requestId = id,
                peerFrom = peerFrom,
                peerSession = peerSession.ifEmpty { null },
                peerHarness = peerHarness.ifEmpty { null },
                peerCause = peerCause,
                peerPreview = peerPreview,
                peerTruncated = peerTruncated,
                peerCanDeliver = peerCanDeliver,
                peerCanAlways = peerCanAlways,
                notice = notice,
                noticeCode = noticeCode,
                noticeArgs = noticeArgs,
                asksInput = false,
            )
        else -> null
    }
}

private fun UserPromptWire.toToolLook(): ToolLook =
    ToolLook(
        icon = icon,
        title = title,
        titleCode = titleCode,
        titleArgs = titleArgs,
        phoneTool = phoneTool,
        phoneArgs = phoneArgs,
        path = path,
        act = act,
        hint = hint,
        outcome = outcome,
        hasDetail = hasDetail,
        resultInDetail = resultInDetail,
        detailVer = detailVer,
        liveOutput = liveOutput,
        exitCode = exitCode?.takeIf { it != 0 },
        fileActivity = fileActivity?.toFileActivityOrNull(),
        guiNeedsUser = guiNeedsUser,
        guiStandbyId = guiStandbyId,
        guiStandbyName = guiStandbyName,
    )

private fun PromptQuestionWire.toQuestion(): Question =
    Question(
        question = question,
        header = header,
        options =
            options.orEmpty().map {
                QuestionOption(
                    label = it.label,
                    description = it.description,
                    preview = it.preview,
                    title = it.title,
                    detail = it.detail,
                    recommended = it.recommended,
                )
            },
        multiSelect = multiSelect,
        takesNotes = takesNotes,
        answerKey = answerKey.ifEmpty { question },
    )

private fun ElicitFieldWire.toElicitField(): ElicitField =
    ElicitField(
        key = key,
        title = title,
        description = description,
        required = required,
        kind =
            ElicitField.Kind.entries.firstOrNull { it.name.lowercase() == kind }
                ?: ElicitField.Kind.Text,
        choices = choices.orEmpty().map { ElicitField.Choice(it.value, it.label) },
        default = default.orEmpty(),
        min = min,
        max = max,
        minLength = minLength,
        maxLength = maxLength,
        format = format.ifEmpty { null },
    )

/** conv.subagent 里的 meta：子代理记录旁 meta.json 里界面要的几项。 */
@Immutable
data class SubagentMeta(
    val agentId: String,
    val agentType: String? = null,
    val description: String? = null,
    /** 模型和思考强度：记录里最近一次回答实际用的；还没有回答时是派它时指定的（没指定时为 null）。 */
    val model: String? = null,
    val effort: String? = null,
    /** 做完了：CLI 在子代理结束时写 finished。 */
    val finished: Boolean = false,
    /** 被停下了：stoppedByUser。 */
    val stopped: Boolean = false,
    /** 失败结束。 */
    val failed: Boolean = false,
    /** 起的时候放没放后台（requestShape）；不知道时为 null。 */
    val background: Boolean? = null,
)

/**
 * 子代理查看页显示的状态（conv.subagent 的 state，helper/sessionproto 的 Subagent*）：核心按先后定好，界面只把它换成文案。
 * [Unfinished] 是不在跑又不知道结局（进程没等它做完就没了）。
 */
enum class SubagentState(val wire: String) {
    Running("running"),
    /** 还没读到记录。 */
    Loading("loading"),
    /** 还没读到记录、读失败了，原因在 [ConvSubagent.failure]。 */
    ReadFailed("read_failed"),
    /** 记录文件没有。 */
    Missing("missing"),
    Completed("completed"),
    Failed("failed"),
    Stopped("stopped"),
    /** 不可唤醒终止。 */
    Killed("killed"),
    /** 协同工作板或执行树节点正在等待被唤醒。 */
    Waiting("waiting"),
    Unfinished("unfinished"),
}

/** 看着的一个子代理（conv.subagent 合并到现在的样子）。条目以外的字段每次推送都是整份。 */
@Immutable
data class ConvSubagent(
    /** 发起它的 Agent 调用。 */
    val toolUseId: String,
    /** 记录旁 meta.json 里的几项，还没读到时为 null。 */
    val meta: SubagentMeta? = null,
    /** 核心给的状态；第一次推送到之前是正在读取。 */
    val state: SubagentState = SubagentState.Loading,
    /** 交给它的任务。 */
    val prompt: String = "",
    val toolUses: Int = 0,
    /** 读失败的原因（[SubagentState.ReadFailed] 时显示）。 */
    val failure: String? = null,
    /** 子代理执行失败的原因（区别于读记录失败的 [failure]）。 */
    val error: String = "",
    val file: String = "",
    /** 只留最近一段，前面略去了几条。 */
    val skipped: Int = 0,
    val items: List<ChatItem> = emptyList(),
    /** 协同工作板成员在看板上的状态，中枢已按界面语言出好字（工作中、等待、已终止）；不是成员时为空。 */
    val swarmStatusText: String = "",
    /** 由中枢统一解析好的模型显示名，缺省时回退 meta.model。 */
    val modelName: String = "",
    /** 顶栏摘要用的「模型名 · 思考强度」（模型名已含同一强度时由中枢去重）；缺省时回退本地拼接。 */
    val modelText: String = "",
    /** 跨工具委派节点的访问模式（`"read-only"` 或 `"write"`），无则为空。 */
    val accessMode: String = "",
    /** 跨工具可写委派节点关联的 Git worktree 状态。 */
    val worktree: AgentTreeWorktree? = null,
    /** worktree 的单行本地化摘要（由中枢出字）。 */
    val worktreeLabel: String = "",
)

/** 解码执行树或子代理载荷里的 Git worktree 状态对象。 */
internal fun agentTreeWorktreeOf(o: JsonObject): AgentTreeWorktree =
    HubWireJson.decode(AgentTreeWorktreeWire.serializer(), o, "worktree").toAgentTreeWorktree()

internal fun AgentTreeWorktreeWire.toAgentTreeWorktree(): AgentTreeWorktree =
    AgentTreeWorktree(
        path = path,
        branch = branch,
        baseCommit = baseCommit,
        dirty = dirty,
        changedFiles = changedFiles,
        aheadCommits = aheadCommits,
        status = status,
    )

/**
 * conv.subagent 里条目以外的字段；条目由调用方按整份或替换合并后给 [items]。state 为 null 或空串时表示核心首次推送尚未到达，映射为
 * [SubagentState.Loading]；非空但认不出时当 [SubagentState.Unfinished]。
 */
internal fun convSubagentOf(toolUseId: String, o: JsonObject, items: List<ChatItem>): ConvSubagent =
    HubWireJson.decode(SubagentPageWire.serializer(), o, "subagent")
        .toConvSubagent(toolUseId, items)

internal fun SubagentPageWire.toConvSubagent(
    toolUseId: String,
    items: List<ChatItem>,
): ConvSubagent =
    ConvSubagent(
        toolUseId = toolUseId,
        meta = meta?.toSubagentMeta(),
        state = parseSubagentState(state),
        prompt = prompt,
        toolUses = toolUses,
        failure = failure.ifEmpty { null },
        error = error,
        file = file,
        skipped = skipped,
        items = items,
        swarmStatusText = swarmStatusText,
        modelName = modelName,
        modelText = modelText,
        accessMode = accessMode,
        worktree = worktree?.toAgentTreeWorktree(),
        worktreeLabel = worktreeLabel,
    )

private fun parseSubagentState(raw: String?): SubagentState =
    if (raw.isNullOrEmpty()) {
        SubagentState.Loading
    } else {
        SubagentState.entries.firstOrNull { it.wire == raw } ?: SubagentState.Unfinished
    }

private fun SubagentMetaWire.toSubagentMeta(): SubagentMeta =
    SubagentMeta(
        agentId = agentId,
        agentType = agentType.ifEmpty { null },
        description = description.ifEmpty { null },
        model = model.ifEmpty { null },
        effort = effort.ifEmpty { null },
        finished = finished,
        stopped = stopped,
        failed = failed,
        background = background,
    )

/** 中枢推送的一个会话的忙闲状态（`hub/sessionrow.go` 的 `Activity` 与 `Tasks`）。[activity] 为 null 是进程不在且无新回答。 */
@Immutable
data class SessionActivity(
    val activity: SessionStatus.Activity?,
    val tasks: Int = 0,
) {
    /**
     * 对话在进行：在回答、等确认，或还有后台任务在跑（不含 [SessionStatus.Activity.Unread] 与 [SessionStatus.Activity.Idle]）。
     */
    val active: Boolean
        get() =
            activity == SessionStatus.Activity.Answering ||
                activity == SessionStatus.Activity.Waiting ||
                activity == SessionStatus.Activity.Background ||
                tasks > 0
}

/**
 * 中枢算好的「后台与多代理」状态（对应 `hub/chat.BackgroundStatus`）：泳道、「⋮」菜单项与抽屉标题都只读它。本机后台虚拟屏由端上另行并入。 [active]
 * 后台活跃（有东西在跑，或本轮派出过子代理且本轮未结束；失败只影响 [tone]）；[running] 正在跑的个数；[total] 菜单项与抽屉标题的总数； [hasEntries]
 * 对话里有执行树、工作板或普通后台任务；[agentsOnly] 全是代理时泳道写「代理 N」；[activity] 泳道里当前在做的事。
 */
@Immutable
data class BackgroundStatus(
    val active: Boolean = false,
    val running: Int = 0,
    val total: Int = 0,
    /** 泳道胶囊上的数字：纯代理按进行中行数（含等待），混合任务按运行数，本轮收尾时按本轮派出的根节点数。工作流和协同队伍有自己的进度条，不算在内；为 0 时不显示胶囊。 */
    val rest: Int = 0,
    val hasEntries: Boolean = false,
    val agentsOnly: Boolean = true,
    val tone: String = "",
    val activity: String = "",
    /** 执行树、工作板、后台任务几类入口从上到下的顺序（`tree`、`swarm`、`workflow`、`tasks`），中枢按最近开始的时刻排好，新的在上。 */
    val order: List<String> = emptyList(),
    /** 要单独列出的普通后台任务的 id（不含工作流和已由执行树、协同工作板代表的）。 */
    val extra: List<String> = emptyList(),
)

/**
 * 输入栏里一项逐项权限（中枢的 `composer.PermissionMenu`）：[value] 是这个对话里选的，空是照设置；[label] 是它的叫法；[choices]
 * 是能选的值和写好的叫法。
 */
@Immutable
data class ComposerPermission(
    val key: String,
    val name: String,
    val value: String,
    val label: String,
    val choices: List<Pair<String, String>>,
)

/** 速度档菜单（中枢的 `chat.SpeedSpec`）：[active] 是实际生效的那一档，[choices] 是值和写好的叫法，从慢到快。 */
@Immutable
data class ComposerSpeed(
    val active: String = "",
    val choices: List<Pair<String, String>> = emptyList(),
) {
    /** 比标准快时是那一档的叫法，标准时为 null。 */
    val fasterLabel: String?
        get() = choices.firstOrNull { it.first == active && active != STANDARD }?.second

    companion object {
        /** 标准、Ultrafast 的值（核心 `sessionproto.SpeedStandard`、`SpeedUltrafast`）。 */
        const val STANDARD = "default"
        const val ULTRAFAST = "ultrafast"
    }
}

/** 子代理实时控制权限（中枢 `subagent.controls` 应答）。 */
@Immutable
data class SubagentControls(
    val canSend: Boolean = false,
    val canStop: Boolean = false,
    val model: String = "",
    val effort: String = "",
)
