package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.QuotaWindow
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.SlideInSubPageHost
import com.dzshzx.zeta.ui.chat.KeepWatchedQuotasCurrent
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.SwitchPreference
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.setup.PeerMcpScreen
import com.dzshzx.zeta.ui.setup.PhoneMcpScreen
import com.dzshzx.zeta.ui.setup.RemoteHostScreen
import top.yukonga.miuix.kmp.preference.ArrowPreference

private enum class HostPage {
    ThinkingTranslate,
    PhoneMcp,
    FastGui,
    PeerMcp,
    Schedules,
    NotifyTriggers,
}

private sealed interface HostOverlay {
    data class Harness(val harness: String) : HostOverlay

    data class Page(val page: HostPage) : HostOverlay
}

private val HostOverlaySaver: Saver<HostOverlay?, String> =
    Saver(
        save = { overlay ->
            when (overlay) {
                null -> ""
                is HostOverlay.Harness -> "h:${overlay.harness}"
                is HostOverlay.Page -> "p:${overlay.page.name}"
            }
        },
        restore = { saved ->
            when {
                saved.startsWith("h:") ->
                    saved
                        .removePrefix("h:")
                        .takeIf { it.isNotEmpty() }
                        ?.let { HostOverlay.Harness(Harnesses.resolveOrDefault(it)) }
                saved.startsWith("p:") ->
                    runCatching { HostPage.valueOf(saved.removePrefix("p:")) }
                        .getOrNull()
                        ?.let(HostOverlay::Page)
                else -> null
            }
        },
    )

@Composable
internal fun HostSettingsScreen(
    backend: String,
    onBack: () -> Unit,
    onShowChat: () -> Unit,
    initialHarness: String? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    var overlay by
        rememberSaveable(backend, stateSaver = HostOverlaySaver) {
            mutableStateOf<HostOverlay?>(
                initialHarness?.let { HostOverlay.Harness(Harnesses.resolveOrDefault(it)) },
            )
        }
    val openOverlay: (HostOverlay) -> Unit = { target ->
        if (overlay == null) {
            overlay = target
        }
    }
    val ready = deviceSettings.usable(backend)
    val problem = hostProblem(deviceSettings, backend)
    LaunchedEffect(backend, bridge) { bridge?.config?.refreshLocalHarness(backend) }
    // KeepWatchedQuotasCurrent 必须留在 SlideInSubPageHost（ProvidePageOcclusion）外侧，确保打开
    // HarnessSettingsScreen 后其 AccountsEntry 仍持续收到 60s 配额轮询。
    if (ready) KeepWatchedQuotasCurrent()
    val versions = Harnesses.DISPLAY.associateWith { rememberCliVersion(backend, it, ready) }
    val items: LazyListScope.() -> Unit = {
        hostCliItems(
            backend = backend,
            ready = ready,
            problem = problem,
            versions = versions,
            onOpenHarness = { openOverlay(HostOverlay.Harness(Harnesses.resolveOrDefault(it))) },
            onOpen = { openOverlay(HostOverlay.Page(it)) },
        )
    }
    SlideInSubPageHost(
        page = { overlay },
        onClose = { entry -> if (overlay == entry) overlay = null },
        stackKey = backend,
        base = { RemoteHostScreen(backend, onBack, items) },
        overlay = { entry, closeEntry ->
            when (entry) {
                is HostOverlay.Harness -> {
                    var harnessPage by
                        rememberSaveable(backend, entry.harness) {
                            mutableStateOf<HarnessPage?>(null)
                        }
                    val closeHarness = {
                        if (overlay == entry) {
                            harnessPage = null
                            closeEntry()
                        }
                    }
                    HarnessSettingsScreen(
                        backend = backend,
                        harness = entry.harness,
                        page = harnessPage,
                        onOpen = { next ->
                            if (overlay == entry && (next == null || harnessPage == null)) {
                                harnessPage = next
                            }
                        },
                        onBack = closeHarness,
                        ready = ready,
                        problem = problem,
                        cliVersion = versions.getValue(Harnesses.resolveOrDefault(entry.harness)),
                        onOpenSetup = if (ready) null else closeHarness,
                    )
                }
                is HostOverlay.Page ->
                    HostSubPage(
                        backend = backend,
                        shown = entry.page,
                        close = closeEntry,
                        onShowChat = onShowChat,
                        onOpenSetup = if (ready) null else closeEntry,
                    )
            }
        },
    )
}

@Composable
private fun HostSubPage(
    backend: String,
    shown: HostPage,
    close: () -> Unit,
    onShowChat: () -> Unit,
    onOpenSetup: (() -> Unit)? = null,
) {
    val defaultHarness = LocalDeviceSettings.current.defaultHarness(backend)
    when (shown) {
        HostPage.ThinkingTranslate -> ThinkingTranslateScreen(backend = backend, onBack = close)
        HostPage.PhoneMcp ->
            PhoneMcpScreen(backend = backend, onBack = close, onOpenSetup = onOpenSetup)
        HostPage.FastGui -> FastGUIScreen(backend = backend, onBack = close)
        HostPage.PeerMcp ->
            PeerMcpScreen(backend = backend, onBack = close, onOpenSetup = onOpenSetup)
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
        summary = problemText,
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
    problem: String?,
    versions: Map<String, CliVersionRead>,
    onOpenHarness: (String) -> Unit,
    onOpen: (HostPage) -> Unit,
) {
    item(key = "harnesses") {
        PreferenceGroup(
            title = Strings.settingsHostHarnesses(),
            footer = Strings.settingsHostDefaultHarnessSummary(),
        ) {
            item { DefaultHarnessPreference(backend, ready, problem) }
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
            item { NextSuggestionSwitch(backend, enabled = ready) }
            item {
                ThinkingTranslateEntry(
                    backend = backend,
                    ready = ready,
                    problem = problem,
                    onOpen = { onOpen(HostPage.ThinkingTranslate) },
                )
            }
            item {
                ArrowPreference(
                    title = Strings.setupPhoneMcpTitle(),
                    summary = Strings.setupPhoneMcpEntrySummary(),
                    enabled = ready,
                    onClick = { onOpen(HostPage.PhoneMcp) },
                )
            }
            item {
                FastGuiEntry(
                    backend = backend,
                    ready = ready,
                    problem = problem,
                    onOpen = { onOpen(HostPage.FastGui) },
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
            item { IdleEndPreference(backend, ready, problem) }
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
    problem: String?,
    onClick: () -> Unit,
) {
    val headline = entryQuotaHeadline(backend, harness)
    ArrowPreference(
        title = Harnesses.title(harness),
        summary = harnessSummary(problem, version.label, headline),
        startAction = { SettingsIcon(ZetaIcons.harness(harness)) },
        onClick = onClick,
    )
}

private fun harnessSummary(problem: String?, version: String, headline: QuotaWindow?): String =
    when {
        problem != null -> problem
        headline != null && headline.used == null -> "$version · ${headline.percent}"
        headline != null -> Strings.settingsHostHarnessQuota(version, headline.percent)
        else -> version
    }

@Composable
private fun AutoTitleSwitch(
    backend: String,
    harness: String = Harnesses.DEFAULT,
    enabled: Boolean = true,
) {
    val deviceSettings = LocalDeviceSettings.current
    val local = deviceSettings.harnessLocal(backend)
    SwitchPreference(
        title = Strings.settingsCompactAutoTitle(),
        checked = local.autoTitle,
        enabled = enabled,
        onCheckedChange = { on ->
            deviceSettings.setLocalHarness(backend, autoTitle = on, harness = harness)
        },
    )
}

@Composable
private fun NextSuggestionSwitch(
    backend: String,
    harness: String = Harnesses.DEFAULT,
    enabled: Boolean = true,
) {
    val deviceSettings = LocalDeviceSettings.current
    val local = deviceSettings.harnessLocal(backend)
    SwitchPreference(
        title = Strings.settingsNextSuggestion(),
        summary = Strings.settingsNextSuggestionSummary(),
        checked = local.nextSuggestion,
        enabled = enabled,
        onCheckedChange = { on ->
            deviceSettings.setLocalHarness(backend, nextSuggestion = on, harness = harness)
        },
    )
}
