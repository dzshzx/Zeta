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

/** 跨端同构的字重语义角色表，收敛为四档标准基底字重（400/500/600/700）；在 Android 上正文直接交由系统字体渲染。 */
object ZetaFontWeight {
    private val regular: FontWeight = FontWeight.Normal // 400
    private val medium: FontWeight = FontWeight.Medium // 500
    private val semiBold: FontWeight = FontWeight.SemiBold // 600
    private val bold: FontWeight = FontWeight.Bold // 700

    val Body: FontWeight = regular // 400：正文、未选中行、次要路径与弱化状态文字
    val Action: FontWeight = medium // 500：按钮、操作胶囊、快捷提问与底栏圆钮字形
    val Label: FontWeight = medium // 500：状态标签、徽章、占位提示、副标题与搜索命中高亮
    val ItemTitle: FontWeight = medium // 500：列表项、文件、配置卡片、消息发送者与额度数值
    val Selected: FontWeight = semiBold // 600：选中态（当前会话、进行中待办、选中步骤标签）
    val PageTitle: FontWeight = semiBold // 600：顶栏与页面级标题
    val DialogTitle: FontWeight = semiBold // 600：对话框、底部弹层与表单题干标题
    val SectionTitle: FontWeight = semiBold // 600：卡片分组、工作流阶段与用量分节标题
    val Metric: FontWeight = semiBold // 600：徽章计数、进度分子分母与概览指标数值
    val MarkdownHeading: FontWeight = semiBold // 600：Markdown H2–H6、Thinking H1–H6、表头与提示标题
    val MarkdownLink: FontWeight = medium // 500：Markdown 行内链接与有序列表序号
    val Strong: FontWeight = bold // 700：Markdown 粗体、Answer H1 与输入框高亮粗体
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
