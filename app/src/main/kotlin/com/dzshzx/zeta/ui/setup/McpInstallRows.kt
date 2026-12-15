package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.basic.BasicComponent

@Composable
internal fun McpBinaryRow(binaryReady: Boolean, command: String) {
    val tone = if (binaryReady) StatusTone.Success else StatusTone.Warning
    ValueRow(
        title = Strings.setupPhoneMcpBinary(),
        value = if (binaryReady) Strings.setupPhoneMcpReady() else Strings.setupPhoneMcpNotReady(),
        summary = command.ifBlank { null },
        color = statusTextColor(tone, Color.Unspecified),
    )
}

@Composable
internal fun McpInstallButtons(
    canInstall: Boolean,
    canUninstall: Boolean,
    working: Boolean,
    onInstallAll: () -> Unit,
    onUninstallAll: () -> Unit,
) {
    ButtonBar(
        ButtonBarAction(
            Strings.setupPhoneMcpInstallAll(),
            enabled = !working && canInstall,
            role = ButtonRole.Primary,
            onClick = onInstallAll,
        ),
        ButtonBarAction(
            Strings.setupPhoneMcpUninstallAll(),
            enabled = !working && canUninstall,
            onClick = onUninstallAll,
        ),
        modifier = Modifier.padding(CardRowPadding),
    )
}

/** 手机操作和跨对话互通共用的工具配置行。CLI 已经移除时，仍可卸载残留配置。 */
@Composable
internal fun McpHarnessRow(
    harness: String,
    cliInstalled: Boolean,
    configured: Boolean,
    upToDate: Boolean,
    error: String,
    working: Boolean,
    busy: Boolean,
    onInstall: () -> Unit,
    onUninstall: () -> Unit,
) {
    val missing = !configured && !cliInstalled
    val canInstall = cliInstalled && (!configured || !upToDate)
    BasicComponent(
        title = Harnesses.shortTitle(harness),
        summary =
            when {
                error.isNotBlank() -> error
                missing -> Strings.setupPhoneMcpCliMissing()
                !configured -> Strings.setupPhoneMcpNotConfigured()
                upToDate -> Strings.setupPhoneMcpInstalledLatest()
                else -> Strings.setupPhoneMcpNeedsUpdate()
            },
        endActions = {
            if (missing) {
                PreferenceValue(Strings.commonNotInstalled())
            } else {
                ActionPill(
                    text =
                        when {
                            !configured -> Strings.setupPhoneMcpInstall()
                            canInstall -> Strings.setupPhoneMcpUpdate()
                            else -> Strings.setupPhoneMcpUninstall()
                        },
                    onClick = if (canInstall) onInstall else onUninstall,
                    enabled = !working,
                    loading = busy,
                    primary = canInstall,
                )
            }
        },
    )
}
