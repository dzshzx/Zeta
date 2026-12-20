package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import top.yukonga.miuix.kmp.preference.SwitchPreference

@Composable
internal fun AutoTitleSwitch(
    backend: String,
    harness: String = Harnesses.DEFAULT,
    enabled: Boolean = true,
) {
    val deviceSettings = LocalDeviceSettings.current
    val local = deviceSettings.harnessLocal(backend)
    SwitchPreference(
        title = Strings.settingsCompactAutoTitle(),
        checked = local.autoTitle,
        enabled = enabled,
        onCheckedChange = { on ->
            deviceSettings.setLocalHarness(backend, autoTitle = on, harness = harness)
        },
    )
}
