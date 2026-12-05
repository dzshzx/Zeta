package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import com.dzshzx.zeta.core.AccountStatus
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.EnvHealth
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.InstallCli
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.settings.ValueRow
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference

private fun installCliLabel(cli: InstallCli): String =
    cli.harness?.let(Harnesses::cliName) ?: Strings.setupInstallCliBoth()

/** 安装向导里选择安装 Claude Code、Antigravity CLI 或两者都装。正在装（[installing]）、装好了（[installed]）时不能再选，副标题说为什么。 */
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

/** Linux 环境页的单个 CLI（Claude Code / Antigravity CLI）一组：版本、安装或更新、账号与可选的退出登录。 */
@Composable
internal fun CliEnvGroup(
    title: String,
    version: String?,
    missing: Boolean,
    account: AccountStatus?,
    maintenanceRunning: Boolean,
    updateEnabled: Boolean,
    onInstall: () -> Unit,
    onUpdate: () -> Unit,
    onOpenLogin: () -> Unit,
    onLogout: (() -> Unit)? = null,
) {
    PreferenceGroup(title = title) {
        item {
            ValueRow(
                Strings.setupVersion(),
                version?.ifBlank { Strings.setupNotInstalled() } ?: Strings.commonReading(),
            )
        }
        if (missing) {
            item {
                BasicComponent(
                    title = Strings.setupInstallNow(),
                    summary = Strings.setupInstallNowSummary(),
                    enabled = !maintenanceRunning,
                    onClick = onInstall,
                )
            }
        } else {
            item {
                BasicComponent(
                    title = Strings.setupUpdate(),
                    summary = Strings.setupUpdateLatest(),
                    enabled = updateEnabled,
                    onClick = onUpdate,
                )
            }
            item {
                ArrowPreference(
                    title = Strings.setupAccount(),
                    summary = cliAccountSummary(account),
                    onClick = onOpenLogin,
                )
            }
            if (onLogout != null && account?.loggedIn == true && account.relay == null) {
                item {
                    BasicComponent(
                        title = Strings.setupLogout(),
                        enabled = !maintenanceRunning,
                        onClick = onLogout,
                    )
                }
            }
        }
    }
}

/** Linux 环境页的「Antigravity CLI」一组：版本、安装或更新、账号、退出登录（[onOpenLogin]、[onLogout] 带上工具名）。 */
@Composable
internal fun AgyGroup(
    hub: ConversationHub,
    health: EnvHealth?,
    maintenanceRunning: Boolean,
    onOpenLogin: (String) -> Unit,
    onLogout: (String) -> Unit,
) {
    val harness = Harnesses.AGY
    CliEnvGroup(
        title = Harnesses.cliName(harness),
        version = health?.agy,
        missing = health != null && health.agy.isBlank(),
        account = hub.environment.account(harness),
        maintenanceRunning = maintenanceRunning,
        updateEnabled = !maintenanceRunning && health != null,
        onInstall = hub.environment::installAgy,
        onUpdate = { hub.environment.updateCli(harness, Strings.coreMaintainUpdateAgy()) },
        onOpenLogin = { onOpenLogin(harness) },
        onLogout = { onLogout(harness) },
    )
}

/** Linux 环境页的「Codex CLI」一组：版本、安装或更新、账号、退出登录（[onOpenLogin]、[onLogout] 带上工具名）。 */
@Composable
internal fun CodexGroup(
    hub: ConversationHub,
    health: EnvHealth?,
    maintenanceRunning: Boolean,
    onOpenLogin: (String) -> Unit,
    onLogout: (String) -> Unit,
) {
    val harness = Harnesses.CODEX
    CliEnvGroup(
        title = Harnesses.cliName(harness),
        version = health?.codex,
        missing = health != null && health.codex.isBlank(),
        account = hub.environment.account(harness),
        maintenanceRunning = maintenanceRunning,
        updateEnabled = !maintenanceRunning && health != null,
        onInstall = hub.environment::installCodex,
        onUpdate = { hub.environment.updateCli(harness, Strings.coreMaintainUpdateCodex()) },
        onOpenLogin = { onOpenLogin(harness) },
        onLogout = { onLogout(harness) },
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
