package com.dzshzx.zeta.ui.pane

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.wrapContentWidth
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.BottomBarVerticalPadding
import com.dzshzx.zeta.ui.components.miuix.EdgeBarBackdropHost
import com.dzshzx.zeta.ui.components.miuix.EdgeBarGlass
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.GlassPillActionGap
import com.dzshzx.zeta.ui.components.miuix.GlassPillEndInset
import com.dzshzx.zeta.ui.components.miuix.GlassPillGroupHeight
import com.dzshzx.zeta.ui.components.miuix.GlassSearchInputField
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.PageTopBarBottomPadding
import com.dzshzx.zeta.ui.components.miuix.PageTopBarRowHeight
import com.dzshzx.zeta.ui.components.miuix.TopBarBlurOverhang
import com.dzshzx.zeta.ui.components.miuix.TopBarWithOverhang
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.barSafeWithImeInsets
import com.dzshzx.zeta.ui.components.miuix.bottomBarSurface
import com.dzshzx.zeta.ui.components.miuix.currentGlassBackdrop
import com.dzshzx.zeta.ui.components.miuix.glassActionPillSurface
import com.dzshzx.zeta.ui.components.miuix.paneFieldColor
import com.dzshzx.zeta.ui.components.miuix.rememberEdgeBarGlass
import com.dzshzx.zeta.ui.components.miuix.topBarFallbackScrim
import com.dzshzx.zeta.ui.components.miuix.topBarGlass

/** 侧栏顶部叠层：负责顶部安全区与渐进模糊尾迹，行内高度与边距由 [PaneTopBarRow] 对齐聊天页 [PageTopBar]。 */
@Composable
internal fun BoxScope.PaneTopOverlay(
    backdrop: PageLayerBackdrop?,
    blurEnabled: Boolean,
    isScrolled: () -> Boolean,
    surface: Color,
    onHeightChanged: (Int) -> Unit,
    bar: @Composable () -> Unit,
) {
    val edgeGlass = backdrop?.let { rememberEdgeBarGlass(it) }
    val overhangPx = with(LocalDensity.current) { TopBarBlurOverhang.roundToPx() }
    val topInsets = WindowInsetsSides.Top + WindowInsetsSides.Start
    TopBarWithOverhang(
        modifier =
            Modifier.align(Alignment.TopCenter).fillMaxWidth().onSizeChanged {
                onHeightChanged(it.height)
            },
        overhangPx = overhangPx,
        background = { Box(paneTopBgModifier(edgeGlass, blurEnabled, isScrolled(), surface)) },
        foreground = {
            EdgeBarBackdropHost(edgeGlass?.buttons?.takeIf { blurEnabled }) {
                Box(
                    Modifier.fillMaxWidth().windowInsetsPadding(barSafeInsets().only(topInsets)),
                ) {
                    bar()
                }
            }
        },
    )
}

/** 侧栏顶栏的标准主行壳：最小高度、底部留白与水平边距统一对齐聊天页 [PageTopBar]，供常态与多选顶栏共用，超大字号下允许自适应撑高防裁切。 */
@Composable
internal fun PaneTopBarRow(content: @Composable RowScope.() -> Unit) {
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .padding(bottom = PageTopBarBottomPadding)
                .heightIn(min = PageTopBarRowHeight)
                .padding(horizontal = PaneHorizontalPadding),
        verticalAlignment = Alignment.CenterVertically,
        content = content,
    )
}

/** 侧栏底部浮层容器：渐进模糊贴齐底栏上沿，并向搜索胶囊与操作胶囊组下发边栏背景与玻璃上下文。 */
@Composable
internal fun BoxScope.PaneBottomOverlay(
    backdrop: PageLayerBackdrop?,
    blurEnabled: Boolean,
    surface: Color,
    onHeightChanged: (Int) -> Unit,
    content: @Composable () -> Unit,
) {
    val edgeGlass = backdrop?.let { rememberEdgeBarGlass(it) }
    val bottomInsets = WindowInsetsSides.Bottom + WindowInsetsSides.Start
    Box(
        modifier =
            Modifier.align(Alignment.BottomCenter).fillMaxWidth().onSizeChanged {
                onHeightChanged(it.height)
            },
    ) {
        Box(
            Modifier.matchParentSize()
                .bottomBarSurface(edgeGlass, surface, blurEnabled = blurEnabled),
        )
        EdgeBarBackdropHost(edgeGlass?.buttons?.takeIf { blurEnabled }) {
            Column(
                modifier =
                    Modifier.fillMaxWidth()
                        .windowInsetsPadding(barSafeWithImeInsets().only(bottomInsets)),
            ) {
                content()
            }
        }
    }
}

@Composable
private fun paneTopBgModifier(
    edgeGlass: EdgeBarGlass?,
    blurEnabled: Boolean,
    scrolled: Boolean,
    surface: Color,
): Modifier {
    if (edgeGlass != null) {
        return Modifier.topBarGlass(edgeGlass, surface, visible = blurEnabled && scrolled)
    }
    return if (scrolled) Modifier.topBarFallbackScrim(surface) else Modifier
}

/** 空搜索态下软键盘被系统返回收起时自动退出搜索；已输入关键词时保留搜索结果，由下一次返回退出。 */
@Composable
internal fun DismissEmptySearchOnImeHide(
    active: Boolean,
    queryEmpty: Boolean,
    onDismiss: () -> Unit,
) {
    if (!active) return
    val ime = WindowInsets.ime
    val density = LocalDensity.current
    val currentQueryEmpty by rememberUpdatedState(queryEmpty)
    val currentOnDismiss by rememberUpdatedState(onDismiss)
    LaunchedEffect(ime, density) {
        var seenImeOpen = false
        snapshotFlow { ime.getBottom(density) > 0 }
            .collect { imeOpen ->
                if (imeOpen) {
                    seenImeOpen = true
                } else if (seenImeOpen && currentQueryEmpty) {
                    seenImeOpen = false
                    currentOnDismiss()
                }
            }
    }
}

/** 底栏右侧变形胶囊的宽度过渡时长（ms），单调无过冲，与图标错峰切换对齐。 */
private const val PaneBottomActionWidthAnimMs = 200

/** 底栏右侧图标切换的错峰淡出/淡入时长（ms）：旧图标先淡出后再淡入新图标，避免两套图标重叠。 */
private const val PaneBottomActionFadeOutMs = 80
private const val PaneBottomActionFadeInMs = 120

private val PaneBottomActionWidthSpec =
    tween<Dp>(durationMillis = PaneBottomActionWidthAnimMs, easing = FastOutSlowInEasing)

private val PaneBottomActionEnter =
    fadeIn(
        animationSpec =
            tween(
                durationMillis = PaneBottomActionFadeInMs,
                delayMillis = PaneBottomActionFadeOutMs,
            ),
    )

private val PaneBottomActionExit =
    fadeOut(animationSpec = tween(durationMillis = PaneBottomActionFadeOutMs))

private val PaneBottomActionSizeTransform = SizeTransform(clip = false)

/** 侧栏底栏右侧单玻璃胶囊的三种模式，供宽度过渡与图标错峰切换共享同一状态源。 */
private enum class PaneBottomActionMode {
    Cancel,
    ArchiveAndSettings,
    SettingsOnly,
}

/** 侧栏底部：搜索框与右侧统一的单块液态玻璃操作胶囊（搜索展开时为关闭，常态为归档+设置或单设置）。 */
@Composable
internal fun PaneBottomBar(
    query: String,
    searchExpanded: Boolean,
    onQueryChange: (String) -> Unit,
    onSearchExpandedChange: (Boolean) -> Unit,
    searching: Boolean,
    showArchived: Boolean,
    archivedCount: Int,
    onShowArchived: (Boolean) -> Unit,
    onOpenSettings: () -> Unit,
) {
    val focusManager = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    val mode =
        when {
            searchExpanded -> PaneBottomActionMode.Cancel
            !searching && (showArchived || archivedCount > 0) ->
                PaneBottomActionMode.ArchiveAndSettings
            else -> PaneBottomActionMode.SettingsOnly
        }
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .padding(horizontal = PaneHorizontalPadding, vertical = BottomBarVerticalPadding),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        SearchCapsule(
            query = query,
            expanded = searchExpanded,
            onQueryChange = onQueryChange,
            onExpandedChange = onSearchExpandedChange,
            // 过渡期间确保右侧胶囊内 unbounded 淡出按钮绝不拦截搜索框右缘点击
            modifier = Modifier.weight(1f).zIndex(1f),
        )
        Spacer(Modifier.width(8.dp))
        PaneBottomActionPill(
            mode = mode,
            showArchived = showArchived,
            archivedCount = archivedCount,
            onCancelSearch = {
                onSearchExpandedChange(false)
                onQueryChange("")
                focusManager.clearFocus()
                keyboard?.hide()
            },
            onShowArchived = onShowArchived,
            onOpenSettings = onOpenSettings,
        )
    }
}

/** 侧栏底栏右侧统一玻璃胶囊：在单钮（关闭或仅设置）与双钮（归档+设置）之间沿单块液态玻璃平滑变形。 */
@Composable
private fun PaneBottomActionPill(
    mode: PaneBottomActionMode,
    showArchived: Boolean,
    archivedCount: Int,
    onCancelSearch: () -> Unit,
    onShowArchived: (Boolean) -> Unit,
    onOpenSettings: () -> Unit,
) {
    val backdrop = currentGlassBackdrop()
    val targetWidth =
        if (mode == PaneBottomActionMode.ArchiveAndSettings) {
            GlassPillGroupHeight + IconButtonSize.Large.box + GlassPillActionGap
        } else {
            GlassPillGroupHeight
        }
    val pillWidth =
        animateDpAsState(
            targetValue = targetWidth,
            animationSpec = PaneBottomActionWidthSpec,
            label = "paneBottomActionWidth",
        )
    Box(
        modifier =
            Modifier.layout { measurable, constraints ->
                    val w =
                        pillWidth.value
                            .roundToPx()
                            .coerceIn(constraints.minWidth, constraints.maxWidth)
                    val placeable = measurable.measure(constraints.copy(minWidth = w, maxWidth = w))
                    layout(w, placeable.height) { placeable.placeRelative(0, 0) }
                }
                .glassActionPillSurface(backdrop),
        contentAlignment = Alignment.CenterEnd,
    ) {
        AnimatedContent(
            targetState = mode,
            modifier = Modifier.fillMaxSize().clip(CircleShape),
            transitionSpec = {
                PaneBottomActionEnter togetherWith
                    PaneBottomActionExit using
                    PaneBottomActionSizeTransform
            },
            contentAlignment = Alignment.CenterEnd,
            label = "paneBottomActionIcons",
        ) { shownMode ->
            PaneBottomActionIcons(
                mode = shownMode,
                isTarget = shownMode == mode,
                showArchived = showArchived,
                archivedCount = archivedCount,
                onCancelSearch = onCancelSearch,
                onShowArchived = onShowArchived,
                onOpenSettings = onOpenSettings,
            )
        }
    }
}

@Composable
private fun PaneBottomActionIcons(
    mode: PaneBottomActionMode,
    isTarget: Boolean,
    showArchived: Boolean,
    archivedCount: Int,
    onCancelSearch: () -> Unit,
    onShowArchived: (Boolean) -> Unit,
    onOpenSettings: () -> Unit,
) {
    when (mode) {
        PaneBottomActionMode.Cancel -> {
            FlatIconButton(
                icon = MiuixSymbolIcons.Close1,
                contentDescription = Strings.commonCancel(),
                size = IconButtonSize.Large,
                modifier = Modifier.padding(horizontal = GlassPillEndInset),
                onClick = { if (isTarget) onCancelSearch() },
            )
        }
        PaneBottomActionMode.ArchiveAndSettings -> {
            Row(
                modifier =
                    Modifier.wrapContentWidth(align = Alignment.End, unbounded = true)
                        .padding(horizontal = GlassPillEndInset),
                horizontalArrangement = Arrangement.spacedBy(GlassPillActionGap),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                ArchiveToggle(
                    showArchived = showArchived,
                    archivedCount = archivedCount,
                    onShowArchived = { if (isTarget) onShowArchived(it) },
                )
                FlatIconButton(
                    icon = MiuixSymbolIcons.Settings,
                    contentDescription = Strings.sidebarSettings(),
                    size = IconButtonSize.Large,
                    onClick = { if (isTarget) onOpenSettings() },
                )
            }
        }
        PaneBottomActionMode.SettingsOnly -> {
            FlatIconButton(
                icon = MiuixSymbolIcons.Settings,
                contentDescription = Strings.sidebarSettings(),
                size = IconButtonSize.Large,
                modifier = Modifier.padding(horizontal = GlassPillEndInset),
                onClick = { if (isTarget) onOpenSettings() },
            )
        }
    }
}

/** 归档切换键：看归档时为返回全部，常态为进入归档；在淡出过渡中保持图标不闪空。 */
@Composable
private fun ArchiveToggle(
    showArchived: Boolean,
    archivedCount: Int,
    onShowArchived: (Boolean) -> Unit,
) {
    if (showArchived) {
        FlatIconButton(
            icon = MiuixSymbolIcons.ChevronBackward,
            contentDescription = Strings.sidebarBackToAll(),
            size = IconButtonSize.Large,
            onClick = { onShowArchived(false) },
        )
    } else {
        FlatIconButton(
            icon = ZetaIcons.Archive,
            contentDescription = Strings.sidebarArchivedCount(archivedCount),
            size = IconButtonSize.Large,
            onClick = { onShowArchived(true) },
        )
    }
}

/** 底部的搜索框：纯玻璃搜索输入胶囊，自带搜索图标和清空键；右侧关闭钮由 `PaneBottomActionPill` 统一承载。键盘上的“搜索”只收起键盘，结果随打字出来。 */
@Composable
private fun SearchCapsule(
    query: String,
    expanded: Boolean,
    onQueryChange: (String) -> Unit,
    onExpandedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
    val focusManager = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    GlassSearchInputField(
        query = query,
        onQueryChange = onQueryChange,
        expanded = expanded,
        onExpandedChange = onExpandedChange,
        modifier = modifier,
        label = Strings.sidebarSearch(),
        onSearch = {
            keyboard?.hide()
            focusManager.clearFocus()
        },
        color = paneFieldColor(),
        glass = true,
    )
}
