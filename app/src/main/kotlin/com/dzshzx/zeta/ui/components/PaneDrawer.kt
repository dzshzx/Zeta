package com.dzshzx.zeta.ui.components

import android.graphics.LinearGradient
import android.graphics.Paint as AndroidPaint
import android.graphics.RadialGradient
import android.graphics.Shader
import androidx.compose.animation.core.AnimationSpec
import androidx.compose.animation.core.animate
import androidx.compose.foundation.MutatePriority
import androidx.compose.foundation.gestures.AnchoredDraggableState
import androidx.compose.foundation.gestures.DraggableAnchors
import androidx.compose.foundation.gestures.FlingBehavior
import androidx.compose.foundation.gestures.ScrollScope
import androidx.compose.foundation.interaction.DragInteraction
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.shape.AbsoluteRoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.min
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.roundToInt

/** 当前侧栏抽屉的连续展开进度 `[0f, 1f]`（只在布局/绘制阶段读取，拖动过程不触发重组）；未挂在抽屉宿主下时为 null。 */
val LocalSidePaneProgress = staticCompositionLocalOf<(() -> Float)?> { null }

internal enum class PaneStop {
    Closed,
    Open,
}

private const val PaneWidthFraction = 0.84f

private val PaneMaxWidth = 340.dp

internal const val PaneRestTolerancePx = 0.5f

internal fun paneWidthFor(containerWidth: Dp): Dp =
    min(containerWidth * PaneWidthFraction, PaneMaxWidth)

private const val BackScrubFraction = 0.55f

internal val PaneSettleSpec: AnimationSpec<Float> =
    ZetaMotion.spatialStandard(visibilityThreshold = PaneRestTolerancePx)

internal fun paneOffset(raw: Float, widthPx: Float): Float =
    if (raw.isFinite() && widthPx.isFinite() && widthPx > 0f) raw.coerceIn(0f, widthPx) else 0f

internal fun paneProgress(raw: Float, widthPx: Float): Float =
    if (widthPx.isFinite() && widthPx > 0f) paneOffset(raw, widthPx) / widthPx else 0f

@Stable
internal class PaneDrawerState(initiallyOpen: Boolean) {
    val anchored = AnchoredDraggableState(if (initiallyOpen) PaneStop.Open else PaneStop.Closed)

    val interactions = MutableInteractionSource()

    /** 手指是否正拖着抽屉。只在快照流和小范围的组合里读，拖动起止不让整个容器重组。 */
    var dragging by mutableStateOf(false)
        private set

    val revealed by derivedStateOf {
        val d = anchored.offset
        if (d.isNaN()) anchored.currentValue == PaneStop.Open else d > PaneRestTolerancePx
    }

    private val widthPx: Float
        get() = anchored.anchors.positionOf(PaneStop.Open)

    /** 当前打开进度 `[0f, 1f]`，只在布局或绘制阶段读；锚点尚未测量时按初始停靠点回落。 */
    fun progress(): Float {
        val d = anchored.offset
        if (d.isNaN()) return if (anchored.currentValue == PaneStop.Open) 1f else 0f
        return paneProgress(d, widthPx)
    }

    /** 按侧栏宽更新停靠点；宽度没变时不动。宽度变了且没在动画中时，直接吸附到新宽度上同一个停靠点。 */
    fun updateWidth(widthPx: Int) {
        val current = Snapshot.withoutReadObservation { anchored.anchors.positionOf(PaneStop.Open) }
        if (current == widthPx.toFloat()) return
        val anchors = DraggableAnchors {
            PaneStop.Closed at 0f
            PaneStop.Open at widthPx.toFloat()
        }
        anchored.updateAnchors(anchors, Snapshot.withoutReadObservation { anchored.targetValue })
    }

    /**
     * 没停在 [stop] 上时用归位动画移过去。[takeOver] 为假时，中途被拖动打断，这次协程以取消结束；为真时（拖动已被禁用）优先级高于拖动和松手后的甩动，
     * 会打断还在进行的拖动，自己不会被它们打断，保证归位到 [stop]。
     */
    suspend fun settleTo(stop: PaneStop, takeOver: Boolean = false) {
        val d = anchored.offset
        val target = anchored.anchors.positionOf(stop)
        if (!d.isFinite() || !target.isFinite()) return
        val resting =
            anchored.targetValue == stop &&
                anchored.settledValue == stop &&
                abs(d - target) < PaneRestTolerancePx
        if (resting) return
        val priority = if (takeOver) MutatePriority.PreventUserInput else MutatePriority.Default
        anchored.anchoredDrag(stop, priority) { anchors, latest ->
            val to = anchors.positionOf(latest)
            val from = anchored.offset.let { if (it.isNaN()) 0f else it }
            if (to.isFinite() && from != to) {
                animate(from, to, anchored.lastVelocity, PaneSettleSpec) { value, velocity ->
                    dragTo(value, velocity)
                }
            }
        }
    }

    /** 预测性返回手势拖曳：把抽屉从展开位平滑向左推回，保持暗幕、圆角与位移同步联动。 */
    suspend fun scrubBack(progress: Float) {
        val p = progress.coerceIn(0f, 1f)
        val openPos = anchored.anchors.positionOf(PaneStop.Open)
        if (!openPos.isFinite() || openPos <= 0f) return
        val target = openPos * (1f - BackScrubFraction * p)
        anchored.anchoredDrag(MutatePriority.UserInput) { _ -> dragTo(target, 0f) }
    }

    /** 预测性返回取消：0x 缩放直接吸附回展开位，其余按 [PaneSettleSpec] 弹簧回弹。 */
    suspend fun settleBackCancel() {
        if (currentMotionScale() <= 0f) {
            val target = anchored.anchors.positionOf(PaneStop.Open)
            if (target.isFinite()) {
                anchored.anchoredDrag(PaneStop.Open, MutatePriority.Default) { _, _ ->
                    dragTo(target, 0f)
                }
            }
        } else {
            settleTo(PaneStop.Open)
        }
    }

    /**
     * 给松手后的甩动包一层：甩动正常放完时把停下的停靠点交给 [onSettled]。甩动跑在停靠拖动的互斥里，被新的拖动或带 takeOver 的 [settleTo]
     * 打断时以取消结束，不报。 不带 takeOver 的归位优先级低于甩动，甩动途中外部改了开合时让位于手势：甩动放完按停下的位置上报，由调用方决定。
     */
    fun trackFling(base: FlingBehavior, onSettled: (PaneStop) -> Unit): FlingBehavior =
        object : FlingBehavior {
            override suspend fun ScrollScope.performFling(initialVelocity: Float): Float {
                val left = with(base) { performFling(initialVelocity) }
                onSettled(anchored.currentValue)
                return left
            }
        }

    suspend fun trackDrags(onEnd: () -> Unit) {
        var active = 0
        interactions.interactions.collect { interaction ->
            when (interaction) {
                is DragInteraction.Start -> active++
                is DragInteraction.Stop,
                is DragInteraction.Cancel -> {
                    active = (active - 1).coerceAtLeast(0)
                    onEnd()
                }
            }
            dragging = active > 0
        }
    }
}

@Composable
internal fun PaneDrawerLayout(
    drawer: PaneDrawerState,
    paneWidthPx: Int,
    paneActive: Boolean = true,
    stageColor: Color,
    dark: Boolean,
    modifier: Modifier,
    pane: @Composable () -> Unit,
    content: @Composable () -> Unit,
) {
    val offsetPx: () -> Float = { paneOffset(drawer.anchored.offset, paneWidthPx.toFloat()) }
    Layout(
        contents =
            listOf(
                {
                    Box(
                        Modifier.fillMaxSize().paneTopSheet(drawer::progress, dark),
                    ) {
                        pane()
                    }
                },
                {
                    Box(Modifier.fillMaxSize()) {
                        content()
                        Box(Modifier.fillMaxSize().paneDimScrim(drawer::progress, dark))
                    }
                },
            ),
        modifier = modifier.paneDimBackdrop(stageColor, offsetPx, drawer::progress, dark),
    ) { (paneMeasurables, contentMeasurables), constraints ->
        drawer.updateWidth(paneWidthPx)
        val width = constraints.maxWidth
        val height = constraints.maxHeight
        val paneConstraints = Constraints.fixed(paneWidthPx, height)
        val contentConstraints = Constraints.fixed(width, height)
        val panes =
            if (paneActive) paneMeasurables.map { it.measure(paneConstraints) } else emptyList()
        val contents = contentMeasurables.map { it.measure(contentConstraints) }
        layout(width, height) {
            val d = offsetPx().roundToInt()
            contents.forEach { it.place(d, 0) }
            if (paneActive) panes.forEach { it.place(d - paneWidthPx, 0) }
        }
    }
}

private val PaneSheetMaxCorner = ZetaCorner.Panel

private val PaneSheetOpenShape: Shape =
    AbsoluteRoundedCornerShape(
        topLeft = 0.dp,
        topRight = PaneSheetMaxCorner,
        bottomRight = PaneSheetMaxCorner,
        bottomLeft = 0.dp,
    )

private val PaneShadowBlur = 14.dp
private val PaneShadowOffsetX = 3.dp
private const val PaneShadowReachFactor = 1.6f
private val PaneShadowStops = floatArrayOf(0f, 0.22f, 0.48f, 0.75f, 1f)

private fun paneShadowColors(maxAlpha: Float): IntArray =
    intArrayOf(
        android.graphics.Color.argb((255 * maxAlpha).roundToInt(), 0, 0, 0),
        android.graphics.Color.argb((255 * maxAlpha * 0.62f).roundToInt(), 0, 0, 0),
        android.graphics.Color.argb((255 * maxAlpha * 0.28f).roundToInt(), 0, 0, 0),
        android.graphics.Color.argb((255 * maxAlpha * 0.08f).roundToInt(), 0, 0, 0),
        android.graphics.Color.TRANSPARENT,
    )

private fun paneCornerShadowColors(edgeColors: IntArray): IntArray =
    intArrayOf(
        edgeColors[0],
        edgeColors[0],
        edgeColors[1],
        edgeColors[2],
        edgeColors[3],
        edgeColors[4],
    )

internal class CachedCornerShadowShader<T>(
    private val cornerColors: IntArray,
    private val spreadPx: Float,
    private val createShader: (outerRadius: Float, colors: IntArray, stops: FloatArray) -> T,
) {
    private val table =
        object : LinkedHashMap<Int, T>(MaxBuckets * 2, 0.75f, true) {
            override fun removeEldestEntry(eldest: MutableMap.MutableEntry<Int, T>?): Boolean =
                size > MaxBuckets
        }

    fun forRadius(radiusPx: Float): T {
        val clamped = radiusPx.coerceAtLeast(0.5f)
        // 按 4px 步进量化圆角阴影渐变半径并做多槽缓存：阴影已叠加强扩散柔化，4px 步进视觉无差别，
        // 同时让抽屉开关全程（0..96px 约 24 个分桶）首次扫过后实现 100% 命中、零 JNI RadialGradient 重建。
        val key = (clamped / BucketStepPx).roundToInt().coerceAtLeast(1)
        table[key]?.let {
            return it
        }
        val quantizedRadius = key * BucketStepPx
        val outerRadius = (quantizedRadius + spreadPx).coerceAtLeast(1f)
        val innerStop = (quantizedRadius / outerRadius).coerceIn(0f, 0.99f)
        val span = 1f - innerStop
        val stops =
            floatArrayOf(
                0f,
                innerStop,
                innerStop + span * PaneShadowStops[1],
                innerStop + span * PaneShadowStops[2],
                innerStop + span * PaneShadowStops[3],
                1f,
            )
        val shader = createShader(outerRadius, cornerColors, stops)
        table[key] = shader
        return shader
    }

    companion object {
        private const val BucketStepPx = 4f
        private const val MaxBuckets = 32

        fun radial(
            cornerColors: IntArray,
            spreadPx: Float,
        ): CachedCornerShadowShader<RadialGradient> =
            CachedCornerShadowShader(cornerColors, spreadPx) { outerRadius, colors, stops ->
                RadialGradient(0f, 0f, outerRadius, colors, stops, Shader.TileMode.CLAMP)
            }
    }
}

private class CachedPaneClipShape {
    private var lastHalfDp: Int = -1
    private var cached: Shape = RectangleShape

    fun forProgress(progress: Float): Shape {
        if (progress <= 0f) return RectangleShape
        if (progress >= 0.999f) return PaneSheetOpenShape
        val radiusDp = PaneSheetMaxCorner.value * progress
        val halfDp = (radiusDp * 2f).roundToInt().coerceAtLeast(1)
        if (halfDp != lastHalfDp) {
            lastHalfDp = halfDp
            val r = (halfDp / 2f).dp
            cached =
                AbsoluteRoundedCornerShape(
                    topLeft = 0.dp,
                    topRight = r,
                    bottomRight = r,
                    bottomLeft = 0.dp,
                )
        }
        return cached
    }
}

private fun paneScrimMaxAlpha(dark: Boolean): Float = if (dark) 0.32f else 0.18f

@Composable
private fun Modifier.paneTopSheet(progress: () -> Float, dark: Boolean): Modifier {
    val clipCache = remember { CachedPaneClipShape() }
    return drawWithCache {
        val reachPx = (PaneShadowBlur.toPx() * PaneShadowReachFactor).coerceAtLeast(1f)
        val offsetXPx = PaneShadowOffsetX.toPx()
        val spread = (offsetXPx + reachPx).coerceAtLeast(1f)
        val maxShadowAlpha = if (dark) 0.42f else 0.16f
        val colors = paneShadowColors(maxShadowAlpha)
        val edgePaint =
            AndroidPaint(AndroidPaint.ANTI_ALIAS_FLAG).apply {
                style = AndroidPaint.Style.FILL
                shader =
                    LinearGradient(0f, 0f, 1f, 0f, colors, PaneShadowStops, Shader.TileMode.CLAMP)
            }
        val cornerCache = CachedCornerShadowShader.radial(paneCornerShadowColors(colors), spread)
        val cornerPaint =
            AndroidPaint(AndroidPaint.ANTI_ALIAS_FLAG).apply {
                style = AndroidPaint.Style.FILL
            }
        onDrawBehind {
            val p = progress()
            if (p <= 0f) return@onDrawBehind
            val r = (PaneSheetMaxCorner.toPx() * p).coerceAtMost(size.height / 2f)
            val shadowAlpha = (255 * p).roundToInt().coerceIn(0, 255)
            val rightEdge = size.width
            val native = drawContext.canvas.nativeCanvas

            val straightTop = r
            val straightBottom = (size.height - r).coerceAtLeast(straightTop)
            edgePaint.alpha = shadowAlpha
            val edgeSave = native.save()
            try {
                native.translate(rightEdge, 0f)
                native.scale(spread, 1f)
                native.drawRect(0f, straightTop, 1f, straightBottom, edgePaint)
            } finally {
                native.restoreToCount(edgeSave)
            }

            if (r > 0.5f) {
                val outerRadius = r + spread
                val cx = rightEdge - r
                val shoulderLeft = (rightEdge - ceil(r)).coerceAtLeast(0f)
                cornerPaint.shader = cornerCache.forRadius(r)
                cornerPaint.alpha = shadowAlpha

                val topSave = native.save()
                try {
                    native.clipRect(shoulderLeft, 0f, rightEdge + spread, straightTop)
                    native.translate(cx, straightTop)
                    native.drawCircle(0f, 0f, outerRadius, cornerPaint)
                } finally {
                    native.restoreToCount(topSave)
                }

                val bottomSave = native.save()
                try {
                    native.clipRect(shoulderLeft, straightBottom, rightEdge + spread, size.height)
                    native.translate(cx, straightBottom)
                    native.drawCircle(0f, 0f, outerRadius, cornerPaint)
                } finally {
                    native.restoreToCount(bottomSave)
                }
            }
        }
    }
        .graphicsLayer {
            val p = progress()
            if (p > 0f) {
                shape = clipCache.forProgress(p)
                clip = true
            } else {
                clip = false
                shape = RectangleShape
            }
        }
}

private fun Modifier.paneDimScrim(progress: () -> Float, dark: Boolean): Modifier = drawWithCache {
    val maxAlpha = paneScrimMaxAlpha(dark)
    onDrawBehind {
        val p = progress()
        if (p > 0f) {
            drawRect(Color.Black, alpha = maxAlpha * p)
        }
    }
}

private fun Modifier.paneDimBackdrop(
    stageBase: Color,
    offsetPx: () -> Float,
    progress: () -> Float,
    dark: Boolean,
): Modifier = drawWithCache {
    val maxAlpha = paneScrimMaxAlpha(dark)
    onDrawBehind {
        val p = progress()
        if (p > 0f) {
            val r = PaneSheetMaxCorner.toPx() * p
            val extent = ceil(r) + 1f
            val d = offsetPx()
            val left = (d - extent).coerceAtLeast(0f)
            val patchW = (d + 1f - left).coerceAtLeast(0f)
            val patchH = extent.coerceAtMost(size.height)
            if (patchW > 0f && patchH > 0f) {
                val color = Color.Black.copy(alpha = maxAlpha * p).compositeOver(stageBase)
                drawRect(color, topLeft = Offset(left, 0f), size = Size(patchW, patchH))
                drawRect(
                    color,
                    topLeft = Offset(left, (size.height - patchH).coerceAtLeast(0f)),
                    size = Size(patchW, patchH),
                )
            }
        }
    }
}
