package com.dzshzx.zeta.ui

import java.io.File
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 静态守门：核验 `app/src/main/kotlin` 下所有 `LazyListScope` / `LazyGridScope` / `CardListGroupScope` 的
 * `items(...)` / `itemsIndexed(...)` 调用点 100% 显式声明 `contentType =`，防止后续改动引入无类型槽位导致列表回收失效。
 */
class LazyContentTypeCoverageTest {
    private fun sourceRoot(): File {
        val candidates =
            listOf(
                File("src/main/kotlin/com/dzshzx/zeta"),
                File("app/src/main/kotlin/com/dzshzx/zeta"),
            )
        return candidates.firstOrNull { it.isDirectory }
            ?: error("无法定位 app/src/main/kotlin/com/dzshzx/zeta（当前目录：${File(".").absolutePath}）")
    }

    @Test
    fun allLazyItemsCallSitesDeclareExplicitContentType() {
        val root = sourceRoot()
        val uiRoot = File(root, "ui")
        val ktFiles =
            uiRoot
                .walkTopDown()
                .filter { it.isFile && it.extension == "kt" }
                .sortedBy { it.path }
                .toList()
        assertTrue("应扫描到 ui/ 源码文件", ktFiles.isNotEmpty())

        val missing = mutableListOf<String>()
        var totalSites = 0

        for (file in ktFiles) {
            val raw = file.readText()
            val cleaned = stripCommentsAndStrings(raw)
            val relPath = file.relativeTo(root).path
            val lines = raw.lines()

            // 匹配行首或块内的 `items(` / `itemsIndexed(`，排除函数声明（fun ... items(）与属性/接收者调用（obj.items(）
            val callRegex = Regex("""(?<![A-Za-z0-9_.])(items|itemsIndexed)\s*\(""")
            for (match in callRegex.findAll(cleaned)) {
                val start = match.range.first
                val lineStart = cleaned.lastIndexOf('\n', start).let { if (it < 0) 0 else it + 1 }
                val prefix = cleaned.substring(lineStart, start)
                if (Regex("""\bfun\b""").containsMatchIn(prefix)) continue
                if (prefix.trimEnd().endsWith(".")) continue
                val lineNum = cleaned.substring(0, start).count { it == '\n' } + 1
                // 提取配对括号内的参数文本
                val openParen = cleaned.indexOf('(', start)
                val closeParen = findMatchingParen(cleaned, openParen)
                if (closeParen < 0) continue
                val args = cleaned.substring(openParen + 1, closeParen)
                totalSites++
                if (!Regex("""\bcontentType\s*=""").containsMatchIn(args)) {
                    val snippet = lines.getOrNull(lineNum - 1)?.trim().orEmpty()
                    missing += "$relPath:$lineNum: $snippet"
                }
            }
        }

        assertTrue("预期至少覆盖 26 处 Lazy* items/itemsIndexed 调用点，实际扫描到 $totalSites 处", totalSites >= 26)
        assertTrue(
            "发现 ${missing.size} 处缺失显式 `contentType =` 的 Lazy* 调用点：\n" + missing.joinToString("\n"),
            missing.isEmpty(),
        )
    }

    @Test
    fun cardListSegmentForwardsContentTypeOnAllEmittedSlots() {
        val file = File(sourceRoot(), "ui/components/miuix/CardListSegment.kt")
        val src = file.readText()
        assertTrue(
            "CardListGroupScope.item 应提供 contentType 参数",
            src.contains("contentType: Any? = \"card_item\""),
        )
        assertTrue(
            "CardListGroupScope.items 应提供 contentType 参数",
            src.contains("contentType: (index: Int, item: T) -> Any? = { _, _ -> \"card_row\" }"),
        )
        assertTrue(
            "CardListGroupScopeImpl.items 应透传 contentType",
            src.contains("contentType = contentType"),
        )
        assertTrue("cardListGroup 标题应声明 contentType", src.contains("contentType = \"card_title\""))
        assertTrue("cardListGroup 底注应声明 contentType", src.contains("contentType = \"card_footer\""))
    }

    private fun findMatchingParen(src: String, openIndex: Int): Int {
        var depth = 0
        for (i in openIndex until src.length) {
            when (src[i]) {
                '(' -> depth++
                ')' -> {
                    depth--
                    if (depth == 0) return i
                }
            }
        }
        return -1
    }

    private fun stripCommentsAndStrings(src: String): String {
        val out = StringBuilder(src.length)
        var i = 0
        val n = src.length
        while (i < n) {
            when {
                src.startsWith("//", i) -> {
                    while (i < n && src[i] != '\n') {
                        out.append(' ')
                        i++
                    }
                }
                src.startsWith("/*", i) -> {
                    out.append("  ")
                    i += 2
                    var nest = 1
                    while (i < n && nest > 0) {
                        when {
                            src.startsWith("/*", i) -> {
                                nest++
                                out.append("  ")
                                i += 2
                            }
                            src.startsWith("*/", i) -> {
                                nest--
                                out.append("  ")
                                i += 2
                            }
                            src[i] == '\n' -> {
                                out.append('\n')
                                i++
                            }
                            else -> {
                                out.append(' ')
                                i++
                            }
                        }
                    }
                }
                src.startsWith("\"\"\"", i) -> {
                    out.append("   ")
                    i += 3
                    while (i < n && !src.startsWith("\"\"\"", i)) {
                        out.append(if (src[i] == '\n') '\n' else ' ')
                        i++
                    }
                    if (i + 3 <= n) {
                        out.append("   ")
                        i += 3
                    }
                }
                src[i] == '"' -> {
                    out.append(' ')
                    i++
                    while (i < n && src[i] != '"') {
                        if (src[i] == '\\' && i + 1 < n) {
                            out.append("  ")
                            i += 2
                        } else {
                            out.append(if (src[i] == '\n') '\n' else ' ')
                            i++
                        }
                    }
                    if (i < n) {
                        out.append(' ')
                        i++
                    }
                }
                src[i] == '\'' -> {
                    out.append(' ')
                    i++
                    while (i < n && src[i] != '\'') {
                        if (src[i] == '\\' && i + 1 < n) {
                            out.append("  ")
                            i += 2
                        } else {
                            out.append(' ')
                            i++
                        }
                    }
                    if (i < n) {
                        out.append(' ')
                        i++
                    }
                }
                else -> {
                    out.append(src[i])
                    i++
                }
            }
        }
        return out.toString()
    }
}
