package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.Stable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.isTraversalGroup
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.max
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.layout.WidePageContent
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.VerticalScrollBar
import top.yukonga.miuix.kmp.basic.rememberScrollBarAdapter
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.utils.overScrollVertical
import top.yukonga.miuix.kmp.utils.scrollEndHaptic

@Stable class MiuixPageContentScope(val contentPadding: PaddingValues)

/**
 * 挂到最近一层 [MiuixPageScaffold] 同一 `Scaffold` 内的附加对话框（如全屏预览栈顶承载的 `FilePreviewDialogs`）。
 * [MiuixPageScaffold] 在自身 `Scaffold` 内容槽位消费一次，并对子 `content` 与该槽位自身重置为 `null`，防止嵌套
 * [MiuixPageScaffold] 重复渲染。
 */
val LocalScaffoldExtraDialogs: ProvidableCompositionLocal<(@Composable () -> Unit)?> =
    compositionLocalOf {
        null
    }

fun Modifier.miuixPageScroll(): Modifier =
    this.scrollEndHaptic().overScrollVertical().fillMaxHeight()

/** Miuix 页面骨架：顶栏统一走带平滑渐隐色带的居中悬浮 [PageTopBar]，底栏附带对称底边渐隐。 */
@Composable
fun MiuixPageScaffold(
    title: String,
    modifier: Modifier = Modifier,
    subtitle: String = "",
    onBack: (() -> Unit)? = null,
    actions: @Composable RowScope.() -> Unit = {},
    topBarBottomContent: @Composable () -> Unit = {},
    bottomBar: (@Composable () -> Unit)? = null,
    isContentScrolled: Boolean = false,
    titleContent: (@Composable () -> Unit)? = null,
    content: @Composable (MiuixPageContentScope) -> Unit,
) {
    val windowFocused = LocalWindowInfo.current.isWindowFocused
    val density = LocalDensity.current
    val imePadding = if (windowFocused) Modifier.imePadding() else Modifier
    val safeInsets = barSafeInsets()
    val imeInsets = WindowInsets.ime
    val remainingBottomPx: () -> Int =
        remember(windowFocused, density, safeInsets, imeInsets) {
            {
                val safeBottom = safeInsets.getBottom(density)
                val imeBottom = if (windowFocused) imeInsets.getBottom(density) else 0
                (safeBottom - imeBottom).coerceAtLeast(0)
            }
        }
    val hasBottomBar = bottomBar != null
    Scaffold(
        modifier = modifier.fillMaxSize().imeInsetBackground(windowFocused).then(imePadding),
        containerColor = MiuixTheme.colorScheme.surface,
        topBar = {
            MiuixPageTopBar(
                title = title,
                subtitle = subtitle,
                onBack = onBack,
                isContentScrolled = isContentScrolled,
                actions = actions,
                bottomContent = topBarBottomContent,
                titleContent = titleContent,
            )
        },
        bottomBar = {
            if (bottomBar != null) {
                MiuixPageBottomBar(bottomInsetPx = remainingBottomPx, bottomBar = bottomBar)
            }
        },
    ) { innerPadding ->
        WidePageContent(modifier = Modifier.background(MiuixTheme.colorScheme.surface)) {
            sidePadding ->
            val scope =
                remember(innerPadding, sidePadding, density, remainingBottomPx, hasBottomBar) {
                    MiuixPageContentScope(
                        MiuixPagePadding(
                            innerPadding = innerPadding,
                            sidePadding = sidePadding,
                            density = density,
                            remainingBottomPx = remainingBottomPx,
                            hasBottomBar = hasBottomBar,
                        ),
                    )
                }
            Box(
                Modifier.fillMaxSize()
                    .bottomGestureSafeViewport(
                        enabled = !hasBottomBar,
                        bottomInsetPx = remainingBottomPx,
                    ),
            ) {
                CompositionLocalProvider(LocalScaffoldExtraDialogs provides null) { content(scope) }
            }
            ScaffoldExtraDialogsSlot()
        }
    }
}

internal fun Modifier.bottomGestureSafeViewport(
    enabled: Boolean,
    bottomInsetPx: () -> Int,
): Modifier =
    if (!enabled) {
        this
    } else {
        this.layout { measurable, constraints ->
                val inset = bottomInsetPx().coerceAtLeast(0)
                val maxH =
                    if (constraints.hasBoundedHeight) {
                        (constraints.maxHeight - inset).coerceAtLeast(0)
                    } else {
                        Constraints.Infinity
                    }
                val minH =
                    if (
                        constraints.hasBoundedHeight &&
                            constraints.minHeight == constraints.maxHeight
                    ) {
                        maxH
                    } else {
                        constraints.minHeight.coerceAtMost(maxH)
                    }
                val placeable =
                    measurable.measure(constraints.copy(minHeight = minH, maxHeight = maxH))
                val outerW = placeable.width.coerceIn(constraints.minWidth, constraints.maxWidth)
                val outerH = placeable.height.coerceIn(constraints.minHeight, constraints.maxHeight)
                layout(outerW, outerH) { placeable.placeRelative(0, 0) }
            }
            .clipToBounds()
    }

@Composable
private fun ScaffoldExtraDialogsSlot() {
    val extraDialogs = LocalScaffoldExtraDialogs.current ?: return
    CompositionLocalProvider(LocalScaffoldExtraDialogs provides null) { extraDialogs() }
}

@Stable
private class MiuixPagePadding(
    private val innerPadding: PaddingValues,
    private val sidePadding: Dp,
    private val density: Density,
    private val remainingBottomPx: () -> Int,
    private val hasBottomBar: Boolean,
) : PaddingValues {
    override fun calculateLeftPadding(layoutDirection: LayoutDirection): Dp =
        innerPadding.calculateLeftPadding(layoutDirection) + sidePadding

    override fun calculateTopPadding(): Dp = innerPadding.calculateTopPadding() + 12.dp

    override fun calculateRightPadding(layoutDirection: LayoutDirection): Dp =
        innerPadding.calculateRightPadding(layoutDirection) + sidePadding

    override fun calculateBottomPadding(): Dp {
        val remainingDp = with(density) { remainingBottomPx().toDp() }
        return if (hasBottomBar) {
            max(innerPadding.calculateBottomPadding(), remainingDp)
        } else {
            (innerPadding.calculateBottomPadding() - remainingDp).coerceAtLeast(0.dp)
        }
    }
}

@Composable
private fun Modifier.imeInsetBackground(enabled: Boolean): Modifier {
    if (!enabled) return this
    val imeInsets = WindowInsets.ime
    val surfaceColor = MiuixTheme.colorScheme.surface
    return drawBehind {
        val imePx = imeInsets.getBottom(this).toFloat()
        if (imePx > 0f) {
            val h = imePx.coerceAtMost(size.height)
            drawRect(
                color = surfaceColor,
                topLeft = Offset(0f, size.height - h),
                size = Size(size.width, h),
            )
        }
    }
}

/** 内容是一个列表的 [MiuixPageScaffold]：带页面滚动行为和滚动条，末尾留 32dp。 */
@Composable
fun MiuixPage(
    title: String,
    modifier: Modifier = Modifier,
    subtitle: String = "",
    onBack: (() -> Unit)? = null,
    actions: @Composable RowScope.() -> Unit = {},
    topBarBottomContent: @Composable () -> Unit = {},
    bottomBar: (@Composable () -> Unit)? = null,
    listState: LazyListState = rememberLazyListState(),
    listModifier: Modifier = Modifier,
    onSelectionChange: ((Boolean) -> Unit)? = null,
    dialogs: @Composable () -> Unit = {},
    titleContent: (@Composable () -> Unit)? = null,
    content: LazyListScope.() -> Unit,
) {
    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }
    MiuixPageScaffold(
        title = title,
        modifier = modifier,
        subtitle = subtitle,
        onBack = onBack,
        actions = actions,
        topBarBottomContent = topBarBottomContent,
        titleContent = titleContent,
        bottomBar = bottomBar,
        isContentScrolled = scrolled,
    ) { scope ->
        KeepTopOnPrepend(listState)
        Box(Modifier.fillMaxSize()) {
            ProvideSelectionScrollViewport(
                scrollable = listState,
                contentPadding = scope.contentPadding,
                onSelectionChange = onSelectionChange,
                modifier = Modifier.fillMaxSize(),
            ) {
                LazyColumn(
                    state = listState,
                    modifier = Modifier.miuixPageScroll().then(listModifier),
                    contentPadding = scope.contentPadding,
                ) {
                    content()
                    item(key = "miuix_page_tail") { Spacer(Modifier.height(32.dp)) }
                }
            }
            VerticalScrollBar(
                adapter = rememberScrollBarAdapter(listState),
                modifier = Modifier.align(Alignment.CenterEnd).fillMaxHeight(),
                trackPadding = scope.contentPadding,
            )
            dialogs()
        }
    }
}

@Composable
private fun KeepTopOnPrepend(listState: LazyListState) {
    LaunchedEffect(listState) {
        var prevTopKey: Any? = null
        snapshotFlow { listState.readTopAnchor() }
            .collect { state ->
                when {
                    state == null -> prevTopKey = null
                    state.atTop -> prevTopKey = state.anchorKey
                    prevTopKey != null && state.anchorKey == prevTopKey -> {
                        listState.scrollToItem(0)
                        prevTopKey =
                            listState.layoutInfo.visibleItemsInfo.firstOrNull { it.index == 0 }?.key
                    }
                    else -> prevTopKey = null
                }
            }
    }
}

private fun LazyListState.readTopAnchor(): TopAnchor? {
    val index = firstVisibleItemIndex
    return when {
        index == 0 ->
            if (firstVisibleItemScrollOffset == 0) {
                TopAnchor(
                    atTop = true,
                    anchorKey = layoutInfo.visibleItemsInfo.firstOrNull { it.index == 0 }?.key,
                )
            } else {
                null
            }
        isScrollInProgress -> null
        else ->
            TopAnchor(
                atTop = false,
                anchorKey = layoutInfo.visibleItemsInfo.firstOrNull { it.index == index }?.key,
            )
    }
}

private data class TopAnchor(val atTop: Boolean, val anchorKey: Any?)

@Composable
private fun MiuixPageBottomBar(bottomInsetPx: () -> Int, bottomBar: @Composable () -> Unit) {
    val bgModifier = Modifier.bottomBarSurface()
    FloatingBarHost {
        Layout(
            modifier = Modifier.fillMaxWidth().testTag("page_bottom_bar"),
            content = {
                Box(bgModifier)
                WidePageContent(fillMaxHeight = false) { sidePadding ->
                    Box(Modifier.padding(horizontal = sidePadding)) { bottomBar() }
                }
            },
        ) { measurables, constraints ->
            val insetPx = bottomInsetPx().coerceAtLeast(0)
            val contentMaxHeight =
                if (constraints.hasBoundedHeight) {
                    (constraints.maxHeight - insetPx).coerceAtLeast(0)
                } else {
                    Constraints.Infinity
                }
            val contentPlaceable =
                measurables[1].measure(
                    constraints.copy(minHeight = 0, maxHeight = contentMaxHeight),
                )
            val width = contentPlaceable.width.coerceIn(constraints.minWidth, constraints.maxWidth)
            if (contentPlaceable.height == 0) {
                layout(width, 0) {}
            } else {
                val totalHeight =
                    (contentPlaceable.height + insetPx).coerceIn(
                        constraints.minHeight,
                        constraints.maxHeight,
                    )
                val bgPlaceable = measurables[0].measure(Constraints.fixed(width, totalHeight))
                layout(width, totalHeight) {
                    bgPlaceable.placeRelative(0, 0)
                    contentPlaceable.placeRelative(0, 0)
                }
            }
        }
    }
}

@Composable
private fun MiuixPageTopBar(
    title: String,
    subtitle: String,
    onBack: (() -> Unit)?,
    isContentScrolled: Boolean,
    actions: @Composable RowScope.() -> Unit,
    bottomContent: @Composable () -> Unit,
    titleContent: (@Composable () -> Unit)?,
) {
    PageTopBar(
        title = title,
        subtitle = subtitle,
        isContentScrolled = isContentScrolled,
        modifier = Modifier.semantics { isTraversalGroup = true },
        centeredTitle = true,
        navigationIcon = {
            if (onBack != null) {
                IconActionButton(
                    MiuixSymbolIcons.ChevronBackward,
                    Strings.commonBack(),
                    onClick = onBack,
                )
            }
        },
        actions = actions,
        bottomContent = bottomContent,
        titleContent = titleContent,
        absorbEmptyTaps = true,
    )
}
