package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.ActionConfirm
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.BackgroundUsageView
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.HandoffCard
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.Occupant
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.UsageTurnView
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.core.chatItemOf
import com.dzshzx.zeta.core.conv.AgentTreeMessageContent
import com.dzshzx.zeta.core.conv.AgentTreePage
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.BackgroundStatus
import com.dzshzx.zeta.core.conv.ComposerModelChoice
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.conv.ComposerPermission
import com.dzshzx.zeta.core.conv.ComposerSpeed
import com.dzshzx.zeta.core.conv.ConfigOption
import com.dzshzx.zeta.core.conv.ConfigOptionChoice
import com.dzshzx.zeta.core.conv.ConvImage
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.ConvView
import com.dzshzx.zeta.core.conv.ItemAppend
import com.dzshzx.zeta.core.conv.ItemsChange
import com.dzshzx.zeta.core.conv.StepPatch
import com.dzshzx.zeta.core.conv.StepPatchUpdate
import com.dzshzx.zeta.core.conv.SwarmEarlierReply
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.conv.TurnActivity
import com.dzshzx.zeta.core.conv.WorkflowPage
import com.dzshzx.zeta.core.conv.WorkflowPageRest
import com.dzshzx.zeta.core.conv.WorkflowRun
import com.dzshzx.zeta.core.conv.artifactInfoOf
import com.dzshzx.zeta.core.conv.backgroundTaskOf
import com.dzshzx.zeta.core.conv.userPromptOf
import com.dzshzx.zeta.core.hub.wire.ActionReplyWire
import com.dzshzx.zeta.core.hub.wire.AllowAllWire
import com.dzshzx.zeta.core.hub.wire.BackgroundInfoWire
import com.dzshzx.zeta.core.hub.wire.BackgroundStatusWire
import com.dzshzx.zeta.core.hub.wire.ChatWire
import com.dzshzx.zeta.core.hub.wire.ComposerBackgroundUsageWire
import com.dzshzx.zeta.core.hub.wire.ComposerChoiceWire
import com.dzshzx.zeta.core.hub.wire.ComposerModelMenuWire
import com.dzshzx.zeta.core.hub.wire.ComposerSpeedWire
import com.dzshzx.zeta.core.hub.wire.ComposerTurnWire
import com.dzshzx.zeta.core.hub.wire.ComposerUsageWire
import com.dzshzx.zeta.core.hub.wire.ComposerWire
import com.dzshzx.zeta.core.hub.wire.ConfigOptionWire
import com.dzshzx.zeta.core.hub.wire.ConvMessageWire
import com.dzshzx.zeta.core.hub.wire.ConvModeWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.ItemAppendWire
import com.dzshzx.zeta.core.hub.wire.ItemsChangeWire
import com.dzshzx.zeta.core.hub.wire.SlashCommandWire
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import com.dzshzx.zeta.core.hub.wire.StepPatchWire
import com.dzshzx.zeta.core.hub.wire.TodoWire
import com.dzshzx.zeta.core.hub.wire.TurnActivityWire
import com.dzshzx.zeta.core.workStepOf
import java.util.EnumSet
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject

internal data class HubChatPatch(
    val full: Boolean,
    val hasForegroundConvId: Boolean = false,
    val foregroundConvId: String? = null,
    val conversations: List<HubChatState> = emptyList(),
    val removedConvIds: List<String> = emptyList(),
) {
    /** 当前补丁中的前台对话（仅当 [foregroundConvId] 非空且存在于 [conversations] 中时非空）。 */
    fun foregroundChat(): HubChatState? {
        val fgId = foregroundConvId?.takeIf { it.isNotEmpty() } ?: return null
        return conversations.firstOrNull { it.convId == fgId }
    }

    /** 按 [convId] 查找本补丁中的对话投影。 */
    fun conversation(convId: String): HubChatState? = conversations.firstOrNull {
        it.convId == convId
    }
}

/** 非全量 `state.delta` 中未变化而省略的对话大字段；缺席时客户端沿用上一份 [ConvState] 的值，显式带 `[]`/`null` 时清空。 */
internal enum class ChatOmittedField {
    Commands,
    Composer,
    ConfigOptions,
    Tasks,
    Todos,
    Artifacts,
    Swarm,
    AgentTree,
    Workflows,
    CrewRecords,
    SwarmCrew,
    Prompts,
    RawQueued,
}

internal data class HubChatState(
    val convId: String,
    val backend: String,
    val opening: Boolean,
    val connected: Boolean,
    val problem: String?,
    val handing: Boolean,
    val handoffProblem: String?,
    val state: ConvState,
    val itemChanges: List<ItemsChange>,
    val omittedFields: Set<ChatOmittedField> = emptySet(),
    val parked: Boolean = false,
    val off: Boolean = false,
    /** 这份没带后台状态：正在重新打开的对话只有一份轻的，界面上的后台任务照上一份留着。 */
    val backgroundMissing: Boolean = false,
) {
    /** 把本次增量里因未变化而省略的大字段从上一份 [previous] 保留下来；全量快照或未省略时直接返回 [state]。 */
    fun mergeState(previous: ConvState): ConvState {
        if (omittedFields.isEmpty()) return state
        val withBlocks = mergeBlockFields(state, previous)
        return if (ChatOmittedField.Composer in omittedFields) {
            mergeComposerFields(withBlocks, previous)
        } else {
            withBlocks
        }
    }

    private fun <T> keepOrUse(field: ChatOmittedField, prev: T, cur: T): T =
        if (field in omittedFields) prev else cur

    private fun mergeBlockFields(cur: ConvState, prev: ConvState): ConvState =
        cur.copy(
            commands = keepOrUse(ChatOmittedField.Commands, prev.commands, cur.commands),
            configOptions =
                keepOrUse(ChatOmittedField.ConfigOptions, prev.configOptions, cur.configOptions),
            tasks = keepOrUse(ChatOmittedField.Tasks, prev.tasks, cur.tasks),
            todos = keepOrUse(ChatOmittedField.Todos, prev.todos, cur.todos),
            artifacts = keepOrUse(ChatOmittedField.Artifacts, prev.artifacts, cur.artifacts),
            swarm = keepOrUse(ChatOmittedField.Swarm, prev.swarm, cur.swarm),
            agentTree = keepOrUse(ChatOmittedField.AgentTree, prev.agentTree, cur.agentTree),
            workflows = keepOrUse(ChatOmittedField.Workflows, prev.workflows, cur.workflows),
            crewRecords =
                keepOrUse(ChatOmittedField.CrewRecords, prev.crewRecords, cur.crewRecords),
            swarmCrew = keepOrUse(ChatOmittedField.SwarmCrew, prev.swarmCrew, cur.swarmCrew),
            activeTasks =
                if (backgroundMissing && ChatOmittedField.Tasks in omittedFields) {
                    prev.activeTasks
                } else {
                    cur.activeTasks
                },
            hasAgentControl =
                if (
                    backgroundMissing &&
                        ChatOmittedField.Tasks in omittedFields &&
                        !cur.hasAgentControl
                ) {
                    prev.hasAgentControl
                } else {
                    cur.hasAgentControl
                },
            stoppableSubagents =
                if (
                    backgroundMissing &&
                        ChatOmittedField.Tasks in omittedFields &&
                        cur.stoppableSubagents.isEmpty()
                ) {
                    prev.stoppableSubagents
                } else {
                    cur.stoppableSubagents
                },
            background =
                if (backgroundMissing && ChatOmittedField.Tasks in omittedFields) {
                    prev.background
                } else {
                    cur.background
                },
            prompts = keepOrUse(ChatOmittedField.Prompts, prev.prompts, cur.prompts),
            queued = keepOrUse(ChatOmittedField.RawQueued, prev.queued, cur.queued),
        )

    private fun mergeComposerFields(cur: ConvState, prev: ConvState): ConvState =
        cur.copy(
            effortModes = prev.effortModes,
            effort = prev.effort,
            appliedEffort = prev.appliedEffort,
            effortLevels = prev.effortLevels,
            speed = prev.speed,
            mode = cur.mode.copy(shown = cur.mode.shown.ifEmpty { prev.mode.shown }),
            modeLabel = prev.modeLabel,
            modes = prev.modes,
            permissions = prev.permissions,
            allowAll = prev.allowAll,
            composerModel = prev.composerModel,
            usage = prev.usage,
            agent = prev.agent,
            extraDirs = prev.extraDirs,
            sandbox = prev.sandbox,
            canEditLaunch = prev.canEditLaunch,
            steering = prev.steering,
        )

    /**
     * 将 [itemChanges] 依次套到上一次的 [previousItems] 上。[stale] 是之前已经对不上、在等整份：整份之前的增量不套。
     * 增量越界（和中枢那份对不上，不该发生）时不再往下套，结果的 [MergedItems.fits] 为假，由调用方请中枢整份重发。
     */
    fun mergeItems(previousItems: List<ChatItem>, stale: Boolean = false): MergedItems {
        var current = previousItems
        var fits = !stale
        for (change in itemChanges) {
            if (change.full) {
                current = change.items
                fits = true
            } else if (fits) {
                val next = change.applyTo(current)
                if (next == null) fits = false else current = next
            }
        }
        return MergedItems(current, fits)
    }

    /** 构造用于 [com.dzshzx.zeta.core.Conversation.mirror] 的 [ConvView]，条目是 [items]。 */
    fun toConvView(items: List<ChatItem>, mergedState: ConvState = state): ConvView =
        ConvView(state = mergedState, items = items, connected = connected, problem = problem)
}

/** [HubChatState.mergeItems] 的结果：套到现在的条目 [items]；[fits] 为假是增量和中枢那份对不上了，在等整份。 */
internal data class MergedItems(val items: List<ChatItem>, val fits: Boolean)

internal data class HubBackgroundInfo(
    val convId: String,
    val backend: String,
    val sessionId: String?,
    val key: String,
    val title: String,
    val cwd: String,
    val harness: String,
    val busy: Boolean,
    val prompts: List<UserPrompt>,
)

internal object HubChatDecoder {
    fun decodeSnapshot(snapshot: JsonObject): HubChatPatch {
        val wire = HubWireJson.decode(StateWire.serializer(), snapshot, "state")
        return fromStateWire(wire)
    }

    fun decodeDelta(delta: HubDelta): HubChatPatch {
        val wire =
            delta.wire ?: HubWireJson.decode(StateDeltaWire.serializer(), delta.raw, "state.delta")
        if (wire.full && wire.state != null) return fromStateWire(wire.state)
        return HubChatPatch(
            full = false,
            hasForegroundConvId = wire.foregroundConvId.isPresent,
            foregroundConvId =
                if (wire.foregroundConvId.isPresent) wire.foregroundConvId.valueOrNull().orEmpty()
                else null,
            conversations =
                wire.conversations.valueOrNull().orEmpty().map { fromChatWire(it, isDelta = true) },
            removedConvIds = wire.removedConvIds.orEmpty().filter { it.isNotEmpty() },
        )
    }

    fun decodeChat(obj: JsonObject, isDelta: Boolean = false): HubChatState {
        val wire = HubWireJson.decode(ChatWire.serializer(), obj, "chat")
        return fromChatWire(wire, isDelta = isDelta)
    }

    /** 从 `end` / `archive` / `chat.end` / `chat.send` 应答解出二次确认提示；不需要确认时返回 null。 */
    fun decodeActionConfirm(element: JsonElement?): ActionConfirm? {
        val obj = element as? JsonObject ?: return null
        val confirm =
            HubWireJson.decode(ActionReplyWire.serializer(), obj, "action_reply").confirm
                ?: return null
        if (confirm.title.isEmpty() && confirm.summary.isEmpty()) return null
        return ActionConfirm(
            title = confirm.title,
            summary = confirm.summary,
            button = confirm.button,
        )
    }

    private fun fromStateWire(state: StateWire): HubChatPatch =
        HubChatPatch(
            full = true,
            hasForegroundConvId = true,
            foregroundConvId = state.foregroundConvId,
            conversations = state.conversations.orEmpty().map { fromChatWire(it, isDelta = false) },
        )

    internal fun fromChatWire(wire: ChatWire, isDelta: Boolean): HubChatState {
        val composer = wire.composer.valueOrNull()
        val convState = toConvState(wire, composer)
        val problem = wire.problem.ifEmpty { null } ?: wire.linkProblem.ifEmpty { null }
        return HubChatState(
            convId = wire.convId,
            backend = wire.backend,
            opening = wire.opening,
            connected = wire.connected,
            problem = problem,
            handing = wire.handing,
            handoffProblem = wire.handoffProblem.ifEmpty { null },
            state = convState,
            itemChanges = toItemChanges(wire.items, wire.key),
            omittedFields = if (isDelta) detectOmittedFields(wire) else emptySet(),
            parked = wire.parked,
            off = wire.off,
            backgroundMissing = wire.background == null,
        )
    }

    private fun detectOmittedFields(wire: ChatWire): Set<ChatOmittedField> =
        EnumSet.noneOf(ChatOmittedField::class.java).apply {
            if (wire.commands.isAbsent) add(ChatOmittedField.Commands)
            if (wire.composer.isAbsent) add(ChatOmittedField.Composer)
            if (wire.configOptions.isAbsent) add(ChatOmittedField.ConfigOptions)
            if (wire.tasks.isAbsent) add(ChatOmittedField.Tasks)
            if (wire.todos.isAbsent) add(ChatOmittedField.Todos)
            if (wire.artifacts.isAbsent) add(ChatOmittedField.Artifacts)
            if (wire.swarm.isAbsent) add(ChatOmittedField.Swarm)
            if (wire.agentTree.isAbsent) add(ChatOmittedField.AgentTree)
            if (wire.workflows.isAbsent) add(ChatOmittedField.Workflows)
            if (wire.crewRecords.isAbsent) add(ChatOmittedField.CrewRecords)
            if (wire.swarmCrew.isAbsent) add(ChatOmittedField.SwarmCrew)
            if (wire.prompts.isAbsent) add(ChatOmittedField.Prompts)
            if (wire.rawQueued.isAbsent) add(ChatOmittedField.RawQueued)
        }

    fun decodePrompts(array: JsonArray?): List<UserPrompt> =
        array.orEmpty().filterIsInstance<JsonObject>().mapNotNull(::userPromptOf)

    fun decodeEventPrompts(event: HubEvent): List<UserPrompt> =
        decodePrompts(event.raw["prompts"] as? JsonArray)

    fun decodeEventPayload(event: HubEvent): JsonObject? = event.raw["payload"] as? JsonObject

    fun decodeBackgroundInfo(obj: JsonObject): HubBackgroundInfo? {
        val wire = HubWireJson.decode(BackgroundInfoWire.serializer(), obj, "background_info")
        val convId = wire.convId.takeIf { it.isNotEmpty() } ?: return null
        return HubBackgroundInfo(
            convId = convId,
            backend = wire.backend,
            sessionId = wire.sessionId.ifEmpty { null },
            key = wire.key,
            title = wire.title,
            cwd = wire.cwd,
            harness = Harnesses.resolveOrDefault(wire.harness),
            busy = wire.busy,
            prompts = wire.prompts.orEmpty().mapNotNull(::userPromptOf),
        )
    }

    private fun toConvState(wire: ChatWire, composer: ComposerWire?): ConvState {
        val mode = toMode(wire.convMode, composer)
        val composerModel = toComposerModel(composer?.model)
        val model = wire.chosenModel.ifEmpty { null }
        return ConvState(
            key = wire.key,
            session = wire.session.ifEmpty { null },
            title = wire.title,
            cwd = wire.cwd,
            process = wire.process,
            canEnd = wire.canEnd,
            busy = wire.busy,
            status = wire.status,
            turnActivity = wire.turnActivity?.let(::toTurnActivity),
            blocked = wire.blocked,
            occupant = wire.occupant?.let(Occupant::of),
            handoff = wire.handoff?.let(HandoffCard::of),
            loadingHistory = wire.loadingHistory,
            earlier = wire.earlier,
            earlierLoading = wire.earlierLoading,
            todos = toTodos(wire.todos.valueOrNull()),
            tasks = toTasks(wire.tasks.valueOrNull()),
            queued = toQueued(wire, composer),
            steering = composer?.steering == true,
            prompts = wire.prompts.valueOrNull().orEmpty().mapNotNull(::userPromptOf),
            recalled = wire.recalled?.let(::toConvMessage),
            model = model,
            reportedModel = wire.model.ifEmpty { null },
            effort = composer?.effort?.ifEmpty { null },
            appliedEffort = composer?.appliedEffort?.ifEmpty { null },
            mode = mode,
            modeLabel = composer?.modeLabel.orEmpty(),
            modes = toChoicePairs(composer?.modes),
            permissions =
                composer?.permissions.orEmpty().map {
                    ComposerPermission(
                        it.key,
                        it.name,
                        it.value,
                        it.label,
                        toChoicePairs(it.choices),
                    )
                },
            allowAll = composer?.allowAll?.let(::toAllowAll),
            commands = toCommands(wire.commands.valueOrNull()),
            composerModel = composerModel,
            effortLevels = composer?.effortLevels,
            effortModes = toChoicePairs(composer?.effortModes),
            speed = composer?.speed?.let(::toSpeed) ?: ComposerSpeed(),
            usage = toUsageView(composer?.usage),
            canSwitchHarness = wire.canSwitchHarness,
            canEditLaunch = composer?.canEditLaunch == true,
            stopReason = wire.stopReason,
            configOptions = toConfigOptions(wire.configOptions.valueOrNull()),
            lastActivity = wire.lastActivity,
            harness = Harnesses.resolveOrDefault(wire.harness),
            agent = composer?.agent?.ifEmpty { null },
            extraDirs = composer?.extraDirs.orEmpty(),
            sandbox = composer?.sandbox == true,
            artifacts = toArtifacts(wire.artifacts.valueOrNull()),
            swarm = wire.swarm.valueOrNull()?.let(::decodeSwarm),
            agentTree = wire.agentTree.valueOrNull()?.let(HubAgentTreeDecoder::decodeChatAgentTree),
            workflows = wire.workflows.valueOrNull().orEmpty(),
            crewRecords = wire.crewRecords.valueOrNull().orEmpty(),
            swarmCrew = wire.swarmCrew.valueOrNull(),
            activeTasks = wire.activeTasks,
            hasAgentControl = wire.agentControl.isNotEmpty(),
            stoppableSubagents = wire.stoppableSubagents.orEmpty().toSet(),
            background = wire.background?.let(::toBackgroundStatus) ?: BackgroundStatus(),
            untitled = wire.untitled,
            taskOutputRev = wire.taskOutputRev,
            subagentRev = wire.subagentRev,
            swarmBoardRev = wire.swarmBoardRev,
            agentTreeBoardRev = wire.agentTreeBoardRev,
            workflowRev = wire.workflowRev,
            sessionLink = wire.sessionLink,
            nextSuggestion = wire.nextSuggestion,
        )
    }

    private fun toBackgroundStatus(wire: BackgroundStatusWire): BackgroundStatus =
        BackgroundStatus(
            active = wire.active,
            running = wire.running,
            total = wire.total,
            rest = wire.rest,
            hasEntries = wire.hasEntries,
            agentsOnly = wire.agentsOnly,
            tone = wire.tone,
            activity = wire.activity,
            order = wire.order,
            extra = wire.extra,
        )

    private fun toTurnActivity(wire: TurnActivityWire): TurnActivity? =
        if (wire.kind.isEmpty() && wire.text.isEmpty()) null
        else
            TurnActivity(
                kind = wire.kind,
                prominent = wire.prominent,
                text = wire.text,
                queueNote = wire.queueNote,
                startedAt = wire.startedAt,
                workRow = wire.workRow,
                target = wire.target,
            )

    private fun toConfigOptions(list: List<ConfigOptionWire>?): List<ConfigOption> =
        list.orEmpty().mapNotNull { opt ->
            val id = opt.id.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
            ConfigOption(
                id = id,
                category = opt.category,
                name = opt.name,
                description = opt.description,
                type = opt.type,
                currentValue = opt.currentValue,
                options =
                    opt.options.orEmpty().mapNotNull { choice ->
                        val value =
                            choice.value.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
                        ConfigOptionChoice(
                            value = value,
                            name = choice.name.ifEmpty { value },
                            description = choice.description,
                            group = choice.group,
                        )
                    },
            )
        }

    private fun toUsageView(wire: ComposerUsageWire?): UsageView {
        if (wire == null) return UsageView()
        return UsageView(
            fraction = wire.fraction,
            level = ContextLevel.of(wire.level),
            context = wire.context,
            contextKnown = wire.contextKnown,
            contextEstimated = wire.contextEstimated,
            compactions = wire.compactions,
            model = wire.model,
            appliedEffort = wire.appliedEffort,
            showTotals = wire.showTotals,
            showCacheRead = wire.showCacheRead,
            showCacheWrite = wire.showCacheWrite,
            cacheHitRate = wire.cacheHitRate,
            input = wire.input,
            cacheRead = wire.cacheRead,
            cacheWrite = wire.cacheWrite,
            output = wire.output,
            thoughtTokens = wire.thoughtTokens,
            totalThoughtTokens = wire.totalThoughtTokens,
            cost = wire.cost,
            ttft = wire.ttft,
            speed = wire.speed,
            costPartial = wire.costPartial,
            earlier = wire.earlier,
            turnCount = wire.turnCount,
            turns = wire.turns.orEmpty().map(::toUsageTurnView),
            background = wire.background?.let(::toBackgroundUsageView),
            turnStats = wire.turnStats.orEmpty(),
        )
    }

    private fun toBackgroundUsageView(wire: ComposerBackgroundUsageWire): BackgroundUsageView =
        BackgroundUsageView(
            cost = wire.cost,
            detail = wire.detail,
            thoughtTokens = wire.thoughtTokens,
        )

    private fun toUsageTurnView(wire: ComposerTurnWire): UsageTurnView =
        UsageTurnView(
            n = wire.n,
            turnId = wire.turnId,
            inFlight = wire.inFlight,
            duration = wire.duration,
            ttft = wire.ttft,
            speed = wire.speed,
            cost = wire.cost,
            detail = wire.detail,
            thoughtTokens = wire.thoughtTokens,
            cacheDrop = wire.cacheDrop,
        )

    private fun toAllowAll(wire: AllowAllWire): AllowAll =
        AllowAll(on = wire.on, locked = wire.locked)

    private fun toSpeed(wire: ComposerSpeedWire): ComposerSpeed =
        ComposerSpeed(wire.active, toChoicePairs(wire.choices))

    private fun toComposerModel(menu: ComposerModelMenuWire?): ComposerModelMenu {
        if (menu == null) return ComposerModelMenu()
        return ComposerModelMenu(
            available = menu.available,
            canOpen = menu.canOpen,
            chosen = menu.chosen,
            chosenName = menu.chosenName,
            iconKey = menu.iconKey,
            iconSymbol = menu.iconSymbol,
            orchestrators = toModelChoices(menu.orchestrators),
            latest = toModelChoices(menu.latest),
            older = toModelChoices(menu.older),
        )
    }

    private fun toModelChoices(list: List<ComposerChoiceWire>?): List<ComposerModelChoice> =
        list.orEmpty().mapNotNull { choice ->
            val value = choice.value.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
            ComposerModelChoice(value = value, name = choice.name.ifEmpty { value })
        }

    private fun toMode(rawMode: ConvModeWire?, composer: ComposerWire?): ConvMode {
        val user = rawMode?.user.orEmpty()
        val process = rawMode?.process.orEmpty()
        val shown =
            composer?.mode.orEmpty().ifEmpty {
                user.ifEmpty { rawMode?.shown.orEmpty().ifEmpty { process } }
            }
        return ConvMode(
            user = user,
            process = process,
            shown = shown,
            native = rawMode?.native.orEmpty(),
        )
    }

    private fun toChoicePairs(list: List<ComposerChoiceWire>?): List<Pair<String, String>> =
        list.orEmpty().mapNotNull { choice ->
            choice.value.takeIf { it.isNotEmpty() }?.let { it to choice.name }
        }

    private fun toItemChanges(list: List<ItemsChangeWire>?, coreKey: String): List<ItemsChange> =
        list.orEmpty().map { change ->
            val stepPatch = change.stepPatch?.let { toStepPatch(it, coreKey) }
            val append = change.append?.let(::toItemAppend)
            ItemsChange(
                full = change.full,
                at = change.at,
                remove = change.remove,
                items =
                    if (stepPatch != null || append != null) emptyList()
                    else change.items.orEmpty().map { chatItemOf(it, coreKey) },
                append = append,
                stepPatch = stepPatch,
            )
        }

    private fun toStepPatch(wire: StepPatchWire, coreKey: String): StepPatch {
        val id =
            wire.id?.takeIf { it.isNotEmpty() }
                ?: throw HubFormatException("items[].step_patch.id", "a non-empty string")
        val updates =
            wire.updates.orEmpty().map { u ->
                if (u.index < 0)
                    throw HubFormatException(
                        "items[].step_patch.updates[].index",
                        "non-negative int",
                    )
                val obj =
                    u.step
                        ?: throw HubFormatException(
                            "items[].step_patch.updates[].step",
                            "an object",
                        )
                val step =
                    workStepOf(obj, coreKey)
                        ?: throw HubFormatException(
                            "items[].step_patch.updates[].step",
                            "valid work step",
                        )
                StepPatchUpdate(u.index, step)
            }
        val append =
            wire.append.orEmpty().map { obj ->
                workStepOf(obj, coreKey)
                    ?: throw HubFormatException("items[].step_patch.append[]", "valid work step")
            }
        return StepPatch(id = id, updates = updates, append = append)
    }

    private fun toItemAppend(wire: ItemAppendWire): ItemAppend {
        val id =
            wire.id?.takeIf { it.isNotEmpty() }
                ?: throw HubFormatException("items[].append.id", "a non-empty string")
        val text = wire.text ?: throw HubFormatException("items[].append.text", "a string")
        return ItemAppend(id = id, stepId = wire.stepId, text = text, preview = wire.preview)
    }

    private fun toTodos(list: List<TodoWire>?): TodoList? =
        list
            .orEmpty()
            .map { todo ->
                TodoEntry(
                    key = todo.key,
                    content = todo.content,
                    activeForm = todo.activeForm,
                    status = TodoStatus.of(todo.status),
                    priority = todo.priority,
                )
            }
            .ifEmpty { null }
            ?.let(::TodoList)

    private fun toTasks(list: List<JsonObject>?): List<BackgroundTask> =
        list.orEmpty().map(::backgroundTaskOf)

    private fun toQueued(wire: ChatWire, composer: ComposerWire?): List<ConvMessage> {
        val raw = wire.rawQueued.valueOrNull()
        if (raw != null) return raw.map(::toConvMessage)
        if (wire.rawQueued.isPresent) return emptyList()
        return composer?.queued.orEmpty().map {
            ConvMessage(
                uuid = it.uuid,
                text = it.preview,
                waitMode = it.waitMode,
                canCancel = it.canCancel != false,
            )
        }
    }

    private fun toConvMessage(wire: ConvMessageWire): ConvMessage =
        ConvMessage(
            uuid = wire.uuid,
            text = wire.text,
            images =
                wire.images.orEmpty().map {
                    ConvImage(mediaType = it.mediaType, data = it.data, original = it.original)
                },
            files = wire.files.orEmpty(),
            waitMode = wire.waitMode,
            canCancel = wire.canCancel != false,
        )

    internal fun toCommands(list: List<SlashCommandWire>?): List<SlashCommand> =
        list.orEmpty().mapNotNull { cmd ->
            val name = cmd.name?.takeIf(String::isNotEmpty) ?: return@mapNotNull null
            SlashCommand(
                name = name,
                description = cmd.description,
                argumentHint = cmd.argumentHint,
                kind = cmd.kind,
            )
        }

    private fun toArtifacts(list: List<JsonObject>?): List<ArtifactInfo> =
        list.orEmpty().map(::artifactInfoOf)

    private fun decodeSwarm(obj: JsonObject): SwarmState = HubSwarmDecoder.decodeSwarmState(obj)

    fun decodeSwarmPage(obj: JsonObject): SwarmPage = HubSwarmDecoder.decodeSwarmPage(obj)

    fun decodeSwarmEarlier(obj: JsonObject): SwarmEarlierReply =
        HubSwarmDecoder.decodeSwarmEarlier(obj)

    fun decodeAgentTreePage(obj: JsonObject): AgentTreePage =
        HubAgentTreeDecoder.decodeAgentTreePage(obj)

    fun decodeWorkflowPage(obj: JsonObject): WorkflowPage {
        val rest = HubWireJson.decode(WorkflowPageRest.serializer(), obj, "workflow")
        return WorkflowPage(
            run = HubWireJson.decode(WorkflowRun.serializer(), obj, "workflow"),
            loaded = rest.loaded,
            groups = rest.groups,
        )
    }

    fun decodeAgentTreeMessageContent(obj: JsonObject): AgentTreeMessageContent =
        HubAgentTreeDecoder.decodeAgentTreeMessageContent(obj)

    fun decodeElicitProblems(result: JsonObject?): Map<String, String> {
        val problems = result?.get("problems") as? JsonObject ?: return emptyMap()
        return problems.entries
            .mapNotNull { (k, v) ->
                if (v is JsonNull) null else (k to v.toString().trim('"'))
            }
            .toMap()
    }
}
