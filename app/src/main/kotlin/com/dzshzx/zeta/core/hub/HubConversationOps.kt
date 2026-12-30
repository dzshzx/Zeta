package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.ActionConfirm
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.NoticeDetailData
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.PhoneRegistry
import com.dzshzx.zeta.core.ToolDetailData
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.conv.AgentTreeMessageContent
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ConvImage
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.SubagentControls
import com.dzshzx.zeta.core.conv.SwarmEarlierReply
import com.dzshzx.zeta.core.conv.artifactContentOf
import com.dzshzx.zeta.core.conv.convMessageOf
import com.dzshzx.zeta.core.conv.toConvSubagent
import com.dzshzx.zeta.core.conv.toTaskOutput
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.NoticeDetailReplyWire
import com.dzshzx.zeta.core.hub.wire.SetTimeZoneParamsWire
import com.dzshzx.zeta.core.hub.wire.SubagentPageWire
import com.dzshzx.zeta.core.hub.wire.TaskOutputReplyWire
import com.dzshzx.zeta.core.hub.wire.ToolDetailReplyWire
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.toChatItem
import com.dzshzx.zeta.core.toFileActivityViewOrNull
import com.dzshzx.zeta.core.toFileDiff
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.PhoneToolCatalog
import java.util.Collections
import java.util.IdentityHashMap
import java.util.concurrent.CompletableFuture
import java.util.concurrent.Executor
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * 统一 [HubBridge] 的对话桥接与投影分发子模块：
 * - 焦点控制（`open`/`new`/`close`）与环境同步直走 [HubBridgeRuntime] 单一有序控制队列；
 * - 以 [ConversationStore.current] 与中枢 `hubForegroundConvId` 为唯一前台真相源；
 * - 逐对话写操作走按 [Conversation] 分桶的 [HubBridgeRuntime.SerialLane]，紧急交互直通工作池。
 */
class HubConversationOps
internal constructor(
    private val conversations: ConversationStore?,
    private val deviceSettings: DeviceSettingsStore?,
    phoneToolsEnabled: () -> Boolean,
    phoneRegistry: PhoneRegistry?,
    private val runtime: HubBridgeRuntime,
    deviceName: () -> String = { "" },
    deviceId: () -> String = { "" },
    phoneInstructions: () -> String = { PhoneToolCatalog.INSTRUCTIONS },
    phoneKeepAlive: () -> Boolean = { false },
    onPhoneCallReceived: () -> Unit = {},
    onPhoneProviderReady: (String) -> Unit = {},
) {
    private val mapLock = Any()
    private val detailLane = runtime.newLane()
    private val resyncPending = AtomicBoolean(false)

    private data class RecentlyClosedConv(val conv: Conversation, val closedSeq: Long)

    private val convById = HashMap<String, Conversation>()
    private val idByConv = IdentityHashMap<Conversation, String>()
    private val recentlyClosedById = LinkedHashMap<String, RecentlyClosedConv>()
    private val knownServerConvIds = HashSet<String>()
    private val awaitingFullSyncConvs: MutableSet<Conversation> =
        Collections.newSetFromMap(IdentityHashMap())
    private val pendingOpenIds = IdentityHashMap<Conversation, Long>()
    private val pendingOpenFutures = IdentityHashMap<Conversation, CompletableFuture<Unit>>()
    private val convWriteLanes = IdentityHashMap<Conversation, HubBridgeRuntime.SerialLane>()
    private val pendingSends = IdentityHashMap<Conversation, Int>()
    private var nextOpenSeq: Long = 0L

    @Volatile internal var pendingOpenWaitMs: Long = ZetaHubClient.DEFAULT_CALL_TIMEOUT_MS

    private var hubForegroundConvId: String = ""

    private val taskOutputRefresher = WatchedSetRefresher(fetchItem = ::fetchTaskOutput)
    private val subagentRefresher = WatchedSetRefresher(fetchItem = ::fetchSubagent)
    private val swarmBoard =
        WatchedBoard(
            "swarm",
            fetch = ::fetchSwarmNow,
            onError = { conv, _, msg -> conv.coreSwarmBoardError(msg) },
        )
    private val agentTreeBoard =
        WatchedBoard(
            "agent_tree",
            fetch = ::fetchAgentTreeNow,
            onError = { conv, _, msg -> conv.coreAgentTreeBoardError(msg) },
        )
    private val workflowBoard =
        WatchedBoard(
            "workflow",
            perItem = true,
            fetch = ::fetchWorkflowNow,
            onError = { conv, runId, msg -> conv.coreWorkflowPageError(runId, msg) },
        )
    private val watchedBoards = listOf(swarmBoard, agentTreeBoard, workflowBoard)

    private var watchingCount: Int = 0
    private val watchLiveCounts = IdentityHashMap<Conversation, Int>()
    private val activeDetailWatchers = IdentityHashMap<Conversation, MutableSet<String>>()
    private var sentWatching: Pair<Long, Boolean>? = null

    private val phoneBridge =
        HubPhoneBridge(
            phoneToolsEnabled = phoneToolsEnabled,
            phoneRegistry = phoneRegistry,
            main = runtime.main,
            resolveConversation = ::resolveConversationForEvent,
            sendMcpReply = ::sendMcpReply,
            onConvClosed = { unregisterConvId(it) },
            deviceName = deviceName,
            deviceId = deviceId,
            instructions = phoneInstructions,
            onProviderReady = onPhoneProviderReady,
            phoneKeepAlive = phoneKeepAlive,
            onPhoneCallReceived = onPhoneCallReceived,
        )

    fun currentPhoneConfig(): PhoneConfigSpec = phoneBridge.currentPhoneConfig()

    /** 若 `zeta-hub` 正在运行则发送 `phone.sync_notifications` 批次；未运行时直接返回 null，绝不拉起子进程或唤醒远端核心。 */
    fun syncNotifications(params: JsonObject): JsonObject? {
        val client = runtime.binding.running ?: return null
        return runCatching { client.call("phone.sync_notifications", params) as? JsonObject }
            .getOrNull()
    }

    fun convIdOf(conversation: Conversation): String? =
        synchronized(mapLock) { idByConv[conversation] }

    fun fetchFileImage(
        convId: String? = null,
        path: String,
        subagentId: String = "",
        maxEdge: Int = 0,
        minEdge: Int = 0,
    ): JsonObject? {
        val client = runtime.ensureReadyClient("chat") ?: return null
        val params = buildJsonObject {
            put("kind", "file")
            put("path", path)
            if (subagentId.isNotEmpty()) put("subagent_id", subagentId)
            if (maxEdge > 0) put("max_edge", maxEdge)
            if (minEdge > 0) put("min_edge", minEdge)
        }
            .onConv(convId?.takeIf { it.isNotEmpty() })
        return runCatching { client.call("image", params) as? JsonObject }.getOrNull()
    }

    /**
     * 中枢子进程起来了（首次或重启）。这里不清 [knownServerConvIds] 与 [awaitingFullSyncConvs]：新进程的整份快照到了时
     * [trackServerConvIds] 与 [applyOnMain] 会照它重建。这个回调在启动的那个线程上、子进程已可用之后才执行，别的线程可能已经
     * 拉到并解码了首份快照，这时再清就把刚记下的对话抹掉，重开这些已有对话时不再整份重同步，历史和命令补不上。 重启后到新快照之前留着的旧记录，最多让重开时多要一次整份快照。
     */
    fun onStarted() {
        scheduleWatchingSync()
    }

    fun onClosed() {
        val futures =
            synchronized(mapLock) {
                recentlyClosedById.clear()
                pendingOpenFutures.values.toList().also { pendingOpenFutures.clear() }
            }
        futures.forEach { it.complete(Unit) }
    }

    /** 尽力等待控制队列与在途任务完成，到时限就返回（对话收尾用，等不完也照常往下走）。 */
    fun awaitIdle(timeoutMs: Long = 10_000L): String? = runtime.awaitIdle(timeoutMs)

    fun openSession(
        conversation: Conversation,
        backend: String,
        sessionId: String,
        file: String?,
        cwd: String,
        title: String,
        harness: String,
    ) {
        val ticket = issueOpenTicket(conversation, requireForeground = true) ?: return
        val params = HubConvParams.openParams(backend, sessionId, file, cwd, title, harness)
        submitControl(onUnavailable = { finishOpenTicket(conversation, ticket) }) { client ->
            openChat(client, conversation, "open", params, ticket)
        }
    }

    fun startNew(
        conversation: Conversation,
        backend: String,
        cwd: String,
        harness: String,
        onFailed: () -> Unit = {},
    ) {
        val fail = { runtime.main.post(onFailed) }
        val ticket =
            issueOpenTicket(conversation, requireForeground = true)
                ?: run {
                    fail()
                    return
                }
        val params = HubConvParams.newParams(backend, cwd, harness)
        submitControl(
            onUnavailable = {
                finishOpenTicket(conversation, ticket)
                fail()
            },
        ) { client ->
            val outcome = runCatching {
                openChat(client, conversation, "new", params, ticket)
            }
                .onFailure { err ->
                    fail()
                    throw err
                }
                .getOrThrow()
            when (outcome) {
                OpenOutcome.Bound -> runtime.main.post { conversation.onBlankOpened() }
                OpenOutcome.Unbound -> fail()
                OpenOutcome.Stale -> Unit
            }
        }
    }

    /**
     * 从 [source] 分叉出 [child]。`fork` 会换掉中枢的前台对话，所以和 `open`/`new` 一样走控制队列串行， 并给 [child]
     * 签发打开票据；只有中枢返回的 `conv_id` 登记成功才回调 [onForked]，否则回调 [onFailed]，说明为 null 时是用户已经切走、
     * 分叉作废，不用告诉他。两个回调恰好来一个，调用方据此放开 [child]。
     */
    fun fork(
        source: Conversation,
        child: Conversation,
        last: String,
        onForked: () -> Unit = {},
        onFailed: (String?) -> Unit = {},
    ) {
        val abandoned = { runtime.main.post { onFailed(null) } }
        if (source !== conversations?.current) return abandoned()
        val ticket = issueOpenTicket(child, requireForeground = false) ?: return abandoned()
        val unavailable = {
            finishOpenTicket(child, ticket)
            runtime.main.post { onFailed(Strings.coreConvHostLost()) }
        }
        submitControl(onUnavailable = unavailable) { client ->
            runCatching { forkOnControl(client, source, child, last, ticket) }
                .onSuccess { outcome ->
                    when (outcome) {
                        OpenOutcome.Bound -> runtime.main.post(onForked)
                        OpenOutcome.Unbound ->
                            runtime.main.post { onFailed(Strings.coreConvCantOpen()) }
                        OpenOutcome.Stale -> abandoned()
                    }
                }
                .onFailure { err ->
                    val detail = err.message ?: Strings.coreFailedGeneric()
                    runtime.main.post { onFailed(detail) }
                }
        }
    }

    private fun forkOnControl(
        client: HubTransport,
        source: Conversation,
        child: Conversation,
        last: String,
        ticket: OpenTicket,
    ): OpenOutcome {
        try {
            val ready =
                synchronized(mapLock) {
                    source === conversations?.current && pendingOpenIds[child] == ticket.token
                }
            if (!ready) return OpenOutcome.Stale
            val sourceConvId =
                if (isForeground(source)) {
                    ensureCurrentOpened(client, source)
                    optionalConvId(source)
                } else {
                    return OpenOutcome.Stale
                }
            if (!isForeground(source)) return OpenOutcome.Stale
            val params = buildJsonObject { put("last", last) }.onConv(sourceConvId)
            var outcome = OpenOutcome.Unbound
            client.call("fork", params) { result ->
                outcome =
                    openOutcomeOf(
                        result,
                        registerOpenResult(
                            result = result,
                            conversation = child,
                            foreground = true,
                            foregroundTarget = source,
                            token = ticket.token,
                        ),
                    )
            }
            return outcome
        } finally {
            finishOpenTicket(child, ticket)
        }
    }

    fun closeCurrent() {
        val target = detachCurrentForeground()
        if (!target.wasForeground) {
            closeUnboundCurrent(end = false)
            return
        }
        submitControl { client -> client.call("close") }
    }

    fun end(
        conversation: Conversation,
        confirmed: Boolean = false,
        onConfirm: (ActionConfirm) -> Unit = {},
        onFailed: (String) -> Unit = {},
    ): Boolean {
        val convId = convIdOf(conversation)?.takeIf { it.isNotEmpty() } ?: return false
        val params = buildJsonObject { if (confirmed) put("confirmed", true) }.onConv(convId)
        val unavailable = { runtime.main.post { onFailed(Strings.coreConvHostLost()) } }
        submitControl(onUnavailable = unavailable) { client ->
            runCatching { HubChatDecoder.decodeActionConfirm(client.call("chat.end", params)) }
                .onSuccess { confirm ->
                    if (confirm != null) {
                        runtime.main.post { onConfirm(confirm) }
                    }
                }
                .onFailure { err ->
                    val detail = err.message ?: Strings.coreFailedGeneric()
                    DiagLog.warn(DiagTopic.App, "chat.end 失败（conv=$convId）：$detail")
                    runtime.main.post { onFailed(detail) }
                }
        }
        return true
    }

    fun endCurrent() {
        val target = detachCurrentForeground()
        if (!target.wasForeground) {
            closeUnboundCurrent(end = true)
            return
        }
        submitControl { client ->
            runCatching {
                client.call(
                    "chat.end",
                    buildJsonObject { put("confirmed", true) }.onConv(target.convId),
                )
            }
            client.call("close")
        }
    }

    private fun bgLeaveParams(convId: String, force: Boolean): JsonObject =
        if (force) {
            buildJsonObject {
                put("conv_id", convId)
                put("force", true)
            }
        } else {
            HubConvParams.refParams(convId)
        }

    private fun closeUnboundCurrent(end: Boolean) {
        val current = conversations?.current ?: return
        val convId = unregisterConv(current)?.takeIf { it.isNotEmpty() } ?: return
        submitControl { client -> client.call("bg.leave", bgLeaveParams(convId, end)) }
    }

    fun send(
        conversation: Conversation,
        text: String,
        images: List<ConvImage>,
        files: List<String>,
        onFailed: (String) -> Unit,
        onConfirmEnd: (ActionConfirm) -> Unit = {},
        attachmentCount: Int = images.size + files.size,
        onDone: () -> Unit,
    ) {
        val params = HubConvParams.sendParams(text, images, files, attachmentCount)
        val unavailable = { runtime.main.post { onFailed(Strings.coreConvHostLost()) } }
        submitSend(conversation, onUnavailable = unavailable) { client ->
            runCatching {
                val reply =
                    client.call("chat.send", params.onConv(chatTarget(client, conversation)))
                HubChatDecoder.decodeActionConfirm(reply)
            }
                .onSuccess { confirm ->
                    runtime.main.post {
                        onDone()
                        if (confirm != null) onConfirmEnd(confirm)
                    }
                }
                .onFailure { err ->
                    val detail = err.message ?: Strings.coreFailedGeneric()
                    runtime.main.post { onFailed(detail) }
                }
        }
    }

    private fun submitSend(
        conversation: Conversation,
        awaitControl: Boolean = false,
        onUnavailable: () -> Unit,
        block: (HubTransport) -> Unit,
    ) {
        synchronized(mapLock) {
            pendingSends[conversation] = (pendingSends[conversation] ?: 0) + 1
        }
        val settled = {
            synchronized(mapLock) {
                val left = (pendingSends[conversation] ?: 0) - 1
                if (left > 0) pendingSends[conversation] = left else pendingSends -= conversation
            }
        }
        val unavailable = {
            settled()
            onUnavailable()
        }
        submitConvWrite(conversation, awaitControl, unavailable) { client ->
            try {
                block(client)
            } finally {
                settled()
            }
        }
    }

    fun openBackgroundAndSend(
        conversation: Conversation,
        spec: HubBackgroundSendSpec,
        onDone: (convId: String?, error: String?) -> Unit,
    ) {
        val baseRev = conversation.stateRevision
        val unavailable = { runtime.main.post { onDone(null, Strings.coreConvHostLost()) } }
        submitSend(conversation, awaitControl = true, onUnavailable = unavailable) { client ->
            runCatching { openBackgroundFor(client, conversation, spec, baseRev) }
                .onSuccess { info ->
                    val err = if (info == null) Strings.coreConvCantOpen() else null
                    runtime.main.post { onDone(info?.convId, err) }
                }
                .onFailure { err ->
                    val detail = err.message ?: Strings.coreFailedGeneric()
                    runtime.main.post { onDone(null, detail) }
                }
        }
    }

    private fun openBackgroundFor(
        client: HubTransport,
        conversation: Conversation,
        spec: HubBackgroundSendSpec,
        baseRevision: Long = conversation.stateRevision,
    ): HubBackgroundInfo? {
        val params = HubConvParams.bgOpenAndSendParams(spec)
        var decoded: HubBackgroundInfo? = null
        val res =
            client.call("bg.open_and_send", params, BG_CALL_TIMEOUT_MS) { result ->
                registerOpenResult(result, conversation, foreground = false)
                val info = (result as? JsonObject)?.let(HubChatDecoder::decodeBackgroundInfo)
                if (info != null) {
                    decoded = info
                    runtime.main.post { conversation.applyHubBackgroundInfo(info, baseRevision) }
                }
            } as? JsonObject
        val info = decoded ?: res?.let(HubChatDecoder::decodeBackgroundInfo) ?: return null
        if (decoded == null) {
            registerOpenResult(res ?: return null, conversation, foreground = false)
            runtime.main.post { conversation.applyHubBackgroundInfo(info, baseRevision) }
        }
        return info
    }

    private fun bgSpecFor(conversation: Conversation): HubBackgroundSendSpec? {
        val sid = conversation.sessionId ?: conversation.view.state.session
        val key = conversation.view.state.key
        if (sid.isNullOrEmpty() && key.isEmpty()) return null
        return HubBackgroundSendSpec(
            backend = conversation.backend,
            cwd = conversation.cwd,
            sessionId = sid.orEmpty(),
            harness = conversation.harness,
            key = key,
        )
    }

    private fun ensureBackgroundConvId(
        client: HubTransport,
        conversation: Conversation,
        allowBlank: Boolean = false,
    ): String? {
        optionalConvId(conversation)?.let {
            return it
        }
        val spec =
            bgSpecFor(conversation)
                ?: if (allowBlank) {
                    HubBackgroundSendSpec(
                        backend = conversation.backend,
                        cwd = conversation.cwd,
                        harness = conversation.harness,
                    )
                } else {
                    return null
                }
        runtime.awaitControlSettled()
        return openBackgroundFor(client, conversation, spec)?.convId
    }

    fun prepare(conversation: Conversation) = submitChatRpc(conversation, "chat.prepare")

    /**
     * 停止。走紧急通道，进行中的回答马上停；这个对话有消息还在往中枢送时，在写通道上、那条消息之后再停一次：
     * 紧急的那次可能先到，核心看到的是还没有这一轮、没有可停的，那条消息随后照样开始一轮。
     */
    fun interrupt(conversation: Conversation) {
        val sendInFlight = synchronized(mapLock) { conversation in pendingSends }
        submitUrgentOnConv(conversation) { client, convId ->
            client.call("interrupt", JsonObject(emptyMap()).onConv(convId))
        }
        if (sendInFlight) submitAfterSends(conversation, "interrupt")
    }

    private fun submitUrgentOnConv(
        conversation: Conversation,
        onUnavailable: (() -> Unit)? = null,
        block: (HubTransport, String?) -> Unit,
    ) {
        submitUrgent(onUnavailable) { client ->
            awaitPendingOpen(conversation)
            val convId = optionalConvId(conversation)
            if (convId != null || isForeground(conversation)) {
                block(client, convId)
                return@submitUrgent
            }
            submitConvWrite(conversation, onUnavailable = onUnavailable) { laneClient ->
                val opened = runCatching {
                    ensureBackgroundConvId(laneClient, conversation)
                }
                    .onFailure { onUnavailable?.invoke() }
                    .getOrThrow()
                if (opened == null) onUnavailable?.invoke() else block(laneClient, opened)
            }
        }
    }

    fun leaveBackground(conversation: Conversation, force: Boolean = false) {
        submitConvWrite(conversation) { client ->
            if (isForeground(conversation)) return@submitConvWrite
            val convId =
                unregisterConv(conversation)?.takeIf { it.isNotEmpty() } ?: return@submitConvWrite
            client.call("bg.leave", bgLeaveParams(convId, force))
        }
    }

    /** 插话要排在同一对话已提交的 `chat.send` 之后，否则会先于那条消息到达中枢而落空，所以走对话写通道。 */
    fun steer(conversation: Conversation) = submitAfterSends(conversation, "composer.steer")

    private fun submitAfterSends(conversation: Conversation, method: String) {
        submitConvWrite(conversation) { client ->
            awaitPendingOpen(conversation)
            val convId = optionalConvId(conversation)
            if (convId == null && !isForeground(conversation)) return@submitConvWrite
            client.call(method, JsonObject(emptyMap()).onConv(convId))
        }
    }

    fun cancelQueued(conversation: Conversation, uuid: String, recall: Boolean) =
        submitChatRpc(
            conversation,
            "composer.cancel",
            buildJsonObject {
                put("uuid", uuid)
                put("recall", recall)
            },
        )

    fun compact(conversation: Conversation) = submitChatRpc(conversation, "composer.compact")

    fun takeRecalled(conversation: Conversation): ConvMessage? {
        val client = runtime.ensureReadyClient("chat") ?: return null
        val params = JsonObject(emptyMap()).onConv(optionalConvId(conversation))
        val obj = runCatching {
            client.call("chat.take_recalled", params) as? JsonObject
        }
            .getOrNull()
        return obj?.let(::convMessageOf)
    }

    fun answer(
        conversation: Conversation,
        requestId: String,
        reply: PermissionReply,
        onDone: ((Boolean) -> Unit)? = null,
    ) {
        val params = HubConvParams.answerParams(requestId, reply)
        fun finish(ok: Boolean) {
            if (onDone != null) runtime.main.post { onDone(ok) }
        }
        submitUrgentOnConv(conversation, onUnavailable = { finish(false) }) { client, convId ->
            val result = runCatching { client.call("answer", params.onConv(convId)) }
            finish(result.isSuccess)
            result.getOrThrow()
        }
    }

    fun elicit(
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
            if (problems.isNotEmpty()) runtime.main.post { onErrors(problems) }
        }
    }

    fun toolDetail(
        conversation: Conversation? = null,
        stepId: String = "",
        subagentId: String = "",
        promptId: String = "",
        name: String = "",
        input: JsonObject? = null,
        full: Boolean = false,
        onResult: (ToolDetailData?) -> Unit,
    ) {
        submitOn(detailLane, onUnavailable = { runtime.main.post { onResult(null) } }) { client ->
            val params =
                buildToolDetailParams(
                    convId = conversation?.let(::optionalConvId),
                    stepId = stepId,
                    subagentId = subagentId,
                    promptId = promptId,
                    name = name,
                    input = input,
                    full = full,
                )
            val data = params?.let { fetchToolDetail(client, it) }
            runtime.main.post { onResult(data) }
        }
    }

    private fun fetchToolDetail(client: HubTransport, params: JsonObject): ToolDetailData? =
        runCatching {
            val obj = client.call("tool.detail", params) as? JsonObject ?: return@runCatching null
            val wire = HubWireJson.decode(ToolDetailReplyWire.serializer(), obj, "tool.detail")
            val text = wire.text ?: return@runCatching null
            ToolDetailData(
                text = text,
                diff = wire.diff?.toFileDiff(),
                head = wire.head,
                result = wire.result,
                fileActivityView = wire.fileActivityView?.toFileActivityViewOrNull(),
                truncated = wire.truncated,
                totalLines = wire.totalLines,
                totalBytes = wire.totalBytes,
                degraded = wire.degraded,
            )
        }
        .getOrNull()

    private fun buildToolDetailParams(
        convId: String?,
        stepId: String,
        subagentId: String,
        promptId: String,
        name: String,
        input: JsonObject?,
        full: Boolean = false,
    ): JsonObject? {
        val hasTarget = stepId.isNotEmpty() || promptId.isNotEmpty()
        if (hasTarget) {
            if (!convId.isNullOrEmpty()) {
                return buildIdToolDetailParams(convId, stepId, subagentId, promptId, full)
            }
            if (input.isNullOrEmpty()) return null
        }
        return buildJsonObject {
            put("name", name)
            put("input", input ?: JsonObject(emptyMap()))
            if (full) put("full", true)
        }
    }

    private fun buildIdToolDetailParams(
        convId: String,
        stepId: String,
        subagentId: String,
        promptId: String,
        full: Boolean = false,
    ): JsonObject = buildJsonObject {
        put("conv_id", convId)
        if (stepId.isNotEmpty()) put("step_id", stepId)
        if (subagentId.isNotEmpty()) put("subagent_id", subagentId)
        if (promptId.isNotEmpty()) put("prompt_id", promptId)
        if (full) put("full", true)
    }

    fun noticeDetail(
        conversation: Conversation?,
        noticeId: String,
        onResult: (NoticeDetailData?) -> Unit,
    ) {
        if (conversation == null || noticeId.isEmpty()) {
            runtime.main.post { onResult(null) }
            return
        }
        submitOn(detailLane, onUnavailable = { runtime.main.post { onResult(null) } }) { client ->
            val convId = optionalConvId(conversation)
            val data =
                if (!convId.isNullOrEmpty()) {
                    fetchNoticeDetail(
                        client,
                        buildJsonObject {
                            put("conv_id", convId)
                            put("notice_id", noticeId)
                        },
                    )
                } else {
                    null
                }
            runtime.main.post { onResult(data) }
        }
    }

    private fun fetchNoticeDetail(client: HubTransport, params: JsonObject): NoticeDetailData? =
        runCatching {
            val obj = client.call("notice.detail", params) as? JsonObject ?: return@runCatching null
            val wire = HubWireJson.decode(NoticeDetailReplyWire.serializer(), obj, "notice.detail")
            NoticeDetailData(
                summary = wire.summary,
                available = wire.available,
                truncated = wire.truncated,
                trigger = wire.trigger,
                preTokens = wire.preTokens,
                postTokens = wire.postTokens,
                postTokensExcludesSystem = wire.postTokensExcludesSystem,
                coveredTurns = wire.coveredTurns,
            )
        }
        .getOrNull()

    fun setHarness(conversation: Conversation, value: String) =
        submitChatRpc(conversation, "composer.harness", buildJsonObject { put("value", value) })

    fun setLaunchOptions(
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

    fun setModel(conversation: Conversation, value: String?) =
        submitChatRpc(conversation, "composer.model", HubConvParams.choiceParams(value))

    fun setEffort(conversation: Conversation, value: String?) =
        submitChatRpc(conversation, "composer.effort", HubConvParams.choiceParams(value))

    fun setMode(conversation: Conversation, value: String?) =
        submitChatRpc(conversation, "composer.mode", HubConvParams.choiceParams(value))

    fun togglePermission(conversation: Conversation, key: String, value: String) =
        submitChatRpc(
            conversation,
            "composer.permission",
            buildJsonObject {
                put("key", key)
                put("value", value)
            },
        )

    fun setSpeed(conversation: Conversation, value: String) =
        submitChatRpc(conversation, "composer.speed", buildJsonObject { put("value", value) })

    fun setAllowAll(conversation: Conversation, on: Boolean) =
        submitChatRpc(
            conversation,
            "composer.set_allow_all",
            buildJsonObject { put("allow_all", on) },
        )

    fun stopTask(conversation: Conversation, taskId: String) =
        submitChatRpc(conversation, "stoptask", buildJsonObject { put("task", taskId) })

    /** 阻塞查询子代理控制能力（`subagent.controls`），应在 IO 线程调用。 */
    fun querySubagentControls(conversation: Conversation, subagentId: String): SubagentControls? {
        val target = subagentId.trim()
        if (target.isEmpty()) return null
        val convId = optionalConvId(conversation) ?: return null
        val client = runtime.ensureReadyClient("chat") ?: return null
        val reply =
            runCatching {
                client.call(
                    "subagent.controls",
                    buildJsonObject { put("subagent_id", target) }.onConv(convId),
                ) as? JsonObject
            }
                .getOrNull() ?: return null
        return SubagentControls(
            canSend = reply.bool("can_send") == true,
            canStop = reply.bool("can_stop") == true,
            model = reply.str("model").orEmpty(),
            effort = reply.str("effort").orEmpty(),
        )
    }

    /** 向可交互子代理直连发送追问/引导消息（`subagent.send`），应在 IO 线程调用。 */
    fun sendToSubagent(conversation: Conversation, subagentId: String, text: String): Result<Unit> {
        val target = subagentId.trim()
        val body = text.trim()
        if (target.isEmpty() || body.isEmpty()) {
            return Result.failure(IllegalArgumentException("subagent_id and text are required"))
        }
        val convId =
            optionalConvId(conversation)
                ?: return Result.failure(IllegalStateException(Strings.coreNotConnected()))
        val client =
            runtime.ensureReadyClient("chat")
                ?: return Result.failure(IllegalStateException(Strings.coreNotConnected()))
        return runCatching {
            client.call(
                "subagent.send",
                buildJsonObject {
                        put("subagent_id", target)
                        put("text", body)
                    }
                    .onConv(convId),
            )
            Unit
        }
    }

    fun watchTaskOutput(conversation: Conversation, taskId: String, watching: Boolean) =
        watchSetItem(conversation, taskOutputRefresher, "task", "output", taskId, watching) {
            fetchTaskOutput(it, conversation, taskId)
        }

    fun watchSubagent(conversation: Conversation, toolUseId: String, watching: Boolean) =
        watchSetItem(conversation, subagentRefresher, "subagent", "subagent", toolUseId, watching) {
            fetchSubagent(it, conversation, toolUseId)
        }

    private fun watchSetItem(
        conversation: Conversation,
        refresher: WatchedSetRefresher,
        detailPrefix: String,
        kind: String,
        id: String,
        watching: Boolean,
        fetch: (HubTransport) -> Unit,
    ) {
        var released = false
        var boundOrOpening = false
        var generation = 0L
        synchronized(mapLock) {
            generation = refresher.setWatched(conversation, id, watching)
            released = updateDetailWatchLocked(conversation, "$detailPrefix:$id", watching)
            boundOrOpening =
                idByConv.containsKey(conversation) || pendingOpenIds.containsKey(conversation)
        }
        if (released) {
            conversations?.onWatchOrOverlayReleased(conversation)
        }
        if (!watching && !boundOrOpening) return
        submitConvWrite(conversation, awaitControl = true) { client ->
            val convId = optionalConvId(conversation) ?: return@submitConvWrite
            if (watching) {
                if (!refresher.markSentIfWatched(conversation, id, generation))
                    return@submitConvWrite
                sendWatch(client, convId, kind, true, id)
                if (refresher.isWatched(conversation, id)) fetch(client)
            } else if (refresher.consumeUnwatch(conversation, id)) {
                sendWatch(client, convId, kind, false, id)
            }
        }
    }

    private fun sendWatch(
        client: HubTransport,
        convId: String,
        kind: String,
        on: Boolean,
        id: String = "",
    ) {
        client.call(
            "watch",
            buildJsonObject {
                    put("kind", kind)
                    if (id.isNotEmpty()) put("id", id)
                    put("on", on)
                }
                .onConv(convId),
        )
    }

    private inner class WatchedBoard(
        private val kind: String,
        /** 每个条目各订各的；否则一个对话只有一份，选中的节点或成员不进订阅。 */
        private val perItem: Boolean = false,
        private val fetch: (HubTransport, Conversation, String, () -> Boolean) -> Unit,
        private val onError: (Conversation, String, String?) -> Unit,
    ) {
        private val lock = Any()
        private var target: Conversation? = null
        private var selected: String = ""
        private var generation: Long = 0L
        private val sentItems = IdentityHashMap<Conversation, MutableSet<String>>()
        private val refreshPending = AtomicBoolean(false)

        private fun isWatchedLocked(conversation: Conversation, watchId: String): Boolean =
            target === conversation && (watchId.isEmpty() || selected == watchId)

        private fun isCurrentGen(gen: Long, conversation: Conversation, watchId: String): Boolean =
            synchronized(lock) { gen == generation && isWatchedLocked(conversation, watchId) }

        fun watch(conversation: Conversation, on: Boolean, id: String) {
            val watchId = if (perItem) id else ""
            var released = false
            var boundOrOpening = false
            var gen = 0L
            synchronized(mapLock) {
                released = updateDetailWatchLocked(conversation, "$kind:$watchId", on)
                synchronized(lock) {
                    if (on) {
                        gen = ++generation
                        target = conversation
                        selected = id
                    } else if (isWatchedLocked(conversation, watchId)) {
                        gen = ++generation
                        target = null
                        selected = ""
                    }
                }
                boundOrOpening =
                    idByConv.containsKey(conversation) || pendingOpenIds.containsKey(conversation)
            }
            if (released) {
                conversations?.onWatchOrOverlayReleased(conversation)
            }
            if (on) {
                onError(conversation, id, null)
                val isStale = { !isCurrentGen(gen, conversation, watchId) }
                submitConvWrite(
                    conversation,
                    awaitControl = true,
                    onUnavailable = {
                        if (!isStale()) onError(conversation, id, Strings.coreConvHostLost())
                    },
                ) { client ->
                    if (isStale()) return@submitConvWrite
                    val convId = optionalConvId(conversation)
                    if (convId == null) {
                        if (!isStale()) onError(conversation, id, Strings.coreFailedGeneric())
                        return@submitConvWrite
                    }
                    val shouldSend =
                        synchronized(lock) {
                            if (gen != generation || !isWatchedLocked(conversation, watchId)) {
                                false
                            } else {
                                sentItems.getOrPut(conversation) { HashSet() }.add(watchId)
                                true
                            }
                        }
                    if (!shouldSend) return@submitConvWrite
                    try {
                        sendWatch(client, convId, kind, true, watchId)
                    } catch (err: Throwable) {
                        synchronized(lock) {
                            val set = sentItems[conversation]
                            set?.remove(watchId)
                            if (set != null && set.isEmpty()) sentItems.remove(conversation)
                        }
                        DiagLog.warn(
                            DiagTopic.App,
                            "zeta-hub 订阅 $kind 失败：${err.message ?: err.javaClass.simpleName}",
                        )
                        if (!isStale()) onError(conversation, id, errorDetail(err))
                        return@submitConvWrite
                    }
                    val snap =
                        synchronized(lock) {
                            if (gen == generation && isWatchedLocked(conversation, watchId)) {
                                selected
                            } else {
                                null
                            }
                        }
                    if (snap != null) fetch(client, conversation, snap, isStale)
                }
                return
            }
            if (!boundOrOpening) return
            submitConvWrite(conversation, awaitControl = true) { client ->
                val convId = optionalConvId(conversation) ?: return@submitConvWrite
                val shouldUnwatch =
                    synchronized(lock) {
                        if (isWatchedLocked(conversation, watchId)) {
                            false
                        } else {
                            val set = sentItems[conversation]
                            val removed = set?.remove(watchId) == true
                            if (set != null && set.isEmpty()) sentItems.remove(conversation)
                            removed
                        }
                    }
                if (shouldUnwatch) {
                    sendWatch(client, convId, kind, false, watchId)
                }
            }
        }

        fun select(conversation: Conversation, id: String) {
            val watchId = if (perItem) id else ""
            val gen =
                synchronized(lock) {
                    if (target !== conversation) return
                    selected = id
                    ++generation
                }
            val isStale = { !isCurrentGen(gen, conversation, watchId) }
            submitConvWrite(
                conversation,
                awaitControl = true,
                onUnavailable = {
                    if (!isStale()) onError(conversation, id, Strings.coreConvHostLost())
                },
            ) { client ->
                if (isStale()) return@submitConvWrite
                val convId = optionalConvId(conversation)
                if (convId == null) {
                    if (!isStale()) onError(conversation, id, Strings.coreFailedGeneric())
                    return@submitConvWrite
                }
                val needsWatch =
                    synchronized(lock) {
                        if (gen != generation || !isWatchedLocked(conversation, watchId)) {
                            return@submitConvWrite
                        }
                        sentItems[conversation]?.contains(watchId) != true
                    }
                if (needsWatch) {
                    try {
                        sendWatch(client, convId, kind, true, watchId)
                        synchronized(lock) {
                            if (gen == generation && isWatchedLocked(conversation, watchId)) {
                                sentItems.getOrPut(conversation) { HashSet() }.add(watchId)
                            }
                        }
                    } catch (err: Throwable) {
                        DiagLog.warn(
                            DiagTopic.App,
                            "zeta-hub 订阅 $kind 失败：${err.message ?: err.javaClass.simpleName}",
                        )
                        if (!isStale()) onError(conversation, id, errorDetail(err))
                        return@submitConvWrite
                    }
                }
                if (isStale()) return@submitConvWrite
                onError(conversation, id, null)
                fetch(client, conversation, id, isStale)
            }
        }

        fun clear(conversation: Conversation) {
            synchronized(lock) {
                sentItems.remove(conversation)
                if (target === conversation) {
                    generation++
                    target = null
                    selected = ""
                }
            }
        }

        fun clearIf(predicate: (Conversation) -> Boolean) {
            synchronized(lock) {
                sentItems.keys.removeIf(predicate)
                if (target?.let(predicate) == true) {
                    generation++
                    target = null
                    selected = ""
                }
            }
        }

        fun refresh(
            @Suppress("UNUSED_PARAMETER") client: HubTransport,
            conversation: Conversation,
        ) {
            if (runtime.closed.get()) return
            if (synchronized(lock) { target !== conversation }) return
            if (!refreshPending.compareAndSet(false, true)) return
            val lane = boundLaneFor(conversation)
            if (lane == null) {
                refreshPending.set(false)
                return
            }
            val queued =
                runtime.executeTracked(lane) {
                    refreshPending.set(false)
                    if (runtime.closed.get()) return@executeTracked
                    val active = runtime.binding.running ?: return@executeTracked
                    val snap =
                        synchronized(lock) { target?.let { Triple(it, selected, generation) } }
                            ?: return@executeTracked
                    val watchId = if (perItem) snap.second else ""
                    val isStale = { !isCurrentGen(snap.third, snap.first, watchId) }
                    if (snap.first === conversations?.current) {
                        fetch(active, snap.first, snap.second, isStale)
                    }
                }
            if (!queued) refreshPending.set(false)
        }
    }

    fun watchSwarm(conversation: Conversation, watching: Boolean, member: String = "") =
        swarmBoard.watch(conversation, watching, member)

    fun fetchSwarm(conversation: Conversation, member: String = "") =
        swarmBoard.select(conversation, member)

    fun watchAgentTree(conversation: Conversation, on: Boolean, nodeId: String = "") =
        agentTreeBoard.watch(conversation, on, nodeId)

    fun fetchAgentTree(conversation: Conversation, nodeId: String = "") =
        agentTreeBoard.select(conversation, nodeId)

    fun watchWorkflow(conversation: Conversation, runId: String, on: Boolean) =
        workflowBoard.watch(conversation, on, runId)

    fun loadAgentTreeMessage(
        conversation: Conversation,
        nodeId: String,
        messageId: String,
        onResult: (AgentTreeMessageContent?, Throwable?) -> Unit,
    ) {
        val params = buildJsonObject {
            put("node_id", nodeId)
            put("message_id", messageId)
        }
        val unavailable = {
            runtime.main.post { onResult(null, IllegalStateException(Strings.coreConvHostLost())) }
        }
        submitConvWrite(conversation, onUnavailable = unavailable) { client ->
            val outcome = runCatching {
                val res =
                    client.call(
                        "agent_tree.message",
                        params.onConv(optionalConvId(conversation)),
                        LONG_CALL_TIMEOUT_MS,
                    ) as? JsonObject ?: error(Strings.coreFailedGeneric())
                HubChatDecoder.decodeAgentTreeMessageContent(res)
            }
            runtime.main.post {
                outcome
                    .onSuccess { content -> onResult(content, null) }
                    .onFailure { err -> onResult(null, err) }
            }
        }
    }

    private fun updateDetailWatchLocked(
        conversation: Conversation,
        key: String,
        on: Boolean,
    ): Boolean {
        if (on) {
            activeDetailWatchers.getOrPut(conversation) { HashSet() }.add(key)
            return false
        }
        val set = activeDetailWatchers[conversation]
        if (set != null) {
            set.remove(key)
            if (set.isEmpty()) activeDetailWatchers.remove(conversation)
        }
        return (watchLiveCounts[conversation] ?: 0) == 0 &&
            activeDetailWatchers[conversation].isNullOrEmpty()
    }

    /** 报告 [conversation] 当前是否正在被悬浮窗实时观看或处于活跃详情页订阅中。 */
    fun isConversationWatched(conversation: Conversation): Boolean =
        synchronized(mapLock) {
            (watchLiveCounts[conversation] ?: 0) > 0 ||
                !activeDetailWatchers[conversation].isNullOrEmpty()
        }

    val isWatchingLive: Boolean
        get() = synchronized(mapLock) { watchingCount > 0 }

    fun watchLive(conversation: Conversation, watching: Boolean) {
        var released = false
        val changed =
            synchronized(mapLock) {
                val before = watchingCount > 0
                val prevConv = watchLiveCounts[conversation] ?: 0
                val nextConv = (prevConv + if (watching) 1 else -1).coerceAtLeast(0)
                if (nextConv == 0) watchLiveCounts.remove(conversation)
                else watchLiveCounts[conversation] = nextConv
                watchingCount = (watchingCount + if (watching) 1 else -1).coerceAtLeast(0)
                if (
                    !watching && nextConv == 0 && activeDetailWatchers[conversation].isNullOrEmpty()
                ) {
                    released = true
                }
                before != (watchingCount > 0)
            }
        if (changed) scheduleWatchingSync()
        if (released) {
            conversations?.onWatchOrOverlayReleased(conversation)
        }
    }

    private fun scheduleWatchingSync() {
        if (runtime.closed.get()) return
        runtime.executeOnControl {
            val watching = isWatchingLive
            val client =
                if (watching) runtime.ensureReadyClient("chat") else runtime.binding.running
            val pid = client?.currentPid() ?: return@executeOnControl
            val next = pid to watching
            if (next == sentWatching || (!watching && sentWatching?.first != pid)) {
                return@executeOnControl
            }
            runCatching {
                client.setAway(away = conversations?.foreground != true, watching = watching)
            }
                .onSuccess { sentWatching = next }
        }
    }

    fun loadSwarmEarlier(
        conversation: Conversation,
        beforeSeq: Int = 0,
        limit: Int = 0,
        locateSeq: Int = 0,
        member: String = "",
        onResult: (SwarmEarlierReply?, Throwable?) -> Unit = { _, _ -> },
    ) {
        val params = buildJsonObject {
            if (beforeSeq > 0) put("before_seq", beforeSeq)
            if (limit > 0) put("limit", limit)
            if (locateSeq > 0) put("locate_seq", locateSeq)
            if (member.isNotEmpty()) put("member", member)
        }
        val unavailable = {
            runtime.main.post { onResult(null, IllegalStateException(Strings.coreConvHostLost())) }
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
            runtime.main.post {
                outcome
                    .onSuccess { reply ->
                        conversation.coreSwarmBoard(reply.board)
                        onResult(reply, null)
                    }
                    .onFailure { err -> onResult(null, err) }
            }
        }
    }

    fun loadEarlier(
        conversation: Conversation,
        rest: Boolean,
        onDone: (Throwable?) -> Unit,
    ) {
        val timeout = if (rest) REST_EARLIER_TIMEOUT_MS else LONG_CALL_TIMEOUT_MS
        val unavailable = {
            runtime.main.post { onDone(IllegalStateException(Strings.coreConvHostLost())) }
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
            runtime.main.post { onDone(err) }
        }
    }

    fun handOver(conversation: Conversation) {
        submitConvWrite(conversation) { client ->
            check(isForeground(conversation)) { Strings.coreConvClosed() }
            ensureCurrentOpened(client, conversation)
            client.call("handover", JsonObject(emptyMap()).onConv(optionalConvId(conversation)))
        }
    }

    fun readArtifact(conversation: Conversation, name: String): ArtifactContent? {
        val client = runtime.ensureReadyClient("chat") ?: return null
        val params = buildJsonObject { put("name", name) }.onConv(optionalConvId(conversation))
        val obj = runCatching {
            client.call("chat.artifact_read", params) as? JsonObject
        }
            .getOrNull()
        return obj?.let(::artifactContentOf)
    }

    /** 将当前手机工具配置同步给中枢；[startIfStopped] 为 true 且中枢未运行时先拉起中枢再下发。 */
    fun syncPhoneConfig(startIfStopped: Boolean = false) {
        if (!startIfStopped) {
            callIfRunning("phone.set_config", phoneBridge.buildSetConfigParams())
            return
        }
        submitControl { client ->
            runCatching { client.call("phone.set_config", phoneBridge.buildSetConfigParams()) }
        }
    }

    fun detachBackend(backend: String) = detachWhere { it.backend == backend }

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
                if (hubForegroundConvId == id) hubForegroundConvId = ""
            }
            pendingOpenIds.keys.filter(predicate).forEach(pendingOpenIds::remove)
            recentlyClosedById.entries.removeIf { predicate(it.value.conv) }
            pendingOpenFutures.keys.filter(predicate).forEach { conv ->
                pendingOpenFutures.remove(conv)?.let(droppedFutures::add)
            }
            convWriteLanes.keys.filter(predicate).forEach(convWriteLanes::remove)
            awaitingFullSyncConvs.removeIf(predicate)
            clearDetailWatchesWhere(predicate)
        }
        droppedFutures.forEach { it.complete(Unit) }
    }

    fun syncTimeZone(timeZone: String) =
        callIfRunning(
            "app.set_timezone",
            HubWireJson.encodeObject(
                SetTimeZoneParamsWire.serializer(),
                SetTimeZoneParamsWire(timeZone),
            ),
        ) { client ->
            // 换时区不会产生消息增量，等中枢切换完再刷新正在看的页面。
            val current = conversations?.current ?: return@callIfRunning
            swarmBoard.refresh(client, current)
            agentTreeBoard.refresh(client, current)
        }

    private fun callIfRunning(
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
        onSuccess: ((HubTransport) -> Unit)? = null,
    ) {
        val client = runtime.binding.running ?: return
        submitControl {
            runCatching { client.call(method, params) }.onSuccess { onSuccess?.invoke(client) }
        }
    }

    internal fun decodeDeltaOrResync(delta: HubDelta): HubChatPatch? {
        val patch = decodeOrResync { HubChatDecoder.decodeDelta(delta) } ?: return null
        trackServerConvIds(patch)
        return patch
    }

    internal fun hasChatChanges(patch: HubChatPatch): Boolean =
        patch.full ||
            patch.conversations.isNotEmpty() ||
            patch.removedConvIds.isNotEmpty() ||
            patch.hasForegroundConvId

    internal fun applyOnMain(seq: Long, patch: HubChatPatch) {
        if (runtime.closed.get()) return
        if (patch.full) {
            resyncPending.set(false)
            synchronized(mapLock) { awaitingFullSyncConvs.clear() }
        }
        if (patch.hasForegroundConvId) {
            synchronized(mapLock) { hubForegroundConvId = patch.foregroundConvId.orEmpty() }
        }
        if (patch.full) {
            reconcileRemovedOnFull(seq, patch.conversations.mapTo(HashSet()) { it.convId })
        }
        if (patch.removedConvIds.isNotEmpty()) {
            handleRemovedConvIds(seq, patch.removedConvIds)
        }
        val current = conversations?.current
        var taskOutputChanged = false
        var subagentChanged = false
        var swarmBoardChanged = false
        var agentTreeBoardChanged = false
        var workflowChanged = false
        for (chat in patch.conversations) {
            val target = resolveOrCreateProjectionTarget(chat) ?: continue
            val prev = target.conv.view.state
            if (!applyProjectionOrResync(seq, patch, target, chat)) return
            if (target.conv !== current) continue
            val next = target.conv.view.state
            if (patch.full || next.taskOutputRev != prev.taskOutputRev) taskOutputChanged = true
            if (patch.full || next.subagentRev != prev.subagentRev) subagentChanged = true
            if (patch.full || next.swarmBoardRev != prev.swarmBoardRev) swarmBoardChanged = true
            if (patch.full || next.agentTreeBoardRev != prev.agentTreeBoardRev) {
                agentTreeBoardChanged = true
            }
            if (patch.full || next.workflowRev != prev.workflowRev) workflowChanged = true
        }
        if (current == null) return
        val client = runtime.binding.running ?: return
        if (taskOutputChanged) taskOutputRefresher.refresh(current)
        if (subagentChanged) subagentRefresher.refresh(current)
        if (swarmBoardChanged) swarmBoard.refresh(client, current)
        if (agentTreeBoardChanged) agentTreeBoard.refresh(client, current)
        if (workflowChanged) workflowBoard.refresh(client, current)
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

    private fun applyProjectionOrResync(
        seq: Long,
        patch: HubChatPatch,
        target: ProjectionTarget,
        chat: HubChatState,
    ): Boolean {
        val needsFullSync =
            target.lazyCreated || synchronized(mapLock) { target.conv in awaitingFullSyncConvs }
        val incomplete =
            !patch.full &&
                needsFullSync &&
                !chat.parked &&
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
        val itemsOk = target.conv.applyHubProjection(chat, seq = seq, full = patch.full)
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
        val store = conversations ?: return null
        val created =
            Conversation(
                store = store,
                cwd = chat.state.cwd.ifEmpty { deviceSettings?.defaultCwd(chat.backend).orEmpty() },
                sessionId = chat.state.session?.takeIf { it.isNotEmpty() },
                title = chat.state.title,
                backend = chat.backend,
                harness =
                    chat.state.harness.ifEmpty {
                        deviceSettings?.defaultHarness(chat.backend) ?: Harnesses.DEFAULT
                    },
            )
        val owner = parkUnlessBound(convId, created, store)
        return ProjectionTarget(owner, lazyCreated = owner === created)
    }

    private fun parkUnlessBound(
        convId: String,
        created: Conversation,
        store: ConversationStore,
    ): Conversation {
        val owner =
            synchronized(mapLock) {
                convById[convId] ?: created.also { bindConvLocked(convId, it) }
            }
        if (owner === created) store.park(created)
        return owner
    }

    private fun shouldLazyCreate(chat: HubChatState): Boolean {
        val fgId = synchronized(mapLock) { hubForegroundConvId }
        if (chat.backend.isEmpty() || chat.convId == fgId) return false
        if (deviceSettings?.remoteHost(chat.backend)?.connected == false) return false
        val boardActive = chat.state.process && (chat.state.swarm?.workingCount ?: 0) > 0
        return chat.opening ||
            chat.state.busy ||
            chat.state.prompts.isNotEmpty() ||
            chat.state.activeTasks > 0 ||
            chat.state.tasks.any { it.running } ||
            boardActive
    }

    private fun reconcileRemovedOnFull(seq: Long, activeIds: Set<String>) {
        val staleIds =
            synchronized(mapLock) {
                convById.entries
                    .filter { (id, conv) ->
                        val projected = conv.lastProjectionSeq
                        id !in activeIds && conv !in pendingOpenIds && projected in 1L until seq
                    }
                    .map { (id, _) -> id }
            }
        if (staleIds.isNotEmpty()) handleRemovedConvIds(seq, staleIds)
    }

    private fun handleRemovedConvIds(seq: Long, removedIds: List<String>) {
        for (convId in removedIds) {
            val conv = unregisterConvId(convId, closedSeq = seq) ?: continue
            conv.applyHubClosed()
            if (conv !== conversations?.current) {
                conversations?.unpark(conv)
            }
        }
    }

    private fun <T> decodeOrResync(decode: () -> T): T? =
        runCatching(decode).getOrElse { err ->
            DiagLog.warn(
                DiagTopic.App,
                "zeta-hub 推来的聊天页格式不对，请它整份重发：${err.message ?: err.javaClass.simpleName}",
            )
            requestResync()
            null
        }

    private fun requestResync() {
        if (!resyncPending.compareAndSet(false, true)) return
        val client = runtime.binding.running
        if (client != null) {
            client.requestSnapshot()
            return
        }
        submitControl(onUnavailable = { resyncPending.set(false) }) { ready ->
            ready.requestSnapshot()
        }
    }

    private class WatchedSetState {
        val items: MutableSet<String> = LinkedHashSet()
        var running: Boolean = false
        var pending: Boolean = false
    }

    private inner class WatchedSetRefresher(
        private val fetchItem: (HubTransport, Conversation, String) -> Unit,
    ) {
        private val lock = Any()
        private var seq = 0L
        private val states = IdentityHashMap<Conversation, WatchedSetState>()
        private val sentItems = IdentityHashMap<Conversation, MutableSet<String>>()
        private val generations = IdentityHashMap<Conversation, MutableMap<String, Long>>()

        fun isWatched(conversation: Conversation, id: String): Boolean =
            synchronized(lock) { states[conversation]?.items?.contains(id) == true }

        fun markSentIfWatched(conversation: Conversation, id: String, generation: Long): Boolean =
            synchronized(lock) {
                if (
                    states[conversation]?.items?.contains(id) != true ||
                        generations[conversation]?.get(id) != generation
                ) {
                    false
                } else {
                    sentItems.getOrPut(conversation) { HashSet() }.add(id)
                    true
                }
            }

        private fun removeGenerationLocked(conversation: Conversation, id: String) {
            val map = generations[conversation] ?: return
            map.remove(id)
            if (map.isEmpty()) generations.remove(conversation)
        }

        fun consumeUnwatch(conversation: Conversation, id: String): Boolean =
            synchronized(lock) {
                val set = sentItems[conversation]
                val removed = set?.remove(id) == true
                if (set != null && set.isEmpty()) sentItems.remove(conversation)
                if (states[conversation]?.items?.contains(id) != true) {
                    removeGenerationLocked(conversation, id)
                }
                removed
            }

        fun setWatched(conversation: Conversation, id: String, watching: Boolean): Long =
            synchronized(lock) {
                val next = ++seq
                if (watching) {
                    generations.getOrPut(conversation) { HashMap() }[id] = next
                    states.getOrPut(conversation) { WatchedSetState() }.items.add(id)
                } else {
                    val state = states[conversation]
                    if (state != null) {
                        state.items.remove(id)
                        if (state.items.isEmpty()) {
                            state.pending = false
                            if (!state.running) states.remove(conversation)
                        }
                    }
                    if (sentItems[conversation]?.contains(id) == true) {
                        generations.getOrPut(conversation) { HashMap() }[id] = next
                    } else {
                        removeGenerationLocked(conversation, id)
                    }
                }
                next
            }

        fun clear(conversation: Conversation) {
            synchronized(lock) {
                states.remove(conversation)
                sentItems.remove(conversation)
                generations.remove(conversation)
            }
        }

        fun clearIf(predicate: (Conversation) -> Boolean) {
            synchronized(lock) {
                states.keys.removeIf(predicate)
                sentItems.keys.removeIf(predicate)
                generations.keys.removeIf(predicate)
            }
        }

        fun refresh(target: Conversation) {
            if (runtime.closed.get()) return
            val state =
                synchronized(lock) {
                    val cur = states[target] ?: return
                    if (cur.items.isEmpty()) {
                        return
                    } else if (cur.running) {
                        cur.pending = true
                        return
                    } else {
                        cur.running = true
                        cur.pending = false
                        cur
                    }
                }
            dispatch(target, state)
        }

        private fun dispatch(target: Conversation, state: WatchedSetState) {
            val lane = boundLaneFor(target)
            val queued = lane != null && runtime.executeTracked(lane) { runOnce(target, state) }
            if (!queued) {
                synchronized(lock) {
                    state.running = false
                    state.pending = false
                    if (states[target] === state && state.items.isEmpty()) {
                        states.remove(target)
                    }
                }
            }
        }

        private fun runOnce(target: Conversation, state: WatchedSetState) {
            try {
                if (runtime.closed.get()) return
                val client = runtime.binding.running ?: return
                val snapshot =
                    synchronized(lock) {
                        if (states[target] === state) state.items.toList() else emptyList()
                    }
                snapshot.forEach { fetchItem(client, target, it) }
            } finally {
                val shouldRedispatch =
                    synchronized(lock) {
                        val active = states[target] === state
                        val redispatch =
                            active &&
                                !runtime.closed.get() &&
                                state.pending &&
                                state.items.isNotEmpty()
                        state.pending = false
                        if (!redispatch) {
                            state.running = false
                            if (active && state.items.isEmpty()) states.remove(target)
                        }
                        redispatch
                    }
                if (shouldRedispatch) dispatch(target, state)
            }
        }
    }

    fun onEvent(event: HubEvent) {
        if (runtime.closed.get()) return
        if (phoneBridge.handleEvent(event)) return
        when (event.type) {
            "turnEnding" -> runtime.main.post { handleTurnEnding(event) }
            "turnFinished" -> runtime.main.post { handleTurnFinished(event) }
            "pendingChanged" -> runtime.main.post { handlePendingChanged(event) }
            "sessionRead" -> runtime.main.post { handleSessionRead(event) }
        }
    }

    private fun handleSessionRead(event: HubEvent) {
        if (event.sessionId.isEmpty()) return
        conversations?.onSessionRead(event.sessionId)
    }

    private fun handleTurnEnding(event: HubEvent) {
        val conv = ensureConversationForEvent(event) ?: return
        conv.applyHubTurnEnding(turnEventText(event))
    }

    private fun handleTurnFinished(event: HubEvent) {
        val conv = ensureConversationForEvent(event) ?: return
        syncEventMetadata(conv, event)
        conv.applyHubTurnFinished(
            stopped = event.stopped,
            text = turnEventText(event),
            preview = event.preview,
            answer = event.answer,
            seq = event.seq,
        )
    }

    private fun handlePendingChanged(event: HubEvent) {
        val conv = ensureConversationForEvent(event) ?: return
        if (event.seq > 0L && event.seq <= conv.lastProjectionSeq) return
        syncEventMetadata(conv, event)
        val prompts = HubChatDecoder.decodeEventPrompts(event)
        conv.applyHubPendingChanged(prompts, seq = event.seq)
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

    private fun resolveRecentlyClosedForEvent(event: HubEvent): Conversation? {
        if (event.convId.isEmpty()) return null
        return synchronized(mapLock) {
            val closed = recentlyClosedById[event.convId] ?: return null
            if (closed.closedSeq == 0L || event.seq == 0L || event.seq <= closed.closedSeq) {
                closed.conv
            } else {
                null
            }
        }
    }

    private fun ensureConversationForEvent(event: HubEvent): Conversation? {
        resolveConversationForEvent(event)?.let {
            return it
        }
        resolveRecentlyClosedForEvent(event)?.let {
            return it
        }
        if (event.backend.isEmpty()) return null
        val store = conversations ?: return null
        val created =
            Conversation(
                store = store,
                cwd = deviceSettings?.defaultCwd(event.backend).orEmpty(),
                sessionId = event.sessionId.ifEmpty { null },
                title = event.title,
                backend = event.backend,
                harness = deviceSettings?.defaultHarness(event.backend) ?: Harnesses.DEFAULT,
            )
        if (event.convId.isNotEmpty()) return parkUnlessBound(event.convId, created, store)
        store.park(created)
        return created
    }

    private fun sendMcpReply(event: HubEvent, requestId: String, response: JsonElement) {
        val client = runtime.binding.running ?: return
        val params = HubConvParams.phoneReplyParams(event.backend, requestId, response)
        runCatching { client.call("phone.reply", params) }
            .onFailure { err ->
                DiagLog.warn(
                    DiagTopic.App,
                    "回送 phone.reply 失败：${err.message ?: err.javaClass.simpleName}",
                )
            }
    }

    private fun fetchTaskOutput(client: HubTransport, conv: Conversation, taskId: String) {
        val params = buildJsonObject { put("task", taskId) }.onConv(optionalConvId(conv))
        val res =
            runCatching { client.call("taskoutput", params) as? JsonObject }.getOrNull() ?: return
        val wire =
            runCatching { HubWireJson.decode(TaskOutputReplyWire.serializer(), res, "taskoutput") }
                .getOrNull() ?: return
        if (!wire.got) return
        val output = wire.toTaskOutput()
        runtime.main.post { conv.coreTaskOutput(taskId, output) }
    }

    private fun fetchSubagent(client: HubTransport, conv: Conversation, toolUseId: String) {
        val params = buildJsonObject { put("tool_use_id", toolUseId) }.onConv(optionalConvId(conv))
        val res =
            runCatching { client.call("subagent", params) as? JsonObject }.getOrNull() ?: return
        val wire =
            runCatching { HubWireJson.decode(SubagentPageWire.serializer(), res, "subagent") }
                .getOrNull() ?: return
        val convKey = conv.view.state.key
        val items = wire.items.orEmpty().map { it.toChatItem(convKey) }
        val sub = wire.toConvSubagent(toolUseId, items)
        runtime.main.post { conv.coreSubagent(sub) }
    }

    private fun errorDetail(err: Throwable): String =
        err.message?.takeIf { it.isNotBlank() } ?: Strings.coreFailedGeneric()

    private fun <T> fetchBoardNow(
        kind: String,
        params: JsonObject,
        client: HubTransport,
        conv: Conversation,
        isStale: () -> Boolean,
        decode: (JsonObject) -> T,
        deliver: (Conversation, T) -> Unit,
        onError: (Conversation, String?) -> Unit,
    ) {
        try {
            val res =
                client.call(kind, params) as? JsonObject
                    ?: throw IllegalStateException(Strings.coreFailedGeneric())
            if (isStale()) return
            deliver(conv, decode(res))
        } catch (err: Throwable) {
            DiagLog.warn(
                DiagTopic.App,
                "zeta-hub 拉取 $kind 看板失败：${err.message ?: err.javaClass.simpleName}",
            )
            if (!isStale()) onError(conv, errorDetail(err))
        }
    }

    private fun fetchSwarmNow(
        client: HubTransport,
        conv: Conversation,
        member: String,
        isStale: () -> Boolean,
    ) {
        val params = buildJsonObject {
            if (member.isNotEmpty()) put("member", member)
        }
            .onConv(optionalConvId(conv))
        fetchBoardNow(
            kind = "swarm",
            params = params,
            client = client,
            conv = conv,
            isStale = isStale,
            decode = HubChatDecoder::decodeSwarmPage,
            deliver = Conversation::coreSwarmBoard,
            onError = Conversation::coreSwarmBoardError,
        )
    }

    private fun fetchAgentTreeNow(
        client: HubTransport,
        conv: Conversation,
        nodeId: String,
        isStale: () -> Boolean,
    ) {
        val params = buildJsonObject {
            if (nodeId.isNotEmpty()) put("node_id", nodeId)
        }
            .onConv(optionalConvId(conv))
        fetchBoardNow(
            kind = "agent_tree",
            params = params,
            client = client,
            conv = conv,
            isStale = isStale,
            decode = HubChatDecoder::decodeAgentTreePage,
            deliver = Conversation::coreAgentTreeBoard,
            onError = Conversation::coreAgentTreeBoardError,
        )
    }

    private fun fetchWorkflowNow(
        client: HubTransport,
        conv: Conversation,
        runId: String,
        isStale: () -> Boolean,
    ) {
        if (runId.isEmpty()) return
        val params = buildJsonObject { put("task", runId) }.onConv(optionalConvId(conv))
        fetchBoardNow(
            kind = "workflow",
            params = params,
            client = client,
            conv = conv,
            isStale = isStale,
            decode = HubChatDecoder::decodeWorkflowPage,
            deliver = Conversation::coreWorkflowPage,
            onError = { c, msg -> c.coreWorkflowPageError(runId, msg) },
        )
    }

    private class OpenTicket(val token: Long, val future: CompletableFuture<Unit>)

    private enum class OpenOutcome {
        Bound,
        Unbound,
        Stale,
    }

    private fun openOutcomeOf(result: JsonElement, bound: Boolean): OpenOutcome =
        when {
            bound -> OpenOutcome.Bound
            (result as? JsonObject)?.str("conv_id").isNullOrEmpty() -> OpenOutcome.Unbound
            else -> OpenOutcome.Stale
        }

    private data class DetachForegroundResult(val wasForeground: Boolean, val convId: String?)

    private fun issueOpenTicket(
        conversation: Conversation,
        requireForeground: Boolean,
        replace: Boolean = true,
    ): OpenTicket? {
        var replaced: CompletableFuture<Unit>? = null
        val ticket =
            synchronized(mapLock) {
                val blocked =
                    (requireForeground && conversation !== conversations?.current) ||
                        (!replace && pendingOpenFutures.containsKey(conversation))
                if (blocked) {
                    null
                } else {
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

    private fun finishOpenTicket(conversation: Conversation, ticket: OpenTicket) {
        synchronized(mapLock) {
            if (pendingOpenIds[conversation] == ticket.token) pendingOpenIds.remove(conversation)
            if (pendingOpenFutures[conversation] === ticket.future) {
                pendingOpenFutures.remove(conversation)
            }
        }
        ticket.future.complete(Unit)
    }

    private fun awaitPendingOpen(conversation: Conversation): Boolean {
        val future = synchronized(mapLock) { pendingOpenFutures[conversation] } ?: return true
        return runCatching { future.get(pendingOpenWaitMs, TimeUnit.MILLISECONDS) }
            .onFailure { if (it is InterruptedException) Thread.currentThread().interrupt() }
            .isSuccess
    }

    private fun openChat(
        client: HubTransport,
        conversation: Conversation,
        method: String,
        params: JsonObject,
        ticket: OpenTicket,
    ): OpenOutcome {
        val ready =
            synchronized(mapLock) {
                conversation === conversations?.current &&
                    pendingOpenIds[conversation] == ticket.token
            }
        if (!ready) {
            finishOpenTicket(conversation, ticket)
            return OpenOutcome.Stale
        }
        var outcome = OpenOutcome.Unbound
        try {
            client.call(method, params) { result ->
                val bound =
                    registerOpenResult(
                        result,
                        conversation,
                        foreground = true,
                        token = ticket.token,
                    )
                outcome = openOutcomeOf(result, bound)
            }
        } finally {
            finishOpenTicket(conversation, ticket)
        }
        return outcome
    }

    private fun registerOpenResult(
        result: JsonElement,
        conversation: Conversation,
        foreground: Boolean,
        foregroundTarget: Conversation = conversation,
        token: Long? = null,
    ): Boolean {
        val convId = (result as? JsonObject)?.str("conv_id").orEmpty()
        if (convId.isEmpty()) return false
        val (replaced, needsResync) =
            synchronized(mapLock) {
                if (token != null) {
                    if (pendingOpenIds[conversation] != token) return false
                    pendingOpenIds.remove(conversation)
                }
                val existedOnServer = convId in knownServerConvIds
                val prev = bindConvLocked(convId, conversation)
                if (foreground && conversations?.current === foregroundTarget) {
                    hubForegroundConvId = convId
                }
                val needsResync = prev != null || existedOnServer
                if (needsResync) awaitingFullSyncConvs.add(conversation)
                prev to needsResync
            }
        replaced?.let { runtime.main.post { conversations?.unpark(it) } }
        if (needsResync) requestResync()
        return true
    }

    private fun detachCurrentForeground(): DetachForegroundResult {
        val current = conversations?.current ?: return DetachForegroundResult(false, null)
        var droppedFuture: CompletableFuture<Unit>? = null
        val result =
            synchronized(mapLock) {
                val id = idByConv[current]
                val hasPending = pendingOpenIds.containsKey(current)
                val isFg = hasPending || (!id.isNullOrEmpty() && id == hubForegroundConvId)
                if (!isFg) {
                    DetachForegroundResult(wasForeground = false, convId = null)
                } else {
                    pendingOpenIds.remove(current)
                    droppedFuture = pendingOpenFutures.remove(current)
                    unregisterConvLocked(current)
                    DetachForegroundResult(wasForeground = true, convId = id)
                }
            }
        droppedFuture?.complete(Unit)
        return result
    }

    private fun clearDetailWatches(conversation: Conversation) {
        watchedBoards.forEach { it.clear(conversation) }
        taskOutputRefresher.clear(conversation)
        subagentRefresher.clear(conversation)
        activeDetailWatchers.remove(conversation)
    }

    private fun clearDetailWatchesWhere(predicate: (Conversation) -> Boolean) {
        watchedBoards.forEach { it.clearIf(predicate) }
        taskOutputRefresher.clearIf(predicate)
        subagentRefresher.clearIf(predicate)
        activeDetailWatchers.keys.removeIf(predicate)
    }

    private fun chatTarget(client: HubTransport, conversation: Conversation): String? {
        check(awaitPendingOpen(conversation)) { Strings.coreConvCantOpen() }
        if (isForeground(conversation)) {
            ensureCurrentOpened(client, conversation)
            return optionalConvId(conversation)
        }
        return ensureBackgroundConvId(client, conversation, allowBlank = true)
            ?: error(Strings.coreConvCantOpen())
    }

    private fun optionalConvId(conversation: Conversation): String? =
        convIdOf(conversation)?.takeIf { it.isNotEmpty() }

    private fun JsonObject.onConv(convId: String?): JsonObject =
        if (convId == null) this else JsonObject(this + ("conv_id" to JsonPrimitive(convId)))

    private fun ensureCurrentOpened(client: HubTransport, conversation: Conversation) {
        if (isOpenInForeground(conversation)) return
        runtime.awaitControlSettled()
        if (isOpenInForeground(conversation)) return
        openCurrent(client, conversation)
    }

    private fun isOpenInForeground(conversation: Conversation): Boolean =
        synchronized(mapLock) {
            val id = idByConv[conversation]
            !id.isNullOrEmpty() && id == hubForegroundConvId
        }

    private fun openCurrent(client: HubTransport, conversation: Conversation) {
        val ticket =
            issueOpenTicket(conversation, requireForeground = false, replace = false)
                ?: error(Strings.coreConvCantOpen())
        val sid = conversation.sessionId
        val (method, params) =
            if (!sid.isNullOrEmpty()) {
                "open" to
                    HubConvParams.openParams(
                        backend = conversation.backend,
                        sessionId = sid,
                        file = null,
                        cwd = conversation.cwd,
                        title = conversation.title,
                        harness = conversation.harness,
                    )
            } else {
                "new" to
                    HubConvParams.newParams(
                        backend = conversation.backend,
                        cwd = conversation.cwd,
                        harness = conversation.harness,
                        key = conversation.view.state.key,
                    )
            }
        val outcome = openChat(client, conversation, method, params, ticket)
        check(outcome != OpenOutcome.Stale) { Strings.coreConvCantOpen() }
        if (outcome == OpenOutcome.Bound) {
            runtime.main.post { if (convIdOf(conversation) != null) conversation.onHubBound() }
        }
    }

    private fun isForeground(conversation: Conversation): Boolean =
        conversation === conversations?.current

    private fun bindConvLocked(convId: String, conversation: Conversation): Conversation? {
        recentlyClosedById.remove(convId)
        val prevId = idByConv.put(conversation, convId)
        if (prevId != null && prevId != convId) {
            convById.remove(prevId, conversation)
            clearDetailWatches(conversation)
        }
        val prevConv = convById.put(convId, conversation)
        if (prevConv != null && prevConv !== conversation) {
            if (idByConv[prevConv] == convId) idByConv.remove(prevConv)
            convWriteLanes.remove(prevConv)
            awaitingFullSyncConvs.remove(prevConv)
            clearDetailWatches(prevConv)
            return prevConv
        }
        return null
    }

    private fun unregisterConv(conversation: Conversation): String? =
        synchronized(mapLock) { unregisterConvLocked(conversation) }

    private fun unregisterConvLocked(conversation: Conversation): String? {
        val id = idByConv.remove(conversation)
        if (id != null) {
            convById.remove(id, conversation)
            if (hubForegroundConvId == id) hubForegroundConvId = ""
        }
        convWriteLanes.remove(conversation)
        awaitingFullSyncConvs.remove(conversation)
        clearDetailWatches(conversation)
        return id
    }

    private fun unregisterConvId(convId: String, closedSeq: Long = 0L): Conversation? {
        if (convId.isEmpty()) return null
        return synchronized(mapLock) {
            val conv = convById.remove(convId)
            if (conv != null && idByConv[conv] == convId) {
                idByConv.remove(conv)
                convWriteLanes.remove(conv)
                awaitingFullSyncConvs.remove(conv)
                clearDetailWatches(conv)
            }
            if (conv != null) {
                recordRecentlyClosedLocked(convId, conv, closedSeq)
            }
            if (hubForegroundConvId == convId) hubForegroundConvId = ""
            conv
        }
    }

    private fun recordRecentlyClosedLocked(convId: String, conv: Conversation, closedSeq: Long) {
        recentlyClosedById.remove(convId)
        recentlyClosedById[convId] = RecentlyClosedConv(conv, closedSeq)
        while (recentlyClosedById.size > MAX_RECENTLY_CLOSED_CONVS) {
            val oldest = recentlyClosedById.keys.firstOrNull() ?: break
            recentlyClosedById.remove(oldest)
        }
    }

    private fun laneFor(conversation: Conversation): HubBridgeRuntime.SerialLane =
        synchronized(mapLock) { convWriteLanes.getOrPut(conversation) { runtime.newLane() } }

    private fun boundLaneFor(conversation: Conversation): HubBridgeRuntime.SerialLane? =
        synchronized(mapLock) {
            if (idByConv.containsKey(conversation)) {
                convWriteLanes.getOrPut(conversation) { runtime.newLane() }
            } else {
                null
            }
        }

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
        onUnavailable: (() -> Unit)? = null,
        block: (HubTransport) -> Unit,
    ) {
        if (runtime.closed.get()) {
            onUnavailable?.invoke()
            return
        }
        runtime.executeOnControl(onRejected = onUnavailable) {
            runWithClient(awaitControl = false, onUnavailable = onUnavailable, block = block)
        }
    }

    private fun submitConvWrite(
        conversation: Conversation,
        awaitControl: Boolean = false,
        onUnavailable: (() -> Unit)? = null,
        block: (HubTransport) -> Unit,
    ) = submitOn(laneFor(conversation), awaitControl, onUnavailable, block)

    private fun submitUrgent(
        onUnavailable: (() -> Unit)? = null,
        block: (HubTransport) -> Unit,
    ) = submitOn(runtime.workerPool, awaitControl = false, onUnavailable, block)

    private fun submitOn(
        dispatcher: Executor,
        awaitControl: Boolean = false,
        onUnavailable: (() -> Unit)? = null,
        block: (HubTransport) -> Unit,
    ) {
        if (runtime.closed.get()) {
            onUnavailable?.invoke()
            return
        }
        val queued =
            runtime.executeTracked(dispatcher) {
                runWithClient(
                    awaitControl = awaitControl,
                    onUnavailable = onUnavailable,
                    block = block,
                )
            }
        if (!queued) onUnavailable?.invoke()
    }

    private fun runWithClient(
        awaitControl: Boolean,
        onUnavailable: (() -> Unit)?,
        block: (HubTransport) -> Unit,
    ) {
        val client = if (runtime.closed.get()) null else runtime.ensureReadyClient("chat")
        if (client == null) {
            onUnavailable?.invoke()
            return
        }
        if (awaitControl) runtime.awaitControlSettled()
        runCatching { block(client) }
            .onFailure { err ->
                DiagLog.warn(
                    DiagTopic.App,
                    "zeta-hub 对话调用失败：${err.message ?: err.javaClass.simpleName}",
                )
            }
    }

    companion object {
        private const val BG_CALL_TIMEOUT_MS = 60_000L
        private const val LONG_CALL_TIMEOUT_MS = 60_000L
        private const val MCP_CALL_TIMEOUT_MS = 150_000L
        private const val REST_EARLIER_TIMEOUT_MS = 10 * 60_000L
        private const val MAX_RECENTLY_CLOSED_CONVS = 32
    }
}
