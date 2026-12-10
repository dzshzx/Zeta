package com.dzshzx.zeta.ui.components.miuix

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
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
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
import androidx.compose.ui.graphics.isSpecified
import androidx.compose.ui.graphics.layer.GraphicsLayer
import androidx.compose.ui.graphics.layer.drawLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.LayoutCoordinates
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
import top.yukonga.miuix.kmp.blur.rememberLayerBackdrop
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults
import top.yukonga.miuix.kmp.material.isRuntimeShaderSupported
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 页面的毛玻璃：页面先录进一张背景图（[LocalPageBackdrop]），顶/底栏默认采用 Miuix 标准渐变色带，
// 栏内玻璃按钮、胶囊、输入浮岛与弹层、对话框、弹出菜单直接采样整页 [LocalPageBackdrop]，避免二次嵌套录制。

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

/** 当前页面录下来的背景，由 [PageBlurHost] 提供，玻璃按钮、输入浮岛、对话框、底部面板与菜单直接用它做采样；毛玻璃关掉时为 null。 */
val LocalPageBackdrop = staticCompositionLocalOf<Backdrop?> { null }

/** 玻璃边栏的圆钮是否处于浮现态（顶栏为真时采样背景呈现实时柔光圆底，为假时绘制静态半透明圆底与光效、不跑背景模糊；底栏或固定条默认恒为真）。 */
val LocalGlassBarFloating = compositionLocalOf { true }

/**
 * 录制范围：把这一块录进页面背景 [backdrop]（[rememberPageBackdrop]）。毛玻璃关掉且未指定 [fallbackColor] 时什么都不做， 指定了
 * [fallbackColor] 时仅画一次实底，避免页面骨架与底层容器重复铺底。
 *
 * [frozen] 为 true 且 [backdrop] 已有同尺寸、同底色的有效录制时，直接把内容画到主屏并跳过重录离屏图层，
 * 断开静止列表内局部动画（如跳点、呼吸）对顶栏/底栏玻璃控件着色器的重算牵连。
 */
fun Modifier.pageBlurSource(
    backdrop: PageLayerBackdrop?,
    frozen: Boolean = false,
    fallbackColor: Color = Color.Unspecified,
): Modifier =
    when {
        backdrop != null -> this then PageBlurSourceElement(backdrop, frozen)
        fallbackColor.isSpecified -> background(fallbackColor)
        else -> this
    }

/**
 * 里面弹出的对话框、底部面板、菜单和玻璃按钮拿 [backdrop] 做采样。可以在录制范围之外（比如顶栏：它的按钮和菜单采样下面的页面）。
 * 同时重置外层可能继承来的面板与边栏上下文（如从输入浮岛打开的全屏看图页），避免独立页面被外层 [OnGlassPanel] 误判为面板内。
 */
@Composable
fun PageBlurHost(backdrop: Backdrop?, content: @Composable () -> Unit) {
    CompositionLocalProvider(
        LocalPageBackdrop provides backdrop,
        LocalOnGlassPanel provides false,
        LocalLiveGlassPanel provides false,
        LocalInGlassTopBar provides false,
        LocalGlassBarFloating provides true,
        content = content,
    )
}

/**
 * 顶/底玻璃边栏内容容器：标记 [LocalInGlassTopBar] 与 [LocalGlassBarFloating]，让栏内按钮与胶囊按边栏柔光玻璃样式呈现并直接采样
 * [LocalPageBackdrop]。
 */
@Composable
fun EdgeBarHost(floating: Boolean = true, content: @Composable () -> Unit) {
    CompositionLocalProvider(
        LocalInGlassTopBar provides true,
        LocalGlassBarFloating provides floating,
        content = content,
    )
}

/** 顶栏渐变色带铺底：从顶边 [surface] 向下渐隐至透明。 */
@Composable
fun Modifier.topBarFallbackScrim(
    surface: Color = MiuixTheme.colorScheme.surface,
    midAlpha: Float = EdgeFallbackMidAlpha,
    edgeAlpha: Float = 1f,
): Modifier = edgeFallbackScrim(surface, midAlpha, edgeAlpha, fromTop = true)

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

/** 底栏渐变色带铺底：对标 Miuix 标准玻璃栏，用轻柔渐变色带托底，无二次离屏合成层。 */
@Composable
fun Modifier.bottomBarSurface(
    surface: Color = MiuixTheme.colorScheme.surface,
    midAlpha: Float = EdgeFallbackMidAlpha,
    edgeAlpha: Float = 1f,
): Modifier = edgeFallbackScrim(surface, midAlpha, edgeAlpha, fromTop = false)

private const val EdgeFallbackMidAlpha = 0.85f

/** 底部渐变色带在导航栏以上的标准高度，与单行玻璃顶栏在状态栏以下的高度对称。 */
val BottomBarBandHeight: Dp = PageTopBarRowHeight + 12.dp

/** 底部浮动操作栏（侧栏底栏、多选操作栏、浏览器底栏等）在安全区内的标准垂直留白。 */
val BottomBarVerticalPadding: Dp = 8.dp

/** 玻璃操作胶囊组的标准高度，与顶栏玻璃圆钮等高。 */
val GlassPillGroupHeight: Dp = GlassTopAppBarDefaults.ButtonSize

/** 玻璃操作胶囊内相邻图标按钮的间距。 */
val GlassPillActionGap: Dp = 4.dp

/** 玻璃操作胶囊两端到 Large 图标按钮外框的留白（使单钮胶囊呈正圆）。 */
val GlassPillEndInset: Dp = (GlassPillGroupHeight - IconButtonSize.Large.box) / 2

/** 柔光玻璃操作胶囊外壳修饰符：统一高度、玻璃表面与禁用穿透触摸拦截。 */
@Composable
fun Modifier.glassActionPillSurface(backdrop: Backdrop? = currentGlassBackdrop()): Modifier =
    this.height(GlassPillGroupHeight).clearGlassCapsule(backdrop).pointerInput(Unit) {
        detectTapGestures {}
    }

/**
 * 柔光玻璃操作胶囊容器：把一组操作按钮装进与 [ClearGlassButton] 同材质、同高光边、同高度的柔光玻璃胶囊里， 默认经 [currentGlassBackdrop]
 * 采样当前页面背景 [LocalPageBackdrop]。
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
fun rememberPageBackdrop(
    parent: PageLayerBackdrop? = null,
    backgroundColor: Color = MiuixTheme.colorScheme.surface,
): PageLayerBackdrop? {
    if (!LocalMiuixBlurEnabled.current || !isRuntimeShaderSupported()) return null
    // 复用 Miuix 的 rememberLayerBackdrop 获取 GraphicsLayer：在需要恢复重建图形资源的设备上，
    // Miuix 会在恢复后返回新 LayerBackdrop 实例，以它为 key 重建 PageLayerBackdrop 自动拿到新图层并强制重录。
    val backing = rememberLayerBackdrop(backgroundColor = backgroundColor)
    val pageBackdrop =
        remember(backing, parent) {
            PageLayerBackdrop(backing.graphicsLayer, backgroundColor, parent)
        }
    SideEffect {
        if (pageBackdrop.backgroundColor != backgroundColor) {
            pageBackdrop.backgroundColor = backgroundColor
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
