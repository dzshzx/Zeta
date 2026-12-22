package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.harness.PhoneMcpStatus
import com.dzshzx.zeta.i18n.Strings

@Composable
internal fun PhoneMcpScreen(
    backend: String,
    onBack: () -> Unit,
    onOpenSetup: (() -> Unit)? = null,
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
            onOpenSetup = onOpenSetup,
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
            )
        },
        cachedTools = cachedTools,
        toolBudgets = toolBudgets,
    )
