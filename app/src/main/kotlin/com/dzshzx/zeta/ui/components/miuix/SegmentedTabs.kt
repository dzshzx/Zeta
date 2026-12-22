package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.fill16
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.tonalFill
import top.yukonga.miuix.kmp.basic.TabRowDefaults
import top.yukonga.miuix.kmp.basic.TabRowWithContour
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val SegmentedContourPadding = 5.dp

/**
 * 算给 Miuix `TabRowWithContour` 的内滑块圆角（外槽圆角为该值加 5dp 轮廓留白）：在玻璃面板内跟随 [LocalPanelButtonCorner]
 * 与外框及内容卡片保持同心（底部抽屉外槽 20dp / 滑块 15dp，对话框外槽 16dp / 滑块 11dp）；普通页面维持 Miuix 默认 8dp。
 */
internal fun segmentedTabCornerRadius(onGlassPanel: Boolean, panelCorner: Dp): Dp =
    if (onGlassPanel) {
        (panelCorner - SegmentedContourPadding).coerceAtLeast(
            TabRowDefaults.TabRowWithContourCornerRadius,
        )
    } else {
        TabRowDefaults.TabRowWithContourCornerRadius
    }

/**
 * 带外框的分段标签，几个选项里选一个。
 *
 * Miuix 的 TabRowWithContour 没有 `enabled`，而且总是先横向撑满，调用方给的宽度不起作用。 这里在外面套一层 [Box] 承接 [modifier]，要撑满就传
 * `Modifier.fillMaxWidth()`。 [enabled] 为 false 时忽略点击，文字和选中块换成 Miuix 不可用的颜色。
 */
@Composable
fun SegmentedTabs(
    tabs: List<String>,
    selectedIndex: Int,
    onSelect: (Int) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val scheme = MiuixTheme.colorScheme
    val trackColor = scheme.tonalFill
    val selectedColor = if (scheme.isDark) scheme.fill16 else scheme.surfaceContainer
    val cornerRadius =
        segmentedTabCornerRadius(LocalOnGlassPanel.current, LocalPanelButtonCorner.current)
    val colors =
        if (enabled) {
            TabRowDefaults.tabRowColors(
                backgroundColor = trackColor,
                selectedBackgroundColor = selectedColor,
            )
        } else {
            TabRowDefaults.tabRowColors(
                backgroundColor = trackColor,
                contentColor = scheme.disabledOnSecondaryVariant,
                selectedBackgroundColor = scheme.disabledSecondaryVariant,
                selectedContentColor = scheme.disabledOnSecondaryVariant,
            )
        }
    Box(modifier.then(if (enabled) Modifier else Modifier.semantics { disabled() })) {
        TabRowWithContour(
            tabs = tabs,
            selectedTabIndex = selectedIndex,
            onTabSelected = { index -> if (enabled) onSelect(index) },
            colors = colors,
            cornerRadius = cornerRadius,
        )
    }
}
