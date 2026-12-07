package com.dzshzx.zeta.ui.markdown

import com.dzshzx.zeta.core.fileUrlPath

private val AllowedSchemes = setOf("http", "https", "mailto")
private const val CONVERSATION_SCHEME = "conversation://"
private val ConversationIdRegex = Regex("^[0-9a-fA-F-]{8,64}$")

/** 解析并校验 `conversation://<id>` 链接中的会话号，非法或非该协议时返回 null。 */
fun conversationLinkId(url: String): String? {
    val trimmed = url.trim()
    if (
        trimmed.length <= CONVERSATION_SCHEME.length ||
            !trimmed.startsWith(CONVERSATION_SCHEME, ignoreCase = true)
    ) {
        return null
    }
    val id = trimmed.substring(CONVERSATION_SCHEME.length)
    return id.takeIf { ConversationIdRegex.matches(it) }
}

/**
 * 链接放行：能放行时返回去掉首尾空白的网址，否则 null。协议（第一个 `:` 之前，不分大小写）是 http、https、mailto 的放行； 能还原出主机路径的 `file://`
 * 链接与合法的 `conversation://` 链接放行；其余（`javascript:`、`intent:`、相对路径、没有协议的）都不放行。
 */
fun safeLinkUrl(url: String): String? {
    val trimmed = url.trim()
    val colon = trimmed.indexOf(':')
    if (colon > 0 && trimmed.substring(0, colon).lowercase() in AllowedSchemes) return trimmed
    return trimmed.takeIf { fileUrlPath(it) != null || conversationLinkId(it) != null }
}
