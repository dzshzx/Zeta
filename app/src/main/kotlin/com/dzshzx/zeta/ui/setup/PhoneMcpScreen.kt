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
import com.dzshzx.zeta.core.claude.PhoneMcpHarnessStatus
import com.dzshzx.zeta.core.claude.PhoneMcpStatus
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
import com.dzshzx.zeta.ui.components.miuix.NoticeRow
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.basic.BasicComponent

private sealed interface UninstallTarget {
    data object All : UninstallTarget

    data class One(val harness: String) : UninstallTarget
}

/**
 * 主机级「手机工具（zeta-phone-use）」管理页：查看这台设备上 `zeta-phone-use` 的可执行入口、本地工具缓存及 Claude Code / Antigravity /
 * Codex 三家工具的用户级 MCP 安装状态，支持一键安装/更新、按工具单独操作与卸载， 并在检测到旧版 `mcp__phone` 权限规则时引导前往对应工具的「工具权限」页迁移。
 */
@Composable
internal fun PhoneMcpScreen(
    backend: String,
    onBack: () -> Unit,
    onOpenToolPermissions: (String) -> Unit,
) {
    val client = rememberConfigClient(backend)
    val state = rememberConfigState<PhoneMcpStatus>()
    var uninstalling by remember { mutableStateOf<UninstallTarget?>(null) }

    LaunchedEffect(backend) {
        state.load(Strings.setupPhoneMcpLoadFailed()) { client.phoneMcpStatus() }
    }

    val current = state.value
    val working = state.working
    val install: (List<String>, String?) -> Unit = { harnesses, key ->
        state.change(key = key) { client.installPhoneMcp(harnesses) }
    }
    val uninstall: (UninstallTarget) -> Unit = { target ->
        val (harnesses, key) =
            when (target) {
                UninstallTarget.All -> emptyList<String>() to "all"
                is UninstallTarget.One -> listOf(target.harness) to target.harness
            }
        state.change(key = key) { client.uninstallPhoneMcp(harnesses) }
    }

    MiuixPage(
        title = Strings.setupPhoneMcpTitle(),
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
            UninstallPhoneMcpDialog(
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
            PhoneMcpOverviewGroup(
                status = current,
                loadError = state.loadError,
                working = working,
                onRetry = state::reload,
                onInstallAll = { install(emptyList(), "all") },
                onUninstallAll = { uninstalling = UninstallTarget.All },
            )
        }
        if (current == null) return@MiuixPage
        item(key = "harnesses") {
            PhoneMcpHarnessesGroup(
                harnesses = current.harnesses,
                working = working,
                isBusy = state::isBusy,
                onInstall = { harness -> install(listOf(harness), harness) },
                onUninstall = { harness -> uninstalling = UninstallTarget.One(harness) },
            )
        }
        val legacy = current.harnesses.filter { it.legacyRulesCount > 0 }
        if (legacy.isNotEmpty()) {
            item(key = "legacy") {
                PhoneMcpLegacyGroup(legacy = legacy, onOpenToolPermissions = onOpenToolPermissions)
            }
        }
    }
}

@Composable
private fun PhoneMcpOverviewGroup(
    status: PhoneMcpStatus?,
    loadError: String?,
    working: Boolean,
    onRetry: () -> Unit,
    onInstallAll: () -> Unit,
    onUninstallAll: () -> Unit,
) {
    PreferenceGroup(
        title = Strings.setupPhoneMcpOverviewGroup(),
        footer = Strings.setupPhoneMcpOverviewFooter(),
    ) {
        if (status == null) {
            loadPendingItem(loadError, Strings.setupPhoneMcpLoadFailed(), onRetry)
            return@PreferenceGroup
        }
        item(key = "binary") { BinaryEntryRow(status) }
        item(key = "cached-tools") { CachedToolsRow(status.cachedTools) }
        item(key = "actions") {
            OverviewActionButtons(
                canInstall = canInstallAny(status),
                canUninstall = status.harnesses.any { it.configured },
                working = working,
                onInstallAll = onInstallAll,
                onUninstallAll = onUninstallAll,
            )
        }
    }
}

private fun canInstallAny(status: PhoneMcpStatus): Boolean =
    !status.binaryReady ||
        status.harnesses.any { it.cliInstalled && (!it.configured || !it.upToDate) }

@Composable
private fun BinaryEntryRow(status: PhoneMcpStatus) {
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
private fun OverviewActionButtons(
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
        modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
    )
}

@Composable
private fun PhoneMcpHarnessesGroup(
    harnesses: List<PhoneMcpHarnessStatus>,
    working: Boolean,
    isBusy: (String) -> Boolean,
    onInstall: (String) -> Unit,
    onUninstall: (String) -> Unit,
) {
    PreferenceGroup(title = Strings.setupPhoneMcpHarnessesGroup()) {
        harnesses.forEach { item ->
            item(key = item.harness) {
                PhoneMcpHarnessRow(
                    item = item,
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
private fun PhoneMcpHarnessRow(
    item: PhoneMcpHarnessStatus,
    working: Boolean,
    busy: Boolean,
    onInstall: () -> Unit,
    onUninstall: () -> Unit,
) {
    BasicComponent(
        title = Harnesses.shortTitle(item.harness),
        summary = harnessSummary(item),
        endActions = {
            HarnessEndAction(
                item = item,
                working = working,
                busy = busy,
                onInstall = onInstall,
                onUninstall = onUninstall,
            )
        },
    )
}

@Composable
private fun RowScope.HarnessEndAction(
    item: PhoneMcpHarnessStatus,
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

private fun harnessSummary(item: PhoneMcpHarnessStatus): String =
    when {
        item.error.isNotBlank() -> item.error
        !item.cliInstalled && !item.configured -> Strings.setupPhoneMcpCliMissing()
        !item.configured -> Strings.setupPhoneMcpNotConfigured()
        item.upToDate -> Strings.setupPhoneMcpInstalledLatest()
        else -> Strings.setupPhoneMcpNeedsUpdate()
    }

@Composable
private fun PhoneMcpLegacyGroup(
    legacy: List<PhoneMcpHarnessStatus>,
    onOpenToolPermissions: (String) -> Unit,
) {
    PreferenceGroup(title = Strings.setupPhoneMcpLegacyGroup()) {
        legacy.forEach { item ->
            val supportsPermPage = Harnesses.desc(item.harness).caps.permissionRules
            item(key = "legacy-${item.harness}") {
                NoticeRow(
                    title = Strings.setupPhoneMcpLegacyTitle(Harnesses.shortTitle(item.harness)),
                    tone = StatusTone.Warning,
                    summary = Strings.setupPhoneMcpLegacySummary(item.legacyRulesCount),
                    onClick =
                        if (supportsPermPage) {
                            { onOpenToolPermissions(item.harness) }
                        } else null,
                    endActions =
                        if (supportsPermPage) {
                            {
                                ActionPill(
                                    text = Strings.setupPhoneMcpGoPermissions(),
                                    onClick = { onOpenToolPermissions(item.harness) },
                                )
                            }
                        } else null,
                )
            }
        }
    }
}

@Composable
private fun UninstallPhoneMcpDialog(
    target: UninstallTarget?,
    onDismiss: () -> Unit,
    onConfirm: (UninstallTarget) -> Unit,
) {
    val shown = rememberRetained(target)
    val title =
        when (shown) {
            UninstallTarget.All -> Strings.setupPhoneMcpUninstallAllTitle()
            is UninstallTarget.One ->
                Strings.setupPhoneMcpUninstallOneTitle(Harnesses.shortTitle(shown.harness))
            null -> null
        }
    val summary =
        when (shown) {
            UninstallTarget.All -> Strings.setupPhoneMcpUninstallAllSummary()
            is UninstallTarget.One ->
                Strings.setupPhoneMcpUninstallOneSummary(Harnesses.shortTitle(shown.harness))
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
