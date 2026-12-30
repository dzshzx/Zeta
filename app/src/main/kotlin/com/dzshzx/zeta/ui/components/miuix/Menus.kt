package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBars
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.roundToIntRect
import androidx.compose.ui.window.PopupPositionProvider as ComposePopupPositionProvider
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.LocalPageNavigationIsolated
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.ZetaAlpha
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.ZetaElevation
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.swallowPointerWhen
import com.dzshzx.zeta.ui.components.tonalFill
import kotlin.math.roundToInt
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.PlainTooltip
import top.yukonga.miuix.kmp.basic.PopupPositionProvider as MiuixPopupPositionProvider
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.basic.TooltipAnchorPosition
import top.yukonga.miuix.kmp.basic.TooltipBox
import top.yukonga.miuix.kmp.basic.TooltipDefaults
import top.yukonga.miuix.kmp.basic.rememberTooltipState
import top.yukonga.miuix.kmp.squircle.squircleBackground
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.utils.MiuixPopupUtils

@Immutable
data class MenuItem(
    val text: String,
    val icon: ImageVector? = null,
    val onClick: (() -> Unit)? = null,
    val enabled: Boolean = true,
    val alert: Boolean = false,
    val selected: Boolean = false,
    val check: Boolean = true,
    val summary: String? = null,
    val children: List<MenuEntry>? = null,
    val stateDescription: String? = null,
)

@Immutable data class MenuEntry(val items: List<MenuItem>, val enabled: Boolean = true)

/** 锚点下拉菜单（22dp 连续超椭圆 + 锚点弹簧缩放 + 卡片独立投影 + 动态锚点跟随 + IME 避让）。 */
@Composable
fun BoxScope.AnchoredMenu(
    show: Boolean,
    entries: List<MenuEntry>,
    onDismiss: () -> Unit,
    coverAnchor: Boolean = false,
    bottomMarginPx: () -> Int = { 0 },
) =
    anchoredMenu(
        show,
        entries,
        onDismiss,
        alignEnd = false,
        coverAnchor = coverAnchor,
        bottomMarginPx = bottomMarginPx,
    )

/** 延迟构造菜单项的锚点下拉菜单：未打开（`show == false`）时不调用 [entries]、不挂载弹层。 */
@Composable
fun BoxScope.AnchoredMenu(
    show: Boolean,
    entries: () -> List<MenuEntry>,
    onDismiss: () -> Unit,
    coverAnchor: Boolean = false,
    bottomMarginPx: () -> Int = { 0 },
) =
    anchoredMenu(
        show = show,
        entries = entries,
        onDismiss = onDismiss,
        alignEnd = false,
        coverAnchor = coverAnchor,
        bottomMarginPx = bottomMarginPx,
    )

/** 弹出卡片（经 Miuix `PopupLayout` 托管，22dp 连续超椭圆 + 锚点弹簧缩放 + 卡片独立投影 + 均匀全屏压暗）。 */
@Composable
fun BoxScope.AnchoredCardPopup(
    show: Boolean,
    onDismiss: () -> Unit,
    minWidth: Dp = 248.dp,
    maxWidth: Dp = 316.dp,
    maxHeight: Dp = 416.dp,
    contentPadding: PaddingValues =
        PaddingValues(horizontal = ZetaSpacing.Lg, vertical = ZetaSpacing.Md),
    horizontalAlignment: Alignment.Horizontal = Alignment.CenterHorizontally,
    bottomMarginPx: () -> Int = { 0 },
    content: @Composable ColumnScope.() -> Unit,
) {
    val coordsHolder = remember { AnchorCoordsHolder() }
    var anchorBounds by remember(show) { mutableStateOf(coordsHolder.currentBounds()) }
    Box(
        Modifier.matchParentSize()
            .onPlaced { coords -> coordsHolder.coords = coords }
            .then(
                if (show) {
                    Modifier.onGloballyPositioned { coords ->
                        coordsHolder.coords = coords
                        if (coords.isAttached) anchorBounds = coordsHolder.currentBounds()
                    }
                } else {
                    Modifier
                },
            ),
    )
    val provider = remember {
        AnchoredMenuPositionProvider(alignEnd = false, maxAnchorCenterWidthPx = Int.MAX_VALUE)
    }
    AnchoredPopupOverlay(
        show = show,
        anchorBounds = { anchorBounds },
        provider = provider,
        enableWindowDim = true,
        bottomMarginPx = bottomMarginPx,
        onDismissRequest = onDismiss,
        minWidth = minWidth,
        maxHeight = maxHeight,
    ) {
        Column(
            Modifier.widthIn(minWidth, maxWidth)
                .floatingSquircleSurface(
                    fill = SolidSurface.secondaryPopupFill(),
                    cornerRadius = MenuPopupCorner,
                    elevation = ZetaElevation.Menu,
                    shadowShape = MenuPopupShadowShape,
                )
                .padding(contentPadding),
            horizontalAlignment = horizontalAlignment,
        ) {
            InPanelSurface { content() }
        }
    }
}

private class LazyEntriesHolder(var groups: List<MenuEntry> = emptyList())

@Composable
internal fun BoxScope.anchoredMenu(
    show: Boolean,
    entries: List<MenuEntry>,
    onDismiss: () -> Unit,
    alignEnd: Boolean,
    coverAnchor: Boolean = false,
    bottomMarginPx: () -> Int = { 0 },
    onDismissFinished: (() -> Unit)? = null,
    onPicked: () -> Unit = {},
    animateInitialOpen: Boolean = false,
) {
    val groups = remember(entries) { entries.filter { it.items.isNotEmpty() } }
    anchoredMenuCore(
        show = show,
        resolveGroups = { groups },
        onDismiss = onDismiss,
        alignEnd = alignEnd,
        coverAnchor = coverAnchor,
        bottomMarginPx = bottomMarginPx,
        onDismissFinished = onDismissFinished,
        onPicked = onPicked,
        animateInitialOpen = animateInitialOpen,
    )
}

@Composable
internal fun BoxScope.anchoredMenu(
    show: Boolean,
    entries: () -> List<MenuEntry>,
    onDismiss: () -> Unit,
    alignEnd: Boolean,
    coverAnchor: Boolean = false,
    bottomMarginPx: () -> Int = { 0 },
    onDismissFinished: (() -> Unit)? = null,
    onPicked: () -> Unit = {},
) {
    val holder = remember { LazyEntriesHolder() }
    anchoredMenuCore(
        show = show,
        resolveGroups = {
            if (show) entries().filter { it.items.isNotEmpty() }.also { holder.groups = it }
            else holder.groups
        },
        onDismiss = onDismiss,
        alignEnd = alignEnd,
        coverAnchor = coverAnchor,
        bottomMarginPx = bottomMarginPx,
        onDismissFinished = {
            holder.groups = emptyList()
            onDismissFinished?.invoke()
        },
        onPicked = onPicked,
    )
}

@Composable
private fun BoxScope.anchoredMenuCore(
    show: Boolean,
    resolveGroups: () -> List<MenuEntry>,
    onDismiss: () -> Unit,
    alignEnd: Boolean,
    coverAnchor: Boolean = false,
    bottomMarginPx: () -> Int = { 0 },
    onDismissFinished: (() -> Unit)? = null,
    onPicked: () -> Unit = {},
    animateInitialOpen: Boolean = false,
) {
    val groups = resolveGroups()
    var openChild by remember { mutableStateOf<Pair<Int, Int>?>(null) }
    val coordsHolder = remember { AnchorCoordsHolder() }
    var anchorBounds by remember(show) { mutableStateOf(coordsHolder.currentBounds()) }
    var anchorWidthPx by remember { mutableIntStateOf(0) }
    val latestShow by rememberUpdatedState(show)
    if (show || openChild != null) {
        LaunchedEffect(show) { if (!show) openChild = null }
    }
    Box(
        Modifier.matchParentSize()
            .onPlaced { coords ->
                coordsHolder.coords = coords
                if (coverAnchor) anchorWidthPx = coords.size.width
                if (show && anchorBounds == IntRect.Zero && coords.isAttached) {
                    anchorBounds = coordsHolder.currentBounds()
                }
            }
            .then(
                if (show) {
                    Modifier.onGloballyPositioned { coords ->
                        coordsHolder.coords = coords
                        if (coverAnchor && coords.isAttached) anchorWidthPx = coords.size.width
                        if (coords.isAttached) anchorBounds = coordsHolder.currentBounds()
                    }
                } else {
                    Modifier
                },
            ),
    )
    val density = LocalDensity.current
    val maxCenterPx = with(density) { MenuMaxWidth.roundToPx() }
    val minWidth =
        if (coverAnchor && anchorWidthPx > 0)
            with(density) { anchorWidthPx.toDp() }.coerceIn(MenuMinWidth, MenuMaxWidth)
        else MenuMinWidth
    val maxHeight =
        rememberAvailableMenuHeight(
            anchorBounds.top,
            anchorBounds.bottom,
            bottomMarginPx,
            coverAnchor = coverAnchor,
        )
    val provider =
        remember(alignEnd, maxCenterPx) { AnchoredMenuPositionProvider(alignEnd, maxCenterPx) }
    val pick: (MenuItem) -> Unit = { item ->
        if (latestShow) {
            onPicked()
            openChild = null
            item.onClick?.invoke()
            onDismiss()
        }
    }
    AnchoredPopupOverlay(
        show = show,
        anchorBounds = { anchorBounds },
        provider = provider,
        alignment =
            if (alignEnd) MiuixPopupPositionProvider.Align.End
            else MiuixPopupPositionProvider.Align.Start,
        enableWindowDim = true,
        bottomMarginPx = bottomMarginPx,
        onDismissRequest = onDismiss,
        onDismissFinished = {
            openChild = null
            onDismissFinished?.invoke()
        },
        minWidth = minWidth,
        maxHeight = maxHeight,
        animateInitialOpen = animateInitialOpen,
    ) {
        MenuPanel(
            minWidth = minWidth,
            maxHeight = maxHeight,
            dimmed = openChild != null,
        ) {
            MenuGroupRows(
                groups,
                allowChildren = true,
                showPrimary = show,
                openChild = openChild,
                bottomMarginPx = bottomMarginPx,
                onOpenChild = { if (latestShow) openChild = it },
                onCloseChild = { if (latestShow) openChild = null },
                onPick = pick,
            )
        }
    }
}

private class PopupPivotHolder(var origin: TransformOrigin = TransformOrigin.Center)

private class AnchorBoundsHolder(var value: IntRect = IntRect.Zero)

private class AnchorCoordsHolder {
    var coords: LayoutCoordinates? = null
    var lastBounds: IntRect = IntRect.Zero

    fun currentBounds(): IntRect {
        val attached = coords?.takeIf { it.isAttached } ?: return lastBounds
        return attached.boundsInWindow().roundToIntRect().also { lastBounds = it }
    }
}

/**
 * 托管于 `MiuixPopupUtils.PopupLayout` 的锚点弹层宿主：
 * - 不经上游 `ListPopupContentImpl` 写死的 16dp 圆角与 0.15× 缩放裁剪，确保展开全程保持 22dp 连续超椭圆不发方；
 * - 全屏压暗层零阴影保证四边绝对均匀，阴影直接挂在菜单卡片本身且永不被裁剪；
 * - 动画进度只在 `graphicsLayer` 读取，展开/收起零重组；完整支持动态锚点跟随、IME 避让与二级菜单 LIFO 返回键。
 */
@Composable
private fun AnchoredPopupOverlay(
    show: Boolean,
    anchorBounds: () -> IntRect,
    provider: MiuixPopupPositionProvider,
    alignment: MiuixPopupPositionProvider.Align = MiuixPopupPositionProvider.Align.Start,
    enableWindowDim: Boolean = true,
    bottomMarginPx: () -> Int = { 0 },
    onDismissRequest: () -> Unit,
    onDismissFinished: (() -> Unit)? = null,
    minWidth: Dp = MenuMinWidth,
    maxHeight: Dp = MenuMaxHeight,
    animateInitialOpen: Boolean = false,
    content: @Composable () -> Unit,
) {
    var mounted by remember { mutableStateOf(show) }
    var startExpanded by remember { mutableStateOf(show && !animateInitialOpen) }
    if (show && !mounted) mounted = true
    if (!mounted) return

    val hostVisible = remember { mutableStateOf(true) }
    val progress = remember { Animatable(if (startExpanded) 1f else 0f) }
    val guardedDismiss = rememberGuardedAction(show, onDismissRequest)
    val latestDismissFinished by rememberUpdatedState(onDismissFinished)
    val latestAnchorBounds by rememberUpdatedState(anchorBounds)
    val latestBottomMarginState = rememberUpdatedState(bottomMarginPx)
    val pageBlocked = LocalPageOccluded.current || LocalPageNavigationIsolated.current

    LaunchedEffect(show, pageBlocked) {
        if (show && pageBlocked) {
            guardedDismiss()
        }
    }

    LaunchedEffect(show) {
        if (show) {
            hostVisible.value = true
            progress.animateTo(1f, ZetaMotion.SpatialSnappy)
        } else {
            progress.animateTo(0f, ZetaMotion.effectsTweenFast())
            startExpanded = false
            hostVisible.value = false
            mounted = false
            latestDismissFinished?.invoke()
        }
    }

    MiuixPopupUtils.PopupLayout(
        visible = hostVisible,
        enterTransition = EnterTransition.None,
        exitTransition = ExitTransition.None,
        enableWindowDim = false,
        enableBackHandler = false,
        renderInRootScaffold = true,
    ) {
        val systemBars = WindowInsets.systemBars
        val displayCutout = WindowInsets.displayCutout
        val ime = WindowInsets.ime
        val safeInsets =
            remember(systemBars, displayCutout, ime, latestBottomMarginState) {
                systemBars
                    .union(displayCutout)
                    .union(ime)
                    .union(BottomReservedInsets { latestBottomMarginState.value() })
            }
        val windowInfo = LocalWindowInfo.current
        val pivotHolder = remember { PopupPivotHolder() }
        BackHandler(enabled = show) { guardedDismiss() }
        var overlayOrigin by remember { mutableStateOf(Offset.Zero) }
        Box(
            Modifier.fillMaxSize().swallowPointerWhen(!show).onGloballyPositioned { coords ->
                if (coords.isAttached) overlayOrigin = coords.positionInWindow()
            },
        ) {
            if (enableWindowDim) {
                Box(
                    Modifier.fillMaxSize()
                        .graphicsLayer { alpha = progress.value.coerceIn(0f, 1f) }
                        .background(MiuixTheme.colorScheme.windowDimming),
                )
            }
            if (show) {
                Box(
                    Modifier.fillMaxSize().pointerInput(Unit) {
                        detectTapGestures { guardedDismiss() }
                    },
                )
            }
            Box(
                Modifier.fillMaxSize().layout { measurable, constraints ->
                    val marginPadding = provider.getMargins()
                    val popupMargin =
                        IntRect(
                            left = marginPadding.calculateLeftPadding(layoutDirection).roundToPx(),
                            top = marginPadding.calculateTopPadding().roundToPx(),
                            right =
                                marginPadding.calculateRightPadding(layoutDirection).roundToPx(),
                            bottom = marginPadding.calculateBottomPadding().roundToPx(),
                        )
                    val containerSize = windowInfo.containerSize
                    val winW =
                        if (containerSize.width > 0) containerSize.width else constraints.maxWidth
                    val winH =
                        if (containerSize.height > 0) containerSize.height
                        else constraints.maxHeight
                    val insetL = safeInsets.getLeft(this, layoutDirection)
                    val insetT = safeInsets.getTop(this)
                    val insetR = safeInsets.getRight(this, layoutDirection)
                    val insetB = safeInsets.getBottom(this)
                    val windowBounds =
                        IntRect(
                            left = insetL,
                            top = insetT,
                            right = (winW - insetR).coerceAtLeast(insetL),
                            bottom = (winH - insetB).coerceAtLeast(insetT),
                        )
                    val maxCardW =
                        (windowBounds.width - popupMargin.left - popupMargin.right).coerceAtLeast(1)
                    val maxCardH =
                        minOf(
                                maxHeight.roundToPx(),
                                (windowBounds.height - popupMargin.top - popupMargin.bottom)
                                    .coerceAtLeast(1),
                            )
                            .coerceAtLeast(1)
                    val minCardW = minWidth.roundToPx().coerceAtMost(maxCardW)
                    val placeable =
                        measurable.measure(
                            Constraints(
                                minWidth = minCardW,
                                maxWidth = maxCardW,
                                minHeight = 0,
                                maxHeight = maxCardH,
                            ),
                        )
                    val anchor = latestAnchorBounds()
                    val effectiveAnchor =
                        if (anchor == IntRect.Zero) {
                            IntRect(
                                left = windowBounds.left + windowBounds.width / 2,
                                top = windowBounds.top + windowBounds.height / 2,
                                right = windowBounds.left + windowBounds.width / 2,
                                bottom = windowBounds.top + windowBounds.height / 2,
                            )
                        } else {
                            anchor
                        }
                    val pos =
                        provider.calculatePosition(
                            anchorBounds = effectiveAnchor,
                            windowBounds = windowBounds,
                            layoutDirection = layoutDirection,
                            popupContentSize = IntSize(placeable.width, placeable.height),
                            popupMargin = popupMargin,
                            alignment = alignment,
                        )
                    val anchorCenterX = (effectiveAnchor.left + effectiveAnchor.right) * 0.5f
                    val anchorCenterY = (effectiveAnchor.top + effectiveAnchor.bottom) * 0.5f
                    val pivotX =
                        if (placeable.width > 0) {
                            ((anchorCenterX - pos.x) / placeable.width).coerceIn(0f, 1f)
                        } else {
                            0.5f
                        }
                    val pivotY =
                        if (placeable.height > 0) {
                            ((anchorCenterY - pos.y) / placeable.height).coerceIn(0f, 1f)
                        } else {
                            0f
                        }
                    pivotHolder.origin = TransformOrigin(pivotX, pivotY)
                    val placeX = pos.x - overlayOrigin.x.roundToInt()
                    val placeY = pos.y - overlayOrigin.y.roundToInt()
                    layout(constraints.maxWidth, constraints.maxHeight) {
                        placeable.place(placeX, placeY)
                    }
                },
            ) {
                Box(
                    Modifier.then(
                            if (show) Modifier.pointerInput(Unit) { detectTapGestures {} }
                            else Modifier,
                        )
                        .graphicsLayer {
                            val p = progress.value
                            val s = MenuOpenMinScale + (1f - MenuOpenMinScale) * p
                            scaleX = s
                            scaleY = s
                            alpha = (p * 1.4f).coerceIn(0f, 1f)
                            transformOrigin = pivotHolder.origin
                        },
                ) {
                    content()
                }
            }
        }
    }
}

@Composable
private fun rememberAvailableMenuHeight(
    anchorTopPx: Int,
    anchorBottomPx: Int,
    bottomMarginPx: () -> Int,
    coverAnchor: Boolean = false,
): Dp {
    if (anchorBottomPx <= anchorTopPx) return MenuMaxHeight
    val density = LocalDensity.current
    val windowHeightPx = LocalWindowInfo.current.containerSize.height
    if (windowHeightPx <= 0) return MenuMaxHeight
    val topInsetPx = WindowInsets.systemBars.union(WindowInsets.displayCutout).getTop(density)
    val bottomInsetPx =
        maxOf(
            WindowInsets.systemBars.getBottom(density),
            WindowInsets.ime.getBottom(density),
            bottomMarginPx().coerceAtLeast(0),
        )
    val verticalMarginPx = with(density) { PopupVerticalMargin.roundToPx() }
    val fullAvailable =
        (windowHeightPx - topInsetPx - bottomInsetPx - verticalMarginPx * 2).coerceAtLeast(0)
    if (coverAnchor) {
        return if (fullAvailable > 0) minOf(MenuMaxHeight, with(density) { fullAvailable.toDp() })
        else MenuMaxHeight
    }
    val above = (anchorBottomPx - topInsetPx - verticalMarginPx).coerceAtLeast(0)
    val below = (windowHeightPx - bottomInsetPx - verticalMarginPx - anchorTopPx).coerceAtLeast(0)
    val chosen = maxOf(above, below)
    val minAnchoredPx = with(density) { 160.dp.roundToPx() }
    val effective = if (chosen >= minAnchoredPx) chosen else fullAvailable
    return if (effective > 0) minOf(MenuMaxHeight, with(density) { effective.toDp() })
    else MenuMaxHeight
}

@Composable
private fun MenuPanel(
    minWidth: Dp = MenuMinWidth,
    maxHeight: Dp = MenuMaxHeight,
    dimmed: Boolean = false,
    content: @Composable ColumnScope.() -> Unit,
) {
    val dimFraction by
        animateFloatAsState(
            targetValue = if (dimmed) 1f else 0f,
            animationSpec = ZetaMotion.effectsFast(),
            label = "menuStackedDim",
        )
    val dimAlpha = if (MiuixTheme.colorScheme.isDark) 0.35f else 0.18f
    Column(
        Modifier.width(IntrinsicSize.Max)
            .widthIn(min = minWidth, max = MenuMaxWidth)
            .heightIn(max = maxHeight)
            .floatingSquircleSurface(
                fill = SolidSurface.secondaryPopupFill(),
                cornerRadius = MenuPopupCorner,
                elevation = ZetaElevation.Menu,
                shadowShape = MenuPopupShadowShape,
            )
            .drawWithContent {
                drawContent()
                val alpha = dimAlpha * dimFraction.coerceIn(0f, 1f)
                if (alpha > 0f) drawRect(Color.Black.copy(alpha = alpha))
            }
            .verticalScroll(rememberScrollState())
            .padding(vertical = ZetaSpacing.Sm),
        content = content,
    )
}

@Composable
private fun MenuGroupRows(
    groups: List<MenuEntry>,
    allowChildren: Boolean,
    showPrimary: Boolean,
    openChild: Pair<Int, Int>?,
    bottomMarginPx: () -> Int,
    onOpenChild: (Pair<Int, Int>) -> Unit,
    onCloseChild: () -> Unit,
    onPick: (MenuItem) -> Unit,
) {
    groups.forEachIndexed { groupIndex, entry ->
        if (groupIndex > 0) MenuDivider()
        val iconSlot = entry.items.any { it.icon != null }
        entry.items.forEachIndexed { itemIndex, item ->
            val hasChildren = allowChildren && item.children.orEmpty().any { it.items.isNotEmpty() }
            if (!hasChildren) {
                MenuRow(
                    item,
                    entry.enabled,
                    iconSlot,
                    hasChildren = false,
                    onClick = { onPick(item) },
                )
            } else {
                val itemKey = groupIndex to itemIndex
                val showChild = showPrimary && openChild == itemKey
                val childGroups =
                    remember(item.children) {
                        item.children.orEmpty().filter { it.items.isNotEmpty() }
                    }
                val secProvider = remember {
                    AnchoredMenuPositionProvider(alignEnd = true, maxAnchorCenterWidthPx = 0)
                }
                val childBoundsHolder = remember { AnchorBoundsHolder() }
                var childAnchorBounds by
                    remember(showChild) {
                        mutableStateOf(childBoundsHolder.value)
                    }
                val childMaxHeight =
                    rememberAvailableMenuHeight(
                        childAnchorBounds.top,
                        childAnchorBounds.bottom,
                        bottomMarginPx,
                    )
                Box(
                    Modifier.fillMaxWidth().onGloballyPositioned { coords ->
                        if (!coords.isAttached) return@onGloballyPositioned
                        val rect = coords.boundsInWindow().roundToIntRect()
                        childBoundsHolder.value = rect
                        if (showChild) childAnchorBounds = rect
                    },
                ) {
                    MenuRow(
                        item,
                        entry.enabled,
                        iconSlot,
                        hasChildren = true,
                        onClick = { onOpenChild(itemKey) },
                    )
                    AnchoredPopupOverlay(
                        show = showChild,
                        anchorBounds = { childAnchorBounds },
                        provider = secProvider,
                        alignment = MiuixPopupPositionProvider.Align.End,
                        enableWindowDim = false,
                        bottomMarginPx = bottomMarginPx,
                        onDismissRequest = onCloseChild,
                        maxHeight = childMaxHeight,
                    ) {
                        MenuPanel(maxHeight = childMaxHeight) {
                            MenuRow(
                                MenuItem(item.text, summary = item.summary),
                                groupEnabled = true,
                                iconSlot = false,
                                hasChildren = false,
                                isBack = true,
                                onClick = onCloseChild,
                            )
                            if (childGroups.isNotEmpty()) MenuDivider()
                            MenuGroupRows(
                                childGroups,
                                allowChildren = false,
                                showPrimary = false,
                                openChild = null,
                                bottomMarginPx = bottomMarginPx,
                                onOpenChild = {},
                                onCloseChild = {},
                                onPick = onPick,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun MenuRow(
    item: MenuItem,
    groupEnabled: Boolean,
    iconSlot: Boolean,
    hasChildren: Boolean,
    isBack: Boolean = false,
    onClick: () -> Unit,
) {
    val enabled = groupEnabled && item.enabled
    val scheme = MiuixTheme.colorScheme
    val base =
        when {
            item.alert -> scheme.error
            item.selected && !item.check -> scheme.primary
            else -> scheme.onSurfaceContainer
        }
    val fg = if (enabled) base else base.copy(alpha = ZetaAlpha.Disabled)
    val sub =
        if (enabled) scheme.onSurfaceVariantSummary
        else scheme.onSurfaceVariantSummary.copy(alpha = ZetaAlpha.Disabled)
    Row(
        Modifier.fillMaxWidth()
            .heightIn(min = ZetaControlSize.Touch)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .semantics {
                item.stateDescription?.let { stateDescription = it }
                selected = item.selected
            }
            .padding(horizontal = ZetaSpacing.Lg, vertical = ZetaSpacing.Sm),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Md),
    ) {
        when {
            isBack ->
                Icon(
                    MiuixSymbolIcons.ChevronBackward,
                    null,
                    Modifier.size(ZetaIconSize.Md),
                    scheme.onSurfaceVariantSummary,
                )
            item.icon != null -> Icon(item.icon, null, Modifier.size(ZetaIconSize.Xl), fg)
            iconSlot -> Spacer(Modifier.size(ZetaIconSize.Xl))
        }
        Column(Modifier.weight(1f)) {
            Text(
                item.text,
                style = MiuixTheme.textStyles.body1,
                fontWeight = ZetaFontWeight.ItemTitle,
                color = fg,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            item.summary?.let {
                Text(
                    it,
                    style = MiuixTheme.textStyles.footnote1,
                    color = sub,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        if (hasChildren)
            Icon(MiuixSymbolIcons.ChevronForward, null, Modifier.size(ZetaIconSize.Md), sub)
        else if (item.selected && item.check)
            Icon(
                MiuixSymbolIcons.Ok,
                null,
                Modifier.size(ZetaIconSize.Lg),
                if (enabled) scheme.primary else fg,
            )
    }
}

@Composable
private fun MenuDivider() =
    HorizontalDivider(Modifier.padding(horizontal = ZetaSpacing.Lg, vertical = ZetaSpacing.Sm))

private class BottomReservedInsets(private val bottomPx: () -> Int) : WindowInsets {
    override fun getLeft(density: Density, layoutDirection: LayoutDirection) = 0

    override fun getTop(density: Density) = 0

    override fun getRight(density: Density, layoutDirection: LayoutDirection) = 0

    override fun getBottom(density: Density) = bottomPx().coerceAtLeast(0)
}

private class AnchoredMenuPositionProvider(
    private val alignEnd: Boolean,
    private val maxAnchorCenterWidthPx: Int,
) : MiuixPopupPositionProvider {
    private val margins =
        PaddingValues(horizontal = PopupSafeMargin, vertical = PopupVerticalMargin)

    override fun getMargins(): PaddingValues = margins

    override fun calculatePosition(
        anchorBounds: IntRect,
        windowBounds: IntRect,
        layoutDirection: LayoutDirection,
        popupContentSize: IntSize,
        popupMargin: IntRect,
        alignment: MiuixPopupPositionProvider.Align,
    ): IntOffset {
        val rawX =
            if (alignEnd || anchorBounds.width > maxAnchorCenterWidthPx)
                anchorBounds.right - popupContentSize.width
            else anchorBounds.left + (anchorBounds.width - popupContentSize.width) / 2
        val minX = windowBounds.left + popupMargin.left
        val maxX =
            (windowBounds.right - popupContentSize.width - popupMargin.right).coerceAtLeast(minX)
        val spaceBelow =
            (windowBounds.bottom - popupMargin.bottom - anchorBounds.top).coerceAtLeast(0)
        val spaceAbove = (anchorBounds.bottom - windowBounds.top - popupMargin.top).coerceAtLeast(0)
        val alignTop = popupContentSize.height <= spaceBelow || spaceBelow >= spaceAbove
        val rawY = if (alignTop) anchorBounds.top else anchorBounds.bottom - popupContentSize.height
        val minY = windowBounds.top + popupMargin.top
        val maxY =
            (windowBounds.bottom - popupContentSize.height - popupMargin.bottom).coerceAtLeast(minY)
        return IntOffset(rawX.coerceIn(minX, maxX), rawY.coerceIn(minY, maxY))
    }
}

private val MenuPopupCorner = ZetaCorner.Menu
private val MenuPopupShadowShape: Shape = RoundedCornerShape(MenuPopupCorner.dp)
private const val MenuOpenMinScale = 0.86f
private val MenuMinWidth = 168.dp
private val MenuMaxWidth = 288.dp
private val MenuMaxHeight = 600.dp
private val PopupVerticalMargin = ZetaSpacing.Sm
internal val PopupSafeMargin: Dp = ZetaSpacing.Md

@Composable
fun TopBarMoreMenu(entries: List<MenuEntry>) {
    var expanded by remember { mutableStateOf(false) }
    Box {
        IconActionButton(
            MiuixSymbolIcons.More,
            Strings.componentsMore(),
            holdDownState = expanded,
        ) {
            expanded = true
        }
        AnchoredMenu(expanded, entries, onDismiss = { expanded = false })
    }
}

@Composable
fun RowMoreMenu(
    contentDescription: String,
    entries: List<MenuEntry>,
    modifier: Modifier = Modifier,
    size: IconButtonSize = IconButtonSize.Large,
) {
    var expanded by remember { mutableStateOf(false) }
    Box(modifier) {
        FlatIconButton(
            MiuixSymbolIcons.More,
            contentDescription,
            size,
            holdDownState = expanded,
            tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        ) {
            expanded = true
        }
        anchoredMenu(expanded, entries, onDismiss = { expanded = false }, alignEnd = true)
    }
}

/** 带下拉箭头的入口（设备切换、Agent/模型切换共用），与同 Box 内 [AnchoredMenu] 配合。 */
@Composable
fun DropdownPill(
    text: String,
    chevronDescription: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    leadIcon: ImageVector? = null,
    enabled: Boolean = true,
    showIndication: Boolean = true,
    cornerRadius: ZetaCorner? = null,
    elevated: Boolean = LocalInFloatingBar.current,
) {
    val scheme = MiuixTheme.colorScheme
    val floating = elevated && !LocalInPanelSurface.current
    val disabled = if (floating) scheme.disabledOnSurface else scheme.disabledOnSecondaryVariant
    val surface =
        when {
            floating && cornerRadius == null -> Modifier.solidCapsule()
            floating ->
                Modifier.floatingSquircleSurface(
                    fill = SolidSurface.capsuleFill(),
                    cornerRadius = cornerRadius!!,
                    elevation = FloatingCapsuleShadow,
                )
            cornerRadius == null -> Modifier.clip(CircleShape).background(scheme.tonalFill)
            else -> Modifier.squircleBackground(scheme.tonalFill, cornerRadius.dp)
        }
    val click =
        when {
            !enabled -> Modifier.disabledButton(active = false)
            showIndication ->
                Modifier.clickable(
                    role = Role.Button,
                    onClickLabel = chevronDescription,
                    onClick = onClick,
                )
            else ->
                Modifier.clickable(
                    remember { MutableInteractionSource() },
                    indication = null,
                    role = Role.Button,
                    onClickLabel = chevronDescription,
                    onClick = onClick,
                )
        }
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier =
            modifier
                .heightIn(min = if (elevated) FloatingPillHeight else ZetaControlSize.Md)
                .widthIn(max = PillMaxWidth)
                .then(surface)
                .then(click)
                .padding(
                    start = ZetaSpacing.Md,
                    end = ZetaSpacing.Sm,
                    top = ZetaSpacing.Xs,
                    bottom = ZetaSpacing.Xs,
                ),
    ) {
        if (leadIcon != null) {
            Icon(
                leadIcon,
                null,
                Modifier.size(ZetaIconSize.Md),
                if (enabled) scheme.primary else disabled,
            )
            Spacer(Modifier.width(ZetaSpacing.Sm))
        }
        Text(
            text,
            Modifier.weight(1f, fill = false),
            color = if (enabled) scheme.onBackground else disabled,
            style = MiuixTheme.textStyles.button,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        Spacer(Modifier.width(ZetaSpacing.Xs))
        Icon(
            ZetaIcons.ChevronDown,
            null,
            Modifier.size(ZetaIconSize.Sm),
            if (enabled) scheme.onSurfaceVariantActions else disabled,
        )
    }
}

@Composable
fun AnchoredTooltip(
    text: String,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    position: TooltipAnchorPosition = TooltipAnchorPosition.Above,
    content: @Composable () -> Unit,
) {
    val base = TooltipDefaults.rememberTooltipPositionProvider(position)
    val margin = with(LocalDensity.current) { PopupSafeMargin.roundToPx() }
    TooltipBox(
        positionProvider = remember(base, margin) { SafeMarginPosition(base, margin) },
        tooltip = {
            PlainTooltip {
                Text(
                    text,
                    color = TooltipDefaults.plainTooltipContentColor,
                    style = MiuixTheme.textStyles.body2,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        },
        state = rememberTooltipState(isPersistent = false),
        modifier = modifier,
        enableUserInput = enabled,
        content = content,
    )
}

class SafeMarginPosition(
    private val base: ComposePopupPositionProvider,
    private val margin: Int,
) : ComposePopupPositionProvider {
    override fun calculatePosition(
        anchorBounds: IntRect,
        windowSize: IntSize,
        layoutDirection: LayoutDirection,
        popupContentSize: IntSize,
    ): IntOffset {
        val p = base.calculatePosition(anchorBounds, windowSize, layoutDirection, popupContentSize)
        val max = (windowSize.width - popupContentSize.width - margin).coerceAtLeast(margin)
        return IntOffset(p.x.coerceIn(margin, max), p.y)
    }
}
