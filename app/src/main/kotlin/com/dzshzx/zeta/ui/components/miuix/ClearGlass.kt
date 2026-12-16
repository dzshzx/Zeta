package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.InteractionSource
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.PressInteraction
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.CornerSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.State
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.GraphicsLayerScope
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.drawscope.ContentDrawScope
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.takeOrElse
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.node.DrawModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.invalidateDraw
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.tonalFill
import kotlinx.coroutines.Job
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.blur.BackdropEffectScope
import top.yukonga.miuix.kmp.glass.GlassBottomSheetDefaults
import top.yukonga.miuix.kmp.glass.GlassCardDefaults
import top.yukonga.miuix.kmp.glass.GlassPopupDefaults
import top.yukonga.miuix.kmp.glass.GlassPopupVisuals
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults
import top.yukonga.miuix.kmp.glass.glassPanel
import top.yukonga.miuix.kmp.glass.glassPress
import top.yukonga.miuix.kmp.material.EdgeStroke
import top.yukonga.miuix.kmp.material.GlassEdgeStrokes
import top.yukonga.miuix.kmp.material.GlassMaterial
import top.yukonga.miuix.kmp.material.GlassMaterials
import top.yukonga.miuix.kmp.material.GlassShadow
import top.yukonga.miuix.kmp.material.GlassShadows
import top.yukonga.miuix.kmp.material.GlassShape
import top.yukonga.miuix.kmp.material.isRuntimeShaderSupported
import top.yukonga.miuix.kmp.theme.MiuixTheme

object ClearGlass {
    @Composable
    @ReadOnlyComposable
    fun canSampleGlass(backdrop: Backdrop?): Boolean =
        backdrop != null && LocalMiuixBlurEnabled.current && isRuntimeShaderSupported()

    /** 返回可采样的有效背景；不可采样时返回 null 以回退至静态实底填充。 */
    @Composable
    @ReadOnlyComposable
    fun sampleBackdrop(backdrop: Backdrop?): Backdrop? = backdrop?.takeIf {
        LocalMiuixBlurEnabled.current && isRuntimeShaderSupported()
    }

    @Composable
    @ReadOnlyComposable
    fun thinMaterial(): GlassMaterial = GlassMaterials.puredThinGlass(MiuixTheme.colorScheme.isDark)

    @Composable
    @ReadOnlyComposable
    fun floatPanelMaterial(): GlassMaterial =
        GlassMaterials.popupViewGlass(MiuixTheme.colorScheme.isDark)

    @Composable
    @ReadOnlyComposable
    fun smallStroke(): EdgeStroke =
        GlassEdgeStrokes.forTheme(
            isDark = MiuixTheme.colorScheme.isDark,
            light = GlassEdgeStrokes.SmallLight,
            dark = GlassEdgeStrokes.SmallDark,
        )

    @Composable
    @ReadOnlyComposable
    fun middleStroke(): EdgeStroke =
        GlassEdgeStrokes.forTheme(
            isDark = MiuixTheme.colorScheme.isDark,
            light = GlassEdgeStrokes.MiddleLight,
            dark = GlassEdgeStrokes.MiddleDark,
        )

    fun shadow(): GlassShadow = GlassShadows.Regular

    @Composable
    @ReadOnlyComposable
    fun restingCapsuleFill(): Color =
        if (MiuixTheme.colorScheme.isDark) Color(0xA0262626) else Color(0xCCFFFFFF)

    @Composable fun panelMaterial(): GlassMaterial = GlassBottomSheetDefaults.material()

    @Composable @ReadOnlyComposable fun panelFallbackColor(): Color = paneBaseColor()

    /**
     * 玻璃面板内的分组卡片底色：位于玻璃面板内时按外层面板自身是否启用实时柔光（[LocalLiveGlassPanel]，可跨越 `renderInRootScaffold`
     * 保留调用处状态）决定；否则按当前页面背景可采样性决定。开启实时柔光时复用 Miuix `GlassCardDefaults.color()`，无背景、关闭毛玻璃或不支持着色器时改用
     * [paneCardColor]，与 [panelFallbackColor] 保持清晰的深浅层次。
     */
    @Composable
    @ReadOnlyComposable
    fun panelCardColor(): Color {
        val liveGlass =
            if (LocalOnGlassPanel.current) LocalLiveGlassPanel.current
            else canSampleGlass(LocalPageBackdrop.current)
        return if (liveGlass) GlassCardDefaults.color() else paneCardColor()
    }

    /**
     * 弹出菜单外观：直接对齐 Miuix `GlassPopupDefaults.visuals()`（60dp `popupViewGlass` + `Small` 描边 + 柔和投影）。
     */
    @Composable fun popupVisuals(): GlassPopupVisuals = GlassPopupDefaults.visuals()
}

val LocalOnGlassPanel = staticCompositionLocalOf { false }

internal val LocalLiveGlassPanel = staticCompositionLocalOf { false }

/**
 * 玻璃面板容器内部作用域：
 * - 标记 [LocalOnGlassPanel] 为 true，通知内部按钮、输入框与卡片改用面板内样式且禁止二次采样底层背景；
 * - 标记 [LocalLiveGlassPanel] 以继承或传入外层面板自身的实时柔光状态；
 * - 同时清除裸露边栏上下文（[LocalInGlassTopBar]）与浮动标记（[LocalGlassBarFloating]），防止边栏样式泄漏进面板；
 * - 保留 [LocalPageBackdrop]，供面板内弹出的菜单或对话框正常取样整页背景。
 */
@Composable
fun OnGlassPanel(content: @Composable () -> Unit) {
    OnGlassPanel(
        liveGlass =
            LocalLiveGlassPanel.current || ClearGlass.canSampleGlass(LocalPageBackdrop.current),
        content = content,
    )
}

@Composable
internal fun OnGlassPanel(liveGlass: Boolean, content: @Composable () -> Unit) {
    CompositionLocalProvider(
        LocalOnGlassPanel provides true,
        LocalLiveGlassPanel provides liveGlass,
        LocalInGlassTopBar provides false,
        LocalGlassBarFloating provides true,
        content = content,
    )
}

@Composable
@ReadOnlyComposable
internal fun currentGlassBackdrop(): Backdrop? =
    if (LocalOnGlassPanel.current) null else LocalPageBackdrop.current

val CapsuleGlassShape: GlassShape =
    GlassShape(CornerSize(50), CornerSize(50), CornerSize(50), CornerSize(50))

fun clearGlassShape(cornerRadius: Dp): GlassShape = GlassShape(cornerRadius)

/** 按 [GlassShape] 生成与之轮廓重合的 G2 连续圆角 [Shape]，供无着色器回退、内容裁切与描边使用。 */
fun glassOutlineShape(shape: GlassShape): Shape =
    ContinuousRoundedShape(shape.topStart, shape.topEnd, shape.bottomEnd, shape.bottomStart)

private class PreDimmedBackdrop(
    private val backdrop: Backdrop,
    private val scrimColor: State<Color>,
) : Backdrop by backdrop {
    override fun DrawScope.drawBackdrop(
        density: Density,
        coordinates: LayoutCoordinates?,
        layerBlock: (GraphicsLayerScope.() -> Unit)?,
        downscaleFactor: Float,
    ) {
        with(backdrop) {
            drawBackdrop(
                density = density,
                coordinates = coordinates,
                layerBlock = layerBlock,
                downscaleFactor = downscaleFactor,
            )
        }
        val color = scrimColor.value
        if (color.alpha > 0f) {
            val pad = ((density as? BackdropEffectScope)?.padding ?: 0f) / downscaleFactor
            drawRect(
                color = color,
                topLeft = Offset(-pad, -pad),
                size = Size(size.width + pad * 2f, size.height + pad * 2f),
                blendMode = BlendMode.SrcAtop,
            )
        }
    }
}

/**
 * 柔光玻璃表面：取样 [backdrop]（必须录在当前玻璃元素之外），固定走 `shading = false` 降采样模糊管线、官方磨砂叠色、[stroke] 与
 * [shadow]；[backdrop] 为 null、关闭毛玻璃、运行期不支持着色器或处于玻璃面板内（[LocalOnGlassPanel]）时退回
 * [fallback]（未给时用默认按钮填充色），避免玻璃套玻璃穿透外层模糊或漏走回退样式。
 */
@Composable
fun Modifier.clearGlass(
    backdrop: Backdrop?,
    shape: GlassShape,
    edgeShape: Shape? = null,
    material: GlassMaterial = ClearGlass.thinMaterial(),
    stroke: EdgeStroke? = ClearGlass.smallStroke(),
    shadow: GlassShadow? = ClearGlass.shadow(),
    fallback: (@Composable () -> Modifier)? = null,
): Modifier {
    val sampled = if (LocalOnGlassPanel.current) null else ClearGlass.sampleBackdrop(backdrop)
    if (sampled == null) {
        if (fallback != null) return then(fallback())
        val resolvedEdge = edgeShape ?: remember(shape) { glassOutlineShape(shape) }
        return background(GlassTopAppBarDefaults.buttonFill(), resolvedEdge)
    }
    return glassPanel(
        backdrop = sampled,
        shape = shape,
        material = material,
        stroke = stroke,
        shadow = shadow,
        shading = false,
        fallback = null,
    )
}

/**
 * 底部面板柔光玻璃表面：配合宿主 [scrimColor] 对采样背景预压暗后渲染 `dialogGlass` 磨砂叠色与 `Middle` 边缘光效（`shading = false`）；
 * 不可采样或不支持运行时着色器时退回 [fallback]。
 */
@Composable
fun Modifier.clearPanelGlass(
    backdrop: Backdrop?,
    shape: GlassShape,
    fallback: Modifier,
    scrimColor: State<Color>? = null,
    stroke: EdgeStroke? = ClearGlass.middleStroke(),
): Modifier {
    val sampled = ClearGlass.sampleBackdrop(backdrop) ?: return then(fallback)
    val effectiveBackdrop =
        if (scrimColor != null) {
            remember(sampled, scrimColor) { PreDimmedBackdrop(sampled, scrimColor) }
        } else {
            sampled
        }
    return glassPanel(
        backdrop = effectiveBackdrop,
        shape = shape,
        material = ClearGlass.panelMaterial(),
        stroke = stroke,
        shadow = null,
        shading = false,
        fallback = fallback,
    )
}

@Composable
fun Modifier.clearGlassCapsule(
    backdrop: Backdrop?,
    fallbackFill: Color = Color.Unspecified,
): Modifier =
    when {
        LocalOnGlassPanel.current ->
            background(fallbackFill.takeOrElse { MiuixTheme.colorScheme.tonalFill }, CircleShape)
        !ClearGlass.canSampleGlass(backdrop) ->
            restingCapsuleSurface(
                fallbackFill.takeOrElse { GlassTopAppBarDefaults.buttonFill() },
            )
        LocalInGlassTopBar.current && !LocalGlassBarFloating.current ->
            restingCapsuleSurface(
                fallbackFill.takeOrElse { ClearGlass.restingCapsuleFill() },
            )
        else ->
            clearGlass(
                backdrop = backdrop,
                shape = CapsuleGlassShape,
                edgeShape = CircleShape,
            )
    }

@Composable
private fun Modifier.restingCapsuleSurface(fill: Color): Modifier =
    glassPanel(
        backdrop = null,
        shape = CapsuleGlassShape,
        material = ClearGlass.thinMaterial(),
        stroke = ClearGlass.smallStroke(),
        shadow = ClearGlass.shadow(),
        shading = false,
        fallback = Modifier.clip(CircleShape).background(fill, CircleShape),
    )

@OptIn(ExperimentalFoundationApi::class)
@Composable
internal fun Modifier.glassClickable(
    enabled: Boolean,
    onClick: () -> Unit,
    interaction: MutableInteractionSource = remember { MutableInteractionSource() },
    holdDownState: Boolean = false,
    busy: Boolean = false,
    busyLabel: String = "",
    onLongClick: (() -> Unit)? = null,
): Modifier {
    if (!enabled || busy) {
        return disabledButton(active = false, busy = busy, label = busyLabel)
    }
    if (holdDownState) {
        LaunchedEffect(interaction) {
            val press = PressInteraction.Press(Offset.Zero)
            interaction.emit(press)
            try {
                awaitCancellation()
            } finally {
                interaction.tryEmit(PressInteraction.Release(press))
            }
        }
    }
    val click =
        if (onLongClick != null) {
            Modifier.combinedClickable(
                interactionSource = interaction,
                indication = null,
                role = Role.Button,
                onLongClick = onLongClick,
                onClick = onClick,
            )
        } else {
            Modifier.clickable(
                interactionSource = interaction,
                indication = null,
                role = Role.Button,
                onClick = onClick,
            )
        }
    return glassPress(interaction).then(click)
}

@Composable
fun ClearGlassButton(
    onClick: () -> Unit,
    backdrop: Backdrop?,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    busy: Boolean = false,
    busyLabel: String = "",
    holdDownState: Boolean = false,
    size: Dp = GlassTopAppBarDefaults.ButtonSize,
    onLongClick: (() -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val active = enabled && !busy
    val interaction = remember { MutableInteractionSource() }
    val pressedOverlay = GlassTopAppBarDefaults.buttonPressedOverlay()
    Box(
        modifier
            .size(size)
            .glassClickable(
                enabled = active,
                onClick = onClick,
                interaction = interaction,
                holdDownState = holdDownState,
                busy = busy,
                busyLabel = busyLabel,
                onLongClick = onLongClick,
            ),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            Modifier.matchParentSize()
                .clearGlassCapsule(backdrop)
                .circlePressOverlay(interaction, pressedOverlay),
        )
        content()
    }
}

private fun Modifier.circlePressOverlay(
    interactionSource: InteractionSource,
    color: Color,
): Modifier = this then CirclePressOverlayElement(interactionSource, color)

private data class CirclePressOverlayElement(
    private val interactionSource: InteractionSource,
    private val color: Color,
) : ModifierNodeElement<CirclePressOverlayNode>() {
    override fun create(): CirclePressOverlayNode = CirclePressOverlayNode(interactionSource, color)

    override fun update(node: CirclePressOverlayNode) {
        node.updateState(interactionSource, color)
    }

    override fun InspectorInfo.inspectableProperties() {
        name = "circlePressOverlay"
        properties["color"] = color
    }
}

private class CirclePressOverlayNode(
    private var interactionSource: InteractionSource,
    private var color: Color,
) : Modifier.Node(), DrawModifierNode {
    private var pressed = false
    private var collectJob: Job? = null

    override fun onAttach() {
        startCollecting()
    }

    override fun onDetach() {
        collectJob?.cancel()
        collectJob = null
        pressed = false
    }

    fun updateState(newSource: InteractionSource, newColor: Color) {
        val colorChanged = color != newColor
        color = newColor
        if (interactionSource !== newSource) {
            interactionSource = newSource
            if (isAttached) startCollecting()
        } else if (colorChanged && pressed) {
            invalidateDraw()
        }
    }

    private fun startCollecting() {
        collectJob?.cancel()
        setPressed(false)
        collectJob = coroutineScope.launch {
            var pressCount = 0
            interactionSource.interactions.collect { interaction ->
                when (interaction) {
                    is PressInteraction.Press -> pressCount++
                    is PressInteraction.Release,
                    is PressInteraction.Cancel -> pressCount = (pressCount - 1).coerceAtLeast(0)
                }
                setPressed(pressCount > 0)
            }
        }
    }

    private fun setPressed(next: Boolean) {
        if (pressed == next) return
        pressed = next
        if (isAttached) invalidateDraw()
    }

    override fun ContentDrawScope.draw() {
        drawContent()
        if (pressed && color.alpha > 0f) {
            drawCircle(color = color)
        }
    }
}

@Composable
fun ClearGlassActionPill(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    accent: Boolean = false,
    enabled: Boolean = true,
    backdrop: Backdrop? = currentGlassBackdrop(),
) {
    val colors = MiuixTheme.colorScheme
    val textColor =
        when {
            !enabled -> colors.disabledOnSurface
            accent -> colors.primary
            else -> colors.onBackground
        }
    Box(
        modifier =
            modifier
                .heightIn(min = GlassTopAppBarDefaults.ButtonSize)
                .glassClickable(enabled, onClick)
                .clearGlassCapsule(backdrop)
                .padding(horizontal = 24.dp, vertical = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        top.yukonga.miuix.kmp.basic.Text(
            text = text,
            style = MiuixTheme.textStyles.button,
            fontWeight = ZetaFontWeight.Action,
            color = textColor,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
