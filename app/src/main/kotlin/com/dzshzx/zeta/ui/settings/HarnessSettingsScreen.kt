package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import com.dzshzx.zeta.core.HarnessCaps
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.setup.AgyHooksScreen
import com.dzshzx.zeta.ui.setup.AgyPluginsScreen
import com.dzshzx.zeta.ui.setup.AgySettingsScreen
import com.dzshzx.zeta.ui.setup.AgySidecarsScreen
import com.dzshzx.zeta.ui.setup.ClaudeAgentsScreen
import com.dzshzx.zeta.ui.setup.ClaudeMcpScreen
import com.dzshzx.zeta.ui.setup.ClaudeMemoryScreen
import com.dzshzx.zeta.ui.setup.ClaudeSkillsScreen
import com.dzshzx.zeta.ui.setup.ToolPermissionsScreen
import top.yukonga.miuix.kmp.preference.ArrowPreference

internal enum class HarnessPage {
    DefaultEffort,
    Accounts,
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

@Composable
internal fun HarnessSettingsScreen(
    backend: String,
    harness: String,
    page: HarnessPage?,
    onOpen: (HarnessPage?) -> Unit,
    onBack: () -> Unit,
    ready: Boolean = LocalDeviceSettings.current.usable(backend),
    problem: HostState? =
        hostProblem(
            LocalDeviceSettings.current,
            backend,
            LocalPlatform.current.environment.setup,
            LocalSettings.current.env?.user,
        ),
    cliVersion: CliVersionRead = rememberCliVersion(backend, harness, ready),
) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val platform = LocalPlatform.current
    val reason =
        unusableReason(
            deviceSettings,
            backend,
            ready,
            platform.environment.setup,
            settings.env?.user,
        )
    val caps = Harnesses.desc(harness).caps
    LaunchedEffect(backend, harness, ready) {
        if (ready) deviceSettings.refreshClaudeDefaults(backend, harness)
    }
    Box(Modifier.fillMaxSize()) {
        MiuixPage(title = Harnesses.title(harness), onBack = onBack) {
            item(key = "account-cli") {
                accountAndCliGroup(backend, harness, ready, reason, cliVersion, onOpen)
            }
            item(key = "defaults") { hostDefaultsGroup(backend, harness, problem, onOpen) }
            if (caps.contextWindow || caps.autoCompactLimit || caps.autoCompact) {
                item(key = "context") {
                    contextAndCompactionGroup(backend, harness, ready, problem)
                }
            }
            item(key = "config") { hostConfigGroup(harness, ready, onOpen) }
        }
        SlideInPage(page, onBack = { onOpen(null) }) { shown ->
            HarnessSubPage(backend, harness, problem, shown, close = { onOpen(null) })
        }
    }
}

@Composable
private fun HarnessSubPage(
    backend: String,
    harness: String,
    problem: HostState?,
    shown: HarnessPage,
    close: () -> Unit,
) {
    when (shown) {
        HarnessPage.DefaultEffort ->
            DefaultEffortScreen(
                backend = backend,
                harness = harness,
                onBack = close,
                problem = problem,
            )
        HarnessPage.Accounts -> AccountsScreen(backend = backend, onBack = close, harness = harness)
        HarnessPage.Memory ->
            ClaudeMemoryScreen(backend = backend, onBack = close, harness = harness)
        HarnessPage.Skills ->
            ClaudeSkillsScreen(backend = backend, onBack = close, harness = harness)
        HarnessPage.Mcp -> ClaudeMcpScreen(backend = backend, onBack = close, harness = harness)
        HarnessPage.Agents ->
            ClaudeAgentsScreen(backend = backend, onBack = close, harness = harness)
        HarnessPage.ToolPermissions ->
            ToolPermissionsScreen(backend = backend, onBack = close, harness = harness)
        HarnessPage.AgySettings -> AgySettingsScreen(backend = backend, onBack = close)
        HarnessPage.AgyPlugins ->
            AgyPluginsScreen(backend = backend, harness = harness, onBack = close)
        HarnessPage.AgyHooks -> AgyHooksScreen(backend = backend, harness = harness, onBack = close)
        HarnessPage.AgySidecars ->
            AgySidecarsScreen(backend = backend, harness = harness, onBack = close)
    }
}

@Composable
private fun hostDefaultsGroup(
    backend: String,
    harness: String,
    problem: HostState?,
    onOpen: (HarnessPage) -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val desc = Harnesses.desc(harness)
    val hasSpeed = deviceSettings.modelChoices(backend, harness).speeds.isNotEmpty()
    val effortConfig =
        if (desc.caps.effortPerModel) deviceSettings.effortConfig(backend, harness) else null
    PreferenceGroup(
        title = Strings.settingsHostDefaults(),
        footer =
            Strings.settingsDefaultsFooter(
                desc.title,
                if (desc.caps.effortPerModel && hasSpeed) "per_model_speed" else desc.caps.effort,
                if (desc.permissionFields.isNotEmpty()) "yes" else "no",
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
                    onOpen = { onOpen(HarnessPage.DefaultEffort) },
                )
            }
        }
        if (hasSpeed) {
            item { DefaultSpeedPreference(backend, harness) }
        }
        permissionDefaultItems(backend, harness, desc)
    }
}

private fun PreferenceGroupScope.permissionDefaultItems(
    backend: String,
    harness: String,
    desc: HarnessDesc,
) {
    if (desc.permissionFields.isEmpty()) {
        item { DefaultPermissionModePreference(backend, harness) }
    }
    desc.permissionFields.forEach { field ->
        item { PermissionFieldPreference(backend, harness, field) }
    }
    if (desc.caps.toolPermission) {
        item { DefaultToolPermissionPreference(backend, harness) }
    }
}

@Composable
private fun accountAndCliGroup(
    backend: String,
    harness: String,
    ready: Boolean,
    unusableReason: String?,
    cliVersion: CliVersionRead,
    onOpen: (HarnessPage) -> Unit,
) {
    PreferenceGroup(title = Strings.settingsHostAccountAndCli()) {
        item { AccountsEntry(backend, harness) { onOpen(HarnessPage.Accounts) } }
        item { CliUpdateRow(backend, harness, ready, cliVersion, unusableReason) }
    }
}

@Composable
private fun contextAndCompactionGroup(
    backend: String,
    harness: String,
    ready: Boolean,
    problem: HostState?,
) {
    val deviceSettings = LocalDeviceSettings.current
    val desc = Harnesses.desc(harness)
    val caps = desc.caps
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    val pendingSummary =
        problem?.text
            ?: deviceSettings.claudeDefaultsError(backend, harness)
            ?: if (defaults == null) Strings.settingsDefaultsReading(desc.title) else null
    val defaultsEnabled = ready && defaults != null
    PreferenceGroup(
        title = Strings.settingsHostContextAndCompaction(),
        footer = if (caps.contextWindow) Strings.settingsContextFooter() else null,
    ) {
        if (caps.contextWindow) {
            item {
                CompactWindowPreference(
                    backend = backend,
                    harness = harness,
                    enabled = defaultsEnabled,
                    pendingSummary = pendingSummary,
                )
            }
        }
        if (caps.autoCompact) {
            item { AutoCompactSwitch(backend, harness, enabled = ready) }
            item { CompactTimingPreference(backend, harness, enabled = ready) }
        }
        if (caps.autoCompactLimit) {
            item {
                AutoCompactLimitPreference(
                    backend = backend,
                    harness = harness,
                    enabled = defaultsEnabled,
                    pendingSummary = pendingSummary,
                )
            }
            if (desc.autoCompactLimitScopes.isNotEmpty()) {
                item {
                    AutoCompactLimitScopePreference(
                        backend = backend,
                        harness = harness,
                        enabled = defaultsEnabled,
                        pendingSummary = pendingSummary,
                    )
                }
            }
        }
    }
}

private fun extraConfigPages(pages: List<String>): List<Pair<String, HarnessPage>> =
    pages.mapNotNull { page ->
        when (page) {
            HarnessCaps.PAGE_AGY_SETTINGS ->
                Strings.setupAgySettingsTitle() to HarnessPage.AgySettings
            HarnessCaps.PAGE_AGY_PLUGINS -> Strings.setupAgyPluginsTitle() to HarnessPage.AgyPlugins
            HarnessCaps.PAGE_AGY_HOOKS -> Strings.setupAgyHooksTitle() to HarnessPage.AgyHooks
            HarnessCaps.PAGE_AGY_SIDECARS ->
                Strings.setupAgySidecarsTitle() to HarnessPage.AgySidecars
            else -> null
        }
    }

@Composable
private fun hostConfigGroup(harness: String, ready: Boolean, onOpen: (HarnessPage) -> Unit) {
    val desc = Harnesses.desc(harness)
    PreferenceGroup(
        title = Strings.settingsHostClaudeConfig(desc.title),
        footer = Strings.settingsHostConfigFooter(desc.cli, desc.configDir, desc.command),
    ) {
        fun entry(title: String, page: HarnessPage) = item {
            ArrowPreference(title = title, enabled = ready, onClick = { onOpen(page) })
        }
        entry(
            if (desc.caps.ruleFiles) Strings.settingsHostRules() else Strings.settingsHostMemory(),
            HarnessPage.Memory,
        )
        entry("Skills", HarnessPage.Skills)
        entry(Strings.settingsHostMcpServers(), HarnessPage.Mcp)
        entry(Strings.settingsHostSubagents(), HarnessPage.Agents)
        if (desc.caps.permissionRules) {
            entry(Strings.settingsHostToolPermissions(), HarnessPage.ToolPermissions)
        }
        extraConfigPages(desc.caps.pages).forEach { (title, page) -> entry(title, page) }
    }
}
