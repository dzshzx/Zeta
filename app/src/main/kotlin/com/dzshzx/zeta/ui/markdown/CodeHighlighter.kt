package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.remember
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import com.dzshzx.zeta.ui.components.syntaxAnnotation
import com.dzshzx.zeta.ui.components.syntaxComment
import com.dzshzx.zeta.ui.components.syntaxFunction
import com.dzshzx.zeta.ui.components.syntaxKeyword
import com.dzshzx.zeta.ui.components.syntaxNumber
import com.dzshzx.zeta.ui.components.syntaxString
import com.dzshzx.zeta.ui.components.syntaxType
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Immutable
internal data class SyntaxPalette(
    val keyword: Color,
    val string: Color,
    val comment: Color,
    val number: Color,
    val type: Color,
    val function: Color,
    val annotation: Color,
)

@Composable
internal fun rememberSyntaxPalette(): SyntaxPalette {
    val colors = MiuixTheme.colorScheme
    val kw = colors.syntaxKeyword
    val str = colors.syntaxString
    val cmt = colors.syntaxComment
    val num = colors.syntaxNumber
    val typ = colors.syntaxType
    val fn = colors.syntaxFunction
    val ann = colors.syntaxAnnotation
    return remember(kw, str, cmt, num, typ, fn, ann) {
        SyntaxPalette(
            keyword = kw,
            string = str,
            comment = cmt,
            number = num,
            type = typ,
            function = fn,
            annotation = ann,
        )
    }
}

private enum class CodeLang {
    Go,
    Kotlin,
    Java,
    Python,
    JsTs,
    Rust,
    CFamily,
    Shell,
    Json,
    Yaml,
    Toml,
    Sql,
    Markup,
    Css,
    Diff,
    Markdown,
}

internal fun inferCodeLanguage(hint: String?): String? {
    val raw = hint?.trim()?.lowercase().orEmpty()
    if (raw.isEmpty()) return null
    val base = raw.substringAfterLast('/').substringAfterLast('\\')
    val key = if ('.' in base) base.substringAfterLast('.') else base
    return when (key) {
        "go",
        "golang" -> "go"
        "kt",
        "kts",
        "kotlin" -> "kotlin"
        "java" -> "java"
        "py",
        "python",
        "pyw" -> "python"
        "js",
        "mjs",
        "cjs",
        "jsx",
        "javascript",
        "ts",
        "tsx",
        "typescript" -> "ts"
        "rs",
        "rust" -> "rust"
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
        "zig" -> "c"
        "sh",
        "bash",
        "zsh",
        "fish",
        "shell",
        "makefile",
        "dockerfile",
        "containerfile" -> "shell"
        "json",
        "jsonc",
        "jsonl" -> "json"
        "yaml",
        "yml" -> "yaml"
        "toml",
        "ini",
        "conf",
        "cfg",
        "env",
        "properties" -> "toml"
        "sql" -> "sql"
        "html",
        "htm",
        "xml",
        "svg",
        "plist" -> "html"
        "css",
        "scss",
        "sass",
        "less" -> "css"
        "diff",
        "patch" -> "diff"
        "md",
        "markdown" -> "markdown"
        else -> null
    }
}

private fun resolveLang(hint: String?): CodeLang? =
    when (inferCodeLanguage(hint)) {
        "go" -> CodeLang.Go
        "kotlin" -> CodeLang.Kotlin
        "java" -> CodeLang.Java
        "python" -> CodeLang.Python
        "ts" -> CodeLang.JsTs
        "rust" -> CodeLang.Rust
        "c" -> CodeLang.CFamily
        "shell" -> CodeLang.Shell
        "json" -> CodeLang.Json
        "yaml" -> CodeLang.Yaml
        "toml" -> CodeLang.Toml
        "sql" -> CodeLang.Sql
        "html" -> CodeLang.Markup
        "css" -> CodeLang.Css
        "diff" -> CodeLang.Diff
        "markdown" -> CodeLang.Markdown
        else -> null
    }

private const val MAX_HIGHLIGHT_CHARS = 200_000

internal fun highlightCode(
    code: String,
    languageHint: String?,
    palette: SyntaxPalette,
): AnnotatedString {
    if (code.isEmpty() || code.length > MAX_HIGHLIGHT_CHARS) return AnnotatedString(code)
    val lang = resolveLang(languageHint) ?: return AnnotatedString(code)
    return highlightWithLang(code, lang, palette)
}

internal fun highlightCodeLines(
    lines: List<String>,
    languageHint: String?,
    palette: SyntaxPalette,
): List<AnnotatedString> {
    if (lines.isEmpty()) return emptyList()
    val lang = resolveLang(languageHint) ?: return lines.map(::AnnotatedString)
    var totalChars = 0
    for (line in lines) {
        totalChars += line.length + 1
        if (totalChars > MAX_HIGHLIGHT_CHARS) return lines.map(::AnnotatedString)
    }
    val joined = lines.joinToString("\n")
    val spans = tokenize(joined, lang, palette)
    if (spans.isEmpty()) return lines.map(::AnnotatedString)
    val result = ArrayList<AnnotatedString>(lines.size)
    var lineStart = 0
    var spanIdx = 0
    for (line in lines) {
        val lineEnd = lineStart + line.length
        while (spanIdx < spans.size && spans[spanIdx].end <= lineStart) spanIdx++
        var k = spanIdx
        var hasSpan = false
        while (k < spans.size && spans[k].start < lineEnd) {
            hasSpan = true
            k++
        }
        if (!hasSpan) {
            result += AnnotatedString(line)
        } else {
            result += buildAnnotatedString {
                append(line)
                var j = spanIdx
                while (j < spans.size && spans[j].start < lineEnd) {
                    val s = maxOf(spans[j].start, lineStart) - lineStart
                    val e = minOf(spans[j].end, lineEnd) - lineStart
                    if (e > s) addStyle(SpanStyle(color = spans[j].color), s, e)
                    j++
                }
            }
        }
        lineStart = lineEnd + 1
    }
    return result
}

private fun highlightWithLang(
    code: String,
    lang: CodeLang,
    palette: SyntaxPalette,
): AnnotatedString {
    val spans = tokenize(code, lang, palette)
    if (spans.isEmpty()) return AnnotatedString(code)
    return buildAnnotatedString {
        append(code)
        for (span in spans) addStyle(SpanStyle(color = span.color), span.start, span.end)
    }
}

private data class ColorSpan(val start: Int, val end: Int, val color: Color)

private fun tokenize(code: String, lang: CodeLang, p: SyntaxPalette): List<ColorSpan> =
    when (lang) {
        CodeLang.Diff -> tokenizeDiff(code, p)
        CodeLang.Markup -> tokenizeMarkup(code, p)
        CodeLang.Json -> tokenizeJson(code, p)
        CodeLang.Yaml,
        CodeLang.Toml -> tokenizeKeyValue(code, lang, p)
        CodeLang.Markdown -> tokenizeMarkdownSource(code, p)
        else -> tokenizeCLike(code, lang, p)
    }

private fun tokenizeDiff(code: String, p: SyntaxPalette): List<ColorSpan> {
    val out = ArrayList<ColorSpan>()
    var pos = 0
    while (pos < code.length) {
        val nl = code.indexOf('\n', pos).let { if (it < 0) code.length else it }
        if (nl > pos) {
            val color =
                when {
                    code.startsWith("@@", pos) -> p.type
                    code.startsWith("+++", pos) || code.startsWith("---", pos) -> p.comment
                    code[pos] == '+' -> p.string
                    code[pos] == '-' -> p.keyword
                    else -> null
                }
            if (color != null) out += ColorSpan(pos, nl, color)
        }
        pos = nl + 1
    }
    return out
}

private fun tokenizeMarkdownSource(code: String, p: SyntaxPalette): List<ColorSpan> {
    val out = ArrayList<ColorSpan>()
    var pos = 0
    while (pos < code.length) {
        val nl = code.indexOf('\n', pos).let { if (it < 0) code.length else it }
        val line = code.substring(pos, nl)
        val trimmed = line.trimStart()
        when {
            trimmed.startsWith("#") -> out += ColorSpan(pos, nl, p.keyword)
            trimmed.startsWith("```") || trimmed.startsWith("~~~") ->
                out += ColorSpan(pos, nl, p.comment)
            else -> {
                var i = pos
                while (i < nl) {
                    if (code[i] == '`') {
                        val end = code.indexOf('`', i + 1)
                        if (end in (i + 1) until nl) {
                            out += ColorSpan(i, end + 1, p.string)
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

private fun tokenizeMarkup(code: String, p: SyntaxPalette): List<ColorSpan> {
    val out = ArrayList<ColorSpan>()
    val n = code.length
    var i = 0
    while (i < n) {
        if (code.startsWith("<!--", i)) {
            val end = code.indexOf("-->", i + 4).let { if (it < 0) n else it + 3 }
            out += ColorSpan(i, end, p.comment)
            i = end
            continue
        }
        if (code[i] == '<') {
            var j = i + 1
            if (j < n && (code[j] == '/' || code[j] == '!' || code[j] == '?')) j++
            val nameStart = j
            while (j < n && (code[j].isLetterOrDigit() || code[j] in "-_:")) j++
            if (j > nameStart) {
                out += ColorSpan(i, j, p.keyword)
            }
            while (j < n && code[j] != '>') {
                when {
                    code[j] == '"' || code[j] == '\'' -> {
                        val q = code[j]
                        val s = j++
                        while (j < n && code[j] != q) j++
                        if (j < n) j++
                        out += ColorSpan(s, j, p.string)
                    }
                    code[j].isLetter() || code[j] == '_' -> {
                        val s = j++
                        while (j < n && (code[j].isLetterOrDigit() || code[j] in "-_:")) j++
                        out += ColorSpan(s, j, p.type)
                    }
                    else -> j++
                }
            }
            if (j < n && code[j] == '>') {
                out += ColorSpan(j, j + 1, p.keyword)
                j++
            }
            i = j
            continue
        }
        i++
    }
    return out
}

private fun tokenizeJson(code: String, p: SyntaxPalette): List<ColorSpan> {
    val out = ArrayList<ColorSpan>()
    val n = code.length
    var i = 0
    while (i < n) {
        val c = code[i]
        when {
            c == '/' && i + 1 < n && code[i + 1] == '/' -> {
                val end = code.indexOf('\n', i + 2).let { if (it < 0) n else it }
                out += ColorSpan(i, end, p.comment)
                i = end
            }
            c == '"' -> {
                val end = scanQuoted(code, i, '"')
                var k = end
                while (k < n && (code[k] == ' ' || code[k] == '\t')) k++
                val isKey = k < n && code[k] == ':'
                out += ColorSpan(i, end, if (isKey) p.type else p.string)
                i = end
            }
            c.isDigit() || (c == '-' && i + 1 < n && code[i + 1].isDigit()) -> {
                val end = scanNumber(code, i)
                out += ColorSpan(i, end, p.number)
                i = end
            }
            c.isLetter() -> {
                val end = scanIdent(code, i)
                val word = code.substring(i, end)
                if (word == "true" || word == "false" || word == "null") {
                    out += ColorSpan(i, end, p.keyword)
                }
                i = end
            }
            else -> i++
        }
    }
    return out
}

private fun tokenizeKeyValue(code: String, lang: CodeLang, p: SyntaxPalette): List<ColorSpan> {
    val out = ArrayList<ColorSpan>()
    val n = code.length
    var pos = 0
    while (pos < n) {
        val nl = code.indexOf('\n', pos).let { if (it < 0) n else it }
        var i = pos
        while (i < nl && (code[i] == ' ' || code[i] == '\t')) i++
        if (i < nl && code[i] == '#') {
            out += ColorSpan(i, nl, p.comment)
            pos = nl + 1
            continue
        }
        if (lang == CodeLang.Toml && i < nl && code[i] == '[') {
            val close = code.indexOf(']', i + 1)
            if (close in (i + 1) until nl) {
                val end = if (close + 1 < nl && code[close + 1] == ']') close + 2 else close + 1
                out += ColorSpan(i, end, p.keyword)
                pos = nl + 1
                continue
            }
        }
        if (lang == CodeLang.Yaml && i + 1 < nl && code[i] == '-' && code[i + 1] == ' ') {
            i += 2
        }
        val sepChar = if (lang == CodeLang.Toml) '=' else ':'
        val sep = code.indexOf(sepChar, i).takeIf { it in (i + 1) until nl }
        val scanStart =
            if (sep != null && (lang == CodeLang.Toml || sep + 1 == nl || code[sep + 1] == ' ')) {
                out += ColorSpan(i, sep, p.type)
                sep + 1
            } else {
                i
            }
        var j = scanStart
        while (j < nl) {
            val c = code[j]
            when {
                c == '#' && (j == scanStart || code[j - 1].isWhitespace()) -> {
                    out += ColorSpan(j, nl, p.comment)
                    j = nl
                }
                c == '"' || c == '\'' -> {
                    val end = minOf(scanQuoted(code, j, c), nl)
                    out += ColorSpan(j, end, p.string)
                    j = end
                }
                c.isDigit() -> {
                    val end = minOf(scanNumber(code, j), nl)
                    out += ColorSpan(j, end, p.number)
                    j = end
                }
                c.isLetter() -> {
                    val end = minOf(scanIdent(code, j), nl)
                    val w = code.substring(j, end).lowercase()
                    if (w == "true" || w == "false" || w == "null" || w == "none") {
                        out += ColorSpan(j, end, p.keyword)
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

private fun tokenizeCLike(code: String, lang: CodeLang, p: SyntaxPalette): List<ColorSpan> {
    val out = ArrayList<ColorSpan>()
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
                out += ColorSpan(i, end, p.comment)
                i = end
            }
            (slashComment || lang == CodeLang.Sql) &&
                c == '/' &&
                i + 1 < n &&
                code[i + 1] == '*' -> {
                val end = code.indexOf("*/", i + 2).let { if (it < 0) n else it + 2 }
                out += ColorSpan(i, end, p.comment)
                i = end
            }
            dashComment && c == '-' && i + 1 < n && code[i + 1] == '-' -> {
                val end = code.indexOf('\n', i + 2).let { if (it < 0) n else it }
                out += ColorSpan(i, end, p.comment)
                i = end
            }
            hashComment && c == '#' -> {
                val end = code.indexOf('\n', i + 1).let { if (it < 0) n else it }
                out += ColorSpan(i, end, p.comment)
                i = end
            }
            lang == CodeLang.CFamily && c == '#' && (i == 0 || code[i - 1] == '\n') -> {
                val end = scanIdent(code, i + 1)
                out += ColorSpan(i, end, p.annotation)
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
                out += ColorSpan(i, end, p.annotation)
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
                out += ColorSpan(i, end, p.string)
                i = end
            }
            c.isDigit() -> {
                val end = scanNumber(code, i)
                out += ColorSpan(i, end, p.number)
                i = end
            }
            c.isLetter() || c == '_' -> {
                val end = scanIdent(code, i)
                val rawWord = code.substring(i, end)
                val lookup = if (caseInsensitive) rawWord.uppercase() else rawWord
                val color =
                    when {
                        lookup in keywords -> p.keyword
                        rawWord[0].isUpperCase() && rawWord.any { it.isLowerCase() } -> p.type
                        end < n && code[end] == '(' -> p.function
                        else -> null
                    }
                if (color != null) out += ColorSpan(i, end, color)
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
