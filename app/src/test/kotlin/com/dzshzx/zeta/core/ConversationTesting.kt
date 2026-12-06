package com.dzshzx.zeta.core

import android.os.Looper
import com.dzshzx.zeta.core.claude.AgySettings
import com.dzshzx.zeta.core.claude.AgySettingsPatch
import com.dzshzx.zeta.core.claude.parseAgySettings
import com.dzshzx.zeta.core.claude.toJsonObject
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ConvImage
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.ConvView
import com.dzshzx.zeta.core.conv.ItemsChange
import com.dzshzx.zeta.core.conv.artifactContentOf
import com.dzshzx.zeta.core.conv.replyJson
import com.dzshzx.zeta.core.hub.ConfigHubBridge
import com.dzshzx.zeta.core.hub.ConversationHubBridge
import com.dzshzx.zeta.core.hub.HubBackgroundSendSpec
import com.dzshzx.zeta.core.hub.HubUnattendedSpec
import com.dzshzx.zeta.core.hub.LocalEnvSpec
import com.dzshzx.zeta.core.hub.SharedFolderSpec
import java.time.Duration
import java.util.IdentityHashMap
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.robolectric.Shadows.shadowOf

/**
 * 摆出核心推来的样子：当前状态经 [change] 改过后照到对话上（[Conversation.mirror]，和真推送走同一条路，hub 一样收到通知）。
 * 不连核心，只看界面、提醒这些怎么跟着变。
 */
internal fun Conversation.core(change: (ConvState) -> ConvState) =
    mirror(view.copy(state = change(view.state), connected = true))

/** 摆出核心推来的条目。 */
internal fun Conversation.coreItems(items: List<ChatItem>) =
    mirror(view.copy(items = items, connected = true))

/**
 * 假的核心中枢桥接：装到 hub 上以后，对话操作与 `callCore` 请求都记在 [calls] 里，按 [respond] 应答； 测试用 [push] / [state] 喂协议推送。
 */
internal class FakeCore : ConversationHubBridge, ConfigHubBridge {
    class Call(val method: String, val params: JsonObject) {
        val conv: String
            get() = (params["conv"] as JsonPrimitive).content

        fun str(key: String): String? = params.str(key)
    }

    val calls = LinkedBlockingQueue<Call>()

    /** 各方法的应答（JSON 文本）；没写的答 null。 */
    @Volatile var respond: (Call) -> String? = { call -> defaultReply(call) }

    /** 新对话打开时核心给的会话号；null 是还没有。 */
    @Volatile var newSession: String? = null

    private val main = MainHandler()
    private var attachedHub: ConversationHub? = null
    private val convs = ConcurrentHashMap<String, Conversation>()
    private val ids = IdentityHashMap<Conversation, String>()
    private val views = ConcurrentHashMap<String, ConvView>()
    private var seq = 0
    private var keys = 0

    /** 装到 [hub] 上：之后它的对话与配置/系统调用都走这里。 */
    fun install(hub: ConversationHub): FakeCore {
        attachedHub = hub
        hub.attachConversationBridge(this)
        hub.attachConfigBridge(this)
        return this
    }

    private fun idOf(conversation: Conversation): String =
        synchronized(ids) {
            ids.getOrPut(conversation) {
                val id = "c${++seq}"
                convs[id] = conversation
                views[id] = conversation.view
                id
            }
        }

    private fun ensureOpen(conversation: Conversation): String {
        val existing = synchronized(ids) { ids[conversation] }
        if (existing != null) return existing
        val id = idOf(conversation)
        openInternal(
            conversation = conversation,
            convId = id,
            sessionId = conversation.sessionId,
            file = null,
            cwd = conversation.cwd,
            title = conversation.title,
            harness = conversation.harness,
        )
        return id
    }

    private fun dispatch(method: String, params: JsonObject): JsonElement? {
        val call = Call(method, params)
        return try {
            respond(call)?.let(Json::parseToJsonElement)
        } finally {
            calls.put(call)
        }
    }

    private fun openInternal(
        conversation: Conversation,
        convId: String,
        sessionId: String?,
        file: String?,
        cwd: String,
        title: String,
        harness: String,
    ) {
        val params = buildJsonObject {
            put("conv", convId)
            if (sessionId != null) put("session", sessionId)
            if (file != null) put("file", file)
            put("cwd", cwd)
            put("title", title)
            put("harness", harness)
        }
        runCatching { dispatch("conv.open", params) }
    }

    /** 推一行（核心推给客户端的消息）。 */
    fun push(json: String) {
        val o = Json.parseToJsonElement(json).jsonObject
        val convId = o.str("conv") ?: return
        val conv = convs[convId] ?: return
        val prev = views[convId] ?: conv.view
        when (o.str("type")) {
            "conv.items" -> {
                val change =
                    ItemsChange(
                        full = o.bool("full") == true,
                        at = o.int("at") ?: 0,
                        remove = o.int("remove") ?: 0,
                        items =
                            o.arr("items").orEmpty().filterIsInstance<JsonObject>().map {
                                chatItemOf(it, convId)
                            },
                    )
                val items =
                    if (change.full) change.items else (change.applyTo(prev.items) ?: prev.items)
                publish(convId, conv, prev.copy(items = items))
            }
            "conv.turn" -> {
                if (o.str("phase") == "finished") {
                    val stopped = o.str("outcome") == "stopped"
                    val text = o.str("text").orEmpty()
                    main.post {
                        conv.applyHubTurnEnding(text)
                        conv.applyHubTurnFinished(stopped = stopped, text = text, answer = "")
                    }
                }
            }
        }
    }

    /** 记下对话 [id] 推来后的样子 [next]（连着、没有问题），投回主线程照到 [conv] 上。 */
    private fun publish(id: String, conv: Conversation, next: ConvView) {
        val shown = next.copy(connected = true, problem = null)
        views[id] = shown
        main.post { conv.mirror(shown) }
    }

    /** 推一份对话 [convId] 的状态变化。 */
    fun state(convId: String, change: (ConvState) -> ConvState) {
        val conv = convs[convId] ?: return
        val prev = views[convId] ?: conv.view
        publish(convId, conv, prev.copy(state = change(prev.state)))
    }

    /** 等下一个 [method] 请求（跳过别的），5 秒内没有就失败。 */
    fun next(method: String): Call {
        val deadline = System.currentTimeMillis() + 5_000
        while (true) {
            val left = deadline - System.currentTimeMillis()
            check(left > 0) { "5 秒内没有 $method" }
            val call = calls.poll(left, TimeUnit.MILLISECONDS) ?: continue
            if (call.method == method) return call
        }
    }

    /**
     * 默认的应答（都答 null）：conv.open
     * 先推整份的状态和条目；conv.harness、conv.model、conv.effort、conv.mode、conv.set_allow_all 像核心那样先推改了的那一项。
     */
    fun defaultReply(call: Call): String? {
        val value = call.str("value")
        when (call.method) {
            "conv.open" -> opened(call)
            "conv.harness" ->
                state(call.conv) {
                    it.copy(
                        harness = Harnesses.normalize(value?.ifEmpty { null }),
                        model = null,
                        effort = null,
                        mode = ConvMode(),
                    )
                }
            "conv.model" -> {
                val chosen =
                    value?.takeUnless { it.isEmpty() || it == Conversation.DEFAULT_MODEL }.orEmpty()
                state(call.conv) { prev ->
                    val menu = prev.composerModel
                    val chosenName =
                        if (chosen.isEmpty()) ""
                        else
                            (menu.orchestrators + menu.latest + menu.older)
                                .firstOrNull { it.value == chosen }
                                ?.name ?: chosen
                    prev.copy(
                        model = value?.ifEmpty { null },
                        composerModel = menu.copy(chosen = chosen, chosenName = chosenName),
                    )
                }
            }
            "conv.effort" -> state(call.conv) { it.copy(effort = value?.ifEmpty { null }) }
            "conv.mode" -> {
                val mode = value.orEmpty()
                state(call.conv) {
                    it.copy(mode = ConvMode(user = mode, process = "", shown = mode))
                }
            }
            "conv.set_allow_all" ->
                state(call.conv) {
                    it.copy(
                        allowAll =
                            AllowAll(on = call.params.bool("allow_all") == true, locked = false),
                    )
                }
        }
        return null
    }

    private var openingBackground = false

    private fun opened(call: Call) {
        val session = call.str("session") ?: newSession
        val harness =
            call.str("harness") ?: call.params.obj("choices")?.str("harness") ?: Harnesses.CLAUDE
        keys++
        val conv = convs[call.conv] ?: return
        val existing = conv.view.state
        publish(
            call.conv,
            conv,
            ConvView(
                state =
                    ConvState(
                        key = "c$keys",
                        session = session?.ifEmpty { null },
                        harness = Harnesses.normalize(harness.ifEmpty { null }),
                        cwd = call.str("cwd").orEmpty(),
                        title = call.str("title").orEmpty(),
                        busy = openingBackground,
                        composerModel = existing.composerModel,
                        effortLevels = existing.effortLevels,
                        usageModelLabel = existing.usageModelLabel,
                    ),
                items = emptyList(),
            ),
        )
    }

    override fun openSession(
        conversation: Conversation,
        backend: String,
        sessionId: String,
        file: String?,
        cwd: String,
        title: String,
        harness: String,
    ) {
        val id = idOf(conversation)
        openInternal(conversation, id, sessionId, file, cwd, title, harness)
    }

    override fun startNew(
        conversation: Conversation,
        backend: String,
        cwd: String,
        harness: String,
        onFailed: () -> Unit,
    ) {
        val id = idOf(conversation)
        openInternal(conversation, id, null, null, cwd, "", harness)
    }

    override fun fork(
        source: Conversation,
        child: Conversation,
        last: String,
        onForked: () -> Unit,
        onFailed: (String) -> Unit,
    ) {
        val sourceId = synchronized(ids) { ids[source] } ?: idOf(source)
        idOf(child)
        runCatching {
            dispatch(
                "conv.fork",
                buildJsonObject {
                    put("conv", sourceId)
                    put("last", last)
                },
            )
        }
            .onSuccess { onForked() }
            .onFailure { err -> onFailed(err.message ?: "fork failed") }
    }

    override fun closeCurrent() {
        val id = attachedHub?.current?.let { synchronized(ids) { ids[it] } } ?: return
        runCatching { dispatch("conv.close", buildJsonObject { put("conv", id) }) }
    }

    override fun endCurrent() {
        val id =
            attachedHub?.current?.let { synchronized(ids) { ids[it] } }
                ?: convs.keys.lastOrNull()
                ?: return
        runCatching { dispatch("conv.end", buildJsonObject { put("conv", id) }) }
    }

    override fun send(
        conversation: Conversation,
        text: String,
        images: List<ConvImage>,
        files: List<String>,
        onFailed: (String) -> Unit,
        onDone: () -> Unit,
    ) =
        dispatchSend(
            conversation = conversation,
            text = text,
            files = files,
            mode = null,
            rules = null,
            onFailed = onFailed,
            onDone = onDone,
            allowAll = false,
        )

    private fun dispatchSend(
        conversation: Conversation,
        text: String,
        files: List<String>,
        mode: String?,
        rules: JsonObject?,
        onFailed: (String) -> Unit,
        onDone: () -> Unit,
        allowAll: Boolean,
    ) {
        val id = ensureOpen(conversation)
        val params = buildJsonObject {
            put("conv", id)
            put("text", text)
            if (mode != null) put("mode", mode)
            if (allowAll) put("allow_all", true)
            if (rules != null) put("rules", rules)
            if (files.isNotEmpty()) put("files", JsonArray(files.map(::JsonPrimitive)))
        }
        val prev = views[id] ?: conversation.view
        val next = prev.copy(state = prev.state.copy(busy = true), connected = true)
        views[id] = next
        conversation.mirror(next)
        runCatching { dispatch("conv.send", params) }
            .fold(
                onSuccess = { onDone() },
                onFailure = { onFailed(it.message ?: "send failed") },
            )
    }

    override fun openBackgroundAndSend(
        conversation: Conversation,
        spec: HubBackgroundSendSpec,
        onDone: (convId: String?, error: String?) -> Unit,
    ) {
        val id = idOf(conversation)
        openingBackground = true
        try {
            openInternal(
                conversation,
                id,
                spec.sessionId,
                spec.file,
                spec.cwd,
                spec.title,
                spec.harness,
            )
        } finally {
            openingBackground = false
        }
        if (spec.model.isNotEmpty() || spec.effort.isNotEmpty() || spec.hint.isNotEmpty()) {
            op(conversation, "conv.preset") {
                if (spec.model.isNotEmpty()) put("model", spec.model)
                if (spec.effort.isNotEmpty()) put("effort", spec.effort)
                if (spec.hint.isNotEmpty()) put("hint", spec.hint)
            }
        }
        dispatchSend(
            conversation = conversation,
            text = spec.text,
            files = emptyList(),
            mode = spec.mode,
            rules = spec.rules,
            onFailed = { onDone(null, it) },
            onDone = { onDone(id, null) },
            allowAll = spec.allowAll,
        )
    }

    override fun sendBackground(
        conversation: Conversation,
        text: String,
        mode: String?,
        rules: JsonObject?,
        unattended: HubUnattendedSpec?,
        allowAll: Boolean,
        onDone: (String?) -> Unit,
    ) {
        dispatchSend(
            conversation = conversation,
            text = text,
            files = emptyList(),
            mode = mode,
            rules = rules,
            onFailed = { onDone(it) },
            onDone = { onDone(null) },
            allowAll = allowAll,
        )
    }

    /** 对话 [conversation] 上的一个操作：没开过就先开，再发 [method]（参数带上 `conv` 和 [extra] 里的几项）。 */
    private fun op(
        conversation: Conversation,
        method: String,
        extra: JsonObjectBuilder.() -> Unit = {},
    ): Result<JsonElement?> {
        val id = ensureOpen(conversation)
        return runCatching {
            dispatch(
                method,
                buildJsonObject {
                    put("conv", id)
                    extra()
                },
            )
        }
    }

    override fun prepare(conversation: Conversation) {
        op(conversation, "conv.prepare")
    }

    override fun interrupt(conversation: Conversation) {
        op(conversation, "conv.interrupt")
    }

    override fun leaveBackground(conversation: Conversation, force: Boolean) {
        val id = synchronized(ids) { ids[conversation] } ?: return
        runCatching { dispatch("conv.close", buildJsonObject { put("conv", id) }) }
    }

    override fun steer(conversation: Conversation) {
        op(conversation, "conv.steer")
    }

    override fun cancelQueued(conversation: Conversation, uuid: String, recall: Boolean) {
        op(conversation, "conv.cancel") {
            put("uuid", uuid)
            put("recall", recall)
        }
    }

    override fun compact(conversation: Conversation) {
        op(conversation, "conv.compact")
    }

    override fun takeRecalled(conversation: Conversation): ConvMessage? = null

    override fun answer(conversation: Conversation, requestId: String, reply: PermissionReply) {
        op(conversation, "conv.answer") {
            put("request_id", requestId)
            put("reply", replyJson(reply))
        }
    }

    override fun elicit(
        conversation: Conversation,
        requestId: String,
        action: String,
        values: Map<String, List<String>>?,
        onErrors: (Map<String, String>) -> Unit,
    ) {
        op(conversation, "conv.elicit") {
            put("id", requestId)
            put("action", action)
        }
    }

    override fun rewrite(
        conversation: Conversation,
        target: String,
        text: String,
        images: List<ConvImage>,
        files: List<String>,
    ) {
        op(conversation, "conv.rewrite") {
            put("target", target)
            put("text", text)
        }
    }

    override fun drop(conversation: Conversation, target: String) {
        op(conversation, "conv.drop") { put("target", target) }
    }

    override fun codeChanges(
        conversation: Conversation,
        target: String,
        onResult: (CodeRewind.Changes?) -> Unit,
    ) = onResult(null)

    /** 中枢的 `tool.detail` 照它答；默认答 null（取不到）。 */
    @Volatile var detail: (String, JsonObject?) -> String? = { _, _ -> null }

    override fun toolDetail(name: String, input: JsonObject?, onResult: (String?) -> Unit) =
        onResult(detail(name, input))

    override fun restoreCode(conversation: Conversation, target: String, drop: Boolean) {
        op(conversation, "conv.restore_code") {
            put("target", target)
            put("drop", drop)
        }
    }

    override fun regenerate(conversation: Conversation, target: String, withCode: Boolean) {
        op(conversation, if (withCode) "conv.restore_code" else "conv.regenerate") {
            put("target", target)
            if (withCode) put("resend", true)
        }
    }

    override fun setHarness(conversation: Conversation, value: String) {
        op(conversation, "conv.harness") { put("value", value) }
    }

    override fun setLaunchOptions(
        conversation: Conversation,
        agent: String,
        dirs: List<String>,
        sandbox: Boolean?,
    ) {
        op(conversation, "conv.launch_options") { put("agent", agent) }
    }

    override fun setModel(conversation: Conversation, value: String?) {
        op(conversation, "conv.model") { if (value != null) put("value", value) }
    }

    override fun setEffort(conversation: Conversation, value: String?) {
        op(conversation, "conv.effort") { if (value != null) put("value", value) }
    }

    override fun setMode(conversation: Conversation, value: String?) {
        op(conversation, "conv.mode") { if (value != null) put("value", value) }
    }

    override fun setAllowAll(conversation: Conversation, on: Boolean) {
        op(conversation, "conv.set_allow_all") { put("allow_all", on) }
    }

    override fun stopTask(conversation: Conversation, taskId: String) {
        op(conversation, "conv.stop_task") { put("task_id", taskId) }
    }

    override fun watchTaskOutput(conversation: Conversation, taskId: String, watching: Boolean) =
        Unit

    override fun watchSubagent(conversation: Conversation, toolUseId: String, watching: Boolean) =
        Unit

    override fun loadEarlier(
        conversation: Conversation,
        rest: Boolean,
        onDone: (Throwable?) -> Unit,
    ) {
        onDone(op(conversation, "conv.earlier") { put("rest", rest) }.exceptionOrNull())
    }

    override fun handOver(conversation: Conversation) {
        val reply = op(conversation, "conv.handoff").getOrNull() as? JsonObject
        val handed = reply?.bool("handed") == true
        val status = reply?.str("status")
        val problem =
            when {
                handed -> null
                status == "stuck" -> "对方进程没有退出，请稍后再试"
                else -> status
            }
        main.post { conversation.handoff.applyHubState(handing = false, problem = problem) }
    }

    override fun convIdOf(conversation: Conversation): String? =
        synchronized(ids) { ids[conversation] }

    override fun fetchFileImage(
        convId: String?,
        path: String,
        subagentId: String,
    ): JsonObject? {
        val params = buildJsonObject {
            put("kind", "file")
            put("path", path)
            if (!convId.isNullOrEmpty()) put("conv_id", convId)
            if (subagentId.isNotEmpty()) put("subagent_id", subagentId)
        }
        return dispatch("image", params) as? JsonObject
    }

    /** 和中枢一样发 `chat.artifact_read`，按 [respond] 的应答读出正文；默认答 null（读不到）。 */
    override fun readArtifact(conversation: Conversation, name: String): ArtifactContent? =
        (op(conversation, "chat.artifact_read") { put("name", name) }.getOrNull() as? JsonObject)
            ?.let(::artifactContentOf)

    override fun syncPhoneConfig() = Unit

    override fun syncLocalEnv(env: LocalEnvSpec) = Unit

    override fun clearLocalEnv() = Unit

    override fun dropDebianConversations(needsDebian: (backend: String) -> Boolean) = Unit

    override fun detachBackend(backend: String) = Unit

    override fun syncSharedFolders(folders: List<SharedFolderSpec>) = Unit

    override fun syncTimeZone(timeZone: String) = Unit

    override fun callCore(
        backend: String,
        method: String,
        params: JsonObject,
        timeoutMs: Long,
    ): JsonElement? = dispatch(method, params)

    override fun fetchModels(
        backend: String,
        harness: String,
    ): com.dzshzx.zeta.core.hub.HubModelChoices {
        val params = buildJsonObject {
            put("backend", backend)
            put("harness", harness)
        }
        val obj = dispatch("claudecfg.models", params) as? JsonObject
        return if (obj != null) com.dzshzx.zeta.core.hub.HubConfigDecoder.decodeModels(obj)
        else
            com.dzshzx.zeta.core.hub.HubModelChoices(
                source = com.dzshzx.zeta.core.hub.HubModelChoices.SOURCE_HARNESS,
                models = emptyList(),
            )
    }

    override fun refreshPrefs() = Unit

    override fun readPrefs(): com.dzshzx.zeta.core.hub.HubPrefs? = null

    override fun readAndSyncPrefs(): com.dzshzx.zeta.core.hub.HubPrefs? = null

    override fun setPrefs(patch: com.dzshzx.zeta.core.hub.HubPrefsPatch) = Unit

    override fun setPrefsSync(patch: com.dzshzx.zeta.core.hub.HubPrefsPatch): Boolean = true

    override fun refreshLocalClaude(backend: String) = Unit

    override fun readLocalClaude(backend: String): com.dzshzx.zeta.core.hub.HubClaudeLocal? = null

    override fun setLocalClaude(
        backend: String,
        autoCompact: Boolean?,
        compactPercent: Int?,
        clearCompactPercent: Boolean,
        autoTitle: Boolean?,
    ) = Unit

    override fun setLocalClaudeSync(
        backend: String,
        autoCompact: Boolean?,
        compactPercent: Int?,
        clearCompactPercent: Boolean,
        autoTitle: Boolean?,
    ): com.dzshzx.zeta.core.hub.HubClaudeLocal? = null

    override fun setDefaultHarness(backend: String, harness: String, ifUnset: Boolean) = Unit

    override fun setDefaultHarnessSync(backend: String, harness: String): Boolean = true

    override fun readAgySettings(backend: String): AgySettings {
        val params = buildJsonObject { put("backend", backend) }
        val obj =
            dispatch("claudecfg.agy.read", params) as? JsonObject
                ?: throw ServeError("claudecfg.agy.read 返回无效")
        return parseAgySettings(obj)
    }

    override fun updateAgySettings(backend: String, patch: AgySettingsPatch): AgySettings {
        val params = buildJsonObject {
            put("backend", backend)
            put("patch", patch.toJsonObject())
        }
        val obj =
            dispatch("claudecfg.agy.update", params) as? JsonObject
                ?: throw ServeError("claudecfg.agy.update 返回无效")
        return parseAgySettings(obj)
    }

    override fun close() = Unit
}

/**
 * Robolectric 测试里等后台线程投回主线程的结果（Handler.post、读会话、跑 helper）。测试线程就是主线程，排队的消息要测试自己执行， Thread.sleep 和
 * Compose 的 waitUntil 都不执行它们：结果晚于上一次执行就一直等不到。这里每轮先执行一遍主线程排队的消息再看 [condition]，[timeoutMs] 毫秒内等不到就失败。
 */
internal fun awaitMain(timeoutMs: Long = 20_000, condition: () -> Boolean) {
    val deadline = System.currentTimeMillis() + timeoutMs
    while (true) {
        shadowOf(Looper.getMainLooper()).idle()
        if (condition()) return
        if (System.currentTimeMillis() > deadline)
            throw AssertionError("等了 ${timeoutMs / 1000} 秒还没等到")
        Thread.sleep(10)
    }
}

/** 同 [awaitMain]，每轮另把主线程的时钟往前拨一点：核心推来的变化要攒一会儿（延后投递）才照到对话上。 */
internal fun awaitCore(timeoutMs: Long = 20_000, condition: () -> Boolean) {
    val deadline = System.currentTimeMillis() + timeoutMs
    while (true) {
        shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(150))
        if (condition()) return
        if (System.currentTimeMillis() > deadline)
            throw AssertionError("等了 ${timeoutMs / 1000} 秒还没等到")
        Thread.sleep(10)
    }
}

/**
 * 每 0.1 秒看一次 [condition]，最多等 [seconds] 秒；等到了返回 true。不执行主线程排队的消息，要等它们用 [awaitMain]。 默认的 60
 * 秒只防卡死：条件一成立就返回，不拿它量快慢，机器忙时也不会误判。
 */
internal fun waitUntil(seconds: Int = 60, condition: () -> Boolean): Boolean {
    repeat(seconds * 10) {
        if (condition()) return true
        Thread.sleep(100)
    }
    return false
}

/**
 * 等名叫 [name] 的线程都结束。被测代码在调用里同步决定要不要起这样一条线程、起了再去做事时，用它确认「什么也没发生」：调用返回后等这些线程收尾，
 * 再看有没有多出的请求或改动，不靠睡一段固定时长。
 */
internal fun joinThreadsNamed(name: String, seconds: Long = 30) {
    Thread.getAllStackTraces().keys.filter { it.name == name }.forEach { it.join(seconds * 1000) }
}
