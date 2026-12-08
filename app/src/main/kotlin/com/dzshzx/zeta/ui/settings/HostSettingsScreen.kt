package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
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
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.HarnessCaps
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.setup.AgyHooksScreen
import com.dzshzx.zeta.ui.setup.AgyPluginsScreen
import com.dzshzx.zeta.ui.setup.AgySettingsScreen
import com.dzshzx.zeta.ui.setup.AgySidecarsScreen
import com.dzshzx.zeta.ui.setup.ClaudeAgentsScreen
import com.dzshzx.zeta.ui.setup.ClaudeMcpScreen
import com.dzshzx.zeta.ui.setup.ClaudeMemoryScreen
import com.dzshzx.zeta.ui.setup.ClaudeSkillsScreen
import com.dzshzx.zeta.ui.setup.LocalHostSetup
import com.dzshzx.zeta.ui.setup.PhoneMcpScreen
import com.dzshzx.zeta.ui.setup.RemoteHostScreen
import com.dzshzx.zeta.ui.setup.ToolPermissionsScreen
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 主机页往下的一层：这台主机上的默认思考强度、账号、定时任务、通知触发和各工具自己的配置。 */
private enum class HostPage {
    PhoneMcp,
    DefaultEffort,
    Accounts,
    Schedules,
    NotifyTriggers,
    Memory,
    Skills,
    Mcp,
    Agents,
    ToolPermissions,
    AgySettings,
    AgyPlugins,
    AgyHooks,
    AgySidecars,
}

/**
 * 设置 › 一台主机（手机或一台远程主机）。支持选择这台设备上新建对话的默认工具（Claude Code / Antigravity）， 并可切换管理 Claude Code 与
 * Antigravity 的新对话默认值、账号与额度、CLI 版本更新以及各自的配置（规则/记忆、Skills、MCP、Subagent、工具权限）。
 */
@Composable
internal fun HostSettingsScreen(
    backend: String,
    onBack: () -> Unit,
    onOpenLinux: () -> Unit,
    onShowChat: () -> Unit,
    initialHarness: String = LocalDeviceSettings.current.defaultHarness(backend),
) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val platform = LocalPlatform.current
    val bridge = LocalHubBridge.current
    var page by rememberSaveable { mutableStateOf<HostPage?>(null) }
    var harness by
        rememberSaveable(backend) {
            mutableStateOf(Harnesses.normalize(initialHarness))
        }
    val close = { page = null }
    val ready = deviceSettings.usable(backend)
    val problem =
        hostProblem(deviceSettings, backend, platform.environment.setup, settings.env?.user)
    val reason =
        unusableReason(
            deviceSettings,
            backend,
            ready,
            platform.environment.setup,
            settings.env?.user,
        )
    // 默认值可能在那台的终端里改过（/model、/effort 存为默认）：每次打开或切换工具都重读
    LaunchedEffect(backend, harness, ready, bridge) {
        bridge?.config?.refreshLocalClaude(backend)
        if (ready) deviceSettings.refreshClaudeDefaults(backend, harness)
    }
    val items: LazyListScope.() -> Unit = {
        hostCliItems(
            backend = backend,
            harness = harness,
            ready = ready,
            problem = problem,
            unusableReason = reason,
            onSelectHarness = { harness = it },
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
                    if (backend == Backends.LOCAL) onOpenLinux()
                }
            }
        SlideInPage(page, onBack = close) { shown ->
            CompositionLocalProvider(LocalHostSetup provides setup) {
                HostSubPage(
                    backend = backend,
                    harness = harness,
                    problem = problem,
                    shown = shown,
                    close = close,
                    onShowChat = onShowChat,
                    onOpenToolPermissions = { targetHarness ->
                        harness = Harnesses.normalize(targetHarness)
                        page = HostPage.ToolPermissions
                    },
                )
            }
        }
    }
}

@Composable
private fun HostSubPage(
    backend: String,
    harness: String,
    problem: HostState?,
    shown: HostPage,
    close: () -> Unit,
    onShowChat: () -> Unit,
    onOpenToolPermissions: (String) -> Unit,
) {
    when (shown) {
        HostPage.PhoneMcp ->
            PhoneMcpScreen(
                backend = backend,
                onBack = close,
                onOpenToolPermissions = onOpenToolPermissions,
            )
        HostPage.DefaultEffort ->
            DefaultEffortScreen(
                backend = backend,
                harness = harness,
                onBack = close,
                problem = problem,
            )
        HostPage.Accounts -> AccountsScreen(backend = backend, onBack = close, harness = harness)
        HostPage.Schedules ->
            ScheduleScreen(backend, onBack = close, onShowChat, defaultHarness = harness)
        HostPage.NotifyTriggers ->
            NotifyTriggerScreen(backend, onBack = close, onShowChat, defaultHarness = harness)
        HostPage.Memory -> ClaudeMemoryScreen(backend = backend, onBack = close, harness = harness)
        HostPage.Skills -> ClaudeSkillsScreen(backend = backend, onBack = close, harness = harness)
        HostPage.Mcp -> ClaudeMcpScreen(backend = backend, onBack = close, harness = harness)
        HostPage.Agents -> ClaudeAgentsScreen(backend = backend, onBack = close, harness = harness)
        HostPage.ToolPermissions ->
            ToolPermissionsScreen(backend = backend, onBack = close, harness = harness)
        HostPage.AgySettings -> AgySettingsScreen(backend = backend, onBack = close)
        HostPage.AgyPlugins ->
            AgyPluginsScreen(backend = backend, harness = harness, onBack = close)
        HostPage.AgyHooks -> AgyHooksScreen(backend = backend, harness = harness, onBack = close)
        HostPage.AgySidecars ->
            AgySidecarsScreen(backend = backend, harness = harness, onBack = close)
    }
}

@Composable
private fun DefaultHarnessPreference(
    backend: String,
    onSelected: (String) -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val conversations = LocalConversations.current
    FollowDropdownPreference(
        title = Strings.settingsHostDefaultHarness(),
        summary = Strings.settingsHostDefaultHarnessSummary(),
        choices = Harnesses.ALL.map { it to Harnesses.shortTitle(it) },
        value = deviceSettings.defaultHarness(backend),
        followLabel = null,
        onChange = { picked ->
            val next = picked ?: return@FollowDropdownPreference
            deviceSettings.setDefaultHarness(backend, next)
            onSelected(next)
            val conv = conversations.current
            if (conv.backend == backend && conv.canSwitchHarness) conv.setHarness(next)
        },
    )
}

/** 主机页上面几组：默认工具选择、工具切换栏、新对话默认、账号与运行、工具自身配置。各组按工具描述里的能力列项。 */
private fun LazyListScope.hostCliItems(
    backend: String,
    harness: String,
    ready: Boolean,
    problem: HostState?,
    unusableReason: String?,
    onSelectHarness: (String) -> Unit,
    onOpen: (HostPage) -> Unit,
) {
    item(key = "default-harness") {
        PreferenceGroup {
            item { DefaultHarnessPreference(backend, onSelectHarness) }
            item {
                ArrowPreference(
                    title = Strings.setupPhoneMcpTitle(),
                    summary = Strings.setupPhoneMcpEntrySummary(),
                    enabled = ready,
                    onClick = { onOpen(HostPage.PhoneMcp) },
                )
            }
        }
    }
    item(key = "harness-tabs") {
        SegmentedTabs(
            tabs = Harnesses.ALL.map(Harnesses::shortTitle),
            selectedIndex = Harnesses.ALL.indexOf(Harnesses.normalize(harness)).coerceAtLeast(0),
            onSelect = { index -> Harnesses.ALL.getOrNull(index)?.let(onSelectHarness) },
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp),
        )
    }
    item(key = "defaults-$harness") { hostDefaultsGroup(backend, harness, problem, onOpen) }
    item(key = "runtime-$harness") {
        hostRuntimeGroup(backend, harness, ready, problem, unusableReason, onOpen)
    }
    item(key = "config-$harness") { hostConfigGroup(harness, ready, onOpen) }
}

@Composable
private fun hostDefaultsGroup(
    backend: String,
    harness: String,
    problem: HostState?,
    onOpen: (HostPage) -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val desc = Harnesses.desc(harness)
    val effortConfig =
        if (desc.caps.effortPerModel) deviceSettings.effortConfig(backend, harness) else null
    PreferenceGroup(
        title = Strings.settingsHostDefaults(),
        footer =
            Strings.settingsDefaultsFooter(
                desc.title,
                desc.caps.effort,
                if (desc.caps.contextWindow) "yes" else "no",
            ),
    ) {
        if (deviceSettings.claudeDefaults(backend, harness) == null) {
            item { DefaultsGroupPending(backend, harness, problem) }
            return@PreferenceGroup
        }
        item {
            DefaultModelPreference(
                backend = backend,
                harness = harness,
                pendingSummary = problem?.text ?: Strings.settingsModelListReading(),
            )
        }
        if (effortConfig != null && effortConfig.inlineLevels.isNotEmpty()) {
            item {
                PerModelEffortPreference(
                    backend = backend,
                    harness = harness,
                    levels = effortConfig.inlineLevels,
                    value = effortConfig.inlineValue.ifEmpty { null },
                    clearable = effortConfig.inlineClearable,
                )
            }
        }
        if (desc.caps.effort == HarnessCaps.EFFORT_FIXED) {
            item {
                DefaultEffortEntry(
                    backend,
                    harness,
                    onOpen = { onOpen(HostPage.DefaultEffort) },
                )
            }
        }
        permissionDefaultItems(backend, harness, desc)
        contextDefaultItems(backend, harness, desc)
    }
}

private fun PreferenceGroupScope.contextDefaultItems(
    backend: String,
    harness: String,
    desc: HarnessDesc,
) {
    if (desc.caps.contextWindow) {
        item { CompactWindowPreference(backend, harness) }
    }
    if (desc.caps.autoCompactLimit) {
        item { AutoCompactLimitPreference(backend, harness) }
        if (desc.autoCompactLimitScopes.isNotEmpty()) {
            item { AutoCompactLimitScopePreference(backend, harness) }
        }
    }
}

private fun PreferenceGroupScope.permissionDefaultItems(
    backend: String,
    harness: String,
    desc: HarnessDesc,
) {
    if (desc.hasOrthogonalPermissions) {
        item { DefaultApprovalPolicyPreference(backend, harness) }
        item { DefaultSandboxModePreference(backend, harness) }
    } else {
        item { DefaultPermissionModePreference(backend, harness) }
    }
    if (desc.caps.toolPermission) {
        item { DefaultToolPermissionPreference(backend, harness) }
    }
}

@Composable
private fun hostRuntimeGroup(
    backend: String,
    harness: String,
    ready: Boolean,
    problem: HostState?,
    unusableReason: String?,
    onOpen: (HostPage) -> Unit,
) {
    val caps = Harnesses.desc(harness).caps
    PreferenceGroup(title = Harnesses.shortTitle(harness)) {
        item { AccountsEntry(backend, harness) { onOpen(HostPage.Accounts) } }
        if (caps.autoCompact) {
            item { AutoCompactSwitch(backend, harness) }
            item { CompactTimingPreference(backend, harness) }
        }
        if (backend != Backends.LOCAL) {
            item { CliUpdateRow(backend, harness, ready, unusableReason) }
        }
        if (caps.autoTitle) item { AutoTitleSwitch(backend, harness) }
        item { IdleEndPreference(backend, ready, problem?.text) }
        item { ScheduleEntry(backend) { onOpen(HostPage.Schedules) } }
        item { NotifyTriggerEntry(backend) { onOpen(HostPage.NotifyTriggers) } }
    }
}

/** 工具描述里的额外配置页对应到的页面和标题；认不出的页忽略。 */
private fun extraConfigPages(pages: List<String>): List<Pair<String, HostPage>> =
    pages.mapNotNull { page ->
        when (page) {
            HarnessCaps.PAGE_AGY_SETTINGS -> Strings.setupAgySettingsTitle() to HostPage.AgySettings
            HarnessCaps.PAGE_AGY_PLUGINS -> Strings.setupAgyPluginsTitle() to HostPage.AgyPlugins
            HarnessCaps.PAGE_AGY_HOOKS -> Strings.setupAgyHooksTitle() to HostPage.AgyHooks
            HarnessCaps.PAGE_AGY_SIDECARS -> "Sidecars" to HostPage.AgySidecars
            else -> null
        }
    }

@Composable
private fun hostConfigGroup(harness: String, ready: Boolean, onOpen: (HostPage) -> Unit) {
    val desc = Harnesses.desc(harness)
    PreferenceGroup(
        title = Strings.settingsHostClaudeConfig(desc.title),
        footer = Strings.settingsHostConfigFooter(desc.cli, desc.configDir, desc.command),
    ) {
        fun entry(title: String, page: HostPage) = item {
            ArrowPreference(title = title, enabled = ready, onClick = { onOpen(page) })
        }
        entry(
            if (desc.caps.ruleFiles) Strings.settingsHostRules() else Strings.settingsHostMemory(),
            HostPage.Memory,
        )
        entry("Skills", HostPage.Skills)
        entry(Strings.settingsHostMcpServers(), HostPage.Mcp)
        entry(Strings.settingsHostSubagents(), HostPage.Agents)
        if (desc.caps.permissionRules) {
            entry(Strings.settingsHostToolPermissions(), HostPage.ToolPermissions)
        }
        extraConfigPages(desc.caps.pages).forEach { (title, page) -> entry(title, page) }
    }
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
