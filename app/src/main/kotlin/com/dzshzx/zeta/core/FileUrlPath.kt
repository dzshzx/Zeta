package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import java.net.URI
import java.net.URLDecoder
import java.net.URLEncoder

private const val FileScheme = "file://"

/** 解析后的主机本地文件跳转目标：[path] 为干净的主机文件路径，[startLine]/[endLine] 为 1-based 闭区间目标行范围（无时为 null）。 */
@Immutable
data class FileLinkTarget(
    val path: String,
    val startLine: Int? = null,
    val endLine: Int? = null,
) {
    val lineRange: IntRange?
        get() = startLine?.let { start -> start..(endLine?.coerceAtLeast(start) ?: start) }
}

/**
 * 把 Markdown 里的 `file://` 链接还原成主机上的文件路径，去掉 `#L10-L20` 这类行号锚点、`:行号` 后缀与查询参数，并解码百分号编码（如 `%20`、UTF-8
 * 中文）。不是 `file://` 链接或路径为空时返回 null。
 *
 * 形如 `file:///C:/Users/a.txt` 的 Windows 盘符路径会去掉前导 `/`，返回 `C:/Users/a.txt`；`file://localhost/a/b` 返回
 * `/a/b`；带其他主机名的（如 `file://server/share/a`）返回 `//server/share/a`。逻辑同 Go 侧 `hostlink.FileURLPath`。
 */
internal fun fileUrlPath(raw: String): String? = parseFileLinkTarget(raw)?.path

/**
 * 把 `file://` 链接解析为 [FileLinkTarget]：保留并规整 `#Lstart`、`#Lstart-Lend`、`#LstartCcol-LendCcol` 以及路径尾部
 * `:line`/`:line:col`/`:line-end` 行号范围（1-based 闭区间，非法行号忽略，结束行小于起始行时收紧到起始行）。
 */
internal fun parseFileLinkTarget(raw: String): FileLinkTarget? {
    val trimmed = raw.trim()
    if (!trimmed.startsWith(FileScheme, ignoreCase = true)) return null
    val parsed = parseFileUrlParts(trimmed) ?: return null
    val (host, rawPath, fragment) = parsed
    val rawHostPath =
        when {
            host.isNotEmpty() && !host.equals("localhost", ignoreCase = true) ->
                if (rawPath.isEmpty()) return null else "//$host$rawPath"
            isWindowsDrivePath(rawPath) -> rawPath.substring(1)
            else -> rawPath
        }
    if (rawHostPath.isEmpty()) return null
    val (cleanPath, pathRange) = splitTrailingLineSpec(rawHostPath)
    if (cleanPath.isEmpty()) return null
    val range = parseFragmentLineRange(fragment) ?: pathRange
    return FileLinkTarget(
        path = cleanPath,
        startLine = range?.first,
        endLine = range?.last,
    )
}

/** 把 [FileLinkTarget] 编码为规范 `file:///abs/path#Lstart(-Lend)` URI。 */
internal fun toCanonicalFileUrl(target: FileLinkTarget): String {
    val clean = target.path.trim()
    val slashPath = clean.replace('\\', '/')
    val encoded =
        if (slashPath.startsWith("//")) {
            val rest = slashPath.removePrefix("//")
            val sep = rest.indexOf('/')
            if (sep < 0) {
                "file://$rest"
            } else {
                val host = rest.substring(0, sep)
                val pathPart = encodeFileUriPath(rest.substring(sep))
                "file://$host$pathPart"
            }
        } else {
            val normalizedPath =
                when {
                    slashPath.startsWith("/") -> slashPath
                    isBareWindowsDrivePath(slashPath) -> "/$slashPath"
                    else -> "/$slashPath"
                }
            "file://${encodeFileUriPath(normalizedPath)}"
        }
    val range = target.lineRange ?: return encoded
    return if (range.first == range.last) "$encoded#L${range.first}"
    else "$encoded#L${range.first}-L${range.last}"
}

private fun encodeFileUriPath(path: String): String =
    path.split('/').joinToString("/") { segment ->
        if (segment.isEmpty()) ""
        else if (segment.length == 2 && segment[0].isLetter() && segment[1] == ':') segment
        else URLEncoder.encode(segment, "UTF-8").replace("+", "%20")
    }

private data class ParsedFileUrl(val host: String, val path: String, val fragment: String)

private fun parseFileUrlParts(trimmed: String): ParsedFileUrl? {
    val parsed = runCatching {
        val uri = URI(trimmed)
        ParsedFileUrl(
            host = uri.host.orEmpty(),
            path = uri.path.orEmpty(),
            fragment = uri.fragment.orEmpty(),
        )
    }
        .getOrNull()
    if (parsed != null) return parsed
    // 链接里带未转义的 % 或空格时按字面拆分，尽量还原路径与锚点。
    val noScheme = trimmed.substring(FileScheme.length)
    val hash = noScheme.indexOf('#')
    val beforeHash = if (hash >= 0) noScheme.substring(0, hash) else noScheme
    val fragment = if (hash >= 0) noScheme.substring(hash + 1) else ""
    val rest = beforeHash.substringBefore('?')
    val slash = rest.indexOf('/')
    if (slash < 0) return null
    val host = rest.substring(0, slash)
    val rawPath = rest.substring(slash)
    return ParsedFileUrl(host, decodePercentUtf8(rawPath) ?: rawPath, fragment)
}

private val FragmentLineRegex = Regex("""^[Ll]?(\d+)(?:[Cc]\d+)?(?:-[Ll]?(\d+)(?:[Cc]\d+)?)?$""")

internal fun parseFragmentLineRange(fragment: String): IntRange? {
    val clean = fragment.trim().removePrefix("#")
    if (clean.isEmpty()) return null
    val match = FragmentLineRegex.matchEntire(clean) ?: return null
    val start = match.groupValues[1].toIntOrNull()?.takeIf { it > 0 } ?: return null
    val rawEnd = match.groupValues[2].toIntOrNull()?.takeIf { it > 0 }
    val end = if (rawEnd == null || rawEnd < start) start else rawEnd
    return start..end
}

private val TrailingLineColonRegex = Regex(""":(\d+)(?::\d+|-\d+)?$""")
private val TrailingLineHashRegex = Regex("""#([Ll]?\d+(?:[Cc]\d+)?(?:-[Ll]?\d+(?:[Cc]\d+)?)?)$""")

internal fun splitTrailingLineSpec(raw: String): Pair<String, IntRange?> {
    val hashMatch = TrailingLineHashRegex.find(raw)
    if (hashMatch != null) {
        val range = parseFragmentLineRange(hashMatch.groupValues[1])
        if (range != null) {
            val base = raw.substring(0, hashMatch.range.first)
            if (base.isNotEmpty()) return base to range
        }
    }
    val colonMatch = TrailingLineColonRegex.find(raw) ?: return raw to null
    // 避免把 Windows 盘符 `C:` 误切
    if (colonMatch.range.first <= 1) return raw to null
    val base = raw.substring(0, colonMatch.range.first)
    // 仅当冒号前具备有效文件扩展名或常见无扩展名构建文件时才剥离 `:行号`，避免破坏 `release:2026` 等真实文件名
    if (!hasFileBaseForColonLine(base)) return raw to null
    val spec = colonMatch.value.removePrefix(":")
    val range =
        if ('-' in spec) {
            val parts = spec.split('-', limit = 2)
            val s = parts[0].toIntOrNull()?.takeIf { it > 0 }
            val e = parts[1].toIntOrNull()?.takeIf { it > 0 }
            if (s != null) s..(if (e != null && e >= s) e else s) else null
        } else {
            val s = spec.substringBefore(':').toIntOrNull()?.takeIf { it > 0 }
            s?.let { it..it }
        }
    return if (range != null && base.isNotEmpty()) base to range else raw to null
}

private fun hasFileBaseForColonLine(path: String): Boolean {
    val base = path.replace('\\', '/').substringAfterLast('/')
    if (base.isEmpty() || base == "." || base == "..") return false
    if (base.lowercase() in KNOWN_EXTENSIONLESS_FILES) return true
    val dot = base.lastIndexOf('.')
    if (dot !in 1 until base.lastIndex) return false
    val ext = base.substring(dot + 1).lowercase()
    return isPlausibleExtension(ext)
}

private fun isPlausibleExtension(ext: String): Boolean =
    ext.length in 1..10 &&
        ext[0].isLetter() &&
        ext.all { it.isLetterOrDigit() } &&
        ext !in TLD_BLOCKLIST

/**
 * 解析流式输出或未改写正文中的本地文件引用（支持绝对路径、`~/` 与相对路径，以及可选 `#L...` / `:line(:col)` / `:line-end`）。
 * - [requireLineSpec] 为 true 时仅接受带显式行号的引用（用于正文裸路径匹配）。
 * - [requireSlashOrLineSpec] 为 true 时要求包含路径分隔符或显式行号（用于行内反引号，避免把
 *   `console.log`/`process.env`/`data.sum` 等代码成员访问误判为文件）。
 */
internal fun resolveLocalFileReference(
    raw: String,
    cwd: String,
    home: String,
    requireLineSpec: Boolean = false,
    requireSlashOrLineSpec: Boolean = false,
): FileLinkTarget? {
    val trimmed = raw.trim()
    if (trimmed.isEmpty() || trimmed.any { it.isWhitespace() || it.code < 0x20 }) return null
    if (trimmed.startsWith(FileScheme, ignoreCase = true)) {
        val target = parseFileLinkTarget(trimmed) ?: return null
        if (requireLineSpec && target.startLine == null) return null
        return target
    }
    if ("://" in trimmed || trimmed.startsWith("mailto:", ignoreCase = true)) return null
    val (pathPart, lineRange) = splitTrailingLineSpec(trimmed)
    if (requireLineSpec && lineRange == null) return null
    if (
        !looksLikeLocalFilePath(
            path = pathPart,
            hasLineSpec = lineRange != null,
            requireSlashOrLineSpec = requireSlashOrLineSpec,
        )
    ) {
        return null
    }
    val resolved = resolveAgainstBase(pathPart, cwd, home) ?: return null
    return FileLinkTarget(
        path = resolved,
        startLine = lineRange?.first,
        endLine = lineRange?.last,
    )
}

private fun looksLikeDomainPath(normalized: String): Boolean {
    if (
        normalized.startsWith("/") ||
            normalized.startsWith("./") ||
            normalized.startsWith("../") ||
            normalized.startsWith("~/") ||
            isBareWindowsDrivePath(normalized)
    ) {
        return false
    }
    val slash = normalized.indexOf('/')
    if (slash <= 0) return false
    val first = normalized.substring(0, slash).lowercase()
    val dot = first.lastIndexOf('.')
    if (dot !in 1 until first.lastIndex) return false
    val tld = first.substring(dot + 1)
    return tld in DOMAIN_TLDS
}

private fun looksLikeLocalFilePath(
    path: String,
    hasLineSpec: Boolean,
    requireSlashOrLineSpec: Boolean = false,
): Boolean {
    if (path.isEmpty() || path.endsWith('/') || path.endsWith('\\')) return false
    // 排除纯数字（例如 12:30 时间或端口号）
    if (path.all { it.isDigit() || it == '.' }) return false
    val normalized = path.replace('\\', '/')
    if (looksLikeDomainPath(normalized)) return false
    val base = normalized.substringAfterLast('/')
    if (base.isEmpty() || base == "." || base == "..") return false
    val isAbs =
        normalized.startsWith("/") ||
            normalized.startsWith("~/") ||
            isBareWindowsDrivePath(normalized)
    val hasSlash = '/' in normalized
    if (requireSlashOrLineSpec && !hasSlash && !hasLineSpec) return false
    val dot = base.lastIndexOf('.')
    val ext = if (dot in 1 until base.lastIndex) base.substring(dot + 1).lowercase() else ""
    if (ext in KNOWN_FILE_EXTS) return true
    if (base.lowercase() in KNOWN_EXTENSIONLESS_FILES && (isAbs || hasSlash || hasLineSpec)) {
        return true
    }
    // 明确带路径前缀且扩展名以字母开头（避开 `api/v1.0:2` 与 `domain.com:8080`）
    if (isAbs && isPlausibleExtension(ext)) return true
    if (hasSlash && hasLineSpec && isPlausibleExtension(ext)) return true
    return false
}

private fun resolveAgainstBase(path: String, cwd: String, home: String): String? {
    val clean = path.replace('\\', '/')
    return when {
        clean.startsWith("/") -> normalizePosixPath(clean)
        isBareWindowsDrivePath(clean) -> normalizePosixPath(clean)
        clean.startsWith("~/") -> {
            val rawHome = home.trim().replace('\\', '/')
            val h = if (rawHome == "/") "/" else rawHome.trimEnd('/')
            if (h.isEmpty()) null else normalizePosixPath("$h/${clean.removePrefix("~/")}")
        }
        else -> {
            val rawBase = cwd.trim().replace('\\', '/')
            val base = if (rawBase == "/") "/" else rawBase.trimEnd('/')
            if (base.isEmpty()) null else normalizePosixPath("$base/$clean")
        }
    }
}

private fun normalizePosixPath(raw: String): String {
    val slash = raw.replace('\\', '/')
    val driveRoot = if (isBareWindowsDrivePath(slash)) slash.substring(0, 2) + "/" else null
    val prefix =
        when {
            driveRoot != null -> driveRoot
            slash.startsWith("/") -> "/"
            else -> ""
        }
    val rest =
        when {
            driveRoot != null -> slash.substring(3)
            slash.startsWith("/") -> slash.substring(1)
            else -> slash
        }
    val parts = ArrayList<String>()
    for (seg in rest.split('/')) {
        when (seg) {
            "",
            "." -> continue
            ".." -> if (parts.isNotEmpty()) parts.removeAt(parts.lastIndex)
            else -> parts += seg
        }
    }
    return prefix + parts.joinToString("/")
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

private fun isBareWindowsDrivePath(path: String): Boolean =
    path.length >= 3 &&
        (path[0] in 'A'..'Z' || path[0] in 'a'..'z') &&
        path[1] == ':' &&
        (path[2] == '/' || path[2] == '\\')

private val TLD_BLOCKLIST =
    setOf("com", "org", "net", "io", "dev", "app", "cn", "edu", "gov", "local", "internal")

private val DOMAIN_TLDS =
    TLD_BLOCKLIST +
        setOf("co", "ai", "me", "gg", "xyz", "uk", "de", "jp", "fr", "info", "biz", "tv")

private val KNOWN_EXTENSIONLESS_FILES =
    setOf(
        "makefile",
        "dockerfile",
        "containerfile",
        "justfile",
        "jenkinsfile",
        "gemfile",
        "podfile",
        "procfile",
        "build",
        "workspace",
        "license",
        "readme",
    )

private val KNOWN_FILE_EXTS =
    setOf(
        "go",
        "kt",
        "kts",
        "java",
        "swift",
        "py",
        "js",
        "mjs",
        "cjs",
        "ts",
        "tsx",
        "jsx",
        "c",
        "cc",
        "cpp",
        "cxx",
        "h",
        "hh",
        "hpp",
        "rs",
        "rb",
        "php",
        "sh",
        "bash",
        "zsh",
        "fish",
        "ps1",
        "bat",
        "cmd",
        "sql",
        "html",
        "htm",
        "css",
        "scss",
        "sass",
        "less",
        "vue",
        "svelte",
        "dart",
        "lua",
        "r",
        "m",
        "mm",
        "zig",
        "proto",
        "gradle",
        "cmake",
        "json",
        "jsonc",
        "jsonl",
        "yaml",
        "yml",
        "toml",
        "xml",
        "ini",
        "conf",
        "cfg",
        "env",
        "properties",
        "plist",
        "nix",
        "tf",
        "hcl",
        "graphql",
        "gql",
        "ipynb",
        "mod",
        "sum",
        "lock",
        "md",
        "markdown",
        "txt",
        "log",
        "csv",
        "tsv",
        "pdf",
        "svg",
        "png",
        "jpg",
        "jpeg",
        "webp",
        "gif",
        "bmp",
        "heic",
        "avif",
        "ico",
        "mp3",
        "wav",
        "m4a",
        "aac",
        "ogg",
        "flac",
        "opus",
        "weba",
        "mp4",
        "webm",
        "mov",
        "m4v",
        "mkv",
        "ogv",
        "zip",
        "tar",
        "gz",
        "tgz",
        "xlsx",
        "xls",
        "docx",
        "doc",
        "pptx",
        "ppt",
        "diff",
        "patch",
    )
