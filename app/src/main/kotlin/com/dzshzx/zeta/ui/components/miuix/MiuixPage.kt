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
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBars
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
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.max
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.layout.WidePageContent
import com.dzshzx.zeta.ui.layout.rememberIsWideScreen
import top.yukonga.miuix.kmp.basic.MiuixScrollBehavior
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.ScrollBehavior
import top.yukonga.miuix.kmp.basic.VerticalScrollBar
import top.yukonga.miuix.kmp.basic.rememberScrollBarAdapter
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.utils.overScrollVertical
import top.yukonga.miuix.kmp.utils.scrollEndHaptic

// 页面骨架照 Eta 的 ScaffoldPage.kt、AdaptiveTopAppBar.kt（HyperOS 4 的玻璃顶栏）：手机上大标题随上滑折叠，宽屏时是固定的小标题、
// 内容限在居中的最大宽度内；顶栏是渐进模糊的玻璃，模糊的是录进页面背景（[rememberPageBackdrop]）的页面。
// Zeta 的改动：窗口有焦点时才给键盘让位，免得输入对话框打开时背景页面提前空出键盘高度；顶栏是和聊天页共用的 [PageTopBar]。

/** 顶栏样式。 */
enum class MiuixTopBarStyle {
    /** 大标题，上滑折叠；宽屏时是固定的小顶栏。 */
    Large,

    /** 始终是固定的小顶栏。 */
    Small,
}

/** 页面内容排版要用的东西：留白（已含顶栏、导航栏和宽屏两侧）、顶栏的滚动联动。 */
@Stable
class MiuixPageContentScope(
    val contentPadding: PaddingValues,
    val scrollBehavior: ScrollBehavior,
)

/** 页面列表都要的滚动修饰：滚到头的触感、越界回弹（回弹量交给顶栏，玻璃跟着显出）、和顶栏折叠联动。 */
fun Modifier.miuixPageScroll(scope: MiuixPageContentScope): Modifier {
    val state = scope.scrollBehavior.state
    return this.scrollEndHaptic()
        .overScrollVertical(onOffsetChanged = { state.overscrollOffset = it })
        .nestedScroll(scope.scrollBehavior.nestedScrollConnection)
        .fillMaxHeight()
}

/** Miuix 页面：玻璃顶栏；页面录进背景图（[rememberPageBackdrop]），顶栏和页面上弹出的对话框、菜单拿它做毛玻璃。内容随意排，列表页用 [MiuixPage]。 */
@Composable
fun MiuixPageScaffold(
    title: String,
    modifier: Modifier = Modifier,
    onBack: (() -> Unit)? = null,
    topBarStyle: MiuixTopBarStyle = MiuixTopBarStyle.Large,
    actions: @Composable RowScope.() -> Unit = {},
    topBarBottomContent: @Composable () -> Unit = {},
    isContentScrolled: Boolean = false,
    content: @Composable (MiuixPageContentScope) -> Unit,
) {
    val pageBackdrop = rememberPageBackdrop()
    val scrollBehavior = MiuixScrollBehavior()
    val windowFocused = LocalWindowInfo.current.isWindowFocused
    val imePadding = if (windowFocused) Modifier.imePadding() else Modifier
    // 键盘弹出时页面已经让到键盘上面，导航栏在键盘后面，底部不再留导航栏的高度
    val imeShown = windowFocused && WindowInsets.ime.getBottom(LocalDensity.current) > 0
    Scaffold(
        modifier = modifier.fillMaxSize().then(imePadding),
        topBar = {
            MiuixPageTopBar(
                title = title,
                scrollBehavior = scrollBehavior,
                backdrop = pageBackdrop,
                onBack = onBack,
                style = topBarStyle,
                isContentScrolled = isContentScrolled,
                actions = actions,
                bottomContent = topBarBottomContent,
            )
        },
    ) { innerPadding ->
        val layoutDirection = LocalLayoutDirection.current
        val navBottom = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()
        Box(Modifier.fillMaxSize().pageBlurSource(pageBackdrop)) {
            WidePageContent { sidePadding ->
                val top = innerPadding.calculateTopPadding() + 12.dp
                val bottom =
                    if (imeShown) 0.dp else max(innerPadding.calculateBottomPadding(), navBottom)
                val start = innerPadding.calculateStartPadding(layoutDirection) + sidePadding
                val end = innerPadding.calculateEndPadding(layoutDirection) + sidePadding
                val scope =
                    remember(top, bottom, start, end, scrollBehavior) {
                        MiuixPageContentScope(
                            PaddingValues(start = start, top = top, end = end, bottom = bottom),
                            scrollBehavior,
                        )
                    }
                PageBlurHost(pageBackdrop) { content(scope) }
            }
        }
    }
}

/**
 * 内容是一个列表的 [MiuixPageScaffold]：带页面滚动行为和滚动条，末尾留 32dp。
 *
 * @param dialogs 页面的对话框和底部面板。放在这里、和列表并排，才拿得到页面背景，也不会在所在的列表项滚出屏幕时被销毁。
 */
@Composable
fun MiuixPage(
    title: String,
    modifier: Modifier = Modifier,
    onBack: (() -> Unit)? = null,
    topBarStyle: MiuixTopBarStyle = MiuixTopBarStyle.Large,
    actions: @Composable RowScope.() -> Unit = {},
    topBarBottomContent: @Composable () -> Unit = {},
    listState: LazyListState = rememberLazyListState(),
    dialogs: @Composable () -> Unit = {},
    content: LazyListScope.() -> Unit,
) {
    // 玻璃顶栏照列表实际的位置显出，不只看顶栏折叠了多少
    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }
    MiuixPageScaffold(
        title = title,
        modifier = modifier,
        onBack = onBack,
        topBarStyle = topBarStyle,
        actions = actions,
        topBarBottomContent = topBarBottomContent,
        isContentScrolled = scrolled,
    ) { scope ->
        SyncMiuixTopBar(scope, listState)
        KeepTopOnPrepend(scope, listState)
        Box(Modifier.fillMaxSize()) {
            LazyColumn(
                state = listState,
                modifier = Modifier.miuixPageScroll(scope),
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

/** 同步 [MiuixPageScaffold] 顶栏与 [LazyListState] 的折叠偏移，补上程序滚动不走嵌套滚动的情形。 */
@Composable
fun SyncMiuixTopBar(scope: MiuixPageContentScope, listState: LazyListState) {
    // 程序滚动（scrollToItem、animateScrollToItem）不经过嵌套滚动，大标题不跟着折叠，会压在列表上。手动滑动时顶栏先折叠完列表才动，
    // 往回滑时列表先回到顶部顶栏才展开，所以列表离开顶部时顶栏总是折叠的：这里照这一条补上程序滚动的情形。
    // 在 effect 里订阅，不在这里读 scrolled：列表每次离开、回到顶部时页面内容不用多重组一次。
    // 折叠的高度也一起订阅：顶栏量出高度之前它是 -Float.MAX_VALUE，转屏、字号变了它会变，变了要贴到新的值上。
    // 换了一份列表（swarm 看板切分页）而新列表在顶部时展开一次，免得标题停在上一份列表的折叠状态；之后回到顶部的展开仍交给手势
    LaunchedEffect(scope.scrollBehavior, listState) {
        val bar = scope.scrollBehavior.state
        var first = true
        snapshotFlow { listState.canScrollBackward to bar.heightOffsetLimit }
            .collect { (away, limit) ->
                if (away) bar.heightOffset = limit else if (first) bar.heightOffset = 0f
                first = false
            }
    }
}

/** 列表停在最顶时若顶部插入新项导致首可见项仍锚定在原第 0 项，自动滚回顶部把新项露出来，并恢复插项前已展开的大标题。 */
@Composable
private fun KeepTopOnPrepend(scope: MiuixPageContentScope, listState: LazyListState) {
    LaunchedEffect(scope.scrollBehavior, listState) {
        val bar = scope.scrollBehavior.state
        var prevTopKey: Any? = null
        var prevBarExpanded = false
        snapshotFlow { listState.readTopAnchor() }
            .collect { state ->
                when {
                    state == null -> prevTopKey = null
                    state.atTop -> {
                        prevTopKey = state.anchorKey
                        prevBarExpanded = bar.heightOffset == 0f
                    }
                    prevTopKey != null && state.anchorKey == prevTopKey -> {
                        listState.scrollToItem(0)
                        if (prevBarExpanded) bar.heightOffset = 0f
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

/** 页面骨架的顶栏（[PageTopBar]）：手机上大标题可折叠，带返回钮。 */
@Composable
private fun MiuixPageTopBar(
    title: String,
    scrollBehavior: ScrollBehavior,
    backdrop: Backdrop?,
    onBack: (() -> Unit)?,
    style: MiuixTopBarStyle,
    isContentScrolled: Boolean,
    actions: @Composable RowScope.() -> Unit,
    bottomContent: @Composable () -> Unit,
) {
    PageTopBar(
        title = title,
        isContentScrolled = isContentScrolled,
        backdrop = backdrop,
        expandable = style == MiuixTopBarStyle.Large && !rememberIsWideScreen(),
        scrollBehavior = scrollBehavior,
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
