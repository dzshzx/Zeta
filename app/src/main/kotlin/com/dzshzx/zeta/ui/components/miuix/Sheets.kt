package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.WindowInfo
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.overflowFade
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.glass.GlassBottomSheetDefaults
import top.yukonga.miuix.kmp.glass.GlassCardDefaults
import top.yukonga.miuix.kmp.layout.BottomSheetDefaults
import top.yukonga.miuix.kmp.layout.BottomSheetOverlayLayout
import top.yukonga.miuix.kmp.layout.BottomSheetSurfaceScope
import top.yukonga.miuix.kmp.layout.DialogSurfaceScope
import top.yukonga.miuix.kmp.material.GlassShape
import top.yukonga.miuix.kmp.overlay.OverlayDialog
import top.yukonga.miuix.kmp.theme.LocalContentColor
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val SheetCornerRadius = ZetaCorner.Sheet

private val SheetMaxWidth = 640.dp

private val SheetOutsideMargin = DpSize(CardGroupHorizontalPadding, 0.dp)

private val SheetFloatingNavGap = BottomBarVerticalPadding

private val SheetFloatingImeGap = 10.dp

private val SheetTopClearance = 64.dp

private val SheetTopClearanceIme = 16.dp

private val SheetMinMaxHeight = 180.dp

internal val SheetBlockGap = 12.dp

private val SheetBottomPadding = CardGroupHorizontalPadding

private data class SheetWindowMetricsPx(
    val overlayOutsideBottomPx: Int,
    val bottomFloatGapPx: Int,
    val imeBottomPx: Int,
    val maxHeightPx: Int,
)

private class SheetMetricsPxCache(var value: SheetWindowMetricsPx? = null)

/**
 * 在 Layout 阶段读取软键盘、导航栏与窗口高度，避免键盘 120Hz 升降期间引发弹层整树重组；关闭退场动画期间沿用上一帧尺寸。 底部占用按键盘与导航栏取较大值，避免键盘弹出/收起经过 `0
 * < imeBottom < navBottom` 过渡帧时向下跌进导航栏。
 */
private fun Density.resolveSheetWindowMetricsPx(
    show: Boolean,
    outsideMarginHeight: Dp,
    safeInsets: WindowInsets,
    navInsets: WindowInsets,
    imeInsets: WindowInsets,
    windowInfo: WindowInfo,
    cache: SheetMetricsPxCache,
): SheetWindowMetricsPx {
    if (!show)
        cache.value?.let {
            return it
        }
    val topSafePx = safeInsets.getTop(this)
    val navBottomPx = navInsets.getBottom(this)
    val imeBottomPx = imeInsets.getBottom(this)
    val imeShown = imeBottomPx > 0
    val outsideBottomPx = outsideMarginHeight.roundToPx()
    val navGapPx = maxOf(outsideBottomPx, SheetFloatingNavGap.roundToPx())
    val floatingGapPx =
        if (imeShown) maxOf(outsideBottomPx, SheetFloatingImeGap.roundToPx()) else navGapPx
    val bottomOccupiedPx =
        maxOf(maxOf(imeBottomPx, navBottomPx) + floatingGapPx, navBottomPx + navGapPx)
    val bottomFloatGapPx = (bottomOccupiedPx - imeBottomPx).coerceAtLeast(floatingGapPx)
    val overlayOutsideBottomPx =
        (bottomOccupiedPx - maxOf(imeBottomPx, navBottomPx)).coerceAtLeast(floatingGapPx)
    val topClearancePx =
        topSafePx + (if (imeShown) SheetTopClearanceIme else SheetTopClearance).roundToPx()
    val windowHeightPx = windowInfo.containerSize.height
    val maxHeightPx =
        (windowHeightPx - topClearancePx - bottomOccupiedPx).coerceAtLeast(
            SheetMinMaxHeight.roundToPx(),
        )
    val next =
        SheetWindowMetricsPx(
            overlayOutsideBottomPx = overlayOutsideBottomPx,
            bottomFloatGapPx = bottomFloatGapPx,
            imeBottomPx = imeBottomPx,
            maxHeightPx = maxHeightPx,
        )
    if (show) cache.value = next
    return next
}

private fun Modifier.sheetFloatingConstraints(
    show: Boolean,
    outsideMarginHeight: Dp,
    safeInsets: WindowInsets,
    navInsets: WindowInsets,
    imeInsets: WindowInsets,
    windowInfo: WindowInfo,
    cache: SheetMetricsPxCache,
): Modifier = layout { measurable, constraints ->
    val metrics =
        resolveSheetWindowMetricsPx(
            show = show,
            outsideMarginHeight = outsideMarginHeight,
            safeInsets = safeInsets,
            navInsets = navInsets,
            imeInsets = imeInsets,
            windowInfo = windowInfo,
            cache = cache,
        )
    val bottomPadPx = metrics.bottomFloatGapPx
    val availableMaxHeight =
        if (constraints.hasBoundedHeight) {
            (constraints.maxHeight - bottomPadPx).coerceAtLeast(0)
        } else {
            Int.MAX_VALUE
        }
    val sheetMaxHeight = minOf(availableMaxHeight, metrics.maxHeightPx + metrics.imeBottomPx)
    val childMinHeight = constraints.minHeight.coerceAtMost(sheetMaxHeight)
    val placeable =
        measurable.measure(constraints.copy(minHeight = childMinHeight, maxHeight = sheetMaxHeight))
    val layoutHeight =
        (placeable.height + bottomPadPx).coerceIn(constraints.minHeight, constraints.maxHeight)
    layout(placeable.width, layoutHeight) { placeable.placeRelative(0, 0) }
}

private fun Modifier.floatingCardOutsideGap(
    show: Boolean,
    outsideMarginHeight: Dp,
    safeInsets: WindowInsets,
    navInsets: WindowInsets,
    imeInsets: WindowInsets,
    windowInfo: WindowInfo,
    cache: SheetMetricsPxCache,
): Modifier = layout { measurable, constraints ->
    val metrics =
        resolveSheetWindowMetricsPx(
            show = show,
            outsideMarginHeight = outsideMarginHeight,
            safeInsets = safeInsets,
            navInsets = navInsets,
            imeInsets = imeInsets,
            windowInfo = windowInfo,
            cache = cache,
        )
    val bottomGapPx = metrics.overlayOutsideBottomPx
    val childMaxHeight =
        if (constraints.hasBoundedHeight) {
            (constraints.maxHeight - bottomGapPx).coerceAtLeast(0)
        } else {
            constraints.maxHeight
        }
    val childMinHeight = constraints.minHeight.coerceAtMost(childMaxHeight)
    val placeable =
        measurable.measure(constraints.copy(minHeight = childMinHeight, maxHeight = childMaxHeight))
    val layoutHeight =
        (placeable.height + bottomGapPx).coerceIn(constraints.minHeight, constraints.maxHeight)
    layout(placeable.width, layoutHeight) { placeable.placeRelative(0, 0) }
}

private fun Modifier.floatingCardMaxHeight(
    show: Boolean,
    outsideMarginHeight: Dp,
    safeInsets: WindowInsets,
    navInsets: WindowInsets,
    imeInsets: WindowInsets,
    windowInfo: WindowInfo,
    cache: SheetMetricsPxCache,
): Modifier = layout { measurable, constraints ->
    val metrics =
        resolveSheetWindowMetricsPx(
            show = show,
            outsideMarginHeight = outsideMarginHeight,
            safeInsets = safeInsets,
            navInsets = navInsets,
            imeInsets = imeInsets,
            windowInfo = windowInfo,
            cache = cache,
        )
    val clampedMax = minOf(constraints.maxHeight, metrics.maxHeightPx)
    val placeable =
        measurable.measure(
            constraints.copy(
                minHeight = constraints.minHeight.coerceAtMost(clampedMax),
                maxHeight = clampedMax,
            ),
        )
    layout(placeable.width, placeable.height) { placeable.placeRelative(0, 0) }
}

/**
 * 统一的悬浮四边圆角半透明玻璃底部面板（基于 Miuix `BottomSheetOverlayLayout`），内置：
 * - 高可读半透明玻璃底板（[ClearGlass.panelFill] + [clearPanelGlass]），无实时背景模糊；
 * - 四周 32dp 大圆角悬浮形态：无键盘时底边自动停在系统手势条之上 [SheetFloatingNavGap]，弹键盘时由外层避让键盘并保留 [SheetFloatingImeGap]；
 * - 默认保留顶部拖拽条并通过下滑/点暗幕/返回关闭，不渲染重复的右上角关闭圆钮；需要自定义顶栏操作时通过 [startAction]/[endAction] 传入；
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
    showDragHandle: Boolean = true,
    enableNestedScroll: Boolean = true,
    scrollable: Boolean = true,
    onDismissFinished: (() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val safeInsets = barSafeInsets()
    val navInsets = WindowInsets.navigationBars
    val imeInsets = WindowInsets.ime
    val windowInfo = LocalWindowInfo.current
    val metricsCache = remember { SheetMetricsPxCache() }
    val buttonCorner = (cornerRadius - insideMargin.width).coerceAtLeast(ZetaCorner.Nested)
    val sheetShape = remember(cornerRadius) { clearGlassShape(cornerRadius) }
    val panelColor = ClearGlass.panelFill()
    val resolvedStartAction = rememberGlassHeaderAction(startAction)
    val resolvedEndAction = rememberGlassHeaderAction(endAction)
    val resolvedHeaderBottom =
        remember(headerBottomContent, buttonCorner) {
            headerBottomContent?.let<@Composable () -> Unit, @Composable () -> Unit> { header ->
                {
                    OnGlassPanel {
                        CompositionLocalProvider(LocalPanelButtonCorner provides buttonCorner) {
                            Box(Modifier.fillMaxWidth().padding(bottom = SheetBlockGap)) {
                                header()
                            }
                        }
                    }
                }
            }
        }
    // Miuix BottomSheetOverlayLayout 无条件绘制顶部灰色拖拽条（并强制覆写 alpha=0.2f）；
    // 不需要拖拽条时（如仅保留右上角收起钮的待回应弹层）直接走底部停靠的 OverlayDialog，零拖拽条且样式与动效一致。
    if (!showDragHandle) {
        FloatingCardSheet(
            show = show,
            onDismissRequest = onDismissRequest,
            modifier =
                modifier.floatingCardOutsideGap(
                    show = show,
                    outsideMarginHeight = outsideMargin.height,
                    safeInsets = safeInsets,
                    navInsets = navInsets,
                    imeInsets = imeInsets,
                    windowInfo = windowInfo,
                    cache = metricsCache,
                ),
            title = title,
            startAction = resolvedStartAction,
            endAction = resolvedEndAction,
            headerBottomContent = resolvedHeaderBottom,
            bottomBar = bottomBar,
            cornerRadius = cornerRadius,
            sheetShape = sheetShape,
            buttonCorner = buttonCorner,
            outsideMargin = DpSize(outsideMargin.width, 0.dp),
            insideMargin = insideMargin,
            contentMaxHeightModifier =
                Modifier.floatingCardMaxHeight(
                    show = show,
                    outsideMarginHeight = outsideMargin.height,
                    safeInsets = safeInsets,
                    navInsets = navInsets,
                    imeInsets = imeInsets,
                    windowInfo = windowInfo,
                    cache = metricsCache,
                ),
            allowDismiss = allowDismiss,
            scrollable = scrollable,
            onDismissFinished = onDismissFinished,
            panelColor = panelColor,
            content = content,
        )
        return
    }
    val surface: @Composable BottomSheetSurfaceScope.() -> Modifier =
        remember(sheetShape, panelColor) {
            { Modifier.clearPanelGlass(shape = sheetShape, fill = panelColor) }
        }
    BottomSheetOverlayLayout(
        show = show,
        modifier =
            modifier.sheetFloatingConstraints(
                show = show,
                outsideMarginHeight = outsideMargin.height,
                safeInsets = safeInsets,
                navInsets = navInsets,
                imeInsets = imeInsets,
                windowInfo = windowInfo,
                cache = metricsCache,
            ),
        title = null,
        startAction = null,
        endAction = null,
        headerBottomContent = {
            SheetHeaderRow(
                title = title,
                startAction = resolvedStartAction,
                endAction = resolvedEndAction,
                horizontalPadding = 0.dp,
                topPadding = 6.dp,
                minHeight = 0.dp,
            )
            resolvedHeaderBottom?.invoke()
        },
        cornerRadius = cornerRadius,
        dimColor = GlassBottomSheetDefaults.ScrimColor,
        onDismissRequest = onDismissRequest,
        onDismissFinished = onDismissFinished,
        outsideMargin = DpSize(outsideMargin.width, 0.dp),
        insideMargin = insideMargin,
        dragHandleColor = BottomSheetDefaults.dragHandleColor(),
        allowDismiss = allowDismiss,
        enableNestedScroll = enableNestedScroll,
        overlayHeader = false,
        surface = surface,
    ) { padding ->
        SheetBody(
            padding = padding,
            buttonCorner = buttonCorner,
            scrollable = scrollable,
            bottomBar = bottomBar,
            content = content,
        )
    }
}

@Composable
private fun FloatingCardSheet(
    show: Boolean,
    onDismissRequest: () -> Unit,
    modifier: Modifier,
    title: String?,
    startAction: (@Composable () -> Unit)?,
    endAction: (@Composable () -> Unit)?,
    headerBottomContent: (@Composable () -> Unit)?,
    bottomBar: (@Composable () -> Unit)?,
    cornerRadius: Dp,
    sheetShape: GlassShape,
    buttonCorner: Dp,
    outsideMargin: DpSize,
    insideMargin: DpSize,
    contentMaxHeightModifier: Modifier,
    allowDismiss: Boolean,
    scrollable: Boolean,
    onDismissFinished: (() -> Unit)?,
    panelColor: Color,
    content: @Composable ColumnScope.() -> Unit,
) {
    val surface: @Composable DialogSurfaceScope.() -> Modifier =
        remember(sheetShape, panelColor) {
            { Modifier.clearPanelGlass(shape = sheetShape, fill = panelColor) }
        }
    OverlayDialog(
        show = show,
        modifier = modifier,
        onDismissRequest = onDismissRequest.takeIf { allowDismiss },
        onDismissFinished = onDismissFinished,
        outsideMargin = outsideMargin,
        insideMargin = DpSize.Zero,
        maxWidth = SheetMaxWidth,
        largeScreen = false,
        cornerRadius = cornerRadius,
        dimColor = GlassBottomSheetDefaults.ScrimColor,
        surface = surface,
    ) {
        Column(Modifier.fillMaxWidth().then(contentMaxHeightModifier)) {
            SheetHeaderRow(
                title = title,
                startAction = startAction,
                endAction = endAction,
                horizontalPadding = insideMargin.width,
            )
            if (headerBottomContent != null) {
                Box(Modifier.fillMaxWidth().padding(horizontal = insideMargin.width)) {
                    headerBottomContent()
                }
            }
            SheetBody(
                padding = PaddingValues(horizontal = insideMargin.width),
                buttonCorner = buttonCorner,
                scrollable = scrollable,
                bottomBar = bottomBar,
                content = content,
            )
        }
    }
}

@Composable
private fun SheetHeaderRow(
    title: String?,
    startAction: (@Composable () -> Unit)?,
    endAction: (@Composable () -> Unit)?,
    horizontalPadding: Dp,
    topPadding: Dp = 16.dp,
    minHeight: Dp = 40.dp,
) {
    if (title == null && startAction == null && endAction == null) return
    val hasAction = startAction != null || endAction != null
    Box(
        modifier =
            Modifier.fillMaxWidth()
                .padding(
                    start = horizontalPadding,
                    end = horizontalPadding,
                    top = topPadding,
                    bottom = 12.dp,
                )
                .then(
                    if (minHeight > 0.dp) Modifier.defaultMinSize(minHeight = minHeight)
                    else Modifier,
                ),
    ) {
        if (startAction != null) {
            Box(Modifier.align(Alignment.CenterStart)) { startAction() }
        }
        if (title != null) {
            Text(
                text = title,
                modifier =
                    Modifier.align(Alignment.Center)
                        .padding(horizontal = if (hasAction) 48.dp else 0.dp),
                color = MiuixTheme.colorScheme.onSurface,
                fontSize = MiuixTheme.textStyles.title4.fontSize,
                fontWeight = ZetaFontWeight.DialogTitle,
                textAlign = TextAlign.Center,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (endAction != null) {
            Box(Modifier.align(Alignment.CenterEnd)) { endAction() }
        }
    }
}

@Composable
private fun rememberGlassHeaderAction(
    action: (@Composable () -> Unit)?,
): (@Composable () -> Unit)? =
    remember(action) { action?.let { block -> { SheetHeaderActionHost(block) } } }

@Composable
private fun SheetHeaderActionHost(content: @Composable () -> Unit) {
    CompositionLocalProvider(
        LocalOnGlassPanel provides true,
        LocalInGlassTopBar provides true,
        content = content,
    )
}

@Composable
private fun SheetBody(
    padding: PaddingValues,
    buttonCorner: Dp,
    scrollable: Boolean,
    bottomBar: (@Composable () -> Unit)?,
    content: @Composable ColumnScope.() -> Unit,
) {
    OnGlassPanel {
        CompositionLocalProvider(LocalPanelButtonCorner provides buttonCorner) {
            val layoutDirection = LocalLayoutDirection.current
            val startPad = padding.calculateStartPadding(layoutDirection)
            val endPad = padding.calculateEndPadding(layoutDirection)
            val topPad = padding.calculateTopPadding()
            val scrollMod =
                if (scrollable) {
                    val scroll = rememberScrollState()
                    Modifier.overflowFade(scroll).verticalScroll(scroll)
                } else {
                    Modifier
                }
            val bodyColumn: @Composable (Modifier, Dp) -> Unit = { colModifier, bottomPad ->
                Column(
                    modifier =
                        colModifier
                            .fillMaxWidth()
                            .then(scrollMod)
                            .padding(
                                start = startPad,
                                top = topPad,
                                end = endPad,
                                bottom = bottomPad,
                            ),
                    verticalArrangement = Arrangement.spacedBy(SheetBlockGap),
                    content = content,
                )
            }
            if (bottomBar == null) {
                bodyColumn(Modifier, maxOf(padding.calculateBottomPadding(), SheetBottomPadding))
            } else {
                Column(modifier = Modifier.fillMaxWidth()) {
                    bodyColumn(Modifier.weight(1f, fill = false), 0.dp)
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
        }
    }
}

/**
 * 玻璃面板（[PageBottomSheet]、[PageDialog]）里的分组卡片：底色取 [ClearGlass.panelCardColor]，表面采用硬件圆角
 * [SquircleShape]（默认 20dp，与 32dp 面板 − 12dp 留白同心），并同步向内部下发选项行缩进与嵌套按钮圆角，避免卡内按钮圆角大于卡片。
 */
@Composable
fun GlassSectionCard(
    modifier: Modifier = Modifier,
    cornerRadius: Dp = ZetaCorner.Surface,
    insideMargin: PaddingValues = GlassCardDefaults.InsideMargin,
    content: @Composable ColumnScope.() -> Unit,
) {
    val containerColor = ClearGlass.panelCardColor()
    val shape = remember(cornerRadius) { SquircleShape(cornerRadius) }
    val direction = LocalLayoutDirection.current
    val outerHorizontal =
        maxOf(
            insideMargin.calculateStartPadding(direction),
            insideMargin.calculateEndPadding(direction),
        )
    val optionPadding = (CardRowHorizontalPadding - outerHorizontal).coerceAtLeast(0.dp)
    val nestedButtonCorner = (cornerRadius - outerHorizontal).coerceAtLeast(ZetaCorner.Nested)
    Column(
        modifier =
            modifier.fillMaxWidth().clip(shape).background(containerColor).padding(insideMargin),
    ) {
        CompositionLocalProvider(
            LocalContentColor provides MiuixTheme.colorScheme.onSurfaceContainer,
            LocalOptionRowPadding provides optionPadding,
            LocalPanelButtonCorner provides nestedButtonCorner,
        ) {
            content()
        }
    }
}
