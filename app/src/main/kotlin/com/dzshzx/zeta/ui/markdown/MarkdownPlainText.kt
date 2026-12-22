package com.dzshzx.zeta.ui.markdown

private val FenceOpenPattern = Regex("""^\s*(?:(`{3,})[^`]*|(~{3,}).*)$""")
private val AtxHeadingPattern = Regex("""^\s{0,3}#{1,6}\s+(.*?)(?:\s+#+\s*)?$""")
private val BlockquotePrefixPattern = Regex("""^\s*(?:>\s?)+""")
private val HorizontalRulePattern = Regex("""^\s*([-*_])(?:\s*\1){2,}\s*$""")
private val TableSeparatorPattern = Regex("""^\s*\|?(?:\s*:?-{3,}:?\s*\|)+\s*:?-{3,}:?\s*\|?\s*$""")
private val TaskListPattern = Regex("""^(\s*)[-*+]\s+\[([ xX])\]\s+""")
private val BulletListPattern = Regex("""^(\s*)[-*+]\s+""")
private val InlineCodePattern = Regex("""(`+)([^`]+?)\1""")
private val ImagePattern = Regex("""!\[([^\]]*)\]\([^)]*\)""")
private val LinkPattern = Regex("""\[([^\]]+)\]\([^)]*\)""")
private val RefLinkPattern = Regex("""\[([^\]]+)\]\[[^\]]*\]""")
private val AutolinkPattern = Regex("""<(https?://[^>]+)>""")
private val BoldItalicPattern = Regex("""(\*\*\*|___)(?=\S)(.+?)(?<=\S)\1""")
private val BoldPattern = Regex("""(\*\*|__)(?=\S)(.+?)(?<=\S)\1""")
private val StrikePattern = Regex("""~~(?=\S)(.+?)(?<=\S)~~""")
private val ItalicStarPattern = Regex("""(?<!\*)\*(?!\s)(.+?)(?<!\s)\*(?!\*)""")
private val ItalicUnderscorePattern = Regex("""(?<![\w_])_(?!\s)(.+?)(?<!\s)_(?![\w_])""")
private val BrTagPattern = Regex("""<br\s*/?>""", RegexOption.IGNORE_CASE)
private val InlineHtmlTagPattern = Regex("""</?[a-zA-Z][a-zA-Z0-9-]*(?:\s+[^<>]*)?/?>""")
private val EscapedPunctPattern = Regex("""\\([\\`*_{}\[\]()#+\-.!|>~])""")
private val MultiBlankLinePattern = Regex("""\n{3,}""")

/**
 * 将 GFM Markdown 转为适合粘贴阅读的纯文本：
 * - 去除围栏代码标记（保留内部代码原样，不破坏 `*`/`#` 等代码字符）与块级 `$$` 边界；
 * - 去除标题 `#`、引用 `>`、分隔线、粗斜体/删除线/行内代码标记，将链接 `[label](url)` 还原为 `label`；
 * - 将 GFM 表格数据行展开为制表符分隔文本并省略对齐分隔行，保留自然段落空行。
 */
fun markdownToPlainText(markdown: String): String {
    if (markdown.isEmpty()) return ""
    val normalized = markdown.replace("\r\n", "\n").replace('\r', '\n')
    val lines = normalized.split('\n')
    val out = ArrayList<String>(lines.size)
    var fenceChar: Char? = null
    var fenceLen = 0
    var inBlockMath = false

    for (rawLine in lines) {
        if (fenceChar != null) {
            val trimmed = rawLine.trimStart()
            if (
                trimmed.length >= fenceLen &&
                    trimmed.takeWhile { it == fenceChar }.length >= fenceLen &&
                    trimmed.dropWhile { it == fenceChar }.isBlank()
            ) {
                fenceChar = null
                fenceLen = 0
            } else {
                out += rawLine
            }
            continue
        }
        val fenceMatch = FenceOpenPattern.matchEntire(rawLine)
        if (fenceMatch != null) {
            val marker = fenceMatch.groupValues[1].ifEmpty { fenceMatch.groupValues[2] }
            fenceChar = marker[0]
            fenceLen = marker.length
            continue
        }
        if (rawLine.trim() == "$$") {
            inBlockMath = !inBlockMath
            continue
        }
        if (inBlockMath) {
            out += rawLine
            continue
        }
        if (HorizontalRulePattern.matches(rawLine)) {
            continue
        }
        if (TableSeparatorPattern.matches(rawLine)) {
            continue
        }
        val strippedQuote = BlockquotePrefixPattern.replace(rawLine, "")
        val heading = AtxHeadingPattern.matchEntire(strippedQuote)
        if (heading != null) {
            out += stripInlineMarkdown(heading.groupValues[1])
            continue
        }
        if (isTableRow(strippedQuote)) {
            val cells =
                strippedQuote.trim().removePrefix("|").removeSuffix("|").split('|').map {
                    stripInlineMarkdown(it.trim())
                }
            out += cells.joinToString("\t")
            continue
        }
        val taskMatch = TaskListPattern.find(strippedQuote)
        if (taskMatch != null) {
            val indent = taskMatch.groupValues[1]
            val mark =
                if (taskMatch.groupValues[2].equals("x", ignoreCase = true)) "[x] " else "[ ] "
            val rest = strippedQuote.substring(taskMatch.range.last + 1)
            out += indent + mark + stripInlineMarkdown(rest)
            continue
        }
        val bulletMatch = BulletListPattern.find(strippedQuote)
        if (bulletMatch != null) {
            val indent = bulletMatch.groupValues[1]
            val rest = strippedQuote.substring(bulletMatch.range.last + 1)
            out += indent + stripInlineMarkdown(rest)
            continue
        }
        out += stripInlineMarkdown(strippedQuote)
    }

    return MultiBlankLinePattern.replace(out.joinToString("\n"), "\n\n").trim()
}

private fun isTableRow(line: String): Boolean {
    val trimmed = line.trim()
    return trimmed.startsWith("|") && trimmed.endsWith("|") && trimmed.count { it == '|' } >= 2
}

private fun stripInlineMarkdown(line: String): String {
    if (line.isEmpty()) return ""
    // 先把行内代码抽离占位，避免代码内部的 * / _ / [] 被误删；哨兵前缀避开原文内容且单次还原避免二次替换
    val codeSegments = ArrayList<String>()
    var sentinel = "\u0000CODE"
    while (sentinel in line) sentinel += "_"
    var text =
        InlineCodePattern.replace(line) { m ->
            val idx = codeSegments.size
            codeSegments += m.groupValues[2]
            "$sentinel${idx}\u0000"
        }
    text = BrTagPattern.replace(text, "\n")
    text = ImagePattern.replace(text) { it.groupValues[1] }
    text = LinkPattern.replace(text) { it.groupValues[1] }
    text = RefLinkPattern.replace(text) { it.groupValues[1] }
    text = AutolinkPattern.replace(text) { it.groupValues[1] }
    text = BoldItalicPattern.replace(text) { it.groupValues[2] }
    text = BoldPattern.replace(text) { it.groupValues[2] }
    text = StrikePattern.replace(text) { it.groupValues[1] }
    text = ItalicStarPattern.replace(text) { it.groupValues[1] }
    text = ItalicUnderscorePattern.replace(text) { it.groupValues[1] }
    text = InlineHtmlTagPattern.replace(text, "")
    text = EscapedPunctPattern.replace(text) { it.groupValues[1] }
    if (codeSegments.isNotEmpty()) {
        val restorePattern = Regex("${Regex.escape(sentinel)}(\\d+)\u0000")
        text = restorePattern.replace(text) { m -> codeSegments[m.groupValues[1].toInt()] }
    }
    return text
}
