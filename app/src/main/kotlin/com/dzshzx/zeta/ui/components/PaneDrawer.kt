package com.dzshzx.zeta.ui.components

import android.graphics.BlurMaskFilter
import android.graphics.Paint as AndroidPaint
import androidx.compose.animation.core.AnimationSpec
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.spring
import androidx.compose.foundation.MutatePriority
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.AnchoredDraggableState
import androidx.compose.foundation.gestures.DraggableAnchors
import androidx.compose.foundation.gestures.FlingBehavior
import androidx.compose.foundation.gestures.ScrollScope
import androidx.compose.foundation.interaction.DragInteraction
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path as ComposePath
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.asAndroidPath
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.min
import com.dzshzx.zeta.ui.components.miuix.AbsoluteSquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.roundToInt
import top.yukonga.miuix.kmp.squircle.SquircleDefaults
import top.yukonga.miuix.kmp.squircle.addSquircleRect

// 聊天页侧栏的推移抽屉：侧栏贴在聊天页左边，两者由同一个横向位移 d 推着走（聊天页左缘在 d，侧栏左缘在 d − 侧栏宽）。
// 这里放几何、停靠状态、摆放和遮罩阴影；返回键、焦点、毛玻璃这些接线在 ConversationSidePaneScaffold.kt。

/** 两个停靠点：收起（d = 0）和打开（d = 侧栏宽）。 */
internal enum class PaneStop {
    Closed,
    Open,
}

private const val PaneWidthFraction = 0.84f

private val PaneMaxWidth = 340.dp

/** 离停靠点不到这么多像素就算停在那里；也是「侧栏露出」的门槛。 */
internal const val PaneRestTolerancePx = 0.5f

/** 侧栏宽：容器宽的 84%，最多 340dp。 */
internal fun paneWidthFor(containerWidth: Dp): Dp =
    min(containerWidth * PaneWidthFraction, PaneMaxWidth)

/** 归位动画：临界阻尼（不回弹）的弹簧。时长随系统动画倍率缩放由 Compose 的帧时钟负责。 */
internal val PaneSettleSpec: AnimationSpec<Float> =
    spring(dampingRatio = 1f, stiffness = 146f, visibilityThreshold = PaneRestTolerancePx)

/** 实际用来摆放的位移：限制在 [0, widthPx]，不是有限数（停靠点还没量出来）时当作 0。 */
internal fun paneOffset(raw: Float, widthPx: Float): Float =
    if (raw.isFinite() && widthPx.isFinite() && widthPx > 0f) raw.coerceIn(0f, widthPx) else 0f

/** 打开进度 0..1；侧栏宽为 0 时为 0。 */
internal fun paneProgress(raw: Float, widthPx: Float): Float =
    if (widthPx.isFinite() && widthPx > 0f) paneOffset(raw, widthPx) / widthPx else 0f

/** 抽屉的状态：停靠拖动的位移、拖动中与否，以及由位移推出的「侧栏露出」。不保存，开合以调用方的 visible 为准。 */
@Stable
internal class PaneDrawerState(initiallyOpen: Boolean) {
    val anchored = AnchoredDraggableState(if (initiallyOpen) PaneStop.Open else PaneStop.Closed)

    val interactions = MutableInteractionSource()

    /** 手指是否正拖着抽屉。只在快照流和小范围的组合里读，拖动起止不让整个容器重组。 */
    var dragging by mutableStateOf(false)
        private set

    /** 侧栏有没有露出来：位移超过 0.5 像素。停靠点还没量出来时按初始停靠点算，首帧就是对的。 */
    val revealed by derivedStateOf {
        val d = anchored.offset
        if (d.isNaN()) anchored.currentValue == PaneStop.Open else d > PaneRestTolerancePx
    }

    private val widthPx: Float
        get() = anchored.anchors.positionOf(PaneStop.Open)

    /** 当前打开进度，只在绘制阶段读。 */
    fun progress(): Float = paneProgress(anchored.offset, widthPx)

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

    /** 跟踪拖动的起止；每次拖动结束（抬手或被取消）调用 [onEnd]。 */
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

/**
 * 摆放并绘制抽屉两个槽位：侧栏固定为「侧栏宽 × 容器高」，聊天页固定铺满容器，两者由同一位移平推；聊天页先摆在下层并独立压暗，侧栏后摆在上层并随进度收右侧圆角与投影，
 * 底层仅在侧栏上下圆角外侧补齐与压暗聊天页同色的角部底板。位移与进度只在摆放与绘制阶段读，拖动和动画时不重新测量、不重组。按物理方向摆放，RTL 下也是侧栏在左。
 */
@Composable
internal fun PaneDrawerLayout(
    drawer: PaneDrawerState,
    paneWidthPx: Int,
    paneColor: Color,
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
                        Modifier.fillMaxSize()
                            .paneTopSheet(drawer::progress, dark)
                            .background(paneColor),
                    ) {
                        pane()
                    }
                },
                {
                    Box(Modifier.fillMaxSize().background(stageColor)) {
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
        val panes = paneMeasurables.map { it.measure(paneConstraints) }
        val contents = contentMeasurables.map { it.measure(contentConstraints) }
        layout(width, height) {
            val d = offsetPx().roundToInt()
            contents.forEach { it.place(d, 0) }
            panes.forEach { it.place(d - paneWidthPx, 0) }
        }
    }
}

/** 抽屉完全展开时侧栏右缘向内收的连续圆角半径。 */
private val PaneSheetMaxCorner = ZetaCorner.Panel

/** 侧栏右缘向外投射阴影的模糊半径与横向偏移。 */
private val PaneShadowBlur = 14.dp
private val PaneShadowOffsetX = 3.dp

/** 聊天页与底层角部底板共用的最深压暗透明度，确保侧栏上下圆角外侧与右侧聊天页颜色一致。 */
private fun paneScrimMaxAlpha(dark: Boolean): Float = if (dark) 0.32f else 0.18f

/** 侧栏在上层时：沿侧栏右缘（含上下向内收圆角）向下方的压暗聊天页投出柔和阴影，并在图形层把侧栏裁成右侧圆角；合上时保持直角不裁切。进度只在绘制与图形层阶段读，不触发重组。 */
private fun Modifier.paneTopSheet(progress: () -> Float, dark: Boolean): Modifier = drawWithCache {
    val blurPx = PaneShadowBlur.toPx().coerceAtLeast(1f)
    val offsetXPx = PaneShadowOffsetX.toPx()
    val paint =
        AndroidPaint(AndroidPaint.ANTI_ALIAS_FLAG).apply {
            style = AndroidPaint.Style.FILL
            maskFilter = BlurMaskFilter(blurPx, BlurMaskFilter.Blur.NORMAL)
        }
    val maxShadowAlpha = if (dark) 0.42f else 0.16f
    val path = ComposePath()
    onDrawBehind {
        val p = progress()
        if (p > 0f) {
            val r = PaneSheetMaxCorner.toPx() * p
            val shoulder = ceil(SquircleDefaults.Extension * r)
            paint.color =
                android.graphics.Color.argb((255 * maxShadowAlpha * p).roundToInt(), 0, 0, 0)
            // 左侧被不透明侧栏完全盖住，只保留右侧圆角延伸段与两倍模糊半径宽的窄带以减少高斯模糊光栅面积
            val shadowLeft = (size.width - shoulder - blurPx * 2f).coerceAtLeast(0f)
            val shadowWidth = (size.width + offsetXPx - shadowLeft).coerceAtLeast(0f)
            path.rewind()
            path.addSquircleRect(
                width = shadowWidth,
                height = size.height,
                topLeft = 0f,
                topRight = r,
                bottomRight = r,
                bottomLeft = 0f,
            )
            val nativePath = path.asAndroidPath()
            nativePath.offset(shadowLeft, 0f)
            drawContext.canvas.nativeCanvas.drawPath(nativePath, paint)
        }
    }
}
    .graphicsLayer {
        val p = progress()
        if (p > 0f) {
            val radius = PaneSheetMaxCorner * p
            shape =
                AbsoluteSquircleShape(
                    topLeft = 0.dp,
                    topRight = radius,
                    bottomRight = radius,
                    bottomLeft = 0.dp,
                )
            clip = true
        } else {
            clip = false
            shape = RectangleShape
        }
    }

/** 抽屉打开过程中盖在底层聊天页上的纯黑压暗遮罩（单独叶节点绘制，避免每帧使聊天页内容与底色重绘）。进度只在绘制时读。 */
private fun Modifier.paneDimScrim(progress: () -> Float, dark: Boolean): Modifier = drawWithCache {
    val maxAlpha = paneScrimMaxAlpha(dark)
    onDrawBehind {
        val p = progress()
        if (p > 0f) {
            drawRect(Color.Black, alpha = maxAlpha * p)
        }
    }
}

/** 抽屉容器角部底板：仅在侧栏右上/右下圆角外侧补画两小块与压暗聊天页同色的底色，避免全屏重复绘制并消除角部接缝。 */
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
            val extent = ceil(SquircleDefaults.Extension * r) + 1f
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
