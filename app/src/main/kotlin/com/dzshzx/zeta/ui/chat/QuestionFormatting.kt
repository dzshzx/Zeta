package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.buildAnnotatedString
import com.dzshzx.zeta.ui.components.withInlineCode

/** 匹配行内反引号、代码路径/文件名（client/sshlink、direct.go）、编号（#13）及驼峰/下划线标识符（排除 iOS 等系统名）。 */
private val InlineCodeToken =
    Regex(
        """`([^`]+)`|(?<![A-Za-z0-9_/#.])(?:#\d+|[A-Za-z][A-Za-z0-9_-]*/[A-Za-z0-9_./-]+|[A-Za-z][A-Za-z0-9_-]*\.(?:go|kt|swift|ts|tsx|js|json|md|sh|yaml|yml|toml)|[A-Za-z]+_[A-Za-z0-9_]+|[A-Z][a-z]+[A-Z][A-Za-z0-9]*|[a-z]{2,}[A-Z][a-z][A-Za-z0-9]*)(?![A-Za-z0-9_])""",
    )

/** 将题干或选项说明里的技术标识符标成与聊天正文一致的行内代码底块。 */
internal fun annotateQuestionText(text: String): AnnotatedString = buildAnnotatedString {
    var cursor = 0
    for (m in InlineCodeToken.findAll(text)) {
        if (m.range.first > cursor) {
            append(text.substring(cursor, m.range.first))
        }
        val code = m.groupValues[1].ifEmpty { m.value }
        withInlineCode { append(code) }
        cursor = m.range.last + 1
    }
    if (cursor < text.length) {
        append(text.substring(cursor))
    }
}
