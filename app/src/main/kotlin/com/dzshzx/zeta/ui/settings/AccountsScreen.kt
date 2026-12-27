package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import com.dzshzx.zeta.core.AccountService
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.HarnessAccount
import com.dzshzx.zeta.core.HarnessRelay
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.QuotaService
import com.dzshzx.zeta.core.QuotaWindow
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.SlideInPageStack
import com.dzshzx.zeta.ui.chat.KeepQuotaCurrent
import com.dzshzx.zeta.ui.chat.QuotaWindows
import com.dzshzx.zeta.ui.chat.severityColor
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalAccounts
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalPageLeaving
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.SettledPageSet
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.RowEndIconButton
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.setup.LoginScreen
import java.util.concurrent.atomic.AtomicInteger
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

private class EntryAccount(val loggedIn: Boolean, val email: String?, val relay: String? = null)

@Composable
private fun entryAccount(
    backend: String,
    harness: String,
    ready: Boolean,
): EntryAccount? {
    val accounts = LocalAccounts.current
    val service = accounts.accounts(backend, harness)
    LaunchedEffect(backend, harness, ready) {
        if (ready && service.state == null) service.refresh()
    }
    return service.state?.let {
        EntryAccount(
            it.loggedIn || it.relay != null,
            it.current?.email?.ifBlank { null },
            it.relay?.name,
        )
    }
}

private fun entrySummary(problem: String?, account: EntryAccount?): String =
    when {
        problem != null -> problem
        account == null -> Strings.commonReading()
        account.relay != null -> Strings.settingsAccountsRelayEntry(account.relay)
        !account.loggedIn -> Strings.settingsAccountsSignedOut()
        else -> account.email ?: Strings.settingsAccountsSignedIn()
    }

@Composable
private fun entryReady(backend: String): Boolean = LocalDeviceSettings.current.usable(backend)

@Composable
private fun watchedHeadline(
    backend: String,
    harness: String,
    ready: Boolean,
    account: EntryAccount?,
): QuotaWindow? {
    val quota = LocalAccounts.current.quota(backend, harness)
    LaunchedEffect(backend, harness, ready) { if (ready) quota.watch() }
    return quota.view?.headline?.takeIf { ready && account?.loggedIn == true && quota.subscribed }
}

@Composable
internal fun entryQuotaHeadline(backend: String, harness: String): QuotaWindow? {
    val ready = entryReady(backend)
    return watchedHeadline(backend, harness, ready, entryAccount(backend, harness, ready))
}

@Composable
internal fun AccountsEntry(
    backend: String,
    harness: String = Harnesses.DEFAULT,
    onOpen: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val ready = entryReady(backend)
    val account = entryAccount(backend, harness, ready)
    val headline = watchedHeadline(backend, harness, ready, account)
    ArrowPreference(
        title = Strings.settingsAccountsTitle(),
        summary =
            entrySummary(
                unusableReason(deviceSettings, backend, ready),
                account,
            ),
        endActions = {
            if (headline != null) {
                PreferenceValue(
                    if (headline.used == null) headline.percent
                    else Strings.settingsAccountsUsedPercent(headline.percent),
                    color = severityColor(headline.severity, Color.Unspecified),
                )
            }
        },
        enabled = ready,
        onClick = onOpen,
    )
}

private sealed interface AccountsOverlay {
    data object Login : AccountsOverlay

    data class Relay(val target: OpenTarget) : AccountsOverlay
}

internal fun canOpenAddAccount(adding: Boolean, editing: OpenTarget?): Boolean =
    !adding && editing == null

internal fun canOpenEditRelay(adding: Boolean, editing: OpenTarget?): Boolean =
    !adding && editing == null

@Composable
internal fun AccountsScreen(
    backend: String,
    onBack: () -> Unit,
    harness: String = Harnesses.DEFAULT,
) {
    val accounts = LocalAccounts.current
    val service = accounts.accounts(backend, harness)
    val quota = accounts.quota(backend, harness)
    val leaving = LocalPageLeaving.current
    val latestLeaving by rememberUpdatedState(leaving)
    val prepareLoginEpoch = remember { AtomicInteger(0) }
    var adding by remember { mutableStateOf(false) }
    var confirming by remember { mutableStateOf<HarnessAccount?>(null) }
    var removing by remember { mutableStateOf<HarnessAccount?>(null) }
    var switchingRelay by remember { mutableStateOf<HarnessRelay?>(null) }
    var confirmingLogout by remember { mutableStateOf(false) }
    var nextOpenId by rememberSaveable { mutableIntStateOf(0) }
    var editing by
        rememberSaveable(stateSaver = OpenTargetSaver) { mutableStateOf<OpenTarget?>(null) }
    val settledOverlays = remember { SettledPageSet<AccountsOverlay>() }
    var shownOverlays by remember { mutableStateOf<List<AccountsOverlay>>(emptyList()) }
    val overlayPages =
        listOfNotNull(
            if (adding) AccountsOverlay.Login else editing?.let(AccountsOverlay::Relay),
        )
    LaunchedEffect(overlayPages) { settledOverlays.retainOnly(overlayPages) }
    val dismissAdding = {
        prepareLoginEpoch.incrementAndGet()
        adding = false
    }
    val closeAdding = {
        service.login.cancel()
        dismissAdding()
    }
    SideEffect { if (leaving) prepareLoginEpoch.incrementAndGet() }
    DisposableEffect(backend, harness) { onDispose { prepareLoginEpoch.incrementAndGet() } }
    LaunchedEffect(backend, harness) {
        service.refresh()
        quota.refresh()
    }
    Box(Modifier.fillMaxSize()) {
        ProvidePageOcclusion(
            occluded = { settledOverlays.anySettledIn(overlayPages) },
            isolateNavigation = { overlayPages.isNotEmpty() || shownOverlays.isNotEmpty() },
        ) {
            MiuixPage(
                title = Strings.settingsAccountsTitle(),
                onBack = onBack,
                actions = {
                    if (quota.unavailableNote == null && quota.view != null)
                        IconActionButton(
                            MiuixSymbolIcons.Refresh,
                            Strings.settingsAccountsRefresh(),
                            enabled = !quota.refreshing,
                        ) {
                            quota.refresh(force = true)
                        }
                },
                dialogs = {
                    AccountDialogs(
                        command = Harnesses.desc(harness).command,
                        confirming = confirming,
                        removing = removing,
                        onSwitch = { account ->
                            prepareLoginEpoch.incrementAndGet()
                            service.switchTo(account)
                            confirming = null
                        },
                        onRemove = { account ->
                            prepareLoginEpoch.incrementAndGet()
                            service.remove(account)
                            removing = null
                        },
                        onDismissSwitch = { confirming = null },
                        onDismissRemove = { removing = null },
                    )
                    ConfirmDialog(
                        show = switchingRelay != null,
                        title = Strings.settingsAccountsSwitchTitle(switchingRelay?.name.orEmpty()),
                        summary = Strings.settingsRelaysSwitchSummary(),
                        confirmText = Strings.settingsAccountsSwitch(),
                        onConfirm = {
                            prepareLoginEpoch.incrementAndGet()
                            switchingRelay?.let(service::switchTo)
                            switchingRelay = null
                        },
                        onDismissRequest = { switchingRelay = null },
                    )
                    ConfirmDialog(
                        show = confirmingLogout,
                        title = Strings.setupLogout(),
                        summary = Strings.setupLogoutSummary(Harnesses.cliName(harness)),
                        confirmText = Strings.setupLogoutConfirm(),
                        destructive = true,
                        onConfirm = {
                            prepareLoginEpoch.incrementAndGet()
                            service.logout()
                            confirmingLogout = false
                        },
                        onDismissRequest = { confirmingLogout = false },
                    )
                },
            ) {
                service.state?.blocker?.let { blocker ->
                    item(key = "blocker") {
                        ListNotice(blocker, StatusTone.Warning)
                    }
                }
                item(key = "quota") {
                    QuotaGroup(quota)
                }
                item(key = "accounts") {
                    AccountsGroup(
                        service = service,
                        onSwitch = {
                            if (!latestLeaving) {
                                prepareLoginEpoch.incrementAndGet()
                                confirming = it
                            }
                        },
                        onRemove = {
                            if (!latestLeaving) {
                                prepareLoginEpoch.incrementAndGet()
                                removing = it
                            }
                        },
                        onAdd = {
                            if (!latestLeaving && canOpenAddAccount(adding, editing)) {
                                val epoch = prepareLoginEpoch.incrementAndGet()
                                service.prepareLogin {
                                    if (
                                        epoch == prepareLoginEpoch.get() &&
                                            !latestLeaving &&
                                            canOpenAddAccount(adding, editing)
                                    ) {
                                        adding = true
                                    }
                                }
                            }
                        },
                        onLogout = {
                            if (!latestLeaving) {
                                prepareLoginEpoch.incrementAndGet()
                                confirmingLogout = true
                            }
                        },
                    )
                }
                item(key = "relays") {
                    RelaysGroup(
                        service = service,
                        onSwitch = {
                            if (!latestLeaving) {
                                prepareLoginEpoch.incrementAndGet()
                                switchingRelay = it
                            }
                        },
                        onEdit = {
                            if (!latestLeaving && canOpenEditRelay(adding, editing)) {
                                prepareLoginEpoch.incrementAndGet()
                                editing = OpenTarget(++nextOpenId, it?.name)
                            }
                        },
                    )
                }
                service.problem?.let { problem ->
                    item(key = "problem") {
                        ListNotice(problem, StatusTone.Error)
                    }
                }
            }
        }
        SlideInPageStack(
            pages = overlayPages,
            onBack = { if (adding) closeAdding() else editing = null },
            onSettledChange = settledOverlays::setSettled,
            onShownChange = { shownOverlays = it },
        ) { entry ->
            when (entry) {
                AccountsOverlay.Login ->
                    LoginScreen(
                        backend = backend,
                        harness = harness,
                        onBack = { if (adding) dismissAdding() },
                    )
                is AccountsOverlay.Relay ->
                    RelayScreen(
                        service = service,
                        original =
                            entry.target.id?.let { name ->
                                service.state?.relays?.firstOrNull { it.name == name }
                            },
                        onBack = { if (editing == entry.target) editing = null },
                    )
            }
        }
    }
    DisposableEffect(service) { onDispose { service.dismissProblem() } }
}

@Composable
private fun AccountDialogs(
    command: String,
    confirming: HarnessAccount?,
    removing: HarnessAccount?,
    onSwitch: (HarnessAccount) -> Unit,
    onRemove: (HarnessAccount) -> Unit,
    onDismissSwitch: () -> Unit,
    onDismissRemove: () -> Unit,
) {
    ConfirmDialog(
        show = confirming != null,
        title = Strings.settingsAccountsSwitchTitle(confirming?.title.orEmpty()),
        summary = Strings.settingsAccountsSwitchSummary(command),
        confirmText = Strings.settingsAccountsSwitch(),
        onConfirm = { if (confirming != null) onSwitch(confirming) else onDismissSwitch() },
        onDismissRequest = onDismissSwitch,
    )
    ConfirmDialog(
        show = removing != null,
        title = Strings.settingsAccountsRemoveTitle(removing?.title.orEmpty()),
        summary = Strings.settingsAccountsRemoveSummary(),
        confirmText = Strings.settingsAccountsRemove(),
        destructive = true,
        onConfirm = { if (removing != null) onRemove(removing) else onDismissRemove() },
        onDismissRequest = onDismissRemove,
    )
}

@Composable
private fun QuotaGroup(quota: QuotaService) {
    KeepQuotaCurrent(quota)
    val note = quota.unavailableNote
    if (note != null) {
        PreferenceGroup(title = Strings.settingsAccountsQuota()) {
            item(key = "note") { BasicComponent(title = note) }
        }
        return
    }
    val view = quota.view ?: return
    if (view.unavailable || (view.windows.isEmpty() && view.extra == null)) {
        PreferenceGroup(title = Strings.settingsAccountsQuota()) {
            item(key = "note") { BasicComponent(title = view.footnote) }
        }
        return
    }
    PreferenceGroup(title = Strings.settingsAccountsQuota(), footer = view.footnote) {
        item(key = "windows") {
            Column(
                modifier = Modifier.fillMaxWidth().padding(CardRowPadding),
            ) {
                QuotaWindows(view, quota::consumeResetCredit)
            }
        }
    }
}

@Composable
private fun AccountsGroup(
    service: AccountService,
    onSwitch: (HarnessAccount) -> Unit,
    onRemove: (HarnessAccount) -> Unit,
    onAdd: () -> Unit,
    onLogout: () -> Unit,
) {
    val state = service.state
    val working = service.working
    val desc = Harnesses.desc(service.harness)
    PreferenceGroup(
        title = Strings.settingsAccountsGroup(),
        footer = Strings.settingsAccountsFooter(desc.command, desc.configDir),
    ) {
        when {
            state == null -> item { LoadingRow() }
            !state.loggedIn && state.relay == null && state.all.isEmpty() ->
                item { EmptyRow(Strings.settingsAccountsNone()) }
        }
        state?.all?.forEach { account ->
            val isCurrent = account.id == state.current?.id
            val summary = accountSummary(account, isCurrent)
            item(key = account.id) {
                AccountRow(
                    account,
                    summary,
                    isCurrent,
                    enabled = working == null,
                    onSwitch,
                    onRemove,
                    onRelogin = onAdd.takeIf { account.expired },
                )
            }
        }
        working?.let { item(key = "working") { BasicComponent(title = "$it…") } }
        item(key = "add") {
            ArrowPreference(
                title = Strings.settingsAccountsAdd(),
                enabled = working == null,
                onClick = onAdd,
            )
        }
        if (state?.loggedIn == true && state.relay == null) {
            item(key = "logout") {
                ActionRow(
                    title = Strings.setupLogout(),
                    enabled = working == null,
                    onClick = onLogout,
                )
            }
        }
    }
}

private fun accountSummary(account: HarnessAccount, isCurrent: Boolean): String? =
    listOfNotNull(
            account.id.ifBlank { null },
            account.organization.ifBlank { null },
            account.plan.ifBlank { null },
            if (isCurrent && account.expired) Strings.settingsAccountsLoginEnded() else null,
            if (account.id.isBlank()) Strings.settingsAccountsUnnamed() else null,
        )
        .joinToString(" · ")
        .ifBlank { null }

@Composable
private fun AccountRow(
    account: HarnessAccount,
    summary: String?,
    isCurrent: Boolean,
    enabled: Boolean,
    onSwitch: (HarnessAccount) -> Unit,
    onRemove: (HarnessAccount) -> Unit,
    onRelogin: (() -> Unit)? = null,
) {
    if (isCurrent) {
        if (onRelogin != null)
            ValueRow(
                account.title,
                Strings.settingsAccountsRelogin(),
                summary = summary,
                color = MiuixTheme.colorScheme.primary,
                enabled = enabled,
                onClick = onRelogin,
            )
        else ValueRow(account.title, Strings.commonCurrent(), summary = summary)
        return
    }
    DropdownPreference(
        entries =
            listOf(
                MenuEntry(
                    listOfNotNull(
                        onRelogin?.let {
                            MenuItem(text = Strings.settingsAccountsRelogin(), onClick = it)
                        },
                        MenuItem(
                            text = Strings.settingsAccountsSwitchTo(),
                            onClick = { onSwitch(account) },
                        ),
                        MenuItem(
                            text = Strings.settingsAccountsRemove(),
                            onClick = { onRemove(account) },
                            alert = true,
                        ),
                    ),
                ),
            ),
        title = account.title,
        value = Strings.settingsAccountsLoginEnded().takeIf { account.expired },
        summary = summary,
        enabled = enabled,
        valueColor = statusTextColor(StatusTone.Error),
    )
}

@Composable
private fun RelaysGroup(
    service: AccountService,
    onSwitch: (HarnessRelay) -> Unit,
    onEdit: (HarnessRelay?) -> Unit,
) {
    val state = service.state ?: return
    val enabled = service.working == null
    PreferenceGroup(
        title = Strings.settingsRelaysGroup(),
        footer = Strings.settingsRelaysFooter(Harnesses.desc(service.harness).relayProtocol),
    ) {
        state.relays.forEach { relay ->
            item(key = "relay:" + relay.name) {
                BasicComponent(
                    title = relay.name,
                    summary =
                        listOf(relay.baseUrl, relay.model)
                            .filter { it.isNotBlank() }
                            .joinToString(" · "),
                    enabled = enabled,
                    onClick = if (relay.current) null else ({ onSwitch(relay) }),
                    endActions = {
                        if (relay.current)
                            PreferenceValue(Strings.commonCurrent(), enabled = enabled)
                        RowEndIconButton(
                            MiuixSymbolIcons.Edit,
                            Strings.settingsRelaysEdit(relay.name),
                            enabled = enabled,
                        ) {
                            onEdit(relay)
                        }
                    },
                )
            }
        }
        item(key = "relay-add") {
            ArrowPreference(
                title = Strings.settingsRelaysAdd(),
                enabled = enabled,
                onClick = { onEdit(null) },
            )
        }
    }
}

internal fun unusableReason(
    deviceSettings: DeviceSettingsStore,
    backend: String,
    ready: Boolean,
): String? = if (ready) null else hostProblem(deviceSettings, backend)
