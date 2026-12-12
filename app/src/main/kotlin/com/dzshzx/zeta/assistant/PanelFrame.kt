package com.dzshzx.zeta.assistant

import androidx.compose.runtime.State
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.ClipOp
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.addOutline
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import kotlin.math.pow

private const val AmbientLayers = 8
private val AmbientSpread = 28.dp

private val HighlightReach = 84.dp

/**
 * 回答面板的外形：轮廓外侧靠近顶边的一带环境投影、内容后面的面板底色、内容上面沿轮廓的一道顶边高光，不透明度都乘 [progress]。
 * 描边只取决于密度，由调用方按密度记住传进来（[PanelStrokes]）；投影各道的不透明度只取决于深浅色，算一次存着。尺寸变了只重建路径和高光渐变， 绘制时只换不透明度；[progress]
 * 只在绘制时读。
 */
internal fun Modifier.panelFrame(
    palette: AssistantPalette,
    shape: Shape,
    strokes: PanelStrokes,
    progress: State<Float>,
): Modifier {
    val alphas = if (palette.dark) DarkAmbientAlphas else LightAmbientAlphas
    return drawWithCache {
        val path =
            Path().apply {
                addOutline(shape.createOutline(size, layoutDirection, this@drawWithCache))
            }
        val fadeAt = minOf(HighlightReach.toPx(), size.height * 0.55f).coerceAtLeast(1f)
        val highlight =
            Brush.verticalGradient(
                listOf(palette.panelHighlight, palette.panelHighlight.copy(alpha = 0f)),
                startY = 0f,
                endY = fadeAt,
            )
        onDrawWithContent {
            val p = progress.value
            if (p > 0.01f) drawAmbient(path, strokes, alphas, p)
            if (p > 0f) drawPath(path, palette.panel, alpha = p)
            drawContent()
            if (p > 0f && size.height >= 8f) {
                clipPath(path) {
                    drawPath(path, highlight, alpha = p, style = strokes.highlight)
                }
            }
        }
    }
}

internal class PanelStrokes(density: Density) {
    val highlight: Stroke

    /** 投影的几道描边，宽度递增：贴着轮廓处全部叠上，越往外叠得越少。 */
    val layers: List<Stroke>
    val bandTop: Float

    /** 往下到顶部圆角结束的高度。 */
    val bandBottom: Float

    init {
        with(density) {
            highlight = Stroke(1.15.dp.toPx())
            val spread = AmbientSpread.toPx()
            layers = (1..AmbientLayers).map { Stroke(width = 2f * spread * it / AmbientLayers) }
            bandTop = -spread
            bandBottom = PanelCorner.toPx()
        }
    }
}

private fun DrawScope.drawAmbient(
    path: Path,
    strokes: PanelStrokes,
    alphas: FloatArray,
    progress: Float,
) {
    clipRect(
        left = -size.width,
        top = strokes.bandTop,
        right = size.width * 2,
        bottom = strokes.bandBottom,
    ) {
        clipPath(path, ClipOp.Difference) {
            strokes.layers.forEachIndexed { i, stroke ->
                drawPath(path, Color.Black, alpha = alphas[i] * progress, style = stroke)
            }
        }
    }
}

internal val PanelCorner = ZetaCorner.Sheet

internal fun ambientAlphas(total: Float): FloatArray {
    val weights = FloatArray(AmbientLayers) { (1f - it.toFloat() / AmbientLayers).pow(2) }
    fun combined(scale: Float): Float =
        1f - weights.fold(1f) { rest, w -> rest * (1f - (scale * w).coerceAtMost(1f)) }
    var low = 0f
    var high = 1f / weights.first()
    repeat(AmbientSearchSteps) {
        val mid = (low + high) / 2f
        if (combined(mid) < total) low = mid else high = mid
    }
    return FloatArray(AmbientLayers) { (low * weights[it]).coerceAtMost(1f) }
}

private const val AmbientSearchSteps = 24

private val DarkAmbientAlphas: FloatArray by lazy { ambientAlphas(0.26f) }
private val LightAmbientAlphas: FloatArray by lazy { ambientAlphas(0.09f) }
