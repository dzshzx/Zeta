package com.dzshzx.zeta.assistant

import android.graphics.BlurMaskFilter
import android.graphics.LinearGradient
import android.graphics.Matrix
import android.graphics.Paint
import android.graphics.PathMeasure
import android.graphics.RectF
import android.graphics.Shader
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.tween
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.CacheDrawScope
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.AssistantGlowColors
import kotlin.math.PI
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.hypot
import kotlin.math.max
import kotlin.math.sin
import kotlinx.coroutines.flow.first

private const val WakeHandoffSeconds: Float = 0.42f

private const val WakeTotalSeconds = 0.64f

private const val WakeFadeMillis = 260

@Composable
internal fun WakeGlow(visible: Boolean, bottomCornerRadius: Float, modifier: Modifier = Modifier) {
    val time = remember { Animatable(0f) }
    val alpha = remember { Animatable(1f) }
    var gone by remember { mutableStateOf(false) }
    val showing by rememberUpdatedState(visible)
    LaunchedEffect(Unit) {
        time.animateTo(
            WakeTotalSeconds,
            tween((WakeTotalSeconds * 1000).toInt(), easing = LinearEasing),
        )
    }
    LaunchedEffect(Unit) {
        snapshotFlow { !showing || time.value >= WakeTotalSeconds }.first { it }
        time.stop()
        alpha.animateTo(0f, tween(WakeFadeMillis, easing = FastOutSlowInEasing))
        gone = true
    }
    if (gone) return
    Spacer(modifier.fillMaxSize().wakeGlow(bottomCornerRadius, { time.value }, { alpha.value }))
}

private fun Modifier.wakeGlow(
    bottomCornerRadius: Float,
    seconds: () -> Float,
    alpha: () -> Float,
): Modifier = drawWithCache {
    val geometry = GlowGeometry.of(this, bottomCornerRadius)
    val paints = GlowPaints(density)
    onDrawBehind {
        val layer = alpha()
        if (layer <= 0f) return@onDrawBehind
        paints.prepare(drawContext.canvas.nativeCanvas.isHardwareAccelerated)
        val t = seconds()
        if (geometry.portrait) {
            drawPowerKeyGlow(geometry, paints, t, layer)
            drawStreak(geometry, paints, t, layer)
        }
        drawBottomField(geometry, paints, t, layer)
    }
}

private val StandardEasing = CubicBezierEasing(0.25f, 0.1f, 0.25f, 1f)
private val StreakEasing = CubicBezierEasing(0.20f, 0f, 0.12f, 1f)
private val RiseEasing = CubicBezierEasing(0.22f, 1f, 0.36f, 1f)

private class GlowGeometry(
    val width: Float,
    val height: Float,
    val dp: Float,
    val portrait: Boolean,
    /** 流光的轨道：右边框电源键处往下，绕右下角，沿底边往左，再绕左下角 72° 停下。 */
    val track: PathMeasure,
    /** 底边贴边细光的整条 U 形（两端各在下角圆弧上方 22dp）。 */
    val rim: PathMeasure,
    /** U 形两端竖直那一截的长度：升起进度不满时从两端各截掉一部分。 */
    val rimArm: Float,
) {
    val powerKeyY: Float = 0.355f * height

    companion object {
        fun of(scope: CacheDrawScope, bottomCornerRadius: Float): GlowGeometry {
            val w = scope.size.width
            val h = scope.size.height
            val dp = scope.density
            val inset = 1.5f * dp
            val physical = if (bottomCornerRadius > 0f) bottomCornerRadius else 36f * dp
            val r = (physical - inset).coerceIn(12f * dp, max(12f * dp, 0.22f * minOf(w, h)))
            val arm = 22f * dp
            return GlowGeometry(
                width = w,
                height = h,
                dp = dp,
                portrait = h > w,
                track = PathMeasure(trackPath(w, h, inset, r), false),
                rim = PathMeasure(rimPath(w, h, inset, r, arm), false),
                rimArm = arm,
            )
        }

        private fun trackPath(w: Float, h: Float, inset: Float, r: Float) =
            android.graphics.Path().apply {
                val right = w - inset
                val bottom = h - inset
                moveTo(right, 0.355f * h)
                lineTo(right, bottom - r)
                arcTo(RectF(right - 2 * r, bottom - 2 * r, right, bottom), 0f, 90f, false)
                lineTo(inset + r, bottom)
                arcTo(RectF(inset, bottom - 2 * r, inset + 2 * r, bottom), 90f, 72f, false)
            }

        private fun rimPath(w: Float, h: Float, inset: Float, r: Float, arm: Float) =
            android.graphics.Path().apply {
                val right = w - inset
                val bottom = h - inset
                moveTo(inset, bottom - r - arm)
                lineTo(inset, bottom - r)
                arcTo(RectF(inset, bottom - 2 * r, inset + 2 * r, bottom), 180f, -90f, false)
                lineTo(right - r, bottom)
                arcTo(RectF(right - 2 * r, bottom - 2 * r, right, bottom), 90f, -90f, false)
                lineTo(right, bottom - r - arm)
            }
    }
}

private class GlowPaints(private val dp: Float) {
    private var hardware: Boolean? = null

    val streakGlow = strokePaint(16f * dp)
    val streakCore = strokePaint(3.2f * dp)
    val rimGlow = strokePaint(8.5f * dp)
    val rimCore = strokePaint(2.2f * dp)

    /** 流光的渐变：铺在 (0,0) 到 (1,0) 上，逐帧用矩阵把它摆到尾端到头端的连线上。 */
    val streakShader =
        LinearGradient(
            0f,
            0f,
            1f,
            0f,
            intArrayOf(
                argb(AssistantGlowColors.Sky, 0f),
                argb(AssistantGlowColors.Sky, 0.80f),
                argb(AssistantGlowColors.Violet, 0.90f),
                argb(AssistantGlowColors.Rose, 0.95f),
                argb(AssistantGlowColors.Cream, 1f),
            ),
            floatArrayOf(0f, 0.25f, 0.62f, 0.86f, 1f),
            Shader.TileMode.CLAMP,
        )

    /** 贴边细光的渐变：横跨 [0, 1]，逐帧按屏宽缩放并横向平移。 */
    val rimShader =
        LinearGradient(
            0f,
            0f,
            1f,
            0f,
            intArrayOf(
                argb(AssistantGlowColors.Sky, 0f),
                argb(AssistantGlowColors.Sky, 0.80f),
                argb(AssistantGlowColors.Violet, 0.90f),
                argb(AssistantGlowColors.Rose, 0.90f),
                argb(AssistantGlowColors.Amber, 0.80f),
                argb(AssistantGlowColors.Violet, 0f),
            ),
            floatArrayOf(0f, 0.18f, 0.42f, 0.64f, 0.84f, 1f),
            Shader.TileMode.CLAMP,
        )

    val matrix = Matrix()
    val segment = android.graphics.Path()
    val tail = FloatArray(2)
    val head = FloatArray(2)
    val blobCenters = FloatArray(FieldBlobs.size)

    /** 单位圆空间内预缓存的径向渐变 Brush，逐帧仅经 canvas transform 缩放平移，零每帧分配。 */
    val powerKeyBrush =
        Brush.radialGradient(
            0f to PowerKeyInner,
            0.46f to PowerKeyMid,
            1f to Color.Transparent,
            center = Offset.Zero,
            radius = 1f,
        )

    val streakHeadBrush =
        Brush.radialGradient(
            0f to StreakHeadCenter,
            0.5f to StreakHeadMid,
            1f to Color.Transparent,
            center = Offset.Zero,
            radius = 1f,
        )

    val fieldBlobBrushes = FieldBlobs.map { (_, color, opacity) ->
        Brush.radialGradient(
            listOf(color.copy(alpha = opacity), color.copy(alpha = 0f)),
            center = Offset.Zero,
            radius = 1f,
        )
    }

    private val streakBlur = BlurMaskFilter(11f * dp, BlurMaskFilter.Blur.NORMAL)
    private val rimBlur = BlurMaskFilter(8f * dp, BlurMaskFilter.Blur.NORMAL)

    val hardwareCanvas: Boolean
        get() = hardware == true

    init {
        streakGlow.shader = streakShader
        streakCore.shader = streakShader
        rimGlow.shader = rimShader
        rimCore.shader = rimShader
    }

    /** 画布换了种类时换上（或去掉）模糊：软件画布上模糊画不出来。 */
    fun prepare(hw: Boolean) {
        if (hardware == hw) return
        hardware = hw
        streakGlow.maskFilter = if (hw) streakBlur else null
        rimGlow.maskFilter = if (hw) rimBlur else null
    }

    private fun strokePaint(width: Float) =
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            style = Paint.Style.STROKE
            strokeWidth = width
            strokeCap = Paint.Cap.ROUND
            strokeJoin = Paint.Join.ROUND
        }
}

private fun argb(color: Color, alpha: Float): Int = color.copy(alpha = alpha).toArgb()

private fun progress(t: Float, start: Float, length: Float): Float =
    ((t - start) / length).coerceIn(0f, 1f)

private val PowerKeyInner = AssistantGlowColors.PowerKeyInner.copy(alpha = 0.42f)
private val PowerKeyMid = AssistantGlowColors.PowerKeyMid.copy(alpha = 0.26f)

private fun DrawScope.drawPowerKeyGlow(
    g: GlowGeometry,
    paints: GlowPaints,
    t: Float,
    layer: Float,
) {
    if (t >= WakeTotalSeconds) return
    val drift = StandardEasing.transform(progress(t, 0f, 0.46f))
    val cy = g.powerKeyY + 0.55f * (0.62f * g.height - g.powerKeyY) * drift
    val cx = 1.24f * g.width
    val swell = 0.06f
    val radius: Float
    val alpha: Float
    if (t < swell) {
        val p = t / swell
        radius = (80f + (266.7f - 80f) * p) * g.dp
        alpha = p
    } else {
        val p = StandardEasing.transform(progress(t, swell, WakeTotalSeconds - swell))
        radius = (266.7f + 293.3f * p) * g.dp
        alpha = 1f - p
    }
    if (alpha <= 0f || radius <= 0f) return
    withTransform(
        {
            translate(left = cx, top = cy)
            scale(scaleX = radius, scaleY = radius, pivot = Offset.Zero)
        },
    ) {
        drawCircle(
            brush = paints.powerKeyBrush,
            radius = 1f,
            center = Offset.Zero,
            alpha = alpha * layer,
        )
    }
}

private val StreakHeadCenter = AssistantGlowColors.StreakHeadCenter
private val StreakHeadMid = AssistantGlowColors.Rose.copy(alpha = 0.58f)

private fun DrawScope.drawStreak(g: GlowGeometry, paints: GlowPaints, t: Float, layer: Float) {
    if (t < 0.05f || t >= 0.48f) return
    val fade = if (t < WakeHandoffSeconds) 1f else 1f - (t - WakeHandoffSeconds) / 0.06f
    val alpha = fade.coerceIn(0f, 1f) * layer
    if (alpha <= 0f) return
    val length = g.track.length
    val tau = StreakEasing.transform(progress(t, 0.05f, WakeHandoffSeconds - 0.05f))
    val headAt = tau * length
    val tailAt = (headAt - length * (0.34f + 0.18f * sin(PI.toFloat() * tau))).coerceAtLeast(0f)
    if (headAt - tailAt < 0.5f) return
    paints.segment.reset()
    g.track.getSegment(tailAt, headAt, paints.segment, true)
    g.track.getPosTan(tailAt, paints.tail, null)
    g.track.getPosTan(headAt, paints.head, null)
    val (tx, ty) = paints.tail
    val (hx, hy) = paints.head
    val span = hypot(hx - tx, hy - ty).coerceAtLeast(1f)
    paints.matrix.setScale(span, span)
    paints.matrix.postRotate(Math.toDegrees(atan2(hy - ty, hx - tx).toDouble()).toFloat())
    paints.matrix.postTranslate(tx, ty)
    paints.streakShader.setLocalMatrix(paints.matrix)
    val canvas = drawContext.canvas.nativeCanvas
    val glowAlpha = if (paints.hardwareCanvas) 0.62f else 0.24f
    paints.streakGlow.alpha = (255 * glowAlpha * alpha).toInt()
    canvas.drawPath(paints.segment, paints.streakGlow)
    paints.streakCore.alpha = (255 * 0.92f * alpha).toInt()
    canvas.drawPath(paints.segment, paints.streakCore)
    val headRadius = 20f * g.dp
    withTransform(
        {
            translate(left = hx, top = hy)
            scale(scaleX = headRadius, scaleY = headRadius, pivot = Offset.Zero)
        },
    ) {
        drawCircle(
            brush = paints.streakHeadBrush,
            radius = 1f,
            center = Offset.Zero,
            alpha = 0.72f * alpha,
        )
    }
}

private val FieldBlobs =
    listOf(
        Triple(0.32f, AssistantGlowColors.FieldBlue, 0.66f),
        Triple(0.38f, AssistantGlowColors.Violet, 0.58f),
        Triple(0.36f, AssistantGlowColors.FieldPink, 0.62f),
        Triple(0.30f, AssistantGlowColors.FieldPeach, 0.54f),
    )

private fun DrawScope.drawBottomField(
    g: GlowGeometry,
    paints: GlowPaints,
    t: Float,
    layer: Float,
) {
    val rise = if (g.portrait) RiseEasing.transform(progress(t, 0.1716f, 0.23f)) else 1f
    if (rise <= 0f) return
    val h = 88f * g.dp * (0.72f + 0.28f * rise)
    val cy = g.height + 0.12f * h
    val a = 0.045f * sin(0.95f * t)
    val b = 0.03f * cos(0.68f * t)
    val centers = paints.blobCenters
    centers[0] = 0.12f + a
    centers[1] = 0.39f - b
    centers[2] = 0.66f + b
    centers[3] = 0.88f - 0.8f * a
    FieldBlobs.forEachIndexed { i, (fraction, _, _) ->
        val rx = max(fraction * g.width, h)
        val cx = centers[i] * g.width
        withTransform(
            {
                translate(left = cx, top = cy)
                scale(scaleX = rx, scaleY = h, pivot = Offset.Zero)
            },
        ) {
            drawCircle(
                brush = paints.fieldBlobBrushes[i],
                radius = 1f,
                center = Offset.Zero,
                alpha = 0.78f * rise * layer,
            )
        }
    }
    drawRim(g, paints, t, rise, layer)
}

private fun DrawScope.drawRim(
    g: GlowGeometry,
    paints: GlowPaints,
    t: Float,
    rise: Float,
    layer: Float,
) {
    val cut = g.rimArm * (1f - rise.coerceAtMost(1f))
    val strength = rise * layer
    paints.segment.reset()
    g.rim.getSegment(cut, g.rim.length - cut, paints.segment, true)
    paints.matrix.setScale(g.width, g.width)
    paints.matrix.postTranslate(sin(1.35f * t) * 0.12f * g.width, 0f)
    paints.rimShader.setLocalMatrix(paints.matrix)
    val breath = 0.46f + 0.12f * sin(2.1f * t)
    val canvas = drawContext.canvas.nativeCanvas
    if (paints.hardwareCanvas) {
        paints.rimGlow.alpha = (255 * 0.65f * strength * breath).toInt()
        canvas.drawPath(paints.segment, paints.rimGlow)
    }
    paints.rimCore.alpha = (255 * 0.88f * strength * breath).toInt()
    canvas.drawPath(paints.segment, paints.rimCore)
}
