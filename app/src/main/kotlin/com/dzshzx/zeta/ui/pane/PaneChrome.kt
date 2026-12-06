package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.ui.components.miuix.EdgeBarGlass
import com.dzshzx.zeta.ui.components.miuix.LocalEdgeBarBackdrop
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.TopBarBlurOverhang
import com.dzshzx.zeta.ui.components.miuix.TopBarWithOverhang
import com.dzshzx.zeta.ui.components.miuix.bottomBarGlass
import com.dzshzx.zeta.ui.components.miuix.rememberEdgeBarGlass
import com.dzshzx.zeta.ui.components.miuix.topBarGlass

/** 侧栏顶部叠层：首行与聊天页顶栏严格等高且共享 [TopBarBlurOverhang] 柔和尾迹，第二行「全部设备」胶囊独立浮在列表上。 */
@Composable
internal fun BoxScope.PaneTopOverlay(
    backdrop: PageLayerBackdrop?,
    blurEnabled: Boolean,
    scrolled: Boolean,
    surface: Color,
    selecting: Boolean,
    hub: ConversationHub,
    onExitReorder: () -> Unit,
    onHeightChanged: (Int) -> Unit,
    bar: @Composable () -> Unit,
) {
    val edgeGlass = backdrop?.let { rememberEdgeBarGlass(it) }
    val overhangPx = with(LocalDensity.current) { TopBarBlurOverhang.roundToPx() }
    val topInsets = WindowInsetsSides.Top + WindowInsetsSides.Start
    Column(
        modifier =
            Modifier.align(Alignment.TopCenter).fillMaxWidth().onSizeChanged {
                onHeightChanged(it.height)
            },
    ) {
        TopBarWithOverhang(
            modifier = Modifier.fillMaxWidth(),
            overhangPx = overhangPx,
            background = { Box(paneTopBgModifier(edgeGlass, blurEnabled, scrolled, surface)) },
            foreground = {
                CompositionLocalProvider(
                    LocalEdgeBarBackdrop provides edgeGlass?.buttons?.takeIf { blurEnabled },
                ) {
                    Box(
                        Modifier.fillMaxWidth()
                            .windowInsetsPadding(WindowInsets.safeDrawing.only(topInsets)),
                    ) {
                        bar()
                    }
                }
            },
        )
        if (!selecting) {
            HostSwitcher(
                hub,
                forList = true,
                onSelected = onExitReorder,
                modifier =
                    Modifier.windowInsetsPadding(
                            WindowInsets.safeDrawing.only(WindowInsetsSides.Start),
                        )
                        .padding(
                            start = PaneHorizontalPadding,
                            end = PaneHorizontalPadding,
                            bottom = 8.dp,
                        ),
            )
        }
    }
}

/** 侧栏底部浮层容器：渐进模糊贴齐底栏上沿，并向搜索胶囊与操作胶囊组下发 [LocalEdgeBarBackdrop]。 */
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
            Modifier.matchParentSize().then(paneBottomBgModifier(edgeGlass, blurEnabled, surface)),
        )
        CompositionLocalProvider(
            LocalEdgeBarBackdrop provides edgeGlass?.buttons?.takeIf { blurEnabled },
        ) {
            Column(
                modifier =
                    Modifier.fillMaxWidth()
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(bottomInsets)),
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
    if (!scrolled) return Modifier
    val brush =
        remember(surface) {
            Brush.verticalGradient(listOf(surface, surface.copy(alpha = 0.85f), Color.Transparent))
        }
    return Modifier.background(brush)
}

@Composable
private fun paneBottomBgModifier(
    edgeGlass: EdgeBarGlass?,
    blurEnabled: Boolean,
    surface: Color,
): Modifier {
    if (edgeGlass != null && blurEnabled) {
        return Modifier.bottomBarGlass(edgeGlass, surface)
    }
    val brush =
        remember(surface) {
            Brush.verticalGradient(listOf(Color.Transparent, surface.copy(alpha = 0.85f), surface))
        }
    return Modifier.background(brush)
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
