package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.BasicComponentDefaults
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 设置里几处共用的行：标题加当前值的一行（能点的带箭头）、删除行、设备名一行和改名对话框。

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

/** 「自定义设备名」一行：右边是设备现在的名字（没起名字时是设备自己的）。点了改名（[DeviceNameDialog]）。 */
@Composable
fun DeviceNameRow(hub: ConversationHub, backend: String, onClick: () -> Unit) {
    ValuePickerRow(Strings.settingsRowsDeviceName(), hub.backendName(backend), onClick)
}

/** 给设备 [backend] 起名字：留空是不起，显示设备自己的名字；和别的设备重名、太长时不让确定。放在页面的 dialogs 里。 */
@Composable
fun DeviceNameDialog(
    hub: ConversationHub,
    backend: String,
    show: Boolean,
    onDismiss: () -> Unit,
) {
    var draft by remember(show) { mutableStateOf(hub.customName(backend).orEmpty()) }
    val original = hub.originalName(backend)
    val problem =
        RemoteHosts.nameProblem(draft, hub.backends.filter { it != backend }.map(hub::backendName))
    TextInputDialog(
        show = show,
        title = Strings.settingsRowsDeviceName(),
        summary = problem ?: Strings.settingsRowsDeviceNameHint(original),
        value = draft,
        onValueChange = { draft = it },
        label = original,
        confirmText = Strings.commonOk(),
        confirmEnabled = problem == null,
        onConfirm = {
            hub.rename(backend, draft)
            onDismiss()
        },
        onDismissRequest = onDismiss,
    )
}
