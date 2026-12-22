package com.dzshzx.zeta.ui.overlay

import android.graphics.BlurMaskFilter
import android.graphics.Matrix
import android.graphics.Paint
import android.graphics.SweepGradient
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.AnimationVector1D
import androidx.compose.animation.core.tween
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.CacheDrawScope
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.asAndroidPath
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.graphics.toArgb
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.ui.components.IndicatorPace
import com.dzshzx.zeta.ui.components.rememberIndicatorClock
import com.dzshzx.zeta.ui.components.turn
import top.yukonga.miuix.kmp.squircle.addSquircleRect

private val EdgeLightColors =
    intArrayOf(
        0xFF7AB8FF.toInt(),
        0xFFB59CFF.toInt(),
        0xFFFF9EC7.toInt(),
        0xFFFFC98A.toInt(),
        0xFF7AB8FF.toInt(),
    )

internal const val EdgeGlowFadeInMs = 420
internal const val EdgeGlowFadeOutMs = 240

private const val EdgeTurnMs = 4200

private const val EdgeCornerSpan = 1.1f

@Composable
internal fun EdgeGlow(phase: OverlayPhase, visible: Boolean, hidden: Boolean, cornerRadius: Float) {
    val reveal = remember { Animatable(0f) }
    val revealTarget = if (visible) 1f else 0f
    val revealMs = if (visible) EdgeGlowFadeInMs else EdgeGlowFadeOutMs
    // 时长与 EdgeGlowHost 的 scaledPlatformDelayMs(EdgeGlowFadeOutMs + 80L) 显式对齐，保留定长 tween
    LaunchedEffect(visible) { reveal.animateTo(revealTarget, tween(revealMs)) }
    val running = phase == OverlayPhase.RUNNING
    val animating = running && !hidden && (visible || reveal.isRunning)
    val clock = if (animating) rememberIndicatorClock(IndicatorPace.Slow) else null
    val outlineColor =
        phaseAccent(
            if (phase == OverlayPhase.CONTROLLING) OverlayPhase.CONTROLLING
            else OverlayPhase.PAUSED,
        )

    Spacer(
        Modifier.fillMaxSize().drawWithCache {
            val inset = 1.5f * density
            val edge = edgePath(inset, cornerRadius)
            val light = EdgeLight(edge, size.width / 2f, size.height / 2f, density, outlineColor)
            onDrawBehind {
                drawIntoCanvas { canvas ->
                    light.draw(canvas.nativeCanvas, hidden, reveal, clock)
                }
            }
        },
    )
}

private fun CacheDrawScope.edgePath(inset: Float, cornerRadius: Float): android.graphics.Path =
    Path()
        .apply {
            addSquircleRect(
                width = size.width - inset * 2,
                height = size.height - inset * 2,
                cornerRadius = (cornerRadius - inset).coerceAtLeast(0f),
                extension = EdgeCornerSpan,
            )
            translate(Offset(inset, inset))
        }
        .asAndroidPath()

private class EdgeLight(
    private val edge: android.graphics.Path,
    private val cx: Float,
    private val cy: Float,
    density: Float,
    outlineColor: Color,
) {
    private val shader = SweepGradient(cx, cy, EdgeLightColors, null)
    private val matrix = Matrix()
    private val halo =
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            style = Paint.Style.STROKE
            strokeWidth = 14f * density
            maskFilter = BlurMaskFilter(12f * density, BlurMaskFilter.Blur.NORMAL)
            this.shader = this@EdgeLight.shader
        }
    private val line =
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            style = Paint.Style.STROKE
            strokeWidth = 3f * density
            this.shader = this@EdgeLight.shader
        }
    private val outline =
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            style = Paint.Style.STROKE
            strokeWidth = 3f * density
            color = outlineColor.toArgb()
        }

    /**
     * 按淡入进度 [reveal] 画一帧，[hidden]（截图兜底）或完全透明时不画；[clock] 为 null 时（不在运行）只画淡描边，否则按它转到的角度画流光（4.2 秒一圈）。
     * 进度和角度在这里才读，看不见时不跟着重画。
     */
    fun draw(
        native: android.graphics.Canvas,
        hidden: Boolean,
        reveal: Animatable<Float, AnimationVector1D>,
        clock: State<Long>?,
    ) {
        val alpha = if (hidden) 0f else reveal.value
        if (alpha <= 0f) return
        if (clock == null) {
            outline.alpha = (0.55f * alpha * 255).toInt()
            native.drawPath(edge, outline)
            return
        }
        matrix.setRotate(turn(clock.value, EdgeTurnMs), cx, cy)
        shader.setLocalMatrix(matrix)
        halo.alpha = (0.55f * alpha * 255).toInt()
        line.alpha = (0.95f * alpha * 255).toInt()
        native.drawPath(edge, halo)
        native.drawPath(edge, line)
    }
}
