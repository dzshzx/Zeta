package com.dzshzx.zeta.core

import java.net.URI
import java.net.URLDecoder

private const val FileScheme = "file://"

/**
 * 把 Markdown 里的 `file://` 链接还原成主机上的文件路径，去掉 `#L10-L20` 这类行号锚点与查询参数，并解码百分号编码（如 `%20`、UTF-8 中文）。不是
 * `file://` 链接或路径为空时返回 null。
 *
 * 形如 `file:///C:/Users/a.txt` 的 Windows 盘符路径会去掉前导 `/`，返回 `C:/Users/a.txt`；`file://localhost/a/b` 返回
 * `/a/b`；带其他主机名的（如 `file://server/share/a`）返回 `//server/share/a`。逻辑同 Go 侧 `hostlink.FileURLPath`。
 */
internal fun fileUrlPath(raw: String): String? {
    val trimmed = raw.trim()
    if (!trimmed.startsWith(FileScheme, ignoreCase = true)) return null
    val parsed = parseFileUrlParts(trimmed) ?: return null
    val (host, rawPath) = parsed
    val path =
        when {
            host.isNotEmpty() && !host.equals("localhost", ignoreCase = true) ->
                if (rawPath.isEmpty()) return null else "//$host$rawPath"
            isWindowsDrivePath(rawPath) -> rawPath.substring(1)
            else -> rawPath
        }
    return path.ifEmpty { null }
}

private fun parseFileUrlParts(trimmed: String): Pair<String, String>? {
    val parsed = runCatching {
        val uri = URI(trimmed)
        (uri.host.orEmpty()) to (uri.path.orEmpty())
    }
        .getOrNull()
    if (parsed != null) return parsed
    // 链接里带未转义的 % 或空格时按字面拆分，尽量还原路径。
    val rest = trimmed.substring(FileScheme.length).substringBefore('#').substringBefore('?')
    val slash = rest.indexOf('/')
    if (slash < 0) return null
    val host = rest.substring(0, slash)
    val rawPath = rest.substring(slash)
    return host to (decodePercentUtf8(rawPath) ?: rawPath)
}

internal fun decodePercentUtf8(input: String): String? =
    if ('%' !in input) input
    else
        try {
            URLDecoder.decode(input.replace("+", "%2B"), "UTF-8")
        } catch (_: IllegalArgumentException) {
            null
        }

private fun isWindowsDrivePath(path: String): Boolean =
    path.length >= 3 &&
        path[0] == '/' &&
        (path[1] in 'A'..'Z' || path[1] in 'a'..'z') &&
        path[2] == ':' &&
        (path.length == 3 || path[3] == '/')
