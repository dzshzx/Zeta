package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.miuix.ValuePickerRow

// 设置里几处共用的设备名一行和改名对话框；通用的值行、危险行在 ui/components/miuix/PreferenceRows.kt。

/** 「自定义设备名」一行：右边是设备现在的名字（没起名字时是设备自己的）。点了改名（[DeviceNameDialog]）。 */
@Composable
fun DeviceNameRow(backend: String, onClick: () -> Unit) {
    val deviceSettings = LocalDeviceSettings.current
    ValuePickerRow(Strings.settingsRowsDeviceName(), deviceSettings.backendName(backend), onClick)
}

/** 给设备 [backend] 起名字：留空是不起，显示设备自己的名字；和别的设备重名、太长时不让确定。放在页面的 dialogs 里。 */
@Composable
fun DeviceNameDialog(
    backend: String,
    show: Boolean,
    onDismiss: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    var draft by remember(show) { mutableStateOf(deviceSettings.customName(backend).orEmpty()) }
    val original = deviceSettings.originalName(backend)
    val problem =
        RemoteHosts.nameProblem(
            draft,
            deviceSettings.backends.filter { it != backend }.map(deviceSettings::backendName),
        )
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
            deviceSettings.rename(backend, draft)
            onDismiss()
        },
        onDismissRequest = onDismiss,
    )
}
