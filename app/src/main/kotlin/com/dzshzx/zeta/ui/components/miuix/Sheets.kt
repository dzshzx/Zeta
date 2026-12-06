package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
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
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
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
 * - 标题栏左右操作自动提供 [LocalInGlassTopBar]，内容区自动提供 [OnGlassPanel]；
 * - 底部自动避让输入法与系统导航栏（`ime union navigationBars`）。
 *
 * [scrollable] 为 true（默认）时内容包在可纵向滚动的列里，滚动时内容穿过渐进模糊标题栏；内容自带懒加载滚动列表时传 false。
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
    cornerRadius: Dp = SheetCornerRadius,
    outsideMargin: DpSize = SheetOutsideMargin,
    insideMargin: DpSize = GlassBottomSheetDefaults.InsideMargin,
    allowDismiss: Boolean = true,
    enableNestedScroll: Boolean = true,
    scrollable: Boolean = true,
    onDismissFinished: (() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val backdrop = LocalPageBackdrop.current
    GlassBottomSheet(
        onDismissRequest = onDismissRequest,
        show = show,
        backdrop = backdrop,
        modifier = modifier,
        allowDismiss = allowDismiss,
        enableNestedScroll = enableNestedScroll,
        progressiveBlur = backdrop != null,
        title = title,
        startAction = startAction?.let { action -> { InGlassTopBar(action) } },
        endAction = endAction?.let { action -> { InGlassTopBar(action) } },
        headerBottomContent = {
            if (headerBottomContent != null) OnGlassPanel(headerBottomContent)
        },
        cornerRadius = cornerRadius,
        outsideMargin = outsideMargin,
        insideMargin = insideMargin,
        material = ClearGlass.panelMaterial(),
        stroke = ClearGlass.stroke(),
        onDismissFinished = onDismissFinished,
    ) { padding ->
        OnGlassPanel {
            SheetBody(padding = padding, scrollable = scrollable, content = content)
        }
    }
}

@Composable
private fun InGlassTopBar(content: @Composable () -> Unit) {
    CompositionLocalProvider(LocalInGlassTopBar provides true, content = content)
}

@Composable
private fun SheetBody(
    padding: PaddingValues,
    scrollable: Boolean,
    content: @Composable ColumnScope.() -> Unit,
) {
    val bottomInsets =
        WindowInsets.ime.union(WindowInsets.navigationBars).only(WindowInsetsSides.Bottom)
    val scrollModifier =
        if (scrollable) Modifier.verticalScroll(rememberScrollState()) else Modifier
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
