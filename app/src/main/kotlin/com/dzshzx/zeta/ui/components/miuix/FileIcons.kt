package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.ui.graphics.vector.ImageVector
import java.util.Locale

/** 文件图标类别（与核心 `helper/transcript/present.go` 的 `ToolIcon` 同名）映射到矢量图标，非文件类别返回 null。 */
fun fileTypeIcon(kind: String): ImageVector? =
    when (kind) {
        "file" -> MiuixSymbolIcons.File
        "image" -> MiuixSymbolIcons.Image
        "video" -> MiuixSymbolIcons.Video
        "audio" -> MiuixSymbolIcons.Music1
        "code" -> ZetaIcons.Code
        "sheet" -> ZetaIcons.Sheet
        "slide" -> MiuixSymbolIcons.Ppt
        "pdf" -> MiuixSymbolIcons.GeneratePdf
        "archive" -> MiuixSymbolIcons.Compress
        else -> null
    }

/** 按文件名或路径的扩展名选对应的文件类型图标（分类表与核心 `helper/transcript/fileicon.go` 保持一致）。 */
fun fileIconFor(file: String): ImageVector =
    fileTypeIcon(fileIconKind(file)) ?: MiuixSymbolIcons.File

private fun fileIconKind(file: String): String {
    if (file.isEmpty() || file.endsWith('/') || file.endsWith('\\')) return "file"
    val start = maxOf(file.lastIndexOf('/'), file.lastIndexOf('\\')) + 1
    val dot = file.lastIndexOf('.')
    if (dot >= start) {
        val ext = file.substring(dot).lowercase(Locale.ROOT)
        FileIconByExt[ext]?.let {
            return it
        }
    }
    val name =
        if (start == 0) file.lowercase(Locale.ROOT)
        else file.substring(start).lowercase(Locale.ROOT)
    return if (name in CodeFileNames) "code" else "file"
}

private val CodeFileNames =
    setOf(
        "makefile",
        "dockerfile",
        "containerfile",
        "justfile",
        "jenkinsfile",
        "gemfile",
        "podfile",
        "procfile",
    )

private val FileIconByExt: Map<String, String> = buildMap {
    fun add(kind: String, vararg exts: String) {
        for (ext in exts) put(ext, kind)
    }
    add("image", ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".heic", ".avif", ".svg", ".ico")
    add(
        "video",
        ".mp4",
        ".mov",
        ".mkv",
        ".webm",
        ".avi",
        ".flv",
        ".m4v",
        ".3gp",
        ".wmv",
        ".mpg",
        ".mpeg",
    )
    add(
        "audio",
        ".mp3",
        ".wav",
        ".flac",
        ".aac",
        ".ogg",
        ".m4a",
        ".opus",
        ".wma",
        ".amr",
        ".aiff",
        ".mid",
        ".midi",
    )
    add("pdf", ".pdf")
    add(
        "archive",
        ".zip",
        ".tar",
        ".gz",
        ".tgz",
        ".bz2",
        ".xz",
        ".7z",
        ".rar",
        ".zst",
        ".apk",
        ".ipa",
        ".msi",
        ".dmg",
        ".deb",
        ".rpm",
        ".cab",
        ".iso",
    )
    add("slide", ".pptx", ".ppt", ".key", ".odp")
    add("sheet", ".xlsx", ".xls", ".csv", ".tsv", ".ods", ".numbers")
    add(
        "code",
        ".go",
        ".kt",
        ".kts",
        ".java",
        ".swift",
        ".py",
        ".js",
        ".mjs",
        ".cjs",
        ".ts",
        ".tsx",
        ".jsx",
        ".c",
        ".cc",
        ".cpp",
        ".cxx",
        ".h",
        ".hh",
        ".hpp",
        ".rs",
        ".rb",
        ".php",
        ".sh",
        ".bash",
        ".zsh",
        ".fish",
        ".ps1",
        ".bat",
        ".cmd",
        ".sql",
        ".html",
        ".htm",
        ".css",
        ".scss",
        ".sass",
        ".less",
        ".vue",
        ".svelte",
        ".dart",
        ".lua",
        ".r",
        ".m",
        ".mm",
        ".zig",
        ".proto",
        ".gradle",
        ".cmake",
        ".json",
        ".jsonc",
        ".jsonl",
        ".yaml",
        ".yml",
        ".toml",
        ".xml",
        ".ini",
        ".conf",
        ".cfg",
        ".env",
        ".properties",
        ".plist",
        ".nix",
        ".tf",
        ".hcl",
        ".graphql",
        ".gql",
        ".ipynb",
        ".mod",
        ".sum",
        ".lock",
    )
}
