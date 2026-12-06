package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import top.yukonga.miuix.kmp.glass.GlassBottomSheet
import top.yukonga.miuix.kmp.glass.GlassBottomSheetDefaults
import top.yukonga.miuix.kmp.glass.GlassCard
import top.yukonga.miuix.kmp.glass.GlassCardDefaults

/** 玻璃底部面板的大圆角（对齐悬浮半屏玻璃面板视觉）。 */
private val SheetCornerRadius = ZetaCorner.XXXXL

/** 玻璃底部面板的左右悬浮外边距：与屏幕边缘留出间距，顶部自带拖拽抓手。 */
private val SheetOutsideMargin = DpSize(12.dp, 0.dp)

/** 面板内容块之间的竖向间距。 */
private val SheetBlockGap = 12.dp

/** 面板内容底部在系统导航栏与输入法之上额外保留的留白。 */
private val SheetBottomPadding = 16.dp

/**
 * 统一的玻璃底部面板（基于 Miuix `GlassBottomSheet`），内置：
 * - 页面背景采样 [LocalPageBackdrop] 与顶栏渐进模糊（`progressiveBlur = backdrop != null`）；
 * - 悬浮大圆角（[SheetCornerRadius]）、左右外边距（[SheetOutsideMargin]）与顶部抓手；
 * - [showCloseButton] 为 true（默认跟随 [allowDismiss]）且未传 [endAction] 时，右上角自动提供统一透明玻璃关闭圆钮；
 * - 标题栏左右操作自动提供 [LocalInGlassTopBar]，内容区与 [bottomBar] 自动提供 [OnGlassPanel]；
 * - [bottomBar] 固定在面板底部且自动避让输入法与系统导航栏，长内容滚动时操作按钮始终可见。
 *
 * [scrollable] 为 true（默认）时正文包在可纵向滚动的列里，滚动时穿过渐进模糊标题栏；正文自带懒加载滚动列表时传 false。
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
                    CompositionLocalProvider(LocalBottomBarBackdrop provides null) {
                        OnGlassPanel(headerBottomContent)
                    }
                }
            }
        }
    GlassBottomSheet(
        onDismissRequest = onDismissRequest,
        show = show,
        backdrop = backdrop,
        modifier = modifier,
        allowDismiss = allowDismiss,
        enableNestedScroll = enableNestedScroll,
        progressiveBlur = backdrop != null,
        title = title,
        startAction = resolvedStartAction,
        endAction = resolvedEndAction,
        headerBottomContent = resolvedHeaderBottom,
        cornerRadius = cornerRadius,
        outsideMargin = outsideMargin,
        insideMargin = insideMargin,
        material = ClearGlass.panelMaterial(),
        stroke = ClearGlass.stroke(),
        onDismissFinished = onDismissFinished,
    ) { padding ->
        CompositionLocalProvider(LocalBottomBarBackdrop provides null) {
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
        LocalBottomBarBackdrop provides null,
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
    val ime = WindowInsets.ime
    val nav = WindowInsets.navigationBars
    val bottomInsets = remember(ime, nav) { ime.union(nav).only(WindowInsetsSides.Bottom) }
    val scrollModifier =
        if (scrollable) Modifier.verticalScroll(rememberScrollState()) else Modifier
    if (bottomBar == null) {
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .then(scrollModifier)
                    .padding(padding)
                    .windowInsetsPadding(bottomInsets)
                    .padding(bottom = SheetBottomPadding),
            verticalArrangement = Arrangement.spacedBy(SheetBlockGap),
            content = content,
        )
        return
    }
    val layoutDirection = LocalLayoutDirection.current
    Column(
        modifier =
            Modifier.fillMaxWidth()
                .windowInsetsPadding(bottomInsets)
                .padding(bottom = SheetBottomPadding),
    ) {
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .weight(1f, fill = false)
                    .then(scrollModifier)
                    .padding(padding),
            verticalArrangement = Arrangement.spacedBy(SheetBlockGap),
            content = content,
        )
        Box(
            modifier =
                Modifier.fillMaxWidth()
                    .padding(
                        start = padding.calculateStartPadding(layoutDirection),
                        end = padding.calculateEndPadding(layoutDirection),
                        top = SheetBlockGap,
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
