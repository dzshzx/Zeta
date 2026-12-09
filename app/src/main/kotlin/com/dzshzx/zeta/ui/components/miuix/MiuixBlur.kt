package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.geometry.isSpecified
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.DefaultCameraDistance
import androidx.compose.ui.graphics.DefaultShadowColor
import androidx.compose.ui.graphics.GraphicsLayerScope
import androidx.compose.ui.graphics.Matrix
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.RenderEffect
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.drawscope.ContentDrawScope
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.DrawTransform
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.isSpecified
import androidx.compose.ui.graphics.layer.GraphicsLayer
import androidx.compose.ui.graphics.layer.drawLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.node.CompositionLocalConsumerModifierNode
import androidx.compose.ui.node.DrawModifierNode
import androidx.compose.ui.node.GlobalPositionAwareModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.currentValueOf
import androidx.compose.ui.node.invalidateDraw
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.toIntSize
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.sin
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.blur.BackdropEffectScope
import top.yukonga.miuix.kmp.blur.LayerBackdrop
import top.yukonga.miuix.kmp.blur.ProgressiveBlur
import top.yukonga.miuix.kmp.blur.layerBackdrop
import top.yukonga.miuix.kmp.blur.progressiveTextureBlur
import top.yukonga.miuix.kmp.blur.rememberLayerBackdrop
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults
import top.yukonga.miuix.kmp.material.isRuntimeShaderSupported
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 页面的毛玻璃：页面先录进一张背景图（[LocalPageBackdrop]），顶/底栏再按统一渐进模糊引擎合成局部背景（[LocalEdgeBarBackdrop]）
// 下发给栏内玻璃控件串联采样；弹层、对话框与弹出菜单始终采样整页 [LocalPageBackdrop]。

/**
 * 页面背景图：把页面内容录进 [graphicsLayer]，供玻璃顶栏、底栏与弹层取样。
 *
 * 与 [pageBlurSource] 配合支持静止冻结：正常态每帧单次录制；冻结态直接把内容画到主屏并复用已录好的离屏图层， 同时保持 [backdropCoordinates]
 * 实时有效，在恢复前台、深浅色切换、尺寸变化或图形资源重置时自动重录有效帧。
 */
@Stable
class PageLayerBackdrop
internal constructor(
    internal val graphicsLayer: GraphicsLayer,
    initialBackgroundColor: Color = Color.Unspecified,
    private val parent: PageLayerBackdrop? = null,
) : Backdrop {
    override val isCoordinatesDependent: Boolean = true

    internal var backgroundColor: Color by mutableStateOf(initialBackgroundColor)

    internal var layerCoordinates: LayoutCoordinates? by mutableStateOf(null)

    override val backdropCoordinates: LayoutCoordinates?
        get() = layerCoordinates?.takeIf { it.isAttached }

    override var offsetResidualX: Float = 0f
        internal set

    override var offsetResidualY: Float = 0f
        internal set

    internal var hasRecorded: Boolean = false
        private set

    internal var recordedSize: IntSize = IntSize.Zero
        private set

    internal var recordedBackgroundColor: Color = Color.Unspecified
        private set

    internal var recordCount: Int = 0
        private set

    private var inverseLayerScope: BackdropInverseLayerScope? = null

    private val drawSources = LinkedHashMap<() -> Unit, Boolean>()

    internal val isFrozen: Boolean
        get() = drawSources.values.any { it }

    internal fun registerSource(requestDraw: () -> Unit, frozen: Boolean) {
        drawSources[requestDraw] = frozen
    }

    internal fun unregisterSource(requestDraw: () -> Unit) {
        drawSources.remove(requestDraw)
    }

    internal fun hasValidRecording(size: IntSize, background: Color): Boolean =
        hasRecorded &&
            size.width > 0 &&
            size.height > 0 &&
            recordedSize == size &&
            recordedBackgroundColor == background

    internal fun markRecorded(size: IntSize, background: Color) {
        hasRecorded = size.width > 0 && size.height > 0
        recordedSize = size
        recordedBackgroundColor = background
        recordCount++
        // 子背景重录代表子区域发生真实视觉更新；若外层整窗背景正处于冻结态，同步使其失效以保证整屏弹层采到最新画面
        if (hasRecorded && parent != null && parent.isFrozen && parent.hasRecorded) {
            parent.invalidateRecording()
        }
    }

    internal fun invalidateRecording() {
        hasRecorded = false
        recordedSize = IntSize.Zero
        recordedBackgroundColor = Color.Unspecified
        drawSources.keys.forEach { it() }
    }

    override fun DrawScope.drawBackdrop(
        density: Density,
        coordinates: LayoutCoordinates?,
        layerBlock: (GraphicsLayerScope.() -> Unit)?,
        downscaleFactor: Float,
    ) {
        val targetCoords = coordinates ?: return
        val sourceCoords = layerCoordinates?.takeIf { it.isAttached } ?: return
        val offset =
            try {
                sourceCoords.localPositionOf(targetCoords)
            } catch (_: Exception) {
                targetCoords.positionInWindow() - sourceCoords.positionInWindow()
            }
        val consumerSize = (density as? BackdropEffectScope)?.size ?: size
        withTransform(
            {
                if (layerBlock != null) {
                    val scope =
                        inverseLayerScope?.apply { reset() }
                            ?: BackdropInverseLayerScope().also { inverseLayerScope = it }
                    with(scope) { inverseTransform(density, consumerSize, layerBlock) }
                }
                offsetResidualX = 0f
                offsetResidualY = 0f
                if (downscaleFactor > 1f) {
                    val inv = 1f / downscaleFactor
                    translate(-offset.x * inv, -offset.y * inv)
                    scale(inv, inv, Offset.Zero)
                } else {
                    translate(-offset.x, -offset.y)
                }
            },
        ) {
            drawLayer(graphicsLayer)
        }
    }
}

/** 是否用毛玻璃。ZetaTheme 按 windowBackdrop 提供，截图测试默认开启；悬浮窗与非截图的行为单元测试按需关闭。 */
val LocalMiuixBlurEnabled = staticCompositionLocalOf { true }

/** 当前页面录下来的背景，由 [PageBlurHost] 提供，页面上弹出的玻璃对话框、底部面板、菜单用它做模糊；毛玻璃关掉时为 null。 */
val LocalPageBackdrop = staticCompositionLocalOf<Backdrop?> { null }

/** 顶/底栏渐进模糊录下的局部背景，专供栏内玻璃圆钮、胶囊与输入浮岛串联取样，避免覆写 [LocalPageBackdrop] 影响弹层与菜单。 */
val LocalEdgeBarBackdrop = staticCompositionLocalOf<Backdrop?> { null }

/**
 * 录制范围：把这一块录进页面背景 [backdrop]（[rememberPageBackdrop]）。毛玻璃关掉时什么都不做。
 *
 * [frozen] 为 true 且 [backdrop] 已有同尺寸、同底色的有效录制时，直接把内容画到主屏并跳过重录离屏图层，
 * 断开静止列表内局部动画（如跳点、呼吸）对顶栏/底栏毛玻璃与液态玻璃着色器的重算牵连。
 */
fun Modifier.pageBlurSource(
    backdrop: PageLayerBackdrop?,
    frozen: Boolean = false,
): Modifier = backdrop?.let { this then PageBlurSourceElement(it, frozen) } ?: this

/**
 * 里面弹出的对话框、底部面板、菜单拿 [backdrop] 做毛玻璃。可以在录制范围之外（比如顶栏：它的菜单模糊下面的页面）。
 * 同时重置外层可能继承来的面板与边栏上下文（如从输入浮岛打开的全屏看图页），避免独立页面被外层 [OnGlassPanel] 误判为面板内。
 */
@Composable
fun PageBlurHost(backdrop: Backdrop?, content: @Composable () -> Unit) {
    CompositionLocalProvider(
        LocalPageBackdrop provides backdrop,
        LocalOnGlassPanel provides false,
        LocalInGlassTopBar provides false,
        LocalEdgeBarBackdrop provides null,
        content = content,
    )
}

/** 顶/底玻璃边栏内容容器：统一下发 [LocalInGlassTopBar] 与边栏合成背景 [LocalEdgeBarBackdrop]，避免各边栏漏下发导致玻璃控件退化。 */
@Composable
fun EdgeBarBackdropHost(
    edgeBackdrop: Backdrop?,
    inGlassBar: Boolean = true,
    content: @Composable () -> Unit,
) {
    CompositionLocalProvider(
        LocalInGlassTopBar provides inGlassBar,
        LocalEdgeBarBackdrop provides edgeBackdrop,
        content = content,
    )
}

/** 弹层、对话框里的内容不在任何边栏里：一次清掉 [LocalInGlassTopBar] 和 [LocalEdgeBarBackdrop]，从顶栏或底栏里弹出时不继承栏内的玻璃样式与背景。 */
@Composable
fun OutsideEdgeBar(content: @Composable () -> Unit) =
    EdgeBarBackdropHost(edgeBackdrop = null, inGlassBar = false, content = content)

/** 边栏背景层在窗口中的位置与尺寸值快照：用于检测 `NodeCoordinator` 引用未变但位置或高度变化的情形。 */
internal data class EdgeBarBounds(
    val positionInWindow: Offset,
    val size: IntSize,
) {
    companion object {
        val Zero = EdgeBarBounds(Offset.Zero, IntSize.Zero)
    }
}

/** 边栏跨图形资源重建复用的定位与几何状态：避免 `page` 或 `layer` 换新实例而布局未变时坐标丢回 null。 */
@Stable
internal class EdgeBarGeometry {
    var coordinates by mutableStateOf<LayoutCoordinates?>(null)
    var bounds by mutableStateOf(EdgeBarBounds.Zero)

    fun updateCoordinates(coords: LayoutCoordinates) {
        coordinates = coords
        if (coords.isAttached) {
            val pos = coords.positionInWindow()
            val size = coords.size
            if (bounds.positionInWindow != pos || bounds.size != size) {
                bounds = EdgeBarBounds(pos, size)
            }
        }
    }
}

/**
 * 顶/底边栏的毛玻璃状态，由 [rememberEdgeBarGlass] 创建：[page] 是页面背景图，[buttons] 是「页面背景 + 本栏渐进模糊与蒙版」
 * 合成后的局部背景，栏内所有玻璃控件一律拿它串联取样，保证物理因果一致。
 */
@Stable
class EdgeBarGlass
internal constructor(
    internal val page: Backdrop,
    internal val geometry: EdgeBarGeometry,
    internal val layer: LayerBackdrop,
    val buttons: Backdrop,
) {
    internal val bounds: EdgeBarBounds
        get() = geometry.bounds
}

@Stable
private class EdgeBarButtonsBackdrop(
    private val geometry: EdgeBarGeometry,
    private val delegate: LayerBackdrop,
) : Backdrop by delegate {
    override fun DrawScope.drawBackdrop(
        density: Density,
        coordinates: LayoutCoordinates?,
        layerBlock: (GraphicsLayerScope.() -> Unit)?,
        downscaleFactor: Float,
    ) {
        // 读取边栏几何值状态：底栏上方浮条收起导致边栏缩高、贴底浮岛自身窗口坐标未变时，
        // 通过该状态失效通知栏内玻璃面板重录相对偏移，避免旧偏移采样到变矮后的图层外透明区域。
        geometry.bounds
        with(delegate) { drawBackdrop(density, coordinates, layerBlock, downscaleFactor) }
    }
}

/** 创建一条顶/底边栏的毛玻璃状态；[page] 取 [LocalPageBackdrop]，毛玻璃关闭时由调用方画替代底色。 */
@Composable
fun rememberEdgeBarGlass(page: Backdrop): EdgeBarGlass {
    val geometry = remember { EdgeBarGeometry() }
    // 栏只录一遍：屏幕上画这一份，栏内玻璃取样的图是「页面背景 + 这一份」，页面背景只垫在录下的图里。
    val layer =
        rememberLayerBackdrop(
            onDrawUnderlay = {
                val target =
                    geometry.coordinates?.takeIf { it.isAttached } ?: return@rememberLayerBackdrop
                geometry.bounds
                with(page) { drawBackdrop(this@rememberLayerBackdrop, target) }
            },
        )
    return remember(page, layer, geometry) {
        EdgeBarGlass(
            page = page,
            geometry = geometry,
            layer = layer,
            buttons = EdgeBarButtonsBackdrop(geometry, layer),
        )
    }
}

/** 从屏幕底边往上渐渐淡掉的轻柔毛玻璃，供聊天底栏、侧栏底栏、普通页底栏、浏览器与看图底栏铺底。 必须铺在录制范围之外的独立兄弟背景层上（铺在子内容父层会自采样死循环）。 */
@Composable
fun Modifier.bottomBarGlass(
    glass: EdgeBarGlass,
    surface: Color = MiuixTheme.colorScheme.surface,
    visible: Boolean = true,
): Modifier = edgeBarGlass(glass = glass, surface = surface, fromTop = false, visible = visible)

/** 从屏幕顶边往下渐渐淡掉的轻柔毛玻璃，供 [PageTopBar] 与侧栏首行顶栏共用铺底。 必须铺在录制范围之外的独立兄弟背景层上。 */
@Composable
fun Modifier.topBarGlass(
    glass: EdgeBarGlass,
    surface: Color = MiuixTheme.colorScheme.surface,
    visible: Boolean = true,
    startFraction: Float = 0f,
    thickScrim: Boolean = true,
): Modifier =
    edgeBarGlass(
        glass = glass,
        surface = surface,
        fromTop = true,
        visible = visible,
        startFraction = startFraction,
        thickScrim = thickScrim,
    )

/** 顶栏无毛玻璃时的降级渐隐铺底：从顶边 [surface] 向下渐隐至透明。 */
@Composable
fun Modifier.topBarFallbackScrim(
    surface: Color = MiuixTheme.colorScheme.surface,
    midAlpha: Float = EdgeFallbackMidAlpha,
    edgeAlpha: Float = 1f,
): Modifier = edgeFallbackScrim(surface, midAlpha, edgeAlpha, fromTop = true)

/** 底栏无毛玻璃时的降级渐隐铺底：从透明向下渐隐至底边 [surface]（深色看图底栏等可按需覆盖透明度）。 */
@Composable
fun Modifier.bottomBarFallbackScrim(
    surface: Color = MiuixTheme.colorScheme.surface,
    midAlpha: Float = EdgeFallbackMidAlpha,
    edgeAlpha: Float = 1f,
): Modifier = edgeFallbackScrim(surface, midAlpha, edgeAlpha, fromTop = false)

@Composable
private fun Modifier.edgeFallbackScrim(
    surface: Color,
    midAlpha: Float,
    edgeAlpha: Float,
    fromTop: Boolean,
): Modifier {
    val brush =
        remember(surface, midAlpha, edgeAlpha, fromTop) {
            val colors =
                if (fromTop) {
                    listOf(
                        surface.copy(alpha = edgeAlpha),
                        surface.copy(alpha = midAlpha),
                        Color.Transparent,
                    )
                } else {
                    listOf(
                        Color.Transparent,
                        surface.copy(alpha = midAlpha),
                        surface.copy(alpha = edgeAlpha),
                    )
                }
            Brush.verticalGradient(colors)
        }
    return background(brush)
}

/** 底栏背景铺底：有 [glass] 且 [blurEnabled] 时铺渐进毛玻璃，否则按需退回 [bottomBarFallbackScrim]。 */
@Composable
fun Modifier.bottomBarSurface(
    glass: EdgeBarGlass?,
    surface: Color = MiuixTheme.colorScheme.surface,
    visible: Boolean = true,
    blurEnabled: Boolean = true,
    fallbackMidAlpha: Float = EdgeFallbackMidAlpha,
    fallbackEdgeAlpha: Float = 1f,
): Modifier =
    when {
        glass != null && blurEnabled -> bottomBarGlass(glass, surface, visible = visible)
        visible -> bottomBarFallbackScrim(surface, fallbackMidAlpha, fallbackEdgeAlpha)
        else -> this
    }

private const val EdgeFallbackMidAlpha = 0.85f

@Composable
private fun Modifier.edgeBarGlass(
    glass: EdgeBarGlass,
    surface: Color,
    fromTop: Boolean,
    visible: Boolean,
    startFraction: Float = 0f,
    thickScrim: Boolean = false,
): Modifier {
    val alphaState =
        animateFloatAsState(
            targetValue = if (visible) 1f else 0f,
            animationSpec = tween(EdgeBarFadeMillis),
            label = "edge-bar-blur",
        )
    val blurActive by
        remember(alphaState) { derivedStateOf { alphaState.value > EdgeBarActiveAlphaThreshold } }
    val scrim =
        remember(surface, fromTop, thickScrim) {
            val stops =
                when {
                    fromTop && thickScrim ->
                        TopBarScrimStops.map { (stop, a) -> stop to surface.copy(alpha = a) }
                    fromTop ->
                        EdgeScrimStops.asReversed().map { (stop, a) ->
                            (1f - stop) to surface.copy(alpha = a)
                        }
                    else -> EdgeScrimStops.map { (stop, a) -> stop to surface.copy(alpha = a) }
                }
            Brush.verticalGradient(*stops.toTypedArray())
        }
    val gradient =
        remember(fromTop, startFraction, thickScrim) {
            when {
                !fromTop -> BottomBarGradient
                thickScrim && startFraction <= TopBarBlurStartFraction -> TopBarThickGradient
                startFraction > 0f -> TopBarGradient.copy(startFraction = startFraction)
                else -> TopBarGradient
            }
        }
    return onGloballyPositioned(glass.geometry::updateCoordinates)
        .layerBackdrop(glass.layer)
        .graphicsLayer { alpha = alphaState.value }
        .progressiveTextureBlur(
            backdrop = glass.page,
            shape = RectangleShape,
            gradient = gradient,
            blurRadius = EdgeBarBlurRadius.value,
            enabled = blurActive,
        )
        .drawWithContent {
            if (!blurActive) return@drawWithContent
            drawContent()
            drawRect(scrim)
        }
}

private const val EdgeBarFadeMillis = 180
private const val EdgeBarActiveAlphaThreshold = 0.005f

/** 全应用顶/底边栏统一的克制轻模糊峰值半径：兼顾标题遮蔽、柔顺边界与玻璃按钮通透折射感。 */
val EdgeBarBlurRadius: Dp = 16.dp

/** 顶栏按钮下沿向下微探的柔和尾迹高度：托住副标题防叠字，同时不波及下方正常正文。 */
val TopBarBlurOverhang: Dp = 12.dp

/** 顶栏紧凑高蒙版（从顶边 90% 上厚下薄过渡到下沿 0%）：在不拉长顶栏高度、不侵占下方正文的前提下托住标题与副标题，防止滚动正文叠字。 */
private val TopBarScrimStops =
    listOf(
        0f to 0.90f,
        0.45f to 0.78f,
        0.72f to 0.52f,
        0.90f to 0.18f,
        1f to 0f,
    )

/** 顶栏渐进模糊的顶部平台期起点：让标题与副标题落在较饱满的模糊带内，下沿再平滑收束。 */
private const val TopBarBlurStartFraction = 0.28f

/** 底栏清晰端拉平缓出、屏幕边缘上限 34% 的表面色蒙版：避免清晰边界折点硬切，也避免栏内玻璃二次叠白。 */
private val EdgeScrimStops =
    listOf(
        0f to 0f,
        0.16f to 0.015f,
        0.34f to 0.06f,
        0.55f to 0.14f,
        0.78f to 0.25f,
        1f to 0.34f,
    )

/** 渐进模糊衰减曲线（较平缓的 0.5 幂次配合 16dp 轻半径压低清晰端斜率）。 */
private val BottomBarGradient = ProgressiveBlur.Bottom.copy(curve = 0.5f)
private val TopBarGradient = ProgressiveBlur.Top.copy(curve = 0.5f)
private val TopBarThickGradient = TopBarGradient.copy(startFraction = TopBarBlurStartFraction)

/** 底部渐变毛玻璃在导航栏以上的标准高度，与单行玻璃顶栏在状态栏以下的高度对称。 */
val BottomBarBandHeight: Dp = PageTopBarRowHeight + TopBarBlurOverhang

/** 底部浮动操作栏（侧栏底栏、多选操作栏、浏览器底栏等）在安全区内的标准垂直留白。 */
val BottomBarVerticalPadding: Dp = 8.dp

/** 玻璃操作胶囊组的标准高度，与顶栏玻璃圆钮等高。 */
val GlassPillGroupHeight: Dp = GlassTopAppBarDefaults.ButtonSize

/** 玻璃操作胶囊内相邻图标按钮的间距。 */
val GlassPillActionGap: Dp = 4.dp

/** 玻璃操作胶囊两端到 Large 图标按钮外框的留白（使单钮胶囊呈正圆）。 */
val GlassPillEndInset: Dp = (GlassPillGroupHeight - IconButtonSize.Large.box) / 2

/** 透明液态玻璃操作胶囊外壳修饰符：统一高度、玻璃表面与禁用穿透触摸拦截。 */
@Composable
fun Modifier.glassActionPillSurface(backdrop: Backdrop? = currentGlassBackdrop()): Modifier =
    this.height(GlassPillGroupHeight).clearGlassCapsule(backdrop).pointerInput(Unit) {
        detectTapGestures {}
    }

/**
 * 透明液态玻璃操作胶囊容器：把一组操作按钮装进与 [ClearGlassButton] 同材质、同高光边、同高度的透明玻璃胶囊里。 默认经 [currentGlassBackdrop]
 * 优先取边栏合成背景 [LocalEdgeBarBackdrop]，脱离边栏时回退 [LocalPageBackdrop]。
 */
@Composable
fun GlassActionPillGroup(
    modifier: Modifier = Modifier,
    backdrop: Backdrop? = currentGlassBackdrop(),
    outSidePadding: PaddingValues = PaddingValues(0.dp),
    content: @Composable RowScope.() -> Unit,
) {
    Row(
        modifier =
            modifier
                .padding(outSidePadding)
                .glassActionPillSurface(backdrop)
                .padding(horizontal = GlassPillEndInset),
        horizontalArrangement = Arrangement.spacedBy(GlassPillActionGap),
        verticalAlignment = Alignment.CenterVertically,
        content = content,
    )
}

/**
 * 一页的毛玻璃：把页面录在窗口底色上的背景图，玻璃顶栏和页面上弹出的东西都用它；毛玻璃关掉或系统不支持运行时着色器时为 null。
 *
 * 录制范围只录一遍，屏幕上显示的就是录下的这一层，底色也会先涂在屏幕上；各调用方的录制范围下面本来就是不透明的同一底色，所以看不出区别。页面骨架这样接：
 *
 * ```
 * val pageBackdrop = rememberPageBackdrop()
 * Scaffold(topBar = { 顶栏(pageBackdrop) }) {
 *     Box(Modifier.pageBlurSource(pageBackdrop)) { PageBlurHost(pageBackdrop) { 内容 } }
 * }
 * ```
 */
@Composable
fun rememberPageBackdrop(parent: PageLayerBackdrop? = null): PageLayerBackdrop? {
    if (!LocalMiuixBlurEnabled.current || !isRuntimeShaderSupported()) return null
    val background = MiuixTheme.colorScheme.surface
    // 复用 Miuix 的 rememberLayerBackdrop 获取 GraphicsLayer：在需要恢复重建图形资源的设备上，
    // Miuix 会在恢复后返回新 LayerBackdrop 实例，以它为 key 重建 PageLayerBackdrop 自动拿到新图层并强制重录。
    val backing = rememberLayerBackdrop(backgroundColor = background)
    val pageBackdrop =
        remember(backing, parent) { PageLayerBackdrop(backing.graphicsLayer, background, parent) }
    SideEffect {
        if (pageBackdrop.backgroundColor != background) {
            pageBackdrop.backgroundColor = background
        }
    }
    return pageBackdrop
}

private class PageBlurSourceElement(
    val backdrop: PageLayerBackdrop,
    val frozen: Boolean,
) : ModifierNodeElement<PageBlurSourceNode>() {
    override fun create(): PageBlurSourceNode = PageBlurSourceNode(backdrop, frozen)

    override fun update(node: PageBlurSourceNode) {
        node.updateState(backdrop, frozen)
    }

    override fun InspectorInfo.inspectableProperties() {
        name = "pageBlurSource"
        properties["backdrop"] = backdrop
        properties["frozen"] = frozen
    }

    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is PageBlurSourceElement) return false
        return backdrop == other.backdrop && frozen == other.frozen
    }

    override fun hashCode(): Int = 31 * backdrop.hashCode() + frozen.hashCode()
}

private class PageBlurSourceNode(
    private var backdrop: PageLayerBackdrop,
    private var frozen: Boolean,
) :
    Modifier.Node(),
    DrawModifierNode,
    GlobalPositionAwareModifierNode,
    CompositionLocalConsumerModifierNode {

    private var coordinates: LayoutCoordinates? = null
    private var lastSize: IntSize = IntSize.Zero
    private var observedLifecycle: Lifecycle? = null
    private var paused: Boolean = false
    private var drawing: Boolean = false
    private var pendingRedraw: Boolean = false
    private val requestDraw: () -> Unit = {
        if (isAttached) {
            if (drawing) pendingRedraw = true else invalidateDraw()
        }
    }

    private val lifecycleObserver = LifecycleEventObserver { _, event ->
        when (event) {
            Lifecycle.Event.ON_PAUSE,
            Lifecycle.Event.ON_STOP -> paused = true
            Lifecycle.Event.ON_RESUME ->
                if (paused) {
                    paused = false
                    backdrop.invalidateRecording()
                }
            else -> Unit
        }
    }

    override fun onAttach() {
        backdrop.registerSource(requestDraw, frozen)
        backdrop.invalidateRecording()
        val lifecycle = currentValueOf(LocalLifecycleOwner).lifecycle
        paused =
            lifecycle.currentState == Lifecycle.State.STARTED ||
                lifecycle.currentState == Lifecycle.State.CREATED
        lifecycle.addObserver(lifecycleObserver)
        observedLifecycle = lifecycle
    }

    fun updateState(newBackdrop: PageLayerBackdrop, newFrozen: Boolean) {
        if (backdrop !== newBackdrop) {
            if (backdrop.layerCoordinates === coordinates) backdrop.layerCoordinates = null
            backdrop.unregisterSource(requestDraw)
            backdrop = newBackdrop
            backdrop.registerSource(requestDraw, newFrozen)
            backdrop.layerCoordinates = coordinates?.takeIf { it.isAttached }
            lastSize = IntSize.Zero
            backdrop.invalidateRecording()
            frozen = newFrozen
            return
        }
        val wasFrozen = frozen
        frozen = newFrozen
        backdrop.registerSource(requestDraw, newFrozen)
        if (wasFrozen && !newFrozen) {
            invalidateDraw()
        } else if (!wasFrozen && newFrozen && !backdrop.hasRecorded) {
            invalidateDraw()
        }
    }

    override fun ContentDrawScope.draw() {
        drawing = true
        pendingRedraw = false
        try {
            drawOrRecord()
        } finally {
            drawing = false
            if (pendingRedraw && isAttached) {
                pendingRedraw = false
                coroutineScope.launch { if (isAttached) invalidateDraw() }
            }
        }
    }

    private fun ContentDrawScope.drawOrRecord() {
        val bg = backdrop.backgroundColor
        val intSize = size.toIntSize()
        if (intSize.width <= 0 || intSize.height <= 0) {
            drawDirect(bg)
            return
        }
        if (frozen && backdrop.hasValidRecording(intSize, bg)) {
            drawDirect(bg)
            return
        }
        val density = drawContext.density
        backdrop.graphicsLayer.record {
            drawContext.density = density
            if (bg.isSpecified) drawRect(bg)
            this@drawOrRecord.drawContent()
        }
        backdrop.markRecorded(intSize, bg)
        drawLayer(backdrop.graphicsLayer)
    }

    private fun ContentDrawScope.drawDirect(bg: Color) {
        if (bg.isSpecified) drawRect(bg)
        drawContent()
    }

    override fun onGloballyPositioned(coordinates: LayoutCoordinates) {
        if (!coordinates.isAttached) return
        this.coordinates = coordinates
        backdrop.layerCoordinates = coordinates
        val newSize = coordinates.size
        if (newSize != lastSize) {
            lastSize = newSize
            if (newSize.width > 0 && newSize.height > 0 && newSize != backdrop.recordedSize) {
                backdrop.invalidateRecording()
            }
        }
    }

    override fun onDetach() {
        observedLifecycle?.removeObserver(lifecycleObserver)
        observedLifecycle = null
        paused = false
        drawing = false
        pendingRedraw = false
        if (backdrop.layerCoordinates === coordinates) backdrop.layerCoordinates = null
        backdrop.unregisterSource(requestDraw)
        coordinates = null
        lastSize = IntSize.Zero
    }
}

/** 采集玻璃组件 `layerBlock` 的缩放与旋转并施加到采样画布的逆变换，保持按压动画时背景对齐。 */
private class BackdropInverseLayerScope : GraphicsLayerScope {
    override var size: Size = Size.Unspecified
    override var density: Float = 1f
    override var fontScale: Float = 1f
    override var scaleX: Float = 1f
    override var scaleY: Float = 1f
    override var alpha: Float = 1f
    override var translationX: Float = 0f
    override var translationY: Float = 0f
    override var shadowElevation: Float = 0f
    override var ambientShadowColor: Color = DefaultShadowColor
    override var spotShadowColor: Color = DefaultShadowColor
    override var rotationX: Float = 0f
    override var rotationY: Float = 0f
    override var rotationZ: Float = 0f
    override var cameraDistance: Float = DefaultCameraDistance
    override var transformOrigin: TransformOrigin = TransformOrigin.Center
    override var shape: Shape = RectangleShape
    override var clip: Boolean = false
    override var renderEffect: RenderEffect? = null
    override var blendMode: BlendMode = BlendMode.SrcOver
    override var colorFilter: ColorFilter? = null
    override var compositingStrategy: CompositingStrategy = CompositingStrategy.Auto

    private var matrix: Matrix? = null

    fun reset() {
        size = Size.Unspecified
        density = 1f
        fontScale = 1f
        scaleX = 1f
        scaleY = 1f
        alpha = 1f
        translationX = 0f
        translationY = 0f
        shadowElevation = 0f
        ambientShadowColor = DefaultShadowColor
        spotShadowColor = DefaultShadowColor
        rotationX = 0f
        rotationY = 0f
        rotationZ = 0f
        cameraDistance = DefaultCameraDistance
        transformOrigin = TransformOrigin.Center
        shape = RectangleShape
        clip = false
        renderEffect = null
        blendMode = BlendMode.SrcOver
        colorFilter = null
        compositingStrategy = CompositingStrategy.Auto
    }

    fun DrawTransform.inverseTransform(
        density: Density,
        consumerSize: Size,
        layerBlock: GraphicsLayerScope.() -> Unit,
    ) {
        this@BackdropInverseLayerScope.size = if (consumerSize.isSpecified) consumerSize else size
        this@BackdropInverseLayerScope.density = density.density
        fontScale = density.fontScale
        layerBlock()
        applyInverseLinearTransform()
    }

    private fun DrawTransform.applyInverseLinearTransform() {
        if (rotationZ == 0f) {
            if (scaleX != 0f && scaleY != 0f) scale(1f / scaleX, 1f / scaleY, Offset.Zero)
            return
        }
        val m = matrix ?: Matrix().also { matrix = it }
        if (m.values.size < 16) return
        val radians = rotationZ * (PI / 180.0)
        val sinZ = sin(radians).toFloat()
        val cosZ = cos(radians).toFloat()
        val a00 = cosZ * scaleX
        val a01 = sinZ * scaleY
        val a10 = -sinZ * scaleX
        val a11 = cosZ * scaleY
        val det = a00 * a11 - a01 * a10
        if (det == 0f) return
        val invDet = 1f / det
        m[0, 0] = a11 * invDet
        m[0, 1] = -a01 * invDet
        m[1, 0] = -a10 * invDet
        m[1, 1] = a00 * invDet
        transform(m)
    }
}
