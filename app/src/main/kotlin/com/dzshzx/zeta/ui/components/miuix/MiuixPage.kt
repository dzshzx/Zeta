package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.max
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.layout.WidePageContent
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.VerticalScrollBar
import top.yukonga.miuix.kmp.basic.rememberScrollBarAdapter
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.utils.overScrollVertical
import top.yukonga.miuix.kmp.utils.scrollEndHaptic

@Stable class MiuixPageContentScope(val contentPadding: PaddingValues)

fun Modifier.miuixPageScroll(): Modifier =
    this.scrollEndHaptic().overScrollVertical().fillMaxHeight()

/**
 * Miuix 页面：居中紧凑玻璃顶栏；页面录进背景图（[rememberPageBackdrop]），顶栏和页面上弹出的对话框、菜单拿它做毛玻璃，并统一托管页面级毛玻璃静止冻结与触摸交互解冻。
 * 内容随意排，列表页用 [MiuixPage]。
 */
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
    pageBackdrop: PageLayerBackdrop? = rememberPageBackdrop(),
    blurBlocked: () -> Boolean = { false },
    blurExtraKey: () -> Any? = { null },
    titleContent: (@Composable () -> Unit)? = null,
    content: @Composable (MiuixPageContentScope) -> Unit,
) {
    val windowFocused = LocalWindowInfo.current.isWindowFocused
    val interaction = remember { BlurInteractionTracker() }
    val blurFrozen =
        rememberStaticBlurFrozen(
            backdrop = pageBackdrop,
            interaction = interaction,
            blocked = blurBlocked,
            extraKey = { windowFocused to blurExtraKey() },
        )
    val imePadding = if (windowFocused) Modifier.imePadding() else Modifier
    val imeShown = windowFocused && WindowInsets.ime.getBottom(LocalDensity.current) > 0
    val navBottom = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()
    val bottomInset = if (imeShown) 0.dp else navBottom
    Scaffold(
        modifier =
            modifier
                .fillMaxSize()
                .trackBlurInteraction(interaction)
                .imeInsetBackground(windowFocused)
                .then(imePadding),
        containerColor = Color.Transparent,
        topBar = {
            MiuixPageTopBar(
                title = title,
                subtitle = subtitle,
                backdrop = pageBackdrop,
                onBack = onBack,
                isContentScrolled = isContentScrolled,
                actions = actions,
                bottomContent = topBarBottomContent,
                titleContent = titleContent,
            )
        },
        bottomBar = {
            if (bottomBar != null) {
                MiuixPageBottomBar(
                    pageBackdrop = pageBackdrop,
                    bottomInset = bottomInset,
                    bottomBar = bottomBar,
                )
            }
        },
    ) { innerPadding ->
        val layoutDirection = LocalLayoutDirection.current
        Box(
            Modifier.fillMaxSize()
                .pageBlurSource(
                    pageBackdrop,
                    frozen = blurFrozen,
                    fallbackColor = MiuixTheme.colorScheme.surface,
                ),
        ) {
            WidePageContent { sidePadding ->
                val top = innerPadding.calculateTopPadding() + 12.dp
                val bottom = max(innerPadding.calculateBottomPadding(), bottomInset)
                val start = innerPadding.calculateStartPadding(layoutDirection) + sidePadding
                val end = innerPadding.calculateEndPadding(layoutDirection) + sidePadding
                val scope =
                    remember(top, bottom, start, end) {
                        MiuixPageContentScope(
                            PaddingValues(start = start, top = top, end = end, bottom = bottom),
                        )
                    }
                PageBlurHost(pageBackdrop) { content(scope) }
            }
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

/**
 * 内容是一个列表的 [MiuixPageScaffold]：带页面滚动行为和滚动条，末尾留 32dp。
 *
 * @param subtitle 标题下面的一行小字。
 * @param titleContent 自定义顶栏标题，传入时替代标题和副标题。
 * @param dialogs 页面的对话框和底部面板。放在这里、和列表并排，才拿得到页面背景，也不会在所在的列表项滚出屏幕时被销毁。
 */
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
    blurExtraKey: () -> Any? = { null },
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
        blurBlocked = { listState.isScrollInProgress },
        blurExtraKey = { layoutGeometryFingerprint(listState.layoutInfo) to blurExtraKey() },
    ) { scope ->
        KeepTopOnPrepend(listState)
        Box(Modifier.fillMaxSize()) {
            ProvideSelectionScrollViewport(
                scrollable = listState,
                topInset = scope.contentPadding.calculateTopPadding(),
                bottomInset = scope.contentPadding.calculateBottomPadding(),
                onSelectionChange = onSelectionChange,
                modifier = Modifier.fillMaxSize(),
            ) {
                LazyColumn(
                    state = listState,
                    modifier =
                        Modifier.miuixPageScroll()
                            .invalidateBackdropOnLayoutChange(listState)
                            .then(listModifier),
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
private fun MiuixPageBottomBar(
    pageBackdrop: Backdrop?,
    bottomInset: Dp,
    bottomBar: @Composable () -> Unit,
) {
    val bgModifier = Modifier.bottomBarSurface()
    PageBlurHost(pageBackdrop) {
        EdgeBarHost {
            Layout(
                modifier = Modifier.fillMaxWidth(),
                content = {
                    Box(bgModifier)
                    WidePageContent(fillMaxHeight = false) { sidePadding ->
                        Box(Modifier.padding(horizontal = sidePadding)) { bottomBar() }
                    }
                },
            ) { measurables, constraints ->
                val contentPlaceable = measurables[1].measure(constraints.copy(minHeight = 0))
                val width =
                    contentPlaceable.width.coerceIn(constraints.minWidth, constraints.maxWidth)
                if (contentPlaceable.height == 0) {
                    layout(width, 0) {}
                } else {
                    val totalHeight =
                        (contentPlaceable.height + bottomInset.roundToPx()).coerceIn(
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
}

@Composable
private fun MiuixPageTopBar(
    title: String,
    subtitle: String,
    backdrop: Backdrop?,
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
        backdrop = backdrop,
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
    )
}
