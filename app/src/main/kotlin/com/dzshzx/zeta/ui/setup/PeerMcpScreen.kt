package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.PeerMcpHarnessStatus
import com.dzshzx.zeta.core.claude.PeerMcpStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.basic.BasicComponent

private sealed interface PeerUninstallTarget {
    data object All : PeerUninstallTarget

    data class One(val harness: String) : PeerUninstallTarget
}

/** 主机级「跨对话互通（zeta-peers）」管理页：查看这台设备上 `zeta-peers` 可执行入口与三家工具的用户级 MCP 安装状态， 支持一键安装/更新与按工具单独启停。 */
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
        item(key = "binary") {
            val tone = if (status.binaryReady) StatusTone.Success else StatusTone.Warning
            ValueRow(
                title = Strings.setupPhoneMcpBinary(),
                value =
                    if (status.binaryReady) Strings.setupPhoneMcpReady()
                    else Strings.setupPhoneMcpNotReady(),
                summary = status.command.ifBlank { null },
                color = statusTextColor(tone, Color.Unspecified),
            )
        }
        item(key = "actions") {
            ButtonBar(
                ButtonBarAction(
                    Strings.setupPhoneMcpInstallAll(),
                    enabled = !working && canInstallAnyPeer(status),
                    role = ButtonRole.Primary,
                    onClick = onInstallAll,
                ),
                ButtonBarAction(
                    Strings.setupPhoneMcpUninstallAll(),
                    enabled = !working && status.harnesses.any { it.configured },
                    onClick = onUninstallAll,
                ),
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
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
                BasicComponent(
                    title = Harnesses.shortTitle(item.harness),
                    summary = peerHarnessSummary(item),
                    endActions = {
                        PeerHarnessEndAction(
                            item = item,
                            working = working,
                            busy = isBusy(item.harness),
                            onInstall = { onInstall(item.harness) },
                            onUninstall = { onUninstall(item.harness) },
                        )
                    },
                )
            }
        }
    }
}

@Composable
private fun RowScope.PeerHarnessEndAction(
    item: PeerMcpHarnessStatus,
    working: Boolean,
    busy: Boolean,
    onInstall: () -> Unit,
    onUninstall: () -> Unit,
) {
    when {
        !item.configured && !item.cliInstalled -> PreferenceValue(Strings.commonNotInstalled())
        !item.configured ->
            ActionPill(
                text = Strings.setupPhoneMcpInstall(),
                onClick = onInstall,
                enabled = !working,
                loading = busy,
                primary = true,
            )
        !item.upToDate && item.cliInstalled ->
            ActionPill(
                text = Strings.setupPhoneMcpUpdate(),
                onClick = onInstall,
                enabled = !working,
                loading = busy,
                primary = true,
            )
        else ->
            ActionPill(
                text = Strings.setupPhoneMcpUninstall(),
                onClick = onUninstall,
                enabled = !working,
                loading = busy,
            )
    }
}

private fun peerHarnessSummary(item: PeerMcpHarnessStatus): String =
    when {
        item.error.isNotBlank() -> item.error
        !item.cliInstalled && !item.configured -> Strings.setupPhoneMcpCliMissing()
        !item.configured -> Strings.setupPhoneMcpNotConfigured()
        item.upToDate -> Strings.setupPhoneMcpInstalledLatest()
        else -> Strings.setupPhoneMcpNeedsUpdate()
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
