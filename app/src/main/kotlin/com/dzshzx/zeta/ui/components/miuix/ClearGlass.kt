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
import androidx.compose.foundation.shape.CornerBasedShape
import androidx.compose.foundation.shape.CornerSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.ContentDrawScope
import androidx.compose.ui.graphics.takeOrElse
import androidx.compose.ui.node.DrawModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.invalidateDraw
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.tonalFill
import kotlinx.coroutines.Job
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.glass.GlassCardDefaults
import top.yukonga.miuix.kmp.glass.GlassPopupDefaults
import top.yukonga.miuix.kmp.glass.GlassPopupVisuals
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults
import top.yukonga.miuix.kmp.glass.glassPress
import top.yukonga.miuix.kmp.glass.glassShadow
import top.yukonga.miuix.kmp.material.EdgeStroke
import top.yukonga.miuix.kmp.material.GlassEdgeStrokes
import top.yukonga.miuix.kmp.material.GlassShadow
import top.yukonga.miuix.kmp.material.GlassShape
import top.yukonga.miuix.kmp.material.edgeStroke
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 轻量半透明玻璃样式表：全应用不做实时背景录制与模糊采样，保留轻微半透明底色、高光描边与缓存柔和投影， 避免 120Hz 滚动期间每帧重放整页 DisplayList 与离屏 `flush
 * layers`。
 */
object ClearGlass {
    private const val PrimaryLightAlpha = 0xF5000000L
    private const val PrimaryDarkAlpha = 0xF0000000L

    private fun smallStroke(isDark: Boolean): EdgeStroke =
        GlassEdgeStrokes.forTheme(
            isDark = isDark,
            light = GlassEdgeStrokes.SmallLight,
            dark = GlassEdgeStrokes.SmallDark,
        )

    private fun primaryFill(isDark: Boolean, lightRgb: Long, darkRgb: Long): Color =
        Color(if (isDark) PrimaryDarkAlpha or darkRgb else PrimaryLightAlpha or lightRgb)

    private fun floatPanelFill(isDark: Boolean): Color =
        primaryFill(isDark, lightRgb = 0xFFFFFFL, darkRgb = 0x242424L)

    private fun secondaryPopupFill(isDark: Boolean): Color =
        if (isDark) Color(0xFF2C2C2C) else Color(0xFFFFFFFF)

    @Composable
    @ReadOnlyComposable
    fun smallStroke(): EdgeStroke = smallStroke(MiuixTheme.colorScheme.isDark)

    @Composable
    @ReadOnlyComposable
    fun middleStroke(): EdgeStroke =
        GlassEdgeStrokes.forTheme(
            isDark = MiuixTheme.colorScheme.isDark,
            light = GlassEdgeStrokes.MiddleLight,
            dark = GlassEdgeStrokes.MiddleDark,
        )

    private val SoftShadow =
        GlassShadow(
            color = Color(0f, 0f, 0f, 0.025f),
            offsetX = 0f,
            offsetY = 1f,
            radius = 20f,
            dispersion = 0.5f,
        )

    fun shadow(): GlassShadow = SoftShadow

    /** 边栏圆钮与胶囊的半透明底色（与浮岛统一不透明度档位，浅色 96%、深色 94%）。 */
    @Composable
    @ReadOnlyComposable
    fun capsuleFill(): Color =
        primaryFill(MiuixTheme.colorScheme.isDark, lightRgb = 0xFFFFFFL, darkRgb = 0x262626L)

    /** 侧栏搜索胶囊等输入胶囊在玻璃态下的半透明底色：与普通胶囊同透明度，深色略亮于侧栏底板，浅色略深于纯白卡片以保持输入框边界。 */
    @Composable
    @ReadOnlyComposable
    fun searchCapsuleFill(): Color =
        primaryFill(MiuixTheme.colorScheme.isDark, lightRgb = 0xECEEEFL, darkRgb = 0x343434L)

    /** 输入浮岛、斜杠命令列表、查找栏、状态条与弹出菜单的半透明底色（浅色 96%、深色 94%，压在正文上不透字重影）。 */
    @Composable
    @ReadOnlyComposable
    fun floatPanelFill(): Color = floatPanelFill(MiuixTheme.colorScheme.isDark)

    /** 叠在一级菜单之上的二级弹出菜单不透明底色，避免无模糊时底层文字透字重影。 */
    @Composable
    @ReadOnlyComposable
    fun secondaryPopupFill(): Color = secondaryPopupFill(MiuixTheme.colorScheme.isDark)

    /** 对话框与底部面板的半透明底色：浅色取轻微冷灰底（98%）以便与卡内纯白分组卡拉开层次，深色取半透明炭灰（96%）。 */
    @Composable
    @ReadOnlyComposable
    fun panelFill(): Color =
        if (MiuixTheme.colorScheme.isDark) Color(0xF5222222) else Color(0xFAF0F1F3)

    /** 半透明玻璃面板内分组卡片底色：浅色用高实纯白与面板冷灰底拉开层次，深色复用 Miuix `GlassCardDefaults.color()`。 */
    @Composable
    @ReadOnlyComposable
    fun panelCardColor(): Color =
        if (MiuixTheme.colorScheme.isDark) GlassCardDefaults.color() else Color(0xF2FFFFFF)

    /** 弹出菜单外观：半透明底色 + `Small` 高光描边 + 收窄柔和投影，不采样背景。 */
    @Composable
    fun popupVisuals(): GlassPopupVisuals {
        val isDark = MiuixTheme.colorScheme.isDark
        return GlassPopupDefaults.visuals(
            stroke = smallStroke(isDark),
            shadow = shadow(),
            material = null,
            containerColor = floatPanelFill(isDark),
        )
    }

    /** 二级弹出菜单外观：不透明底色 + `Small` 高光描边 + 收窄柔和投影，防止叠在一级菜单上透字。 */
    @Composable
    fun secondaryPopupVisuals(): GlassPopupVisuals {
        val isDark = MiuixTheme.colorScheme.isDark
        return GlassPopupDefaults.visuals(
            stroke = smallStroke(isDark),
            shadow = shadow(),
            material = null,
            containerColor = secondaryPopupFill(isDark),
        )
    }
}

val LocalOnGlassPanel = staticCompositionLocalOf { false }

/**
 * 玻璃面板容器内部作用域：
 * - 标记 [LocalOnGlassPanel] 为 true，通知内部按钮、输入框与卡片改用面板内简洁样式；
 * - 清除裸露边栏上下文（[LocalInGlassTopBar]），防止边栏样式泄漏进面板。
 */
@Composable
fun OnGlassPanel(content: @Composable () -> Unit) {
    CompositionLocalProvider(
        LocalOnGlassPanel provides true,
        LocalInGlassTopBar provides false,
        content = content,
    )
}

val CapsuleGlassShape: GlassShape =
    GlassShape(CornerSize(50), CornerSize(50), CornerSize(50), CornerSize(50), smoothing = 0f)

fun clearGlassShape(cornerRadius: Dp): GlassShape = GlassShape(cornerRadius, smoothing = 0f)

/**
 * 轻量半透明玻璃表面：缓存柔和投影 + 半透明底色 + 高光描边，零实时背景采样与离屏模糊； 处于玻璃面板内（[LocalOnGlassPanel]）时退回
 * [fallback]（未给时用默认按钮填充色）。
 */
@Composable
fun Modifier.clearGlass(
    shape: GlassShape,
    fill: Color = ClearGlass.capsuleFill(),
    stroke: EdgeStroke? = ClearGlass.smallStroke(),
    shadow: GlassShadow? = ClearGlass.shadow(),
    fallback: (@Composable () -> Modifier)? = null,
): Modifier {
    if (LocalOnGlassPanel.current) {
        if (fallback != null) return then(fallback())
        return background(GlassTopAppBarDefaults.buttonFill(), shape)
    }
    return this.then(if (shadow != null) Modifier.glassShadow(shape, shadow) else Modifier)
        .background(fill, shape)
        .then(if (stroke != null) Modifier.edgeStroke(shape, stroke) else Modifier)
}

/** 对话框与底部面板的半透明玻璃表面：硬件圆角裁切 + 半透明底色 + 边缘高光描边，无实时背景模糊。 */
@Composable
fun Modifier.clearPanelGlass(
    shape: CornerBasedShape,
    stroke: EdgeStroke? = ClearGlass.middleStroke(),
    fill: Color = ClearGlass.panelFill(),
): Modifier =
    clip(shape)
        .background(fill)
        .then(if (stroke != null) Modifier.edgeStroke(shape, stroke) else Modifier)

@Composable
fun Modifier.clearGlassCapsule(
    fill: Color = Color.Unspecified,
    fallbackFill: Color = Color.Unspecified,
): Modifier =
    if (LocalOnGlassPanel.current) {
        background(fallbackFill.takeOrElse { MiuixTheme.colorScheme.tonalFill }, CircleShape)
    } else {
        clearGlass(shape = CapsuleGlassShape, fill = fill.takeOrElse { ClearGlass.capsuleFill() })
    }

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
                .clearGlassCapsule()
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
                .clearGlassCapsule()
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
