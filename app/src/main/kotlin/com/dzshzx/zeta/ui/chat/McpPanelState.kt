package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.conv.McpLogin
import com.dzshzx.zeta.core.conv.McpServer
import com.dzshzx.zeta.core.conv.McpServerStatus
import com.dzshzx.zeta.i18n.Strings
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * MCP 面板要的几样操作（conv.mcp_*，见 docs/core.md「对话」）。都阻塞到核心答了（最多两分多钟），没成时抛异常， 异常的 message
 * 是核心按界面语言写好的原因。对话上的实现是 [conversationMcp]。
 */
interface McpActions {
    fun status(): List<McpServer>

    fun toggle(name: String, enabled: Boolean): List<McpServer>

    fun reconnect(name: String): List<McpServer>

    fun logout(name: String): List<McpServer>

    fun login(name: String): McpLogin

    fun loginCallback(name: String, callbackUrl: String): List<McpServer>
}

/** [conversation] 上的 MCP 操作（经 Go 共用中枢 `chat.mcp_*`）。 */
fun conversationMcp(conversation: Conversation): McpActions =
    object : McpActions {
        override fun status() = conversation.mcpStatus()

        override fun toggle(name: String, enabled: Boolean) = conversation.mcpToggle(name, enabled)

        override fun reconnect(name: String) = conversation.mcpReconnect(name)

        override fun logout(name: String) = conversation.mcpLogout(name)

        override fun login(name: String) = conversation.mcpLogin(name)

        override fun loginCallback(name: String, callbackUrl: String) =
            conversation.mcpLoginCallback(name, callbackUrl)
    }

/** 面板上一行右侧的操作。 */
enum class McpRowAction {
    /** 开关：连着（[McpServerStatus.Connected]）时开着，点了关掉，反之打开。 */
    Switch,
    Login,
    Reconnect,
    None,
}

/** 这台服务器那一行右侧给什么操作：照核心给的 action，认不出的不给。 */
fun McpServer.rowAction(): McpRowAction =
    when (action) {
        McpServer.ACTION_TOGGLE -> McpRowAction.Switch
        McpServer.ACTION_LOGIN -> McpRowAction.Login
        McpServer.ACTION_RECONNECT -> McpRowAction.Reconnect
        else -> McpRowAction.None
    }

/** 面板里的登录视图：[authUrl] 是登录页，[callbackExpected] 时要用户粘回浏览器最后跳到的网址。 */
@Immutable
data class McpLoginView(
    val name: String,
    val authUrl: String,
    val callbackExpected: Boolean,
    /** 正在交回网址。 */
    val submitting: Boolean = false,
    /** 上次交回没成的原因（核心给的原文），可以重新粘贴再交。 */
    val error: String? = null,
)

/** MCP 面板的状态：服务器列表、哪几行在等结果、出错原因和登录视图。操作在 [io] 上等核心的应答，结果回来整份替换列表。 方法在界面线程（协程）上调。 */
@Stable
class McpPanelState(
    private val actions: McpActions,
    private val io: CoroutineContext = Dispatchers.IO,
) {
    /** 最近一次拿到的整份状态；还没拿到过时是 null。 */
    var servers by mutableStateOf<List<McpServer>?>(null)
        private set

    /** 正在取整份状态。 */
    var loading by mutableStateOf(false)
        private set

    /** 取整份状态没成的原因，显示在列表上方。 */
    var error by mutableStateOf<String?>(null)
        private set

    /** 在等结果的行（服务器名）。 */
    var busy by mutableStateOf<Set<String>>(emptySet())
        private set

    /** 各行上次操作没成的原因（服务器名 → 原因），显示在那一行下面。 */
    var rowErrors by mutableStateOf<Map<String, String>>(emptyMap())
        private set

    /** 登录视图开着时是它，回到列表时为 null。 */
    var login by mutableStateOf<McpLoginView?>(null)
        private set

    /** 用户配置的服务器（列表的第一组）；换上新列表时分好。 */
    var configured by mutableStateOf<List<McpServer>>(emptyList())
        private set

    /** Zeta 自己挂的（最后单独一组，不给操作）。 */
    var builtin by mutableStateOf<List<McpServer>>(emptyList())
        private set

    /** 重新取整份状态；已经在取时不重复。 */
    suspend fun refresh() {
        if (loading) return
        loading = true
        error = null
        val result =
            try {
                attempt { actions.status() }
            } finally {
                loading = false
            }
        result.onSuccess(::replace).onFailure { error = reason(it) }
    }

    suspend fun toggle(name: String, enabled: Boolean) =
        onRow(name) {
            actions.toggle(name, enabled)
        }

    suspend fun reconnect(name: String) = onRow(name) { actions.reconnect(name) }

    suspend fun logout(name: String) = onRow(name) { actions.logout(name) }

    /** 点「登录」：要去浏览器登录时进登录视图，返回登录网址（由调用方打开浏览器）；已经好了时换上新状态，返回 null。 */
    suspend fun startLogin(name: String): String? {
        var authUrl: String? = null
        onRow(name, { actions.login(name) }) { start ->
            if (start.authUrl.isEmpty()) start.servers?.let(::replace) ?: refresh()
            else {
                login = McpLoginView(name, start.authUrl, start.callbackExpected)
                authUrl = start.authUrl
            }
        }
        return authUrl
    }

    /** 交回粘贴的网址：成了回到列表、换上新状态；没成留在登录视图，显示原因。 */
    suspend fun submitCallback(callbackUrl: String) {
        val view = login ?: return
        val url = callbackUrl.trim()
        if (url.isEmpty() || view.submitting) return
        login = view.copy(submitting = true, error = null)
        var finished = false
        try {
            val result = attempt { actions.loginCallback(view.name, url) }
            finished = true
            // 等着的时候用户取消了：结果照样换上，不再打开登录视图
            val stillOpen = login?.name == view.name
            result
                .onSuccess {
                    if (stillOpen) login = null
                    replace(it)
                }
                .onFailure {
                    if (stillOpen) login = view.copy(submitting = false, error = reason(it))
                }
        } finally {
            if (!finished && login?.name == view.name) {
                login = login?.copy(submitting = false)
            }
        }
    }

    /** 从登录视图回到列表。 */
    fun closeLogin() {
        login = null
    }

    /** 不用粘贴网址的登录（claude.ai 连接器）在浏览器里做完了：回到列表并重新取状态。 */
    suspend fun finishLogin() {
        login = null
        refresh()
    }

    /** 一行上的操作：那一行转圈、等核心答，成了换上新列表。 */
    private suspend fun onRow(name: String, request: () -> List<McpServer>) =
        onRow(name, request) { replace(it) }

    /** 一行上的操作：那一行转圈、等核心答，成了交给 [onDone]（这时已不转圈），没成把原因记在那一行下面。 */
    private suspend fun <T> onRow(name: String, request: () -> T, onDone: suspend (T) -> Unit) {
        if (name in busy) return
        busy = busy + name
        rowErrors = rowErrors - name
        val result =
            try {
                attempt(request)
            } finally {
                busy = busy - name
            }
        result.fold({ onDone(it) }, { rowErrors = rowErrors + (name to reason(it)) })
    }

    private fun replace(next: List<McpServer>) {
        servers = next
        val (zetas, others) = next.partition { it.builtin }
        configured = others
        builtin = zetas
        error = null
        rowErrors = emptyMap()
    }

    private suspend fun <T> attempt(request: () -> T): Result<T> =
        withContext(io) { runCatching(request) }

    private fun reason(e: Throwable): String =
        e.message?.takeIf { it.isNotBlank() } ?: Strings.coreFailedGeneric()
}
