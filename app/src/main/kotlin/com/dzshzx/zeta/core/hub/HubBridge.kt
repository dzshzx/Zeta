package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.AccountsStore
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.PhoneRegistry
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.phone.PhoneToolCatalog
import java.io.File

class HubBridge private constructor(private val parts: Parts) {
    val sessions: HubSessionOps
        get() = parts.sessionOps

    val conversations: HubConversationOps
        get() = parts.conversationOps

    val accounts: HubAccountsOps
        get() = parts.accountsOps

    val config: HubConfigOps
        get() = parts.configOps

    val composer: HubComposerOps
        get() = parts.composerOps

    val files: HubFileOps
        get() = parts.fileOps

    val speech: HubSpeechOps
        get() = parts.speechOps

    constructor(
        deviceSettings: DeviceSettingsStore? = null,
        conversations: ConversationStore? = null,
        sessionList: SessionList? = null,
        drafts: ComposerDrafts? = null,
        accounts: AccountsStore? = null,
        phoneToolsEnabled: () -> Boolean = { false },
        phoneRegistry: PhoneRegistry? = null,
        deviceName: () -> String = { "" },
        deviceId: () -> String = { "" },
        phoneInstructions: () -> String = { PhoneToolCatalog.INSTRUCTIONS },
        phoneKeepAlive: () -> Boolean = { false },
        onPhoneCallReceived: () -> Unit = {},
        onPhoneProviderReady: (String) -> Unit = {},
        onClosed: () -> Unit = {},
        isForeground: () -> Boolean = { conversations?.foreground == true },
        toast: (String, Boolean) -> Unit = { _, _ -> },
        tempUploadDir: File = File(System.getProperty("java.io.tmpdir"), "hub-uploads"),
        clientProvider: () -> HubTransport,
    ) : this(
        buildParts(
            deviceSettings = deviceSettings,
            conversations = conversations,
            sessionList = sessionList,
            drafts = drafts,
            accounts = accounts,
            phoneToolsEnabled = phoneToolsEnabled,
            phoneRegistry = phoneRegistry,
            deviceName = deviceName,
            deviceId = deviceId,
            phoneInstructions = phoneInstructions,
            phoneKeepAlive = phoneKeepAlive,
            onPhoneCallReceived = onPhoneCallReceived,
            onPhoneProviderReady = onPhoneProviderReady,
            onClosed = onClosed,
            isForeground = isForeground,
            toast = toast,
            tempUploadDir = tempUploadDir,
            clientProvider = clientProvider,
        ),
    )

    /** 将唯一监听组挂到已创建的 [client] 上（幂等，不主动拉起子进程）。 */
    fun bindClient(client: HubTransport) = parts.runtime.bindClient(client)

    /** 显式激活中枢桥并拉取首份全量状态快照。 */
    fun start(): Boolean = parts.sessionOps.start()

    /** 同 [start]，在控制队列上做，不等结果：没有界面的冷启动里，没有别的动作会叫起中枢。 */
    fun startAsync() {
        parts.runtime.executeOnControl { start() }
    }

    /** 等待控制队列与全部在途工作池任务完成（供测试确定性等待），超时直接失败。 */
    fun flush(timeoutMs: Long = 10_000L) = parts.runtime.flush(timeoutMs)

    /** 构造传给 `zeta-hub` `init` 的当前手机工具配置。 */
    fun currentPhoneConfig(): PhoneConfigSpec = parts.conversationOps.currentPhoneConfig()

    /** 查询某个对话当前绑定的中枢 `conv_id`。 */
    fun convIdOf(conversation: Conversation): String? = parts.conversationOps.convIdOf(conversation)

    /** 统一关闭桥接与内部执行器（幂等）。 */
    fun close() = parts.runtime.close()

    private class Parts(
        private val hasSession: Boolean,
        private val hasConversations: Boolean,
        private val hasAccounts: Boolean,
        private val hasConfig: Boolean,
        private val hasDrafts: Boolean,
        private val onClosedExtra: () -> Unit,
        val runtime: HubBridgeRuntime,
        val sessionOps: HubSessionOps,
        val conversationOps: HubConversationOps,
        val accountsOps: HubAccountsOps,
        val configOps: HubConfigOps,
        val composerOps: HubComposerOps,
        val fileOps: HubFileOps,
        val speechOps: HubSpeechOps,
    ) {
        fun onStarted() {
            val needsStateSync = hasSession || hasConversations
            if (needsStateSync && !runtime.initialSynced.get()) {
                runtime.executeOnControl { runtime.ensureReadyClient("startup") }
            }
            if (hasConversations) conversationOps.onStarted()
            if (hasConfig) configOps.onStarted()
            if (hasDrafts) composerOps.onStarted()
        }

        fun onDelta(delta: HubDelta) {
            if (hasAccounts) accountsOps.onDelta(delta)
            val sessionPatch = if (hasSession) sessionOps.decodeDelta(delta) else null
            val chatPatch =
                if (hasConversations) conversationOps.decodeDeltaOrResync(delta) else null
            composerOps.onDelta(delta)
            dispatchDecodedDelta(delta.seq, sessionPatch, chatPatch)
        }

        fun onEvent(event: HubEvent) {
            if (hasConversations) conversationOps.onEvent(event)
        }

        fun onClosed() {
            accountsOps.onClosed()
            configOps.onClosed()
            conversationOps.onClosed()
            onClosedExtra()
        }

        private fun dispatchDecodedDelta(
            seq: Long,
            sessionPatch: HubSessionPatch?,
            chatPatch: HubChatPatch?,
        ) {
            val hasChat = chatPatch != null && conversationOps.hasChatChanges(chatPatch)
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
            deviceSettings: DeviceSettingsStore?,
            conversations: ConversationStore?,
            sessionList: SessionList?,
            drafts: ComposerDrafts?,
            accounts: AccountsStore?,
            phoneToolsEnabled: () -> Boolean,
            phoneRegistry: PhoneRegistry?,
            deviceName: () -> String,
            deviceId: () -> String,
            phoneInstructions: () -> String,
            phoneKeepAlive: () -> Boolean,
            onPhoneCallReceived: () -> Unit,
            onPhoneProviderReady: (String) -> Unit,
            onClosed: () -> Unit,
            isForeground: () -> Boolean,
            toast: (String, Boolean) -> Unit,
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
            val conversationOps =
                HubConversationOps(
                    conversations = conversations,
                    deviceSettings = deviceSettings,
                    phoneToolsEnabled = phoneToolsEnabled,
                    phoneRegistry = phoneRegistry,
                    runtime = runtime,
                    deviceName = deviceName,
                    deviceId = deviceId,
                    phoneInstructions = phoneInstructions,
                    phoneKeepAlive = phoneKeepAlive,
                    onPhoneCallReceived = onPhoneCallReceived,
                    onPhoneProviderReady = onPhoneProviderReady,
                )
            val sessionOps =
                HubSessionOps(
                    deviceSettings = deviceSettings,
                    sessionList = sessionList,
                    isForeground = isForeground,
                    toast = toast,
                    runtime = runtime,
                ) {
                    conversationOps.isWatchingLive
                }
            val accountsOps =
                HubAccountsOps(
                    accounts = accounts,
                    deviceSettings = deviceSettings,
                    isForeground = isForeground,
                    runtime = runtime,
                )
            val configOps =
                HubConfigOps(
                    deviceSettings = deviceSettings,
                    isForeground = isForeground,
                    toast = toast,
                    runtime = runtime,
                )
            val composerOps =
                HubComposerOps(drafts = drafts, tempUploadDir = tempUploadDir, runtime = runtime)
            val fileOps = HubFileOps(runtime = runtime)
            parts =
                Parts(
                    hasSession = deviceSettings != null || sessionList != null,
                    hasConversations = conversations != null,
                    hasAccounts = accounts != null,
                    hasConfig = deviceSettings != null,
                    hasDrafts = drafts != null,
                    onClosedExtra = onClosed,
                    runtime = runtime,
                    sessionOps = sessionOps,
                    conversationOps = conversationOps,
                    accountsOps = accountsOps,
                    configOps = configOps,
                    composerOps = composerOps,
                    fileOps = fileOps,
                    speechOps = HubSpeechOps(runtime = runtime),
                )
            return parts
        }
    }
}
