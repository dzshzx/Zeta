package com.dzshzx.zeta.ui.components

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.LineHeightStyle
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.R

/** 跨端统一的五档字重，在 Android 上正文直接交由系统字体渲染。 */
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

/**
 * 随包的纯西文等宽字体 JetBrains Mono NL（无连字版，Regular + Bold 共约 410 KB）；中日韩文字由系统字体逐字回退。不用
 * `FontFamily.Monospace`：Android 默认映射到旧版 `DroidSansMono.ttf`（无原生粗体且字形偏老）。
 */
val MonoFont: FontFamily by lazy {
    FontFamily(
        Font(R.font.jetbrains_mono_regular, FontWeight.Normal),
        Font(R.font.jetbrains_mono_bold, FontWeight.Bold),
    )
}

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
