package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.IconMenuButton
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.icon.MiuixIcons
import top.yukonga.miuix.kmp.icon.extended.Sort
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 排序按钮见方的边长：比分组标题那一行矮，放进去不撑高标题。 */
internal val SortButtonSize: Dp = 28.dp

/** 排序按钮里图标的边长；按钮比图标每边多出 (28 - 18) / 2 = 5dp，排版时用它把图标对齐到会话行的文字。 */
internal val SortIconSize: Dp = 18.dp

/** 排法 [sort] 在界面上的名字（排序菜单、备份确认清单）。 */
fun sessionSortLabel(sort: SessionSort): String =
    when (sort) {
        SessionSort.Replied -> Strings.sidebarSortReplied()
        SessionSort.Created -> Strings.sidebarSortCreated()
        SessionSort.Manual -> Strings.sidebarSortManual()
    }

/**
 * 侧栏列表第一组标题右边的排序控件：
 * - 处于手动排序且组内可调序（[canReorder]）时，排序图标左侧多出一个轻量的「调整」按钮，点一下直接进调整顺序模式；
 * - 排序图标（手机上没有悬停，常显）点开玻璃菜单列三种排法，当前项打勾；手动排序且可调序时菜单底部一并列出「调整顺序」。
 */
@Composable
internal fun SessionSortButton(
    sort: SessionSort,
    onSort: (SessionSort) -> Unit,
    canReorder: Boolean = false,
    onStartReorder: () -> Unit = {},
) {
    val showReorder = sort == SessionSort.Manual && canReorder
    val sortGroup =
        MenuEntry(
            SessionSort.entries.map { option ->
                MenuItem(
                    text = sessionSortLabel(option),
                    selected = option == sort,
                    onClick = { onSort(option) },
                )
            },
        )
    val entries =
        if (showReorder) {
            listOf(
                sortGroup,
                MenuEntry(
                    listOf(
                        MenuItem(
                            text = Strings.sidebarReorder(),
                            icon = ZetaIcons.DragHandle,
                            onClick = onStartReorder,
                        ),
                    ),
                ),
            )
        } else {
            listOf(sortGroup)
        }
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        if (showReorder) {
            ReorderShortcutChip(onClick = onStartReorder)
        }
        IconMenuButton(
            icon = MiuixIcons.Sort,
            contentDescription = Strings.sidebarSort(),
            entries = entries,
            size = SortButtonSize,
            iconSize = SortIconSize,
            stateDescription = sessionSortLabel(sort),
        )
    }
}

/** 标题行右侧进入「调整顺序」模式的轻量文字按钮，高度与排序图标一致、不撑高标题行。 */
@Composable
private fun ReorderShortcutChip(onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    Box(
        modifier =
            Modifier.height(24.dp)
                .clip(CircleShape)
                .background(colors.primary.copy(alpha = 0.1f), CircleShape)
                .clickable(onClick = onClick)
                .padding(horizontal = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = Strings.sidebarReorderShort(),
            style = MiuixTheme.textStyles.footnote1.copy(fontWeight = FontWeight.Medium),
            color = colors.primary,
            maxLines = 1,
        )
    }
}
