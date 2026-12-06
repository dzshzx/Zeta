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

// 照 Eta：流光取蓝色和相邻的冷暖色，不用高饱和彩虹，免得在浅色页面上喧宾夺主。
// 这是一条渐变光带的配色（相当于美术素材），不是界面配色，所以不取主题色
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

/** 运行时流光沿边缘转一圈的毫秒数。 */
private const val EdgeTurnMs = 4200

/** 转角曲线从离角多少倍半径处开始弯（Miuix 连续圆角的 extension，单段三次曲线，控制点在 0.357 处）。 */
private const val EdgeCornerSpan = 1.1f

/**
 * 主屏边缘光（照 Eta 的 AgentOverlayGlow）：
 * - RUNNING：沿屏幕圆角流动的细光带，外面一层柔光，告诉用户手机正被 Claude 操作；
 * - PAUSED：静止的橙色淡描边，任务还在、Claude 停下等你；
 * - CONTROLLING：静止的紫色淡描边，你在接管（和胶囊上接管的颜色一样，见 [phaseAccent]）；
 * - 其他阶段不画（窗口由 [EdgeGlowHost] 收起）。
 *
 * [visible] 控制淡入淡出；[hidden] 为截图兜底时立刻不画。[cornerRadius] 是屏幕的物理圆角半径（像素）。
 */
@Composable
internal fun EdgeGlow(phase: OverlayPhase, visible: Boolean, hidden: Boolean, cornerRadius: Float) {
    // 窗口每次挂上都是新的组合，从 0 淡入
    val reveal = remember { Animatable(0f) }
    val revealTarget = if (visible) 1f else 0f
    val revealMs = if (visible) EdgeGlowFadeInMs else EdgeGlowFadeOutMs
    LaunchedEffect(visible) { reveal.animateTo(revealTarget, tween(revealMs)) }
    val running = phase == OverlayPhase.RUNNING
    // 只在运行且可见（或正在淡出）时转动；时钟只在绘制阶段读取，每步不重组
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

/**
 * 贴着屏幕边缘的光带路径。Display 只报一个圆弧半径，实际面板是连续曲率的圆角：用同一半径画连续曲线， 路径内收 [inset]、转角同步减小，光带才和屏幕边缘等距，不会在角上缩进一截。
 * 转角从离角 1.1 倍半径处开始弯，见 [EdgeCornerSpan]。
 */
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

/** 边缘光的画笔：运行时外层柔光和内层亮线共用同一个旋转渐变，看起来是一条整体流动的光带；停下时是静止的淡描边。 */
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
