package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.unit.dp
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Switch
import top.yukonga.miuix.kmp.basic.VerticalDivider

// Miuix 没有的几种设置行和输入项：编辑页里的一个输入框、对话框表单里的下拉选择、右边带竖线和开关的行、开关在转圈的行。

/**
 * 编辑页里的一个输入项（照 Eta 角色编辑页的 CharacterTextField）：分类小标题 [title]、直接放在页面上的输入框、下面的说明 [footer]。
 * 输入框自带底色，不再套卡片（卡片里再放输入框就成了框套框）；左右和设置分组的卡片对齐，横向撑满。[field] 里放 [TextField]，放几个时 竖着排，间隔
 * [FieldSpacing]。
 */
@Composable
fun FieldGroup(
    title: String?,
    modifier: Modifier = Modifier,
    footer: String? = null,
    field: @Composable () -> Unit,
) {
    GroupFrame(title, footer, modifier) { FieldStack(field) }
}

/** [FieldGroup] 里相邻两项的间隔。 */
private val FieldSpacing = 12.dp

/**
 * 把 [content] 里的各项竖着排。每项都按外面给的宽度下限量（[GroupFrame] 把整行宽度作为下限传进来），所以 [TextField] 这类本身不撑满的
 * 控件照样横向撑满；只有一项时和直接放进 [GroupFrame] 一样大。Column 会把宽度下限清零，用不了。
 */
@Composable
private fun FieldStack(content: @Composable () -> Unit) {
    Layout(content) { measurables, constraints ->
        val gap = FieldSpacing.roundToPx()
        val placeables = measurables.map { it.measure(constraints.copy(minHeight = 0)) }
        val width = placeables.maxOfOrNull { it.width } ?: constraints.minWidth
        val height = placeables.sumOf { it.height } + gap * (placeables.size - 1).coerceAtLeast(0)
        layout(
            width.coerceIn(constraints.minWidth, constraints.maxWidth),
            height.coerceIn(constraints.minHeight, constraints.maxHeight),
        ) {
            var y = 0
            placeables.forEach {
                it.place(0, y)
                y += it.height + gap
            }
        }
    }
}

/** 点行进编辑页、右边的开关单独管开关的一行：开关前面一条竖线，把「点行」和「拨开关」分开。 */
@Composable
fun SwitchWithDividerPreference(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    title: String,
    modifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
    summary: String? = null,
) {
    BasicComponent(
        modifier = modifier,
        title = title,
        summary = summary,
        endActions = {
            VerticalDivider(
                Modifier.height(28.dp)
                    .padding(horizontal = 12.dp)
                    .align(Alignment.CenterVertically),
            )
            Switch(checked = checked, onCheckedChange = onCheckedChange)
        },
        onClick = onClick,
    )
}

/** 开关行，[isLoading] 时开关换成转圈、不能拨（等异步的设置生效）。 */
@Composable
fun SwitchLoadingPreference(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    title: String,
    modifier: Modifier = Modifier,
    isLoading: Boolean = false,
    summary: String? = null,
    endActions: @Composable RowScope.() -> Unit = {},
    enabled: Boolean = true,
) {
    BasicComponent(
        modifier = modifier,
        title = title,
        summary = summary,
        endActions = {
            endActions()
            if (isLoading) {
                LoadingSpinner(Modifier.align(Alignment.CenterVertically))
            } else {
                Switch(checked = checked, onCheckedChange = onCheckedChange, enabled = enabled)
            }
        },
        onClick = if (isLoading || !enabled) null else ({ onCheckedChange(!checked) }),
        enabled = enabled,
    )
}

/**
 * 对话框表单里从固定几项里选一项的输入项：上面是和 [DialogTextField] 同款的小标题 [title]，下面是撑满一行的下拉入口（[DropdownPill]），点开的菜单
 * 盖在入口上，当前值 [value] 打勾。[enabled] 为 false 时点了不展开。
 */
@Composable
fun DropdownField(
    title: String,
    value: String,
    options: List<String>,
    onSelect: (String) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    var expanded by remember { mutableStateOf(false) }
    val select by rememberUpdatedState(onSelect)
    val entries =
        remember(value, options) {
            listOf(
                MenuEntry(
                    items =
                        options.map { item ->
                            MenuItem(
                                text = item,
                                selected = item == value,
                                onClick = { select(item) },
                            )
                        },
                ),
            )
        }
    Column(modifier.fillMaxWidth()) {
        FieldLabel(title, Modifier.padding(bottom = 4.dp))
        Box(Modifier.fillMaxWidth()) {
            DropdownPill(
                text = value,
                chevronDescription = title,
                onClick = { if (enabled) expanded = true },
                enabled = enabled,
                cornerRadius = ZetaCorner.Nested,
                modifier = Modifier.fillMaxWidth(),
            )
            AnchoredMenu(
                show = expanded && enabled,
                entries = entries,
                onDismiss = { expanded = false },
                coverAnchor = true,
            )
        }
    }
}
