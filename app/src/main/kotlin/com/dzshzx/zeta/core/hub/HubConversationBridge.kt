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
import com.dzshzx.zeta.core.conv.SwarmEarlierReply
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
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.util.IdentityHashMap
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** Android 对话层与 Go 共用中枢（`zeta-hub`）之间的桥接抽象，便于生产环境接真进程、单测按需替换。 */
interface ConversationHubBridge {
    /**
     * 让中枢的聊天窗格打开一个会话。[openSession]、[startNew]、[fork] 开出来的对话，中枢都当成聊天窗格里的那个，原来在那里的被换走：
     * 只为当前对话（[ConversationHub.current]）调用。
     */
    fun openSession(
        conversation: Conversation,
        backend: String,
        sessionId: String,
        file: String?,
        cwd: String,
        title: String,
        harness: String,
    )

    /** 让中枢开一个空白新对话；没开成（取不到中枢或 `new` 出错）时在主线程调用 [onFailed]。 */
    fun startNew(
        conversation: Conversation,
        backend: String,
        cwd: String,
        harness: String,
        onFailed: () -> Unit = {},
    )

    fun fork(child: Conversation, last: String)

    fun closeCurrent()

    fun endCurrent()

    fun send(
        conversation: Conversation,
        text: String,
        images: List<ConvImage>,
        files: List<String>,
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
        allowAll: Boolean = false,
        onDone: (String?) -> Unit,
    )

    fun prepare(conversation: Conversation)

    fun interrupt(conversation: Conversation)

    fun leaveBackground(conversation: Conversation, force: Boolean = false)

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

    /** 工具调用展开后的详情（中枢的 `tool.detail`），[onResult] 在主线程上拿到；取不到是 null。 */
    fun toolDetail(name: String, input: JsonObject?, onResult: (String?) -> Unit)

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

    /** Antigravity 对话的本对话全部放行开或关（只管这个对话，不改设置）。 */
    fun setAllowAll(conversation: Conversation, on: Boolean)

    fun stopTask(conversation: Conversation, taskId: String)

    fun watchTaskOutput(conversation: Conversation, taskId: String, watching: Boolean)

    fun watchSubagent(conversation: Conversation, toolUseId: String, watching: Boolean)

    fun watchSwarm(conversation: Conversation, watching: Boolean, member: String = "") {}

    /**
     * 不在聊天页上的 [conversation] 要不要中枢推它的实时内容（`bg.watch`）：数字助理面板、顶部胶囊开始看它时 [watching] 为真，不看了为假，
     * 按次数计，最后一处不看了才停。
     */
    fun watchLive(conversation: Conversation, watching: Boolean) {}

    fun fetchSwarm(conversation: Conversation, member: String = "") {}

    fun loadSwarmEarlier(
        conversation: Conversation,
        beforeSeq: Int = 0,
        limit: Int = 0,
        locateSeq: Int = 0,
        member: String = "",
        onResult: (SwarmEarlierReply?, Throwable?) -> Unit = { _, _ -> },
    ) {
        onResult(null, null)
    }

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

    /**
     * 换环境：先撤掉桥里 [needsDebian] 认定要靠 Debian 的主机上的对话登记，再请中枢收掉它那边的对话（`local.drop_conversations`）。
     * 哪些主机要靠 Debian 由 [ConversationHub] 判断，这里不另判。
     */
    fun dropDebianConversations(needsDebian: (backend: String) -> Boolean)

    fun detachBackend(backend: String)

    fun syncSharedFolders(folders: List<SharedFolderSpec>)

    fun syncTimeZone(timeZone: String)

    fun close()
}

/** 将 Go 共用中枢 `zeta-hub` 的对话状态、实时事件流、手机工具往返、后台无界面运行与本机 Debian 门控桥接到 Android。 */
class HubConversationBridge(
    private val hub: ConversationHub,
    private val clientProvider: () -> ZetaHubClient,
    private val flushSettingsSync: () -> Unit = {},
) : ConversationHubBridge {
    private val main = MainHandler()
    private val mapLock = Any()

    private val rpcExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-conv").apply { isDaemon = true }
    }

    /** 取工具详情（`tool.detail`）：中枢那边只算不碰状态，不排在对话请求后面，免得确认卡和提醒跟着慢请求一起等。 */
    private val detailExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-detail").apply { isDaemon = true }
    }

    private val initialSynced = AtomicBoolean(false)
    private val closed = AtomicBoolean(false)

    /** 请了中枢整份重发聊天页（[requestResync]），还没收到整份。 */
    private val resyncPending = AtomicBoolean(false)

    // 对话与中枢 conv_id 的双向映射，以及在途打开令牌和最近状态序号
    private val convById = ConcurrentHashMap<String, Conversation>()
    private val idByConv = IdentityHashMap<Conversation, String>()
    private val pendingOpenIds = IdentityHashMap<Conversation, Long>()
    private var nextOpenSeq: Long = 0L
    private val lastProjectionSeq = ConcurrentHashMap<String, Long>()
    @Volatile private var activeChatTarget: Conversation? = null

    private val watchedTasks = ConcurrentHashMap.newKeySet<String>()
    private val watchedSubagents = ConcurrentHashMap.newKeySet<String>()
    @Volatile private var watchedSwarm: Conversation? = null
    @Volatile private var watchedSwarmMember: String = ""
    private val swarmRefreshPending = AtomicBoolean(false)

    /** 订阅了实时内容的对话和各有几处在看（[watchLive]），在 [mapLock] 里读写。 */
    private val liveWatchers = IdentityHashMap<Conversation, Int>()

    /** 上次经 `bg.watch` 交给中枢的对话编号；null 是还没交过或中枢换了，下次照这边的整份重交。只在对话 RPC 线程上碰。 */
    private var sentLiveWatch: List<String>? = null

    private val phoneBridge =
        HubPhoneBridge(
            hub = hub,
            main = main,
            resolveConversation = ::resolveConversationForEvent,
            sendMcpReply = ::sendMcpReply,
            onConvClosed = ::unregisterConvId,
        )

    private val childObserver =
        object : ZetaHubClient.ChildObserver {
            override fun onStarted(pid: Long) {
                if (!closed.get() && !initialSynced.get()) {
                    runCatching { rpcExecutor.execute { ensureReadyClient() } }
                }
                // 新起的中枢不知道这边订阅了哪些后台对话
                scheduleLiveWatchSync(resend = true)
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
        val token = prepareOpen(conversation) ?: return
        val params = HubConvParams.openParams(backend, sessionId, file, cwd, title, harness)
        submitRpc(flushSettings = true) { client ->
            openChat(client, conversation, "open", params, token)
        }
    }

    override fun startNew(
        conversation: Conversation,
        backend: String,
        cwd: String,
        harness: String,
        onFailed: () -> Unit,
    ) {
        val fail = { main.post(onFailed) }
        val token =
            prepareOpen(conversation)
                ?: run {
                    fail()
                    return
                }
        val params = HubConvParams.newParams(backend, cwd, harness)
        submitRpc(flushSettings = true, onUnavailable = fail) { client ->
            runCatching { openChat(client, conversation, "new", params, token) }
                .onFailure { err ->
                    fail()
                    throw err
                }
        }
    }

    override fun fork(child: Conversation, last: String) {
        val token = prepareOpen(child) ?: return
        val params = buildJsonObject { put("last", last) }
        submitRpc(flushSettings = true) { client -> openChat(client, child, "fork", params, token) }
    }

    override fun closeCurrent() {
        if (!closeCurrentTarget()) {
            closeUnboundCurrent(end = false)
            return
        }
        submitRpc { client -> client.call("close") }
    }

    override fun endCurrent() {
        if (!closeCurrentTarget()) {
            closeUnboundCurrent(end = true)
            return
        }
        submitRpc { client ->
            runCatching { client.call("chat.end") }
            client.call("close")
        }
    }

    private fun closeUnboundCurrent(end: Boolean) {
        val convId = unregisterConv(hub.current)?.takeIf { it.isNotEmpty() } ?: return
        val params =
            if (end) {
                buildJsonObject {
                    put("conv_id", convId)
                    put("force", true)
                }
            } else {
                HubConvParams.refParams(convId)
            }
        submitRpc { client -> client.call("bg.leave", params) }
    }

    override fun send(
        conversation: Conversation,
        text: String,
        images: List<ConvImage>,
        files: List<String>,
        onFailed: (String) -> Unit,
        onDone: () -> Unit,
    ) {
        val params = HubConvParams.sendParams(text, images, files)
        val unavailable = { main.post { onFailed(Strings.coreConvHostLost()) } }
        submitRpc(onUnavailable = unavailable) { client ->
            runCatching {
                client.call("chat.send", params.onConv(chatTarget(client, conversation)))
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
        val snapshot = conversation.captureBackgroundEpoch()
        val unavailable = { main.post { onDone(null, Strings.coreConvHostLost()) } }
        submitRpc(flushSettings = true, onUnavailable = unavailable) { client ->
            runCatching { openBackgroundFor(client, conversation, spec, snapshot) }
                .onSuccess { info ->
                    val err = if (info == null) Strings.coreConvCantOpen() else null
                    main.post { onDone(info?.convId, err) }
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
        allowAll: Boolean,
        onDone: (String?) -> Unit,
    ) {
        submitRpc(onUnavailable = { main.post { onDone(Strings.coreConvHostLost()) } }) { client ->
            val err =
                deliverBackgroundSend(client, conversation, text, mode, rules, unattended, allowAll)
            main.post { onDone(err) }
        }
    }

    private fun deliverBackgroundSend(
        client: ZetaHubClient,
        conversation: Conversation,
        text: String,
        mode: String?,
        rules: JsonObject?,
        unattended: HubUnattendedSpec?,
        allowAll: Boolean,
    ): String? {
        val convId = convIdOf(conversation).orEmpty()
        if (convId.isNotEmpty()) {
            val params = HubConvParams.bgSendParams(convId, text, mode, rules, unattended, allowAll)
            return runCatching { client.call("bg.send", params, BG_CALL_TIMEOUT_MS) }
                .exceptionOrNull()
                ?.let { it.message ?: Strings.coreFailedGeneric() }
        }
        val spec =
            bgSpecFor(
                conversation = conversation,
                text = text,
                mode = mode.orEmpty(),
                allowAll = allowAll,
                rules = rules,
                unattended = unattended,
            ) ?: return Strings.coreConvClosed()
        flushSettingsSync()
        return runCatching { openBackgroundFor(client, conversation, spec) }
            .fold(
                onSuccess = { info -> if (info == null) Strings.coreConvCantOpen() else null },
                onFailure = { it.message ?: Strings.coreFailedGeneric() },
            )
    }

    private fun openBackgroundFor(
        client: ZetaHubClient,
        conversation: Conversation,
        spec: HubBackgroundSendSpec,
        snapshot: Conversation.HubBackgroundEpoch = conversation.captureBackgroundEpoch(),
    ): HubBackgroundInfo? {
        val params = HubConvParams.bgOpenAndSendParams(spec)
        var decoded: HubBackgroundInfo? = null
        val res =
            client.call("bg.open_and_send", params, BG_CALL_TIMEOUT_MS) { result ->
                registerOpenResult(result, conversation)
                val info = (result as? JsonObject)?.let(HubChatDecoder::decodeBackgroundInfo)
                if (info != null) {
                    decoded = info
                    // 在读循环继续读取后续事件前投递快照，保证先于紧随其后的 turnFinished/conv_closed 到达主线程
                    main.post { conversation.applyHubBackgroundInfo(info, snapshot) }
                }
            } as? JsonObject
        val info = decoded ?: res?.let(HubChatDecoder::decodeBackgroundInfo) ?: return null
        registerConvId(info.convId, conversation)
        if (decoded == null) {
            main.post { conversation.applyHubBackgroundInfo(info, snapshot) }
        }
        return info
    }

    private fun bgSpecFor(
        conversation: Conversation,
        text: String = "",
        mode: String = "",
        allowAll: Boolean = false,
        rules: JsonObject? = null,
        unattended: HubUnattendedSpec? = null,
    ): HubBackgroundSendSpec? {
        val sid = conversation.sessionId ?: conversation.view.state.session
        val key = conversation.view.state.key
        if (sid.isNullOrEmpty() && key.isEmpty()) return null
        return HubBackgroundSendSpec(
            backend = conversation.backend,
            cwd = conversation.cwd,
            sessionId = sid.orEmpty(),
            harness = conversation.harness,
            text = text,
            mode = mode,
            allowAll = allowAll,
            rules = rules,
            unattended = unattended,
            key = key,
        )
    }

    private fun ensureBackgroundConvId(
        client: ZetaHubClient,
        conversation: Conversation,
    ): String? {
        convIdOf(conversation)
            ?.takeIf { it.isNotEmpty() }
            ?.let {
                return it
            }
        val spec = bgSpecFor(conversation) ?: return null
        flushSettingsSync()
        return openBackgroundFor(client, conversation, spec)?.convId
    }

    override fun prepare(conversation: Conversation) = submitChatRpc(conversation, "chat.prepare")

    override fun interrupt(conversation: Conversation) {
        submitRpc { client ->
            if (isForeground(conversation)) {
                client.call("interrupt")
            } else {
                val convId = ensureBackgroundConvId(client, conversation) ?: return@submitRpc
                client.call("bg.stop", HubConvParams.refParams(convId))
            }
        }
    }

    override fun leaveBackground(conversation: Conversation, force: Boolean) {
        submitRpc { client ->
            if (isForeground(conversation)) return@submitRpc
            val convId =
                unregisterConv(conversation)?.takeIf { it.isNotEmpty() } ?: return@submitRpc
            val params =
                if (force) {
                    buildJsonObject {
                        put("conv_id", convId)
                        put("force", true)
                    }
                } else {
                    HubConvParams.refParams(convId)
                }
            client.call("bg.leave", params)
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
                val convId = ensureBackgroundConvId(client, conversation) ?: return@submitRpc
                client.call(
                    "bg.reply_prompt",
                    HubConvParams.bgReplyParams(convId, requestId, reply),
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
        submitRpc(onUnavailable = { main.post { onResult(null) } }) { client ->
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

    override fun toolDetail(name: String, input: JsonObject?, onResult: (String?) -> Unit) {
        submitRpc(detailExecutor, onUnavailable = { main.post { onResult(null) } }) { client ->
            val text = runCatching {
                val params = buildJsonObject {
                    put("name", name)
                    put("input", input ?: JsonObject(emptyMap()))
                }
                (client.call("tool.detail", params) as? JsonObject)?.str("text")
            }
                .getOrNull()
            main.post { onResult(text) }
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
            val target = chatTarget(client, conversation)
            client.call(
                "composer.set_agent",
                buildJsonObject { put("value", agent) }.onConv(target),
            )
            client.call(
                "composer.set_extra_dirs",
                buildJsonObject { put("dirs", JsonArray(dirs.map(::JsonPrimitive))) }
                    .onConv(target),
            )
            if (sandbox != null) {
                client.call(
                    "composer.set_sandbox",
                    buildJsonObject { put("sandbox", sandbox) }.onConv(target),
                )
            }
        }
    }

    override fun setModel(conversation: Conversation, value: String?) =
        submitChatRpc(conversation, "composer.model", HubConvParams.choiceParams(value))

    override fun setEffort(conversation: Conversation, value: String?) =
        submitChatRpc(conversation, "composer.effort", HubConvParams.choiceParams(value))

    override fun setMode(conversation: Conversation, value: String?) =
        submitChatRpc(conversation, "composer.mode", HubConvParams.choiceParams(value))

    override fun setAllowAll(conversation: Conversation, on: Boolean) =
        submitChatRpc(
            conversation,
            "composer.set_allow_all",
            buildJsonObject { put("allow_all", on) },
        )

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

    override fun watchSwarm(conversation: Conversation, watching: Boolean, member: String) {
        if (watching) {
            watchedSwarm = conversation
            watchedSwarmMember = member
        } else if (watchedSwarm === conversation) {
            watchedSwarm = null
            watchedSwarmMember = ""
        }
        submitRpc { client ->
            client.call(
                "watch",
                buildJsonObject {
                    put("kind", "swarm")
                    put("on", watching)
                },
            )
            if (watching) fetchSwarmNow(client, conversation, watchedSwarmMember)
        }
    }

    override fun fetchSwarm(conversation: Conversation, member: String) {
        if (watchedSwarm === conversation) watchedSwarmMember = member
        submitRpc { client -> fetchSwarmNow(client, conversation, member) }
    }

    override fun watchLive(conversation: Conversation, watching: Boolean) {
        synchronized(mapLock) {
            val count = (liveWatchers[conversation] ?: 0) + if (watching) 1 else -1
            if (count > 0) liveWatchers[conversation] = count else liveWatchers.remove(conversation)
        }
        scheduleLiveWatchSync()
    }

    private fun isLiveWatched(conversation: Conversation): Boolean =
        synchronized(mapLock) { liveWatchers.containsKey(conversation) }

    /** 订阅了的对话或它们的编号变了：在对话 RPC 线程上把此刻的整份编号交给中枢（和上次交的一样就不交）。[resend] 是中枢换了一个，上次交的不算数。 */
    private fun scheduleLiveWatchSync(resend: Boolean = false) {
        if (closed.get()) return
        runCatching {
            rpcExecutor.execute {
                if (resend) sentLiveWatch = null
                val ids =
                    synchronized(mapLock) {
                        liveWatchers.keys
                            .mapNotNull { idByConv[it]?.takeIf(String::isNotEmpty) }
                            .sorted()
                    }
                if (ids == sentLiveWatch || (ids.isEmpty() && sentLiveWatch == null)) return@execute
                val client = ensureReadyClient() ?: return@execute
                runCatching {
                    client.call(
                        "bg.watch",
                        buildJsonObject { put("conv_ids", JsonArray(ids.map(::JsonPrimitive))) },
                    )
                }
                    .onSuccess { sentLiveWatch = ids }
            }
        }
    }

    override fun loadSwarmEarlier(
        conversation: Conversation,
        beforeSeq: Int,
        limit: Int,
        locateSeq: Int,
        member: String,
        onResult: (SwarmEarlierReply?, Throwable?) -> Unit,
    ) {
        val params = buildJsonObject {
            if (beforeSeq > 0) put("before_seq", beforeSeq)
            if (limit > 0) put("limit", limit)
            if (locateSeq > 0) put("locate_seq", locateSeq)
            if (member.isNotEmpty()) put("member", member)
        }
        val unavailable = {
            main.post { onResult(null, IllegalStateException(Strings.coreConvHostLost())) }
        }
        submitRpc(onUnavailable = unavailable) { client ->
            val outcome = runCatching {
                val res =
                    client.call("swarm.earlier", params, LONG_CALL_TIMEOUT_MS) as? JsonObject
                        ?: error(Strings.coreFailedGeneric())
                HubChatDecoder.decodeSwarmEarlier(res)
            }
            main.post {
                outcome
                    .onSuccess { reply ->
                        conversation.coreSwarmBoard(reply.board)
                        onResult(reply, null)
                    }
                    .onFailure { err -> onResult(null, err) }
            }
        }
    }

    override fun loadEarlier(
        conversation: Conversation,
        rest: Boolean,
        onDone: (Throwable?) -> Unit,
    ) {
        val timeout = if (rest) REST_EARLIER_TIMEOUT_MS else LONG_CALL_TIMEOUT_MS
        val unavailable = {
            main.post { onDone(IllegalStateException(Strings.coreConvHostLost())) }
        }
        submitRpc(onUnavailable = unavailable) { client ->
            val err = runCatching {
                client.call("earlier", buildJsonObject { put("rest", rest) }, timeout)
            }
                .exceptionOrNull()
            main.post { onDone(err) }
        }
    }

    /** 交接只对聊天页上的对话做（`handover` 不收 `conv_id`）；别的对话不做，也不为此在后台打开它。 */
    override fun handOver(conversation: Conversation) {
        submitRpc { client ->
            check(isForeground(conversation)) { Strings.coreConvClosed() }
            ensureCurrentOpened(client, conversation)
            client.call("handover")
        }
    }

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

    override fun detachBackend(backend: String) {
        detachWhere { it.backend == backend }
    }

    override fun dropDebianConversations(needsDebian: (backend: String) -> Boolean) {
        detachWhere { needsDebian(it.backend) }
        val client = binding.running ?: return
        submitRpc { runCatching { client.call("local.drop_conversations") } }
    }

    private fun detachWhere(predicate: (Conversation) -> Boolean) {
        synchronized(mapLock) {
            val dropEntries =
                idByConv.entries
                    .filter { (conv, _) -> predicate(conv) }
                    .map { (conv, id) -> conv to id }
            dropEntries.forEach { (conv, id) ->
                idByConv.remove(conv)
                convById.remove(id, conv)
                lastProjectionSeq.remove(id)
            }
            pendingOpenIds.keys.filter(predicate).forEach(pendingOpenIds::remove)
            if (activeChatTarget?.let(predicate) == true) {
                activeChatTarget = null
            }
            if (watchedSwarm?.let(predicate) == true) {
                watchedSwarm = null
                watchedSwarmMember = ""
            }
        }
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
        rpcExecutor.shutdownNow()
        detailExecutor.shutdownNow()
    }

    // ---- 状态投影与事件分发 ----

    private fun onDelta(delta: HubDelta) {
        if (closed.get()) return
        val patch = decodeOrResync { HubChatDecoder.decodeDelta(delta) } ?: return
        if (!patch.hasChat) refreshWatchedExtras(activeChatTarget ?: hub.current)
        if (patch.hasChat || patch.background.isNotEmpty()) postPatch(delta.seq, patch)
    }

    private fun postPatch(seq: Long, patch: HubChatPatch) {
        main.post { applyOnMain(seq, patch) }
    }

    private fun applyOnMain(seq: Long, patch: HubChatPatch) {
        if (closed.get()) return
        if (patch.full) resyncPending.set(false)
        patch.background.forEach { applyBackground(seq, it) }
        val chat = patch.chat ?: return
        val convId = chat.convId
        if (convId.isEmpty()) return
        val target = synchronized(mapLock) { convById[convId] } ?: return
        val current = activeChatTarget ?: hub.current
        if (target !== current && target !in hub.liveConversations) return
        recordProjectionSeq(convId, seq)
        if (!target.applyHubProjection(chat)) {
            DiagLog.warn(DiagTopic.App, "聊天页条目的增量和这边的对不上，请 zeta-hub 整份重发")
            requestResync()
            return
        }
        if (target === current) refreshWatchedExtras(target)
    }

    /** 订阅着的后台对话的一份内容（`background`）：按对话编号套到这边的对话上，和聊天页的走同一条路。 */
    private fun applyBackground(seq: Long, chat: HubChatState) {
        val target = synchronized(mapLock) { convById[chat.convId] } ?: return
        if (!isLiveWatched(target)) return
        recordProjectionSeq(chat.convId, seq)
        if (!target.applyHubProjection(chat)) {
            DiagLog.warn(DiagTopic.App, "后台对话条目的增量和这边的对不上，请 zeta-hub 整份重发")
            requestResync()
        }
    }

    private fun recordProjectionSeq(convId: String, seq: Long) {
        if (seq > 0L) lastProjectionSeq.merge(convId, seq, ::maxOf)
    }

    private fun isStaleEvent(event: HubEvent): Boolean {
        if (event.seq <= 0L || event.convId.isEmpty()) return false
        val projected = lastProjectionSeq[event.convId] ?: 0L
        return event.seq <= projected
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

    private fun refreshWatchedExtras(target: Conversation) {
        val client = binding.running ?: return
        if (watchedTasks.isNotEmpty() || watchedSubagents.isNotEmpty()) {
            val tasks = watchedTasks.toList()
            val agents = watchedSubagents.toList()
            runCatching {
                rpcExecutor.execute {
                    tasks.forEach { fetchTaskOutput(client, target, it) }
                    agents.forEach { fetchSubagent(client, target, it) }
                }
            }
        }
        if (watchedSwarm === target) scheduleSwarmRefresh(client)
    }

    private fun scheduleSwarmRefresh(client: ZetaHubClient) {
        if (closed.get() || !swarmRefreshPending.compareAndSet(false, true)) return
        val queued = runCatching {
            rpcExecutor.execute {
                swarmRefreshPending.set(false)
                if (closed.get()) return@execute
                val target = watchedSwarm ?: return@execute
                val current = activeChatTarget ?: hub.current
                if (target !== current) return@execute
                fetchSwarmNow(client, target, watchedSwarmMember)
            }
        }
        if (queued.isFailure) swarmRefreshPending.set(false)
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
        syncEventMetadata(conv, event)
        val text = turnEventText(event)
        conv.applyHubTurnFinished(
            stopped = event.stopped,
            text = text,
            // 中枢推着它条目的（聊天窗格里的、订阅了的）回答已在条目里，不再补
            answer = if (isLiveWatched(conv)) "" else event.answer,
            preserveNewerState = isStaleEvent(event),
        )
    }

    private fun handlePendingChanged(event: HubEvent) {
        val conv = ensureConversationForEvent(event) ?: return
        if (isStaleEvent(event)) return
        syncEventMetadata(conv, event)
        val prompts = HubChatDecoder.decodeEventPrompts(event)
        conv.applyHubPendingChanged(prompts)
    }

    private fun syncEventMetadata(conv: Conversation, event: HubEvent) {
        if (event.sessionId.isEmpty() && event.key.isEmpty() && event.title.isEmpty()) return
        conv.applyHubSession(event.sessionId.ifEmpty { null }, event.key, event.title)
    }

    private fun turnEventText(event: HubEvent): String =
        if (event.outcome == "done") Strings.coreTurnDone()
        else event.text.ifEmpty { Strings.coreTurnDone() }

    private fun resolveConversationForEvent(event: HubEvent): Conversation? {
        if (event.convId.isEmpty()) return null
        return synchronized(mapLock) { convById[event.convId] }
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
                backend = event.backend,
                harness = hub.defaultHarness(event.backend),
            )
        if (event.convId.isNotEmpty()) registerConvId(event.convId, created)
        hub.park(created)
        return created
    }

    // ---- 辅助 ----

    /** 回送手机工具的应答：按事件带的 `conv_id` 原样回送（空编号在 Go 中枢指向聊天窗格里的当前对话）。 */
    private fun sendMcpReply(event: HubEvent, requestId: String, response: JsonElement) {
        val client = binding.running ?: return
        val params = HubConvParams.mcpReplyParams(event.convId, requestId, response)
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

    private fun fetchSwarmNow(client: ZetaHubClient, conv: Conversation, member: String) {
        val params = buildJsonObject { if (member.isNotEmpty()) put("member", member) }
        val res = runCatching { client.call("swarm", params) as? JsonObject }.getOrNull() ?: return
        val page = HubChatDecoder.decodeSwarmPage(res)
        conv.coreSwarmBoard(page)
    }

    private fun prepareOpen(conversation: Conversation): Long? =
        synchronized(mapLock) {
            if (conversation !== hub.current) {
                null
            } else {
                activeChatTarget = conversation
                (++nextOpenSeq).also { pendingOpenIds[conversation] = it }
            }
        }

    private fun beginOpenToken(conversation: Conversation): Long =
        synchronized(mapLock) { (++nextOpenSeq).also { pendingOpenIds[conversation] = it } }

    private fun finishOpenToken(conversation: Conversation, token: Long) {
        synchronized(mapLock) {
            if (pendingOpenIds[conversation] == token) pendingOpenIds.remove(conversation)
        }
    }

    private fun openChat(
        client: ZetaHubClient,
        conversation: Conversation,
        method: String,
        params: JsonObject,
        token: Long,
    ) {
        val ready =
            synchronized(mapLock) {
                if (conversation !== hub.current || pendingOpenIds[conversation] != token) {
                    if (pendingOpenIds[conversation] == token) pendingOpenIds.remove(conversation)
                    if (activeChatTarget === conversation) activeChatTarget = null
                    false
                } else {
                    activeChatTarget = conversation
                    true
                }
            }
        if (!ready) return
        try {
            client.call(method, params) { result ->
                registerOpenResult(result, conversation, token)
            }
        } finally {
            finishOpenToken(conversation, token)
        }
    }

    private fun registerOpenResult(
        result: JsonElement,
        conversation: Conversation,
        token: Long? = null,
    ) {
        val convId = (result as? JsonObject)?.str("conv_id").orEmpty()
        if (convId.isEmpty()) return
        synchronized(mapLock) {
            if (token != null) {
                if (pendingOpenIds[conversation] != token) return
                pendingOpenIds.remove(conversation)
            }
            bindConvLocked(convId, conversation)
        }
        if (isLiveWatched(conversation)) scheduleLiveWatchSync()
    }

    private fun closeCurrentTarget(): Boolean {
        val current = hub.current
        val closed =
            synchronized(mapLock) {
                if (activeChatTarget !== current) {
                    false
                } else {
                    activeChatTarget = null
                    pendingOpenIds.remove(current)
                    if (watchedSwarm === current) {
                        watchedSwarm = null
                        watchedSwarmMember = ""
                    }
                    true
                }
            }
        if (closed) unregisterConv(current)
        return closed
    }

    /**
     * 对 [conversation] 调只认聊天窗的方法前定下落点。聊天页上的对话（[isForeground]）让中枢的聊天窗打开它，返回 null，照旧对聊天窗做；
     * 别的对话不换走聊天窗，返回它在中枢里的编号（没开着时在后台打开或接回），调用带上 `conv_id`。
     */
    private fun chatTarget(client: ZetaHubClient, conversation: Conversation): String? {
        if (isForeground(conversation)) {
            ensureCurrentOpened(client, conversation)
            return null
        }
        convIdOf(conversation)
            ?.takeIf { it.isNotEmpty() }
            ?.let {
                return it
            }
        val spec =
            bgSpecFor(conversation)
                ?: HubBackgroundSendSpec(
                    backend = conversation.backend,
                    cwd = conversation.cwd,
                    harness = conversation.harness,
                )
        flushSettingsSync()
        return openBackgroundFor(client, conversation, spec)?.convId
            ?: error(Strings.coreConvCantOpen())
    }

    private fun JsonObject.onConv(convId: String?): JsonObject =
        if (convId == null) this else JsonObject(this + ("conv_id" to JsonPrimitive(convId)))

    private fun ensureCurrentOpened(client: ZetaHubClient, conversation: Conversation) {
        if (activeChatTarget === conversation && !convIdOf(conversation).isNullOrEmpty()) return
        flushSettingsSync()
        openCurrent(client, conversation)
    }

    /** 让中枢的聊天窗格打开 [conversation]：有会话号按会话号，否则按核心 key 接回（没有 key 时是新对话）。 */
    private fun openCurrent(client: ZetaHubClient, conversation: Conversation) {
        val token = beginOpenToken(conversation)
        val sid = conversation.sessionId
        if (!sid.isNullOrEmpty()) {
            openChat(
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
                token,
            )
        } else {
            openChat(
                client,
                conversation,
                "new",
                HubConvParams.newParams(
                    backend = conversation.backend,
                    cwd = conversation.cwd,
                    harness = conversation.harness,
                    key = conversation.view.state.key,
                ),
                token,
            )
        }
    }

    private fun isForeground(conversation: Conversation): Boolean = conversation === hub.current

    private fun registerConvId(convId: String, conversation: Conversation) {
        if (convId.isEmpty()) return
        synchronized(mapLock) { bindConvLocked(convId, conversation) }
        if (isLiveWatched(conversation)) scheduleLiveWatchSync()
    }

    private fun bindConvLocked(convId: String, conversation: Conversation) {
        val prevId = idByConv.put(conversation, convId)
        if (prevId != null && prevId != convId) {
            convById.remove(prevId, conversation)
            lastProjectionSeq.remove(prevId)
        }
        val prevConv = convById.put(convId, conversation)
        if (prevConv != null && prevConv !== conversation && idByConv[prevConv] == convId) {
            idByConv.remove(prevConv)
        }
    }

    private fun unregisterConv(conversation: Conversation): String? =
        synchronized(mapLock) {
                val id = idByConv.remove(conversation)
                if (id != null) {
                    convById.remove(id, conversation)
                    lastProjectionSeq.remove(id)
                }
                id
            }
            .also { if (it != null && isLiveWatched(conversation)) scheduleLiveWatchSync() }

    private fun unregisterConvId(convId: String) {
        if (convId.isEmpty()) return
        synchronized(mapLock) {
                val conv = convById.remove(convId)
                if (conv != null && idByConv[conv] == convId) {
                    idByConv.remove(conv)
                }
                lastProjectionSeq.remove(convId)
                conv
            }
            ?.let { if (isLiveWatched(it)) scheduleLiveWatchSync() }
    }

    private fun submitChatRpc(
        conversation: Conversation,
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
    ) {
        submitRpc { client -> client.call(method, params.onConv(chatTarget(client, conversation))) }
    }

    /**
     * 在对话 RPC 线程上用就绪的客户端执行 [block]。桥已关闭、排不进队或取不到就绪的客户端（中枢没起来、初始快照没拉成）时不执行 [block]，改调
     * [onUnavailable]：带回调的调用经它回一次失败，调用方不会一直等。
     */
    private fun submitRpc(
        executor: ExecutorService = rpcExecutor,
        flushSettings: Boolean = false,
        onUnavailable: (() -> Unit)? = null,
        block: (ZetaHubClient) -> Unit,
    ) {
        if (closed.get()) {
            onUnavailable?.invoke()
            return
        }
        val queued = runCatching {
            executor.execute {
                val client = if (closed.get()) null else ensureReadyClient()
                if (client == null) {
                    onUnavailable?.invoke()
                    return@execute
                }
                if (flushSettings) flushSettingsSync()
                runCatching { block(client) }
                    .onFailure { err ->
                        DiagLog.warn(
                            DiagTopic.App,
                            "zeta-hub 对话调用失败：${err.message ?: err.javaClass.simpleName}",
                        )
                    }
            }
        }
        if (queued.isFailure) onUnavailable?.invoke()
    }

    private fun ensureReadyClient(): ZetaHubClient? = binding.obtainSynced(initialSynced, "chat")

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
        private const val BG_CALL_TIMEOUT_MS = 60_000L
        private const val LONG_CALL_TIMEOUT_MS = 60_000L
        private const val MCP_CALL_TIMEOUT_MS = 150_000L
        private const val REST_EARLIER_TIMEOUT_MS = 10 * 60_000L
    }
}
