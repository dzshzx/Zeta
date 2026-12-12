package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.conv.McpLogin
import com.dzshzx.zeta.core.conv.McpServer
import com.dzshzx.zeta.i18n.Strings
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

interface McpActions {
    fun status(): List<McpServer>

    fun toggle(name: String, enabled: Boolean): List<McpServer>

    fun reconnect(name: String): List<McpServer>

    fun logout(name: String): List<McpServer>

    fun login(name: String): McpLogin

    fun loginCallback(name: String, callbackUrl: String): List<McpServer>
}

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

enum class McpRowAction {
    Switch,
    Login,
    Reconnect,
    None,
}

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
    val submitting: Boolean = false,
    val error: String? = null,
)

@Stable
class McpPanelState(
    private val actions: McpActions,
    private val io: CoroutineContext = Dispatchers.IO,
) {
    var servers by mutableStateOf<List<McpServer>?>(null)
        private set

    var loading by mutableStateOf(false)
        private set

    var error by mutableStateOf<String?>(null)
        private set

    var busy by mutableStateOf<Set<String>>(emptySet())
        private set

    var rowErrors by mutableStateOf<Map<String, String>>(emptyMap())
        private set

    /** 登录视图开着时是它，回到列表时为 null。 */
    var login by mutableStateOf<McpLoginView?>(null)
        private set

    var configured by mutableStateOf<List<McpServer>>(emptyList())
        private set

    var builtin by mutableStateOf<List<McpServer>>(emptyList())
        private set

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

    suspend fun submitCallback(callbackUrl: String) {
        val view = login ?: return
        val url = callbackUrl.trim()
        if (url.isEmpty() || view.submitting) return
        login = view.copy(submitting = true, error = null)
        var finished = false
        try {
            val result = attempt { actions.loginCallback(view.name, url) }
            finished = true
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

    fun closeLogin() {
        login = null
    }

    suspend fun finishLogin() {
        login = null
        refresh()
    }

    private suspend fun onRow(name: String, request: () -> List<McpServer>) =
        onRow(name, request) { replace(it) }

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
