package com.dzshzx.zeta.ui.settings

import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import com.dzshzx.zeta.core.HarnessCaps
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.isSettledVisible
import com.dzshzx.zeta.ui.components.isVisibleOrTransitioning
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.rememberRetainedWhile
import com.dzshzx.zeta.ui.setup.AgyHooksScreen
import com.dzshzx.zeta.ui.setup.AgyPluginsScreen
import com.dzshzx.zeta.ui.setup.AgySettingsScreen
import com.dzshzx.zeta.ui.setup.AgySidecarsScreen
import com.dzshzx.zeta.ui.setup.HarnessAgentsScreen
import com.dzshzx.zeta.ui.setup.HarnessMcpScreen
import com.dzshzx.zeta.ui.setup.HarnessRulesScreen
import com.dzshzx.zeta.ui.setup.HarnessSkillsScreen
import com.dzshzx.zeta.ui.setup.ToolPermissionsScreen
import top.yukonga.miuix.kmp.preference.ArrowPreference

internal enum class HarnessPage {
    Accounts,
    Rules,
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
    onOpenSetup: (() -> Unit)? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val reason = unusableReason(deviceSettings, backend, ready)
    val resolvedHarness = Harnesses.resolveOrDefault(harness)
    val desc = deviceSettings.harnessDescription(backend, resolvedHarness)
    val caps = desc.caps
    val pageTransition = remember(backend, resolvedHarness) { MutableTransitionState(page != null) }
    pageTransition.targetState = page != null
    var pageScrubbing by remember(backend, resolvedHarness) { mutableStateOf(false) }
    val retainedPage =
        rememberRetainedWhile(
            value = page,
            keepWhenNull = pageTransition.isVisibleOrTransitioning,
        )
    val openSubPage: (HarnessPage) -> Unit = { target -> if (page == null) onOpen(target) }
    val closeSubPage: () -> Unit = { onOpen(null) }
    LaunchedEffect(backend, resolvedHarness, ready) {
        if (ready) deviceSettings.refreshHarnessDefaults(backend, resolvedHarness)
    }
    Box(Modifier.fillMaxSize()) {
        ProvidePageOcclusion(
            occluded = { page != null && pageTransition.isSettledVisible && !pageScrubbing },
            isolateNavigation = { page != null || pageTransition.isVisibleOrTransitioning },
        ) {
            MiuixPage(title = desc.title, onBack = onBack) {
                item(key = "account-cli") {
                    accountAndCliGroup(
                        backend,
                        resolvedHarness,
                        ready,
                        reason,
                        cliVersion,
                        openSubPage,
                    )
                }
                item(key = "defaults") { hostDefaultsGroup(backend, resolvedHarness, problem) }
                if (caps.contextWindow || caps.autoCompactLimit) {
                    item(key = "context") {
                        contextAndCompactionGroup(backend, resolvedHarness, ready, problem)
                    }
                }
                item(key = "config") {
                    hostConfigGroup(backend, resolvedHarness, ready, openSubPage)
                }
            }
        }
        SlideInPage(
            state = pageTransition,
            onBack = closeSubPage,
            onBackScrubChange = { pageScrubbing = it },
        ) {
            retainedPage?.let { shown ->
                HarnessSubPage(
                    backend = backend,
                    harness = resolvedHarness,
                    shown = shown,
                    close = closeSubPage,
                    onOpenSetup = onOpenSetup,
                )
            }
        }
    }
}

@Composable
private fun HarnessSubPage(
    backend: String,
    harness: String,
    shown: HarnessPage,
    close: () -> Unit,
    onOpenSetup: (() -> Unit)? = null,
) {
    when (shown) {
        HarnessPage.Accounts -> AccountsScreen(backend = backend, onBack = close, harness = harness)
        HarnessPage.Rules ->
            HarnessRulesScreen(
                backend = backend,
                onBack = close,
                harness = harness,
                onOpenSetup = onOpenSetup,
            )
        HarnessPage.Skills ->
            HarnessSkillsScreen(
                backend = backend,
                onBack = close,
                harness = harness,
                onOpenSetup = onOpenSetup,
            )
        HarnessPage.Mcp ->
            HarnessMcpScreen(
                backend = backend,
                onBack = close,
                harness = harness,
                onOpenSetup = onOpenSetup,
            )
        HarnessPage.Agents ->
            HarnessAgentsScreen(
                backend = backend,
                onBack = close,
                harness = harness,
                onOpenSetup = onOpenSetup,
            )
        HarnessPage.ToolPermissions ->
            ToolPermissionsScreen(
                backend = backend,
                onBack = close,
                harness = harness,
                onOpenSetup = onOpenSetup,
            )
        HarnessPage.AgySettings ->
            AgySettingsScreen(backend = backend, onBack = close, onOpenSetup = onOpenSetup)
        HarnessPage.AgyPlugins ->
            AgyPluginsScreen(
                backend = backend,
                harness = harness,
                onBack = close,
                onOpenSetup = onOpenSetup,
            )
        HarnessPage.AgyHooks ->
            AgyHooksScreen(
                backend = backend,
                harness = harness,
                onBack = close,
                onOpenSetup = onOpenSetup,
            )
        HarnessPage.AgySidecars ->
            AgySidecarsScreen(
                backend = backend,
                harness = harness,
                onBack = close,
                onOpenSetup = onOpenSetup,
            )
    }
}

@Composable
private fun hostDefaultsGroup(
    backend: String,
    harness: String,
    problem: String?,
) {
    val deviceSettings = LocalDeviceSettings.current
    val desc = deviceSettings.harnessDescription(backend, harness)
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
    val desc = deviceSettings.harnessDescription(backend, harness)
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
private fun hostConfigGroup(
    backend: String,
    harness: String,
    ready: Boolean,
    onOpen: (HarnessPage) -> Unit,
) {
    val desc = LocalDeviceSettings.current.harnessDescription(backend, harness)
    PreferenceGroup(
        title = Strings.settingsHostHarnessConfig(desc.title),
        footer = Strings.settingsHostConfigFooter(desc.cli, desc.configDir, desc.command),
    ) {
        fun entry(title: String, page: HarnessPage) = item {
            ArrowPreference(title = title, enabled = ready, onClick = { onOpen(page) })
        }
        entry(Strings.settingsHostRules(), HarnessPage.Rules)
        entry("Skills", HarnessPage.Skills)
        entry(Strings.settingsHostMcpServers(), HarnessPage.Mcp)
        entry(Strings.settingsHostSubagents(), HarnessPage.Agents)
        if (desc.caps.permissionRules) {
            entry(Strings.settingsHostToolPermissions(), HarnessPage.ToolPermissions)
        }
        extraConfigPages(desc.caps.pages).forEach { (title, page) -> entry(title, page) }
    }
}
