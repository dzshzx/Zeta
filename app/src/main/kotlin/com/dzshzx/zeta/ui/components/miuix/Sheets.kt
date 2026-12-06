package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.overflowFade
import top.yukonga.miuix.kmp.glass.GlassBottomSheetDefaults
import top.yukonga.miuix.kmp.glass.GlassCard
import top.yukonga.miuix.kmp.glass.GlassCardDefaults
import top.yukonga.miuix.kmp.glass.glassPanel
import top.yukonga.miuix.kmp.layout.BottomSheetOverlayLayout
import top.yukonga.miuix.kmp.material.GlassShape
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 悬浮圆角玻璃底部面板的四周大圆角。 */
private val SheetCornerRadius = ZetaCorner.XXXXL

/** 悬浮面板左右外边距。 */
private val SheetOutsideMargin = DpSize(12.dp, 0.dp)

/** 无键盘时悬浮面板底边在系统手势条之上的额外呼吸留白。 */
private val SheetFloatingNavGap = 8.dp

/** 键盘弹出时悬浮面板底边与键盘顶沿的呼吸留白。 */
private val SheetFloatingImeGap = 10.dp

/** 面板内容块之间的竖向间距。 */
private val SheetBlockGap = 12.dp

/** 面板底部内部留白（悬浮卡片内底边距）。 */
private val SheetBottomPadding = 16.dp

/** 无法启用实时玻璃着色器时的实底回退色，与 [ClearGlass.panelMaterial] 的浅/深柔雾基色对齐，保证内层白卡清晰分层。 */
private val LightSheetFallback = Color(0xFFF6F7F9)
private val DarkSheetFallback = Color(0xFF1B1D20)

/**
 * 统一的悬浮四边圆角玻璃底部面板（基于 Miuix `GlassBottomSheet`），内置：
 * - 高可读磨砂玻璃底板（[ClearGlass.panelMaterial]），隔绝底层文字干扰；
 * - 四周大圆角悬浮形态：无键盘时底边自动停在系统手势条之上 [SheetFloatingNavGap]，弹键盘时由外层避让键盘并保留 [SheetFloatingImeGap]；
 * - [showCloseButton] 为 true（默认跟随 [allowDismiss]）且未传 [endAction] 时，右上角自动提供统一透明玻璃关闭圆钮；
 * - [bottomBar] 固定在面板底部，滚动区上下边缘自动柔化渐隐，不再在按钮上方硬裁半行字。
 */
@Composable
fun PageBottomSheet(
    show: Boolean,
    onDismissRequest: () -> Unit,
    modifier: Modifier = Modifier,
    title: String? = null,
    startAction: (@Composable () -> Unit)? = null,
    endAction: (@Composable () -> Unit)? = null,
    headerBottomContent: (@Composable () -> Unit)? = null,
    bottomBar: (@Composable () -> Unit)? = null,
    cornerRadius: Dp = SheetCornerRadius,
    outsideMargin: DpSize = SheetOutsideMargin,
    insideMargin: DpSize = GlassBottomSheetDefaults.InsideMargin,
    allowDismiss: Boolean = true,
    showCloseButton: Boolean = allowDismiss,
    enableNestedScroll: Boolean = true,
    scrollable: Boolean = true,
    onDismissFinished: (() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val backdrop = LocalPageBackdrop.current
    val density = LocalDensity.current
    val imeShown = WindowInsets.ime.getBottom(density) > 0
    val navBottom = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()
    val bottomFloatGap =
        if (imeShown) maxOf(outsideMargin.height, SheetFloatingImeGap)
        else maxOf(outsideMargin.height, navBottom + SheetFloatingNavGap)
    val sheetShape = remember(cornerRadius) { GlassShape(cornerRadius) }
    val panelMaterial = ClearGlass.panelMaterial()
    val panelStroke = ClearGlass.stroke()
    val panelShadow = ClearGlass.shadow()
    val fallbackColor = if (MiuixTheme.colorScheme.isDark) DarkSheetFallback else LightSheetFallback
    val resolvedStartAction =
        remember(startAction) {
            startAction?.let<@Composable () -> Unit, @Composable () -> Unit> { action ->
                { InGlassTopBar(action) }
            }
        }
    val resolvedEndAction =
        remember(endAction, showCloseButton, onDismissRequest) {
            when {
                endAction != null -> {
                    @Composable { InGlassTopBar(endAction) }
                }
                showCloseButton -> {
                    @Composable {
                        InGlassTopBar {
                            IconActionButton(
                                icon = MiuixSymbolIcons.Close1,
                                contentDescription = Strings.commonClose(),
                                onClick = onDismissRequest,
                            )
                        }
                    }
                }
                else -> null
            }
        }
    val resolvedHeaderBottom =
        remember(headerBottomContent) {
            @Composable {
                if (headerBottomContent != null) {
                    CompositionLocalProvider(LocalEdgeBarBackdrop provides null) {
                        OnGlassPanel(headerBottomContent)
                    }
                }
            }
        }
    // Miuix GlassBottomSheet 写死了底角 0dp 且外边距忽略垂直高度；这里直接调用其底层的公开
    // BottomSheetOverlayLayout，以四边大圆角 GlassShape + 底部悬浮留白实现独立悬浮卡片形态。
    BottomSheetOverlayLayout(
        show = show,
        modifier = modifier.padding(bottom = bottomFloatGap),
        title = title,
        startAction = resolvedStartAction,
        endAction = resolvedEndAction,
        headerBottomContent = resolvedHeaderBottom,
        backgroundColor = fallbackColor,
        cornerRadius = cornerRadius,
        onDismissRequest = onDismissRequest,
        onDismissFinished = onDismissFinished,
        outsideMargin = DpSize(outsideMargin.width, 0.dp),
        insideMargin = insideMargin,
        allowDismiss = allowDismiss,
        enableNestedScroll = enableNestedScroll,
        overlayHeader = false,
        surface = {
            if (backdrop != null) {
                Modifier.glassPanel(
                    backdrop = backdrop,
                    shape = sheetShape,
                    material = panelMaterial,
                    stroke = panelStroke,
                    shadow = panelShadow,
                    fallback = Modifier.clip(sheetShape).background(fallbackColor),
                )
            } else {
                Modifier.clip(sheetShape).background(fallbackColor)
            }
        },
    ) { padding ->
        CompositionLocalProvider(LocalEdgeBarBackdrop provides null) {
            OnGlassPanel {
                SheetBody(
                    padding = padding,
                    scrollable = scrollable,
                    bottomBar = bottomBar,
                    content = content,
                )
            }
        }
    }
}

@Composable
private fun InGlassTopBar(content: @Composable () -> Unit) {
    CompositionLocalProvider(
        LocalInGlassTopBar provides true,
        LocalEdgeBarBackdrop provides null,
        content = content,
    )
}

@Composable
private fun SheetBody(
    padding: PaddingValues,
    scrollable: Boolean,
    bottomBar: (@Composable () -> Unit)?,
    content: @Composable ColumnScope.() -> Unit,
) {
    val layoutDirection = LocalLayoutDirection.current
    val startPad = padding.calculateStartPadding(layoutDirection)
    val endPad = padding.calculateEndPadding(layoutDirection)
    val topPad = padding.calculateTopPadding()
    if (bottomBar == null) {
        val scroll = rememberScrollState()
        val scrollMod =
            if (scrollable) {
                Modifier.overflowFade(scroll, Orientation.Vertical).verticalScroll(scroll)
            } else {
                Modifier
            }
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .then(scrollMod)
                    .padding(
                        start = startPad,
                        top = topPad,
                        end = endPad,
                        bottom = maxOf(padding.calculateBottomPadding(), SheetBottomPadding),
                    ),
            verticalArrangement = Arrangement.spacedBy(SheetBlockGap),
            content = content,
        )
        return
    }
    val scroll = rememberScrollState()
    val scrollMod =
        if (scrollable) {
            Modifier.overflowFade(scroll, Orientation.Vertical).verticalScroll(scroll)
        } else {
            Modifier
        }
    Column(modifier = Modifier.fillMaxWidth()) {
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .weight(1f, fill = false)
                    .then(scrollMod)
                    .padding(start = startPad, top = topPad, end = endPad, bottom = SheetBlockGap),
            verticalArrangement = Arrangement.spacedBy(SheetBlockGap),
            content = content,
        )
        Box(
            modifier =
                Modifier.fillMaxWidth()
                    .padding(
                        start = startPad,
                        end = endPad,
                        top = SheetBlockGap,
                        bottom = SheetBottomPadding,
                    ),
        ) {
            bottomBar()
        }
    }
}

/** 玻璃面板（[PageBottomSheet]、[PageDialog]）里的分组卡片，基于 Miuix `GlassCard`，默认横向撑满。 */
@Composable
fun GlassSectionCard(
    modifier: Modifier = Modifier,
    cornerRadius: Dp = GlassCardDefaults.CornerRadius,
    insideMargin: PaddingValues = GlassCardDefaults.InsideMargin,
    content: @Composable ColumnScope.() -> Unit,
) {
    GlassCard(
        modifier = modifier.fillMaxWidth(),
        cornerRadius = cornerRadius,
        insideMargin = insideMargin,
        content = content,
    )
}
