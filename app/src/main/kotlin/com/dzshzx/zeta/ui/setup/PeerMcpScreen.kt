package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import com.dzshzx.zeta.core.harness.PeerMcpStatus
import com.dzshzx.zeta.i18n.Strings

@Composable
internal fun PeerMcpScreen(
    backend: String,
    onBack: () -> Unit,
    onOpenSetup: (() -> Unit)? = null,
) {
    val client = rememberConfigClient(backend)
    McpInstallPage(
        backend = backend,
        title = Strings.setupPeerMcpTitle(),
        footer = Strings.setupPeerMcpOverviewFooter(),
        loadFailed = Strings.setupPeerMcpLoadFailed(),
        onBack = onBack,
        onOpenSetup = onOpenSetup,
        load = { client.peerMcpStatus().installStatus() },
        install = { client.installPeerMcp(it).installStatus() },
        uninstall = { client.uninstallPeerMcp(it).installStatus() },
        uninstallPrompt = { tool ->
            if (tool == null) {
                ConfigNotice(
                    Strings.setupPeerMcpUninstallAllTitle(),
                    Strings.setupPeerMcpUninstallAllSummary(),
                )
            } else {
                ConfigNotice(
                    Strings.setupPeerMcpUninstallOneTitle(tool),
                    Strings.setupPeerMcpUninstallOneSummary(tool),
                )
            }
        },
    )
}

private fun PeerMcpStatus.installStatus() =
    McpInstallStatus(
        command,
        binaryReady,
        harnesses.map {
            McpHarness(it.harness, it.cliInstalled, it.configured, it.upToDate, it.error)
        },
    )
