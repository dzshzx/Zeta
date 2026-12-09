package com.dzshzx.zeta.ui.settings

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AccountService
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ClaudeAccount
import com.dzshzx.zeta.core.ClaudeRelay
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.QuotaService
import com.dzshzx.zeta.core.QuotaWindow
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.KeepQuotaCurrent
import com.dzshzx.zeta.ui.chat.QuotaWindows
import com.dzshzx.zeta.ui.chat.severityColor
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalAccounts
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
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
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.setup.LoginScreen
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 入口上写的账号状态：登没登录、是哪个号、在用的中转（[relay]，这时没有账号登录）；还没查到是 null。 */
private class EntryAccount(val loggedIn: Boolean, val email: String?, val relay: String? = null)

/** 主机 [backend] 上登录着的账号：手机本机的先用环境检查时查到的，查不到的和远程主机的看那台的账号清单（没读过就读一次）。 */
@Composable
private fun entryAccount(
    backend: String,
    harness: String,
    ready: Boolean,
): EntryAccount? {
    val accounts = LocalAccounts.current
    if (backend == Backends.LOCAL) {
        LocalPlatform.current.environment.account(harness)?.let {
            return EntryAccount(it.loggedIn, it.email, it.relay)
        }
    }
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

/** 入口的摘要：用不了的原因（[problem]）、查询中、未登录、中转名，或登录着的邮箱。 */
private fun entrySummary(problem: String?, account: EntryAccount?): String =
    when {
        problem != null -> problem
        account == null -> Strings.commonReading()
        account.relay != null -> Strings.settingsAccountsRelayEntry(account.relay)
        !account.loggedIn -> Strings.settingsAccountsSignedOut()
        else -> account.email ?: Strings.settingsAccountsSignedIn()
    }

/** 账号入口读得了那台的账号与额度：手机本机要 Debian 就绪、查到了 Linux 用户，远程设备要用得了。 */
@Composable
private fun entryReady(backend: String): Boolean {
    val settings = LocalSettings.current
    return if (backend == Backends.LOCAL)
        LocalPlatform.current.environment.setup == SetupState.Ready && settings.env != null
    else LocalDeviceSettings.current.usable(backend)
}

/**
 * 那台上 [harness] 最要紧的一个额度窗口，读得了时订阅着保持最新。只在登录着订阅账号时有：在用中转时没有订阅额度， 也不显示上一个账号留下的数；没登录、还没读到、读不了时为 null。
 */
@Composable
private fun watchedHeadline(
    backend: String,
    harness: String,
    ready: Boolean,
    account: EntryAccount?,
    keepCurrent: Boolean = true,
): QuotaWindow? {
    val quota = LocalAccounts.current.quota(backend, harness)
    LaunchedEffect(backend, harness, ready) { if (ready) quota.watch() }
    if (ready && keepCurrent) KeepQuotaCurrent(quota)
    return quota.view?.headline?.takeIf { ready && account?.loggedIn == true && quota.subscribed }
}

/**
 * 设备页「编程工具」一行要写的额度：和账号入口右边的是同一个窗口（[AccountsEntry]），没有时为 null。只订阅不定时重读：一次重读同步全部已订阅的额度，
 * 设备页自己开一个（`KeepWatchedQuotasCurrent`），不用每行各开一个。
 */
@Composable
internal fun entryQuotaHeadline(backend: String, harness: String): QuotaWindow? {
    val ready = entryReady(backend)
    return watchedHeadline(
        backend,
        harness,
        ready,
        entryAccount(backend, harness, ready),
        keepCurrent = false,
    )
}

/** 各台设备页上的入口：那台上当前的账号，和最要紧的一个额度窗口。 */
@Composable
internal fun AccountsEntry(
    backend: String,
    harness: String = Harnesses.DEFAULT,
    onOpen: () -> Unit,
) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val platform = LocalPlatform.current
    val ready = entryReady(backend)
    val account = entryAccount(backend, harness, ready)
    val headline = watchedHeadline(backend, harness, ready, account)
    // 摘要只放账号，最要紧的额度窗口用了多少放右侧（按紧张程度上色）；是哪个窗口点进去看，摘要才不折行
    ArrowPreference(
        title = Strings.settingsAccountsTitle(),
        summary =
            entrySummary(
                unusableReason(
                    deviceSettings,
                    backend,
                    ready,
                    platform.environment.setup,
                    settings.env?.user,
                ),
                account,
            ),
        startAction = { SettingsIcon(MiuixSymbolIcons.ContactsBook, enabled = ready) },
        endActions = {
            if (headline != null) {
                PreferenceValue(
                    Strings.settingsAccountsUsedPercent(headline.percent),
                    color = severityColor(headline.severity, Color.Unspecified),
                )
            }
        },
        enabled = ready,
        onClick = onOpen,
    )
}

/**
 * 主机 [backend] 的账号与额度：那台上当前账号的订阅额度（Claude Code 给的，和 /usage 同一份），以及核心内化管理的几个账号与中转
 * 切换、添加、移除。切换改的是那台上对应工具的登录状态：两个 Zeta 和终端里使用的是同一份存档。各台设备各管各的，
 * 可以登录不同的账号。都经那台的核心做（[AccountService]），手机本机和远程设备一样。
 *
 * Claude 账号存档与终端里的 `zeta-helper switch` 共用：存在那台的 `~/.local/state/claude-switch`（中转目标存在
 * `~/.config/claude-switch/targets/`）里，每个账号一份登录令牌。切换前关掉本包闲着的对话进程（内容不丢，下次发消息时接着用新账号）； 另一个 Zeta
 * 或终端里开着对应工具进程时核心不让换。添加账号：核心先把在用的号存档并退出，再在那台上起对应工具的登录（如 `claude auth login`），
 * 这边打开授权网址、贴回授权码；新号的名字自动起成 `claude-b`、`claude-c` 这样。移除只删那台设备上的存档和记录，服务器上的登录还在。
 */
@Composable
internal fun AccountsScreen(
    backend: String,
    onBack: () -> Unit,
    harness: String = Harnesses.DEFAULT,
) {
    val deviceSettings = LocalDeviceSettings.current
    val accounts = LocalAccounts.current
    val service = accounts.accounts(backend, harness)
    val quota = accounts.quota(backend, harness)
    var adding by remember { mutableStateOf(false) }
    var confirming by remember { mutableStateOf<ClaudeAccount?>(null) }
    var removing by remember { mutableStateOf<ClaudeAccount?>(null) }
    var switchingRelay by remember { mutableStateOf<ClaudeRelay?>(null) }
    var confirmingLogout by remember { mutableStateOf(false) }
    var nextOpenId by rememberSaveable { mutableIntStateOf(0) }
    var editing by
        rememberSaveable(stateSaver = OpenTargetSaver) { mutableStateOf<OpenTarget?>(null) }
    LaunchedEffect(harness) {
        service.refresh()
        quota.refresh()
    }
    Box(Modifier.fillMaxSize()) {
        MiuixPage(
            title =
                if (backend == Backends.LOCAL) Strings.settingsAccountsTitle()
                else Strings.settingsAccountsTitleOnDevice(deviceSettings.backendName(backend)),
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
                        service.switchTo(account)
                        confirming = null
                    },
                    onRemove = { account ->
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
                    onSwitch = { confirming = it },
                    onRemove = { removing = it },
                    onAdd = { service.prepareLogin { adding = true } },
                    onLogout = { confirmingLogout = true },
                )
            }
            item(key = "relays") {
                RelaysGroup(
                    service = service,
                    onSwitch = { switchingRelay = it },
                    onEdit = { editing = OpenTarget(++nextOpenId, it?.name) },
                )
            }
            service.problem?.let { problem ->
                item(key = "problem") {
                    ListNotice(problem, StatusTone.Error)
                }
            }
        }
        SlideInPage(adding) {
            LoginScreen(
                backend = backend,
                harness = harness,
                onBack = { adding = false },
            )
        }
        SlideInPage(editing, onBack = { editing = null }) { target ->
            key(target.openId) {
                RelayScreen(
                    service = service,
                    original =
                        target.id?.let { name ->
                            service.state?.relays?.firstOrNull { it.name == name }
                        },
                    onBack = { editing = null },
                )
            }
        }
    }
    BackHandler(enabled = adding) {
        service.login.cancel()
        adding = false
    }
    // 离开页面时，上一次没做成的原因不再挂着
    DisposableEffect(Unit) { onDispose { service.dismissProblem() } }
}

/** 切换、移除账号前的确认框。 */
@Composable
private fun AccountDialogs(
    command: String,
    confirming: ClaudeAccount?,
    removing: ClaudeAccount?,
    onSwitch: (ClaudeAccount) -> Unit,
    onRemove: (ClaudeAccount) -> Unit,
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

/**
 * 订阅额度：各个时间窗的用量（刷新在顶栏）。在用中转（核心说的 [QuotaService.relay]）时没有订阅额度，只说这一句；在用账号登录已失效
 * （[QuotaService.loginEnded]）时也只说一句。
 */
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
    // 中枢说不显示额度（还不知道是不是订阅账号）时这一组不画
    val view = quota.view ?: return
    // 没有时间窗可画时，说明（取不到的原因）当作组里唯一的一行
    if (view.unavailable || (view.windows.isEmpty() && view.extra == null)) {
        PreferenceGroup(title = Strings.settingsAccountsQuota()) {
            item(key = "note") { BasicComponent(title = view.footnote) }
        }
        return
    }
    PreferenceGroup(title = Strings.settingsAccountsQuota(), footer = view.footnote) {
        item(key = "windows") {
            Column(
                modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
            ) {
                QuotaWindows(view)
            }
        }
    }
}

/** 账号：核心管理的几个账号，在用的标“当前”（登录已失效时换成“重新登录”，点了走添加账号的登录流程），别的点开可以切换或移除；最后是添加账号。 */
@Composable
private fun AccountsGroup(
    service: AccountService,
    onSwitch: (ClaudeAccount) -> Unit,
    onRemove: (ClaudeAccount) -> Unit,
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
                BasicComponent(
                    title = Strings.setupLogout(),
                    enabled = working == null,
                    onClick = onLogout,
                )
            }
        }
    }
}

/**
 * 账号一行的说明。名字使用核心存档名（claude、claude-b…）；在用的登录还没记过时没有名字，添加账号时会自动记下。
 * 登录失效只在在用的那行写进说明（右边是「重新登录」），别的账号写在右边（[AccountRow]）。
 */
private fun accountSummary(account: ClaudeAccount, isCurrent: Boolean): String? =
    listOfNotNull(
            account.id.ifBlank { null },
            account.organization.ifBlank { null },
            account.plan.ifBlank { null },
            if (isCurrent && account.expired) Strings.settingsAccountsLoginEnded() else null,
            if (account.id.isBlank()) Strings.settingsAccountsUnnamed() else null,
        )
        .joinToString(" · ")
        .ifBlank { null }

/** 一个账号：在用的只标“当前”，登录已失效时换成能点的“重新登录”（[onRelogin]）；别的点开是切换和移除的菜单，登录已失效的右边写「登录已失效」， 菜单最前面多一项「重新登录」。 */
@Composable
private fun AccountRow(
    account: ClaudeAccount,
    summary: String?,
    isCurrent: Boolean,
    enabled: Boolean,
    onSwitch: (ClaudeAccount) -> Unit,
    onRemove: (ClaudeAccount) -> Unit,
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

/** 中转：每行名字、地址（有默认模型时附上），在用的标“当前”；点行切换过去，右边的按钮进编辑页；最后是添加中转。 */
@Composable
private fun RelaysGroup(
    service: AccountService,
    onSwitch: (ClaudeRelay) -> Unit,
    onEdit: (ClaudeRelay?) -> Unit,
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
                    // 在用的不用再切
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

/**
 * 设备用不了时入口上写的原因，和设备页上的说法一样：手机本机是 Linux 环境的状态（[linuxState]，如「无 root」；本机 [ready] 为 false 时 Debian
 * 没就绪或没有环境，不会是用户名），远程主机是 [hostProblem]（如「已断开」）。
 */
internal fun unusableReason(
    deviceSettings: DeviceSettingsStore,
    backend: String,
    ready: Boolean,
    setup: SetupState? = null,
    linuxUser: String? = null,
): String? =
    when {
        ready -> null
        backend == Backends.LOCAL ->
            if (setup != null) linuxState(setup, linuxUser).text
            else hostProblem(deviceSettings, backend)?.text
        else -> hostProblem(deviceSettings, backend, setup, linuxUser)?.text
    }
