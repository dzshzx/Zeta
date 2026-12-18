package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.Color

/**
 * 行内样式里随主题变化、在后台构建富文本时就写进文字的部分。按值相等：它是解析结果、静态缓存和 Compose 效果的键， 主题一变它就变，文档随之重新解析，不在绘制时改色。
 *
 * [emphasisColor] 是粗体的重点色，[codeColor] 是行内代码的文字色；为 [Color.Unspecified] 时跟随所在文字的颜色。
 */
@Immutable
data class MarkdownInlineStyle(
    val linkColor: Color,
    val emphasisColor: Color = Color.Unspecified,
    val codeColor: Color = Color.Unspecified,
    val cwd: String = "",
    val home: String = "",
)
