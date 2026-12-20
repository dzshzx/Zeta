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
import com.dzshzx.zeta.ui.setup.ClaudeSkillsScreen
import com.dzshzx.zeta.ui.setup.HarnessRulesScreen
import com.dzshzx.zeta.ui.setup.ToolPermissionsScreen
import top.yukonga.miuix.kmp.preference.ArrowPreference

internal enum class HarnessPage {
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
    problem: String? = hostProblem(LocalDeviceSettings.current, backend),
    cliVersion: CliVersionRead = rememberCliVersion(backend, harness, ready),
) {
    val deviceSettings = LocalDeviceSettings.current
    val reason = unusableReason(deviceSettings, backend, ready)
    val resolvedHarness = Harnesses.resolveOrDefault(harness)
    val caps = Harnesses.desc(resolvedHarness).caps
    LaunchedEffect(backend, resolvedHarness, ready) {
        if (ready) deviceSettings.refreshHarnessDefaults(backend, resolvedHarness)
    }
    Box(Modifier.fillMaxSize()) {
        MiuixPage(title = Harnesses.title(resolvedHarness), onBack = onBack) {
            item(key = "account-cli") {
                accountAndCliGroup(backend, resolvedHarness, ready, reason, cliVersion, onOpen)
            }
            item(key = "defaults") { hostDefaultsGroup(backend, resolvedHarness, problem) }
            if (caps.contextWindow || caps.autoCompactLimit) {
                item(key = "context") {
                    contextAndCompactionGroup(backend, resolvedHarness, ready, problem)
                }
            }
            item(key = "config") { hostConfigGroup(resolvedHarness, ready, onOpen) }
        }
        SlideInPage(page, onBack = { onOpen(null) }) { shown ->
            HarnessSubPage(backend, resolvedHarness, shown, close = { onOpen(null) })
        }
    }
}

@Composable
private fun HarnessSubPage(
    backend: String,
    harness: String,
    shown: HarnessPage,
    close: () -> Unit,
) {
    when (shown) {
        HarnessPage.Accounts -> AccountsScreen(backend = backend, onBack = close, harness = harness)
        HarnessPage.Memory ->
            HarnessRulesScreen(backend = backend, onBack = close, harness = harness)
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
    problem: String?,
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
        if (deviceSettings.harnessDefaults(backend, harness) == null) {
            item { DefaultsGroupPending(backend, harness, problem) }
            return@PreferenceGroup
        }
        item {
            DefaultModelPreference(
                backend = backend,
                harness = harness,
                pendingSummary = problem ?: Strings.settingsModelListReading(),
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
    problem: String?,
) {
    val deviceSettings = LocalDeviceSettings.current
    val desc = Harnesses.desc(harness)
    val caps = desc.caps
    val defaults = deviceSettings.harnessDefaults(backend, harness)
    val pendingSummary =
        problem
            ?: deviceSettings.harnessDefaultsError(backend, harness)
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
            HarnessCaps.PAGE_PLUGINS -> Strings.setupAgyPluginsTitle() to HarnessPage.AgyPlugins
            HarnessCaps.PAGE_HOOKS -> Strings.setupAgyHooksTitle() to HarnessPage.AgyHooks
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
