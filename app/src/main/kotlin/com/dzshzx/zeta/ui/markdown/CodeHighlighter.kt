package com.dzshzx.zeta.ui.markdown

import androidx.collection.LruCache
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.remember
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import com.dzshzx.zeta.core.fileBaseName
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.syntaxAnnotation
import com.dzshzx.zeta.ui.components.syntaxComment
import com.dzshzx.zeta.ui.components.syntaxFunction
import com.dzshzx.zeta.ui.components.syntaxKeyword
import com.dzshzx.zeta.ui.components.syntaxNumber
import com.dzshzx.zeta.ui.components.syntaxString
import com.dzshzx.zeta.ui.components.syntaxType
import java.util.concurrent.atomic.AtomicLong
import top.yukonga.miuix.kmp.theme.Colors
import top.yukonga.miuix.kmp.theme.MiuixTheme

enum class SyntaxTokenKind {
    Keyword,
    String,
    Comment,
    Number,
    Type,
    Function,
    Annotation,
}

@Immutable data class SyntaxSpan(val start: Int, val end: Int, val kind: SyntaxTokenKind)

@Immutable
data class SyntaxPalette(
    val keyword: Color,
    val string: Color,
    val comment: Color,
    val number: Color,
    val type: Color,
    val function: Color,
    val annotation: Color,
) {
    fun colorFor(kind: SyntaxTokenKind): Color =
        when (kind) {
            SyntaxTokenKind.Keyword -> keyword
            SyntaxTokenKind.String -> string
            SyntaxTokenKind.Comment -> comment
            SyntaxTokenKind.Number -> number
            SyntaxTokenKind.Type -> type
            SyntaxTokenKind.Function -> function
            SyntaxTokenKind.Annotation -> annotation
        }
}

/** 语法色只随深浅色变。 */
internal fun syntaxPalette(colors: Colors): SyntaxPalette =
    SyntaxPalette(
        keyword = colors.syntaxKeyword,
        string = colors.syntaxString,
        comment = colors.syntaxComment,
        number = colors.syntaxNumber,
        type = colors.syntaxType,
        function = colors.syntaxFunction,
        annotation = colors.syntaxAnnotation,
    )

@Composable
internal fun rememberSyntaxPalette(): SyntaxPalette {
    val colors = MiuixTheme.colorScheme
    return remember(colors.isDark) { syntaxPalette(colors) }
}

private enum class CodeLang(val id: String) {
    Go("go"),
    Kotlin("kotlin"),
    Java("java"),
    Python("python"),
    JsTs("ts"),
    Rust("rust"),
    CFamily("c"),
    Shell("shell"),
    Json("json"),
    Yaml("yaml"),
    Toml("toml"),
    Sql("sql"),
    Markup("html"),
    Css("css"),
    Diff("diff"),
    Markdown("markdown"),
}

internal fun inferCodeLanguage(hint: String?): String? = resolveLang(hint)?.id

private fun resolveLang(hint: String?): CodeLang? {
    val raw = hint?.trim()?.lowercase().orEmpty()
    if (raw.isEmpty()) return null
    val base = fileBaseName(raw)
    val key = if ('.' in base) base.substringAfterLast('.') else base
    return when (key) {
        "go",
        "golang" -> CodeLang.Go
        "kt",
        "kts",
        "kotlin" -> CodeLang.Kotlin
        "java" -> CodeLang.Java
        "py",
        "python",
        "pyw" -> CodeLang.Python
        "js",
        "mjs",
        "cjs",
        "jsx",
        "javascript",
        "ts",
        "tsx",
        "typescript" -> CodeLang.JsTs
        "rs",
        "rust" -> CodeLang.Rust
        "c",
        "h",
        "cc",
        "cpp",
        "cxx",
        "hpp",
        "hh",
        "c++",
        "objc",
        "m",
        "mm",
        "swift",
        "dart",
        "cs",
        "csharp",
        "zig" -> CodeLang.CFamily
        "sh",
        "bash",
        "zsh",
        "fish",
        "shell",
        "makefile",
        "dockerfile",
        "containerfile" -> CodeLang.Shell
        "json",
        "jsonc",
        "jsonl" -> CodeLang.Json
        "yaml",
        "yml" -> CodeLang.Yaml
        "toml",
        "ini",
        "conf",
        "cfg",
        "env",
        "properties" -> CodeLang.Toml
        "sql" -> CodeLang.Sql
        "html",
        "htm",
        "xml",
        "svg",
        "plist" -> CodeLang.Markup
        "css",
        "scss",
        "sass",
        "less" -> CodeLang.Css
        "diff",
        "patch" -> CodeLang.Diff
        "md",
        "markdown" -> CodeLang.Markdown
        else -> null
    }
}

private const val MAX_INLINE_HIGHLIGHT_CHARS = 64_000
private const val MAX_HIGHLIGHT_CHARS = 200_000
private const val SEMANTIC_CACHE_BUDGET_BYTES = 2 * 1024 * 1024
private const val SEMANTIC_CACHE_MIN_WEIGHT = 256

private data class SemanticTokenKey(val code: String, val langId: String)

private val semanticTokenCache =
    object : LruCache<SemanticTokenKey, List<SyntaxSpan>>(SEMANTIC_CACHE_BUDGET_BYTES) {
        override fun sizeOf(key: SemanticTokenKey, value: List<SyntaxSpan>): Int =
            maxOf(key.code.length + value.size * 16, SEMANTIC_CACHE_MIN_WEIGHT)
    }

private val semanticLexCounter = AtomicLong(0L)

internal fun semanticLexCountForTest(): Long = semanticLexCounter.get()

internal fun resetSemanticTokenCacheForTest() {
    semanticTokenCache.evictAll()
    semanticLexCounter.set(0L)
}

/** 与主题颜色完全解耦的语义词法分词：按 `(code, langId)` 进进程级 LRU 缓存；深浅色切换零重分词。 */
internal fun tokenizeSemantic(
    code: String,
    languageHint: String?,
    maxChars: Int = MAX_HIGHLIGHT_CHARS,
): List<SyntaxSpan> {
    if (code.isEmpty() || code.length > maxChars) return emptyList()
    val lang = resolveLang(languageHint) ?: return emptyList()
    val key = SemanticTokenKey(code, lang.id)
    semanticTokenCache[key]?.let {
        return it
    }
    semanticLexCounter.incrementAndGet()
    val spans = tokenize(code, lang)
    semanticTokenCache.put(key, spans)
    return spans
}

/** 将主题无关的 [SyntaxSpan] 列表按 [palette] 映射到 [AnnotatedString]（O(spans.size)，无重新词法扫描）。 */
internal fun applySyntaxPalette(
    code: String,
    spans: List<SyntaxSpan>,
    palette: SyntaxPalette,
): AnnotatedString {
    if (spans.isEmpty() || code.isEmpty()) return AnnotatedString(code)
    return buildAnnotatedString {
        append(code)
        for (span in spans) {
            if (span.end > span.start && span.end <= code.length) {
                addStyle(SpanStyle(color = palette.colorFor(span.kind)), span.start, span.end)
            }
        }
    }
}

internal fun highlightCode(
    code: String,
    languageHint: String?,
    palette: SyntaxPalette,
): AnnotatedString {
    if (code.isEmpty() || code.length > MAX_INLINE_HIGHLIGHT_CHARS) return AnnotatedString(code)
    val spans = tokenizeSemantic(code, languageHint, maxChars = MAX_INLINE_HIGHLIGHT_CHARS)
    return applySyntaxPalette(code, spans, palette)
}

internal fun highlightCodeLines(
    lines: List<String>,
    languageHint: String?,
    palette: SyntaxPalette,
): List<AnnotatedString> {
    if (lines.isEmpty()) return emptyList()
    if (resolveLang(languageHint) == null) return lines.map(::AnnotatedString)
    var totalChars = 0
    for (line in lines) {
        totalChars += line.length + 1
        if (totalChars > MAX_HIGHLIGHT_CHARS) return lines.map(::AnnotatedString)
    }
    val joined = lines.joinToString("\n")
    val spans = tokenizeSemantic(joined, languageHint, maxChars = MAX_HIGHLIGHT_CHARS)
    if (spans.isEmpty()) return lines.map(::AnnotatedString)
    val result = ArrayList<AnnotatedString>(lines.size)
    var lineStart = 0
    var spanIdx = 0
    for (line in lines) {
        val lineEnd = lineStart + line.length
        while (spanIdx < spans.size && spans[spanIdx].end <= lineStart) spanIdx++
        if (spanIdx >= spans.size || spans[spanIdx].start >= lineEnd) {
            result += AnnotatedString(line)
        } else {
            result += buildAnnotatedString {
                append(line)
                var j = spanIdx
                while (j < spans.size && spans[j].start < lineEnd) {
                    val s = maxOf(spans[j].start, lineStart) - lineStart
                    val e = minOf(spans[j].end, lineEnd) - lineStart
                    if (e > s) {
                        addStyle(SpanStyle(color = palette.colorFor(spans[j].kind)), s, e)
                    }
                    j++
                }
            }
        }
        lineStart = lineEnd + 1
    }
    return result
}

private fun tokenize(code: String, lang: CodeLang): List<SyntaxSpan> =
    when (lang) {
        CodeLang.Diff -> tokenizeDiff(code)
        CodeLang.Markup -> tokenizeMarkup(code)
        CodeLang.Json -> tokenizeJson(code)
        CodeLang.Yaml,
        CodeLang.Toml -> tokenizeKeyValue(code, lang)
        CodeLang.Markdown -> tokenizeMarkdownSource(code)
        else -> tokenizeCLike(code, lang)
    }

private fun tokenizeDiff(code: String): List<SyntaxSpan> {
    val out = ArrayList<SyntaxSpan>()
    var pos = 0
    while (pos < code.length) {
        val nl = code.indexOf('\n', pos).let { if (it < 0) code.length else it }
        if (nl > pos) {
            val kind =
                when {
                    code.startsWith("@@", pos) -> SyntaxTokenKind.Type
                    code.startsWith("+++", pos) || code.startsWith("---", pos) ->
                        SyntaxTokenKind.Comment
                    code[pos] == '+' -> SyntaxTokenKind.String
                    code[pos] == '-' -> SyntaxTokenKind.Keyword
                    else -> null
                }
            if (kind != null) out += SyntaxSpan(pos, nl, kind)
        }
        pos = nl + 1
    }
    return out
}

private fun tokenizeMarkdownSource(code: String): List<SyntaxSpan> {
    val out = ArrayList<SyntaxSpan>()
    var pos = 0
    while (pos < code.length) {
        val nl = code.indexOf('\n', pos).let { if (it < 0) code.length else it }
        val line = code.substring(pos, nl)
        val trimmed = line.trimStart()
        when {
            trimmed.startsWith("#") -> out += SyntaxSpan(pos, nl, SyntaxTokenKind.Keyword)
            trimmed.startsWith("```") || trimmed.startsWith("~~~") ->
                out += SyntaxSpan(pos, nl, SyntaxTokenKind.Comment)
            else -> {
                var i = pos
                while (i < nl) {
                    if (code[i] == '`') {
                        val end = code.indexOf('`', i + 1)
                        if (end in (i + 1) until nl) {
                            out += SyntaxSpan(i, end + 1, SyntaxTokenKind.String)
                            i = end + 1
                            continue
                        }
                    }
                    i++
                }
            }
        }
        pos = nl + 1
    }
    return out
}

private fun tokenizeMarkup(code: String): List<SyntaxSpan> {
    val out = ArrayList<SyntaxSpan>()
    val n = code.length
    var i = 0
    while (i < n) {
        if (code.startsWith("<!--", i)) {
            val end = code.indexOf("-->", i + 4).let { if (it < 0) n else it + 3 }
            out += SyntaxSpan(i, end, SyntaxTokenKind.Comment)
            i = end
            continue
        }
        if (code[i] == '<') {
            var j = i + 1
            if (j < n && (code[j] == '/' || code[j] == '!' || code[j] == '?')) j++
            val nameStart = j
            while (j < n && (code[j].isLetterOrDigit() || code[j] in "-_:")) j++
            if (j > nameStart) {
                out += SyntaxSpan(i, j, SyntaxTokenKind.Keyword)
            }
            while (j < n && code[j] != '>') {
                when {
                    code[j] == '"' || code[j] == '\'' -> {
                        val q = code[j]
                        val s = j++
                        while (j < n && code[j] != q) j++
                        if (j < n) j++
                        out += SyntaxSpan(s, j, SyntaxTokenKind.String)
                    }
                    code[j].isLetter() || code[j] == '_' -> {
                        val s = j++
                        while (j < n && (code[j].isLetterOrDigit() || code[j] in "-_:")) j++
                        out += SyntaxSpan(s, j, SyntaxTokenKind.Type)
                    }
                    else -> j++
                }
            }
            if (j < n && code[j] == '>') {
                out += SyntaxSpan(j, j + 1, SyntaxTokenKind.Keyword)
                j++
            }
            i = j
            continue
        }
        i++
    }
    return out
}

private fun tokenizeJson(code: String): List<SyntaxSpan> {
    val out = ArrayList<SyntaxSpan>()
    val n = code.length
    var i = 0
    while (i < n) {
        val c = code[i]
        when {
            c == '/' && i + 1 < n && code[i + 1] == '/' -> {
                val end = code.indexOf('\n', i + 2).let { if (it < 0) n else it }
                out += SyntaxSpan(i, end, SyntaxTokenKind.Comment)
                i = end
            }
            c == '"' -> {
                val end = scanQuoted(code, i, '"')
                var k = end
                while (k < n && (code[k] == ' ' || code[k] == '\t')) k++
                val isKey = k < n && code[k] == ':'
                out +=
                    SyntaxSpan(i, end, if (isKey) SyntaxTokenKind.Type else SyntaxTokenKind.String)
                i = end
            }
            c.isDigit() || (c == '-' && i + 1 < n && code[i + 1].isDigit()) -> {
                val end = scanNumber(code, i)
                out += SyntaxSpan(i, end, SyntaxTokenKind.Number)
                i = end
            }
            c.isLetter() -> {
                val end = scanIdent(code, i)
                val word = code.substring(i, end)
                if (word == "true" || word == "false" || word == "null") {
                    out += SyntaxSpan(i, end, SyntaxTokenKind.Keyword)
                }
                i = end
            }
            else -> i++
        }
    }
    return out
}

private fun tokenizeKeyValue(code: String, lang: CodeLang): List<SyntaxSpan> {
    val out = ArrayList<SyntaxSpan>()
    val n = code.length
    var pos = 0
    while (pos < n) {
        val nl = code.indexOf('\n', pos).let { if (it < 0) n else it }
        var i = pos
        while (i < nl && (code[i] == ' ' || code[i] == '\t')) i++
        if (i < nl && code[i] == '#') {
            out += SyntaxSpan(i, nl, SyntaxTokenKind.Comment)
            pos = nl + 1
            continue
        }
        if (lang == CodeLang.Toml && i < nl && code[i] == '[') {
            val close = indexInLine(code, ']', i + 1, nl)
            if (close >= 0) {
                val end = if (close + 1 < nl && code[close + 1] == ']') close + 2 else close + 1
                out += SyntaxSpan(i, end, SyntaxTokenKind.Keyword)
                pos = nl + 1
                continue
            }
        }
        if (lang == CodeLang.Yaml && i + 1 < nl && code[i] == '-' && code[i + 1] == ' ') {
            i += 2
        }
        val sepChar = if (lang == CodeLang.Toml) '=' else ':'
        val sep = indexInLine(code, sepChar, i, nl).takeIf { it > i }
        val scanStart =
            if (sep != null && (lang == CodeLang.Toml || sep + 1 == nl || code[sep + 1] == ' ')) {
                out += SyntaxSpan(i, sep, SyntaxTokenKind.Type)
                sep + 1
            } else {
                i
            }
        var j = scanStart
        while (j < nl) {
            val c = code[j]
            when {
                c == '#' && (j == scanStart || code[j - 1].isWhitespace()) -> {
                    out += SyntaxSpan(j, nl, SyntaxTokenKind.Comment)
                    j = nl
                }
                c == '"' || c == '\'' -> {
                    val end = minOf(scanQuoted(code, j, c), nl)
                    out += SyntaxSpan(j, end, SyntaxTokenKind.String)
                    j = end
                }
                c.isDigit() -> {
                    val end = minOf(scanNumber(code, j), nl)
                    out += SyntaxSpan(j, end, SyntaxTokenKind.Number)
                    j = end
                }
                c.isLetter() -> {
                    val end = minOf(scanIdent(code, j), nl)
                    val w = code.substring(j, end).lowercase()
                    if (w == "true" || w == "false" || w == "null" || w == "none") {
                        out += SyntaxSpan(j, end, SyntaxTokenKind.Keyword)
                    }
                    j = end
                }
                else -> j++
            }
        }
        pos = nl + 1
    }
    return out
}

private fun indexInLine(code: String, c: Char, from: Int, lineEnd: Int): Int {
    for (i in from until lineEnd) if (code[i] == c) return i
    return -1
}

private fun tokenizeCLike(code: String, lang: CodeLang): List<SyntaxSpan> {
    val out = ArrayList<SyntaxSpan>()
    val n = code.length
    val hashComment = lang == CodeLang.Python || lang == CodeLang.Shell
    val slashComment = lang != CodeLang.Python && lang != CodeLang.Shell && lang != CodeLang.Sql
    val dashComment = lang == CodeLang.Sql
    val keywords = keywordsFor(lang)
    val caseInsensitive = lang == CodeLang.Sql
    var i = 0
    while (i < n) {
        val c = code[i]
        when {
            slashComment && c == '/' && i + 1 < n && code[i + 1] == '/' -> {
                val end = code.indexOf('\n', i + 2).let { if (it < 0) n else it }
                out += SyntaxSpan(i, end, SyntaxTokenKind.Comment)
                i = end
            }
            (slashComment || lang == CodeLang.Sql) &&
                c == '/' &&
                i + 1 < n &&
                code[i + 1] == '*' -> {
                val end = code.indexOf("*/", i + 2).let { if (it < 0) n else it + 2 }
                out += SyntaxSpan(i, end, SyntaxTokenKind.Comment)
                i = end
            }
            dashComment && c == '-' && i + 1 < n && code[i + 1] == '-' -> {
                val end = code.indexOf('\n', i + 2).let { if (it < 0) n else it }
                out += SyntaxSpan(i, end, SyntaxTokenKind.Comment)
                i = end
            }
            hashComment && c == '#' -> {
                val end = code.indexOf('\n', i + 1).let { if (it < 0) n else it }
                out += SyntaxSpan(i, end, SyntaxTokenKind.Comment)
                i = end
            }
            lang == CodeLang.CFamily && c == '#' && (i == 0 || code[i - 1] == '\n') -> {
                val end = scanIdent(code, i + 1)
                out += SyntaxSpan(i, end, SyntaxTokenKind.Annotation)
                i = end
            }
            (lang == CodeLang.Kotlin ||
                lang == CodeLang.Java ||
                lang == CodeLang.Python ||
                lang == CodeLang.JsTs ||
                lang == CodeLang.Css) &&
                c == '@' &&
                i + 1 < n &&
                (code[i + 1].isLetter() || code[i + 1] == '_') -> {
                val end = scanIdent(code, i + 1)
                out += SyntaxSpan(i, end, SyntaxTokenKind.Annotation)
                i = end
            }
            (c == '"' || c == '\'' || c == '`') &&
                !(lang == CodeLang.Rust && c == '\'' && (i + 2 >= n || code[i + 2] != '\'')) -> {
                val end =
                    if (
                        (c == '"' || c == '\'') && i + 2 < n && code[i + 1] == c && code[i + 2] == c
                    ) {
                        val triple = "$c$c$c"
                        code.indexOf(triple, i + 3).let { if (it < 0) n else it + 3 }
                    } else if (c == '`') {
                        code.indexOf('`', i + 1).let { if (it < 0) n else it + 1 }
                    } else {
                        scanQuoted(code, i, c)
                    }
                out += SyntaxSpan(i, end, SyntaxTokenKind.String)
                i = end
            }
            c.isDigit() -> {
                val end = scanNumber(code, i)
                out += SyntaxSpan(i, end, SyntaxTokenKind.Number)
                i = end
            }
            c.isLetter() || c == '_' -> {
                val end = scanIdent(code, i)
                val rawWord = code.substring(i, end)
                val lookup = if (caseInsensitive) rawWord.uppercase() else rawWord
                val kind =
                    when {
                        lookup in keywords -> SyntaxTokenKind.Keyword
                        rawWord[0].isUpperCase() && rawWord.any { it.isLowerCase() } ->
                            SyntaxTokenKind.Type
                        end < n && code[end] == '(' -> SyntaxTokenKind.Function
                        else -> null
                    }
                if (kind != null) out += SyntaxSpan(i, end, kind)
                i = end
            }
            else -> i++
        }
    }
    return out
}

private fun scanQuoted(code: String, start: Int, quote: Char): Int {
    var i = start + 1
    while (i < code.length) {
        val c = code[i]
        if (c == '\\' && i + 1 < code.length) {
            i += 2
            continue
        }
        if (c == quote) return i + 1
        if (c == '\n') return i
        i++
    }
    return code.length
}

private fun scanNumber(code: String, start: Int): Int {
    var i = start
    if (code[i] == '-') i++
    if (i + 1 < code.length && code[i] == '0' && (code[i + 1] == 'x' || code[i + 1] == 'X')) {
        i += 2
        while (
            i < code.length &&
                (code[i].isDigit() || code[i] in 'a'..'f' || code[i] in 'A'..'F' || code[i] == '_')
        ) {
            i++
        }
        return i
    }
    while (
        i < code.length &&
            (code[i].isDigit() ||
                code[i] == '.' ||
                code[i] == '_' ||
                code[i] == 'e' ||
                code[i] == 'E')
    ) {
        i++
    }
    while (i < code.length && code[i] in "fFlLuU") i++
    return i
}

private fun scanIdent(code: String, start: Int): Int {
    var i = start
    while (i < code.length && (code[i].isLetterOrDigit() || code[i] == '_')) i++
    return i
}

private fun keywordsFor(lang: CodeLang): Set<String> =
    when (lang) {
        CodeLang.Go -> GO_KEYWORDS
        CodeLang.Kotlin -> KOTLIN_KEYWORDS
        CodeLang.Java -> JAVA_KEYWORDS
        CodeLang.Python -> PYTHON_KEYWORDS
        CodeLang.JsTs -> JSTS_KEYWORDS
        CodeLang.Rust -> RUST_KEYWORDS
        CodeLang.CFamily -> C_KEYWORDS
        CodeLang.Shell -> SHELL_KEYWORDS
        CodeLang.Sql -> SQL_KEYWORDS
        CodeLang.Css -> CSS_KEYWORDS
        else -> emptySet()
    }

private val GO_KEYWORDS =
    setOf(
        "break",
        "case",
        "chan",
        "const",
        "continue",
        "default",
        "defer",
        "else",
        "fallthrough",
        "for",
        "func",
        "go",
        "goto",
        "if",
        "import",
        "interface",
        "map",
        "package",
        "range",
        "return",
        "select",
        "struct",
        "switch",
        "type",
        "var",
        "true",
        "false",
        "nil",
        "iota",
        "any",
        "bool",
        "byte",
        "error",
        "int",
        "int32",
        "int64",
        "rune",
        "string",
        "uint",
        "uint64",
    )

private val KOTLIN_KEYWORDS =
    setOf(
        "as",
        "break",
        "by",
        "catch",
        "class",
        "companion",
        "const",
        "continue",
        "data",
        "do",
        "else",
        "enum",
        "false",
        "finally",
        "for",
        "fun",
        "if",
        "import",
        "in",
        "init",
        "inline",
        "interface",
        "internal",
        "is",
        "lateinit",
        "null",
        "object",
        "open",
        "operator",
        "out",
        "override",
        "package",
        "private",
        "protected",
        "public",
        "reified",
        "return",
        "sealed",
        "super",
        "suspend",
        "this",
        "throw",
        "true",
        "try",
        "typealias",
        "val",
        "value",
        "var",
        "vararg",
        "when",
        "where",
        "while",
    )

private val JAVA_KEYWORDS =
    setOf(
        "abstract",
        "boolean",
        "break",
        "byte",
        "case",
        "catch",
        "char",
        "class",
        "continue",
        "default",
        "do",
        "double",
        "else",
        "enum",
        "extends",
        "false",
        "final",
        "finally",
        "float",
        "for",
        "if",
        "implements",
        "import",
        "instanceof",
        "int",
        "interface",
        "long",
        "new",
        "null",
        "package",
        "private",
        "protected",
        "public",
        "record",
        "return",
        "sealed",
        "short",
        "static",
        "super",
        "switch",
        "synchronized",
        "this",
        "throw",
        "throws",
        "true",
        "try",
        "var",
        "void",
        "while",
    )

private val PYTHON_KEYWORDS =
    setOf(
        "and",
        "as",
        "assert",
        "async",
        "await",
        "break",
        "class",
        "continue",
        "def",
        "del",
        "elif",
        "else",
        "except",
        "False",
        "finally",
        "for",
        "from",
        "global",
        "if",
        "import",
        "in",
        "is",
        "lambda",
        "match",
        "None",
        "nonlocal",
        "not",
        "or",
        "pass",
        "raise",
        "return",
        "True",
        "try",
        "while",
        "with",
        "yield",
    )

private val JSTS_KEYWORDS =
    setOf(
        "as",
        "async",
        "await",
        "break",
        "case",
        "catch",
        "class",
        "const",
        "continue",
        "default",
        "delete",
        "do",
        "else",
        "enum",
        "export",
        "extends",
        "false",
        "finally",
        "for",
        "from",
        "function",
        "if",
        "implements",
        "import",
        "in",
        "instanceof",
        "interface",
        "let",
        "new",
        "null",
        "of",
        "private",
        "protected",
        "public",
        "readonly",
        "return",
        "static",
        "super",
        "switch",
        "this",
        "throw",
        "true",
        "try",
        "type",
        "typeof",
        "undefined",
        "var",
        "void",
        "while",
        "yield",
    )

private val RUST_KEYWORDS =
    setOf(
        "as",
        "async",
        "await",
        "break",
        "const",
        "continue",
        "crate",
        "dyn",
        "else",
        "enum",
        "extern",
        "false",
        "fn",
        "for",
        "if",
        "impl",
        "in",
        "let",
        "loop",
        "match",
        "mod",
        "move",
        "mut",
        "pub",
        "ref",
        "return",
        "self",
        "Self",
        "static",
        "struct",
        "super",
        "trait",
        "true",
        "type",
        "unsafe",
        "use",
        "where",
        "while",
    )

private val C_KEYWORDS =
    setOf(
        "auto",
        "bool",
        "break",
        "case",
        "catch",
        "char",
        "class",
        "const",
        "constexpr",
        "continue",
        "default",
        "delete",
        "do",
        "double",
        "else",
        "enum",
        "extern",
        "false",
        "float",
        "for",
        "func",
        "goto",
        "guard",
        "if",
        "inline",
        "int",
        "let",
        "long",
        "namespace",
        "new",
        "nil",
        "nullptr",
        "private",
        "protected",
        "public",
        "return",
        "short",
        "signed",
        "sizeof",
        "static",
        "struct",
        "switch",
        "template",
        "this",
        "throw",
        "true",
        "try",
        "typedef",
        "typename",
        "unsigned",
        "using",
        "var",
        "virtual",
        "void",
        "volatile",
        "while",
    )

private val SHELL_KEYWORDS =
    setOf(
        "case",
        "do",
        "done",
        "elif",
        "else",
        "esac",
        "export",
        "fi",
        "for",
        "function",
        "if",
        "in",
        "local",
        "readonly",
        "return",
        "set",
        "shift",
        "then",
        "unset",
        "until",
        "while",
    )

private val SQL_KEYWORDS =
    setOf(
        "ADD",
        "ALTER",
        "AND",
        "AS",
        "ASC",
        "BETWEEN",
        "BY",
        "CASE",
        "CREATE",
        "DELETE",
        "DESC",
        "DISTINCT",
        "DROP",
        "ELSE",
        "END",
        "EXISTS",
        "FROM",
        "GROUP",
        "HAVING",
        "IN",
        "INDEX",
        "INNER",
        "INSERT",
        "INTO",
        "IS",
        "JOIN",
        "LEFT",
        "LIKE",
        "LIMIT",
        "NOT",
        "NULL",
        "OFFSET",
        "ON",
        "OR",
        "ORDER",
        "OUTER",
        "PRIMARY",
        "RIGHT",
        "SELECT",
        "SET",
        "TABLE",
        "THEN",
        "UNION",
        "UPDATE",
        "VALUES",
        "WHEN",
        "WHERE",
    )

private val CSS_KEYWORDS =
    setOf(
        "auto",
        "block",
        "flex",
        "grid",
        "important",
        "inherit",
        "initial",
        "inline",
        "none",
        "relative",
        "absolute",
        "fixed",
        "sticky",
        "solid",
        "transparent",
        "unset",
    )
