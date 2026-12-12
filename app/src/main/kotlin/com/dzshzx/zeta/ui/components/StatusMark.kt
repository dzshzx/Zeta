package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import top.yukonga.miuix.kmp.theme.MiuixTheme

enum class StatusMarkKind(val tone: StatusTone) {
    Running(StatusTone.Running),
    Background(StatusTone.Running),
    AwaitingUser(StatusTone.AwaitingUser),
    UserControl(StatusTone.UserControl),
    Done(StatusTone.Success),
    Failed(StatusTone.Error),
    Stopped(StatusTone.Neutral),
    Idle(StatusTone.Neutral),
}

enum class StatusMarkSize(val diameter: Dp) {
    Compact(12.dp),
    Regular(16.dp),
}

private const val GRID = 12f
private const val STROKE = 1.4f

/** 圆形状态记号：[kind] 定形状和颜色，[size] 定大小，[tint] 只在整页去色、完成不用绿色时才给。纯展示，不加底色。 */
@Composable
fun StatusMark(
    kind: StatusMarkKind,
    size: StatusMarkSize,
    modifier: Modifier = Modifier,
    tint: Color = statusColor(kind.tone),
) {
    val color = tint
    val glyph =
        if (tint == statusColor(kind.tone)) MiuixTheme.colorScheme.onPrimary
        else MiuixTheme.colorScheme.surface
    val clock =
        if (kind == StatusMarkKind.Running) rememberIndicatorClock(IndicatorPace.Fast) else null
    val spinModifier =
        if (clock != null) Modifier.graphicsLayer { rotationZ = turn(clock.value, 800) }
        else Modifier
    Canvas(modifier.size(size.diameter).then(spinModifier)) {
        val mark = MarkScope(this, color)
        when (kind) {
            StatusMarkKind.Running -> mark.running()
            StatusMarkKind.Background -> {
                mark.ring()
                mark.bar(0f, -2.8f, 0f, 0f)
                mark.bar(0f, 0f, 2.2f, 0f)
            }
            StatusMarkKind.AwaitingUser -> {
                mark.ring()
                mark.bar(0f, -2.6f, 0f, 0.4f)
                mark.bar(0f, 2.6f, 0f, 2.6f)
            }
            StatusMarkKind.UserControl -> {
                mark.ring()
                drawCircle(color, 2.2f * mark.unit)
            }
            StatusMarkKind.Done -> {
                drawCircle(color)
                mark.bar(-2.5f, 0.1f, -0.8f, 1.8f, glyph)
                mark.bar(-0.8f, 1.8f, 2.6f, -1.6f, glyph)
            }
            StatusMarkKind.Failed -> {
                drawCircle(color)
                mark.bar(-2f, -2f, 2f, 2f, glyph)
                mark.bar(2f, -2f, -2f, 2f, glyph)
            }
            StatusMarkKind.Stopped -> {
                mark.ring()
                mark.square(1.5f)
            }
            StatusMarkKind.Idle -> mark.ring()
        }
    }
}

private class MarkScope(private val draw: DrawScope, private val color: Color) {
    val unit = draw.size.minDimension / GRID
    private val stroke = STROKE * unit
    private val radius = (draw.size.minDimension - stroke) / 2

    fun ring(tint: Color = color) = draw.drawCircle(tint, radius, style = Stroke(stroke))

    fun bar(x1: Float, y1: Float, x2: Float, y2: Float, tint: Color = color) =
        draw.drawLine(
            tint,
            draw.center + Offset(x1 * unit, y1 * unit),
            draw.center + Offset(x2 * unit, y2 * unit),
            stroke,
            StrokeCap.Round,
        )

    fun square(half: Float) =
        draw.drawRect(
            color,
            draw.center - Offset(half * unit, half * unit),
            Size(2 * half * unit, 2 * half * unit),
        )

    fun running() {
        ring()
        val dot = stroke
        val orbit = radius - 2 * dot
        draw.drawCircle(color, dot, draw.center + Offset(0f, -orbit))
    }
}
