package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.QuotaWindow
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.hub.RemoteDirPickerMode
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.KeepWatchedQuotasCurrent
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.TextTag
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.setup.LocalHostSetup
import com.dzshzx.zeta.ui.setup.PeerMcpScreen
import com.dzshzx.zeta.ui.setup.PhoneMcpScreen
import com.dzshzx.zeta.ui.setup.RemoteDirPickerScreen
import com.dzshzx.zeta.ui.setup.RemoteHostScreen
import com.dzshzx.zeta.ui.setup.problem
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

private enum class HostPage {
    PhoneMcp,
    PeerMcp,
    Schedules,
    NotifyTriggers,
}

@Composable
internal fun HostSettingsScreen(
    backend: String,
    onBack: () -> Unit,
    onOpenLinux: () -> Unit,
    onShowChat: () -> Unit,
    initialHarness: String? = null,
) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val platform = LocalPlatform.current
    val bridge = LocalHubBridge.current
    var page by rememberSaveable { mutableStateOf<HostPage?>(null) }
    var harness by
        rememberSaveable(backend) { mutableStateOf(initialHarness?.let(Harnesses::normalize)) }
    var harnessPage by rememberSaveable(backend) { mutableStateOf<HarnessPage?>(null) }
    val openHarness = { target: String, sub: HarnessPage? ->
        harness = Harnesses.normalize(target)
        harnessPage = sub
    }
    val closeHarness = {
        harness = null
        harnessPage = null
    }
    val close = { page = null }
    val ready = deviceSettings.usable(backend)
    val problem =
        hostProblem(deviceSettings, backend, platform.environment.setup, settings.env?.user)
    LaunchedEffect(backend, bridge) { bridge?.config?.refreshLocalClaude(backend) }
    if (ready) KeepWatchedQuotasCurrent()
    val versions = Harnesses.DISPLAY.associateWith { rememberCliVersion(backend, it, ready) }
    val items: LazyListScope.() -> Unit = {
        hostCliItems(
            backend = backend,
            ready = ready,
            problem = problem,
            versions = versions,
            onOpenHarness = { openHarness(it, null) },
            onOpen = { page = it },
        )
    }
    Box(Modifier.fillMaxSize()) {
        if (backend == Backends.LOCAL) LocalHostScreen(ready, onBack, onOpenLinux, items)
        else RemoteHostScreen(backend, onBack, items)
        val setup: (() -> Unit)? =
            if (ready) null
            else {
                {
                    close()
                    closeHarness()
                    if (backend == Backends.LOCAL) onOpenLinux()
                }
            }
        CompositionLocalProvider(LocalHostSetup provides setup) {
            SlideInPage(harness, onBack = closeHarness) { shown ->
                HarnessSettingsScreen(
                    backend = backend,
                    harness = shown,
                    page = harnessPage,
                    onOpen = { harnessPage = it },
                    onBack = closeHarness,
                    ready = ready,
                    problem = problem,
                    cliVersion = versions.getValue(Harnesses.normalize(shown)),
                )
            }
            SlideInPage(page, onBack = close) { shown ->
                HostSubPage(
                    backend = backend,
                    shown = shown,
                    close = close,
                    onShowChat = onShowChat,
                    onOpenToolPermissions = { target ->
                        close()
                        openHarness(target, HarnessPage.ToolPermissions)
                    },
                )
            }
        }
    }
}

@Composable
private fun HostSubPage(
    backend: String,
    shown: HostPage,
    close: () -> Unit,
    onShowChat: () -> Unit,
    onOpenToolPermissions: (String) -> Unit,
) {
    val defaultHarness = LocalDeviceSettings.current.defaultHarness(backend)
    when (shown) {
        HostPage.PhoneMcp ->
            PhoneMcpScreen(
                backend = backend,
                onBack = close,
                onOpenToolPermissions = onOpenToolPermissions,
            )
        HostPage.PeerMcp -> PeerMcpScreen(backend = backend, onBack = close)
        HostPage.Schedules ->
            ScheduleScreen(backend, onBack = close, onShowChat, defaultHarness = defaultHarness)
        HostPage.NotifyTriggers ->
            NotifyTriggerScreen(
                backend,
                onBack = close,
                onShowChat,
                defaultHarness = defaultHarness,
            )
    }
}

@Composable
private fun DefaultHarnessPreference(backend: String, enabled: Boolean, problemText: String?) {
    val deviceSettings = LocalDeviceSettings.current
    val conversations = LocalConversations.current
    FollowDropdownPreference(
        title = Strings.settingsHostDefaultHarness(),
        summary = problemText ?: Strings.settingsHostDefaultHarnessSummary(),
        choices = Harnesses.DISPLAY.map { it to Harnesses.title(it) },
        value = deviceSettings.defaultHarness(backend),
        followLabel = null,
        enabled = enabled,
        onChange = { picked ->
            val next = picked ?: return@FollowDropdownPreference
            deviceSettings.setDefaultHarness(backend, next)
            val conv = conversations.current
            if (conv.backend == backend && conv.canSwitchHarness) conv.setHarness(next)
        },
    )
}

private fun LazyListScope.hostCliItems(
    backend: String,
    ready: Boolean,
    problem: HostState?,
    versions: Map<String, CliVersionRead>,
    onOpenHarness: (String) -> Unit,
    onOpen: (HostPage) -> Unit,
) {
    item(key = "harnesses") {
        PreferenceGroup(title = Strings.settingsHostHarnesses()) {
            item { DefaultHarnessPreference(backend, ready, problem?.text) }
            Harnesses.DISPLAY.forEach { harness ->
                item {
                    HarnessRow(backend, harness, versions.getValue(harness), problem) {
                        onOpenHarness(harness)
                    }
                }
            }
        }
    }
    item(key = "this-device") {
        PreferenceGroup(title = Strings.settingsHostThisDevice()) {
            item { AutoTitleSwitch(backend, enabled = ready) }
            item {
                ArrowPreference(
                    title = Strings.setupPhoneMcpTitle(),
                    summary = Strings.setupPhoneMcpEntrySummary(),
                    enabled = ready,
                    onClick = { onOpen(HostPage.PhoneMcp) },
                )
            }
            item {
                ArrowPreference(
                    title = Strings.setupPeerMcpTitle(),
                    summary = Strings.setupPeerMcpEntrySummary(),
                    enabled = ready,
                    onClick = { onOpen(HostPage.PeerMcp) },
                )
            }
            item { IdleEndPreference(backend, ready, problem?.text) }
            item { ScheduleEntry(backend) { onOpen(HostPage.Schedules) } }
            item { NotifyTriggerEntry(backend) { onOpen(HostPage.NotifyTriggers) } }
        }
    }
}

@Composable
private fun HarnessRow(
    backend: String,
    harness: String,
    version: CliVersionRead,
    problem: HostState?,
    onClick: () -> Unit,
) {
    val isDefault = LocalDeviceSettings.current.defaultHarness(backend) == harness
    val headline = entryQuotaHeadline(backend, harness)
    ArrowPreference(
        title = Harnesses.title(harness),
        summary = harnessSummary(problem, version.label, headline),
        startAction = { SettingsIcon(ZetaIcons.harness(harness)) },
        endActions = { if (isDefault) TextTag(Strings.settingsHostHarnessDefaultTag()) },
        onClick = onClick,
    )
}

private fun harnessSummary(problem: HostState?, version: String, headline: QuotaWindow?): String =
    when {
        problem != null -> problem.text
        headline != null && headline.used == null -> "$version · ${headline.percent}"
        headline != null -> Strings.settingsHostHarnessQuota(version, headline.percent)
        else -> version
    }

@Composable
private fun LocalHostScreen(
    ready: Boolean,
    onBack: () -> Unit,
    onOpenLinux: () -> Unit,
    claude: LazyListScope.() -> Unit,
) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val platform = LocalPlatform.current
    var renaming by remember { mutableStateOf(false) }
    var cwdEditing by remember { mutableStateOf(false) }
    var cwdOpenKey by remember { mutableIntStateOf(0) }
    val defaultCwd = deviceSettings.defaultCwd(Backends.LOCAL)
    MiuixPage(
        title = deviceSettings.backendName(Backends.LOCAL),
        onBack = onBack,
        dialogs = {
            DeviceNameDialog(Backends.LOCAL, show = renaming, onDismiss = { renaming = false })
        },
    ) {
        claude()
        item(key = "device") {
            PreferenceGroup(
                title = Strings.settingsHostDevice(),
                footer = Strings.settingsHostLinuxFooter(),
            ) {
                item { DeviceNameRow(Backends.LOCAL) { renaming = true } }
                item {
                    ArrowPreference(
                        title = Strings.setupDefaultCwd(),
                        summary = defaultCwd,
                        enabled = ready,
                        onClick = {
                            cwdOpenKey++
                            cwdEditing = true
                        },
                    )
                }
                item {
                    ArrowPreference(
                        title = Strings.settingsTitleLinux(),
                        endActions = {
                            HostStateValue(
                                linuxState(platform.environment.setup, settings.env?.user),
                            )
                        },
                        onClick = onOpenLinux,
                    )
                }
            }
        }
    }
    SlideInPage(cwdEditing, onBack = { cwdEditing = false }) {
        RemoteDirPickerScreen(
            backend = Backends.LOCAL,
            mode = RemoteDirPickerMode.DefaultCwd,
            initialPath = defaultCwd,
            openKey = cwdOpenKey,
            active = cwdEditing,
            onSelected = { cwdEditing = false },
            onBack = { cwdEditing = false },
        )
    }
}

internal data class HostState(val text: String, val bad: Boolean = false)

@Composable
internal fun RowScope.HostStateValue(state: HostState) {
    PreferenceValue(
        state.text,
        color = if (state.bad) MiuixTheme.colorScheme.error else Color.Unspecified,
    )
}

internal fun linuxState(setup: SetupState, linuxUser: String?): HostState =
    when (setup) {
        SetupState.Checking -> HostState(Strings.commonChecking())
        SetupState.NoRoot -> HostState(Strings.settingsHostNoRoot(), bad = true)
        SetupState.NoEnvironment -> HostState(Strings.commonNotInstalled(), bad = true)
        SetupState.Ready ->
            linuxUser?.let { HostState(it) } ?: HostState(Strings.commonNotInstalled(), bad = true)
    }
