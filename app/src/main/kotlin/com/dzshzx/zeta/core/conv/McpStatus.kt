package com.dzshzx.zeta.core.conv

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.str
import kotlinx.serialization.json.JsonObject

/** 一台 MCP 服务器连着的状态（conv.mcp_status 里 status 的 Claude Code 原值）；认不出的是 [Other]。 */
enum class McpServerStatus(val wire: String) {
    Connected("connected"),
    Failed("failed"),
    NeedsAuth("needs-auth"),
    Pending("pending"),
    Disabled("disabled"),
    Other("");

    companion object {
        fun of(wire: String?): McpServerStatus =
            entries.firstOrNull { it != Other && it.wire == wire } ?: Other
    }
}

/** 这个对话的 Claude Code 进程连着的一台 MCP 服务器（helper/coreapi/conv.go 的 MCPServer）：怎么显示由核心定。 */
@Immutable
data class McpServer(
    val name: String,
    /** 只用来画状态点、定开关开没开（[McpServerStatus.Connected] 为开）。 */
    val status: McpServerStatus,
    /** 这一行给的操作：[ACTION_TOGGLE]、[ACTION_LOGIN]、[ACTION_RECONNECT]，没有时为空。 */
    val action: String = "",
    /** 能退出登录（conv.mcp_logout）。 */
    val canLogout: Boolean = false,
    /** Zeta 自己挂的（如手机工具）：放在最后一组，不给操作。 */
    val builtin: Boolean = false,
    /** 名字下面那行小字，核心按界面语言写好（出错时是 Claude Code 的原文）。 */
    val summary: String = "",
) {
    companion object {
        const val ACTION_TOGGLE = "toggle"
        const val ACTION_LOGIN = "login"
        const val ACTION_RECONNECT = "reconnect"
    }
}

/**
 * conv.mcp_login 的结果：[authUrl] 不为空时要用户去浏览器登录，[callbackExpected] 时登录后把浏览器最后跳到的网址交回
 * （conv.mcp_login_callback）； [authUrl] 为空时已经好了，[servers] 是新状态。
 */
@Immutable
data class McpLogin(
    val authUrl: String,
    val callbackExpected: Boolean,
    val servers: List<McpServer>? = null,
)

/** conv.mcp_status 等的 result（`{servers: [...]}`）；不成样子时是空的。 */
internal fun mcpServersOf(o: JsonObject?): List<McpServer> =
    o?.arr("servers").orEmpty().filterIsInstance<JsonObject>().mapNotNull(::mcpServerOf)

private fun mcpServerOf(o: JsonObject): McpServer? {
    val name = o.str("name")?.ifEmpty { null } ?: return null
    return McpServer(
        name = name,
        status = McpServerStatus.of(o.str("status")),
        action = o.str("action").orEmpty(),
        canLogout = o.bool("can_logout") == true,
        builtin = o.bool("builtin") == true,
        summary = o.str("summary").orEmpty(),
    )
}

/** conv.mcp_login 的 result。 */
internal fun mcpLoginOf(o: JsonObject?): McpLogin =
    McpLogin(
        authUrl = o?.str("auth_url").orEmpty(),
        callbackExpected = o?.bool("callback_expected") == true,
        servers = o?.takeIf { it.containsKey("servers") }?.let(::mcpServersOf),
    )
