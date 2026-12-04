package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.RowScope
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 带二级详情或编辑入口的索引列表行：在 Miuix [BasicComponent] 的自定义内容槽上限制标题与说明行数并省略， 可选第三行 [meta]
 * 用等宽数字显示时长等独立维度。行尾文字自动限宽，避免把右侧跳转箭头挤出屏幕。
 */
@Composable
fun ListRow(
    title: String,
    modifier: Modifier = Modifier,
    summary: String? = null,
    meta: String? = null,
    titleMaxLines: Int = 2,
    summaryMaxLines: Int = 2,
    endText: String? = null,
    endTextColor: Color = Color.Unspecified,
    showArrow: Boolean = true,
    enabled: Boolean = true,
    onClick: (() -> Unit)? = null,
) {
    val colors = MiuixTheme.colorScheme
    val disabled = colors.disabledOnSecondaryVariant
    BasicComponent(
        modifier = modifier,
        enabled = enabled,
        endActions = listRowEndActions(endText, endTextColor, showArrow, enabled),
        onClick = onClick,
    ) {
        Text(
            text = title,
            fontSize = MiuixTheme.textStyles.headline1.fontSize,
            fontWeight = FontWeight.Medium,
            color = if (enabled) colors.onBackground else disabled,
            maxLines = titleMaxLines,
            overflow = TextOverflow.Ellipsis,
        )
        if (!summary.isNullOrEmpty()) {
            Text(
                text = summary,
                fontSize = MiuixTheme.textStyles.body2.fontSize,
                color = if (enabled) colors.onSurfaceVariantSummary else disabled,
                maxLines = summaryMaxLines,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (!meta.isNullOrEmpty()) {
            Text(
                text = meta,
                style = MiuixTheme.textStyles.footnote1.copy(fontFeatureSettings = "tnum"),
                color = if (enabled) colors.onSurfaceVariantActions else disabled,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

private fun listRowEndActions(
    endText: String?,
    endTextColor: Color,
    showArrow: Boolean,
    enabled: Boolean,
): @Composable RowScope.() -> Unit {
    if (endText == null && !showArrow) return {}
    return {
        if (endText != null) {
            PreferenceValue(
                text = endText,
                modifier = Modifier.weight(1f, fill = false),
                color = endTextColor,
                enabled = enabled,
            )
        }
        if (showArrow) RowArrow()
    }
}
