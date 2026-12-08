package com.dzshzx.zeta.ui.chat

/**
 * 输入框里光标前正在打的斜杠命令或 Codex 技能触发词（同 hub/chat 的 Slash）。
 *
 * 光标前那个词以触发符（/，Codex 下兼认 $）开头、在开头或空白后面就提示，句中空一格再打也算；紧挨着别的字
 * （「hello/co」「你好，/co」）或光标前已经打了空白时不提示。[prefix] 是触发符到光标的命令名前缀（小写），[start]、[end]
 * 是选了命令要换掉的那一段：从触发符到光标后面连着的命令名字符（[isNameChar]）为止。紧跟在后面的别的字（中文句子里没有空格）不算进去，留在原处。
 */
data class SlashToken(
    val prefix: String,
    val start: Int,
    val end: Int,
    val trigger: Char = '/',
) {
    /**
     * 选了命令 [name] 以后输入框里的字和光标：那一段换成「/name」或「$name」，后面接着空白时用它、不然补一个空格，光标放在空格后面接着打参数。 触发符后面的字正好以
     * [name] 开头时整个名字一起换掉：名字里有命令名字符以外的字（中文名）、光标停在名字中间时不留下后半截。
     */
    fun complete(text: String, name: String): Pair<String, Int> {
        val named = if (text.startsWith(name, start + 1)) start + 1 + name.length else end
        val rest = text.substring(maxOf(end, named))
        val spaced = rest.firstOrNull()?.isWhitespace() == true
        val inserted = if (spaced) "$trigger$name" else "$trigger$name "
        val caret = start + inserted.length + if (spaced) 1 else 0
        return text.substring(0, start) + inserted + rest to caret
    }

    companion object {
        /** [text] 里光标 [caret] 前正在打的命令或技能触发词；[allowDollar] 为真时兼认 $；不是在打时为 null。 */
        fun at(text: String, caret: Int, allowDollar: Boolean = false): SlashToken? {
            if (caret !in 0..text.length) return null
            var start = caret
            while (start > 0 && !text[start - 1].isWhitespace()) start--
            if (start == caret) return null
            val trigger = text[start]
            if (trigger != '/' && (!allowDollar || trigger != '$')) return null
            var end = caret
            while (end < text.length && isNameChar(text[end])) end++
            return SlashToken(text.substring(start + 1, caret).lowercase(), start, end, trigger)
        }

        /** 命令名里会出现的字符：ASCII 字母、数字和 - _ : .（插件的技能写成 plugin:skill）。 */
        private fun isNameChar(c: Char): Boolean =
            c in 'a'..'z' || c in 'A'..'Z' || c in '0'..'9' || c in "-_:."
    }
}
