package com.dzshzx.zeta.i18n

import java.io.File
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

class ChineseLiteralsTest {
    @Test
    fun chineseLiteralsAreLoggedSentToClaudeOrListed() {
        val allowed = allowList()
        val literals = sources().flatMap { (path, file) -> chineseLiterals(path, file.readText()) }
        assertTrue("没有扫到任何含中文的字面量，扫描的目录不对？", literals.isNotEmpty())
        val unlisted = literals.filter { literal ->
            !literal.exempt && allowed.none { it.covers(literal) }
        }
        val unused = allowed.filter { entry -> literals.none { !it.exempt && entry.covers(it) } }
        val problems = buildList {
            if (unlisted.isNotEmpty()) {
                add(
                    "这些含中文的字面量要进文字表（app/src/main/locales），或在 $ALLOWED 里登记理由：\n" +
                        unlisted.joinToString("\n") { "  ${it.path}:${it.line}  \"${it.text}\"" },
                )
            }
            if (unused.isNotEmpty()) {
                add(
                    "$ALLOWED 里这些条目对不上任何字面量，删掉它们：\n" +
                        unused.joinToString("\n") { "  ${it.path} | ${it.fragment}" },
                )
            }
        }
        if (problems.isNotEmpty()) fail(problems.joinToString("\n\n"))
    }

    @Test
    fun scannerSeesStringsNotComments() {
        val source =
            """
            // 注释里的"中文"
            /* 块注释 /* 嵌套的"中文" */ 还在注释里 */
            val a = "界面上的字"
            val b = '中'
            val c = "带模板 ${'$'}{if (x) "嵌着的" else "x"} 后半"
            val d = ${"\"\"\""}原始字符串
              第二行${"\"\"\""}
            fun f() { DiagLog.info(DiagTopic.App, "日志" + g("也算日志")) }
            fun h() = UiLanguage.forClaude { Strings.foo() + "给 Claude 的" }
            val e = "转义的 \" 引号里的字"
            """
                .trimIndent()
        val found = chineseLiterals("x.kt", source).map { it.text to it.exempt }
        assertTrue(
            found.toString(),
            found ==
                listOf(
                    "界面上的字" to false,
                    "嵌着的" to false,
                    "带模板 \${…} 后半" to false,
                    "原始字符串\n  第二行" to false,
                    "日志" to true,
                    "也算日志" to true,
                    "给 Claude 的" to true,
                    "转义的 \\\" 引号里的字" to false,
                ),
        )
    }

    private data class Entry(val path: String, val fragment: String) {
        fun covers(literal: Literal): Boolean =
            literal.path == path && (fragment == "*" || fragment in literal.text)
    }

    private data class Literal(
        val path: String,
        val line: Int,
        val text: String,
        val exempt: Boolean,
    )

    private fun allowList(): List<Entry> =
        File(ROOT, ALLOWED).readLines().mapIndexedNotNull { i, raw ->
            val line = raw.trim()
            if (line.isEmpty() || line.startsWith("#")) return@mapIndexedNotNull null
            val first = line.indexOf(" | ")
            val last = line.lastIndexOf(" | ")
            if (first < 0 || last <= first)
                fail("$ALLOWED 第 ${i + 1} 行要写成「路径 | 字面量里的一段 | 理由」：$line")
            val reason = line.substring(last + 3).trim()
            if (reason.isEmpty()) fail("$ALLOWED 第 ${i + 1} 行没写理由：$line")
            Entry(line.substring(0, first).trim(), line.substring(first + 3, last).trim())
        }

    private fun sources(): List<Pair<String, File>> =
        SCANNED.flatMap { dir ->
                File(ROOT, dir)
                    .walk()
                    .filter { it.isFile && it.extension == "kt" && !it.name.endsWith(".gen.kt") }
                    .map { it.relativeTo(ROOT).invariantSeparatorsPath to it }
                    .toList()
            }
            .sortedBy { it.first }
            .also { assertTrue("$SCANNED 下没有 Kotlin 文件", it.isNotEmpty()) }

    private companion object {
        val ROOT = File("..").canonicalFile
        val SCANNED = listOf("app/src/main")
        const val ALLOWED = "app/src/test/resources/i18n/chinese-literals-allowed.txt"

        val EXEMPT_CALLS =
            Regex(
                """^(DiagLog\.(log|info|warn|error)|Log\.[vdiwe]|log\.info|UiLanguage\.forClaude)$""",
            )

        fun isChinese(c: Char): Boolean =
            Character.UnicodeScript.of(c.code) == Character.UnicodeScript.HAN ||
                c in '　'..'〿' ||
                c in '＀'..'￯'

        fun chineseLiterals(path: String, text: String): List<Literal> =
            KotlinStrings(text)
                .scan()
                .filter { it.text.any(::isChinese) }
                .map {
                    Literal(path, it.line, it.text, it.exempt)
                }
    }

    private class KotlinStrings(private val s: String) {
        class Found(val line: Int, val text: String, val exempt: Boolean)

        private var i = 0
        private val found = ArrayList<Found>()

        private val frames = ArrayList<String>()

        fun scan(): List<Found> {
            code(stopAtBrace = false)
            return found.sortedBy { it.line }
        }

        private fun line(at: Int) = s.substring(0, at).count { it == '\n' } + 1

        private fun exempt() = frames.any { EXEMPT_CALLS.matches(it) }

        private fun code(stopAtBrace: Boolean) {
            val depth = frames.size
            while (i < s.length) {
                val c = s[i]
                when {
                    s.startsWith("//", i) ->
                        i = s.indexOf('\n', i).let { if (it < 0) s.length else it }
                    s.startsWith("/*", i) -> blockComment()
                    s.startsWith("\"\"\"", i) -> string(raw = true)
                    c == '"' -> string(raw = false)
                    c == '\'' -> charLiteral()
                    c == '(' || c == '{' -> frames += callee(i++)
                    c == ')' || c == '}' -> if (close(c, stopAtBrace, depth)) return
                    else -> i++
                }
            }
        }

        private fun close(c: Char, stopAtBrace: Boolean, depth: Int): Boolean {
            i++
            if (stopAtBrace && c == '}' && frames.size == depth) return true
            if (frames.size > depth) frames.removeAt(frames.size - 1)
            return false
        }

        private fun callee(at: Int): String {
            var j = at - 1
            while (j >= 0 && s[j].isWhitespace()) j--
            val end = j + 1
            while (j >= 0 && (s[j].isLetterOrDigit() || s[j] == '_' || s[j] == '.')) j--
            return s.substring(j + 1, end)
        }

        private fun blockComment() {
            var nesting = 0
            while (i < s.length) {
                when {
                    s.startsWith("/*", i) -> {
                        nesting++
                        i += 2
                    }
                    s.startsWith("*/", i) -> {
                        nesting--
                        i += 2
                        if (nesting == 0) return
                    }
                    else -> i++
                }
            }
        }

        private fun charLiteral() {
            i++
            while (i < s.length && s[i] != '\'') i += if (s[i] == '\\') 2 else 1
            i++
        }

        private fun string(raw: Boolean) {
            val start = i
            val exempt = exempt()
            i += if (raw) 3 else 1
            val text = StringBuilder()
            while (i < s.length) {
                when {
                    raw && s.startsWith("\"\"\"", i) -> {
                        while (s.startsWith("\"\"\"\"", i)) {
                            text.append('"')
                            i++
                        }
                        i += 3
                        break
                    }
                    !raw && s[i] == '"' -> {
                        i++
                        break
                    }
                    !raw && s[i] == '\\' -> {
                        text.append(s, i, minOf(i + 2, s.length))
                        i += 2
                    }
                    s.startsWith("\${", i) -> {
                        text.append("\${…}")
                        i += 2
                        code(stopAtBrace = true)
                    }
                    else -> text.append(s[i++])
                }
            }
            found += Found(line(start), text.toString(), exempt)
        }
    }
}
