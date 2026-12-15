package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.PeerMcpHarnessStatus
import com.dzshzx.zeta.core.claude.PeerMcpStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.rememberRetained

private sealed interface PeerUninstallTarget {
    data object All : PeerUninstallTarget

    data class One(val harness: String) : PeerUninstallTarget
}

@Composable
internal fun PeerMcpScreen(backend: String, onBack: () -> Unit) {
    val client = rememberConfigClient(backend)
    val state = rememberConfigState<PeerMcpStatus>()
    var uninstalling by remember { mutableStateOf<PeerUninstallTarget?>(null) }

    LaunchedEffect(backend) {
        state.load(Strings.setupPeerMcpLoadFailed()) { client.peerMcpStatus() }
    }

    val current = state.value
    val working = state.working
    val install: (List<String>, String?) -> Unit = { harnesses, key ->
        state.change(key = key) { client.installPeerMcp(harnesses) }
    }
    val uninstall: (PeerUninstallTarget) -> Unit = { target ->
        val (harnesses, key) =
            when (target) {
                PeerUninstallTarget.All -> emptyList<String>() to "all"
                is PeerUninstallTarget.One -> listOf(target.harness) to target.harness
            }
        state.change(key = key) { client.uninstallPeerMcp(harnesses) }
    }

    MiuixPage(
        title = Strings.setupPeerMcpTitle(),
        onBack = onBack,
        actions = {
            if (current != null || state.loadError == null) {
                IconActionButton(
                    MiuixSymbolIcons.Refresh,
                    Strings.chatMcpRefresh(),
                    enabled = !working,
                    onClick = state::reload,
                )
            }
        },
        dialogs = {
            ConfigNoticeDialog(state.notice) { state.notice = null }
            UninstallPeerMcpDialog(
                target = uninstalling,
                onDismiss = { uninstalling = null },
                onConfirm = { target ->
                    uninstalling = null
                    uninstall(target)
                },
            )
        },
    ) {
        item(key = "overview") {
            PeerMcpOverviewGroup(
                status = current,
                loadError = state.loadError,
                working = working,
                onRetry = state::reload,
                onInstallAll = { install(emptyList(), "all") },
                onUninstallAll = { uninstalling = PeerUninstallTarget.All },
            )
        }
        if (current == null) return@MiuixPage
        item(key = "harnesses") {
            PeerMcpHarnessesGroup(
                harnesses = current.harnesses,
                working = working,
                isBusy = state::isBusy,
                onInstall = { harness -> install(listOf(harness), harness) },
                onUninstall = { harness -> uninstalling = PeerUninstallTarget.One(harness) },
            )
        }
    }
}

@Composable
private fun PeerMcpOverviewGroup(
    status: PeerMcpStatus?,
    loadError: String?,
    working: Boolean,
    onRetry: () -> Unit,
    onInstallAll: () -> Unit,
    onUninstallAll: () -> Unit,
) {
    PreferenceGroup(
        title = Strings.setupPhoneMcpOverviewGroup(),
        footer = Strings.setupPeerMcpOverviewFooter(),
    ) {
        if (status == null) {
            loadPendingItem(loadError, Strings.setupPeerMcpLoadFailed(), onRetry)
            return@PreferenceGroup
        }
        item(key = "binary") { McpBinaryRow(status.binaryReady, status.command) }
        item(key = "actions") {
            McpInstallButtons(
                canInstall = canInstallAnyPeer(status),
                canUninstall = status.harnesses.any { it.configured },
                working = working,
                onInstallAll = onInstallAll,
                onUninstallAll = onUninstallAll,
            )
        }
    }
}

private fun canInstallAnyPeer(status: PeerMcpStatus): Boolean =
    !status.binaryReady ||
        status.harnesses.any { it.cliInstalled && (!it.configured || !it.upToDate) }

@Composable
private fun PeerMcpHarnessesGroup(
    harnesses: List<PeerMcpHarnessStatus>,
    working: Boolean,
    isBusy: (String) -> Boolean,
    onInstall: (String) -> Unit,
    onUninstall: (String) -> Unit,
) {
    PreferenceGroup(title = Strings.setupPhoneMcpHarnessesGroup()) {
        harnesses.forEach { item ->
            item(key = item.harness) {
                McpHarnessRow(
                    harness = item.harness,
                    cliInstalled = item.cliInstalled,
                    configured = item.configured,
                    upToDate = item.upToDate,
                    error = item.error,
                    working = working,
                    busy = isBusy(item.harness),
                    onInstall = { onInstall(item.harness) },
                    onUninstall = { onUninstall(item.harness) },
                )
            }
        }
    }
}

@Composable
private fun UninstallPeerMcpDialog(
    target: PeerUninstallTarget?,
    onDismiss: () -> Unit,
    onConfirm: (PeerUninstallTarget) -> Unit,
) {
    val shown = rememberRetained(target)
    val title =
        when (shown) {
            PeerUninstallTarget.All -> Strings.setupPeerMcpUninstallAllTitle()
            is PeerUninstallTarget.One ->
                Strings.setupPeerMcpUninstallOneTitle(Harnesses.shortTitle(shown.harness))
            null -> null
        }
    val summary =
        when (shown) {
            PeerUninstallTarget.All -> Strings.setupPeerMcpUninstallAllSummary()
            is PeerUninstallTarget.One ->
                Strings.setupPeerMcpUninstallOneSummary(Harnesses.shortTitle(shown.harness))
            null -> null
        }
    ConfirmDialog(
        show = target != null,
        title = title,
        summary = summary,
        confirmText = Strings.setupPhoneMcpUninstall(),
        destructive = true,
        onConfirm = { target?.let(onConfirm) },
        onDismissRequest = onDismiss,
    )
}
