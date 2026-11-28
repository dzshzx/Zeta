package com.dzshzx.zeta.core.conv

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.str
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull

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

/** 这个对话的 Claude Code 进程连着的一台 MCP 服务器（helper/conv/mcp.go 的 MCPServer）。 */
@Immutable
data class McpServer(
    val name: String,
    val status: McpServerStatus,
    /** Claude Code 给的 status 原文：[status] 是 [McpServerStatus.Other] 时照它显示。 */
    val statusText: String = status.wire,
    /** 出错时 Claude Code 给的原文。 */
    val error: String = "",
    /** stdio、http、sse、sdk（Zeta 自己挂的手机工具）等。 */
    val transport: String = "",
    /** user、project、local 等配置来源。 */
    val scope: String = "",
    val version: String = "",
    val tools: List<String> = emptyList(),
) {
    /** Zeta 自己挂进进程的（手机工具 phone）：单独放在最后，不给操作。 */
    val providedByZeta: Boolean
        get() = transport == TRANSPORT_SDK

    /** 能退出登录：连着的远程服务器（http、sse 才有 OAuth 登录）。 */
    val canLogout: Boolean
        get() = status == McpServerStatus.Connected && transport in REMOTE_TRANSPORTS

    companion object {
        const val TRANSPORT_SDK = "sdk"
        private val REMOTE_TRANSPORTS = setOf("http", "sse")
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
    val status = o.str("status").orEmpty()
    return McpServer(
        name = name,
        status = McpServerStatus.of(status),
        statusText = status,
        error = o.str("error").orEmpty(),
        transport = o.str("transport").orEmpty(),
        scope = o.str("scope").orEmpty(),
        version = o.str("version").orEmpty(),
        tools = o.arr("tools").orEmpty().mapNotNull { (it as? JsonPrimitive)?.contentOrNull },
    )
}

/** conv.mcp_login 的 result。 */
internal fun mcpLoginOf(o: JsonObject?): McpLogin =
    McpLogin(
        authUrl = o?.str("auth_url").orEmpty(),
        callbackExpected = o?.bool("callback_expected") == true,
        servers = o?.takeIf { it.containsKey("servers") }?.let(::mcpServersOf),
    )
