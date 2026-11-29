package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.ChatUsage
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ModelOption
import com.dzshzx.zeta.core.Occupant
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.core.chatItemOf
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.ConvView
import com.dzshzx.zeta.core.conv.ItemsChange
import com.dzshzx.zeta.core.conv.SwarmMember
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.conv.artifactInfoOf
import com.dzshzx.zeta.core.conv.backgroundTaskOf
import com.dzshzx.zeta.core.conv.chatUsageOf
import com.dzshzx.zeta.core.conv.convMessageOf
import com.dzshzx.zeta.core.conv.userPromptOf
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.int
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.long
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.str
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.stringList
import com.dzshzx.zeta.core.modelOption
import com.dzshzx.zeta.core.parseSlashCommands
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject

/** 从 `zeta-hub` 的 `state.snapshot` 或 `state.delta` 解码出的对话投影补丁。 */
internal data class HubChatPatch(
    val full: Boolean,
    val hasChat: Boolean,
    val chat: HubChatState? = null,
)

/** 解码自 `hub/mobile.Chat` 的单次对话状态投射。 */
internal data class HubChatState(
    val convId: String,
    val backend: String,
    val opening: Boolean,
    val connected: Boolean,
    val problem: String?,
    val handing: Boolean,
    val handoffProblem: String?,
    val failed: String?,
    val state: ConvState,
    val itemChanges: List<ItemsChange>,
) {
    /** 将增量 [itemChanges] 合并到上一次的 [previousItems]，返回最新完整条目列表。 */
    fun mergeItems(previousItems: List<ChatItem>): List<ChatItem> {
        var current = previousItems
        for (change in itemChanges) {
            current =
                if (change.full) change.items
                else change.applyTo(current) ?: applyClamped(current, change)
        }
        return current
    }

    /** 构造用于 [com.dzshzx.zeta.core.Conversation.mirror] 的 [ConvView]。 */
    fun toConvView(previousItems: List<ChatItem>): ConvView =
        ConvView(
            state = state,
            items = mergeItems(previousItems),
            connected = connected,
            problem = problem,
        )

    private fun applyClamped(list: List<ChatItem>, change: ItemsChange): List<ChatItem> {
        val at = change.at.coerceIn(0, list.size)
        val end = (at + change.remove.coerceAtLeast(0)).coerceAtMost(list.size)
        return buildList(list.size - (end - at) + change.items.size) {
            addAll(list.subList(0, at))
            addAll(change.items)
            addAll(list.subList(end, list.size))
        }
    }
}

/** 从 `bg.open_and_send` / `bg.list` 解码出的后台活跃对话快照。 */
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
    fun decodeSnapshot(snapshot: JsonObject): HubChatPatch {
        val chatObj = snapshot["chat"] as? JsonObject
        return HubChatPatch(
            full = true,
            hasChat = true,
            chat = chatObj?.let(::decodeChat),
        )
    }

    fun decodeDelta(delta: HubDelta): HubChatPatch {
        if (delta.full && delta.state != null) return decodeSnapshot(delta.state)
        val raw = delta.raw
        if ("chat" !in raw) return HubChatPatch(full = false, hasChat = false)
        val chatObj = raw["chat"] as? JsonObject
        return HubChatPatch(
            full = false,
            hasChat = true,
            chat = chatObj?.let(::decodeChat),
        )
    }

    fun decodeChat(obj: JsonObject): HubChatState {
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
            failed = obj.str("failed")?.takeIf { it.isNotEmpty() },
            state = convState,
            itemChanges = decodeItemChanges(obj["items"] as? JsonArray, coreKey),
        )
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

    fun decodeBackgroundList(array: JsonArray?): List<HubBackgroundInfo> =
        array.orEmpty().filterIsInstance<JsonObject>().mapNotNull(::decodeBackgroundInfo)

    private fun decodeConvState(
        obj: JsonObject,
        composer: JsonObject?,
        coreKey: String,
    ): ConvState {
        val mode = decodeMode(obj["conv_mode"] as? JsonObject, composer)
        val model =
            obj.str("chosen_model")?.takeIf { it.isNotEmpty() }
                ?: composer?.let { decodeChosenModel(it) }
        val effort = composer?.str("effort")?.takeIf { it.isNotEmpty() }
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
            commands = decodeCommands(obj["commands"] as? JsonArray),
            models = decodeModels(obj["models"] as? JsonArray),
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
        )
    }

    private fun decodeChosenModel(composer: JsonObject): String? {
        val menu = composer["model"] as? JsonObject ?: return null
        return menu.str("chosen")?.takeIf { it.isNotEmpty() }
    }

    private fun decodeMode(rawMode: JsonObject?, composer: JsonObject?): ConvMode {
        val user = rawMode?.str("user").orEmpty()
        val process = rawMode?.str("process").orEmpty()
        val shown = composer?.str("mode").orEmpty().ifEmpty { user.ifEmpty { process } }
        return ConvMode(user = user, process = process, shown = shown)
    }

    private fun decodeItemChanges(array: JsonArray?, coreKey: String): List<ItemsChange> =
        array.orEmpty().filterIsInstance<JsonObject>().map { change ->
            val items =
                (change["items"] as? JsonArray).orEmpty().filterIsInstance<JsonObject>().map {
                    chatItemOf(it, coreKey)
                }
            ItemsChange(
                full = change.flag("full"),
                at = change.int("at") ?: 0,
                remove = change.int("remove") ?: 0,
                items = items,
            )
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

    private fun decodeModels(array: JsonArray?): List<ModelOption> =
        array.orEmpty().filterIsInstance<JsonObject>().mapNotNull(::modelOption)

    private fun decodeArtifacts(array: JsonArray?): List<ArtifactInfo> =
        array.orEmpty().filterIsInstance<JsonObject>().map(::artifactInfoOf)

    private fun decodeSwarm(obj: JsonObject): SwarmState =
        SwarmState(
            title = obj.str("title").orEmpty(),
            members =
                (obj["members"] as? JsonArray).orEmpty().filterIsInstance<JsonObject>().map { m ->
                    SwarmMember(
                        name = m.str("name").orEmpty(),
                        model = m.str("model").orEmpty(),
                        role = m.str("role").orEmpty(),
                        status = m.str("status").orEmpty(),
                        conversationId = m.str("conversationId").orEmpty(),
                    )
                },
        )

    fun decodeElicitProblems(result: JsonObject?): Map<String, String> {
        val problems = result?.get("problems") as? JsonObject ?: return emptyMap()
        return problems.entries
            .mapNotNull { (k, v) ->
                if (v is JsonNull) null else (k to v.toString().trim('"'))
            }
            .toMap()
    }
}
