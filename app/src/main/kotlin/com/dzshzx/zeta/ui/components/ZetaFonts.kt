package com.dzshzx.zeta.ui.components

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.LineHeightStyle
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.sp

/** 跨端统一的五档字重，在 Android 上直接交由系统字体渲染。 */
object ZetaFontWeight {
    val Regular: FontWeight = FontWeight.Normal // 400：正文、副标题、未选中行、小标签
    val Medium: FontWeight = FontWeight.Medium // 500：按钮、底栏圆钮字形、表单标签、搜索命中
    val Emphasis: FontWeight = FontWeight(550) // 550：卡片与列表项主名、额度百分比
    val SemiBold: FontWeight = FontWeight.SemiBold // 600：选中态、标题栏/弹窗标题、Markdown H2–H6
    val Bold: FontWeight = FontWeight.Bold // 700：Markdown 粗体、H1、品牌名
}

/** 居中行高且不裁切首尾留白的排版行高样式，供正文、Markdown、输入框与多行等宽视图共用。 */
val EditorialLineHeightStyle: LineHeightStyle =
    LineHeightStyle(alignment = LineHeightStyle.Alignment.Center, trim = LineHeightStyle.Trim.None)

/** 等宽字体直接使用系统默认等宽字族，不随包内嵌自定义字体文件。 */
val MonoFont: FontFamily = FontFamily.Monospace

/** 将主题文字样式转为多行等宽样式，统一带上 [MonoFont]、行高与 [EditorialLineHeightStyle]。 */
fun TextStyle.mono(
    fontSize: TextUnit = this.fontSize,
    lineHeight: TextUnit = 18.sp,
): TextStyle =
    copy(
        fontFamily = MonoFont,
        fontSize = fontSize,
        lineHeight = lineHeight,
        lineHeightStyle = EditorialLineHeightStyle,
    )

/** 构造独立的多行等宽文字样式，供代码区与差异视图共用。 */
fun monoTextStyle(
    fontSize: TextUnit,
    lineHeight: TextUnit,
    color: Color = Color.Unspecified,
): TextStyle =
    TextStyle(
        fontFamily = MonoFont,
        fontSize = fontSize,
        lineHeight = lineHeight,
        lineHeightStyle = EditorialLineHeightStyle,
        color = color,
    )
