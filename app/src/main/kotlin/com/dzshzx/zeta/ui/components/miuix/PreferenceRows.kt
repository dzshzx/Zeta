package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.BasicComponentDefaults
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 分组卡片里几种常用的行：标题加当前值的一行（能点的带箭头）、点了做一件事的一行、危险操作的一行。

/**
 * 标题和右边当前值（[PreferenceValue]）的一行。值的颜色跟着行的 [enabled] 走：能点的和只读的（没有 [onClick]）同色，只有禁用时变灰，调用方不另说。
 * 按状态上色（出错）时给 [color]。
 */
@Composable
fun ValueRow(
    title: String,
    value: String,
    summary: String? = null,
    color: Color = Color.Unspecified,
    enabled: Boolean = true,
    onClick: (() -> Unit)? = null,
) {
    BasicComponent(
        title = title,
        summary = summary,
        endActions = { PreferenceValue(value, color = color, enabled = enabled) },
        enabled = enabled,
        onClick = onClick,
    )
}

/** 标题、右边当前值、后面一个箭头的一行：点了弹出选值或改值的对话框（时间、日期、间隔、设备名），或进下一页改这一项。值的颜色和只读的值一样，光靠它看不出能点， 靠箭头。 */
@Composable
fun ValuePickerRow(title: String, value: String, onClick: () -> Unit) {
    ArrowPreference(title = title, endActions = { PreferenceValue(value) }, onClick = onClick)
}

/**
 * 点了做一件事的一行（导出诊断包、导出导入设置）：没有箭头；[busy] 时行尾转圈，调用方通常同时把 [summary] 换成「正在…」并让 [enabled] 为 false，免得重复点。
 */
@Composable
fun ActionRow(
    title: String,
    onClick: () -> Unit,
    summary: String? = null,
    busy: Boolean = false,
    enabled: Boolean = true,
) {
    BasicComponent(
        title = title,
        summary = summary,
        enabled = enabled,
        endActions = { if (busy) LoadingSpinner() },
        onClick = onClick,
    )
}

/**
 * 危险操作的一行（编辑页最下面的“删除…”、停止后台任务）：错误色的标题，点了通常弹确认框；不能点（[enabled] 为 false）时标题变灰， [summary]
 * 写为什么不能点（如「对话的进程已结束」）。
 */
@Composable
fun DangerRow(
    title: String,
    enabled: Boolean = true,
    summary: String? = null,
    onClick: () -> Unit,
) {
    BasicComponent(
        title = title,
        summary = summary,
        titleColor = BasicComponentDefaults.titleColor(color = MiuixTheme.colorScheme.error),
        enabled = enabled,
        onClick = onClick,
    )
}
