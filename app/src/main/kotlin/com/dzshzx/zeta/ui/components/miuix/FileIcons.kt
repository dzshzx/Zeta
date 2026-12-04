package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.ui.graphics.vector.ImageVector

/** 按文件名或路径的扩展名选对应的文件类型图标（分类表与核心 `helper/transcript/fileicon.go` 保持一致）。 */
fun fileIconFor(file: String): ImageVector {
    if (file.isEmpty() || file.endsWith('/')) return MiuixSymbolIcons.File
    val name = file.substringAfterLast('/').lowercase()
    if (name.isEmpty()) return MiuixSymbolIcons.File
    if (name in CodeFileNames) return ZetaIcons.Code
    val dot = name.lastIndexOf('.')
    if (dot <= 0) return MiuixSymbolIcons.File
    return when (name.substring(dot)) {
        in ImageExts -> MiuixSymbolIcons.Image
        in VideoExts -> MiuixSymbolIcons.Video
        in AudioExts -> MiuixSymbolIcons.Music1
        ".pdf" -> MiuixSymbolIcons.GeneratePdf
        in ArchiveExts -> MiuixSymbolIcons.Compress
        in SlideExts -> MiuixSymbolIcons.Ppt
        in SheetExts -> ZetaIcons.Sheet
        in CodeExts -> ZetaIcons.Code
        else -> MiuixSymbolIcons.File
    }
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

private val ImageExts =
    setOf(".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".heic", ".avif", ".svg", ".ico")

private val VideoExts =
    setOf(".mp4", ".mov", ".mkv", ".webm", ".avi", ".flv", ".m4v", ".3gp", ".wmv", ".mpg", ".mpeg")

private val AudioExts =
    setOf(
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

private val ArchiveExts =
    setOf(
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

private val SlideExts = setOf(".pptx", ".ppt", ".key", ".odp")

private val SheetExts = setOf(".xlsx", ".xls", ".csv", ".tsv", ".ods", ".numbers")

private val CodeExts =
    setOf(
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
