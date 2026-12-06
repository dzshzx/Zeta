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
import top.yukonga.miuix.kmp.basic.TopAppBarDefaults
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

// 页面的毛玻璃（HyperOS 4 的玻璃材质，做法照 Eta 的 GlassBackdrop.kt）：页面先录进一张背景图，
// 玻璃顶栏、玻璃对话框、底部面板、菜单再拿它做模糊。各页面骨架（MiuixPageScaffold、聊天页、侧栏容器、浏览器）都经 [rememberPageBackdrop] 接，不各自拼。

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
    }

    internal fun invalidateRecording() {
        hasRecorded = false
        recordedSize = IntSize.Zero
        recordedBackgroundColor = Color.Unspecified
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

/** 是否用毛玻璃。ZetaTheme 按 windowBackdrop 提供：JVM 截图测试里关掉，那里模糊既慢又会错位。 */
val LocalMiuixBlurEnabled = staticCompositionLocalOf { true }

/** 当前页面录下来的背景，由 [PageBlurHost] 提供，页面上弹出的玻璃对话框、底部面板、菜单用它做模糊；毛玻璃关掉时为 null。 */
val LocalPageBackdrop = staticCompositionLocalOf<Backdrop?> { null }

/** 底栏渐进模糊录下的局部背景，专供底栏浮岛和底栏胶囊取样，避免覆写 [LocalPageBackdrop] 影响弹层与菜单。 */
val LocalBottomBarBackdrop = staticCompositionLocalOf<Backdrop?> { null }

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

/** 里面弹出的对话框、底部面板、菜单拿 [backdrop] 做毛玻璃。可以在录制范围之外（比如顶栏：它的菜单模糊下面的页面）。 */
@Composable
fun PageBlurHost(backdrop: Backdrop?, content: @Composable () -> Unit) {
    CompositionLocalProvider(LocalPageBackdrop provides backdrop, content = content)
}

/**
 * 底栏的毛玻璃，[rememberBottomBarGlass] 建：[page] 是页面的背景图，[buttons] 是连这条栏一起录下的画面，栏上的玻璃按钮拿它取样
 * （和玻璃顶栏里的按钮一样，透出来的是压暗、模糊之后的画面，不是原图）。
 */
@Stable
class BottomBarGlass internal constructor(internal val page: Backdrop) {
    internal var coordinates by mutableStateOf<LayoutCoordinates?>(null)
    lateinit var buttons: LayerBackdrop
        internal set
}

/** 建一条底栏的毛玻璃；[page] 取 [LocalPageBackdrop]，毛玻璃关掉时那里是 null，由调用方画替代。 */
@Composable
fun rememberBottomBarGlass(page: Backdrop): BottomBarGlass {
    val glass = remember(page) { BottomBarGlass(page) }
    // 栏只录一遍：屏幕上画这一份，按钮取样的图是「页面背景 + 这一份」，页面背景只垫在录下的图里。
    glass.buttons =
        rememberLayerBackdrop(
            onDrawUnderlay = {
                with(glass.page) {
                    drawBackdrop(
                        this@rememberLayerBackdrop,
                        glass.coordinates?.takeIf { it.isAttached },
                    )
                }
            },
        )
    return glass
}

/**
 * 从屏幕底边往上渐渐淡掉的毛玻璃，没有分明的边，是玻璃顶栏那条渐进模糊倒过来：同样的模糊半径和曲线、不掺底色、同样一层往中间淡掉的压暗（顶栏的数值见 Miuix 的
 * GlassTopAppBar）。铺在录制范围之外的栏后面（铺在里面会模糊到自己）。
 */
@Composable
fun Modifier.bottomBarGlass(
    glass: BottomBarGlass,
    surface: Color = MiuixTheme.colorScheme.surface,
): Modifier = edgeBarGlass(glass = glass, surface = surface, fromTop = false)

/**
 * 从屏幕顶边往下渐渐淡掉的毛玻璃，与 [bottomBarGlass] 镜像对称，供侧栏顶部等非 [PageTopBar] 悬浮头栏铺底，防止滚动列表穿透标题叠字。
 * 必须铺在录制范围之外的独立兄弟背景层上。
 */
@Composable
fun Modifier.topBarGlass(
    glass: BottomBarGlass,
    surface: Color = MiuixTheme.colorScheme.surface,
): Modifier = edgeBarGlass(glass = glass, surface = surface, fromTop = true)

@Composable
private fun Modifier.edgeBarGlass(
    glass: BottomBarGlass,
    surface: Color,
    fromTop: Boolean,
): Modifier {
    val scrim =
        remember(surface, fromTop) {
            val stops =
                if (fromTop) {
                    EdgeScrimStops.asReversed().map { (stop, alpha) ->
                        (1f - stop) to surface.copy(alpha = alpha)
                    }
                } else {
                    EdgeScrimStops.map { (stop, alpha) -> stop to surface.copy(alpha = alpha) }
                }
            Brush.verticalGradient(*stops.toTypedArray())
        }
    val gradient = if (fromTop) TopBarGradient else BottomBarGradient
    return onGloballyPositioned { glass.coordinates = it }
        .layerBackdrop(glass.buttons)
        .progressiveTextureBlur(
            backdrop = glass.page,
            shape = RectangleShape,
            gradient = gradient,
            blurRadius = GlassTopAppBarDefaults.ProgressiveBlurRadius.value,
        )
        .drawWithContent {
            drawContent()
            drawRect(scrim)
        }
}

private val EdgeScrimStops =
    listOf(
        0f to 0f,
        0.1f to 0.05f,
        0.25f to 0.16f,
        0.5f to 0.34f,
        0.75f to 0.48f,
        1f to 0.56f,
    )

/** 和玻璃顶栏同一条曲线，方向朝上。 */
private val BottomBarGradient = ProgressiveBlur.Bottom.copy(curve = 0.6f)

/** 和玻璃顶栏同一条曲线，方向朝下。 */
private val TopBarGradient = ProgressiveBlur.Top.copy(curve = 0.6f)

/** 底部渐变毛玻璃在导航栏以上的高度，和玻璃顶栏在状态栏以下的高度对称：小顶栏高度加往下淡出的那一截。 */
val BottomBarBandHeight: Dp =
    TopAppBarDefaults.CollapsedHeight + GlassTopAppBarDefaults.BandOverhang

/** 玻璃操作胶囊组的标准高度，与顶栏玻璃圆钮等高。 */
val GlassPillGroupHeight: Dp = GlassTopAppBarDefaults.ButtonSize

/**
 * 透明液态玻璃操作胶囊容器：把一组操作按钮装进与 [ClearGlassButton] 同材质、同高光边、同高度的透明玻璃胶囊里。 默认取
 * [LocalPageBackdrop]；放在底栏渐变毛玻璃上时传入 [BottomBarGlass.buttons]。
 */
@Composable
fun GlassActionPillGroup(
    modifier: Modifier = Modifier,
    backdrop: Backdrop? = currentGlassBackdrop(),
    outSidePadding: PaddingValues = PaddingValues(0.dp),
    content: @Composable RowScope.() -> Unit,
) {
    val endInset = (GlassPillGroupHeight - IconButtonSize.Large.box) / 2
    Row(
        modifier =
            modifier
                .padding(outSidePadding)
                .height(GlassPillGroupHeight)
                .clearGlassCapsule(backdrop)
                .pointerInput(Unit) { detectTapGestures {} }
                .padding(horizontal = endInset),
        horizontalArrangement = Arrangement.spacedBy(4.dp),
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
fun rememberPageBackdrop(): PageLayerBackdrop? {
    if (!LocalMiuixBlurEnabled.current || !isRuntimeShaderSupported()) return null
    val background = MiuixTheme.colorScheme.surface
    // 复用 Miuix 的 rememberLayerBackdrop 获取 GraphicsLayer：在需要恢复重建图形资源的设备上，
    // Miuix 会在恢复后返回新 LayerBackdrop 实例，以它为 key 重建 PageLayerBackdrop 自动拿到新图层并强制重录。
    val backing = rememberLayerBackdrop(backgroundColor = background)
    val pageBackdrop = remember(backing) { PageLayerBackdrop(backing.graphicsLayer, background) }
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

    private val lifecycleObserver = LifecycleEventObserver { _, event ->
        when (event) {
            Lifecycle.Event.ON_PAUSE,
            Lifecycle.Event.ON_STOP -> paused = true
            Lifecycle.Event.ON_RESUME ->
                if (paused) {
                    paused = false
                    backdrop.invalidateRecording()
                    invalidateDraw()
                }
            else -> Unit
        }
    }

    override fun onAttach() {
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
            backdrop = newBackdrop
            backdrop.layerCoordinates = coordinates?.takeIf { it.isAttached }
            backdrop.invalidateRecording()
            frozen = newFrozen
            invalidateDraw()
            return
        }
        val wasFrozen = frozen
        frozen = newFrozen
        if (wasFrozen && !newFrozen) {
            invalidateDraw()
        } else if (!wasFrozen && newFrozen && !backdrop.hasRecorded) {
            invalidateDraw()
        }
    }

    override fun ContentDrawScope.draw() {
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
            this@draw.drawContent()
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
                invalidateDraw()
            }
        }
    }

    override fun onDetach() {
        observedLifecycle?.removeObserver(lifecycleObserver)
        observedLifecycle = null
        paused = false
        if (backdrop.layerCoordinates === coordinates) backdrop.layerCoordinates = null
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
