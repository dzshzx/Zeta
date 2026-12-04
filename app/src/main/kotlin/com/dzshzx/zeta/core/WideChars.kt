package com.dzshzx.zeta.core

/** 不用空格分词的全角字：从中日韩部首区（U+2E80）往后，含 CJK 标点、假名、汉字、全角符号。各处接行、补空格的规则不同，只共用这条界线。 */
fun isWideCodePoint(c: Int): Boolean = c >= 0x2E80

/** 单个 UTF-16 字符的 [isWideCodePoint]；代理对的半边也算宽字（BMP 之外的字多是生僻汉字和表情）。 */
fun Char.isWide(): Boolean = isWideCodePoint(code)
