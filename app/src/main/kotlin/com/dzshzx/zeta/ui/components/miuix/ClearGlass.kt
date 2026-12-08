package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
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
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.drawOutline
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.tonalFill
import kotlinx.coroutines.awaitCancellation
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.glass.GlassCardDefaults
import top.yukonga.miuix.kmp.glass.GlassPopupDefaults
import top.yukonga.miuix.kmp.glass.GlassPopupVisuals
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults
import top.yukonga.miuix.kmp.glass.glassPanel
import top.yukonga.miuix.kmp.glass.glassPress
import top.yukonga.miuix.kmp.material.EdgeLightSource
import top.yukonga.miuix.kmp.material.EdgeStroke
import top.yukonga.miuix.kmp.material.GlassBackground
import top.yukonga.miuix.kmp.material.GlassBlend
import top.yukonga.miuix.kmp.material.GlassBlur
import top.yukonga.miuix.kmp.material.GlassColorBlendMode
import top.yukonga.miuix.kmp.material.GlassColorLayer
import top.yukonga.miuix.kmp.material.GlassEdge
import top.yukonga.miuix.kmp.material.GlassInner
import top.yukonga.miuix.kmp.material.GlassLight
import top.yukonga.miuix.kmp.material.GlassMaterial
import top.yukonga.miuix.kmp.material.GlassReflect
import top.yukonga.miuix.kmp.material.GlassRefract
import top.yukonga.miuix.kmp.material.GlassShadow
import top.yukonga.miuix.kmp.material.GlassShape
import top.yukonga.miuix.kmp.material.GlassStyle
import top.yukonga.miuix.kmp.material.isRuntimeShaderSupported
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 全应用唯一的液态玻璃材质：按 iOS 27 Liquid Glass「透明」档配置，不与 Miuix 默认的磨砂玻璃混用。
// 特点：中央极轻模糊、边缘透镜折射、浅色下适度白亮提亮与清晰镜面亮边、外沿 0.5dp 极细轮廓线与紧贴边缘的短微托影（不铺大扩散灰晕）。
// 玻璃只用于浮在内容之上的操作控件层（顶栏圆钮、操作胶囊、搜索/筛选胶囊、聊天底部面板、弹出菜单、弹层）。

private fun clearStyle(
    lift: Float,
    rimLight: Float,
    tint: Color = Color.White,
    blurSmall: Float = 4.5f,
    brightness: Float = 0f,
    colorWhite: Float = 0f,
    darker: Float = 0f,
    darkerStart: Float = 0.6f,
    darkerEnd: Float = 0.8f,
) =
    GlassStyle(
        blend =
            GlassBlend(
                curveA = 0.5f,
                curveB = 1.0f,
                curveC = 0.0f,
                curveD = 1.0f,
                amount = 0f,
                saturation = 1.12f,
                brightness = brightness,
                darker = darker,
                darkerStart = darkerStart,
                darkerEnd = darkerEnd,
            ),
        inner =
            GlassInner(
                bottom = 0f,
                tint = tint,
                tintStrength = 1f,
                colorWhite = colorWhite,
                colorMix = lift,
                colorPow = 1f,
                alpha = 1f,
            ),
        // 折射带约 12dp、边缘陡：中间平、弯折集中在靠边处
        edge = GlassEdge(width = 36f, pow = 4f, thickness = 70f, reflectOffset = 600f),
        reflect = GlassReflect(lighten = 0.45f, strength = 0.35f),
        light =
            GlassLight(
                directionX = -0.4f,
                directionY = 0.6f,
                directionZ = -0.8f,
                intensity = rimLight,
                oppositeIntensity = rimLight / 2,
                angleRange = 1.0f,
            ),
        refract = GlassRefract(ior = 1.5f),
        background = GlassBackground(saturation = 0f, brightness = 0f, burn = 0f, unShade = 0f),
        blur = GlassBlur(small = blurSmall, big = 300f),
    )

// 小操作控件（圆钮、胶囊、搜索框）：高通透、约 1.5dp 极轻模糊，保留折射层次；
// 浅色补暗底托亮、深色补亮底压暗，避免浮在反色图片或网页上时图标隐身
private val LightStyle =
    clearStyle(
        lift = 0.52f,
        rimLight = 1.25f,
        brightness = 0.12f,
        colorWhite = 1f,
    )
private val DarkStyle =
    clearStyle(
        lift = 0.18f,
        rimLight = 1.3f,
        darker = 0.68f,
        darkerStart = 0.28f,
        darkerEnd = 0.72f,
    )

private val DarkGlassBase = Color(0xFF1B1D20)

// 输入浮岛面板（聊天输入栏、查找栏、外部会话卡与操作浮条）：14dp 高模糊配轻雾底，保持通透感同时把背后正文打散防叠字
private val LightInputStyle =
    clearStyle(lift = 0.48f, rimLight = 1.2f, tint = Color.White, blurSmall = 42f)
private val DarkInputStyle =
    clearStyle(lift = 0.54f, rimLight = 1.25f, tint = DarkGlassBase, blurSmall = 42f)

private val LightStroke =
    EdgeStroke(
        width = 0.9.dp,
        bevel = 1.1.dp,
        color = Color(1f, 1f, 1f, 0.14f),
        primary = EdgeLightSource(0.2f, 0.5f, 0f, Color(1f, 1f, 1f, 0.90f)),
        secondary = EdgeLightSource(0.5f, 0.95f, -0.5f, Color(1f, 1f, 1f, 0.45f)),
    )

private val DarkStroke =
    EdgeStroke(
        width = 0.8.dp,
        bevel = 1.0.dp,
        color = Color(1f, 1f, 1f, 0.10f),
        primary = EdgeLightSource(0.2f, 0.5f, 0f, Color(1f, 1f, 1f, 0.65f)),
        secondary = EdgeLightSource(0.5f, 0.95f, -0.5f, Color(1f, 1f, 1f, 0.30f)),
    )

private val LightOuterEdge = Color(0f, 0f, 0f, 0.11f)
private val DarkOuterEdge = Color(0f, 0f, 0f, 0.24f)
private val OuterEdgeWidth = 0.5.dp

// 小控件微托影（半径约 4.5dp、下移 1.3dp）：只托出玻璃立体感，不向外扩散灰晕
private val LightTightShadow = GlassShadow(Color(0f, 0f, 0f, 0.055f), 0f, 4f, 14f, 0.35f)
private val DarkTightShadow = GlassShadow(Color(0f, 0f, 0f, 0.24f), 0f, 4f, 14f, 0.35f)

// 浮层悬浮托影（弹出菜单与输入浮岛共用）：在正文上清晰浮起一层
private val LightFloatingShadow = GlassShadow(Color(0f, 0f, 0f, 0.11f), 0f, 8f, 26f, 0.52f)
private val DarkFloatingShadow = GlassShadow(Color(0f, 0f, 0f, 0.34f), 0f, 8f, 26f, 0.52f)

private fun frostedMaterial(
    blur: Dp,
    base: Color,
    baseAlpha: Float,
    highlightAlpha: Float,
) =
    GlassMaterial(
        blurRadius = blur,
        first = GlassColorLayer(base.copy(alpha = baseAlpha), GlassColorBlendMode.SrcOver),
        second =
            GlassColorLayer(
                Color.White.copy(alpha = highlightAlpha),
                GlassColorBlendMode.SoftLight,
            ),
    )

// 弹出菜单：26dp 高模糊 + 约 50% 轻雾底，消除背后黑字/彩块花斑的同时保留轻盈透光感
private val LightMenuMaterial =
    frostedMaterial(blur = 26.dp, base = Color.White, baseAlpha = 0.48f, highlightAlpha = 0.16f)
private val DarkMenuMaterial =
    frostedMaterial(blur = 26.dp, base = DarkGlassBase, baseAlpha = 0.50f, highlightAlpha = 0.08f)

// 半屏弹层与对话框是承载表单与大段文字的容器，使用厚磨砂 + 高不透明柔雾底隔离底层花斑文字；
// 浅色底保持柔和冷灰，让内部纯白 GlassSectionCard 轮廓清晰可辨，与深色模式层次一致
private val LightPanelBase = Color(0xFFEEEFF2)
private val LightPanelMaterial =
    frostedMaterial(blur = 28.dp, base = LightPanelBase, baseAlpha = 0.88f, highlightAlpha = 0.04f)
private val DarkPanelMaterial =
    frostedMaterial(blur = 28.dp, base = DarkGlassBase, baseAlpha = 0.87f, highlightAlpha = 0.094f)

/** 全应用统一的透明液态玻璃参数出口。 */
object ClearGlass {
    @Composable
    @ReadOnlyComposable
    fun style(): GlassStyle = if (MiuixTheme.colorScheme.isDark) DarkStyle else LightStyle

    /** 输入浮岛面板的微增厚磨砂液态玻璃档：保留边缘折射与高光边，同时隔绝背后清晰正文干扰。 */
    @Composable
    @ReadOnlyComposable
    fun inputStyle(): GlassStyle =
        if (MiuixTheme.colorScheme.isDark) DarkInputStyle else LightInputStyle

    @Composable
    @ReadOnlyComposable
    fun stroke(): EdgeStroke = if (MiuixTheme.colorScheme.isDark) DarkStroke else LightStroke

    @Composable
    @ReadOnlyComposable
    fun shadow(): GlassShadow =
        if (MiuixTheme.colorScheme.isDark) DarkTightShadow else LightTightShadow

    /** 浮层面板（输入浮岛、弹出菜单）共用的悬浮托影。 */
    @Composable
    @ReadOnlyComposable
    fun floatingShadow(): GlassShadow =
        if (MiuixTheme.colorScheme.isDark) DarkFloatingShadow else LightFloatingShadow

    /** 对话框与半屏弹层的透明玻璃材质（背后已有暗幕）。 */
    @Composable
    @ReadOnlyComposable
    fun panelMaterial(): GlassMaterial =
        if (MiuixTheme.colorScheme.isDark) DarkPanelMaterial else LightPanelMaterial

    /** 无法启用实时玻璃着色器时，半屏弹层的实底回退色（与 [panelMaterial] 柔雾基色同源）。 */
    @Composable
    @ReadOnlyComposable
    fun panelFallbackColor(): Color =
        if (MiuixTheme.colorScheme.isDark) DarkGlassBase else LightPanelBase

    /**
     * 玻璃面板内的分组卡片底色（与 [panelMaterial] 配对）：深色复用 Miuix `GlassCardDefaults.color()`，浅色用 92%
     * 实白与冷灰磨砂底板拉开层次。
     */
    @Composable
    @ReadOnlyComposable
    fun panelCardColor(): Color {
        val scheme = MiuixTheme.colorScheme
        return if (scheme.isDark) GlassCardDefaults.color()
        else scheme.background.copy(alpha = 0.92f)
    }

    /** 弹出菜单的透明玻璃外观（含折射、高光边、悬浮托影与 26dp 轻雾模糊）。 */
    @Composable
    fun popupVisuals(): GlassPopupVisuals =
        GlassPopupDefaults.visuals(
            style = style(),
            stroke = stroke(),
            shadow = floatingShadow(),
            material = if (MiuixTheme.colorScheme.isDark) DarkMenuMaterial else LightMenuMaterial,
        )
}

/** 当前内容是否处于玻璃面板容器（对话框、半屏弹层、输入浮岛等）内部：内部控件改用面板内样式且禁止二次采样底层背景。 */
val LocalOnGlassPanel = staticCompositionLocalOf { false }

/**
 * 玻璃面板容器内部作用域：
 * - 标记 [LocalOnGlassPanel] 为 true，通知内部按钮、输入框与卡片改用面板内样式且禁止二次采样底层背景；
 * - 同时清除裸露边栏上下文（[LocalInGlassTopBar]、[LocalEdgeBarBackdrop]），防止边栏样式泄漏进面板；
 * - 保留 [LocalPageBackdrop]，供面板内弹出的菜单或对话框正常取样整页背景。
 */
@Composable
fun OnGlassPanel(content: @Composable () -> Unit) {
    CompositionLocalProvider(
        LocalOnGlassPanel provides true,
        LocalInGlassTopBar provides false,
        LocalEdgeBarBackdrop provides null,
        content = content,
    )
}

/**
 * 当前玻璃控件应采样的背景：已在玻璃面板内（[LocalOnGlassPanel]）时返回 null，禁止二次采样底层绕过外层模糊； 否则在渐进模糊顶/底栏内优先取边栏合成背景，再退回整页背景。
 */
@Composable
@ReadOnlyComposable
internal fun currentGlassBackdrop(): Backdrop? =
    if (LocalOnGlassPanel.current) null
    else LocalEdgeBarBackdrop.current ?: LocalPageBackdrop.current

/** 胶囊形玻璃轮廓：圆角按短边自动收成半圆。 */
val CapsuleGlassShape: GlassShape =
    GlassShape(CornerSize(50), CornerSize(50), CornerSize(50), CornerSize(50))

/** 非胶囊圆角玻璃卡片的统一连续曲率轮廓（沿用 Miuix 默认 `smoothing = 1f`）。 */
fun clearGlassShape(cornerRadius: Dp): GlassShape = GlassShape(cornerRadius)

/** 按 [GlassShape] 生成与之轮廓重合的 G2 连续圆角 [Shape]，供外描边、内容裁切与无着色器回退使用。 */
fun glassOutlineShape(shape: GlassShape): Shape =
    ContinuousRoundedShape(shape.topStart, shape.topEnd, shape.bottomEnd, shape.bottomStart)

/** 轮廓外侧 0.5dp 压暗细线：落在线外半个线宽，不遮盖玻璃内部高光边。 */
@Composable
private fun Modifier.outerEdge(edgeShape: Shape): Modifier {
    val edge = if (MiuixTheme.colorScheme.isDark) DarkOuterEdge else LightOuterEdge
    return drawWithCache {
        val w = OuterEdgeWidth.toPx()
        val outline =
            if (size.width > 0f && size.height > 0f) {
                edgeShape.createOutline(
                    Size(size.width + w, size.height + w),
                    layoutDirection,
                    this,
                )
            } else {
                null
            }
        val stroke = Stroke(w)
        onDrawWithContent {
            drawContent()
            if (outline != null) {
                translate(-w / 2, -w / 2) { drawOutline(outline, edge, style = stroke) }
            }
        }
    }
}

/**
 * 透明液态玻璃表面：取样 [backdrop]（必须录在当前玻璃元素之外），按 [shape] 渲染折射、内高光边与托影， 并在轮廓外侧描一道 0.5dp 压暗细线；[backdrop] 为
 * null 或处于玻璃面板内（[LocalOnGlassPanel]）时退回 [fallback]（未给时用默认按钮浅底），避免玻璃套玻璃穿透外层模糊。
 */
@Composable
fun Modifier.clearGlass(
    backdrop: Backdrop?,
    shape: GlassShape,
    edgeShape: Shape? = null,
    style: GlassStyle? = null,
    shadow: GlassShadow? = null,
    fallback: (@Composable () -> Modifier)? = null,
): Modifier {
    val onFallback = backdrop == null || LocalOnGlassPanel.current
    if (onFallback && fallback != null) return then(fallback())
    val resolvedEdge = edgeShape ?: remember(shape) { glassOutlineShape(shape) }
    if (onFallback) {
        return background(GlassTopAppBarDefaults.buttonFill(), resolvedEdge).outerEdge(resolvedEdge)
    }
    return glassPanel(
            backdrop = backdrop,
            shape = shape,
            style = style ?: ClearGlass.style(),
            stroke = ClearGlass.stroke(),
            shadow = shadow ?: ClearGlass.shadow(),
            fallback = null,
        )
        .outerEdge(resolvedEdge)
}

/**
 * 磨砂玻璃面板容器表面（底部面板等承载大段内容与表单的弹层共用）：固定使用 [ClearGlass.panelMaterial] 与 `shading = false`， 避免深色模式叠加
 * Miuix 默认浅色高光材质发白；无背景图时退回 [fallback]。
 */
@Composable
fun Modifier.clearPanelGlass(
    backdrop: Backdrop?,
    shape: GlassShape,
    fallback: Modifier,
): Modifier {
    if (backdrop == null || !isRuntimeShaderSupported()) return then(fallback)
    return glassPanel(
        backdrop = backdrop,
        shape = shape,
        material = ClearGlass.panelMaterial(),
        stroke = ClearGlass.stroke(),
        shadow = ClearGlass.shadow(),
        shading = false,
        fallback = fallback,
    )
}

/** 胶囊/圆形透明液态玻璃表面：圆钮、操作胶囊组、搜索胶囊共用；无背景图或处于玻璃面板内时退回带外沿细线的柔和浅底。 */
@Composable
fun Modifier.clearGlassCapsule(
    backdrop: Backdrop?,
    fallbackFill: Color = Color.Unspecified,
): Modifier {
    val onPanel = LocalOnGlassPanel.current
    if (backdrop == null || onPanel) {
        val fill =
            when {
                fallbackFill != Color.Unspecified -> fallbackFill
                onPanel -> MiuixTheme.colorScheme.tonalFill
                else -> GlassTopAppBarDefaults.buttonFill()
            }
        return background(fill, CircleShape).outerEdge(CircleShape)
    }
    return clearGlass(backdrop = backdrop, shape = CapsuleGlassShape, edgeShape = CircleShape)
}

/** 玻璃胶囊共用的按压缩放、点击/长按与禁用穿透拦截修饰符。 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
internal fun Modifier.glassClickable(
    enabled: Boolean,
    onClick: () -> Unit,
    holdDownState: Boolean = false,
    busy: Boolean = false,
    busyLabel: String = "",
    onLongClick: (() -> Unit)? = null,
): Modifier {
    if (!enabled || busy) {
        return disabledButton(active = false, busy = busy, label = busyLabel)
    }
    val interaction = remember { MutableInteractionSource() }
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

/** 透明液态玻璃圆形操作钮：顶栏按钮、侧栏主按钮、输入底栏圆钮、回到底部圆钮与浏览器底栏圆钮共用，常驻可见且不随滚动状态消失。 */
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
    Box(
        modifier
            .size(size)
            .glassClickable(
                enabled = active,
                onClick = onClick,
                holdDownState = holdDownState,
                busy = busy,
                busyLabel = busyLabel,
                onLongClick = onLongClick,
            )
            .clearGlassCapsule(backdrop)
            .then(
                if (holdDownState && active) {
                    Modifier.background(GlassTopAppBarDefaults.buttonPressedOverlay(), CircleShape)
                } else {
                    Modifier
                },
            ),
        contentAlignment = Alignment.Center,
    ) {
        content()
    }
}

/** 透明液态玻璃文字胶囊按钮：自适应文字宽度，与 [ClearGlassButton] 等高、同材质，适合空白页等独立主动作。 */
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
            fontWeight = androidx.compose.ui.text.font.FontWeight.Medium,
            color = textColor,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
