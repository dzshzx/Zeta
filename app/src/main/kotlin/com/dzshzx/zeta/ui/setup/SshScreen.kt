package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.EnvController
import com.dzshzx.zeta.core.SshStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.SwitchPreference

@Composable
internal fun SshScreen(onBack: () -> Unit) {
    val settings = LocalSettings.current
    val environment = LocalPlatform.current.environment
    val env = settings.env
    val status = environment.ssh
    val maintenance = environment.maintenance
    val busy = environment.sshWorking || maintenance?.running == true
    var adding by remember { mutableStateOf(false) }
    var keyDraft by remember { mutableStateOf("") }
    LaunchedEffect(env?.rootfs) { environment.refreshSsh() }

    MiuixPage(
        title = Strings.setupSshTitle(),
        onBack = onBack,
        dialogs = {
            TextInputDialog(
                show = adding,
                title = Strings.setupSshAddKey(),
                summary = Strings.setupSshAddKeyHint(),
                value = keyDraft,
                onValueChange = { keyDraft = it },
                label = "ssh-ed25519 AAAA…",
                confirmText = Strings.setupAdd(),
                confirmEnabled = Regex("(ssh-|ecdsa-|sk-)\\S+\\s+\\S+.*").matches(keyDraft.trim()),
                onConfirm = {
                    environment.addSshKey(keyDraft)
                    adding = false
                },
                onDismissRequest = { adding = false },
            )
        },
    ) {
        item(key = "service") { SshServiceGroup(status, busy) }
        if (status?.installed == true) {
            item(key = "login") {
                SshLoginGroup(
                    status = status,
                    user = env?.user,
                    busy = busy,
                    onAddKey = {
                        keyDraft = ""
                        adding = true
                    },
                )
            }
        }
        if (maintenance != null) {
            item(key = "maintenance") {
                MaintenanceGroup(maintenance, onDismiss = environment::dismissMaintenance)
            }
        }
    }
}

@Composable
private fun SshServiceGroup(status: SshStatus?, busy: Boolean) {
    val environment = LocalPlatform.current.environment
    PreferenceGroup(title = Strings.setupSshService(), footer = Strings.setupSshServiceFooter()) {
        item {
            ValueRow(
                Strings.setupStatus(),
                when {
                    status == null -> Strings.setupStateChecking()
                    !status.installed -> Strings.setupNotInstalled()
                    status.running -> Strings.setupSshRunning()
                    else -> Strings.setupSshNotRunning()
                },
            )
        }
        if (status != null && !status.installed) {
            item {
                BasicComponent(
                    title = Strings.setupSshInstall(),
                    summary = Strings.setupSshInstallSummary(),
                    enabled = !busy,
                    onClick = environment::setupSsh,
                )
            }
        } else if (status != null) {
            installedRows(environment, status, busy)
        }
    }
}

private fun PreferenceGroupScope.installedRows(
    environment: EnvController,
    status: SshStatus,
    busy: Boolean,
) {
    item {
        ValueRow(
            Strings.setupSshListen(),
            status.listen.ifBlank { Strings.setupSshPort(status.port) },
        )
    }
    item {
        if (status.running) {
            DangerRow(Strings.setupSshStop(), enabled = !busy, onClick = environment::stopSsh)
        } else {
            BasicComponent(
                title = Strings.setupSshStart(),
                enabled = !busy,
                onClick = environment::startSsh,
            )
        }
    }
    item {
        SwitchPreference(
            checked = status.autostart,
            onCheckedChange = environment::setSshAutostart,
            title = Strings.setupSshAutostart(),
            enabled = !busy,
        )
    }
}

@Composable
private fun SshLoginGroup(status: SshStatus, user: String?, busy: Boolean, onAddKey: () -> Unit) {
    PreferenceGroup(
        title = Strings.setupSshLogin(),
        footer = sshLoginFooter(status, user),
    ) {
        item {
            ValueRow(Strings.setupSshAuthorizedKeys(), Strings.setupSshKeyCount(status.keys))
        }
        item {
            BasicComponent(
                title = Strings.setupSshAddKey(),
                summary = Strings.setupSshPasteKey(),
                enabled = !busy,
                onClick = onAddKey,
            )
        }
    }
}

private fun sshLoginFooter(status: SshStatus, user: String?): String {
    val port = status.port.ifBlank { "8022" }
    val name = user ?: Strings.setupSshUserPlaceholder()
    return if (status.passwordLogin) Strings.setupSshLoginFooterPassword(port, name)
    else Strings.setupSshLoginFooterKeys(port, name)
}
