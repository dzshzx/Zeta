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
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.SetTimeZoneParamsWire
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.util.Collections
import java.util.IdentityHashMap
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.withLock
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

    fun fork(
        source: Conversation,
        child: Conversation,
        last: String,
        onForked: () -> Unit = {},
        onFailed: (String) -> Unit = {},
    )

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

    /** 当前是否有后台观察者（悬浮胶囊或数字助理面板）正在观看流式输出。 */
    val isWatchingLive: Boolean
        get() = false

    /**
     * 登记或解除后台流式观察者（数字助理面板、顶部胶囊开始看时 [watching] 为真，不看了为假）， 按引用计数维护，变化时经 `away` RPC 的 `watching`
     * 字段通知中枢放行或抑制退后台唤醒。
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

    /** 查询对话当前绑定的中枢 `conv_id`（尚未绑定时为 null）。 */
    fun convIdOf(conversation: Conversation): String? = null

    /** 经中枢 `image` RPC 按 `kind="file"` 取图（文件缺失时由中枢自动回退主对话或 [subagentId] 子代理的 ReadFrom 工具图）。 */
    fun fetchFileImage(
        convId: String? = null,
        path: String,
        subagentId: String = "",
    ): JsonObject? = null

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

    /** 换环境：撤掉桥里 [needsDebian] 认定要靠 Debian 的主机上的对话登记。 哪些主机要靠 Debian 由 [ConversationHub] 判断，这里不另判。 */
    fun dropDebianConversations(needsDebian: (backend: String) -> Boolean)

    fun detachBackend(backend: String)

    fun syncSharedFolders(folders: List<SharedFolderSpec>)

    fun syncTimeZone(timeZone: String)

    fun close()
}

/** 将 Go 共用中枢 `zeta-hub` 的对话状态、实时事件流、手机工具往返、后台无界面运行与本机 Debian 门控桥接到 Android。 */
class HubConversationBridge(
    private val hub: ConversationHub,
    private val clientProvider: () -> HubTransport,
    private val flushSettingsSync: () -> Unit = {},
) : ConversationHubBridge {
    private val main = MainHandler()
    private val mapLock = Any()
    private val inFlightLock = ReentrantLock()
    private val inFlightIdle = inFlightLock.newCondition()
    private var inFlightCount = 0

    /** 单线有序控制通道：负责 open / new / close / 环境同步 / away.watching。 */
    private val controlExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-control").apply { isDaemon = true }
    }

    private val workerSeq = AtomicInteger(0)

    /** 共享工作池：供按对话分桶的写通道与紧急交互直通通道并发执行，互不阻塞。 */
    private val workerPool: ExecutorService = Executors.newCachedThreadPool { r ->
        Thread(r, "zeta-hub-worker-${workerSeq.incrementAndGet()}").apply { isDaemon = true }
    }

    /** 取工具详情（`tool.detail`）：中枢那边只算不碰状态，不排在对话请求后面，免得确认卡和提醒跟着慢请求一起等。 */
    private val detailExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-detail").apply { isDaemon = true }
    }

    private val initialSynced = AtomicBoolean(false)
    private val closed = AtomicBoolean(false)

    /** 请了中枢整份重发聊天页（[requestResync]），还没收到整份。 */
    private val resyncPending = AtomicBoolean(false)

    // 对话与中枢 conv_id 的双向映射、在途打开令牌/等待句柄、写通道分桶、最近状态序号与前台目标，统一受 mapLock 保护
    private val convById = HashMap<String, Conversation>()
    private val idByConv = IdentityHashMap<Conversation, String>()
    /** 中枢最近一次快照/增量已纳入游标的活跃 conv_id 集合，用于识别复用已有 conv_id 时触发整份对齐。 */
    private val knownServerConvIds = HashSet<String>()
    /** 刚接管中枢已有 conv_id、等待全量快照对齐的对话，在全量到达前不应用省略字段的非全量增量。 */
    private val awaitingFullSyncConvs: MutableSet<Conversation> =
        Collections.newSetFromMap(IdentityHashMap())
    private val pendingOpenIds = IdentityHashMap<Conversation, Long>()
    private val pendingOpenFutures = IdentityHashMap<Conversation, CompletableFuture<Unit>>()
    private val convWriteLanes = IdentityHashMap<Conversation, SerialLane>()
    private var nextOpenSeq: Long = 0L
    private val lastProjectionSeq = HashMap<String, Long>()
    private var activeChatTarget: Conversation? = null

    private val watchedTasks = ConcurrentHashMap.newKeySet<String>()
    private val watchedSubagents = ConcurrentHashMap.newKeySet<String>()
    @Volatile private var watchedSwarm: Conversation? = null
    @Volatile private var watchedSwarmMember: String = ""
    private val swarmRefreshPending = AtomicBoolean(false)

    /** 后台流式观察者引用计数（[watchLive]），在 [mapLock] 里读写。 */
    private var watchingCount: Int = 0

    /** 上次经 `away` 交给中枢的 `(childPid, watching)`；null 或子进程换新 PID 时按此刻状态补交。只在控制通道线程上碰。 */
    private var sentWatching: Pair<Long, Boolean>? = null

    /** 中枢最近一次通过 `state.delta` 确认的前台对话编号（空串表示无前台对话）。只在主线程读写。 */
    private var hubForegroundConvId: String = ""

    private val phoneBridge =
        HubPhoneBridge(
            hub = hub,
            main = main,
            resolveConversation = ::resolveConversationForEvent,
            sendMcpReply = ::sendMcpReply,
            onConvClosed = { unregisterConvId(it) },
        )

    private val childObserver =
        object : HubTransport.LifecycleObserver {
            override fun onStarted(pid: Long) {
                synchronized(mapLock) { knownServerConvIds.clear() }
                if (!closed.get() && !initialSynced.get()) {
                    executeTracked(controlExecutor) { ensureReadyClient() }
                }
                // 新起的中枢不知道这边是否仍在观看后台流式输出
                scheduleWatchingSync()
            }
        }

    private val binding =
        HubClientBinding(closed, clientProvider, childObserver, ::onDelta, ::onEvent)

    /** 将监听挂到已创建的 [client] 上（幂等，不主动拉起子进程）。 */
    fun bindClient(client: HubTransport) = binding.bind(client)

    /** 构造传给 `zeta-hub` `init` 的当前手机工具配置。 */
    fun currentPhoneConfig(): PhoneConfigSpec = phoneBridge.currentPhoneConfig()

    /** 等待三类通道上已排队的对话 RPC 任务全部执行完毕（供测试确定性等待）。 */
    fun flush(timeoutMs: Long = 10_000L) {
        if (closed.get()) return
        val deadline = System.currentTimeMillis() + timeoutMs
        inFlightLock.withLock {
            while (inFlightCount > 0 && !closed.get()) {
                val remain = deadline - System.currentTimeMillis()
                if (remain <= 0L) break
                runCatching { inFlightIdle.await(remain, TimeUnit.MILLISECONDS) }
            }
        }
        val remain = (deadline - System.currentTimeMillis()).coerceAtLeast(1L)
        runCatching { controlExecutor.submit {}.get(remain, TimeUnit.MILLISECONDS) }
    }

    /** 供测试/调用方查询某个对话当前绑定的中枢 `conv_id`。 */
    override fun convIdOf(conversation: Conversation): String? =
        synchronized(mapLock) { idByConv[conversation] }

    override fun fetchFileImage(
        convId: String?,
        path: String,
        subagentId: String,
    ): JsonObject? {
        val client = ensureReadyClient() ?: return null
        val params = buildJsonObject {
            put("kind", "file")
            put("path", path)
            if (subagentId.isNotEmpty()) put("subagent_id", subagentId)
        }
            .onConv(convId?.takeIf { it.isNotEmpty() })
        return runCatching { client.call("image", params) as? JsonObject }.getOrNull()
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
        val ticket = prepareOpen(conversation) ?: return
        val params = HubConvParams.openParams(backend, sessionId, file, cwd, title, harness)
        submitControl(
            flushSettings = true,
            onUnavailable = { finishOpenTicket(conversation, ticket) },
        ) { client ->
            openChat(client, conversation, "open", params, ticket)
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
        val ticket =
            prepareOpen(conversation)
                ?: run {
                    fail()
                    return
                }
        val params = HubConvParams.newParams(backend, cwd, harness)
        submitControl(
            flushSettings = true,
            onUnavailable = {
                finishOpenTicket(conversation, ticket)
                fail()
            },
        ) { client ->
            runCatching { openChat(client, conversation, "new", params, ticket) }
                .onFailure { err ->
                    fail()
                    throw err
                }
        }
    }

    override fun fork(
        source: Conversation,
        child: Conversation,
        last: String,
        onForked: () -> Unit,
        onFailed: (String) -> Unit,
    ) {
        if (source !== hub.current) return
        val unavailable = { main.post { onFailed(Strings.coreConvHostLost()) } }
        submitConvWrite(source, flushSettings = true, onUnavailable = unavailable) { client ->
            if (source !== hub.current) return@submitConvWrite
            val params = buildJsonObject { put("last", last) }.onConv(chatTarget(client, source))
            runCatching {
                client.call("fork", params) { result -> registerForkResult(result, source, child) }
            }
                .onSuccess { main.post(onForked) }
                .onFailure { err ->
                    val detail = err.message ?: Strings.coreFailedGeneric()
                    main.post { onFailed(detail) }
                }
        }
    }

    override fun closeCurrent() {
        if (!closeCurrentTarget()) {
            closeUnboundCurrent(end = false)
            return
        }
        submitControl { client -> client.call("close") }
    }

    override fun endCurrent() {
        val convId = convIdOf(hub.current)?.takeIf { it.isNotEmpty() }
        if (!closeCurrentTarget()) {
            closeUnboundCurrent(end = true)
            return
        }
        submitControl { client ->
            runCatching { client.call("chat.end", JsonObject(emptyMap()).onConv(convId)) }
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
        submitControl { client -> client.call("bg.leave", params) }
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
        submitConvWrite(conversation, onUnavailable = unavailable) { client ->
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
        submitConvWrite(conversation, flushSettings = true, onUnavailable = unavailable) { client ->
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
        submitConvWrite(
            conversation,
            onUnavailable = { main.post { onDone(Strings.coreConvHostLost()) } },
        ) { client ->
            val err =
                deliverBackgroundSend(client, conversation, text, mode, rules, unattended, allowAll)
            main.post { onDone(err) }
        }
    }

    private fun deliverBackgroundSend(
        client: HubTransport,
        conversation: Conversation,
        text: String,
        mode: String?,
        rules: JsonObject?,
        unattended: HubUnattendedSpec?,
        allowAll: Boolean,
    ): String? {
        awaitPendingOpen(conversation)
        val convId = convIdOf(conversation).orEmpty()
        if (convId.isNotEmpty()) {
            val params =
                HubConvParams.sendParams(
                        text = text,
                        mode = mode,
                        rules = rules,
                        unattended = unattended,
                        allowAll = allowAll,
                    )
                    .onConv(convId)
            return runCatching { client.call("chat.send", params, BG_CALL_TIMEOUT_MS) }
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
        client: HubTransport,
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
        if (decoded == null) {
            registerOpenResult(res ?: return null, conversation)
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
        client: HubTransport,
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
        submitUrgent { client ->
            awaitPendingOpen(conversation)
            val convId =
                convIdOf(conversation)?.takeIf { it.isNotEmpty() }
                    ?: if (isForeground(conversation)) {
                        null
                    } else {
                        ensureBackgroundConvId(client, conversation) ?: return@submitUrgent
                    }
            client.call("interrupt", JsonObject(emptyMap()).onConv(convId))
        }
    }

    override fun leaveBackground(conversation: Conversation, force: Boolean) {
        submitConvWrite(conversation) { client ->
            if (isForeground(conversation)) return@submitConvWrite
            val convId =
                unregisterConv(conversation)?.takeIf { it.isNotEmpty() } ?: return@submitConvWrite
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

    override fun steer(conversation: Conversation) {
        submitUrgent { client ->
            awaitPendingOpen(conversation)
            val convId = convIdOf(conversation)?.takeIf { it.isNotEmpty() }
            if (convId == null && !isForeground(conversation)) return@submitUrgent
            client.call("composer.steer", JsonObject(emptyMap()).onConv(convId))
        }
    }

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
        val params = JsonObject(emptyMap()).onConv(optionalConvId(conversation))
        val obj = runCatching {
            client.call("chat.take_recalled", params) as? JsonObject
        }
            .getOrNull()
        return obj?.let(::convMessageOf)
    }

    override fun answer(conversation: Conversation, requestId: String, reply: PermissionReply) {
        val params = HubConvParams.answerParams(requestId, reply)
        submitUrgent { client ->
            awaitPendingOpen(conversation)
            val convId =
                convIdOf(conversation)?.takeIf { it.isNotEmpty() }
                    ?: if (isForeground(conversation)) {
                        null
                    } else {
                        ensureBackgroundConvId(client, conversation) ?: return@submitUrgent
                    }
            client.call("answer", params.onConv(convId))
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
        submitUrgent { client ->
            awaitPendingOpen(conversation)
            val target = optionalConvId(conversation)
            val res = runCatching {
                client.call("elicit", params.onConv(target), LONG_CALL_TIMEOUT_MS)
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
        submitConvWrite(conversation, onUnavailable = { main.post { onResult(null) } }) { client ->
            val params = buildJsonObject {
                put("target", target)
            }
                .onConv(optionalConvId(conversation))
            val res = runCatching {
                client.call("codechanges", params, LONG_CALL_TIMEOUT_MS) as? JsonObject
            }
                .getOrNull()
            val changes = res?.let(::codeChangesOf)
            main.post { onResult(changes) }
        }
    }

    override fun toolDetail(name: String, input: JsonObject?, onResult: (String?) -> Unit) {
        submitOn(detailExecutor, onUnavailable = { main.post { onResult(null) } }) { client ->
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
        submitConvWrite(conversation) { client ->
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
        submitConvWrite(conversation) { client ->
            val convId = optionalConvId(conversation)
            client.call(
                "watch",
                buildJsonObject {
                        put("kind", "output")
                        put("id", taskId)
                        put("on", watching)
                    }
                    .onConv(convId),
            )
            if (watching) fetchTaskOutput(client, conversation, taskId)
        }
    }

    override fun watchSubagent(conversation: Conversation, toolUseId: String, watching: Boolean) {
        if (watching) watchedSubagents.add(toolUseId) else watchedSubagents.remove(toolUseId)
        submitConvWrite(conversation) { client ->
            val convId = optionalConvId(conversation)
            client.call(
                "watch",
                buildJsonObject {
                        put("kind", "subagent")
                        put("id", toolUseId)
                        put("on", watching)
                    }
                    .onConv(convId),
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
        submitConvWrite(conversation) { client ->
            val convId = optionalConvId(conversation)
            client.call(
                "watch",
                buildJsonObject {
                        put("kind", "swarm")
                        put("on", watching)
                    }
                    .onConv(convId),
            )
            if (watching) fetchSwarmNow(client, conversation, watchedSwarmMember)
        }
    }

    override fun fetchSwarm(conversation: Conversation, member: String) {
        if (watchedSwarm === conversation) watchedSwarmMember = member
        submitConvWrite(conversation) { client -> fetchSwarmNow(client, conversation, member) }
    }

    override val isWatchingLive: Boolean
        get() = synchronized(mapLock) { watchingCount > 0 }

    override fun watchLive(conversation: Conversation, watching: Boolean) {
        val changed =
            synchronized(mapLock) {
                val before = watchingCount > 0
                watchingCount = (watchingCount + if (watching) 1 else -1).coerceAtLeast(0)
                before != (watchingCount > 0)
            }
        if (changed) scheduleWatchingSync()
    }

    /** 后台流式观察状态变了或子进程重启后：在控制通道线程上经 `away` RPC 携带当前 `watching` 通知中枢。 */
    private fun scheduleWatchingSync() {
        if (closed.get()) return
        executeTracked(controlExecutor) {
            val watching = isWatchingLive
            val client = if (watching) ensureReadyClient() else binding.running
            val pid = client?.currentPid() ?: return@executeTracked
            val next = pid to watching
            if (next == sentWatching || (!watching && sentWatching?.first != pid)) {
                return@executeTracked
            }
            runCatching { client.setAway(away = !hub.foreground, watching = watching) }
                .onSuccess { sentWatching = next }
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
        submitConvWrite(conversation, onUnavailable = unavailable) { client ->
            val outcome = runCatching {
                val res =
                    client.call(
                        "swarm.earlier",
                        params.onConv(optionalConvId(conversation)),
                        LONG_CALL_TIMEOUT_MS,
                    ) as? JsonObject ?: error(Strings.coreFailedGeneric())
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
        submitConvWrite(conversation, onUnavailable = unavailable) { client ->
            val err = runCatching {
                val params = buildJsonObject {
                    put("rest", rest)
                }
                    .onConv(optionalConvId(conversation))
                client.call("earlier", params, timeout)
            }
                .exceptionOrNull()
            main.post { onDone(err) }
        }
    }

    override fun handOver(conversation: Conversation) {
        submitConvWrite(conversation) { client ->
            check(isForeground(conversation)) { Strings.coreConvClosed() }
            ensureCurrentOpened(client, conversation)
            client.call("handover", JsonObject(emptyMap()).onConv(optionalConvId(conversation)))
        }
    }

    override fun readArtifact(conversation: Conversation, name: String): ArtifactContent? {
        val client = ensureReadyClient() ?: return null
        val params = buildJsonObject { put("name", name) }.onConv(optionalConvId(conversation))
        val obj = runCatching {
            client.call("chat.artifact_read", params) as? JsonObject
        }
            .getOrNull()
        return obj?.let(::artifactContentOf)
    }

    override fun syncPhoneConfig() {
        val client = binding.running ?: return
        val params = phoneBridge.buildSetConfigParams()
        submitControl { runCatching { client.call("phone.set_config", params) } }
    }

    override fun syncLocalEnv(env: LocalEnvSpec) {
        val client = binding.running ?: return
        val params = HubConvParams.localEnvParams(env)
        submitControl { runCatching { client.call("local.set_env", params) } }
    }

    override fun clearLocalEnv() {
        val client = binding.running ?: return
        submitControl { runCatching { client.call("local.clear_env") } }
    }

    override fun detachBackend(backend: String) {
        detachWhere { it.backend == backend }
    }

    override fun dropDebianConversations(needsDebian: (backend: String) -> Boolean) {
        detachWhere { needsDebian(it.backend) }
    }

    private fun detachWhere(predicate: (Conversation) -> Boolean) {
        val droppedFutures = mutableListOf<CompletableFuture<Unit>>()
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
            pendingOpenFutures.keys.filter(predicate).forEach { conv ->
                pendingOpenFutures.remove(conv)?.let(droppedFutures::add)
            }
            convWriteLanes.keys.filter(predicate).forEach(convWriteLanes::remove)
            awaitingFullSyncConvs.removeIf(predicate)
            if (activeChatTarget?.let(predicate) == true) {
                activeChatTarget = null
            }
            if (watchedSwarm?.let(predicate) == true) {
                watchedSwarm = null
                watchedSwarmMember = ""
            }
        }
        droppedFutures.forEach { it.complete(Unit) }
    }

    override fun syncSharedFolders(folders: List<SharedFolderSpec>) {
        val client = binding.running ?: return
        val params = HubConvParams.sharedFoldersParams(folders)
        submitControl { runCatching { client.call("local.set_shared_folders", params) } }
    }

    override fun syncTimeZone(timeZone: String) {
        val client = binding.running ?: return
        val params =
            HubWireJson.encodeObject(
                SetTimeZoneParamsWire.serializer(),
                SetTimeZoneParamsWire(timeZone),
            )
        submitControl { runCatching { client.call("local.set_timezone", params) } }
    }

    override fun close() {
        if (!closed.compareAndSet(false, true)) return
        binding.unbind()
        val futures =
            synchronized(mapLock) {
                pendingOpenFutures.values.toList().also { pendingOpenFutures.clear() }
            }
        futures.forEach { it.complete(Unit) }
        inFlightLock.withLock { inFlightIdle.signalAll() }
        controlExecutor.shutdownNow()
        workerPool.shutdownNow()
        detailExecutor.shutdownNow()
    }

    // ---- 状态投影与事件分发 ----

    private fun onDelta(delta: HubDelta) {
        if (closed.get()) return
        val patch = decodeOrResync { HubChatDecoder.decodeDelta(delta) } ?: return
        trackServerConvIds(patch)
        val hasChanges =
            patch.full ||
                patch.conversations.isNotEmpty() ||
                patch.removedConvIds.isNotEmpty() ||
                patch.hasForegroundConvId
        if (hasChanges) {
            postPatch(delta.seq, patch)
        } else {
            refreshWatchedExtras(currentActiveTarget())
        }
    }

    private fun trackServerConvIds(patch: HubChatPatch) {
        synchronized(mapLock) {
            if (patch.full) knownServerConvIds.clear()
            for (chat in patch.conversations) {
                if (chat.convId.isNotEmpty()) knownServerConvIds.add(chat.convId)
            }
            knownServerConvIds.removeAll(patch.removedConvIds.toSet())
        }
    }

    private data class ProjectionTarget(val conv: Conversation, val lazyCreated: Boolean)

    private fun postPatch(seq: Long, patch: HubChatPatch) {
        main.post { applyOnMain(seq, patch) }
    }

    private fun applyOnMain(seq: Long, patch: HubChatPatch) {
        if (closed.get()) return
        if (patch.full) {
            resyncPending.set(false)
            synchronized(mapLock) { awaitingFullSyncConvs.clear() }
        }
        if (patch.hasForegroundConvId) {
            hubForegroundConvId = patch.foregroundConvId.orEmpty()
        }
        if (patch.full) {
            reconcileRemovedOnFull(seq, patch.conversations.mapTo(HashSet()) { it.convId })
        }
        if (patch.removedConvIds.isNotEmpty()) {
            handleRemovedConvIds(patch.removedConvIds)
        }
        val current = currentActiveTarget()
        var refreshedCurrent = false
        for (chat in patch.conversations) {
            val target = resolveOrCreateProjectionTarget(chat) ?: continue
            recordProjectionSeq(chat.convId, seq)
            if (!applyProjectionOrResync(patch, target, chat)) return
            if (target.conv === current) {
                refreshWatchedExtras(target.conv)
                refreshedCurrent = true
            }
        }
        if (!refreshedCurrent) refreshWatchedExtras(current)
    }

    private fun applyProjectionOrResync(
        patch: HubChatPatch,
        target: ProjectionTarget,
        chat: HubChatState,
    ): Boolean {
        val needsFullSync =
            target.lazyCreated || synchronized(mapLock) { target.conv in awaitingFullSyncConvs }
        val incomplete =
            !patch.full &&
                needsFullSync &&
                (chat.itemChanges.firstOrNull()?.full != true || chat.omittedFields.isNotEmpty())
        if (incomplete) {
            DiagLog.warn(
                DiagTopic.App,
                if (target.lazyCreated) "增量懒建活跃对话缺少完整历史或省略字段，请 zeta-hub 整份重发"
                else "新绑定已有对话在全量对齐前收到不完整增量，请 zeta-hub 整份重发",
            )
            requestResync()
            return false
        }
        val itemsOk = target.conv.applyHubProjection(chat)
        if (!itemsOk) {
            DiagLog.warn(DiagTopic.App, "对话条目的增量和这边的对不上，请 zeta-hub 整份重发")
            requestResync()
            return false
        }
        return true
    }

    private fun resolveOrCreateProjectionTarget(chat: HubChatState): ProjectionTarget? {
        val convId = chat.convId
        if (convId.isEmpty()) return null
        synchronized(mapLock) { convById[convId] }
            ?.let {
                return ProjectionTarget(it, lazyCreated = false)
            }
        if (!shouldLazyCreate(chat)) return null
        val created =
            Conversation(
                hub = hub,
                cwd = chat.state.cwd.ifEmpty { hub.defaultCwd(chat.backend) },
                sessionId = chat.state.session?.takeIf { it.isNotEmpty() },
                title = chat.state.title,
                backend = chat.backend,
                harness = chat.state.harness.ifEmpty { hub.defaultHarness(chat.backend) },
            )
        registerConvId(convId, created)
        hub.park(created)
        return ProjectionTarget(created, lazyCreated = true)
    }

    private fun shouldLazyCreate(chat: HubChatState): Boolean {
        if (chat.backend.isEmpty() || chat.convId == hubForegroundConvId) return false
        if (hub.remoteHost(chat.backend)?.connected == false) return false
        return chat.opening ||
            chat.state.busy ||
            chat.state.prompts.isNotEmpty() ||
            chat.state.tasks.any { it.running } ||
            (chat.state.swarm?.workingCount ?: 0) > 0
    }

    private fun reconcileRemovedOnFull(seq: Long, activeIds: Set<String>) {
        val staleIds =
            synchronized(mapLock) {
                convById.entries
                    .filter { (id, conv) ->
                        val projected = lastProjectionSeq[id] ?: 0L
                        id !in activeIds && conv !in pendingOpenIds && projected in 1L until seq
                    }
                    .map { (id, _) -> id }
            }
        if (staleIds.isNotEmpty()) handleRemovedConvIds(staleIds)
    }

    private fun handleRemovedConvIds(removedIds: List<String>) {
        for (convId in removedIds) {
            val conv = unregisterConvId(convId) ?: continue
            if (conv !== hub.current) {
                conv.applyHubClosed()
                hub.unpark(conv)
            }
        }
    }

    private fun currentActiveTarget(): Conversation =
        synchronized(mapLock) { activeChatTarget } ?: hub.current

    private fun recordProjectionSeq(convId: String, seq: Long) {
        if (seq <= 0L) return
        synchronized(mapLock) {
            val prev = lastProjectionSeq[convId] ?: 0L
            if (seq > prev) lastProjectionSeq[convId] = seq
        }
    }

    private fun isStaleEvent(event: HubEvent): Boolean {
        if (event.seq <= 0L || event.convId.isEmpty()) return false
        val projected = synchronized(mapLock) { lastProjectionSeq[event.convId] ?: 0L }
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

    /** 请客户端经 `state.delta(since=0)` 重新拉取整份状态对齐；已经请了、还没收到整份时不再重复请。 */
    private fun requestResync() {
        if (!resyncPending.compareAndSet(false, true)) return
        val client = binding.running
        if (client != null) {
            client.requestSnapshot()
            return
        }
        submitControl(onUnavailable = { resyncPending.set(false) }) { ready ->
            ready.requestSnapshot()
        }
    }

    private fun refreshWatchedExtras(target: Conversation) {
        val client = binding.running ?: return
        if (watchedTasks.isNotEmpty() || watchedSubagents.isNotEmpty()) {
            val tasks = watchedTasks.toList()
            val agents = watchedSubagents.toList()
            executeTracked(laneFor(target)) {
                tasks.forEach { fetchTaskOutput(client, target, it) }
                agents.forEach { fetchSubagent(client, target, it) }
            }
        }
        if (watchedSwarm === target) scheduleSwarmRefresh(client)
    }

    private fun scheduleSwarmRefresh(client: HubTransport) {
        if (closed.get() || !swarmRefreshPending.compareAndSet(false, true)) return
        val target = watchedSwarm
        if (target == null) {
            swarmRefreshPending.set(false)
            return
        }
        val queued =
            executeTracked(laneFor(target)) {
                swarmRefreshPending.set(false)
                if (closed.get()) return@executeTracked
                val watched = watchedSwarm ?: return@executeTracked
                if (watched !== currentActiveTarget()) return@executeTracked
                fetchSwarmNow(client, watched, watchedSwarmMember)
            }
        if (!queued) swarmRefreshPending.set(false)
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
            answer = event.answer,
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

    private fun fetchTaskOutput(client: HubTransport, conv: Conversation, taskId: String) {
        val params = buildJsonObject { put("task", taskId) }.onConv(optionalConvId(conv))
        val res =
            runCatching { client.call("taskoutput", params) as? JsonObject }.getOrNull() ?: return
        if (!res.flag("got")) return
        val output = taskOutputOf(res)
        main.post { conv.coreTaskOutput(taskId, output) }
    }

    private fun fetchSubagent(client: HubTransport, conv: Conversation, toolUseId: String) {
        val params = buildJsonObject { put("tool_use_id", toolUseId) }.onConv(optionalConvId(conv))
        val res =
            runCatching { client.call("subagent", params) as? JsonObject }.getOrNull() ?: return
        val items =
            (res["items"] as? JsonArray).orEmpty().filterIsInstance<JsonObject>().map {
                com.dzshzx.zeta.core.chatItemOf(it, conv.view.state.key)
            }
        val sub = convSubagentOf(toolUseId, res, items)
        main.post { conv.coreSubagent(sub) }
    }

    private fun fetchSwarmNow(client: HubTransport, conv: Conversation, member: String) {
        val params = buildJsonObject {
            if (member.isNotEmpty()) put("member", member)
        }
            .onConv(optionalConvId(conv))
        val res = runCatching { client.call("swarm", params) as? JsonObject }.getOrNull() ?: return
        val page = HubChatDecoder.decodeSwarmPage(res)
        conv.coreSwarmBoard(page)
    }

    private class OpenTicket(val token: Long, val future: CompletableFuture<Unit>)

    private fun prepareOpen(conversation: Conversation): OpenTicket? {
        var replaced: CompletableFuture<Unit>? = null
        val ticket =
            synchronized(mapLock) {
                if (conversation !== hub.current) {
                    null
                } else {
                    activeChatTarget = conversation
                    val future = CompletableFuture<Unit>()
                    replaced = pendingOpenFutures.put(conversation, future)
                    val token = ++nextOpenSeq
                    pendingOpenIds[conversation] = token
                    OpenTicket(token, future)
                }
            }
        replaced?.complete(Unit)
        return ticket
    }

    private fun beginOpenTicket(conversation: Conversation): OpenTicket {
        var replaced: CompletableFuture<Unit>? = null
        val ticket =
            synchronized(mapLock) {
                val future = CompletableFuture<Unit>()
                replaced = pendingOpenFutures.put(conversation, future)
                val token = ++nextOpenSeq
                pendingOpenIds[conversation] = token
                OpenTicket(token, future)
            }
        replaced?.complete(Unit)
        return ticket
    }

    private fun finishOpenTicket(conversation: Conversation, ticket: OpenTicket) {
        synchronized(mapLock) {
            if (pendingOpenIds[conversation] == ticket.token) pendingOpenIds.remove(conversation)
            if (pendingOpenFutures[conversation] === ticket.future) {
                pendingOpenFutures.remove(conversation)
            }
        }
        ticket.future.complete(Unit)
    }

    private fun awaitPendingOpen(conversation: Conversation) {
        val future = synchronized(mapLock) { pendingOpenFutures[conversation] } ?: return
        runCatching { future.get(ZetaHubClient.DEFAULT_CALL_TIMEOUT_MS, TimeUnit.MILLISECONDS) }
    }

    private fun openChat(
        client: HubTransport,
        conversation: Conversation,
        method: String,
        params: JsonObject,
        ticket: OpenTicket,
    ) {
        val ready =
            synchronized(mapLock) {
                if (conversation !== hub.current || pendingOpenIds[conversation] != ticket.token) {
                    if (pendingOpenIds[conversation] == ticket.token) {
                        pendingOpenIds.remove(conversation)
                    }
                    if (activeChatTarget === conversation) activeChatTarget = null
                    false
                } else {
                    activeChatTarget = conversation
                    true
                }
            }
        if (!ready) {
            finishOpenTicket(conversation, ticket)
            return
        }
        try {
            client.call(method, params) { result ->
                registerOpenResult(result, conversation, ticket.token)
            }
        } finally {
            finishOpenTicket(conversation, ticket)
        }
    }

    private fun registerOpenResult(
        result: JsonElement,
        conversation: Conversation,
        token: Long? = null,
    ) {
        val convId = (result as? JsonObject)?.str("conv_id").orEmpty()
        if (convId.isEmpty()) return
        val (replaced, needsResync) =
            synchronized(mapLock) {
                if (token != null) {
                    if (pendingOpenIds[conversation] != token) return
                    pendingOpenIds.remove(conversation)
                }
                val existedOnServer = convId in knownServerConvIds
                val prev = bindConvLocked(convId, conversation)
                val needsResync = prev != null || existedOnServer
                if (needsResync) awaitingFullSyncConvs.add(conversation)
                prev to needsResync
            }
        replaced?.let { main.post { hub.unpark(it) } }
        if (needsResync) requestResync()
    }

    private fun registerForkResult(
        result: JsonElement,
        source: Conversation,
        child: Conversation,
    ) {
        val convId = (result as? JsonObject)?.str("conv_id").orEmpty()
        if (convId.isEmpty()) return
        val (replaced, needsResync) =
            synchronized(mapLock) {
                if (hub.current === source) {
                    activeChatTarget = child
                }
                val existedOnServer = convId in knownServerConvIds
                val prev = bindConvLocked(convId, child)
                val needsResync = prev != null || existedOnServer
                if (needsResync) awaitingFullSyncConvs.add(child)
                prev to needsResync
            }
        replaced?.let { main.post { hub.unpark(it) } }
        if (needsResync) requestResync()
    }

    private fun closeCurrentTarget(): Boolean {
        val current = hub.current
        var droppedFuture: CompletableFuture<Unit>? = null
        val closed =
            synchronized(mapLock) {
                if (activeChatTarget !== current) {
                    false
                } else {
                    activeChatTarget = null
                    pendingOpenIds.remove(current)
                    droppedFuture = pendingOpenFutures.remove(current)
                    if (watchedSwarm === current) {
                        watchedSwarm = null
                        watchedSwarmMember = ""
                    }
                    true
                }
            }
        droppedFuture?.complete(Unit)
        if (closed) unregisterConv(current)
        return closed
    }

    /**
     * 对 [conversation] 调按对话寻址的方法前定下落点：先等待同对话在途打开完成；聊天页上的对话（[isForeground]）确保中枢聊天窗打开它，
     * 其余对话在后台打开或接回；只要已知中枢编号就显式返回该 `conv_id`，避免切对话并发窗口中空 `conv_id` 串台到新前台。
     */
    private fun chatTarget(client: HubTransport, conversation: Conversation): String? {
        awaitPendingOpen(conversation)
        if (isForeground(conversation)) {
            ensureCurrentOpened(client, conversation)
            return convIdOf(conversation)?.takeIf { it.isNotEmpty() }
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

    private fun optionalConvId(conversation: Conversation): String? =
        convIdOf(conversation)?.takeIf { it.isNotEmpty() }

    private fun JsonObject.onConv(convId: String?): JsonObject =
        if (convId == null) this else JsonObject(this + ("conv_id" to JsonPrimitive(convId)))

    private fun ensureCurrentOpened(client: HubTransport, conversation: Conversation) {
        val alreadyOpen =
            synchronized(mapLock) {
                activeChatTarget === conversation && !idByConv[conversation].isNullOrEmpty()
            }
        if (alreadyOpen) return
        flushSettingsSync()
        openCurrent(client, conversation)
    }

    /** 让中枢的聊天窗格打开 [conversation]：有会话号按会话号，否则按核心 key 接回（没有 key 时是新对话）。 */
    private fun openCurrent(client: HubTransport, conversation: Conversation) {
        val ticket = beginOpenTicket(conversation)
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
                ticket,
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
                ticket,
            )
        }
    }

    private fun isForeground(conversation: Conversation): Boolean = conversation === hub.current

    private fun registerConvId(convId: String, conversation: Conversation) {
        if (convId.isEmpty()) return
        val replaced = synchronized(mapLock) { bindConvLocked(convId, conversation) }
        replaced?.let { main.post { hub.unpark(it) } }
    }

    private fun bindConvLocked(convId: String, conversation: Conversation): Conversation? {
        val prevId = idByConv.put(conversation, convId)
        if (prevId != null && prevId != convId) {
            convById.remove(prevId, conversation)
            lastProjectionSeq.remove(prevId)
        }
        val prevConv = convById.put(convId, conversation)
        if (prevConv != null && prevConv !== conversation) {
            if (idByConv[prevConv] == convId) idByConv.remove(prevConv)
            awaitingFullSyncConvs.remove(prevConv)
            return prevConv
        }
        return null
    }

    private fun unregisterConv(conversation: Conversation): String? =
        synchronized(mapLock) {
            val id = idByConv.remove(conversation)
            if (id != null) {
                convById.remove(id, conversation)
                lastProjectionSeq.remove(id)
            }
            convWriteLanes.remove(conversation)
            awaitingFullSyncConvs.remove(conversation)
            id
        }

    private fun unregisterConvId(convId: String): Conversation? {
        if (convId.isEmpty()) return null
        return synchronized(mapLock) {
            val conv = convById.remove(convId)
            if (conv != null && idByConv[conv] == convId) {
                idByConv.remove(conv)
                convWriteLanes.remove(conv)
                awaitingFullSyncConvs.remove(conv)
            }
            if (conv != null && activeChatTarget === conv) {
                activeChatTarget = null
            }
            lastProjectionSeq.remove(convId)
            conv
        }
    }

    private fun laneFor(conversation: Conversation): SerialLane =
        synchronized(mapLock) { convWriteLanes.getOrPut(conversation) { SerialLane(workerPool) } }

    private fun submitChatRpc(
        conversation: Conversation,
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
    ) {
        submitConvWrite(conversation) { client ->
            client.call(method, params.onConv(chatTarget(client, conversation)))
        }
    }

    private fun submitControl(
        flushSettings: Boolean = false,
        onUnavailable: (() -> Unit)? = null,
        block: (HubTransport) -> Unit,
    ) = submitOn(controlExecutor, flushSettings, onUnavailable, block)

    private fun submitConvWrite(
        conversation: Conversation,
        flushSettings: Boolean = false,
        onUnavailable: (() -> Unit)? = null,
        block: (HubTransport) -> Unit,
    ) = submitOn(laneFor(conversation), flushSettings, onUnavailable, block)

    private fun submitUrgent(
        onUnavailable: (() -> Unit)? = null,
        block: (HubTransport) -> Unit,
    ) = submitOn(workerPool, flushSettings = false, onUnavailable = onUnavailable, block = block)

    /**
     * 在指定调度器上用就绪的客户端执行 [block]。桥已关闭、排不进队或取不到就绪的客户端（中枢没起来、初始快照没拉成）时不执行 [block]， 改调
     * [onUnavailable]：带回调的调用经它回一次失败，调用方不会一直等。
     */
    private fun submitOn(
        dispatcher: java.util.concurrent.Executor,
        flushSettings: Boolean = false,
        onUnavailable: (() -> Unit)? = null,
        block: (HubTransport) -> Unit,
    ) {
        if (closed.get()) {
            onUnavailable?.invoke()
            return
        }
        val queued =
            executeTracked(dispatcher) {
                val client = if (closed.get()) null else ensureReadyClient()
                if (client == null) {
                    onUnavailable?.invoke()
                    return@executeTracked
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
        if (!queued) onUnavailable?.invoke()
    }

    private fun executeTracked(
        dispatcher: java.util.concurrent.Executor,
        task: () -> Unit,
    ): Boolean {
        inFlightLock.withLock {
            if (closed.get()) return false
            inFlightCount++
        }
        val queued = runCatching {
            dispatcher.execute {
                try {
                    task()
                } finally {
                    finishTrackedTask()
                }
            }
        }
        if (queued.isFailure) {
            finishTrackedTask()
            return false
        }
        return true
    }

    private fun finishTrackedTask() {
        inFlightLock.withLock {
            inFlightCount--
            if (inFlightCount <= 0) {
                inFlightCount = 0
                inFlightIdle.signalAll()
            }
        }
    }

    private fun ensureReadyClient(): HubTransport? = binding.obtainSynced(initialSynced, "chat")

    override fun mcpStatus(conversation: Conversation): List<McpServer> =
        mcpServersOf(callMcp(conversation, "chat.mcp_status", JsonObject(emptyMap())))

    override fun mcpToggle(
        conversation: Conversation,
        name: String,
        enabled: Boolean,
    ): List<McpServer> =
        mcpServersOf(
            callMcp(
                conversation,
                "chat.mcp_toggle",
                buildJsonObject {
                    put("name", name)
                    put("enabled", enabled)
                },
            ),
        )

    override fun mcpReconnect(conversation: Conversation, name: String): List<McpServer> =
        mcpServersOf(
            callMcp(conversation, "chat.mcp_reconnect", buildJsonObject { put("name", name) }),
        )

    override fun mcpLogout(conversation: Conversation, name: String): List<McpServer> =
        mcpServersOf(
            callMcp(conversation, "chat.mcp_logout", buildJsonObject { put("name", name) }),
        )

    override fun mcpLogin(conversation: Conversation, name: String): McpLogin =
        mcpLoginOf(callMcp(conversation, "chat.mcp_login", buildJsonObject { put("name", name) }))

    override fun mcpLoginCallback(
        conversation: Conversation,
        name: String,
        callbackUrl: String,
    ): List<McpServer> =
        mcpServersOf(
            callMcp(
                conversation,
                "chat.mcp_login_callback",
                buildJsonObject {
                    put("name", name)
                    put("callback_url", callbackUrl)
                },
            ),
        )

    private fun callMcp(
        conversation: Conversation,
        method: String,
        params: JsonObject,
    ): JsonObject? {
        val client = ensureReadyClient() ?: error(Strings.coreConvHostLost())
        return client.call(method, params.onConv(optionalConvId(conversation)), MCP_CALL_TIMEOUT_MS)
            as? JsonObject
    }

    /** 基于共享线程池的单对话串行执行桶：保证同一对话的写操作先进先出，同时不阻塞其他对话。 */
    private class SerialLane(private val pool: ExecutorService) : java.util.concurrent.Executor {
        private val queue = ArrayDeque<Runnable>()
        private var running = false

        override fun execute(command: Runnable) {
            val start =
                synchronized(queue) {
                    queue.addLast(command)
                    if (running) {
                        false
                    } else {
                        running = true
                        true
                    }
                }
            if (start) scheduleNext()
        }

        private fun scheduleNext() {
            val next =
                synchronized(queue) {
                    if (queue.isEmpty()) {
                        running = false
                        null
                    } else {
                        queue.removeFirst()
                    }
                } ?: return
            try {
                pool.execute {
                    try {
                        next.run()
                    } finally {
                        scheduleNext()
                    }
                }
            } catch (err: RuntimeException) {
                synchronized(queue) {
                    running = false
                    queue.clear()
                }
                throw err
            }
        }
    }

    companion object {
        private const val BG_CALL_TIMEOUT_MS = 60_000L
        private const val LONG_CALL_TIMEOUT_MS = 60_000L
        private const val MCP_CALL_TIMEOUT_MS = 150_000L
        private const val REST_EARLIER_TIMEOUT_MS = 10 * 60_000L
    }
}
