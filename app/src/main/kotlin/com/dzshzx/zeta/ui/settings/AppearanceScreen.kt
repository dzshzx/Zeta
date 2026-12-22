package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.InputTransformation
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.maxLength
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.foundation.text.input.then
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.input.KeyboardType
import com.dzshzx.zeta.core.MAX_INTERFACE_SCALE
import com.dzshzx.zeta.core.MIN_INTERFACE_SCALE
import com.dzshzx.zeta.core.normalizeInterfaceScale
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import kotlin.math.roundToInt
import top.yukonga.miuix.kmp.preference.SliderPreference

@Composable
internal fun AppearanceScreen(onBack: () -> Unit) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val interfaceScale = normalizeInterfaceScale(settings.interfaceScale)
    var scaleDraft by remember(interfaceScale) { mutableFloatStateOf(interfaceScale * 100f) }
    var showScaleDialog by remember { mutableStateOf(false) }
    val scaleInput = remember { TextFieldState() }
    val parsedScale = scaleInput.text.toString().toIntOrNull()
    val digitsOnly = remember {
        InputTransformation {
                val filtered = asCharSequence().filter(Char::isDigit).toString()
                if (filtered != asCharSequence().toString()) replace(0, length, filtered)
            }
            .then(InputTransformation.maxLength(3))
    }

    fun commitScale(percent: Float) {
        val scale = normalizeInterfaceScale(percent.roundToInt() / 100f)
        scaleDraft = scale * 100f
        settings.interfaceScale = scale
    }

    val themeModes = listOf<Boolean?>(null, false, true)
    MiuixPage(
        title = Strings.settingsTitleAppearance(),
        onBack = onBack,
        dialogs = {
            TextInputDialog(
                show = showScaleDialog,
                title = Strings.settingsAppearanceScale(),
                summary = Strings.settingsAppearanceScaleHint(),
                state = scaleInput,
                inputTransformation = digitsOnly,
                label = Strings.settingsAppearancePercent(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                confirmText = Strings.commonOk(),
                confirmEnabled = parsedScale != null && parsedScale in 80..110,
                onConfirm = {
                    parsedScale?.let { commitScale(it.toFloat()) }
                    showScaleDialog = false
                },
                onDismissRequest = { showScaleDialog = false },
            )
        },
    ) {
        item(key = "appearance") {
            PreferenceGroup {
                item {
                    DropdownPreference(
                        title = Strings.settingsAppearanceTheme(),
                        items =
                            listOf(
                                Strings.commonFollowSystem(),
                                Strings.commonThemeLight(),
                                Strings.commonThemeDark(),
                            ),
                        selectedIndex = themeModes.indexOf(deviceSettings.darkTheme),
                        onSelectedIndexChange = { index ->
                            if (index in themeModes.indices) {
                                deviceSettings.setDarkTheme(themeModes[index])
                            }
                        },
                    )
                }
                item {
                    SliderPreference(
                        title = Strings.settingsAppearanceScale(),
                        summary = Strings.settingsAppearanceScaleSummary(),
                        value =
                            scaleDraft.coerceIn(
                                MIN_INTERFACE_SCALE * 100f,
                                MAX_INTERFACE_SCALE * 100f,
                            ),
                        onValueChange = { scaleDraft = it },
                        valueRange = (MIN_INTERFACE_SCALE * 100f)..(MAX_INTERFACE_SCALE * 100f),
                        steps = 5,
                        onValueChangeFinished = { commitScale(scaleDraft) },
                        valueText = "${scaleDraft.roundToInt()}%",
                        onClick = {
                            scaleInput.setTextAndPlaceCursorAtEnd(
                                scaleDraft.roundToInt().toString(),
                            )
                            showScaleDialog = true
                        },
                    )
                }
            }
        }
    }
}
