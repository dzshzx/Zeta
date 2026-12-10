package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.indication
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
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.takeOrElse
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.tonalFill
import kotlinx.coroutines.awaitCancellation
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
import top.yukonga.miuix.kmp.utils.MiuixIndication

// 全应用统一的 Miuix / HyperOS 4 柔光玻璃体系：统一走 shading = false 与降采样模糊管线，配官方 GlassMaterials 与
// GlassEdgeStrokes。

/** 全应用柔光玻璃参数出口。 */
object ClearGlass {
    /** 边栏小操作控件（顶/底栏圆钮、操作胶囊组、搜索与下拉胶囊）的轻薄柔光材质（20dp 降采样模糊）。 */
    @Composable
    @ReadOnlyComposable
    fun thinMaterial(): GlassMaterial = GlassMaterials.puredThinGlass(MiuixTheme.colorScheme.isDark)

    /** 浮在正文或网页上的输入浮岛、状态横条与查找栏柔光材质，采用 Miuix 原生 `popupViewGlass`（60dp 降采样模糊）。 */
    @Composable
    @ReadOnlyComposable
    fun floatPanelMaterial(): GlassMaterial =
        GlassMaterials.popupViewGlass(MiuixTheme.colorScheme.isDark)

    /** 边栏圆钮、胶囊、弹出菜单与对话框共用的轻量边缘光效。 */
    @Composable
    @ReadOnlyComposable
    fun smallStroke(): EdgeStroke =
        GlassEdgeStrokes.forTheme(
            isDark = MiuixTheme.colorScheme.isDark,
            light = GlassEdgeStrokes.SmallLight,
            dark = GlassEdgeStrokes.SmallDark,
        )

    /** 底部面板与浮层卡片共用的中等边缘光效。 */
    @Composable
    @ReadOnlyComposable
    fun middleStroke(): EdgeStroke =
        GlassEdgeStrokes.forTheme(
            isDark = MiuixTheme.colorScheme.isDark,
            light = GlassEdgeStrokes.MiddleLight,
            dark = GlassEdgeStrokes.MiddleDark,
        )

    /** 浮层控件共用的标准柔和投影。 */
    fun shadow(): GlassShadow = GlassShadows.Regular

    /** 顶栏静止在顶部时圆钮与胶囊的静态填充色（对齐 `puredThinGlass` 在浅色与深色纯底上的合成外观，免去实时背景模糊采样）。 */
    @Composable
    @ReadOnlyComposable
    fun restingCapsuleFill(): Color =
        if (MiuixTheme.colorScheme.isDark) Color(0xA0262626) else Color(0xCCFFFFFF)

    /** 底部面板与弹层玻璃材质，直接对齐 Miuix `GlassBottomSheetDefaults.material()`。 */
    @Composable fun panelMaterial(): GlassMaterial = GlassBottomSheetDefaults.material()

    /** 无法启用实时柔光着色器时，底部面板的实底回退色。 */
    @Composable
    @ReadOnlyComposable
    fun panelFallbackColor(): Color = GlassBottomSheetDefaults.containerColor()

    /**
     * 玻璃面板内的分组卡片底色：实时柔光开启时复用 Miuix `GlassCardDefaults.color()`，无背景或不支持着色器时使用 `surfaceContainer`
     * 保持卡片边界清晰。
     */
    @Composable
    @ReadOnlyComposable
    fun panelCardColor(): Color =
        if (LocalMiuixBlurEnabled.current && isRuntimeShaderSupported()) GlassCardDefaults.color()
        else MiuixTheme.colorScheme.surfaceContainer

    /**
     * 弹出菜单外观：直接对齐 Miuix `GlassPopupDefaults.visuals()`（60dp `popupViewGlass` + `Small` 描边 + 柔和投影）。
     */
    @Composable fun popupVisuals(): GlassPopupVisuals = GlassPopupDefaults.visuals()
}

/** 当前内容是否处于玻璃面板容器（对话框、半屏弹层、输入浮岛等）内部：内部控件改用面板内样式且禁止二次采样底层背景。 */
val LocalOnGlassPanel = staticCompositionLocalOf { false }

/**
 * 玻璃面板容器内部作用域：
 * - 标记 [LocalOnGlassPanel] 为 true，通知内部按钮、输入框与卡片改用面板内样式且禁止二次采样底层背景；
 * - 同时清除裸露边栏上下文（[LocalInGlassTopBar]）与浮动标记（[LocalGlassBarFloating]），防止边栏样式泄漏进面板；
 * - 保留 [LocalPageBackdrop]，供面板内弹出的菜单或对话框正常取样整页背景。
 */
@Composable
fun OnGlassPanel(content: @Composable () -> Unit) {
    CompositionLocalProvider(
        LocalOnGlassPanel provides true,
        LocalInGlassTopBar provides false,
        LocalGlassBarFloating provides true,
        content = content,
    )
}

/**
 * 当前玻璃控件应采样的背景：已在玻璃面板内（[LocalOnGlassPanel]）时返回 null，禁止二次采样底层绕过外层模糊；否则直接采样整页背景 [LocalPageBackdrop]。
 */
@Composable
@ReadOnlyComposable
internal fun currentGlassBackdrop(): Backdrop? =
    if (LocalOnGlassPanel.current) null else LocalPageBackdrop.current

/** 胶囊形玻璃轮廓：圆角按短边自动收成半圆。 */
val CapsuleGlassShape: GlassShape =
    GlassShape(CornerSize(50), CornerSize(50), CornerSize(50), CornerSize(50))

/** 非胶囊圆角玻璃卡片的统一连续曲率轮廓（沿用 Miuix 默认 `smoothing = 1f`）。 */
fun clearGlassShape(cornerRadius: Dp): GlassShape = GlassShape(cornerRadius)

/** 按 [GlassShape] 生成与之轮廓重合的 G2 连续圆角 [Shape]，供无着色器回退、内容裁切与描边使用。 */
fun glassOutlineShape(shape: GlassShape): Shape =
    ContinuousRoundedShape(shape.topStart, shape.topEnd, shape.bottomEnd, shape.bottomStart)

/** 采样 [backdrop] 前在降采样画布与扩散留边范围叠加窗口暗幕色，让对话与底部面板在模糊后保留与周围暗幕一致的通透明暗基准。 */
private class PreDimmedBackdrop(
    private val backdrop: Backdrop,
    private val scrimColor: State<Color>,
    private val scale: State<Float>? = null,
) : Backdrop by backdrop {
    private val scaleBlock: GraphicsLayerScope.() -> Unit = {
        scale?.let {
            scaleX *= it.value
            scaleY *= it.value
        }
    }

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
                layerBlock =
                    when {
                        scale == null -> layerBlock
                        layerBlock == null -> scaleBlock
                        else -> {
                            {
                                layerBlock()
                                scaleBlock()
                            }
                        }
                    },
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
 * [shadow]；[backdrop] 为 null 或处于玻璃面板内（[LocalOnGlassPanel]）时退回
 * [fallback]（未给时用默认按钮填充色），避免玻璃套玻璃穿透外层模糊。
 */
@Composable
fun Modifier.clearGlass(
    backdrop: Backdrop?,
    shape: GlassShape,
    edgeShape: Shape? = null,
    material: GlassMaterial = ClearGlass.thinMaterial(),
    stroke: EdgeStroke? = ClearGlass.smallStroke(),
    shadow: GlassShadow? = ClearGlass.shadow(),
    alpha: Float = 1f,
    fallback: (@Composable () -> Modifier)? = null,
): Modifier {
    val onFallback = backdrop == null || LocalOnGlassPanel.current
    if (onFallback && fallback != null) return then(fallback())
    val resolvedEdge = edgeShape ?: remember(shape) { glassOutlineShape(shape) }
    if (onFallback) {
        return background(GlassTopAppBarDefaults.buttonFill(), resolvedEdge)
    }
    return glassPanel(
        backdrop = backdrop,
        shape = shape,
        alpha = alpha,
        material = material,
        stroke = stroke,
        shadow = shadow,
        shading = false,
        fallback = null,
    )
}

/**
 * 底部面板柔光玻璃表面：配合宿主 [scrimColor] 对采样背景预压暗后渲染 `dialogGlass` 磨砂叠色与 `Middle` 边缘光效（`shading = false`）；
 * 无背景图或不支持运行时着色器时退回 [fallback]。
 */
@Composable
fun Modifier.clearPanelGlass(
    backdrop: Backdrop?,
    shape: GlassShape,
    fallback: Modifier,
    scrimColor: State<Color>? = null,
    scale: State<Float>? = null,
    stroke: EdgeStroke? = ClearGlass.middleStroke(),
): Modifier {
    if (backdrop == null || !isRuntimeShaderSupported()) return then(fallback)
    val effectiveBackdrop =
        if (scrimColor != null) {
            remember(backdrop, scrimColor, scale) { PreDimmedBackdrop(backdrop, scrimColor, scale) }
        } else {
            backdrop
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

/** 胶囊/圆形柔光玻璃表面：圆钮、操作胶囊组、搜索胶囊共用；停在顶部无需背景采样时以静态半透明圆底配合边缘光效和投影绘制，零模糊开销；位于玻璃面板内或不可用着色器时退回轻量实底填充。 */
@Composable
fun Modifier.clearGlassCapsule(
    backdrop: Backdrop?,
    fallbackFill: Color = Color.Unspecified,
    alpha: Float = 1f,
): Modifier =
    when {
        LocalOnGlassPanel.current ->
            background(fallbackFill.takeOrElse { MiuixTheme.colorScheme.tonalFill }, CircleShape)
        backdrop == null || !LocalMiuixBlurEnabled.current || !isRuntimeShaderSupported() ->
            background(
                fallbackFill.takeOrElse { GlassTopAppBarDefaults.buttonFill() },
                CircleShape,
            )
        LocalInGlassTopBar.current && !LocalGlassBarFloating.current ->
            restingCapsuleSurface(
                fallbackFill.takeOrElse { ClearGlass.restingCapsuleFill() },
                alpha,
            )
        else ->
            clearGlass(
                backdrop = backdrop,
                shape = CapsuleGlassShape,
                edgeShape = CircleShape,
                alpha = alpha,
            )
    }

@Composable
private fun Modifier.restingCapsuleSurface(fill: Color, alpha: Float): Modifier =
    glassPanel(
        backdrop = null,
        shape = CapsuleGlassShape,
        alpha = alpha,
        material = ClearGlass.thinMaterial(),
        stroke = ClearGlass.smallStroke(),
        shadow = ClearGlass.shadow(),
        shading = false,
        fallback = Modifier.clip(CircleShape).background(fill, CircleShape),
    )

/** 玻璃胶囊共用的按压缩放、点击/长按与禁用穿透拦截修饰符。 */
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

/**
 * 柔光玻璃圆形操作钮：
 * - 在顶栏（`LocalInGlassTopBar && !LocalOnGlassPanel`）内停在顶部（`LocalGlassBarFloating == false`）时经
 *   [clearGlassCapsule] 保留静态半透明圆底、柔和投影与高光描边，不做背景采样与实时模糊；内容滚入顶栏下方后切至 `puredThinGlass` 实时柔光模糊。
 * - 在底栏、侧栏外独立按钮及常驻浮现场景下默认始终呈现柔光圆底。
 */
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
    val pressIndication =
        remember(pressedOverlay) {
            MiuixIndication(
                color = pressedOverlay.copy(alpha = 1f),
                pressAlpha = pressedOverlay.alpha,
                hoverAlpha = 0f,
            )
        }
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
        Box(Modifier.matchParentSize().clearGlassCapsule(backdrop))
        Box(Modifier.matchParentSize().clip(CircleShape).indication(interaction, pressIndication))
        if (holdDownState && active) {
            Box(Modifier.matchParentSize().background(pressedOverlay, CircleShape))
        }
        content()
    }
}

/** 柔光玻璃文字胶囊按钮：自适应文字宽度，与 [ClearGlassButton] 等高、同材质，适合空白页等独立主动作。 */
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
            fontWeight = FontWeight.Medium,
            color = textColor,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
