package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.harness.McpToolBudget
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.basic.BasicComponent

internal data class McpHarness(
    val harness: String,
    val cliInstalled: Boolean,
    val configured: Boolean,
    val upToDate: Boolean,
    val error: String,
) {
    val canInstall: Boolean
        get() = cliInstalled && (!configured || !upToDate)
}

internal data class McpInstallStatus(
    val command: String,
    val binaryReady: Boolean,
    val harnesses: List<McpHarness>,
    val cachedTools: Int? = null,
    val toolBudgets: List<McpToolBudget> = emptyList(),
)

// McpTarget() 指全部工具，外层的 null 表示没有待确认的卸载。
private data class McpTarget(val harness: String? = null) {
    val key
        get() = harness ?: "all"

    val harnesses
        get() = listOfNotNull(harness)
}

@Composable
internal fun McpInstallPage(
    backend: String,
    title: String,
    footer: String,
    loadFailed: String,
    onBack: () -> Unit,
    onOpenSetup: (() -> Unit)? = null,
    load: () -> McpInstallStatus,
    install: (List<String>) -> McpInstallStatus,
    uninstall: (List<String>) -> McpInstallStatus,
    uninstallPrompt: (toolName: String?) -> ConfigNotice,
    extra:
        LazyListScope.(
            McpInstallStatus,
            updateStatus: ((McpInstallStatus) -> McpInstallStatus) -> Unit,
        ) -> Unit =
        { _, _ ->
        },
) =
    key(backend) {
        val state = rememberConfigState<McpInstallStatus>()
        val updateStatus: ((McpInstallStatus) -> McpInstallStatus) -> Unit = { transform ->
            state.value = state.value?.let(transform)
        }
        var uninstalling by remember { mutableStateOf<McpTarget?>(null) }
        LaunchedEffect(backend) { state.load(loadFailed, load) }
        val current = state.value
        val working = state.working
        fun applyInstall(target: McpTarget) {
            state.change(key = target.key) { install(target.harnesses) }
        }
        MiuixPage(
            title = title,
            onBack = onBack,
            actions = {
                if (current != null) {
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
                McpUninstallDialog(
                    target = uninstalling,
                    prompt = uninstallPrompt,
                    onDismiss = { uninstalling = null },
                    onConfirm = { target ->
                        uninstalling = null
                        state.change(key = target.key) { uninstall(target.harnesses) }
                    },
                )
            },
        ) {
            item(key = "overview") {
                PreferenceGroup(title = Strings.setupPhoneMcpOverviewGroup(), footer = footer) {
                    if (current == null) {
                        loadPendingItem(state.loadError, loadFailed, state::reload, onOpenSetup)
                        return@PreferenceGroup
                    }
                    item(key = "binary") { McpBinaryRow(current.binaryReady, current.command) }
                    current.cachedTools?.let { count ->
                        item(key = "cached-tools") { CachedToolsRow(count) }
                    }
                    item(key = "actions") {
                        McpInstallButtons(
                            canInstall =
                                !current.binaryReady || current.harnesses.any { it.canInstall },
                            canUninstall = current.harnesses.any { it.configured },
                            working = working,
                            onInstallAll = { applyInstall(McpTarget()) },
                            onUninstallAll = { uninstalling = McpTarget() },
                        )
                    }
                }
            }
            if (current == null) return@MiuixPage
            item(key = "harnesses") {
                PreferenceGroup(title = Strings.setupPhoneMcpHarnessesGroup()) {
                    current.harnesses.forEach { entry ->
                        item(key = entry.harness) {
                            McpHarnessRow(
                                entry,
                                working,
                                state.isBusy(entry.harness),
                                onInstall = { applyInstall(McpTarget(entry.harness)) },
                                onUninstall = { uninstalling = McpTarget(entry.harness) },
                            )
                        }
                    }
                }
            }
            extra(current, updateStatus)
        }
    }

@Composable
private fun McpUninstallDialog(
    target: McpTarget?,
    prompt: (String?) -> ConfigNotice,
    onDismiss: () -> Unit,
    onConfirm: (McpTarget) -> Unit,
) {
    val notice =
        rememberRetained(target)?.let { shown ->
            prompt(shown.harness?.let { Harnesses.shortTitle(it) })
        }
    ConfirmDialog(
        show = target != null,
        title = notice?.title,
        summary = notice?.message,
        confirmText = Strings.setupPhoneMcpUninstall(),
        destructive = true,
        onConfirm = { target?.let(onConfirm) },
        onDismissRequest = onDismiss,
    )
}

@Composable
private fun CachedToolsRow(cachedTools: Int) {
    ValueRow(
        title = Strings.setupPhoneMcpCachedTools(),
        value =
            if (cachedTools > 0) Strings.setupPhoneMcpCachedToolsCount(cachedTools)
            else Strings.setupPhoneMcpCachedToolsNone(),
    )
}

@Composable
private fun McpBinaryRow(binaryReady: Boolean, command: String) {
    val tone = if (binaryReady) StatusTone.Success else StatusTone.Warning
    ValueRow(
        title = Strings.setupPhoneMcpBinary(),
        value = if (binaryReady) Strings.setupPhoneMcpReady() else Strings.setupPhoneMcpNotReady(),
        summary = command.ifBlank { null },
        color = statusTextColor(tone, Color.Unspecified),
    )
}

@Composable
private fun McpInstallButtons(
    canInstall: Boolean,
    canUninstall: Boolean,
    working: Boolean,
    onInstallAll: () -> Unit,
    onUninstallAll: () -> Unit,
) {
    ButtonBar(
        ButtonBarAction(
            Strings.setupPhoneMcpInstallAll(),
            enabled = !working && canInstall,
            role = ButtonRole.Primary,
            onClick = onInstallAll,
        ),
        ButtonBarAction(
            Strings.setupPhoneMcpUninstallAll(),
            enabled = !working && canUninstall,
            onClick = onUninstallAll,
        ),
        modifier = Modifier.padding(CardRowPadding),
    )
}

/** 手机操作和跨对话互通共用的工具配置行。CLI 已经移除时，仍可卸载残留配置。 */
@Composable
private fun McpHarnessRow(
    entry: McpHarness,
    working: Boolean,
    busy: Boolean,
    onInstall: () -> Unit,
    onUninstall: () -> Unit,
) =
    with(entry) {
        val missing = !configured && !cliInstalled
        BasicComponent(
            title = Harnesses.shortTitle(harness),
            summary =
                when {
                    error.isNotBlank() -> error
                    missing -> Strings.setupPhoneMcpCliMissing()
                    !configured -> Strings.setupPhoneMcpNotConfigured()
                    upToDate -> Strings.setupPhoneMcpInstalledLatest()
                    else -> Strings.setupPhoneMcpNeedsUpdate()
                },
            endActions =
                if (missing) null
                else {
                    {
                        ActionPill(
                            text =
                                when {
                                    !configured -> Strings.setupPhoneMcpInstall()
                                    canInstall -> Strings.setupPhoneMcpUpdate()
                                    else -> Strings.setupPhoneMcpUninstall()
                                },
                            onClick = if (canInstall) onInstall else onUninstall,
                            enabled = !working,
                            loading = busy,
                            primary = canInstall,
                        )
                    }
                },
        )
    }
