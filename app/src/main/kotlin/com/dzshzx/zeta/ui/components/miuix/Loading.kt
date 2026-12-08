package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.IndicatorPace
import com.dzshzx.zeta.ui.components.pingPong
import com.dzshzx.zeta.ui.components.rememberIndicatorClock
import com.dzshzx.zeta.ui.components.turn
import kotlin.math.cos
import kotlin.math.sin
import top.yukonga.miuix.kmp.basic.ProgressIndicatorDefaults
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 全应用的转圈只用 Miuix 的默认尺寸（20dp）：列表占位、行尾忙碌、按钮里的忙碌都一样大，调用处不传 size。
// 唯一例外是小胶囊（ActionPill）的载入态：转圈顶替 14dp 的前置图标，和图标同大，载入前后胶囊的字不挪位置。

/**
 * 转圈等待提示：外观、比例和转速同 Miuix 的 `InfiniteProgressIndicator`（默认 20dp、线宽 2dp、800ms 一圈）， 走
 * [rememberIndicatorClock] 的低频时钟，避免 `rememberInfiniteTransition` 在高刷屏上每帧整窗重画。
 */
@Composable
fun LoadingSpinner(
    modifier: Modifier = Modifier,
    color: Color = Color.Gray,
    size: Dp = ProgressIndicatorDefaults.DefaultInfiniteProgressIndicatorSize,
) {
    val clock = rememberIndicatorClock(IndicatorPace.Fast)
    Spacer(
        modifier.size(size).drawWithCache {
            val stroke =
                ProgressIndicatorDefaults.DefaultInfiniteProgressIndicatorStrokeWidth.toPx()
            val dot =
                ProgressIndicatorDefaults.DefaultInfiniteProgressIndicatorOrbitingDotSize.toPx()
            val ringStyle = Stroke(width = stroke)
            val radius = (this.size.minDimension - stroke) / 2f
            val orbit = (radius - 2f * dot).coerceAtLeast(0f)
            onDrawBehind {
                drawCircle(color = color, radius = radius, style = ringStyle)
                val angle = Math.toRadians(turn(clock.value, 800).toDouble())
                drawCircle(
                    color = color,
                    radius = dot,
                    center =
                        center + Offset(orbit * cos(angle).toFloat(), orbit * sin(angle).toFloat()),
                )
            }
        },
    )
}

/**
 * 内容还在取时放在内容位置上的转圈，[text] 是跟在后面的一句说明。[fill] 时占满给它的地方、在正中（整页、卡片里的整块），否则在列表里占一行、上下留白。
 * 设置分组卡片里的「读取中」一行用 [LoadingRow]。
 */
@Composable
fun LoadingPlaceholder(
    modifier: Modifier = Modifier,
    text: String? = null,
    fill: Boolean = false,
) {
    Row(
        modifier =
            if (fill) modifier.fillMaxSize() else modifier.fillMaxWidth().padding(vertical = 24.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        LoadingSpinner()
        if (text != null) {
            Text(
                text = text,
                style = MiuixTheme.textStyles.footnote1,
                color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            )
        }
    }
}

/** 模型在回答、子代理在干活时的三个跳点。只在聊天里表示「有动静、在等它」；取数据的等待用 [LoadingPlaceholder] 的转圈。 */
@Composable
fun TypingIndicator(modifier: Modifier = Modifier) {
    val clock = rememberIndicatorClock(IndicatorPace.Slow)
    val dot = MiuixTheme.colorScheme.onBackgroundVariant
    Row(
        modifier = modifier,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        repeat(3) { index ->
            Box(
                Modifier.size(6.dp)
                    .graphicsLayer {
                        alpha = pingPong(clock.value, 600, 0.3f, 1f, delayMs = index * 150)
                    }
                    .background(dot, CircleShape),
            )
        }
    }
}

/** 聊天列表或步骤卡片末尾的等待行：跳点，有 [text]（状态、已等待多久、工作中）时跟在后面。 */
@Composable
fun TypingRow(text: String? = null, inset: Dp = 20.dp) {
    Row(
        modifier = Modifier.padding(horizontal = inset, vertical = 10.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TypingIndicator()
        if (text != null) {
            Text(
                text = text,
                style = MiuixTheme.textStyles.footnote1,
                color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            )
        }
    }
}
