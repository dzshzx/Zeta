package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.WindowInfo
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.OverflowFadeMaxLength
import com.dzshzx.zeta.ui.components.PanelBringIntoViewBottomClearance
import com.dzshzx.zeta.ui.components.ProvideScrollEdgeBringIntoView
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.overflowFade
import top.yukonga.miuix.kmp.basic.CardDefaults
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.layout.BottomSheetDefaults
import top.yukonga.miuix.kmp.layout.BottomSheetOverlayLayout
import top.yukonga.miuix.kmp.layout.BottomSheetSurfaceScope
import top.yukonga.miuix.kmp.theme.LocalContentColor
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.utils.MiuixPopupUtils

private val SheetMaxWidth = BottomSheetDefaults.maxWidth
private val SheetOutsideMargin = DpSize(ZetaSpacing.Md, 0.dp)
private val SheetInsideMargin = DpSize(ZetaSpacing.Md, 0.dp)
private val SheetFloatingNavGap = ZetaSpacing.Sm
private val SheetFloatingImeGap = ZetaSpacing.Sm
private val SheetTopClearance = 64.dp
private val SheetTopClearanceIme = ZetaSpacing.Lg
private val SheetMinMaxHeight = 180.dp
internal val SheetBlockGap = ZetaSpacing.Md
private val SheetBottomPadding = ZetaSpacing.Md

private data class SheetMetricsPx(
    val overlayOutsideBottomPx: Int,
    val bottomFloatGapPx: Int,
    val imeBottomPx: Int,
    val maxHeightPx: Int,
)

private class SheetMetricsCache(var value: SheetMetricsPx? = null)

private fun Density.resolveSheetMetricsPx(
    show: Boolean,
    outsideMarginHeight: Dp,
    safeInsets: WindowInsets,
    navInsets: WindowInsets,
    imeInsets: WindowInsets,
    windowInfo: WindowInfo,
    cache: SheetMetricsCache,
): SheetMetricsPx {
    if (!show)
        cache.value?.let {
            return it
        }
    val imePx = imeInsets.getBottom(this)
    val navPx = navInsets.getBottom(this)
    val imeShown = imePx > 0
    val outPx = outsideMarginHeight.roundToPx()
    val navGap = maxOf(outPx, SheetFloatingNavGap.roundToPx())
    val floatGap = if (imeShown) maxOf(outPx, SheetFloatingImeGap.roundToPx()) else navGap
    val bottomOccupied = maxOf(maxOf(imePx, navPx) + floatGap, navPx + navGap)
    val topClear =
        safeInsets.getTop(this) +
            (if (imeShown) SheetTopClearanceIme else SheetTopClearance).roundToPx()
    val maxHeightPx =
        (windowInfo.containerSize.height - topClear - bottomOccupied).coerceAtLeast(
            SheetMinMaxHeight.roundToPx(),
        )
    return SheetMetricsPx(
            overlayOutsideBottomPx = (bottomOccupied - maxOf(imePx, navPx)).coerceAtLeast(floatGap),
            bottomFloatGapPx = (bottomOccupied - imePx).coerceAtLeast(floatGap),
            imeBottomPx = imePx,
            maxHeightPx = maxHeightPx,
        )
        .also { if (show) cache.value = it }
}

private enum class SheetFrameRole {
    SheetContainer,
    DialogOutsideGap,
    DialogContentMaxHeight,
}

private fun Modifier.sheetFrameLayout(
    role: SheetFrameRole,
    show: Boolean,
    outsideMarginHeight: Dp,
    safeInsets: WindowInsets,
    navInsets: WindowInsets,
    imeInsets: WindowInsets,
    windowInfo: WindowInfo,
    cache: SheetMetricsCache,
): Modifier = layout { measurable, constraints ->
    val m =
        resolveSheetMetricsPx(
            show,
            outsideMarginHeight,
            safeInsets,
            navInsets,
            imeInsets,
            windowInfo,
            cache,
        )
    val bottomPad =
        when (role) {
            SheetFrameRole.SheetContainer -> m.bottomFloatGapPx
            SheetFrameRole.DialogOutsideGap -> m.overlayOutsideBottomPx
            SheetFrameRole.DialogContentMaxHeight -> 0
        }
    val bounded =
        if (constraints.hasBoundedHeight) (constraints.maxHeight - bottomPad).coerceAtLeast(0)
        else constraints.maxHeight
    val maxH =
        when (role) {
            SheetFrameRole.SheetContainer -> minOf(bounded, m.maxHeightPx + m.imeBottomPx)
            SheetFrameRole.DialogOutsideGap -> bounded
            SheetFrameRole.DialogContentMaxHeight -> minOf(constraints.maxHeight, m.maxHeightPx)
        }
    val p =
        measurable.measure(
            constraints.copy(
                minHeight = constraints.minHeight.coerceAtMost(maxH),
                maxHeight = maxH,
            ),
        )
    val totalH =
        if (bottomPad == 0) p.height
        else (p.height + bottomPad).coerceIn(constraints.minHeight, constraints.maxHeight)
    layout(p.width, totalH) { p.placeRelative(0, 0) }
}

/**
 * 悬浮四角 32dp 圆角轻量半透明陶瓷底部面板（[SolidSurface.panelFill] + `0.75dp` 定向高光描边；IME 高度在 Layout 阶段读取并缓存退场帧尺寸；
 * `showDragHandle = false` 直接托管到 `MiuixPopupUtils.DialogLayout` 规避上游拖拽条覆写与全屏读屏重复朗读）。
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
    cornerRadius: Dp = ZetaCorner.Sheet,
    outsideMargin: DpSize = SheetOutsideMargin,
    insideMargin: DpSize = SheetInsideMargin,
    allowDismiss: Boolean = true,
    showDragHandle: Boolean = true,
    enableNestedScroll: Boolean = true,
    scrollable: Boolean = true,
    liveTitle: Boolean = false,
    onDismissFinished: (() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val safeInsets = barSafeInsets()
    val navInsets = WindowInsets.navigationBars
    val imeInsets = WindowInsets.ime
    val windowInfo = LocalWindowInfo.current
    val cache = remember { SheetMetricsCache() }
    val buttonCorner = (cornerRadius - insideMargin.width).coerceAtLeast(ZetaCorner.Nested)
    val fill = SolidSurface.panelFill()
    val stroke = SolidSurface.panelStrokeColor()
    val dimColor = MiuixTheme.colorScheme.windowDimming
    val latestShow by rememberUpdatedState(show)
    val latestDismiss by rememberUpdatedState(onDismissRequest)
    val guardedDismiss: () -> Unit = remember { { if (latestShow) latestDismiss() } }
    val startSlot = rememberPanelHeaderAction(startAction)
    val endSlot = rememberPanelHeaderAction(endAction)
    val headerBottom: (@Composable () -> Unit)? =
        remember(headerBottomContent, buttonCorner) {
            headerBottomContent?.let { header ->
                {
                    InPanelSurface {
                        CompositionLocalProvider(LocalPanelButtonCorner provides buttonCorner) {
                            Box(Modifier.fillMaxWidth().padding(bottom = SheetBlockGap)) {
                                header()
                            }
                        }
                    }
                }
            }
        }
    if (!showDragHandle) {
        // 无拖拽条悬浮底卡直接托管到 MiuixPopupUtils.DialogLayout，并把点击暗幕收起拆作卡片的同级底层节点，
        // 避开上游 OverlayDialog 在包裹全屏弹层的父节点上挂 semantics { onClick("Dismiss") } 导致的读屏/uiautomator
        // 整屏重复朗读。
        val dialogVisible = remember { mutableStateOf(show) }
        SideEffect { dialogVisible.value = show }
        MiuixPopupUtils.DialogLayout(
            visible = dialogVisible,
            enterTransition =
                fadeIn(ZetaMotion.effectsTweenFast()) +
                    slideInVertically(ZetaMotion.spatialStandard()) { it / 2 },
            exitTransition =
                fadeOut(ZetaMotion.effectsTweenFast()) +
                    slideOutVertically(ZetaMotion.spatialSnappy()) { it / 2 },
            enableWindowDim = true,
            enableAutoLargeScreen = false,
            onDismissFinished = onDismissFinished,
            renderInRootScaffold = true,
        ) {
            BackHandler(enabled = show) { if (allowDismiss) guardedDismiss() }
            Box(Modifier.fillMaxSize().pointerInput(show) { if (!show) swallowAll() }) {
                if (allowDismiss) {
                    Box(
                        Modifier.fillMaxSize().pointerInput(Unit) {
                            detectTapGestures { guardedDismiss() }
                        },
                    )
                }
                Box(
                    modifier =
                        modifier
                            .align(Alignment.BottomCenter)
                            .imePadding()
                            .navigationBarsPadding()
                            .sheetFrameLayout(
                                SheetFrameRole.DialogOutsideGap,
                                show,
                                outsideMargin.height,
                                safeInsets,
                                navInsets,
                                imeInsets,
                                windowInfo,
                                cache,
                            )
                            .padding(horizontal = outsideMargin.width)
                            .widthIn(max = SheetMaxWidth)
                            .fillMaxWidth()
                            .solidPanelSurface(cornerRadius, fill, stroke)
                            .pointerInput(Unit) { detectTapGestures {} },
                ) {
                    val hasHeader = title != null || startSlot != null || endSlot != null
                    Column(
                        Modifier.fillMaxWidth()
                            .sheetFrameLayout(
                                SheetFrameRole.DialogContentMaxHeight,
                                show,
                                outsideMargin.height,
                                safeInsets,
                                navInsets,
                                imeInsets,
                                windowInfo,
                                cache,
                            )
                            .then(
                                if (hasHeader) Modifier.padding(top = insideMargin.height)
                                else Modifier,
                            ),
                    ) {
                        SheetHeaderRow(
                            title,
                            startSlot,
                            endSlot,
                            horizontalPadding = insideMargin.width,
                            liveTitle = liveTitle,
                        )
                        headerBottom?.let {
                            Box(
                                Modifier.fillMaxWidth().padding(horizontal = insideMargin.width),
                            ) {
                                it()
                            }
                        }
                        SheetBody(
                            PaddingValues(
                                start = insideMargin.width,
                                top = if (hasHeader) 0.dp else insideMargin.height,
                                end = insideMargin.width,
                                bottom = insideMargin.height,
                            ),
                            buttonCorner,
                            scrollable,
                            bottomBar,
                            content,
                        )
                    }
                }
            }
        }
        return
    }
    val surface: @Composable BottomSheetSurfaceScope.() -> Modifier =
        remember(cornerRadius, fill, stroke) {
            { Modifier.solidPanelSurface(cornerRadius, fill, stroke) }
        }
    BottomSheetOverlayLayout(
        show = show,
        modifier =
            modifier
                .pointerInput(show) { if (!show) swallowAll() }
                .sheetFrameLayout(
                    SheetFrameRole.SheetContainer,
                    show,
                    outsideMargin.height,
                    safeInsets,
                    navInsets,
                    imeInsets,
                    windowInfo,
                    cache,
                ),
        title = null,
        startAction = null,
        endAction = null,
        headerBottomContent = {
            SheetHeaderRow(
                title,
                startSlot,
                endSlot,
                horizontalPadding = 0.dp,
                topPadding = ZetaSpacing.Xs,
                minHeight = 0.dp,
                liveTitle = liveTitle,
            )
            headerBottom?.invoke()
        },
        cornerRadius = cornerRadius,
        dimColor = dimColor,
        onDismissRequest = guardedDismiss,
        onDismissFinished = onDismissFinished,
        outsideMargin = DpSize(outsideMargin.width, 0.dp),
        insideMargin = insideMargin,
        dragHandleColor = BottomSheetDefaults.dragHandleColor(),
        allowDismiss = allowDismiss,
        enableNestedScroll = enableNestedScroll,
        overlayHeader = false,
        surface = surface,
    ) { padding ->
        SheetBody(padding, buttonCorner, scrollable, bottomBar, content)
    }
}

@Composable
private fun SheetHeaderRow(
    title: String?,
    startAction: (@Composable () -> Unit)?,
    endAction: (@Composable () -> Unit)?,
    horizontalPadding: Dp,
    topPadding: Dp = ZetaSpacing.Lg,
    minHeight: Dp = ZetaControlSize.Lg,
    liveTitle: Boolean = false,
) {
    if (title == null && startAction == null && endAction == null) return
    val hasAction = startAction != null || endAction != null
    Box(
        Modifier.fillMaxWidth()
            .padding(
                start = horizontalPadding,
                end = horizontalPadding,
                top = topPadding,
                bottom = ZetaSpacing.Md,
            )
            .then(
                if (minHeight > 0.dp) Modifier.defaultMinSize(minHeight = minHeight) else Modifier,
            ),
    ) {
        startAction?.let { Box(Modifier.align(Alignment.CenterStart)) { it() } }
        title?.let {
            Text(
                text = it,
                modifier =
                    Modifier.align(Alignment.Center)
                        .padding(horizontal = if (hasAction) ZetaControlSize.Tall else 0.dp)
                        .semantics {
                            heading()
                            if (liveTitle) liveRegion = LiveRegionMode.Polite
                        },
                color = MiuixTheme.colorScheme.onSurface,
                fontSize = MiuixTheme.textStyles.title4.fontSize,
                fontWeight = ZetaFontWeight.DialogTitle,
                textAlign = TextAlign.Center,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        endAction?.let { Box(Modifier.align(Alignment.CenterEnd)) { it() } }
    }
}

@Composable
private fun rememberPanelHeaderAction(
    action: (@Composable () -> Unit)?,
): (@Composable () -> Unit)? =
    remember(action) {
        action?.let { block ->
            {
                CompositionLocalProvider(
                    LocalInPanelSurface provides true,
                    LocalInFloatingBar provides true,
                    content = block,
                )
            }
        }
    }

@Composable
private fun SheetBody(
    padding: PaddingValues,
    buttonCorner: Dp,
    scrollable: Boolean,
    bottomBar: (@Composable () -> Unit)?,
    content: @Composable ColumnScope.() -> Unit,
) {
    InPanelSurface {
        CompositionLocalProvider(LocalPanelButtonCorner provides buttonCorner) {
            val dir = LocalLayoutDirection.current
            val startPad = padding.calculateStartPadding(dir)
            val endPad = padding.calculateEndPadding(dir)
            val topPad = padding.calculateTopPadding()
            val body: @Composable (Modifier, Dp) -> Unit = { mod, bottomPad ->
                if (scrollable) {
                    val parentBringSpec = LocalBringIntoViewSpec.current
                    val scroll = rememberScrollState()
                    ProvideScrollEdgeBringIntoView(
                        scrollState = scroll,
                        topClearance = OverflowFadeMaxLength,
                        bottomClearance = PanelBringIntoViewBottomClearance,
                    ) {
                        Column(
                            mod.fillMaxWidth()
                                .overflowFade(scroll)
                                .verticalScroll(scroll)
                                .padding(startPad, topPad, endPad, bottomPad),
                            verticalArrangement = Arrangement.spacedBy(SheetBlockGap),
                        ) {
                            CompositionLocalProvider(
                                LocalBringIntoViewSpec provides parentBringSpec,
                            ) {
                                content()
                            }
                        }
                    }
                } else {
                    Column(
                        mod.fillMaxWidth().padding(startPad, topPad, endPad, bottomPad),
                        verticalArrangement = Arrangement.spacedBy(SheetBlockGap),
                        content = content,
                    )
                }
            }
            if (bottomBar == null) {
                body(Modifier, maxOf(padding.calculateBottomPadding(), SheetBottomPadding))
            } else {
                Column(Modifier.fillMaxWidth()) {
                    body(Modifier.weight(1f, fill = false), ZetaSpacing.Xs)
                    Box(
                        Modifier.fillMaxWidth()
                            .padding(
                                startPad,
                                SheetBlockGap - ZetaSpacing.Xs,
                                endPad,
                                SheetBottomPadding,
                            ),
                    ) {
                        bottomBar()
                    }
                }
            }
        }
    }
}

/** 面板（[PageBottomSheet]、[PageDialog]）内分组卡片：面板内卡底色（[SolidSurface.panelCardColor]）+ 零离屏超椭圆裁切。 */
@Composable
fun SheetSectionCard(
    modifier: Modifier = Modifier,
    cornerRadius: Dp = ZetaCorner.Surface,
    insideMargin: PaddingValues = CardDefaults.InsideMargin,
    content: @Composable ColumnScope.() -> Unit,
) {
    val dir = LocalLayoutDirection.current
    val outerH =
        maxOf(insideMargin.calculateStartPadding(dir), insideMargin.calculateEndPadding(dir))
    Column(
        modifier
            .fillMaxWidth()
            .clip(rememberSquircleShape(cornerRadius))
            .background(SolidSurface.panelCardColor())
            .padding(insideMargin),
    ) {
        CompositionLocalProvider(
            LocalContentColor provides MiuixTheme.colorScheme.onSurfaceContainer,
            LocalOptionRowPadding provides (CardRowHorizontalPadding - outerH).coerceAtLeast(0.dp),
            LocalPanelButtonCorner provides
                (cornerRadius - outerH).coerceAtLeast(ZetaCorner.Nested),
        ) {
            content()
        }
    }
}

internal suspend fun PointerInputScope.swallowAll(): Unit = awaitPointerEventScope {
    while (true) {
        awaitPointerEvent(PointerEventPass.Initial).changes.forEach { it.consume() }
    }
}
