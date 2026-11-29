package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.CodeRewind
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ConvImage
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.McpLogin
import com.dzshzx.zeta.core.conv.McpServer
import com.dzshzx.zeta.core.conv.artifactContentOf
import com.dzshzx.zeta.core.conv.codeChangesOf
import com.dzshzx.zeta.core.conv.convMessageOf
import com.dzshzx.zeta.core.conv.convSubagentOf
import com.dzshzx.zeta.core.conv.mcpLoginOf
import com.dzshzx.zeta.core.conv.mcpServersOf
import com.dzshzx.zeta.core.conv.taskOutputOf
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.i18n.Strings
import java.util.IdentityHashMap
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CountDownLatch
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** Android 对话层与 Go 共用中枢（`zeta-hub`）之间的桥接抽象，便于生产环境接真进程、单测按需替换。 */
interface ConversationHubBridge {
    fun openSession(
        conversation: Conversation,
        backend: String,
        sessionId: String,
        file: String?,
        cwd: String,
        title: String,
        harness: String,
    )

    fun startNew(conversation: Conversation, backend: String, cwd: String, harness: String)

    fun fork(child: Conversation, last: String)

    fun closeCurrent()

    fun endCurrent()

    fun send(
        conversation: Conversation,
        text: String,
        images: List<ConvImage>,
        files: List<String>,
        mode: String?,
        rules: JsonObject?,
        onFailed: (String) -> Unit,
        onDone: () -> Unit,
    )

    fun openBackgroundAndSend(
        conversation: Conversation,
        spec: HubBackgroundSendSpec,
        onDone: (convId: String?, error: String?) -> Unit,
    )

    fun sendBackground(
        conversation: Conversation,
        text: String,
        mode: String?,
        rules: JsonObject?,
        unattended: HubUnattendedSpec?,
        onDone: (String?) -> Unit,
    )

    fun prepare(conversation: Conversation)

    fun interrupt(conversation: Conversation)

    fun leaveBackground(conversation: Conversation)

    fun steer(conversation: Conversation)

    fun cancelQueued(conversation: Conversation, uuid: String, recall: Boolean)

    fun compact(conversation: Conversation)

    fun takeRecalled(conversation: Conversation): ConvMessage?

    fun answer(conversation: Conversation, requestId: String, reply: PermissionReply)

    fun elicit(
        conversation: Conversation,
        requestId: String,
        action: String,
        values: Map<String, List<String>>?,
        onErrors: (Map<String, String>) -> Unit,
    )

    fun rewrite(
        conversation: Conversation,
        target: String,
        text: String,
        images: List<ConvImage>,
        files: List<String>,
    )

    fun drop(conversation: Conversation, target: String)

    fun codeChanges(
        conversation: Conversation,
        target: String,
        onResult: (CodeRewind.Changes?) -> Unit,
    )

    fun restoreCode(conversation: Conversation, target: String, drop: Boolean)

    fun regenerate(conversation: Conversation, target: String, withCode: Boolean)

    fun setHarness(conversation: Conversation, value: String)

    fun setLaunchOptions(
        conversation: Conversation,
        agent: String,
        dirs: List<String>,
        sandbox: Boolean?,
    )

    fun setModel(conversation: Conversation, value: String?)

    fun setEffort(conversation: Conversation, value: String?)

    fun setMode(conversation: Conversation, value: String?)

    fun preset(conversation: Conversation, model: String?, effort: String?, hint: String?)

    fun stopTask(conversation: Conversation, taskId: String)

    fun watchTaskOutput(conversation: Conversation, taskId: String, watching: Boolean)

    fun watchSubagent(conversation: Conversation, toolUseId: String, watching: Boolean)

    fun loadEarlier(conversation: Conversation, rest: Boolean, onDone: (Throwable?) -> Unit)

    fun handOver(conversation: Conversation)

    fun readArtifact(conversation: Conversation, name: String): ArtifactContent?

    fun mcpStatus(conversation: Conversation): List<McpServer> = emptyList()

    fun mcpToggle(conversation: Conversation, name: String, enabled: Boolean): List<McpServer> =
        emptyList()

    fun mcpReconnect(conversation: Conversation, name: String): List<McpServer> = emptyList()

    fun mcpLogout(conversation: Conversation, name: String): List<McpServer> = emptyList()

    fun mcpLogin(conversation: Conversation, name: String): McpLogin = McpLogin("", false)

    fun mcpLoginCallback(
        conversation: Conversation,
        name: String,
        callbackUrl: String,
    ): List<McpServer> = emptyList()

    fun syncPhoneConfig()

    fun syncLocalEnv(env: LocalEnvSpec)

    fun clearLocalEnv()

    fun dropDebianConversations()

    fun syncSharedFolders(folders: List<SharedFolderSpec>)

    fun syncTimeZone(timeZone: String)

    fun close()
}

/** 将 Go 共用中枢 `zeta-hub` 的对话状态、实时事件流、手机工具往返、后台无界面运行与本机 Debian 门控桥接到 Android。 */
class HubConversationBridge(
    private val hub: ConversationHub,
    private val clientProvider: () -> ZetaHubClient,
) : ConversationHubBridge {
    private val main = MainHandler()
    private val mapLock = Any()
    private val openLock = Any()

    private val rpcExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-conv").apply { isDaemon = true }
    }

    private val initialSynced = AtomicBoolean(false)
    private val closed = AtomicBoolean(false)
    private val generation = AtomicLong(0L)

    private val patchOrder = HubPatchOrder()

    /** 请了中枢整份重发聊天页（[requestResync]），还没收到整份。 */
    private val resyncPending = AtomicBoolean(false)

    // 对话与中枢 conv_id 的双向映射，及当前对话打开状态追踪
    private val convById = ConcurrentHashMap<String, Conversation>()
    private val idByConv = IdentityHashMap<Conversation, String>()
    @Volatile private var activeChatTarget: Conversation? = null
    @Volatile private var activeChatConvId: String = ""
    @Volatile private var pendingOpenLatch: CountDownLatch? = null
    @Volatile private var openWaitMinSeq: Long = 0L
    @Volatile private var openWaitOldConvId: String = ""
    @Volatile private var openWaitTarget: Conversation? = null

    private val watchedTasks = ConcurrentHashMap.newKeySet<String>()
    private val watchedSubagents = ConcurrentHashMap.newKeySet<String>()

    private val phoneBridge =
        HubPhoneBridge(
            hub = hub,
            main = main,
            resolveConversation = ::resolveConversationForEvent,
            sendMcpReply = ::sendMcpReply,
        )

    internal val childObserver =
        object : ZetaHubClient.ChildObserver {
            override fun onStarted(pid: Long) {
                if (!closed.get() && !initialSynced.get()) {
                    runCatching { rpcExecutor.execute { ensureReadyClient() } }
                }
            }

            override fun onRecovered(pid: Long, restartCount: Int, snapshot: JsonObject) {
                if (closed.get()) return
                val gen = generation.incrementAndGet()
                val seq = snapshot.long("seq") ?: 0L
                initialSynced.set(true)
                // 新进程里没有旧进程交出的对话编号：全部作废，之后按会话号或 key 重新对上
                forgetConvIds()
                // 快照格式不对时这一份不用、请中枢整份重发，后面接回对话的步骤照做
                decodeOrResync { HubChatDecoder.decodeSnapshot(snapshot) }
                    ?.let { postPatch(gen, seq, it) }
                runCatching { rpcExecutor.execute { recoverActiveConversations() } }
            }
        }

    private val binding =
        HubClientBinding(closed, clientProvider, childObserver, ::onDelta, ::onEvent)

    /** 将监听挂到已创建的 [client] 上（幂等，不主动拉起子进程）。 */
    fun bindClient(client: ZetaHubClient) = binding.bind(client)

    /** 构造传给 `zeta-hub` `init` 的当前手机工具配置。 */
    fun currentPhoneConfig(): PhoneConfigSpec = phoneBridge.currentPhoneConfig()

    /** 等待已排队的对话 RPC 任务执行完毕（供测试确定性等待）。 */
    fun flush(timeoutMs: Long = 10_000L) {
        if (closed.get()) return
        runCatching { rpcExecutor.submit {}.get(timeoutMs, TimeUnit.MILLISECONDS) }
    }

    /** 供测试/调用方查询某个对话当前绑定的中枢 `conv_id`。 */
    fun convIdOf(conversation: Conversation): String? =
        synchronized(mapLock) { idByConv[conversation] }

    override fun openSession(
        conversation: Conversation,
        backend: String,
        sessionId: String,
        file: String?,
        cwd: String,
        title: String,
        harness: String,
    ) {
        retarget(conversation)
        val params = HubConvParams.openParams(backend, sessionId, file, cwd, title, harness)
        submitRpc { client ->
            openAndWait(client, conversation, "open", params)
        }
    }

    override fun startNew(
        conversation: Conversation,
        backend: String,
        cwd: String,
        harness: String,
    ) {
        retarget(conversation)
        val params = HubConvParams.newParams(backend, cwd, harness)
        submitRpc { client ->
            openAndWait(client, conversation, "new", params)
        }
    }

    override fun fork(child: Conversation, last: String) {
        retarget(child)
        val params = buildJsonObject { put("last", last) }
        submitRpc { client ->
            openAndWait(client, child, "fork", params)
        }
    }

    override fun closeCurrent() {
        clearCurrentTarget()
        submitRpc { client -> client.call("close") }
    }

    override fun endCurrent() {
        submitRpc { client ->
            runCatching { client.call("chat.end") }
            client.call("close")
        }
        clearCurrentTarget()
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
        val params = HubConvParams.sendParams(text, images, files, mode, rules)
        submitRpc { client ->
            runCatching {
                ensureCurrentOpened(client, conversation)
                client.call("chat.send", params)
            }
                .onSuccess { main.post(onDone) }
                .onFailure { err ->
                    val detail = err.message ?: Strings.coreFailedGeneric()
                    main.post { onFailed(detail) }
                }
        }
    }

    override fun openBackgroundAndSend(
        conversation: Conversation,
        spec: HubBackgroundSendSpec,
        onDone: (convId: String?, error: String?) -> Unit,
    ) {
        val params = HubConvParams.bgOpenAndSendParams(spec)
        submitRpc { client ->
            runCatching {
                val res = client.call("bg.open_and_send", params, BG_CALL_TIMEOUT_MS) as? JsonObject
                res?.let(HubChatDecoder::decodeBackgroundInfo)
            }
                .onSuccess { info ->
                    if (info != null) {
                        registerConvId(info.convId, conversation)
                        main.post {
                            conversation.applyHubBackgroundInfo(info)
                            onDone(info.convId, null)
                        }
                    } else {
                        main.post { onDone(null, Strings.coreConvCantOpen()) }
                    }
                }
                .onFailure { err ->
                    val detail = err.message ?: Strings.coreFailedGeneric()
                    main.post { onDone(null, detail) }
                }
        }
    }

    override fun sendBackground(
        conversation: Conversation,
        text: String,
        mode: String?,
        rules: JsonObject?,
        unattended: HubUnattendedSpec?,
        onDone: (String?) -> Unit,
    ) {
        submitRpc { client ->
            val ref = refOf(conversation)
            if (ref.convId.isEmpty() && ref.sessionId.isNullOrEmpty()) {
                main.post { onDone(Strings.coreConvClosed()) }
                return@submitRpc
            }
            val params = HubConvParams.bgSendParams(ref, text, mode, rules, unattended)
            runCatching { client.call("bg.send", params, BG_CALL_TIMEOUT_MS) }
                .onSuccess { main.post { onDone(null) } }
                .onFailure { err ->
                    main.post { onDone(err.message ?: Strings.coreFailedGeneric()) }
                }
        }
    }

    override fun prepare(conversation: Conversation) {
        submitRpc { client ->
            runCatching {
                ensureCurrentOpened(client, conversation)
                client.call("chat.prepare")
            }
        }
    }

    override fun interrupt(conversation: Conversation) {
        submitRpc { client ->
            if (isForeground(conversation)) {
                client.call("interrupt")
            } else {
                client.call("bg.stop", HubConvParams.refParams(refOf(conversation)))
            }
        }
    }

    override fun leaveBackground(conversation: Conversation) {
        submitRpc { client ->
            if (isForeground(conversation)) return@submitRpc
            // 子进程重启后还没重新对上编号时也要关掉中枢接回的那份：中枢按会话号或 key 找
            val ref = refOf(conversation)
            unregisterConv(conversation)
            client.call("bg.leave", HubConvParams.refParams(ref))
        }
    }

    override fun steer(conversation: Conversation) = submitChatRpc(conversation, "composer.steer")

    override fun cancelQueued(conversation: Conversation, uuid: String, recall: Boolean) =
        submitChatRpc(
            conversation,
            "composer.cancel",
            buildJsonObject {
                put("uuid", uuid)
                put("recall", recall)
            },
        )

    override fun compact(conversation: Conversation) =
        submitChatRpc(conversation, "composer.compact")

    override fun takeRecalled(conversation: Conversation): ConvMessage? {
        val client = ensureReadyClient() ?: return null
        val obj = runCatching { client.call("chat.take_recalled") as? JsonObject }.getOrNull()
        return obj?.let(::convMessageOf)
    }

    override fun answer(conversation: Conversation, requestId: String, reply: PermissionReply) {
        submitRpc { client ->
            if (isForeground(conversation)) {
                client.call("answer", HubConvParams.answerParams(requestId, reply))
            } else {
                // 编号可能是子进程重启前的：中枢找不到时按会话号接回这个对话再答
                client.call(
                    "bg.reply_prompt",
                    HubConvParams.bgReplyParams(refOf(conversation), requestId, reply),
                )
            }
        }
    }

    override fun elicit(
        conversation: Conversation,
        requestId: String,
        action: String,
        values: Map<String, List<String>>?,
        onErrors: (Map<String, String>) -> Unit,
    ) {
        val params = HubConvParams.elicitParams(requestId, action, values)
        submitRpc { client ->
            val res = runCatching {
                client.call("elicit", params, LONG_CALL_TIMEOUT_MS)
            }
                .getOrNull()
            val problems = HubChatDecoder.decodeElicitProblems(res as? JsonObject)
            if (problems.isNotEmpty()) main.post { onErrors(problems) }
        }
    }

    override fun rewrite(
        conversation: Conversation,
        target: String,
        text: String,
        images: List<ConvImage>,
        files: List<String>,
    ) =
        submitChatRpc(
            conversation,
            "rewrite",
            HubConvParams.rewriteParams(target, text, images, files),
        )

    override fun drop(conversation: Conversation, target: String) =
        submitChatRpc(conversation, "drop", buildJsonObject { put("target", target) })

    override fun codeChanges(
        conversation: Conversation,
        target: String,
        onResult: (CodeRewind.Changes?) -> Unit,
    ) {
        submitRpc { client ->
            val res = runCatching {
                client.call(
                    "codechanges",
                    buildJsonObject { put("target", target) },
                    LONG_CALL_TIMEOUT_MS,
                ) as? JsonObject
            }
                .getOrNull()
            val changes = res?.let(::codeChangesOf)
            main.post { onResult(changes) }
        }
    }

    override fun restoreCode(conversation: Conversation, target: String, drop: Boolean) =
        submitChatRpc(
            conversation,
            "restorecode",
            buildJsonObject {
                put("target", target)
                put("drop", drop)
            },
        )

    override fun regenerate(conversation: Conversation, target: String, withCode: Boolean) =
        submitChatRpc(
            conversation,
            "regenerate",
            buildJsonObject {
                put("target", target)
                put("code", withCode)
            },
        )

    override fun setHarness(conversation: Conversation, value: String) =
        submitChatRpc(conversation, "composer.harness", buildJsonObject { put("value", value) })

    override fun setLaunchOptions(
        conversation: Conversation,
        agent: String,
        dirs: List<String>,
        sandbox: Boolean?,
    ) {
        submitRpc { client ->
            ensureCurrentOpened(client, conversation)
            client.call("composer.set_agent", buildJsonObject { put("value", agent) })
            client.call(
                "composer.set_extra_dirs",
                buildJsonObject { put("dirs", JsonArray(dirs.map(::JsonPrimitive))) },
            )
            if (sandbox != null) {
                client.call("composer.set_sandbox", buildJsonObject { put("sandbox", sandbox) })
            }
        }
    }

    override fun setModel(conversation: Conversation, value: String?) =
        submitChatRpc(conversation, "composer.model", HubConvParams.choiceParams(value))

    override fun setEffort(conversation: Conversation, value: String?) =
        submitChatRpc(conversation, "composer.effort", HubConvParams.choiceParams(value))

    override fun setMode(conversation: Conversation, value: String?) =
        submitChatRpc(conversation, "composer.mode", HubConvParams.choiceParams(value))

    override fun preset(
        conversation: Conversation,
        model: String?,
        effort: String?,
        hint: String?,
    ) = submitChatRpc(conversation, "chat.preset", HubConvParams.presetParams(model, effort, hint))

    override fun stopTask(conversation: Conversation, taskId: String) =
        submitChatRpc(conversation, "stoptask", buildJsonObject { put("task", taskId) })

    override fun watchTaskOutput(conversation: Conversation, taskId: String, watching: Boolean) {
        if (watching) watchedTasks.add(taskId) else watchedTasks.remove(taskId)
        submitRpc { client ->
            client.call(
                "watch",
                buildJsonObject {
                    put("kind", "output")
                    put("id", taskId)
                    put("on", watching)
                },
            )
            if (watching) fetchTaskOutput(client, conversation, taskId)
        }
    }

    override fun watchSubagent(conversation: Conversation, toolUseId: String, watching: Boolean) {
        if (watching) watchedSubagents.add(toolUseId) else watchedSubagents.remove(toolUseId)
        submitRpc { client ->
            client.call(
                "watch",
                buildJsonObject {
                    put("kind", "subagent")
                    put("id", toolUseId)
                    put("on", watching)
                },
            )
            if (watching) fetchSubagent(client, conversation, toolUseId)
        }
    }

    override fun loadEarlier(
        conversation: Conversation,
        rest: Boolean,
        onDone: (Throwable?) -> Unit,
    ) {
        val timeout = if (rest) REST_EARLIER_TIMEOUT_MS else LONG_CALL_TIMEOUT_MS
        submitRpc { client ->
            val err = runCatching {
                client.call("earlier", buildJsonObject { put("rest", rest) }, timeout)
            }
                .exceptionOrNull()
            main.post { onDone(err) }
        }
    }

    override fun handOver(conversation: Conversation) = submitChatRpc(conversation, "handover")

    override fun readArtifact(conversation: Conversation, name: String): ArtifactContent? {
        val client = ensureReadyClient() ?: return null
        val obj = runCatching {
            client.call("chat.artifact_read", buildJsonObject { put("name", name) }) as? JsonObject
        }
            .getOrNull()
        return obj?.let(::artifactContentOf)
    }

    override fun syncPhoneConfig() {
        val client = binding.running ?: return
        val params = phoneBridge.buildSetConfigParams()
        submitRpc { runCatching { client.call("phone.set_config", params) } }
    }

    override fun syncLocalEnv(env: LocalEnvSpec) {
        val client = binding.running ?: return
        val params = HubConvParams.localEnvParams(env)
        submitRpc { runCatching { client.call("local.set_env", params) } }
    }

    override fun clearLocalEnv() {
        val client = binding.running ?: return
        submitRpc { runCatching { client.call("local.clear_env") } }
    }

    override fun dropDebianConversations() {
        val client = binding.running ?: return
        submitRpc { runCatching { client.call("local.drop_conversations") } }
    }

    override fun syncSharedFolders(folders: List<SharedFolderSpec>) {
        val client = binding.running ?: return
        val params = HubConvParams.sharedFoldersParams(folders)
        submitRpc { runCatching { client.call("local.set_shared_folders", params) } }
    }

    override fun syncTimeZone(timeZone: String) {
        val client = binding.running ?: return
        submitRpc {
            runCatching {
                client.call("local.set_timezone", buildJsonObject { put("timezone", timeZone) })
            }
        }
    }

    override fun close() {
        if (!closed.compareAndSet(false, true)) return
        binding.unbind()
        signalCurrentReady()
        rpcExecutor.shutdownNow()
    }

    // ---- 状态投影与事件分发 ----

    private fun onDelta(delta: HubDelta) {
        if (closed.get()) return
        val gen = generation.get()
        val patch = decodeOrResync { HubChatDecoder.decodeDelta(delta) } ?: return
        if (!patch.hasChat) return
        val chat = patch.chat
        if (chat != null && pendingOpenLatch != null && isOpenSettled(delta.seq, chat)) {
            settleOpen(chat.convId)
        }
        postPatch(gen, delta.seq, patch)
    }

    private fun isOpenSettled(seq: Long, chat: HubChatState): Boolean {
        if (chat.opening) return false
        if (seq > 0L && seq <= openWaitMinSeq) return false
        if (chat.problem != null) return true
        return chat.convId.isNotEmpty() && chat.convId != openWaitOldConvId
    }

    private fun postPatch(gen: Long, seq: Long, patch: HubChatPatch) {
        main.post { applyOnMain(gen, seq, patch) }
    }

    private fun applyOnMain(gen: Long, seq: Long, patch: HubChatPatch) {
        if (closed.get() || !patchOrder.accept(gen, seq, patch.full)) return
        val chat = patch.chat ?: return
        val target = resolveCurrentTarget(chat) ?: return
        val owner = chat.convId.takeIf { it.isNotEmpty() }?.let { convById[it] }
        if (owner != null && owner !== target) {
            applyToLeft(owner, chat)
            return
        }
        if (chat.convId.isNotEmpty()) {
            activeChatConvId = chat.convId
            registerConvId(chat.convId, target)
        }
        if (patch.full) resyncPending.set(false)
        if (!target.applyHubProjection(chat)) {
            DiagLog.warn(DiagTopic.App, "聊天页条目的增量和这边的对不上，请 zeta-hub 整份重发")
            requestResync()
        }
        refreshWatchedExtras(target)
    }

    /** 解码中枢推来的聊天页；格式不对时记一条诊断日志、请中枢整份重发（[requestResync]），这一份不用，返回 null。 */
    private fun <T> decodeOrResync(decode: () -> T): T? =
        runCatching(decode).getOrElse { err ->
            DiagLog.warn(
                DiagTopic.App,
                "zeta-hub 推来的聊天页格式不对，请它整份重发：${err.message ?: err.javaClass.simpleName}",
            )
            requestResync()
            null
        }

    /** 请中枢下一次整份交聊天页（`resync`，下一次 state.delta 是整份）；已经请了、还没收到整份时不再请。 */
    private fun requestResync() {
        if (!resyncPending.compareAndSet(false, true)) return
        submitRpc { client ->
            runCatching { client.call("resync") }
                .onFailure { resyncPending.set(false) }
                .getOrThrow()
        }
    }

    /** 别的对话的状态（界面换走后、中枢换过去前推来的）：那个对话还在后台跑着时照到它身上，已经放开的丢掉。 */
    private fun applyToLeft(owner: Conversation, chat: HubChatState) {
        if (owner in hub.liveConversations) owner.applyHubProjection(chat)
    }

    private fun resolveCurrentTarget(chat: HubChatState): Conversation? {
        val target = activeChatTarget ?: hub.current
        if (target.backend != chat.backend && chat.backend.isNotEmpty()) return null
        return target
    }

    private fun refreshWatchedExtras(target: Conversation) {
        val client = binding.running ?: return
        if (watchedTasks.isEmpty() && watchedSubagents.isEmpty()) return
        val tasks = watchedTasks.toList()
        val agents = watchedSubagents.toList()
        runCatching {
            rpcExecutor.execute {
                tasks.forEach { fetchTaskOutput(client, target, it) }
                agents.forEach { fetchSubagent(client, target, it) }
            }
        }
    }

    private fun onEvent(event: HubEvent) {
        if (closed.get()) return
        if (phoneBridge.handleEvent(event)) return
        when (event.type) {
            "turnEnding" -> main.post { handleTurnEnding(event) }
            "turnFinished" -> main.post { handleTurnFinished(event) }
            "pendingChanged" -> main.post { handlePendingChanged(event) }
        }
    }

    private fun handleTurnEnding(event: HubEvent) {
        val conv = ensureConversationForEvent(event) ?: return
        val text = turnEventText(event)
        conv.applyHubTurnEnding(text)
    }

    private fun handleTurnFinished(event: HubEvent) {
        val conv = ensureConversationForEvent(event) ?: return
        val text = turnEventText(event)
        conv.applyHubTurnFinished(event.stopped, text, event.answer)
    }

    private fun handlePendingChanged(event: HubEvent) {
        val conv = ensureConversationForEvent(event) ?: return
        val prompts = HubChatDecoder.decodeEventPrompts(event)
        conv.applyHubPendingChanged(prompts)
    }

    private fun turnEventText(event: HubEvent): String =
        if (event.outcome == "done") Strings.coreTurnDone()
        else event.text.ifEmpty { Strings.coreTurnDone() }

    private fun resolveConversationForEvent(event: HubEvent): Conversation? {
        if (event.convId.isNotEmpty()) {
            convById[event.convId]?.let {
                return it
            }
            if (event.convId == activeChatConvId) {
                return activeChatTarget ?: hub.current
            }
        }
        val current = hub.current
        if (matchesConversation(current, event)) return current
        return hub.liveConversations.firstOrNull { matchesConversation(it, event) }
    }

    private fun ensureConversationForEvent(event: HubEvent): Conversation? {
        resolveConversationForEvent(event)?.let {
            if (event.convId.isNotEmpty()) registerConvId(event.convId, it)
            return it
        }
        if (event.backend.isEmpty()) return null
        val sid = event.sessionId.ifEmpty { null }
        val created =
            Conversation(
                hub = hub,
                cwd = hub.defaultCwd(event.backend),
                sessionId = sid,
                title = event.title,
                historyFile = null,
                backend = event.backend,
                harness = hub.settings.defaultHarness(event.backend),
            )
        if (event.convId.isNotEmpty()) registerConvId(event.convId, created)
        hub.park(created)
        return created
    }

    private fun matchesConversation(conv: Conversation, event: HubEvent): Boolean {
        if (event.backend.isNotEmpty() && conv.backend != event.backend) return false
        if (event.sessionId.isNotEmpty() && conv.sessionId == event.sessionId) return true
        if (event.key.isNotEmpty() && (conv.key == event.key || conv.view.state.key == event.key)) {
            return true
        }
        return false
    }

    // ---- 恢复与辅助 ----

    /**
     * 子进程重启后接回界面正看着的对话：有会话号的按会话号打开；还没有会话号但核心里有它（`conv.state` 的 key）的按 key 接回，
     * 核心里已经没有时中枢照新对话打开；两样都没有的（还没打开过的空白新对话）等发消息时再打开。在后台的对话由中枢按核心推来的忙闲接回，
     * 编号对上靠之后事件里的会话号，操作它们时带会话号（[refOf]）。
     */
    private fun recoverActiveConversations() {
        val client = binding.running ?: return
        val target = activeChatTarget ?: hub.current
        if (!target.sessionId.isNullOrEmpty() || target.view.state.key.isNotEmpty()) {
            runCatching { openCurrent(client, target) }
                .onFailure { err ->
                    DiagLog.warn(
                        DiagTopic.App,
                        "zeta-hub 重启后接回当前对话失败：${err.message ?: err.javaClass.simpleName}",
                    )
                }
        }
        runCatching {
            val bgArr = client.call("bg.list") as? JsonArray
            val list = HubChatDecoder.decodeBackgroundList(bgArr)
            main.post { syncRecoveredBackgrounds(list) }
        }
    }

    private fun syncRecoveredBackgrounds(list: List<HubBackgroundInfo>) {
        for (info in list) {
            val existing =
                convById[info.convId]
                    ?: info.sessionId?.let(hub::findConversation)
                    ?: Conversation(
                            hub = hub,
                            cwd = info.cwd.ifEmpty { hub.defaultCwd(info.backend) },
                            sessionId = info.sessionId,
                            title = info.title,
                            historyFile = null,
                            backend = info.backend,
                            harness = info.harness,
                        )
                        .also(hub::park)
            registerConvId(info.convId, existing)
            existing.applyHubBackgroundInfo(info)
        }
    }

    /**
     * 回送手机工具的应答。调用途中子进程重启过时 [event] 的编号已作废：带上会话号和 key，中枢找到接回的那一份回送 （核心只推一次这次调用，不重发，Claude Code
     * 一直在等这个应答）。
     */
    private fun sendMcpReply(event: HubEvent, requestId: String, response: JsonElement) {
        val client = binding.running ?: return
        val conv = resolveConversationForEvent(event)
        val ref =
            HubConvRef(
                convId = event.convId,
                backend = event.backend.ifEmpty { conv?.backend.orEmpty() },
                sessionId = event.sessionId.ifEmpty { null } ?: conv?.sessionId,
                key = event.key.ifEmpty { conv?.view?.state?.key.orEmpty() },
            )
        val params = HubConvParams.mcpReplyParams(ref, requestId, response)
        runCatching { client.call("conv.mcp_reply", params) }
            .onFailure { err ->
                DiagLog.warn(
                    DiagTopic.App,
                    "回送 conv.mcp_reply 失败：${err.message ?: err.javaClass.simpleName}",
                )
            }
    }

    private fun fetchTaskOutput(client: ZetaHubClient, conv: Conversation, taskId: String) {
        val res =
            runCatching {
                client.call("taskoutput", buildJsonObject { put("task", taskId) }) as? JsonObject
            }
                .getOrNull() ?: return
        if (!res.flag("got")) return
        val output = taskOutputOf(res)
        main.post { conv.coreTaskOutput(taskId, output) }
    }

    private fun fetchSubagent(client: ZetaHubClient, conv: Conversation, toolUseId: String) {
        val res =
            runCatching {
                client.call("subagent", buildJsonObject { put("tool_use_id", toolUseId) })
                    as? JsonObject
            }
                .getOrNull() ?: return
        val items =
            (res["items"] as? JsonArray).orEmpty().filterIsInstance<JsonObject>().map {
                com.dzshzx.zeta.core.chatItemOf(it, conv.view.state.key)
            }
        val sub = convSubagentOf(toolUseId, res, items)
        main.post { conv.coreSubagent(sub) }
    }

    private fun openAndWait(
        client: ZetaHubClient,
        conversation: Conversation,
        method: String,
        params: JsonObject,
    ) {
        val latch = armOpenWait(conversation, client.stateSeq)
        client.call(method, params)
        if (latch.await(OPEN_WAIT_TIMEOUT_MS, TimeUnit.MILLISECONDS)) return
        val snap = runCatching { client.stateSnapshot() }.getOrNull() ?: return
        val chat = decodeOrResync { HubChatDecoder.decodeSnapshot(snap) }?.chat ?: return
        if (!chat.opening && chat.convId.isNotEmpty()) {
            settleOpen(chat.convId)
            postPatch(generation.get(), snap.long("seq") ?: 0L, HubChatPatch(true, true, chat))
        }
    }

    private fun armOpenWait(conversation: Conversation, minSeq: Long): CountDownLatch =
        synchronized(openLock) {
            val prevId = activeChatConvId
            activeChatTarget = conversation
            openWaitTarget = conversation
            activeChatConvId = ""
            openWaitMinSeq = minSeq
            openWaitOldConvId = prevId
            CountDownLatch(1).also { pendingOpenLatch = it }
        }

    /** 界面换到 [next]：记下正在离开的对话（[noteLeaving]）再换目标。在主线程上调用。 */
    private fun retarget(next: Conversation) {
        noteLeaving()
        activeChatTarget = next
    }

    /**
     * 界面要离开正显示的对话：把它的 conv_id 登记给它自己。中枢处理到换对话的请求之前还会推来它的补丁和事件，
     * 按登记落回它身上（[applyOnMain]、[resolveConversationForEvent]），不落到界面接着显示的对话上。在主线程上调用。
     */
    private fun noteLeaving() {
        val left = activeChatConvId
        if (left.isNotEmpty()) activeChatTarget?.let { registerConvId(left, it) }
    }

    private fun clearCurrentTarget() {
        synchronized(openLock) {
            noteLeaving()
            activeChatTarget = null
            activeChatConvId = ""
            openWaitMinSeq = 0L
            openWaitOldConvId = ""
            openWaitTarget = null
            pendingOpenLatch?.countDown()
            pendingOpenLatch = null
        }
    }

    /** 等着的打开有了结果：把中枢报的 [convId] 登记给等着打开的那个对话（之后它的补丁和事件按登记落到它身上），再放行。 */
    private fun settleOpen(convId: String) {
        synchronized(openLock) {
            val latch = pendingOpenLatch ?: return
            if (convId.isNotEmpty()) {
                activeChatConvId = convId
                openWaitTarget?.let { registerConvId(convId, it) }
            }
            openWaitTarget = null
            pendingOpenLatch = null
            latch.countDown()
        }
    }

    private fun signalCurrentReady() {
        synchronized(openLock) {
            pendingOpenLatch?.countDown()
            pendingOpenLatch = null
        }
    }

    private fun ensureCurrentOpened(client: ZetaHubClient, conversation: Conversation) {
        if (activeChatTarget === conversation && activeChatConvId.isNotEmpty()) return
        openCurrent(client, conversation)
    }

    /** 让中枢的聊天窗格打开 [conversation]：有会话号按会话号，否则按核心 key 接回（没有 key 时是新对话）。 */
    private fun openCurrent(client: ZetaHubClient, conversation: Conversation) {
        val sid = conversation.sessionId
        if (!sid.isNullOrEmpty()) {
            openAndWait(
                client,
                conversation,
                "open",
                HubConvParams.openParams(
                    backend = conversation.backend,
                    sessionId = sid,
                    file = null,
                    cwd = conversation.cwd,
                    title = conversation.title,
                    harness = conversation.harness,
                ),
            )
        } else {
            openAndWait(
                client,
                conversation,
                "new",
                HubConvParams.newParams(
                    backend = conversation.backend,
                    cwd = conversation.cwd,
                    harness = conversation.harness,
                    key = conversation.view.state.key,
                ),
            )
        }
    }

    private fun isForeground(conversation: Conversation): Boolean =
        conversation === activeChatTarget || conversation === hub.current

    private fun refOf(conversation: Conversation): HubConvRef =
        HubConvRef(
            convId = convIdOf(conversation).orEmpty(),
            backend = conversation.backend,
            sessionId = conversation.sessionId ?: conversation.view.state.session,
            key = conversation.view.state.key,
        )

    private fun registerConvId(convId: String, conversation: Conversation) {
        synchronized(mapLock) {
            // 同一个对话换了编号（子进程重启后重新打开）时旧编号不再指它
            idByConv
                .put(conversation, convId)
                ?.takeIf { it != convId }
                ?.let {
                    convById.remove(it, conversation)
                }
            convById[convId] = conversation
        }
    }

    /** 子进程重启后作废全部对话编号（旧进程交出的编号在新进程里对不上任何对话）。 */
    private fun forgetConvIds() {
        synchronized(mapLock) {
            convById.clear()
            idByConv.clear()
        }
        synchronized(openLock) {
            activeChatConvId = ""
            openWaitOldConvId = ""
        }
    }

    private fun unregisterConv(conversation: Conversation) {
        synchronized(mapLock) {
            val id = idByConv.remove(conversation)
            if (id != null) convById.remove(id, conversation)
        }
    }

    private fun submitChatRpc(
        conversation: Conversation,
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
    ) {
        submitRpc { client ->
            ensureCurrentOpened(client, conversation)
            client.call(method, params)
        }
    }

    private fun submitRpc(block: (ZetaHubClient) -> Unit) {
        if (closed.get()) return
        runCatching {
            rpcExecutor.execute {
                if (closed.get()) return@execute
                val client = ensureReadyClient() ?: return@execute
                runCatching { block(client) }
                    .onFailure { err ->
                        DiagLog.warn(
                            DiagTopic.App,
                            "zeta-hub 对话调用失败：${err.message ?: err.javaClass.simpleName}",
                        )
                    }
            }
        }
    }

    private fun ensureReadyClient(): ZetaHubClient? {
        val client = binding.obtain() ?: return null
        if (initialSynced.compareAndSet(false, true)) {
            val snapshot = runCatching {
                client.stateSnapshot()
            }
                .getOrElse { err ->
                    initialSynced.set(false)
                    DiagLog.warn(
                        DiagTopic.App,
                        "拉取 zeta-hub 初始对话快照失败：${err.message ?: err.javaClass.simpleName}",
                    )
                    return null
                }
            val gen = generation.get()
            val seq = snapshot.long("seq") ?: 0L
            decodeOrResync { HubChatDecoder.decodeSnapshot(snapshot) }
                ?.let { postPatch(gen, seq, it) }
        }
        return client
    }

    override fun mcpStatus(conversation: Conversation): List<McpServer> =
        mcpServersOf(callMcp("chat.mcp_status", JsonObject(emptyMap())))

    override fun mcpToggle(
        conversation: Conversation,
        name: String,
        enabled: Boolean,
    ): List<McpServer> =
        mcpServersOf(
            callMcp(
                "chat.mcp_toggle",
                buildJsonObject {
                    put("name", name)
                    put("enabled", enabled)
                },
            ),
        )

    override fun mcpReconnect(conversation: Conversation, name: String): List<McpServer> =
        mcpServersOf(callMcp("chat.mcp_reconnect", buildJsonObject { put("name", name) }))

    override fun mcpLogout(conversation: Conversation, name: String): List<McpServer> =
        mcpServersOf(callMcp("chat.mcp_logout", buildJsonObject { put("name", name) }))

    override fun mcpLogin(conversation: Conversation, name: String): McpLogin =
        mcpLoginOf(callMcp("chat.mcp_login", buildJsonObject { put("name", name) }))

    override fun mcpLoginCallback(
        conversation: Conversation,
        name: String,
        callbackUrl: String,
    ): List<McpServer> =
        mcpServersOf(
            callMcp(
                "chat.mcp_login_callback",
                buildJsonObject {
                    put("name", name)
                    put("callback_url", callbackUrl)
                },
            ),
        )

    private fun callMcp(method: String, params: JsonObject): JsonObject? {
        val client = ensureReadyClient() ?: error(Strings.coreConvHostLost())
        return client.call(method, params, MCP_CALL_TIMEOUT_MS) as? JsonObject
    }

    companion object {
        private const val OPEN_WAIT_TIMEOUT_MS = 15_000L
        private const val BG_CALL_TIMEOUT_MS = 60_000L
        private const val LONG_CALL_TIMEOUT_MS = 60_000L
        private const val MCP_CALL_TIMEOUT_MS = 150_000L
        private const val REST_EARLIER_TIMEOUT_MS = 10 * 60_000L
    }
}
