package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.ChatUsage
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.Occupant
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.core.chatItemOf
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ComposerModelChoice
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.ConvView
import com.dzshzx.zeta.core.conv.ItemAppend
import com.dzshzx.zeta.core.conv.ItemsChange
import com.dzshzx.zeta.core.conv.SwarmEarlierReply
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.conv.allowAllOf
import com.dzshzx.zeta.core.conv.artifactInfoOf
import com.dzshzx.zeta.core.conv.backgroundTaskOf
import com.dzshzx.zeta.core.conv.chatUsageOf
import com.dzshzx.zeta.core.conv.convMessageOf
import com.dzshzx.zeta.core.conv.userPromptOf
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.objectList
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.optArray
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.optObject
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.stringList
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.parseSlashCommands
import com.dzshzx.zeta.core.str
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull

/** 从 `zeta-hub` 的 `state.delta` 解码出的统一活跃对话投影补丁（前台与后台共用 `conversations` 通道）。 */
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
    RawUsage,
    Tasks,
    Todos,
    Artifacts,
    Swarm,
    Prompts,
    RawQueued,
}

/** 解码自 `hub/mobile.Chat` 的单次对话状态投射。 */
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
            usage = keepOrUse(ChatOmittedField.RawUsage, prev.usage, cur.usage),
            tasks = keepOrUse(ChatOmittedField.Tasks, prev.tasks, cur.tasks),
            todos = keepOrUse(ChatOmittedField.Todos, prev.todos, cur.todos),
            artifacts = keepOrUse(ChatOmittedField.Artifacts, prev.artifacts, cur.artifacts),
            swarm = keepOrUse(ChatOmittedField.Swarm, prev.swarm, cur.swarm),
            prompts = keepOrUse(ChatOmittedField.Prompts, prev.prompts, cur.prompts),
            queued = keepOrUse(ChatOmittedField.RawQueued, prev.queued, cur.queued),
        )

    private fun mergeComposerFields(cur: ConvState, prev: ConvState): ConvState =
        cur.copy(
            model = cur.model ?: prev.composerModel.chosen.ifEmpty { null },
            effort = prev.effort,
            effortLevels = prev.effortLevels,
            mode = cur.mode.copy(shown = cur.mode.shown.ifEmpty { prev.mode.shown }),
            modeLabel = prev.modeLabel,
            modes = prev.modes,
            allowAll = prev.allowAll,
            composerModel = prev.composerModel,
            usageModelLabel = prev.usageModelLabel,
            agent = prev.agent,
            extraDirs = prev.extraDirs,
            sandbox = prev.sandbox,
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

/** 从 `bg.open_and_send` 解码出的后台活跃对话快照。 */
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

/** 将 `hub/mobile` 的 `Chat`、`BackgroundInfo` 与 `Event` 负载解码为 Kotlin 对话层数据结构。 */
internal object HubChatDecoder {
    fun decodeSnapshot(snapshot: JsonObject): HubChatPatch =
        HubChatPatch(
            full = true,
            hasForegroundConvId = true,
            foregroundConvId = snapshot.str("foreground_conv_id").orEmpty(),
            conversations = decodeConversations(snapshot, isDelta = false),
        )

    fun decodeDelta(delta: HubDelta): HubChatPatch {
        if (delta.full && delta.state != null) return decodeSnapshot(delta.state)
        val raw = delta.raw
        val hasFg = "foreground_conv_id" in raw
        val fgId = if (hasFg) raw.str("foreground_conv_id").orEmpty() else null
        return HubChatPatch(
            full = false,
            hasForegroundConvId = hasFg,
            foregroundConvId = fgId,
            conversations = decodeConversations(raw, isDelta = true),
            removedConvIds = decodeRemovedConvIds(raw),
        )
    }

    private fun decodeConversations(obj: JsonObject, isDelta: Boolean): List<HubChatState> =
        obj.objectList("conversations").map { decodeChat(it, isDelta = isDelta) }

    private fun decodeRemovedConvIds(obj: JsonObject): List<String> =
        obj.optArray("removed_conv_ids")
            .orEmpty()
            .map {
                (it as? JsonPrimitive)?.contentOrNull
                    ?: throw HubFormatException("removed_conv_ids", "a list of strings")
            }
            .filter { it.isNotEmpty() }

    fun decodeChat(obj: JsonObject, isDelta: Boolean = false): HubChatState {
        val coreKey = obj.str("key").orEmpty()
        val composer = obj["composer"] as? JsonObject
        val convState = decodeConvState(obj, composer, coreKey)
        val problem =
            obj.str("problem")?.takeIf { it.isNotEmpty() }
                ?: obj.str("link_problem")?.takeIf { it.isNotEmpty() }
        return HubChatState(
            convId = obj.str("conv_id").orEmpty(),
            backend = obj.str("backend").orEmpty(),
            opening = obj.flag("opening"),
            connected = obj.flag("connected"),
            problem = problem,
            handing = obj.flag("handing"),
            handoffProblem = obj.str("handoff_problem")?.takeIf { it.isNotEmpty() },
            state = convState,
            itemChanges = decodeItemChanges(obj, coreKey),
            omittedFields = if (isDelta) detectOmittedFields(obj) else emptySet(),
        )
    }

    private val omittableFields =
        listOf(
            "commands" to ChatOmittedField.Commands,
            "composer" to ChatOmittedField.Composer,
            "raw_usage" to ChatOmittedField.RawUsage,
            "tasks" to ChatOmittedField.Tasks,
            "todos" to ChatOmittedField.Todos,
            "artifacts" to ChatOmittedField.Artifacts,
            "swarm" to ChatOmittedField.Swarm,
            "prompts" to ChatOmittedField.Prompts,
            "raw_queued" to ChatOmittedField.RawQueued,
        )

    private fun detectOmittedFields(obj: JsonObject): Set<ChatOmittedField> = buildSet {
        for ((key, field) in omittableFields) {
            if (key !in obj) add(field)
        }
    }

    fun decodePrompts(array: JsonArray?): List<UserPrompt> =
        array.orEmpty().filterIsInstance<JsonObject>().mapNotNull(::userPromptOf)

    fun decodeEventPrompts(event: HubEvent): List<UserPrompt> =
        decodePrompts(event.raw["prompts"] as? JsonArray)

    fun decodeEventPayload(event: HubEvent): JsonObject? = event.raw["payload"] as? JsonObject

    fun decodeBackgroundInfo(obj: JsonObject): HubBackgroundInfo? {
        val convId = obj.str("conv_id")?.takeIf { it.isNotEmpty() } ?: return null
        return HubBackgroundInfo(
            convId = convId,
            backend = obj.str("backend").orEmpty(),
            sessionId = obj.str("session_id")?.takeIf { it.isNotEmpty() },
            key = obj.str("key").orEmpty(),
            title = obj.str("title").orEmpty(),
            cwd = obj.str("cwd").orEmpty(),
            harness = Harnesses.normalize(obj.str("harness")),
            busy = obj.flag("busy"),
            prompts = decodePrompts(obj["prompts"] as? JsonArray),
        )
    }

    private fun decodeConvState(
        obj: JsonObject,
        composer: JsonObject?,
        coreKey: String,
    ): ConvState {
        val mode = decodeMode(obj["conv_mode"] as? JsonObject, composer)
        val composerModel = decodeComposerModel(composer)
        val model =
            obj.str("chosen_model")?.takeIf { it.isNotEmpty() }
                ?: composerModel.chosen.ifEmpty { null }
        val effort = composer?.str("effort")?.takeIf { it.isNotEmpty() }
        val effortLevels = decodeEffortLevels(composer)
        val usageModelLabel = composer?.optObject("usage")?.str("model")?.takeIf { it.isNotEmpty() }
        val agent = composer?.str("agent")?.takeIf { it.isNotEmpty() }
        val extraDirs = composer?.stringList("extra_dirs").orEmpty()
        val sandbox = composer?.flag("sandbox") == true
        val steering = composer?.flag("steering") == true
        return ConvState(
            key = coreKey,
            session = obj.str("session")?.takeIf { it.isNotEmpty() },
            title = obj.str("title").orEmpty(),
            cwd = obj.str("cwd").orEmpty(),
            process = obj.flag("process"),
            busy = obj.flag("busy"),
            status = obj.str("status").orEmpty(),
            blocked = obj.flag("blocked"),
            occupant = (obj["occupant"] as? JsonObject)?.let(Occupant::of),
            loadingHistory = obj.flag("loading_history"),
            earlier = obj.int("earlier") ?: 0,
            earlierLoading = obj.flag("earlier_loading"),
            todos = decodeTodos(obj["todos"] as? JsonArray),
            tasks = decodeTasks(obj["tasks"] as? JsonArray),
            queued = decodeQueued(obj["raw_queued"] as? JsonArray, composer),
            steering = steering,
            prompts = decodePrompts(obj["prompts"] as? JsonArray),
            recalled = (obj["recalled"] as? JsonObject)?.let(::convMessageOf),
            model = model,
            reportedModel = obj.str("model")?.takeIf { it.isNotEmpty() },
            effort = effort,
            mode = mode,
            modeLabel = composer?.str("mode_label").orEmpty(),
            modes = decodeModes(composer),
            allowAll = allowAllOf(composer?.optObject("allow_all")),
            commands = decodeCommands(obj["commands"] as? JsonArray),
            composerModel = composerModel,
            effortLevels = effortLevels,
            usageModelLabel = usageModelLabel,
            usage = (obj["raw_usage"] as? JsonObject)?.let(::chatUsageOf) ?: ChatUsage(),
            canRewind = obj.flag("can_rewind"),
            rewinding = obj.flag("rewinding"),
            lastActivity = obj.long("last_activity") ?: 0L,
            modelFromSession = obj.flag("model_from_session"),
            harness = Harnesses.normalize(obj.str("harness")),
            agent = agent,
            extraDirs = extraDirs,
            sandbox = sandbox,
            artifacts = decodeArtifacts(obj["artifacts"] as? JsonArray),
            swarm = (obj["swarm"] as? JsonObject)?.let(::decodeSwarm),
            sessionLink = obj.str("session_link").orEmpty(),
        )
    }

    private fun decodeComposerModel(composer: JsonObject?): ComposerModelMenu {
        val menu = composer?.optObject("model") ?: return ComposerModelMenu()
        return ComposerModelMenu(
            available = menu.flag("available"),
            canOpen = menu.flag("can_open"),
            harness = menu.flag("harness"),
            chosen = menu.str("chosen").orEmpty(),
            chosenName = menu.str("chosen_name").orEmpty(),
            inUse = menu.str("in_use").orEmpty(),
            inUseDefault = menu.flag("in_use_default"),
            orchestrators = decodeModelChoices(menu, "orchestrators"),
            latest = decodeModelChoices(menu, "latest"),
            older = decodeModelChoices(menu, "older"),
        )
    }

    private fun decodeModelChoices(menu: JsonObject, key: String): List<ComposerModelChoice> =
        menu.objectList(key).mapNotNull { o ->
            val value = o.str("value")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
            ComposerModelChoice(value = value, name = o.str("name").orEmpty().ifEmpty { value })
        }

    private fun decodeEffortLevels(composer: JsonObject?): List<String>? =
        composer?.optArray("effort_levels")?.mapNotNull { (it as? JsonPrimitive)?.contentOrNull }

    private fun decodeMode(rawMode: JsonObject?, composer: JsonObject?): ConvMode {
        val user = rawMode?.str("user").orEmpty()
        val process = rawMode?.str("process").orEmpty()
        val shown = composer?.str("mode").orEmpty().ifEmpty { user.ifEmpty { process } }
        return ConvMode(user = user, process = process, shown = shown)
    }

    /** 输入栏的 `modes`：`[{value, name}]`，名字中枢已按界面语言出好。 */
    private fun decodeModes(composer: JsonObject?): List<Pair<String, String>> =
        composer?.objectList("modes").orEmpty().mapNotNull { o ->
            o.str("value")?.takeIf { it.isNotEmpty() }?.let { it to o.str("name").orEmpty() }
        }

    /**
     * 条目的变化按位置套（[HubChatState.mergeItems]），丢掉一项就整串错位：格式不对的变化或条目不跳过，抛 [HubFormatException]，
     * 由桥记日志、请中枢整份重发。
     */
    private fun decodeItemChanges(chat: JsonObject, coreKey: String): List<ItemsChange> =
        chat.objectList("items").map { change ->
            val appendObj = change.optObject("append")
            val append = appendObj?.let(::decodeItemAppend)
            ItemsChange(
                full = change.flag("full"),
                at = change.int("at") ?: 0,
                remove = change.int("remove") ?: 0,
                items =
                    if (append != null) emptyList()
                    else change.objectList("items").map { chatItemOf(it, coreKey) },
                append = append,
            )
        }

    private fun decodeItemAppend(obj: JsonObject): ItemAppend {
        val id =
            obj.str("id")?.takeIf { it.isNotEmpty() }
                ?: throw HubFormatException("items[].append.id", "a non-empty string")
        val text = obj.str("text") ?: throw HubFormatException("items[].append.text", "a string")
        return ItemAppend(id = id, stepId = obj.str("step_id").orEmpty(), text = text)
    }

    private fun decodeTodos(array: JsonArray?): TodoList? =
        array
            .orEmpty()
            .filterIsInstance<JsonObject>()
            .map { o ->
                TodoEntry(
                    key = o.str("key").orEmpty(),
                    content = o.str("content").orEmpty(),
                    activeForm = o.str("active_form").orEmpty(),
                    status =
                        when (o.str("status")) {
                            "in_progress" -> TodoStatus.InProgress
                            "completed" -> TodoStatus.Completed
                            else -> TodoStatus.Pending
                        },
                )
            }
            .ifEmpty { null }
            ?.let(::TodoList)

    private fun decodeTasks(array: JsonArray?): List<BackgroundTask> =
        array.orEmpty().filterIsInstance<JsonObject>().map(::backgroundTaskOf)

    private fun decodeQueued(rawQueued: JsonArray?, composer: JsonObject?): List<ConvMessage> {
        if (rawQueued != null) {
            return rawQueued.filterIsInstance<JsonObject>().map(::convMessageOf)
        }
        val queuedArr = composer?.get("queued") as? JsonArray ?: return emptyList()
        return queuedArr.filterIsInstance<JsonObject>().map { o ->
            ConvMessage(uuid = o.str("uuid").orEmpty(), text = o.str("preview").orEmpty())
        }
    }

    private fun decodeCommands(array: JsonArray?): List<SlashCommand> =
        array?.let(::parseSlashCommands).orEmpty()

    private fun decodeArtifacts(array: JsonArray?): List<ArtifactInfo> =
        array.orEmpty().filterIsInstance<JsonObject>().map(::artifactInfoOf)

    private fun decodeSwarm(obj: JsonObject): SwarmState = HubSwarmDecoder.decodeSwarmState(obj)

    fun decodeSwarmPage(obj: JsonObject): SwarmPage = HubSwarmDecoder.decodeSwarmPage(obj)

    fun decodeSwarmEarlier(obj: JsonObject): SwarmEarlierReply =
        HubSwarmDecoder.decodeSwarmEarlier(obj)

    fun decodeElicitProblems(result: JsonObject?): Map<String, String> {
        val problems = result?.get("problems") as? JsonObject ?: return emptyMap()
        return problems.entries
            .mapNotNull { (k, v) ->
                if (v is JsonNull) null else (k to v.toString().trim('"'))
            }
            .toMap()
    }
}
