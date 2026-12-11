package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.overflowFade
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.glass.GlassBottomSheetDefaults
import top.yukonga.miuix.kmp.glass.GlassCardDefaults
import top.yukonga.miuix.kmp.glass.glassDialogSurface
import top.yukonga.miuix.kmp.layout.BottomSheetDefaults
import top.yukonga.miuix.kmp.layout.BottomSheetOverlayLayout
import top.yukonga.miuix.kmp.layout.DialogSurfaceScope
import top.yukonga.miuix.kmp.overlay.OverlayDialog
import top.yukonga.miuix.kmp.theme.LocalContentColor
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 悬浮圆角玻璃底部面板的四周大圆角。 */
private val SheetCornerRadius = ZetaCorner.Sheet

/** 悬浮面板最大宽度（与 Miuix BottomSheet 默认最大宽度一致）。 */
private val SheetMaxWidth = 640.dp

/** 悬浮面板左右外边距（与卡片分组、对话框和底栏一致）。 */
private val SheetOutsideMargin = DpSize(CardGroupHorizontalPadding, 0.dp)

/** 无键盘时悬浮面板底边在系统手势条之上的额外呼吸留白（与对话框和聊天底栏一致）。 */
private val SheetFloatingNavGap = BottomBarVerticalPadding

/** 键盘弹出时悬浮面板底边与键盘顶沿的呼吸留白。 */
private val SheetFloatingImeGap = 10.dp

/** 无键盘时悬浮面板顶边在状态栏之下保留的呼吸空间（刚好让出顶栏，避免贴进状态栏）。 */
private val SheetTopClearance = 64.dp

/** 键盘弹出时悬浮面板顶边在状态栏之下保留的最小留白。 */
private val SheetTopClearanceIme = 16.dp

/** 悬浮面板限高时的最小兜底高度，防止极端矮屏把标题和按钮栏压塌。 */
private val SheetMinMaxHeight = 180.dp

/** 面板内容块之间的竖向间距。 */
internal val SheetBlockGap = 12.dp

/** 面板底部内部留白（与左右内边距 12dp 等距，保证 32dp 外壳与 20dp 底部按钮同心）。 */
private val SheetBottomPadding = CardGroupHorizontalPadding

@Immutable
private data class SheetWindowMetrics(
    val overlayOutsideBottom: Dp = SheetFloatingNavGap,
    val bottomFloatGap: Dp = SheetFloatingNavGap,
    val imeBottom: Dp = 0.dp,
    val maxHeight: Dp = SheetMinMaxHeight,
)

private class SheetMetricsCache(var value: SheetWindowMetrics)

/**
 * 仅在弹层可见时订阅软键盘与窗口安全区，避免页面里常驻的关闭态弹层在打字期间逐帧重组；关闭退场动画期间沿用上一帧尺寸。 底部占用按键盘与导航栏取较大值，避免键盘弹出/收起经过 `0 <
 * imeBottom < navBottom` 过渡帧时向下跌进导航栏。
 */
@Composable
private fun rememberSheetWindowMetrics(show: Boolean, outsideMargin: DpSize): SheetWindowMetrics {
    val cache = remember { SheetMetricsCache(SheetWindowMetrics()) }
    if (!show) return cache.value
    val density = LocalDensity.current
    val topSafe = barSafeInsets().asPaddingValues().calculateTopPadding()
    val navBottom = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()
    val imeBottom = with(density) { WindowInsets.ime.getBottom(density).toDp() }
    val imeShown = imeBottom > 0.dp
    val navGap = maxOf(outsideMargin.height, SheetFloatingNavGap)
    val floatingGap = if (imeShown) maxOf(outsideMargin.height, SheetFloatingImeGap) else navGap
    val bottomOccupied = maxOf(maxOf(imeBottom, navBottom) + floatingGap, navBottom + navGap)
    val bottomFloatGap = (bottomOccupied - imeBottom).coerceAtLeast(floatingGap)
    val overlayOutsideBottom =
        (bottomOccupied - maxOf(imeBottom, navBottom)).coerceAtLeast(floatingGap)
    val topClearance = topSafe + if (imeShown) SheetTopClearanceIme else SheetTopClearance
    val windowHeight = with(density) { LocalWindowInfo.current.containerSize.height.toDp() }
    val maxHeight = (windowHeight - topClearance - bottomOccupied).coerceAtLeast(SheetMinMaxHeight)
    val next = SheetWindowMetrics(overlayOutsideBottom, bottomFloatGap, imeBottom, maxHeight)
    SideEffect { cache.value = next }
    return next
}

/**
 * 统一的悬浮四边圆角玻璃底部面板（基于 Miuix `BottomSheetOverlayLayout`），内置：
 * - 高可读磨砂玻璃底板（[ClearGlass.panelMaterial]），隔绝底层文字干扰；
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
    val backdrop = LocalPageBackdrop.current
    val liveGlass = ClearGlass.canSampleGlass(backdrop)
    val metrics = rememberSheetWindowMetrics(show, outsideMargin)
    val buttonCorner = (cornerRadius - insideMargin.width).coerceAtLeast(ZetaCorner.Nested)
    val sheetShape = remember(cornerRadius) { clearGlassShape(cornerRadius) }
    val fallbackShape = remember(sheetShape) { glassOutlineShape(sheetShape) }
    val fallbackColor = ClearGlass.panelFallbackColor()
    val fallbackModifier =
        remember(fallbackShape, fallbackColor) {
            Modifier.clip(fallbackShape).background(fallbackColor)
        }
    val resolvedStartAction = rememberGlassHeaderAction(startAction, liveGlass)
    val resolvedEndAction = rememberGlassHeaderAction(endAction, liveGlass)
    val resolvedHeaderBottom =
        remember(headerBottomContent, buttonCorner, liveGlass) {
            headerBottomContent?.let<@Composable () -> Unit, @Composable () -> Unit> { header ->
                {
                    OnGlassPanel(liveGlass) {
                        CompositionLocalProvider(
                            LocalPanelButtonCorner provides buttonCorner,
                            content = header,
                        )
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
            modifier = modifier,
            title = title,
            startAction = resolvedStartAction,
            endAction = resolvedEndAction,
            headerBottomContent = resolvedHeaderBottom,
            bottomBar = bottomBar,
            cornerRadius = cornerRadius,
            buttonCorner = buttonCorner,
            outsideMargin = DpSize(outsideMargin.width, metrics.overlayOutsideBottom),
            insideMargin = insideMargin,
            maxHeight = metrics.maxHeight,
            allowDismiss = allowDismiss,
            scrollable = scrollable,
            onDismissFinished = onDismissFinished,
            backdrop = backdrop,
            liveGlass = liveGlass,
            fallbackColor = fallbackColor,
            fallbackModifier = fallbackModifier,
            content = content,
        )
        return
    }
    // Miuix GlassBottomSheet 写死了底角 0dp 且外边距忽略垂直高度；这里直接调用其底层的公开
    // BottomSheetOverlayLayout，以四边大圆角 GlassShape + 底部悬浮留白实现独立悬浮卡片形态。
    // Miuix TitleAndActionsRow 的居中标题未预留左右按钮避让空间也未限行省略，统一由 SheetHeaderRow 渲染顶栏。
    // BottomSheetColumn 会把调用方 modifier 套在内部 imePadding() 外侧，因此外层限高补回 imeBottom，
    // 让内部扣完软键盘后的卡片净高与 FloatingCardSheet 严格一致且顶边不挤进状态栏。
    BottomSheetOverlayLayout(
        show = show,
        modifier =
            modifier
                .padding(bottom = metrics.bottomFloatGap)
                .heightIn(max = metrics.maxHeight + metrics.imeBottom),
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
        backgroundColor = fallbackColor,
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
        surface = {
            Modifier.clearPanelGlass(
                backdrop = backdrop,
                shape = sheetShape,
                fallback = fallbackModifier,
                scrimColor = scrimColor,
            )
        },
    ) { padding ->
        SheetBody(
            padding = padding,
            buttonCorner = buttonCorner,
            liveGlass = liveGlass,
            scrollable = scrollable,
            bottomBar = bottomBar,
            content = content,
        )
    }
}

/** 无顶部拖拽条的悬浮圆角卡片弹层：固定停靠屏幕底部，与 [PageBottomSheet] 共用同一套玻璃材质、标题栏与底部固定操作栏。 */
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
    buttonCorner: Dp,
    outsideMargin: DpSize,
    insideMargin: DpSize,
    maxHeight: Dp,
    allowDismiss: Boolean,
    scrollable: Boolean,
    onDismissFinished: (() -> Unit)?,
    backdrop: Backdrop?,
    liveGlass: Boolean,
    fallbackColor: Color,
    fallbackModifier: Modifier,
    content: @Composable ColumnScope.() -> Unit,
) {
    val sampled = ClearGlass.sampleBackdrop(backdrop)
    val surface: @Composable DialogSurfaceScope.() -> Modifier =
        if (sampled != null) {
            glassDialogSurface(
                backdrop = sampled,
                material = ClearGlass.panelMaterial(),
                stroke = ClearGlass.middleStroke(),
                containerColor = fallbackColor,
            )
        } else {
            remember(fallbackModifier) { { fallbackModifier } }
        }
    OverlayDialog(
        show = show,
        modifier = modifier,
        backgroundColor = fallbackColor,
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
        Column(Modifier.fillMaxWidth().heightIn(max = maxHeight)) {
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
                liveGlass = liveGlass,
                scrollable = scrollable,
                bottomBar = bottomBar,
                content = content,
            )
        }
    }
}

/** 底部弹层共用顶栏：居中标题按操作钮预留 48dp 左右避让并单行省略，避免长标题或大字号遮挡左右按钮。 */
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
                fontWeight = FontWeight.Medium,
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
    liveGlass: Boolean,
): (@Composable () -> Unit)? =
    remember(action, liveGlass) {
        action?.let { block -> { SheetHeaderActionHost(liveGlass, block) } }
    }

/** 底部弹层顶栏按钮槽：保持顶栏圆形按钮样式，同时标记 [LocalOnGlassPanel] 禁止按钮在磨砂弹层内二次采样底层页面背景。 */
@Composable
private fun SheetHeaderActionHost(liveGlass: Boolean, content: @Composable () -> Unit) {
    CompositionLocalProvider(
        LocalOnGlassPanel provides true,
        LocalLiveGlassPanel provides liveGlass,
        LocalInGlassTopBar provides true,
        content = content,
    )
}

@Composable
private fun SheetBody(
    padding: PaddingValues,
    buttonCorner: Dp,
    liveGlass: Boolean,
    scrollable: Boolean,
    bottomBar: (@Composable () -> Unit)?,
    content: @Composable ColumnScope.() -> Unit,
) {
    OnGlassPanel(liveGlass) {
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
 * 玻璃面板（[PageBottomSheet]、[PageDialog]）里的分组卡片：底色取 [ClearGlass.panelCardColor]，表面采用与玻璃外壳同源的
 * [ContinuousRoundedShape]（默认 20dp，与 32dp 面板 − 12dp 留白同心），并同步向内部下发选项行缩进与嵌套按钮圆角，避免卡内按钮圆角大于卡片。
 */
@Composable
fun GlassSectionCard(
    modifier: Modifier = Modifier,
    cornerRadius: Dp = ZetaCorner.Surface,
    insideMargin: PaddingValues = GlassCardDefaults.InsideMargin,
    content: @Composable ColumnScope.() -> Unit,
) {
    val containerColor = ClearGlass.panelCardColor()
    val shape = remember(cornerRadius) { ContinuousRoundedShape(cornerRadius) }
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
