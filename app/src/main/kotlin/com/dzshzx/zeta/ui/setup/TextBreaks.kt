package com.dzshzx.zeta.ui.setup

/** 不可见、不占宽的连接符（WORD JOINER）：它两边不折行。 */
private const val WORD_JOINER = '\u2060'

/**
 * 路径在每个 / 后面加一个 [WORD_JOINER]，折行时不把路径从 / 处拆开、在行尾留下孤零零的「/」；整条路径比一行还长时照常按字拆。 空格后面的 / 前加零宽空格： 按
 * Unicode 断行规则 / 前面不能断，不加的话句子里的路径只能连着前一个字一起挪到下一行。
 */
internal fun noBreakPath(text: String): String =
    text.replace("/", "/$WORD_JOINER").replace(" /", " \u200B/")

/** 一小段话（「约剩 3 分钟」）不在中间折行：字与字之间加 [WORD_JOINER]，空格换成不断行的空格，放不下时整段挪到下一行。 */
internal fun keepTogether(text: String): String =
    text.replace(' ', '\u00A0').toList().joinToString(WORD_JOINER.toString())
