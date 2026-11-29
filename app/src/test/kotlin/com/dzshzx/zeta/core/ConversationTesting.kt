package com.dzshzx.zeta.core

import android.os.Looper
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ConvImage
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.ConvView
import com.dzshzx.zeta.core.conv.ItemsChange
import com.dzshzx.zeta.core.conv.convTurnOf
import com.dzshzx.zeta.core.conv.mergeState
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
 * 假的核心中枢桥接：装到 hub 上以后，对话操作与 `callCore` 请求都记在 [calls] 里，按 [respond] 应答； 测试用 [push] / [state]
 * 喂协议推送，[drop] / [reconnect] 模拟断线重连。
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
            "conv.state" -> {
                val base = if (o.bool("full") == true) ConvState() else prev.state
                val next = prev.copy(state = mergeState(base, o), connected = true, problem = null)
                views[convId] = next
                main.post { conv.mirror(next) }
            }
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
                val next = prev.copy(items = items, connected = true, problem = null)
                views[convId] = next
                main.post { conv.mirror(next) }
            }
            "conv.turn" -> {
                val turn = convTurnOf(o)
                if (turn.finished) {
                    val stopped = turn.outcome == com.dzshzx.zeta.core.conv.ConvTurn.Outcome.Stopped
                    main.post {
                        conv.applyHubTurnEnding(turn.text)
                        conv.applyHubTurnFinished(stopped = stopped, text = turn.text, answer = "")
                    }
                }
            }
        }
    }

    /** 推一份对话 [conv] 的状态变化（conv.state，[fields] 是 JSON 对象里的几项）。 */
    fun state(conv: String, fields: String) =
        push("""{"type":"conv.state","conv":"$conv",$fields}""")

    /** 连接断了。 */
    fun drop(why: String = "连接断了") {
        for ((id, conv) in convs) {
            val next = (views[id] ?: conv.view).copy(connected = false, problem = why)
            views[id] = next
            main.post { conv.mirror(next) }
        }
    }

    /** 重新连上。 */
    fun reconnect() {
        for ((id, conv) in convs) {
            openInternal(
                conversation = conv,
                convId = id,
                sessionId = conv.sessionId,
                file = null,
                cwd = conv.cwd,
                title = conv.title,
                harness = conv.harness,
            )
        }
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

    /** 默认的应答（都答 null）：conv.open 先推整份的状态和条目；conv.model、conv.effort、conv.mode 像核心那样先推改了的那一项。 */
    fun defaultReply(call: Call): String? {
        val value = call.params["value"]?.toString() ?: "null"
        when (call.method) {
            "conv.open" -> opened(call)
            "conv.harness" -> push(stateOf(call, """"harness":$value"""))
            "conv.model" -> push(stateOf(call, """"model":$value"""))
            "conv.effort" -> push(stateOf(call, """"effort":$value"""))
            "conv.mode" ->
                push(stateOf(call, """"mode":{"user":$value,"process":"","shown":$value}"""))
        }
        return null
    }

    private fun stateOf(call: Call, fields: String) =
        """{"type":"conv.state","conv":"${call.conv}",$fields}"""

    private fun opened(call: Call) {
        val session = call.str("session") ?: newSession
        val harness =
            call.str("harness") ?: call.params.obj("choices")?.str("harness") ?: Harnesses.CLAUDE
        keys++
        val sessionField = session?.let { ",\"session\":\"$it\"" }.orEmpty()
        push(
            """{"type":"conv.state","conv":"${call.conv}","full":true,"key":"c$keys"$sessionField,""" +
                """"harness":"$harness","cwd":"${call.str("cwd").orEmpty()}","title":"${call.str("title").orEmpty()}"}""",
        )
        push(
            """{"type":"conv.items","conv":"${call.conv}","full":true,"at":0,"remove":0,"items":[]}""",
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
    ) {
        val id = idOf(conversation)
        openInternal(conversation, id, null, null, cwd, "", harness)
    }

    override fun fork(child: Conversation, last: String) {
        val childId = idOf(child)
        val sourceId = convs.keys.firstOrNull { it != childId } ?: childId
        runCatching {
            dispatch(
                "conv.fork",
                buildJsonObject {
                    put("conv", sourceId)
                    put("last", last)
                },
            )
        }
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
        mode: String?,
        rules: JsonObject?,
        onFailed: (String) -> Unit,
        onDone: () -> Unit,
    ) {
        val id = ensureOpen(conversation)
        val params = buildJsonObject {
            put("conv", id)
            put("text", text)
            if (mode != null) put("mode", mode)
            if (rules != null) put("rules", rules)
            if (files.isNotEmpty()) put("files", JsonArray(files.map(::JsonPrimitive)))
        }
        val prev = views[id] ?: conversation.view
        val next = prev.copy(state = prev.state.copy(busy = true), connected = true)
        views[id] = next
        conversation.mirror(next)
        runCatching { dispatch("conv.send", params) }
            .onFailure { onFailed(it.message ?: "send failed") }
        onDone()
    }

    override fun openBackgroundAndSend(
        conversation: Conversation,
        spec: HubBackgroundSendSpec,
        onDone: (convId: String?, error: String?) -> Unit,
    ) {
        val id = idOf(conversation)
        openInternal(
            conversation,
            id,
            spec.sessionId,
            spec.file,
            spec.cwd,
            spec.title,
            spec.harness,
        )
        send(
            conversation = conversation,
            text = spec.text,
            images = emptyList(),
            files = emptyList(),
            mode = spec.mode,
            rules = spec.rules,
            onFailed = { onDone(null, it) },
            onDone = { onDone(id, null) },
        )
    }

    override fun sendBackground(
        conversation: Conversation,
        text: String,
        mode: String?,
        rules: JsonObject?,
        unattended: HubUnattendedSpec?,
        onDone: (String?) -> Unit,
    ) {
        send(
            conversation = conversation,
            text = text,
            images = emptyList(),
            files = emptyList(),
            mode = mode,
            rules = rules,
            onFailed = { onDone(it) },
            onDone = { onDone(null) },
        )
    }

    override fun prepare(conversation: Conversation) {
        val id = ensureOpen(conversation)
        runCatching { dispatch("conv.prepare", buildJsonObject { put("conv", id) }) }
    }

    override fun interrupt(conversation: Conversation) {
        val id = ensureOpen(conversation)
        runCatching { dispatch("conv.interrupt", buildJsonObject { put("conv", id) }) }
    }

    override fun leaveBackground(conversation: Conversation) {
        val id = synchronized(ids) { ids[conversation] } ?: return
        runCatching { dispatch("conv.close", buildJsonObject { put("conv", id) }) }
    }

    override fun steer(conversation: Conversation) {
        val id = ensureOpen(conversation)
        runCatching { dispatch("conv.steer", buildJsonObject { put("conv", id) }) }
    }

    override fun cancelQueued(conversation: Conversation, uuid: String, recall: Boolean) {
        val id = ensureOpen(conversation)
        runCatching {
            dispatch(
                "conv.cancel",
                buildJsonObject {
                    put("conv", id)
                    put("uuid", uuid)
                    put("recall", recall)
                },
            )
        }
    }

    override fun compact(conversation: Conversation) {
        val id = ensureOpen(conversation)
        runCatching { dispatch("conv.compact", buildJsonObject { put("conv", id) }) }
    }

    override fun takeRecalled(conversation: Conversation): ConvMessage? = null

    override fun answer(conversation: Conversation, requestId: String, reply: PermissionReply) {
        val id = ensureOpen(conversation)
        runCatching {
            dispatch(
                "conv.answer",
                buildJsonObject {
                    put("conv", id)
                    put("request_id", requestId)
                    put("reply", replyJson(reply))
                },
            )
        }
    }

    override fun elicit(
        conversation: Conversation,
        requestId: String,
        action: String,
        values: Map<String, List<String>>?,
        onErrors: (Map<String, String>) -> Unit,
    ) {
        val id = ensureOpen(conversation)
        runCatching {
            dispatch(
                "conv.elicit",
                buildJsonObject {
                    put("conv", id)
                    put("id", requestId)
                    put("action", action)
                },
            )
        }
    }

    override fun rewrite(
        conversation: Conversation,
        target: String,
        text: String,
        images: List<ConvImage>,
        files: List<String>,
    ) {
        val id = ensureOpen(conversation)
        runCatching {
            dispatch(
                "conv.rewrite",
                buildJsonObject {
                    put("conv", id)
                    put("target", target)
                    put("text", text)
                },
            )
        }
    }

    override fun drop(conversation: Conversation, target: String) {
        val id = ensureOpen(conversation)
        runCatching {
            dispatch(
                "conv.drop",
                buildJsonObject {
                    put("conv", id)
                    put("target", target)
                },
            )
        }
    }

    override fun codeChanges(
        conversation: Conversation,
        target: String,
        onResult: (CodeRewind.Changes?) -> Unit,
    ) = onResult(null)

    override fun restoreCode(conversation: Conversation, target: String, drop: Boolean) {
        val id = ensureOpen(conversation)
        runCatching {
            dispatch(
                "conv.restore_code",
                buildJsonObject {
                    put("conv", id)
                    put("target", target)
                    put("drop", drop)
                },
            )
        }
    }

    override fun regenerate(conversation: Conversation, target: String, withCode: Boolean) {
        val id = ensureOpen(conversation)
        runCatching {
            dispatch(
                if (withCode) "conv.restore_code" else "conv.regenerate",
                buildJsonObject {
                    put("conv", id)
                    put("target", target)
                    if (withCode) put("resend", true)
                },
            )
        }
    }

    override fun setHarness(conversation: Conversation, value: String) {
        val id = ensureOpen(conversation)
        runCatching {
            dispatch(
                "conv.harness",
                buildJsonObject {
                    put("conv", id)
                    put("value", value)
                },
            )
        }
    }

    override fun setLaunchOptions(
        conversation: Conversation,
        agent: String,
        dirs: List<String>,
        sandbox: Boolean?,
    ) {
        val id = ensureOpen(conversation)
        runCatching {
            dispatch(
                "conv.launch_options",
                buildJsonObject {
                    put("conv", id)
                    put("agent", agent)
                },
            )
        }
    }

    override fun setModel(conversation: Conversation, value: String?) {
        val id = ensureOpen(conversation)
        runCatching {
            dispatch(
                "conv.model",
                buildJsonObject {
                    put("conv", id)
                    if (value != null) put("value", value)
                },
            )
        }
    }

    override fun setEffort(conversation: Conversation, value: String?) {
        val id = ensureOpen(conversation)
        runCatching {
            dispatch(
                "conv.effort",
                buildJsonObject {
                    put("conv", id)
                    if (value != null) put("value", value)
                },
            )
        }
    }

    override fun setMode(conversation: Conversation, value: String?) {
        val id = ensureOpen(conversation)
        runCatching {
            dispatch(
                "conv.mode",
                buildJsonObject {
                    put("conv", id)
                    if (value != null) put("value", value)
                },
            )
        }
    }

    override fun preset(
        conversation: Conversation,
        model: String?,
        effort: String?,
        hint: String?,
    ) {
        val id = ensureOpen(conversation)
        runCatching {
            dispatch(
                "conv.preset",
                buildJsonObject {
                    put("conv", id)
                    if (model != null) put("model", model)
                    if (effort != null) put("effort", effort)
                    if (hint != null) put("hint", hint)
                },
            )
        }
    }

    override fun stopTask(conversation: Conversation, taskId: String) {
        val id = ensureOpen(conversation)
        runCatching {
            dispatch(
                "conv.stop_task",
                buildJsonObject {
                    put("conv", id)
                    put("task_id", taskId)
                },
            )
        }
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
        val id = ensureOpen(conversation)
        val result = runCatching {
            dispatch(
                "conv.earlier",
                buildJsonObject {
                    put("conv", id)
                    put("rest", rest)
                },
            )
        }
        onDone(result.exceptionOrNull())
    }

    override fun handOver(conversation: Conversation) {
        val id = ensureOpen(conversation)
        val reply = runCatching {
            dispatch("conv.handoff", buildJsonObject { put("conv", id) }) as? JsonObject
        }
            .getOrNull()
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

    override fun readArtifact(conversation: Conversation, name: String): ArtifactContent? = null

    override fun syncPhoneConfig() = Unit

    override fun syncLocalEnv(env: LocalEnvSpec) = Unit

    override fun clearLocalEnv() = Unit

    override fun dropDebianConversations() = Unit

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
    ): com.dzshzx.zeta.core.hub.HubModelChoices =
        com.dzshzx.zeta.core.hub.HubModelChoices(
            source = "official",
            models = emptyList(),
            relayModels = emptyList(),
        )

    override fun refreshLocalClaude(backend: String) = Unit

    override fun setLocalClaude(
        backend: String,
        autoCompact: Boolean?,
        compactPercent: Int?,
        clearCompactPercent: Boolean,
        autoTitle: Boolean?,
    ) = Unit

    override fun setDefaultHarness(backend: String, harness: String) = Unit

    override fun trackDefaults(backend: String, harness: String) = Unit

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
