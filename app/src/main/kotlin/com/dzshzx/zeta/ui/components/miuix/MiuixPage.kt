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
import com.dzshzx.zeta.ui.layout.WidePageContent
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.VerticalScrollBar
import top.yukonga.miuix.kmp.basic.rememberScrollBarAdapter
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.utils.overScrollVertical
import top.yukonga.miuix.kmp.utils.scrollEndHaptic

// 页面骨架：iOS 风格的居中紧凑顶栏，宽屏时内容限在居中的最大宽度内；顶栏使用标准渐变色带，
// 栏内玻璃按钮与页面上弹出的对话框、菜单直接采样页面背景（[rememberPageBackdrop]）。窗口有焦点时才给键盘让位，免得输入对话框打开时背景页面提前空出键盘高度。

/** 页面内容排版要用的东西：留白（已含顶栏、导航栏和宽屏两侧）。 */
@Stable class MiuixPageContentScope(val contentPadding: PaddingValues)

/** 页面列表都要的滚动修饰：滚到头的触感、越界回弹。 */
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
    // 键盘弹出时页面已经让到键盘上面，导航栏在键盘后面，底部不再留导航栏的高度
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

/** 在底层被遮挡停绘时仅对软键盘覆盖的底部条带补铺底色，避免悬浮/分屏或透明键盘露出裸窗口底而增加日常整屏重绘。 */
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
    blurExtraKey: () -> Any? = { null },
    dialogs: @Composable () -> Unit = {},
    content: LazyListScope.() -> Unit,
) {
    // 玻璃顶栏照列表实际的位置显出
    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }
    MiuixPageScaffold(
        title = title,
        modifier = modifier,
        subtitle = subtitle,
        onBack = onBack,
        actions = actions,
        topBarBottomContent = topBarBottomContent,
        bottomBar = bottomBar,
        isContentScrolled = scrolled,
        blurBlocked = { listState.isScrollInProgress },
        blurExtraKey = { layoutGeometryFingerprint(listState.layoutInfo) to blurExtraKey() },
    ) { scope ->
        KeepTopOnPrepend(listState)
        Box(Modifier.fillMaxSize()) {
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
            VerticalScrollBar(
                adapter = rememberScrollBarAdapter(listState),
                modifier = Modifier.align(Alignment.CenterEnd).fillMaxHeight(),
                trackPadding = scope.contentPadding,
            )
            dialogs()
        }
    }
}

/** 列表停在最顶时若顶部插入新项导致首可见项仍锚定在原第 0 项，自动滚回顶部把新项露出来。 */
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

/** 页面骨架底栏：底栏有内容高度时同帧铺上渐变色带并留出底部导航栏高度；无内容时收起为 0 高度，不留空带。 */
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

/** 页面骨架的顶栏（[PageTopBar]）：居中紧凑玻璃顶栏，带返回钮。 */
@Composable
private fun MiuixPageTopBar(
    title: String,
    subtitle: String,
    backdrop: Backdrop?,
    onBack: (() -> Unit)?,
    isContentScrolled: Boolean,
    actions: @Composable RowScope.() -> Unit,
    bottomContent: @Composable () -> Unit,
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
    )
}
