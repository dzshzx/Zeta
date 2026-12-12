package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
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
import com.dzshzx.zeta.ui.setup.RemoteHostScreen
import com.dzshzx.zeta.ui.setup.problem
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 设备页往下的一层（整台设备的，不分工具）：手机工具、跨对话互通、定时任务、通知触发。 */
private enum class HostPage {
    PhoneMcp,
    PeerMcp,
    Schedules,
    NotifyTriggers,
}

/**
 * 设置 › 一台设备（手机或一台远程设备）：新对话默认用哪个工具；「编程工具」一组每个工具一行（版本、额度），点进去是那个工具的子页
 * （[HarnessSettingsScreen]）；「这台设备」一组是不分工具的手机工具、闲置超时、定时任务、通知触发。[initialHarness] 不为空时打开就在
 * 那个工具的子页上（对话里的 /config），返回回到设备页。
 */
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
    // 打开着的工具子页（工具名）和它往下的一层：只经 openHarness、closeHarness 改，两个一起换，不留上一个工具的下一层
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
    // 这台的本地设置（闲置超时的选项、各工具的自动压缩等）可能在别处改过：每次打开设备页都重读
    LaunchedEffect(backend, bridge) { bridge?.config?.refreshLocalClaude(backend) }
    // 各工具一行的额度：只订阅，这一页统一每分钟重读一次
    if (ready) KeepWatchedQuotasCurrent()
    // 各工具的版本：这一页读一份，工具行和工具子页里的版本行共用（子页里装好、更新后工具行跟着变）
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
        if (backend == Backends.LOCAL) LocalHostScreen(onBack, onOpenLinux, items)
        else RemoteHostScreen(backend, onBack, items)
        // 子页读不出来、原因是这台用不了时，出错行上的「去设置」：手机去 Linux 环境页，远程设备回到这台的设备页（连接在这一页上）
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
                    // 手机工具页里「去设置」某个工具的工具权限：落到那个工具子页的工具权限页，返回先回工具子页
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
private fun DefaultHarnessPreference(backend: String) {
    val deviceSettings = LocalDeviceSettings.current
    val conversations = LocalConversations.current
    FollowDropdownPreference(
        title = Strings.settingsHostDefaultHarness(),
        summary = Strings.settingsHostDefaultHarnessSummary(),
        choices = Harnesses.DISPLAY.map { it to Harnesses.title(it) },
        value = deviceSettings.defaultHarness(backend),
        followLabel = null,
        onChange = { picked ->
            val next = picked ?: return@FollowDropdownPreference
            deviceSettings.setDefaultHarness(backend, next)
            val conv = conversations.current
            if (conv.backend == backend && conv.canSwitchHarness) conv.setHarness(next)
        },
    )
}

/** 设备页上面几组：新对话默认工具；编程工具（每个工具一行，点进工具子页）；这台设备（不分工具的几项）。 */
private fun LazyListScope.hostCliItems(
    backend: String,
    ready: Boolean,
    problem: HostState?,
    versions: Map<String, CliVersionRead>,
    onOpenHarness: (String) -> Unit,
    onOpen: (HostPage) -> Unit,
) {
    item(key = "default-harness") { PreferenceGroup { item { DefaultHarnessPreference(backend) } } }
    item(key = "harnesses") {
        PreferenceGroup(title = Strings.settingsHostHarnesses()) {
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

/** 「编程工具」里的一行：工具标识、全名，摘要是那台上的版本和最要紧的额度窗口用了多少（和账号入口的同一个）；新对话默认用的那个右边标「默认」。 没装、设备用不了也能点进去看配置。 */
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

/** 一行的摘要：设备用不了时是原因，否则是版本那一段，有订阅额度时后面接上用了多少。 */
private fun harnessSummary(problem: HostState?, version: String, headline: QuotaWindow?): String =
    when {
        problem != null -> problem.text
        headline != null && headline.used == null -> "$version · ${headline.percent}"
        headline != null -> Strings.settingsHostHarnessQuota(version, headline.percent)
        else -> version
    }

/** 设置 › 手机：工具配置，下面是这台手机的自定义设备名和 Linux 环境（手机里的 Debian）的入口。 */
@Composable
private fun LocalHostScreen(
    onBack: () -> Unit,
    onOpenLinux: () -> Unit,
    claude: LazyListScope.() -> Unit,
) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val platform = LocalPlatform.current
    var renaming by remember { mutableStateOf(false) }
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
}

/** 设备或手机 Debian 现在怎样的一句话，[bad] 时要红字。 */
internal data class HostState(val text: String, val bad: Boolean = false)

/** 设置行右侧的 [HostState]：要红字的用错误色。 */
@Composable
internal fun RowScope.HostStateValue(state: HostState) {
    PreferenceValue(
        state.text,
        color = if (state.bad) MiuixTheme.colorScheme.error else Color.Unspecified,
    )
}

/** 手机的 Debian 现在怎样：就绪了是 Linux 用户名，没就绪时是原因（检查中、无 root、未安装）。 */
internal fun linuxState(setup: SetupState, linuxUser: String?): HostState =
    when (setup) {
        SetupState.Checking -> HostState(Strings.commonChecking())
        SetupState.NoRoot -> HostState(Strings.settingsHostNoRoot(), bad = true)
        SetupState.NoEnvironment -> HostState(Strings.commonNotInstalled(), bad = true)
        SetupState.Ready ->
            linuxUser?.let { HostState(it) } ?: HostState(Strings.commonNotInstalled(), bad = true)
    }
