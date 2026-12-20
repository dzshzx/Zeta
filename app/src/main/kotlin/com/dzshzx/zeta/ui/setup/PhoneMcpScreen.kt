package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.harness.PhoneMcpStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.NoticeRow
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup

@Composable
internal fun PhoneMcpScreen(
    backend: String,
    onBack: () -> Unit,
    onOpenToolPermissions: (String) -> Unit,
) =
    key(backend) {
        val client = rememberConfigClient(backend)
        val scope = rememberCoroutineScope()
        var budgetBusy by remember { mutableStateOf(false) }

        fun refreshBudget(
            harness: String,
            updateStatus: ((McpInstallStatus) -> McpInstallStatus) -> Unit,
        ) {
            budgetBusy = true
            scope.runConfig({ client.forHarness(harness).mcpToolBudget(refresh = true) }) { result
                ->
                budgetBusy = false
                result.onSuccess { updated ->
                    updateStatus { st ->
                        st.copy(
                            toolBudgets =
                                st.toolBudgets.map {
                                    if (it.harness == updated.harness) updated else it
                                },
                        )
                    }
                }
            }
        }

        McpInstallPage(
            backend = backend,
            title = Strings.setupPhoneMcpTitle(),
            footer = Strings.setupPhoneMcpOverviewFooter(),
            loadFailed = Strings.setupPhoneMcpLoadFailed(),
            onBack = onBack,
            load = { client.phoneMcpStatus().installStatus() },
            install = { client.installPhoneMcp(it).installStatus() },
            uninstall = { client.uninstallPhoneMcp(it).installStatus() },
            uninstallPrompt = { tool ->
                if (tool == null) {
                    ConfigNotice(
                        Strings.setupPhoneMcpUninstallAllTitle(),
                        Strings.setupPhoneMcpUninstallAllSummary(),
                    )
                } else {
                    ConfigNotice(
                        Strings.setupPhoneMcpUninstallOneTitle(tool),
                        Strings.setupPhoneMcpUninstallOneSummary(tool),
                    )
                }
            },
        ) { status, updateStatus ->
            status.toolBudgets
                .filter { it.limit > 0 }
                .forEach { budget ->
                    item(key = "budget-${budget.harness}") {
                        McpToolBudgetGroup(
                            budget = budget,
                            busy = budgetBusy,
                            onRefresh = { refreshBudget(budget.harness, updateStatus) },
                        )
                    }
                }
            val legacy = status.harnesses.filter { it.legacyRulesCount > 0 }
            if (legacy.isNotEmpty()) {
                item(key = "legacy") {
                    PhoneMcpLegacyGroup(
                        legacy = legacy,
                        onOpenToolPermissions = onOpenToolPermissions,
                    )
                }
            }
        }
    }

private fun PhoneMcpStatus.installStatus() =
    McpInstallStatus(
        command,
        binaryReady,
        harnesses.map {
            McpHarness(
                it.harness,
                it.cliInstalled,
                it.configured,
                it.upToDate,
                it.error,
                it.legacyRulesCount,
            )
        },
        cachedTools = cachedTools,
        toolBudgets = toolBudgets,
    )

@Composable
private fun PhoneMcpLegacyGroup(
    legacy: List<McpHarness>,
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
