package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.IconMenuButton
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 排序和调序按钮的档位：比分组标题那一行矮，放进去不撑高标题；排版时用外框和图标之差把图标对齐到会话行的文字。 */
internal val SortButtonSize = IconButtonSize.Small

/** 排法 [sort] 在界面上的名字（排序菜单、备份确认清单）。 */
fun sessionSortLabel(sort: SessionSort): String =
    when (sort) {
        SessionSort.Replied -> Strings.sidebarSortReplied()
        SessionSort.Created -> Strings.sidebarSortCreated()
        SessionSort.Manual -> Strings.sidebarSortManual()
    }

/**
 * 侧栏列表第一组标题右边的排序控件：
 * - 处于手动排序且组内可调序（[canReorder]）时，排序图标左侧常驻一个与排序图标同尺寸的线性图标切换钮：常态为上下双箭头，点一下原地开启调序并变为中性浅灰圆底对勾，再点退出；
 * - 排序图标（手机上没有悬停，常显）点开玻璃菜单列三种排法，当前项打勾；手动排序且未在调序态时菜单底部一并列出「调整顺序」。
 */
@Composable
internal fun SessionSortButton(
    sort: SessionSort,
    onSort: (SessionSort) -> Unit,
    canReorder: Boolean,
    reordering: Boolean,
    onToggleReorder: () -> Unit,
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
        listOfNotNull(
            sortGroup,
            if (showReorder && !reordering) {
                MenuEntry(
                    listOf(
                        MenuItem(
                            text = Strings.sidebarReorder(),
                            icon = ZetaIcons.Reorder,
                            onClick = onToggleReorder,
                        ),
                    ),
                )
            } else {
                null
            },
        )
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        if (showReorder) {
            ReorderToggleButton(active = reordering, onClick = onToggleReorder)
        }
        IconMenuButton(
            icon = MiuixSymbolIcons.Sort1,
            contentDescription = Strings.sidebarSort(),
            entries = entries,
            size = SortButtonSize,
            stateDescription = sessionSortLabel(sort),
        )
    }
}

/** 标题行右侧原地开关「调整顺序」的线性图标按钮：尺寸与排序图标一致，开启后是开启态的中性浅灰底与正文色对勾。 */
@Composable
private fun ReorderToggleButton(active: Boolean, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    FlatIconButton(
        icon = if (active) MiuixSymbolIcons.Ok else ZetaIcons.Reorder,
        contentDescription = if (active) Strings.commonDone() else Strings.sidebarReorder(),
        size = SortButtonSize,
        selected = active,
        tint = colors.onSurfaceVariantSummary,
        onClick = onClick,
    )
}
