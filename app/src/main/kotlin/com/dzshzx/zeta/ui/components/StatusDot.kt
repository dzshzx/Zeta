package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 状态圆点的直径，和点到文字的间距：全应用只有这一档。 */
private val DotSize = 6.dp
private val DotGap = 6.dp

/** [StatusDotLabel] 里字的左缘离圆点左缘多远：下面另起一行要和字对齐时（圆点挂在字的左边）缩进这么多。 */
val StatusDotLabelIndent = DotSize + DotGap

/**
 * 状态圆点：一个 [tone] 色的实心小圆。[breathing] 时透明度来回变，提示还在进行。 点后面跟的是名字（MCP 服务器、成员）而不是状态字时单独用它；跟状态字时用
 * [StatusDotLabel]。纯展示，不加底色。
 */
@Composable
fun StatusDot(tone: StatusTone, modifier: Modifier = Modifier, breathing: Boolean = false) {
    val clock = if (breathing) rememberIndicatorClock() else null
    val color = statusColor(tone)
    Spacer(
        modifier
            .size(DotSize)
            .graphicsLayer { alpha = clock?.let { pingPong(it.value, 900, 0.35f, 1f) } ?: 1f }
            .background(color, CircleShape),
    )
}

/**
 * 状态圆点加一句短的状态文字（「完成 · 3 秒」「排队中」「后台画布」）。文字默认和点同色、中等字重；[mutedText] 时文字用中性灰、常规字重，只让点带颜色。
 * 圆点大小、间距、字号都定死在这里，各处不另给。纯展示，不加底色。
 */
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
            fontWeight = if (mutedText) FontWeight.Normal else FontWeight.Medium,
            color =
                if (mutedText) MiuixTheme.colorScheme.onSurfaceVariantSummary
                else statusTextColor(tone),
            maxLines = maxLines,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
