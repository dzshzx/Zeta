package com.dzshzx.zeta.ui.markdown

import com.dzshzx.zeta.core.fileUrlPath

private val AllowedSchemes = setOf("http", "https", "mailto")

/**
 * 链接放行：能放行时返回去掉首尾空白的网址，否则 null。协议（第一个 `:` 之前，不分大小写）是 http、https、mailto 的放行； 能还原出主机路径的 `file://`
 * 链接放行；其余（`javascript:`、`intent:`、相对路径、没有协议的）都不放行。
 */
fun safeLinkUrl(url: String): String? {
    val trimmed = url.trim()
    val colon = trimmed.indexOf(':')
    if (colon > 0 && trimmed.substring(0, colon).lowercase() in AllowedSchemes) return trimmed
    return trimmed.takeIf { fileUrlPath(it) != null }
}
