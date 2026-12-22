package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.sp
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 集中字号与行高角色表：统一整数 sp 与 [EditorialLineHeightStyle]，收敛 0.25/0.5sp 碎片。 */
object ZetaType {
    val PageTitle: TextStyle
        @Composable
        @ReadOnlyComposable
        get() = MiuixTheme.textStyles.headline2.copy(fontWeight = ZetaFontWeight.PageTitle)

    val DialogTitle: TextStyle
        @Composable
        @ReadOnlyComposable
        get() = MiuixTheme.textStyles.title4.copy(fontWeight = ZetaFontWeight.DialogTitle)

    val SectionTitle: TextStyle
        @Composable
        @ReadOnlyComposable
        get() = MiuixTheme.textStyles.subtitle.copy(fontWeight = ZetaFontWeight.SectionTitle)

    /** 聊天与助理主输入、主正文（15sp / 22sp）。 */
    val Body: TextStyle
        @Composable
        @ReadOnlyComposable
        get() =
            MiuixTheme.textStyles.body1.copy(
                fontSize = 15.sp,
                lineHeight = 22.sp,
                lineHeightStyle = EditorialLineHeightStyle,
            )

    /** 卡片内次要正文、建议胶囊与紧凑行（14sp / 20sp）。 */
    val BodyCompact: TextStyle
        @Composable
        @ReadOnlyComposable
        get() =
            MiuixTheme.textStyles.body2.copy(
                fontSize = 14.sp,
                lineHeight = 20.sp,
                lineHeightStyle = EditorialLineHeightStyle,
            )

    /** 说明、副标题与底注（13sp / 18sp）。 */
    val Secondary: TextStyle
        @Composable
        @ReadOnlyComposable
        get() =
            MiuixTheme.textStyles.footnote1.copy(
                fontSize = 13.sp,
                lineHeight = 18.sp,
                lineHeightStyle = EditorialLineHeightStyle,
            )

    /** 徽章、时间与元信息标签（12sp / 16sp，带等宽数字）。 */
    val Caption: TextStyle
        @Composable
        @ReadOnlyComposable
        get() =
            MiuixTheme.textStyles.footnote2.copy(
                fontSize = 12.sp,
                lineHeight = 16.sp,
                fontFeatureSettings = "tnum",
            )

    /** 极小辅助标注如 HunkGap、上拉提示（11sp / 14sp，带等宽数字）。 */
    val Micro: TextStyle
        @Composable
        @ReadOnlyComposable
        get() =
            MiuixTheme.textStyles.footnote2.copy(
                fontSize = 11.sp,
                lineHeight = 14.sp,
                fontFeatureSettings = "tnum",
            )

    /** 代码块与文件阅读等宽字（13sp / 19sp）。 */
    val Code: TextStyle = monoTextStyle(fontSize = 13.sp, lineHeight = 19.sp)

    /** 紧凑 Diff / 终端 / 路径等宽字（12sp / 17sp）。 */
    val CodeCompact: TextStyle = monoTextStyle(fontSize = 12.sp, lineHeight = 17.sp)

    /** 指标数字（等宽数字 + 指标字重）。 */
    val Metric: TextStyle
        @Composable
        @ReadOnlyComposable
        get() =
            MiuixTheme.textStyles.footnote1.copy(
                fontWeight = ZetaFontWeight.Metric,
                fontFeatureSettings = "tnum",
            )
}
