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
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.PermissionStatus
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.SetupState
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
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.pane.hostIcon
import com.dzshzx.zeta.ui.setup.RemoteHostsScreen
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.preference.SwitchPreference

@Composable
internal fun SettingsScreen(
    onBack: () -> Unit,
    onOpenLinux: () -> Unit,
    onRevealSession: (String) -> Unit = {},
    /** 回到聊天页：设置页、侧栏和别的盖在聊天页上的页面一起收起（由 MainActivity 做）。 */
    onShowChat: () -> Unit = onBack,
) {
    // 子页面栈挂在设置页自己身上：支持在子页里继续压入另一子页（如远程主机 -> SSH 密钥），返回键逐层出栈并保留底层状态。
    // 主机页（[host]）独立于子页栈，通知深链或定位会话时会重置整条子页栈。
    var subPages by
        rememberSaveable(stateSaver = SettingsSubPageStackSaver) {
            mutableStateOf<List<SettingsSubPage>>(emptyList())
        }
    val pushSubPage: (SettingsSubPage) -> Unit = { page ->
        subPages = pushSettingsSubPage(subPages, page)
    }
    val popSubPage: () -> Unit = { subPages = popSettingsSubPage(subPages) }
    val clearSubPages: () -> Unit = { subPages = emptyList() }
    // 正打开着的主机页（[Backends] 的编号）
    var host by rememberSaveable { mutableStateOf<String?>(null) }
    val hostTransition = remember { MutableTransitionState(host != null) }
    hostTransition.targetState = host != null
    val settledSubPages = remember { SettledPageSet<SettingsSubPage>() }
    LaunchedEffect(subPages) { settledSubPages.retainOnly(subPages) }
    val retainedHost = rememberRetained(host)
    Box(Modifier.fillMaxSize()) {
        ProvidePageOcclusion(
            occluded = {
                (host != null && hostTransition.isSettledVisible) ||
                    settledSubPages.anySettledIn(subPages)
            },
        ) {
            SettingsHome(
                onOpenHost = { host = it },
                onBack = onBack,
                onOpenSubPage = pushSubPage,
            )
        }
        SlideInPage(hostTransition, onBack = { host = null }) {
            retainedHost?.let { id ->
                ProvidePageOcclusion(occluded = { settledSubPages.anySettledIn(subPages) }) {
                    HostSettingsScreen(
                        backend = id,
                        onBack = { host = null },
                        onOpenLinux = onOpenLinux,
                        // 打开某次运行的对话：设置页整个关掉，回到聊天页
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
        ) { page ->
            val closePage: () -> Unit = { if (subPages.lastOrNull() == page) popSubPage() }
            when (page) {
                SettingsSubPage.Appearance -> AppearanceScreen(onBack = closePage)
                SettingsSubPage.PermissionHealth ->
                    PermissionHealthScreen(
                        onBack = closePage,
                        onOpenLinux = onOpenLinux,
                    )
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
                SettingsSubPage.Backup -> SettingsBackupScreen(onBack = closePage)
                // 定位到侧栏里的会话：设置页整个关掉，侧栏由 MainActivity 打开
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
    // 从通知点进来（比如无障碍被关掉的提醒）：直接打开那一页并清掉旧栈
    LaunchedEffect(SettingsLink.pending) {
        SettingsLink.pending?.let {
            host = null
            subPages = listOf(it)
            SettingsLink.pending = null
        }
    }
    // 仪器测试直接打开主机页（SettingsLink.HOST_EXTRA）：只有测试版认，正式版里这段被 R8 去掉
    if (BuildConfig.TEST_BUILD)
        LaunchedEffect(SettingsLink.pendingHost) {
            SettingsLink.pendingHost?.let {
                clearSubPages()
                host = it
                SettingsLink.pendingHost = null
            }
        }
}

/** 设置子页栈持久化：存成逗号分隔的 link 字符串，避免单元素 List 在 SavedStateHandle 中序列化失败。 */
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

/**
 * 设置首页：最上面是各台主机（手机和远程主机），点进去是那台上新对话的默认值、Claude Code 的配置和连接（[HostSettingsScreen]）； 下面几组是 Zeta
 * 自己的设置，哪台主机都一样。
 */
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
                    // 只在 Zeta 显示在前台时起作用；切到别的应用或回到桌面，屏幕照常按系统设置熄灭
                    SwitchPreference(
                        title = Strings.settingsHomeKeepScreenOn(),
                        startAction = { SettingsIcon(ZetaIcons.Sun) },
                        checked = settings.keepScreenOn,
                        onCheckedChange = { settings.keepScreenOn = it },
                    )
                }
                item {
                    // 关着的时候，回答里的网络图片先显示成一个“加载图片”的小条，点一下才去取
                    SwitchPreference(
                        title = Strings.settingsHomeAutoLoadImages(),
                        startAction = { SettingsIcon(MiuixSymbolIcons.Image) },
                        checked = deviceSettings.autoLoadRemoteImages,
                        onCheckedChange = { deviceSettings.setAutoLoadRemoteImages(it) },
                    )
                }
                item {
                    // 全局控制代码块、改动对比、命令输出与文本页是否自动折行
                    SwitchPreference(
                        title = Strings.settingsHomeWrapLines(),
                        startAction = { SettingsIcon(ZetaIcons.WrapText) },
                        checked = deviceSettings.wrapLines,
                        onCheckedChange = { deviceSettings.setWrapLines(it) },
                    )
                }
                item { BusySendModeRow(deviceSettings) }
                item {
                    // 一轮回答完了用系统的朗读引擎念出来，锁屏也接着读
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

/**
 * 首页的一台主机：名字，下面一行是它在哪（手机里的 Debian，或远程主机的地址和连法），右边是它新对话的默认模型和思考强度；
 * 还没读过的、能用了就读一次（每次都重读要连一遍所有远程主机，点进主机页时才重读那台）。手机的 Debian 没就绪时右边写状态 （出问题红字），经 Debian 连的远程主机写「Debian
 * 未就绪」，「连接」关着的远程主机写「已断开」。
 */
@Composable
private fun HostEntry(backend: String, onOpen: () -> Unit) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val platform = LocalPlatform.current
    val host = deviceSettings.remoteHost(backend)
    val usable = deviceSettings.usable(backend)
    val harness = deviceSettings.defaultHarness(backend)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    LaunchedEffect(backend, harness, usable) {
        if (usable && deviceSettings.claudeDefaults(backend, harness) == null) {
            deviceSettings.refreshClaudeDefaults(backend, harness)
        }
    }
    val problem =
        hostProblem(deviceSettings, backend, platform.environment.setup, settings.env?.user)
    ArrowPreference(
        title = deviceSettings.backendName(backend),
        summary =
            host?.let { RemoteHosts.displayTarget(it.target) + " · " + it.via.label }
                ?: RemoteHosts.LOCAL_SUMMARY,
        startAction = { SettingsIcon(hostIcon(backend)) },
        endActions = {
            when {
                problem != null -> HostStateValue(problem)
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

/** 「权限健康」：有几项要处理，有 root 时进去可以一键授予。 */
@Composable
private fun PermissionHealthEntry(onOpen: () -> Unit) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val platform = LocalPlatform.current
    val items =
        PermissionHealth.items(
            rememberPermissionSnapshot(),
            settings,
            deviceSettings,
            platform.environment,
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

/**
 * 设备 [backend] 用不了时的状态和要不要红字（能用时为 null）：手机是 Debian 的状态（[linuxState]），「连接」关着的远程主机是「已断开」，经 Debian
 * 连的远程主机在 Debian 没就绪时是「Debian 未就绪」。
 */
internal fun hostProblem(
    deviceSettings: DeviceSettingsStore,
    backend: String,
    setup: SetupState? = null,
    linuxUser: String? = null,
): HostState? {
    val host = deviceSettings.remoteHost(backend)
    return when {
        deviceSettings.usable(backend) -> null
        backend == Backends.LOCAL ->
            if (setup != null) linuxState(setup, linuxUser)
            else HostState(Strings.commonNotInstalled(), bad = true)
        // 刚删掉的远程主机（页面退场动画期间还在画）：不是这台手机，不拿本机的 Linux 状态冒充
        host == null -> HostState(Strings.settingsHomeDisconnected())
        !host.connected -> HostState(Strings.settingsHomeDisconnected())
        setup == SetupState.Checking -> HostState(Strings.commonChecking())
        else -> HostState(Strings.settingsHomeDebianNotReady(), bad = true)
    }
}
