package com.dzshzx.zeta.ui.settings

import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import com.dzshzx.zeta.BuildConfig
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.PermissionStatus
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.hub.BusySendModes
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.SlideInPageStack
import com.dzshzx.zeta.ui.browser.BrowserActivity
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.SettledPageSet
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.isSettledVisible
import com.dzshzx.zeta.ui.components.isVisibleOrTransitioning
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.SwitchPreference
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.setup.RemoteHostsScreen
import top.yukonga.miuix.kmp.preference.ArrowPreference

@Composable
internal fun SettingsScreen(
    onBack: () -> Unit,
    onRevealSession: (String) -> Unit = {},
    onShowChat: () -> Unit = onBack,
) {
    var subPages by
        rememberSaveable(stateSaver = SettingsSubPageStackSaver) {
            mutableStateOf<List<SettingsSubPage>>(emptyList())
        }
    val pushSubPage: (SettingsSubPage) -> Unit = { page ->
        subPages = pushSettingsSubPage(subPages, page)
    }
    val popSubPage: () -> Unit = { subPages = popSettingsSubPage(subPages) }
    val clearSubPages: () -> Unit = { subPages = emptyList() }
    var host by rememberSaveable { mutableStateOf<String?>(null) }
    val hostTransition = remember { MutableTransitionState(host != null) }
    hostTransition.targetState = host != null
    var hostScrubbing by remember { mutableStateOf(false) }
    val settledSubPages = remember { SettledPageSet<SettingsSubPage>() }
    var shownSubPages by remember { mutableStateOf<List<SettingsSubPage>>(emptyList()) }
    LaunchedEffect(subPages) { settledSubPages.retainOnly(subPages) }
    val retainedHost = rememberRetained(host)
    val hasVisibleSubPages = subPages.isNotEmpty() || shownSubPages.isNotEmpty()
    Box(Modifier.fillMaxSize()) {
        ProvidePageOcclusion(
            occluded = {
                (host != null && hostTransition.isSettledVisible && !hostScrubbing) ||
                    settledSubPages.anySettledIn(subPages)
            },
            isolateNavigation = {
                host != null || hostTransition.isVisibleOrTransitioning || hasVisibleSubPages
            },
        ) {
            SettingsHome(
                onOpenHost = { host = it },
                onBack = onBack,
                onOpenSubPage = pushSubPage,
            )
        }
        SlideInPage(
            state = hostTransition,
            onBack = { host = null },
            onBackScrubChange = { hostScrubbing = it },
        ) {
            retainedHost?.let { id ->
                ProvidePageOcclusion(
                    occluded = { settledSubPages.anySettledIn(subPages) },
                    isolateNavigation = { hasVisibleSubPages },
                ) {
                    HostSettingsScreen(
                        backend = id,
                        onBack = { host = null },
                        onShowChat = {
                            host = null
                            onShowChat()
                        },
                    )
                }
            }
        }
        SlideInPageStack(
            pages = subPages,
            onBack = popSubPage,
            onSettledChange = settledSubPages::setSettled,
            onShownChange = { shownSubPages = it },
        ) { page ->
            val closePage: () -> Unit = { if (subPages.lastOrNull() == page) popSubPage() }
            when (page) {
                SettingsSubPage.Appearance -> AppearanceScreen(onBack = closePage)
                SettingsSubPage.PermissionHealth -> PermissionHealthScreen(onBack = closePage)
                SettingsSubPage.Phone ->
                    PhoneScreen(
                        onBack = closePage,
                        onOpenHost = { id ->
                            clearSubPages()
                            host = id
                        },
                    )
                SettingsSubPage.RemoteHosts ->
                    RemoteHostsScreen(
                        onBack = closePage,
                        onOpenKeys = { pushSubPage(SettingsSubPage.SshKeys) },
                    )
                SettingsSubPage.SshKeys -> SshKeysScreen(onBack = closePage)
                SettingsSubPage.Diagnostics -> DiagnosticsScreen(onBack = closePage)
                SettingsSubPage.License -> LicenseScreen(onBack = closePage)
                SettingsSubPage.OpenSource -> OpenSourceScreen(onBack = closePage)
                SettingsSubPage.Credits -> CreditsScreen(onBack = closePage)
                SettingsSubPage.Update -> UpdateScreen(onBack = closePage)
                SettingsSubPage.Assistant -> AssistantSettingsScreen(onBack = closePage)
                SettingsSubPage.Voice -> VoiceInputScreen(onBack = closePage)
                SettingsSubPage.Backup -> SettingsBackupScreen(onBack = closePage)
                SettingsSubPage.Storage ->
                    StorageScreen(
                        onBack = closePage,
                        onRevealSession = {
                            clearSubPages()
                            onRevealSession(it)
                        },
                    )
            }
        }
    }
    LaunchedEffect(SettingsLink.pending) {
        SettingsLink.pending?.let {
            host = null
            subPages = listOf(it)
            SettingsLink.pending = null
        }
    }
    if (BuildConfig.TEST_BUILD)
        LaunchedEffect(SettingsLink.pendingHost) {
            SettingsLink.pendingHost?.let {
                clearSubPages()
                host = it
                SettingsLink.pendingHost = null
            }
        }
}

internal val SettingsSubPageStackSaver: Saver<List<SettingsSubPage>, String> =
    Saver(
        save = { pages -> pages.joinToString(",") { it.link } },
        restore = { saved ->
            if (saved.isEmpty()) emptyList() else saved.split(",").mapNotNull(SettingsLink::page)
        },
    )

internal fun pushSettingsSubPage(
    stack: List<SettingsSubPage>,
    page: SettingsSubPage,
): List<SettingsSubPage> = stack.filterNot { it == page } + page

internal fun popSettingsSubPage(stack: List<SettingsSubPage>): List<SettingsSubPage> =
    stack.dropLast(1)

@Composable
private fun SettingsHome(
    onOpenHost: (String) -> Unit,
    onBack: () -> Unit,
    onOpenSubPage: (SettingsSubPage) -> Unit,
) {
    val context = LocalContext.current
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    LaunchedEffect(bridge) {
        bridge?.accounts?.openSettings()
        bridge?.config?.refreshPrefs()
    }
    MiuixPage(
        title = Strings.settingsHomeTitle(),
        onBack = onBack,
    ) {
        item(key = "hosts") {
            PreferenceGroup(title = Strings.settingsHomeDevices()) {
                deviceSettings.backends.forEach { backend ->
                    item { HostEntry(backend) { onOpenHost(backend) } }
                }
                item {
                    ArrowPreference(
                        title = Strings.settingsHomeAddRemote(),
                        startAction = { SettingsIcon(MiuixSymbolIcons.Add) },
                        onClick = { onOpenSubPage(SettingsSubPage.RemoteHosts) },
                    )
                }
                item {
                    ArrowPreference(
                        title = Strings.sshKeyTitle(),
                        startAction = { SettingsIcon(MiuixSymbolIcons.Lock) },
                        onClick = { onOpenSubPage(SettingsSubPage.SshKeys) },
                    )
                }
            }
        }
        item(key = "phone") {
            PreferenceGroup(title = Strings.settingsHomePhoneAndTools()) {
                item {
                    ArrowPreference(
                        title = Strings.settingsTitlePhone(),
                        startAction = { SettingsIcon(ZetaIcons.Tap) },
                        endActions = {
                            PreferenceValue(
                                if (settings.phoneTools) Strings.commonOn()
                                else Strings.settingsHomeOff(),
                            )
                        },
                        onClick = { onOpenSubPage(SettingsSubPage.Phone) },
                    )
                }
                item { AssistantEntry { onOpenSubPage(SettingsSubPage.Assistant) } }
                item { VoiceInputEntry { onOpenSubPage(SettingsSubPage.Voice) } }
                item {
                    ArrowPreference(
                        title = Strings.settingsHomeBrowser(),
                        startAction = { SettingsIcon(ZetaIcons.Globe) },
                        onClick = { BrowserActivity.open(context) },
                    )
                }
                item {
                    PermissionHealthEntry { onOpenSubPage(SettingsSubPage.PermissionHealth) }
                }
            }
        }
        item(key = "general") {
            PreferenceGroup(title = Strings.settingsHomeGeneral()) {
                item { LanguageRow() }
                item {
                    ArrowPreference(
                        title = Strings.settingsTitleAppearance(),
                        startAction = { SettingsIcon(MiuixSymbolIcons.Theme) },
                        endActions = {
                            PreferenceValue(
                                when (deviceSettings.darkTheme) {
                                    null -> Strings.commonFollowSystem()
                                    false -> Strings.commonThemeLight()
                                    true -> Strings.commonThemeDark()
                                },
                            )
                        },
                        onClick = { onOpenSubPage(SettingsSubPage.Appearance) },
                    )
                }
                item {
                    SwitchPreference(
                        title = Strings.settingsHomeKeepScreenOn(),
                        startAction = { SettingsIcon(MiuixSymbolIcons.DisplayBrightness) },
                        checked = settings.keepScreenOn,
                        onCheckedChange = { settings.keepScreenOn = it },
                    )
                }
                item {
                    SwitchPreference(
                        title = Strings.settingsHomeAutoLoadImages(),
                        startAction = { SettingsIcon(MiuixSymbolIcons.Image) },
                        checked = deviceSettings.autoLoadRemoteImages,
                        onCheckedChange = { deviceSettings.setAutoLoadRemoteImages(it) },
                    )
                }
                item {
                    SwitchPreference(
                        title = Strings.settingsHomeWrapLines(),
                        startAction = { SettingsIcon(ZetaIcons.WrapText) },
                        checked = deviceSettings.wrapLines,
                        onCheckedChange = { deviceSettings.setWrapLines(it) },
                    )
                }
                item {
                    SwitchPreference(
                        title = Strings.settingsHomeTurnTopReading(),
                        startAction = { SettingsIcon(ZetaIcons.ArrowUp) },
                        checked = settings.turnTopReading,
                        onCheckedChange = { settings.turnTopReading = it },
                    )
                }
                item { BusySendModeRow(deviceSettings) }
                item {
                    SwitchPreference(
                        title = Strings.settingsHomeAutoRead(),
                        startAction = { SettingsIcon(MiuixSymbolIcons.VolumeUp) },
                        checked = settings.autoReadAnswers,
                        onCheckedChange = { settings.autoReadAnswers = it },
                    )
                }
                item { StorageEntry { onOpenSubPage(SettingsSubPage.Storage) } }
                item {
                    ArrowPreference(
                        title = Strings.settingsBackupTitle(),
                        startAction = { SettingsIcon(ZetaIcons.Archive) },
                        onClick = { onOpenSubPage(SettingsSubPage.Backup) },
                    )
                }
            }
        }
        item(key = "about") { AboutGroup(onOpenSubPage) }
    }
}

@Composable
private fun BusySendModeRow(deviceSettings: DeviceSettingsStore) {
    val modes =
        listOf(
            BusySendModes.AFTER_STEP,
            BusySendModes.INTERRUPT,
            BusySendModes.AFTER_TURN,
        )
    val labels =
        listOf(
            Strings.settingsBusySendAfterStep(),
            Strings.settingsBusySendInterrupt(),
            Strings.settingsBusySendAfterTurn(),
        )
    val selected =
        modes.indexOf(BusySendModes.normalize(deviceSettings.busySendMode)).coerceAtLeast(0)
    DropdownPreference(
        title = Strings.settingsHomeBusySendMode(),
        startAction = { SettingsIcon(ZetaIcons.Bolt) },
        items = labels,
        selectedIndex = selected,
        onSelectedIndexChange = { index -> deviceSettings.setBusySendMode(modes[index]) },
    )
}

@Composable
private fun HostEntry(backend: String, onOpen: () -> Unit) {
    val deviceSettings = LocalDeviceSettings.current
    val host = deviceSettings.remoteHost(backend)
    val usable = deviceSettings.usable(backend)
    val harness = deviceSettings.defaultHarness(backend)
    val defaults = deviceSettings.harnessDefaults(backend, harness)
    LaunchedEffect(backend, harness, usable) {
        if (usable && deviceSettings.harnessDefaults(backend, harness) == null) {
            deviceSettings.refreshHarnessDefaults(backend, harness)
        }
    }
    val problem = hostProblem(deviceSettings, backend)
    ArrowPreference(
        title = deviceSettings.backendName(backend),
        summary = host?.let { RemoteHosts.displayTarget(it.target) }.orEmpty(),
        startAction = { SettingsIcon(ZetaIcons.Server) },
        endActions = {
            when {
                problem != null -> PreferenceValue(problem)
                defaults != null ->
                    PreferenceValue(
                        hostDefaultsSummary(
                            defaults,
                            deviceSettings.modelChoices(backend, harness),
                            harness,
                        ),
                    )
            }
        },
        onClick = onOpen,
    )
}

@Composable
private fun PermissionHealthEntry(onOpen: () -> Unit) {
    val settings = LocalSettings.current
    val platform = LocalPlatform.current
    val items =
        PermissionHealth.items(
            rememberPermissionSnapshot(),
            settings,
            rememberHasRoot(),
            platform.schedules,
            platform.notifyRules,
        )
    PermissionHealthRow(items, onOpen)
}

internal fun permissionHealthSummaryTone(items: List<PermissionItem>): StatusTone? =
    when {
        items.any { it.status == PermissionStatus.Missing } -> StatusTone.Error
        items.any { it.needsAttention } -> StatusTone.Warning
        else -> null
    }

@Composable
internal fun PermissionHealthRow(items: List<PermissionItem>, onOpen: () -> Unit) {
    val issues = items.count { it.needsAttention }
    val checking = items.any { it.status == PermissionStatus.Checking }
    val tone = permissionHealthSummaryTone(items)
    val valueText =
        when {
            issues > 0 -> Strings.settingsHomeIssues(issues)
            checking -> Strings.commonChecking()
            else -> Strings.settingsHomeHealthy()
        }
    val alertColor = statusTextColor(tone, Color.Unspecified)
    ArrowPreference(
        title = Strings.settingsPermTitle(),
        modifier = Modifier.semantics { stateDescription = valueText },
        startAction = {
            SettingsIcon(
                icon = if (issues > 0) ZetaIcons.ShieldAlert else ZetaIcons.ShieldCheck,
                tint = alertColor,
            )
        },
        endActions = {
            PreferenceValue(
                text = valueText,
                color = alertColor,
            )
        },
        onClick = onOpen,
    )
}

internal fun hostProblem(deviceSettings: DeviceSettingsStore, backend: String): String? =
    if (deviceSettings.usable(backend)) null else Strings.settingsHomeDisconnected()
