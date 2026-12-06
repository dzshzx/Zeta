package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.CodeRewind
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ConvImage
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.McpLogin
import com.dzshzx.zeta.core.conv.McpServer
import com.dzshzx.zeta.core.conv.SwarmEarlierReply
import kotlinx.serialization.json.JsonObject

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

    /** 让中枢开一个空白新对话；没开成（取不到中枢、`new` 出错或应答缺对话 ID）时在主线程调用 [onFailed]。 */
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

    /** 等待已排队的对话相关控制与写任务执行完毕（供关机后回调与测试使用）。 */
    fun flush(timeoutMs: Long = 10_000L) {}

    fun close()
}
