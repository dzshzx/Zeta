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
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.IndicatorPace
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.pingPong
import com.dzshzx.zeta.ui.components.rememberIndicatorClock
import com.dzshzx.zeta.ui.components.turn
import top.yukonga.miuix.kmp.basic.ProgressIndicatorDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable
fun LoadingSpinner(
    modifier: Modifier = Modifier,
    color: Color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    size: Dp = ProgressIndicatorDefaults.DefaultInfiniteProgressIndicatorSize,
) {
    val clock = rememberIndicatorClock(IndicatorPace.Fast)
    Spacer(
        modifier
            .size(size)
            .graphicsLayer { rotationZ = turn(clock.value, 800) }
            .drawWithCache {
                val stroke =
                    ProgressIndicatorDefaults.DefaultInfiniteProgressIndicatorStrokeWidth.toPx()
                val dot =
                    ProgressIndicatorDefaults.DefaultInfiniteProgressIndicatorOrbitingDotSize.toPx()
                val ringStyle = Stroke(width = stroke)
                val radius = (this.size.minDimension - stroke) / 2f
                val orbit = (radius - 2f * dot).coerceAtLeast(0f)
                onDrawBehind {
                    drawCircle(color = color, radius = radius, style = ringStyle)
                    drawCircle(color = color, radius = dot, center = center + Offset(orbit, 0f))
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
            if (fill) modifier.fillMaxSize()
            else modifier.fillMaxWidth().padding(vertical = ZetaSpacing.Xxl),
        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        LoadingSpinner()
        if (text != null) SmallNote(text)
    }
}

/** 模型在回答、子代理在干活时的三个跳点。只在聊天里表示「有动静、在等它」；取数据的等待用 [LoadingPlaceholder] 的转圈。 */
@Composable
fun TypingIndicator(modifier: Modifier = Modifier) {
    val clock = rememberIndicatorClock(IndicatorPace.Slow)
    val dot = MiuixTheme.colorScheme.onBackgroundVariant
    Row(
        modifier = modifier,
        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Xs),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        repeat(3) { index ->
            Box(
                Modifier.size(6.dp)
                    .graphicsLayer {
                        compositingStrategy = CompositingStrategy.ModulateAlpha
                        alpha = pingPong(clock.value, 600, 0.3f, 1f, delayMs = index * 150)
                    }
                    .background(dot, CircleShape),
            )
        }
    }
}

@Composable
fun TypingRow(
    text: String? = null,
    inset: Dp = 20.dp,
    contentDescription: String? = null,
    live: Boolean = false,
) {
    val label = contentDescription?.takeIf { it.isNotBlank() && text.isNullOrBlank() }
    Row(
        modifier =
            Modifier.padding(horizontal = inset, vertical = ZetaSpacing.SmPlus)
                .then(
                    if (label != null || live) {
                        Modifier.semantics(mergeDescendants = true) {
                            if (label != null) this.contentDescription = label
                            if (live) liveRegion = LiveRegionMode.Polite
                        }
                    } else {
                        Modifier
                    },
                ),
        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.SmPlus),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TypingIndicator()
        if (text != null) SmallNote(text)
    }
}
