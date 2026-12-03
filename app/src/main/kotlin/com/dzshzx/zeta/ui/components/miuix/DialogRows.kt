package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import top.yukonga.miuix.kmp.preference.CheckboxPreference
import top.yukonga.miuix.kmp.preference.RadioButtonLocation
import top.yukonga.miuix.kmp.preference.RadioButtonPreference
import top.yukonga.miuix.kmp.preference.SwitchPreference

// 对话框内容里的选项行：按下时整行高亮铺满面板两边，文字和对话框标题对齐（左右 DialogContentPadding）。
// 放在 PageDialog 的 customContent 里，或 ConfirmDialog 的 options 里；不放进 ConfirmDialog 的
// content（那里已留了左右白边，行铺不满）。

/** 对话框选项行的种类：单选（选中时右边打勾，未选中不画，Miuix 原生如此）、复选、开关。 */
enum class DialogOptionKind {
    Radio,
    Checkbox,
    Switch,
}

/** 选项行的上下内边距：比设置页的行（16dp）紧一些，几项排在一个对话框里不显得空。 */
private val DialogOptionVerticalPadding = 10.dp

/**
 * 对话框里的一个选项：[kind] 决定是单选、复选还是开关，[checked] 是现在选没选中。单选点了总是回调 `true`， 复选和开关回调点完之后的值。边距固定在这里，调用处不传尺寸。
 */
@Composable
fun DialogOptionRow(
    title: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    kind: DialogOptionKind = DialogOptionKind.Radio,
    summary: String? = null,
    enabled: Boolean = true,
) {
    val margin =
        PaddingValues(horizontal = DialogContentPadding, vertical = DialogOptionVerticalPadding)
    when (kind) {
        DialogOptionKind.Radio ->
            RadioButtonPreference(
                title = title,
                selected = checked,
                onClick = { onCheckedChange(true) },
                modifier = modifier,
                summary = summary,
                radioButtonLocation = RadioButtonLocation.End,
                insideMargin = margin,
                enabled = enabled,
            )
        DialogOptionKind.Checkbox ->
            CheckboxPreference(
                title = title,
                checked = checked,
                onCheckedChange = onCheckedChange,
                modifier = modifier,
                summary = summary,
                insideMargin = margin,
                enabled = enabled,
            )
        DialogOptionKind.Switch ->
            SwitchPreference(
                checked = checked,
                onCheckedChange = onCheckedChange,
                title = title,
                modifier = modifier,
                summary = summary,
                insideMargin = margin,
                enabled = enabled,
            )
    }
}
