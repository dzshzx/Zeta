package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val DotSize = ZetaDotSize.Md
private val DotGap = ZetaSpacing.Sm

val StatusDotLabelIndent = DotSize + DotGap

/**
 * 状态圆点：一个 [tone] 色的小圆（[hollow] 为真时画空心圆环，用于等待态）。[breathing] 时透明度来回变，提示还在进行。 点后面跟的是名字（MCP
 * 服务器、成员）而不是状态字时单独用它；跟状态字时用 [StatusDotLabel]。纯展示，不加底色。
 */
@Composable
fun StatusDot(
    tone: StatusTone,
    modifier: Modifier = Modifier,
    breathing: Boolean = false,
    hollow: Boolean = false,
) {
    val color = statusColor(tone)
    val dotModifier =
        if (hollow)
            modifier
                .size(DotSize)
                .breathing(breathing)
                .border(ZetaStroke.Focus.dp, color, CircleShape)
        else modifier.size(DotSize).breathing(breathing).background(color, CircleShape)
    Spacer(dotModifier)
}

@Composable
fun StatusDotLabel(
    tone: StatusTone,
    text: String,
    modifier: Modifier = Modifier,
    breathing: Boolean = false,
    mutedText: Boolean = false,
    maxLines: Int = 1,
) {
    Row(modifier = modifier, verticalAlignment = Alignment.CenterVertically) {
        StatusDot(tone, breathing = breathing)
        Spacer(Modifier.width(DotGap))
        Text(
            text = text,
            style = MiuixTheme.textStyles.footnote1,
            fontWeight = if (mutedText) ZetaFontWeight.Body else ZetaFontWeight.Label,
            color =
                if (mutedText) MiuixTheme.colorScheme.onSurfaceVariantSummary
                else statusTextColor(tone),
            maxLines = maxLines,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
