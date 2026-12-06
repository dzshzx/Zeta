package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.SessionList
import java.io.File

/**
 * 统一中枢桥接实现：经唯一 [HubBridgeRuntime] 共享 [HubTransport] 生命周期、单一有序控制写队列与统一状态增量/事件分发，并向
 * [SessionHubBridge]、[DeviceHubBridge]、[ConversationHubBridge]、[AccountsHubBridge]、
 * [ConfigHubBridge]、[ComposerHubBridge] 委托暴露。
 */
class HubBridge private constructor(private val parts: Parts) :
    SessionHubBridge by parts.sessionOps,
    DeviceHubBridge by parts.sessionOps,
    ConversationHubBridge by parts.conversationOps,
    AccountsHubBridge by parts.accountsOps,
    ConfigHubBridge by parts.configOps,
    ComposerHubBridge by parts.composerOps {

    constructor(
        hub: ConversationHub,
        sessionList: SessionList = hub.sessionList,
        drafts: ComposerDrafts = hub.drafts,
        tempUploadDir: File = File(hub.context.cacheDir, "hub-uploads"),
        clientProvider: () -> HubTransport,
    ) : this(buildParts(hub, sessionList, drafts, tempUploadDir, clientProvider)) {
        parts.owner = this
    }

    /** 将唯一监听组挂到已创建的 [client] 上（幂等，不主动拉起子进程）。 */
    fun bindClient(client: HubTransport) = parts.runtime.bindClient(client)

    /** 显式激活中枢桥并拉取首份全量状态快照。 */
    fun start(): Boolean = parts.sessionOps.start()

    /** 等待控制队列与全部在途工作池任务完成（供测试确定性等待）。 */
    override fun flush(timeoutMs: Long) = parts.runtime.flush(timeoutMs)

    /** 构造传给 `zeta-hub` `init` 的当前手机工具配置。 */
    fun currentPhoneConfig(): PhoneConfigSpec = parts.conversationOps.currentPhoneConfig()

    /** 查询某个对话当前绑定的中枢 `conv_id`。 */
    override fun convIdOf(conversation: Conversation): String? =
        parts.conversationOps.convIdOf(conversation)

    /** 统一关闭桥接与内部执行器（幂等）。 */
    override fun close() = parts.runtime.close()

    private class Parts(
        private val hub: ConversationHub,
        private val sessionList: SessionList,
        private val drafts: ComposerDrafts,
        val runtime: HubBridgeRuntime,
        val sessionOps: HubSessionOps,
        val conversationOps: HubConversationOps,
        val accountsOps: HubAccountsOps,
        val configOps: HubConfigOps,
        val composerOps: HubComposerOps,
    ) {
        @Volatile var owner: HubBridge? = null

        private fun anyBridgeAttached(): Boolean {
            val self = owner ?: return false
            return hub.deviceBridge === self ||
                sessionList.bridge === self ||
                hub.conversationBridge === self ||
                hub.accountsBridge === self ||
                hub.configBridge === self ||
                hub.composerBridge === self ||
                drafts.bridge === self
        }

        private fun isSessionActive(): Boolean {
            val self = owner ?: return false
            return hub.deviceBridge === self || sessionList.bridge === self || !anyBridgeAttached()
        }

        private fun isConversationActive(): Boolean =
            owner != null && hub.conversationBridge === owner

        private fun isAccountsActive(): Boolean = owner != null && hub.accountsBridge === owner

        private fun isConfigActive(): Boolean = owner != null && hub.configBridge === owner

        private fun isComposerActive(): Boolean {
            val self = owner ?: return false
            return hub.composerBridge === self || drafts.bridge === self
        }

        fun onStarted() {
            val needsStateSync = isSessionActive() || isConversationActive()
            if (needsStateSync && !runtime.initialSynced.get()) {
                runtime.executeOnControl { runtime.ensureReadyClient("startup") }
            }
            if (isConversationActive()) conversationOps.onStarted()
            if (isConfigActive()) configOps.onStarted()
            if (isComposerActive()) composerOps.onStarted()
        }

        fun onDelta(delta: HubDelta) {
            if (isAccountsActive()) accountsOps.onDelta(delta)
            val sessionPatch = if (isSessionActive()) sessionOps.decodeDelta(delta) else null
            val chatPatch =
                if (isConversationActive()) conversationOps.decodeDeltaOrResync(delta) else null
            if (isComposerActive()) composerOps.onDelta(delta)
            dispatchDecodedDelta(delta.seq, sessionPatch, chatPatch)
        }

        fun onEvent(event: HubEvent) {
            if (isConversationActive()) conversationOps.onEvent(event)
        }

        fun onClosed() {
            accountsOps.onClosed()
            conversationOps.onClosed()
        }

        private fun dispatchDecodedDelta(
            seq: Long,
            sessionPatch: HubSessionPatch?,
            chatPatch: HubChatPatch?,
        ) {
            val hasChat = chatPatch != null && conversationOps.hasChatChanges(chatPatch)
            if (!hasChat && chatPatch != null) {
                conversationOps.refreshExtrasWhenNoChatChanges()
            }
            if (sessionPatch == null && !hasChat) return
            runtime.main.post {
                sessionPatch?.let(sessionOps::applyOnMain)
                if (hasChat) {
                    conversationOps.applyOnMain(seq, chatPatch)
                }
            }
        }
    }

    companion object {
        private fun buildParts(
            hub: ConversationHub,
            sessionList: SessionList,
            drafts: ComposerDrafts,
            tempUploadDir: File,
            clientProvider: () -> HubTransport,
        ): Parts {
            lateinit var parts: Parts
            val runtime =
                HubBridgeRuntime(
                    clientProvider = clientProvider,
                    onStartedCallback = { parts.onStarted() },
                    onDeltaCallback = { delta -> parts.onDelta(delta) },
                    onEventCallback = { event -> parts.onEvent(event) },
                    onCloseExtra = { parts.onClosed() },
                )
            val conversationOps = HubConversationOps(hub, runtime)
            val sessionOps =
                HubSessionOps(hub, sessionList, runtime) { conversationOps.isWatchingLive }
            val accountsOps = HubAccountsOps(hub, runtime)
            val configOps = HubConfigOps(hub, runtime)
            val composerOps = HubComposerOps(drafts, tempUploadDir, runtime)
            parts =
                Parts(
                    hub = hub,
                    sessionList = sessionList,
                    drafts = drafts,
                    runtime = runtime,
                    sessionOps = sessionOps,
                    conversationOps = conversationOps,
                    accountsOps = accountsOps,
                    configOps = configOps,
                    composerOps = composerOps,
                )
            return parts
        }
    }
}
