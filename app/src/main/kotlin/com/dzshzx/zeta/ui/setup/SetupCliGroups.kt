package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import com.dzshzx.zeta.core.AccountStatus
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.InstallCli
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem

private fun installCliLabel(cli: InstallCli): String =
    cli.harness?.let(Harnesses::cliName) ?: Strings.setupInstallCliBoth()

@Composable
internal fun InstallCliRow(
    cli: InstallCli,
    installing: Boolean,
    installed: Boolean,
    onSelect: (InstallCli) -> Unit,
) {
    DropdownPreference(
        title = Strings.setupInstallCli(),
        summary =
            when {
                installing -> Strings.setupInstallCliInstalling()
                installed -> Strings.setupInstallCliInstalled()
                else -> Strings.setupInstallCliSummary()
            },
        value = installCliLabel(cli),
        enabled = !installing && !installed,
        entries =
            listOf(
                MenuEntry(
                    items =
                        InstallCli.entries.map { item ->
                            MenuItem(
                                text = installCliLabel(item),
                                selected = item == cli,
                                onClick = { onSelect(item) },
                            )
                        },
                ),
            ),
    )
}

internal fun cliAccountSummary(account: AccountStatus?): String =
    when {
        account == null -> Strings.commonReading()
        account.relay != null -> Strings.settingsAccountsRelayEntry(account.relay)
        !account.loggedIn -> Strings.setupNotLoggedIn()
        else ->
            listOfNotNull(account.email, account.plan).joinToString(" · ").ifBlank {
                Strings.setupLoggedIn()
            }
    }
