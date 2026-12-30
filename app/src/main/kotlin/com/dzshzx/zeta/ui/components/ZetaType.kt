package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.sp
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 集中字号与行高角色表：统一整数 sp 与 [EditorialLineHeightStyle]，收敛 0.25/0.5sp 碎片。 */
object ZetaType {
    /** 分区与页内强调标题（18sp / 26sp）。 */
    val Title: TextStyle
        @Composable
        @ReadOnlyComposable
        get() =
            MiuixTheme.textStyles.title4.copy(
                fontSize = 18.sp,
                lineHeight = 26.sp,
                lineHeightStyle = EditorialLineHeightStyle,
            )

    /** 回答正文与展开大段正文（16sp / 24sp）。 */
    val BodyLarge: TextStyle
        @Composable
        @ReadOnlyComposable
        get() =
            MiuixTheme.textStyles.body1.copy(
                fontSize = 16.sp,
                lineHeight = 24.sp,
                lineHeightStyle = EditorialLineHeightStyle,
            )

    /** 聊天主输入、主正文（15sp / 22sp）。 */
    val Body: TextStyle
        @Composable
        @ReadOnlyComposable
        get() =
            MiuixTheme.textStyles.body1.copy(
                fontSize = 15.sp,
                lineHeight = 22.sp,
                lineHeightStyle = EditorialLineHeightStyle,
            )

    /** 紧凑正文与面板项说明（14sp / 20sp）。 */
    val BodyMedium: TextStyle
        @Composable
        @ReadOnlyComposable
        get() =
            MiuixTheme.textStyles.body2.copy(
                fontSize = 14.sp,
                lineHeight = 20.sp,
                lineHeightStyle = EditorialLineHeightStyle,
            )

    /** 标签、筹码与次级小标题（13sp / 18sp）。 */
    val Label: TextStyle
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
                lineHeightStyle = EditorialLineHeightStyle,
                fontFeatureSettings = "tnum",
            )

    /** 极小辅助标注如 HunkGap、上拉提示（沿用 Miuix footnote2 11sp / 14sp，带等宽数字）。 */
    val Micro: TextStyle
        @Composable
        @ReadOnlyComposable
        get() =
            MiuixTheme.textStyles.footnote2.copy(
                lineHeight = 14.sp,
                lineHeightStyle = EditorialLineHeightStyle,
                fontFeatureSettings = "tnum",
            )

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
