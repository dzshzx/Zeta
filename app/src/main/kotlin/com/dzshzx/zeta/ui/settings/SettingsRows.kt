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

@Composable
fun DeviceNameRow(backend: String, onClick: () -> Unit) {
    val deviceSettings = LocalDeviceSettings.current
    ValuePickerRow(Strings.settingsRowsDeviceName(), deviceSettings.backendName(backend), onClick)
}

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
