package com.dzshzx.zeta.ui.pane

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.core.animateDpAsState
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
import androidx.compose.ui.semantics.isTraversalGroup
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.SessionSearchFocus
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.miuix.BottomBarVerticalPadding
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.FloatingBarHost
import com.dzshzx.zeta.ui.components.miuix.FloatingPillActionGap
import com.dzshzx.zeta.ui.components.miuix.FloatingPillEndInset
import com.dzshzx.zeta.ui.components.miuix.FloatingPillHeight
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageTopBarBottomPadding
import com.dzshzx.zeta.ui.components.miuix.PageTopBarRowHeight
import com.dzshzx.zeta.ui.components.miuix.SearchInputField
import com.dzshzx.zeta.ui.components.miuix.SolidSurface
import com.dzshzx.zeta.ui.components.miuix.TopBarBand
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.barSafeWithImeInsets
import com.dzshzx.zeta.ui.components.miuix.floatingBottomEdgeFade
import com.dzshzx.zeta.ui.components.miuix.solidActionPillSurface

@Composable
internal fun BoxScope.PaneTopOverlay(
    isScrolled: () -> Boolean,
    surface: Color,
    onHeightChanged: (Int) -> Unit,
    bar: @Composable () -> Unit,
) {
    val topInsets = WindowInsetsSides.Top + WindowInsetsSides.Start
    Box(
        modifier =
            Modifier.align(Alignment.TopCenter)
                .fillMaxWidth()
                .semantics { isTraversalGroup = true }
                .onSizeChanged { onHeightChanged(it.height) },
    ) {
        TopBarBand(
            surface = surface,
            visible = isScrolled(),
            modifier = Modifier.matchParentSize(),
        )
        FloatingBarHost {
            Box(
                Modifier.fillMaxWidth().windowInsetsPadding(barSafeInsets().only(topInsets)),
            ) {
                bar()
            }
        }
    }
}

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

@Composable
internal fun BoxScope.PaneBottomOverlay(
    surface: Color,
    onHeightChanged: (Int) -> Unit,
    content: @Composable () -> Unit,
) {
    val bottomInsets = WindowInsetsSides.Bottom + WindowInsetsSides.Start
    val resolvedBottomInsets = barSafeWithImeInsets().only(bottomInsets)
    Box(
        modifier =
            Modifier.align(Alignment.BottomCenter)
                .fillMaxWidth()
                .semantics { isTraversalGroup = true }
                .floatingBottomEdgeFade(
                    bottomInsets = resolvedBottomInsets,
                    surface = surface,
                    fadeSpan = 48.dp,
                    midStop = 0.72f,
                    midAlpha = 0.92f,
                )
                .onSizeChanged { onHeightChanged(it.height) },
    ) {
        FloatingBarHost {
            Column(
                modifier = Modifier.fillMaxWidth().windowInsetsPadding(resolvedBottomInsets),
            ) {
                content()
            }
        }
    }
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

private const val PaneBottomActionFadeDelayMs = 80

private val PaneBottomActionWidthSpec = ZetaMotion.spatialSnappy(Dp.VisibilityThreshold)

// 等旧图标先淡出再错峰淡入，避免胶囊缩宽期间新旧图标叠影
private val PaneBottomActionEnter =
    fadeIn(animationSpec = ZetaMotion.effectsTweenFast(delayMillis = PaneBottomActionFadeDelayMs))

private val PaneBottomActionExit = fadeOut(animationSpec = ZetaMotion.EffectsFast)

private val PaneBottomActionSizeTransform = SizeTransform(clip = false)

private enum class PaneBottomActionMode {
    Cancel,
    ArchiveAndSettings,
    SettingsOnly,
}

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
    val searchRequest = SessionSearchFocus.request
    LaunchedEffect(searchRequest) {
        if (searchRequest > 0) {
            onSearchExpandedChange(true)
            SessionSearchFocus.consume(searchRequest)
        }
    }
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

@Composable
private fun PaneBottomActionPill(
    mode: PaneBottomActionMode,
    showArchived: Boolean,
    archivedCount: Int,
    onCancelSearch: () -> Unit,
    onShowArchived: (Boolean) -> Unit,
    onOpenSettings: () -> Unit,
) {
    val targetWidth =
        if (mode == PaneBottomActionMode.ArchiveAndSettings) {
            FloatingPillHeight + IconButtonSize.Large.box + FloatingPillActionGap
        } else {
            FloatingPillHeight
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
                .solidActionPillSurface(),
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
                modifier = Modifier.padding(horizontal = FloatingPillEndInset),
                onClick = { if (isTarget) onCancelSearch() },
            )
        }
        PaneBottomActionMode.ArchiveAndSettings -> {
            Row(
                modifier =
                    Modifier.wrapContentWidth(align = Alignment.End, unbounded = true)
                        .padding(horizontal = FloatingPillEndInset),
                horizontalArrangement = Arrangement.spacedBy(FloatingPillActionGap),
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
                modifier = Modifier.padding(horizontal = FloatingPillEndInset),
                onClick = { if (isTarget) onOpenSettings() },
            )
        }
    }
}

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
    SearchInputField(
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
        color = SolidSurface.searchCapsuleFill(),
        elevated = true,
    )
}
